package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

const issueStatsDateSQL = `to_char(%[1]s AT TIME ZONE 'UTC',
 CASE WHEN %[1]s = date_trunc('second', %[1]s)
 THEN 'YYYY-MM-DD"T"HH24:MI:SS"+00:00"'
 ELSE 'YYYY-MM-DD"T"HH24:MI:SS.US"+00:00"' END)`

var organizationIssueStatsSQL = organizationCatalogAccessSQL + fmt.Sprintf(`,
scope AS (
 SELECT id FROM visible_organizations
 WHERE ($5::int <> 0 AND id = $5) OR ($5 = 0 AND $6 <> '' AND slug = $6)
), selected AS (
 SELECT i.id, p.organization_id, x.count, i.first_seen, x.last_seen,
    COALESCE(i.metadata->'unhandled', 'false'::jsonb) AS unhandled
 FROM scope s
 JOIN projects_project p ON p.organization_id = s.id AND NOT p.is_deleted
 JOIN issue_events_issue i ON i.project_id = p.id AND NOT i.is_deleted
 JOIN issue_events_issueindex x ON x.issue_id = i.id AND x.organization_id = s.id
 WHERE i.id = ANY($7::bigint[])
 ORDER BY i.id LIMIT 200
), buckets AS (
 SELECT a.issue_id, date_trunc(CASE WHEN $8 THEN 'day' ELSE 'hour' END, a.date, 'UTC') AS bucket,
    sum(a.count) AS volume
 FROM issue_events_issueaggregate a
 JOIN selected i ON i.id = a.issue_id AND i.organization_id = a.organization_id
 WHERE a.date >= now() - CASE WHEN $8 THEN interval '336 hours' ELSE interval '24 hours' END
 GROUP BY a.issue_id, bucket
), series AS (
 SELECT issue_id, jsonb_agg(jsonb_build_array(extract(epoch FROM bucket)::bigint, volume) ORDER BY bucket) AS points
 FROM buckets GROUP BY issue_id
)
SELECT EXISTS (SELECT FROM credential), EXISTS (SELECT FROM credential WHERE allowed),
 EXISTS (SELECT FROM scope),
 COALESCE((SELECT jsonb_agg(jsonb_build_object(
    'id', i.id::text, 'count', i.count::text, 'userCount', i.count,
    'firstSeen', %s, 'lastSeen', %s, 'isUnhandled', i.unhandled,
    'stats', jsonb_build_object(
        '24h', CASE WHEN NOT $8 THEN COALESCE(s.points, '[]'::jsonb) END,
        '14d', CASE WHEN $8 THEN COALESCE(s.points, '[]'::jsonb) END)
 ) ORDER BY i.id) FROM selected i LEFT JOIN series s ON i.id = s.issue_id), '[]'::jsonb)
`, fmt.Sprintf(issueStatsDateSQL, "i.first_seen"), fmt.Sprintf(issueStatsDateSQL, "i.last_seen"))

func (p *portal) organizationIssueStatsAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	ids, valid := parseProjectIssueIDs(q["groups"])
	period := q.Get("statsPeriod")
	if err != nil || !valid || len(ids) == 0 || (q.Has("statsPeriod") && period != "14d" && period != "24h") {
		writeAPIError(w, http.StatusUnprocessableEntity, "Provide issue IDs and a period of 24h or 14d.")
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	var authenticated, allowed, visible bool
	var documents json.RawMessage
	err = p.db.QueryRow(r.Context(), organizationIssueStatsSQL, session.accountID, session.passwordVersion[:], token, eventScopes, orgID, slug, ids, period == "14d").Scan(&authenticated, &allowed, &visible, &documents)
	switch {
	case err != nil:
		readError(w, r, "read issue trends", err)
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, projectEventScopeError)
	case !visible:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	default:
		_ = json.NewEncoder(w).Encode(documents)
	}
}
