package portal

import (
	"crypto/md5"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const organizationLogStatsPath = "/api/0/organizations/{organization}/logs/stats/{$}"
const organizationLogStatsMaxWindow = 90 * 24 * time.Hour

const organizationLogStatsSQL = organizationLogScopeSQL + `,
counts AS (
	SELECT date_trunc('hour', stats.date, 'UTC') AS hour, stats.level, sum(stats.count)::bigint AS count
	FROM projects_logprojecthourlystatistic stats
	JOIN scope ON scope.id = stats.organization_id
	WHERE $10::boolean AND stats.date >= $7::timestamptz AND stats.date < $8::timestamptz
		AND ($9::bigint[] IS NULL OR stats.project_id = ANY($9))
		AND ($11::smallint[] IS NULL OR stats.level = ANY($11))
		AND ($12::smallint[] IS NULL OR stats.service_bucket = ANY($12))
		AND ($13::smallint[] IS NULL OR stats.environment_bucket = ANY($13))
	GROUP BY hour, stats.level
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM scope), counts.hour, COALESCE(counts.level, 0), COALESCE(counts.count, 0)
FROM (SELECT 1) AS selected
LEFT JOIN counts ON true
ORDER BY counts.hour, counts.level
`

type organizationLogStatsSeries struct {
	Name string  `json:"name"`
	Data []int64 `json:"data"`
}

type organizationLogStatsDocument struct {
	Intervals []string                     `json:"intervals"`
	Series    []organizationLogStatsSeries `json:"series"`
}

func (p *portal) organizationLogStatsAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	parameters, err := url.ParseQuery(r.URL.RawQuery)
	projects, valid := parseProjectIssueIDs(parameters["project"])
	valid = valid && err == nil
	for key := range parameters {
		switch key {
		case "project", "level", "service", "environment", "start", "end":
		default:
			valid = false
		}
	}

	var levels []int16
	for _, value := range parameters["level"] {
		if index := structuredLogLevelIndex(value); index >= 0 {
			levels = append(levels, int16(index))
		}
	}

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	now := time.Now().UTC()
	requestStart, validStart := parseIssueDateBound(parameters, "start", now)
	requestEnd, validEnd := parseIssueDateBound(parameters, "end", now)
	valid = valid && validStart && validEnd
	start, end := now.Add(-organizationLogLookback), now
	if requestStart != nil {
		start = requestStart.UTC()
	}
	if requestEnd != nil {
		end = requestEnd.UTC()
	}
	if end.Sub(start) > organizationLogStatsMaxWindow {
		start = end.Add(-organizationLogStatsMaxWindow)
	}
	rows, err := p.db.Query(r.Context(), organizationLogStatsSQL, session.accountID, session.passwordVersion[:], token,
		glitchTipEventScopes, orgID, orgSlug, start, end, projects, valid, levels, organizationLogStatsBuckets(parameters["service"]),
		organizationLogStatsBuckets(parameters["environment"]))
	if err != nil {
		readError(w, r, "read organization log statistics", err)
		return
	}
	defer rows.Close()

	var authenticated, allowed, organizationVisible bool
	var hours []time.Time
	var totals [len(structuredLogLevels)]map[time.Time]int64
	for rows.Next() {
		var hour *time.Time
		var level int16
		var count int64
		if err := rows.Scan(&authenticated, &allowed, &organizationVisible, &hour, &level, &count); err != nil {
			readError(w, r, "scan organization log statistics", err)
			return
		}
		if hour == nil {
			continue
		}
		if level < 0 || int(level) >= len(totals) {
			readError(w, r, "decode organization log statistics", fmt.Errorf("invalid log level %d", level))
			return
		}
		utc := hour.UTC()
		if len(hours) == 0 || !hours[len(hours)-1].Equal(utc) {
			hours = append(hours, utc)
		}
		if totals[level] == nil {
			totals[level] = make(map[time.Time]int64)
		}
		totals[level][utc] = count
	}
	if err := rows.Err(); err != nil {
		readError(w, r, "read organization log statistics", err)
		return
	}

	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Forbidden")
	case !organizationVisible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Provide valid project IDs, levels, services, environments or date bounds.")
	default:
		document := organizationLogStatsDocument{
			Intervals: make([]string, len(hours)),
			Series:    []organizationLogStatsSeries{},
		}
		for i, hour := range hours {
			document.Intervals[i] = hour.Format(time.RFC3339)
		}
		for level, counts := range totals {
			if counts == nil {
				continue
			}
			values := make([]int64, len(hours))
			for i, hour := range hours {
				values[i] = counts[hour]
			}
			document.Series = append(document.Series, organizationLogStatsSeries{Name: structuredLogLevels[level], Data: values})
		}
		_ = json.NewEncoder(w).Encode(document)
	}
}

func organizationLogStatsBuckets(values []string) []int16 {
	var buckets []int16
	for _, value := range values {
		var bucket int16
		if value != "" {
			// GlitchTip stores the first MD5 byte of a nonempty resource name.
			bucket = int16(md5.Sum([]byte(value))[0])
		}
		buckets = append(buckets, bucket)
	}
	return buckets
}
