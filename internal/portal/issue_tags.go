package portal

import (
	"context"
	"math"

	"github.com/jackc/pgx/v5/pgxpool"
)

type issueTagGroup struct {
	Key        string
	Values     []issueTagValue
	TotalCount int64
	OtherCount int64
}

type issueTagValue struct {
	Value   string
	Count   int64
	Percent int
}

func (group issueTagGroup) OtherPercent() int {
	return issueTagPercent(group.OtherCount, group.TotalCount)
}

func issueTagPercent(count, total int64) int {
	if total == 0 {
		return 0
	}
	return int(math.Round(100 * float64(count) / float64(total)))
}

func (s *nativeStore) issueTags(ctx context.Context, projectID, issueID int64) ([]issueTagGroup, error) {
	return readIssueTags(ctx, s.db, nativeIssueTags, projectID, issueID)
}

func (s *glitchTipV7Store) issueTags(ctx context.Context, projectID, issueID int64) ([]issueTagGroup, error) {
	return readIssueTags(ctx, s.db, glitchTipIssueTags, projectID, issueID)
}

func readIssueTags(ctx context.Context, db *pgxpool.Pool, query string, projectID, issueID int64) ([]issueTagGroup, error) {
	rows, err := db.Query(ctx, query, projectID, issueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var groups []issueTagGroup
	for rows.Next() {
		var key string
		var total int64
		var value issueTagValue
		if err := rows.Scan(&key, &value.Value, &value.Count, &total); err != nil {
			return nil, err
		}
		if len(groups) == 0 || groups[len(groups)-1].Key != key {
			groups = append(groups, issueTagGroup{Key: key, TotalCount: total, OtherCount: total})
		}
		group := &groups[len(groups)-1]
		value.Percent = issueTagPercent(value.Count, total)
		group.Values = append(group.Values, value)
		group.OtherCount -= value.Count
	}
	return groups, rows.Err()
}

const glitchTipIssueTagValues = `
	SELECT k.key, v.value, t.count
	FROM visible_issue i
	JOIN issue_events_issuetag t ON t.issue_id = i.id AND t.organization_id = i.organization_id
	JOIN issue_events_tagkey k ON k.id = t.tag_key_id
	JOIN issue_events_tagvalue v ON v.id = t.tag_value_id
`

const issueTagCounts = `
, value_counts AS (
	SELECT key, value, sum(count) AS count
	FROM tag_values GROUP BY key, value
	ORDER BY count DESC, key, value
	LIMIT 100000
)
`

const issueTagPortalCounts = issueTagCounts + `
, ranked AS (
	SELECT key, value, count, sum(count) OVER (PARTITION BY key)::bigint AS total,
		row_number() OVER (PARTITION BY key ORDER BY count DESC, value) AS position
	FROM value_counts
)
SELECT key, value, count, total FROM ranked WHERE position <= 10 ORDER BY key, position
`

const nativeIssueTags = `
WITH tag_values AS (
	SELECT tags.key, tags.value, 1 AS count
	FROM events e
	LEFT JOIN releases r ON r.id = e.release_id
	CROSS JOIN LATERAL jsonb_each_text(e.tags || jsonb_strip_nulls(
		jsonb_build_object('environment', NULLIF(e.environment, ''), 'release', r.version)
	)) AS tags(key, value)
	WHERE e.project_id = $1 AND e.issue_id = $2 AND tags.value <> ''
)
` + issueTagPortalCounts

const glitchTipIssueTags = `
WITH visible_issue AS (
	SELECT i.id, p.organization_id
` + glitchTipV7IssueScope + ` AND i.id = $2
), tag_values AS (` + glitchTipIssueTagValues + `)
` + issueTagPortalCounts
