package portal

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

const organizationLogListPath = "/api/0/organizations/{organization}/logs/{$}"
const organizationLogPageSize = 100
const organizationLogMaxPageSize = 200
const organizationLogLookback = 7 * 24 * time.Hour

const organizationLogListSQL = organizationLogScopeSQL + `,
matched AS NOT MATERIALIZED (
	SELECT entry.*
	FROM logs_logevent entry
	JOIN scope ON scope.id = entry.organization_id
	WHERE $13::boolean AND entry.id >= $7::uuid AND entry.id < $8::uuid
		AND ($9::bigint[] IS NULL OR entry.project_id = ANY($9::bigint[]))
		AND ($14::smallint[] IS NULL OR entry.level = ANY($14))
		AND ($15::text = '' OR entry.service = $15)
		AND ($16::text = '' OR entry.environment = $16)
		AND ($17::text = '' OR entry.host = $17)
		AND ($18::uuid IS NULL OR entry.trace_id = $18)
		AND ($19::text = '' OR entry.body ILIKE $19)
), page AS (
	SELECT id, trace_id, span_id, severity_number, level, body, service, environment, host, data, project_id
	FROM matched
	WHERE id >= $20::uuid AND ($10::uuid IS NULL OR id < $10)
	ORDER BY id DESC
	LIMIT $11
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT id FROM scope), 0),
	CASE WHEN $10::uuid IS NULL THEN (SELECT count(*) FROM (SELECT id FROM matched LIMIT $12) counted) ELSE 0 END,
	` + organizationLogFieldsSQL + `
FROM (SELECT 1) AS selected
LEFT JOIN page log ON true
ORDER BY log.id DESC
`

func organizationLogTimeBound(t time.Time) pgtype.UUID {
	var bound pgtype.UUID
	bound.Valid = true
	millis := min(max(t.UnixMilli(), 0), 1<<48-1)
	binary.BigEndian.PutUint64(bound.Bytes[:8], uint64(millis)<<16)
	bound.Bytes[6], bound.Bytes[8] = 0x70, 0x80
	return bound
}

func organizationLogPosition(raw string) pgtype.UUID {
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return pgtype.UUID{}
	}
	params, err := url.ParseQuery(string(decoded))
	if err != nil {
		return pgtype.UUID{}
	}
	var position pgtype.UUID
	_ = position.Scan(params.Get("p"))
	return position
}

func organizationLogScalarSelector(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

var organizationLogBodyEscaper = strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")

func organizationLogPaginationRequest(r *http.Request, params url.Values) *http.Request {
	// GlitchTip omits empty values from log pagination links after applying the request filters.
	for name, values := range params {
		params[name] = slices.DeleteFunc(values, func(value string) bool { return value == "" })
	}
	linkRequest := r.Clone(r.Context())
	linkRequest.URL.RawQuery = params.Encode()
	return linkRequest
}

func (p *portal) organizationLogListAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	params, err := url.ParseQuery(r.URL.RawQuery)
	projectIDs, valid := parseProjectIssueIDs(params["project"])
	valid = valid && err == nil
	limit := organizationLogPageSize
	if params.Has("limit") {
		limit, err = strconv.Atoi(params.Get("limit"))
		valid = valid && err == nil && limit >= 1 && limit <= organizationLogMaxPageSize
	}
	dateParams := url.Values{}
	for name, values := range params {
		switch name {
		case "project", "level", "service", "environment", "host", "traceId", "query", "cursor", "limit":
		case "start", "end":
			dateParams.Set(name, organizationLogScalarSelector(values))
		default:
			valid = false
		}
	}

	now := time.Now().UTC()
	hotStart := now.Add(-organizationLogLookback)
	start, end := hotStart, now
	requestStart, validStart := parseIssueDateBound(dateParams, "start", now)
	requestEnd, validEnd := parseIssueDateBound(dateParams, "end", now)
	valid = valid && validStart && validEnd
	if requestStart != nil {
		start = *requestStart
	}
	if requestEnd != nil {
		end = *requestEnd
	}

	var trace pgtype.UUID
	if raw := organizationLogScalarSelector(params["traceId"]); raw != "" {
		err = trace.Scan(raw)
		valid = valid && err == nil
	}
	if !valid {
		limit = 1
	}
	position := organizationLogPosition(params.Get("cursor"))
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	service := organizationLogScalarSelector(params["service"])
	environment := organizationLogScalarSelector(params["environment"])
	host := organizationLogScalarSelector(params["host"])
	body := organizationLogScalarSelector(params["query"])
	pattern := ""
	if body != "" {
		pattern = "%" + organizationLogBodyEscaper.Replace(body) + "%"
	}
	levels := structuredLogLevelSelection(params["level"])
	rows, err := p.db.Query(r.Context(), organizationLogListSQL, session.accountID, session.passwordVersion[:], token,
		glitchTipEventScopes, orgID, orgSlug, organizationLogTimeBound(start),
		organizationLogTimeBound(end), projectIDs, position, int64(limit)+1, catalogMaxHits, valid, levels,
		service, environment, host, trace, pattern, organizationLogTimeBound(hotStart))
	if err != nil {
		readError(w, r, "list organization logs", err)
		return
	}
	defer rows.Close()

	var authenticated, allowed bool
	var organizationID int64
	var hits int
	items := []organizationLogDocument{}
	for rows.Next() {
		var row organizationLogRow
		if err := rows.Scan(append([]any{&authenticated, &allowed, &organizationID, &hits}, row.destinations()...)...); err != nil {
			readError(w, r, "scan organization logs", err)
			return
		}
		if row.ID.Valid {
			item, err := row.document()
			if err != nil {
				readError(w, r, "decode organization logs", err)
				return
			}
			items = append(items, item)
		}
	}
	if err := rows.Err(); err != nil {
		readError(w, r, "list organization logs", err)
		return
	}

	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Forbidden")
	case organizationID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Provide valid project IDs, levels, trace ID, dates, cursor or limit.")
	default:
		coldEnd := end
		if hotStart.Before(coldEnd) {
			coldEnd = hotStart
		}
		hitLimit := 0
		if !position.Valid {
			hitLimit = catalogMaxHits - hits
		}
		pageLimit := limit + 1 - len(items)
		if !start.Before(coldEnd) {
			pageLimit = 0
		}
		archived, coldHits, err := p.logArchive.list(r.Context(), archivedLogListQuery{
			organizationID: organizationID, start: start, end: end, pageEnd: coldEnd, position: position,
			projectIDs: projectIDs, levels: levels, service: service, environment: environment, host: host,
			trace: trace, body: body, pageLimit: pageLimit, hitLimit: hitLimit,
		})
		if errors.Is(err, errLogArchiveBusy) {
			if pageLimit > 0 {
				writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Log archive is busy")
				return
			}
		} else if err != nil {
			readError(w, r, "list archived organization logs", err)
			return
		}
		items = append(items, archived...)
		hits += coldHits

		var next *catalogCursor[string]
		if len(items) > limit {
			last := items[limit-1].ID.String()
			next = &catalogCursor[string]{Position: &last}
			items = items[:limit]
		}
		if position.Valid {
			hits = len(items)
		}
		linkRequest := organizationLogPaginationRequest(r, params)
		writeCatalogHeaders(w, linkRequest, p.publicURL, hits, nil, next, func(value string) string { return value })
		_ = json.NewEncoder(w).Encode(items)
	}
}
