package portal

import (
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// Scope the buckets before joining them to the time axis. Activity in another
// organization must not change which intervals the caller can see.
const projectStatsScopeSQL = organizationCatalogAccessSQL + `,
selected AS (
 SELECT p.id, p.organization_id FROM visible_organizations o
 JOIN projects_project p ON p.organization_id = o.id AND NOT p.is_deleted
 WHERE (($5::int <> 0 AND o.id = $5) OR ($5 = 0 AND o.slug = $6))
 AND ($7::bigint[] IS NULL OR p.id = ANY($7))
), ticks AS (
 SELECT generate_series($8::timestamptz, $9::timestamptz, $10::bigint * interval '1 second') AS tick
), activity AS (
 SELECT h.date, sum(h.count) FILTER (WHERE h.project_id IN (SELECT id FROM selected)) AS amount
 FROM `

const projectStatsSeriesSQL = ` h
 WHERE h.organization_id IN (SELECT organization_id FROM selected)
 AND h.date >= $8 AND h.date < $9 + interval '1 hour'
 GROUP BY h.date
), series AS (
 SELECT t.tick, sum(a.amount) AS volume
 FROM ticks t LEFT JOIN activity a ON a.date >= t.tick AND a.date < t.tick + interval '1 hour'
 GROUP BY t.tick
 HAVING count(a.date) = 0 OR count(a.amount) > 0
)
SELECT EXISTS (SELECT FROM credential), EXISTS (SELECT FROM credential WHERE allowed),
 EXISTS (SELECT FROM selected),
 jsonb_build_object(
 'intervals', COALESCE(jsonb_agg(to_char(tick AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"+00:00"') ORDER BY tick), '[]'::jsonb),
 'groups', jsonb_build_array(jsonb_build_object('series', jsonb_build_object($11::text,
 COALESCE(jsonb_agg(volume ORDER BY tick), '[]'::jsonb)))))
FROM series`

type projectStatsQuery struct {
	table, field string
	start, end   time.Time
	step         time.Duration
	projects     []int64
}

func projectStatsTime(value string) (time.Time, error) {
	stamp, err := time.Parse(time.RFC3339, value)
	if err != nil {
		stamp, err = time.Parse("2006-01-02T15:04:05", value)
	}
	return stamp, err
}

func projectStatsHour(stamp time.Time) time.Time {
	return time.Date(stamp.Year(), stamp.Month(), stamp.Day(), stamp.Hour(), 0, 0, 0, stamp.Location()).UTC()
}

func parseProjectStats(q url.Values) (projectStatsQuery, bool) {
	var stats projectStatsQuery
	switch q.Get("category") {
	case "error":
		stats.table = "projects_issueeventprojecthourlystatistic"
	case "transaction":
		stats.table = "projects_transactioneventprojecthourlystatistic"
	default:
		return stats, false
	}
	stats.field = q.Get("field")
	if stats.field != "sum(quantity)" && stats.field != "sum(times_seen)" {
		return stats, false
	}
	stats.step = time.Hour
	if q.Has("interval") {
		switch q.Get("interval") {
		case "1m":
			stats.step = time.Minute
		case "1h":
		case "1d":
			stats.step = 24 * time.Hour
		default:
			return stats, false
		}
	}
	var valid bool
	stats.projects, valid = parseProjectIssueIDs(q["project"])
	if !valid {
		return stats, false
	}
	for _, id := range stats.projects {
		if id < -1 {
			return stats, false
		}
	}
	start, err := projectStatsTime(q.Get("start"))
	if err != nil {
		return stats, false
	}
	end, err := projectStatsTime(q.Get("end"))
	if err != nil {
		return stats, false
	}
	// The request limit uses complete elapsed days, before aligning the
	// time axis to local hours and adding the trailing endpoint.
	const day = 24 * time.Hour
	wholeDays := int64(end.Sub(start) / day)
	stepsPerDay := int64(day / stats.step)
	if wholeDays*stepsPerDay > 1000 {
		return stats, false
	}
	stats.start, stats.end = projectStatsHour(start), projectStatsHour(end).Add(time.Hour)
	return stats, true
}

func (p *portal) projectStatsAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	stats, ok := parseProjectStats(params)
	if err != nil || !ok {
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid statistics query or interval range.")
		return
	}
	id, slug := parseOrganizationSelector(r.PathValue("organization"))
	var authenticated, allowed, visible bool
	var data json.RawMessage
	err = p.db.QueryRow(r.Context(), projectStatsScopeSQL+stats.table+projectStatsSeriesSQL,
		session.accountID, session.passwordVersion[:], token, organizationReadScopes, id, slug, stats.projects,
		stats.start, stats.end, int64(stats.step/time.Second), stats.field).Scan(&authenticated, &allowed, &visible, &data)
	switch {
	case err != nil:
		readError(w, r, "read project statistics", err)
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, "An organization read scope is required.")
	case !visible:
		writeAPIError(w, http.StatusNotFound, "Not Found")
	default:
		_, _ = w.Write(data)
	}
}
