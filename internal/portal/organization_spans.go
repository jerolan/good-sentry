package portal

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (p *portal) organizationSpanGroupsAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	id, slug := parseOrganizationSelector(r.PathValue("organization"))
	var authenticated, allowed bool
	var org int64
	err := p.db.QueryRow(r.Context(), organizationCatalogAccessSQL+`
 SELECT EXISTS(SELECT 1 FROM credential), EXISTS(SELECT 1 FROM credential WHERE allowed),
 COALESCE((SELECT id FROM visible_organizations
 WHERE ($5::int<>0 AND id=$5) OR ($5=0 AND $6::text<>'' AND slug=$6)),0)`,
		session.accountID, session.passwordVersion[:], token, eventScopes, id, slug).Scan(&authenticated, &allowed, &org)
	if err != nil {
		readError(w, r, "locate organization for spans", err)
		return
	}
	if !authenticated {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	params := r.URL.Query()
	projects, okProjects := parseProjectIssueIDs(params["project"])
	q := spanGroupQuery{projects: projects, prefix: params.Get("op"), order: "-total_time", limit: 50}
	if params.Has("limit") {
		q.limit, err = strconv.Atoi(params.Get("limit"))
		q.limit = min(100, q.limit)
	}
	repeated := strings.HasSuffix(r.URL.Path, "/n-plus-one/")
	threshold := 5.0
	if repeated {
		if !params.Has("op") {
			q.prefix = "db"
		}
		if err == nil && params.Has("threshold") {
			threshold, err = strconv.ParseFloat(params.Get("threshold"), 64)
		}
	} else if params.Has("sort") {
		q.order = params.Get("sort")
	}
	validSort := true
	switch q.order {
	case "total_time", "-total_time", "count", "-count", "avg_duration", "-avg_duration":
	default:
		validSort = false
	}
	now := time.Now().UTC()
	start, okStart := parseIssueDateBound(params, "start", now)
	end, okEnd := parseIssueDateBound(params, "end", now)
	if !okStart || !okEnd || !okProjects || !validSort || err != nil || q.limit < 0 || math.IsNaN(threshold) || math.IsInf(threshold, 0) {
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid span filters.")
		return
	}
	if !allowed {
		writeAPIError(w, http.StatusForbidden, projectEventScopeError)
		return
	}
	if start == nil {
		v := now.AddDate(0, 0, -7)
		start = &v
	}
	if end == nil {
		end = &now
	}
	var groups any
	if repeated {
		groups, err = p.logArchive.repeatedSpans(r.Context(), org, *start, *end, q, threshold)
	} else {
		groups, err = p.logArchive.spanGroups(r.Context(), org, *start, *end, q)
	}
	if err != nil {
		readError(w, r, "read organization spans", err)
		return
	}
	_ = json.NewEncoder(w).Encode(groups)
}
