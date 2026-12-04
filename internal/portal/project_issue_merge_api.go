package portal

const (
	projectIssueMergeEventLimit = 1000
	projectIssueMergeTotalLimit = 2 * projectIssueMergeEventLimit
)

var projectIssueMergeSQL = projectEventAccessSQL + `,
merge_plan AS (
	SELECT $8::bigint AS project_id, $9::bigint[] AS issue_ids, $10::smallint AS prior,
		$11::int AS inline_limit, $12::int AS total_limit, NULL::bigint AS required_target, false AS require_all
)
` + projectIssueMergeMutationSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_project WHERE id = $8),
	(SELECT over_limit FROM merge_limits), (SELECT needs_drain FROM merge_limits),
	COALESCE((SELECT id FROM target), 0),
	ARRAY(SELECT id FROM selected ORDER BY id),
	COALESCE((SELECT user_id FROM credential WHERE allowed LIMIT 1), 0),
	COALESCE((SELECT o.slug FROM visible_project p
		JOIN organizations_ext_organization o ON o.id = p.organization_id WHERE p.id = $8), '')
`

const projectIssueMergeMutationSQL = `,
selected AS MATERIALIZED (
	SELECT issue.id, project.organization_id
	FROM merge_plan plan
	JOIN visible_project project ON project.id = plan.project_id
	JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
	JOIN issue_events_issueindex observed
		ON observed.issue_id = issue.id AND observed.organization_id = project.organization_id
	WHERE issue.id = ANY(plan.issue_ids) AND (plan.prior IS NULL OR observed.status = plan.prior)
), target AS (
	SELECT id, organization_id FROM selected
	WHERE id = COALESCE((SELECT required_target FROM merge_plan), (SELECT max(id) FROM selected))
		AND (NOT (SELECT require_all FROM merge_plan)
			OR (SELECT count(*) FROM selected) = (SELECT cardinality(issue_ids) FROM merge_plan))
), sources AS MATERIALIZED (
	SELECT selected.id, selected.organization_id FROM selected, target WHERE selected.id <> target.id
), event_ids AS MATERIALIZED (
	SELECT event.id, event.organization_id
	FROM issue_events_issueevent event
	JOIN sources ON sources.id = event.issue_id AND sources.organization_id = event.organization_id
	LIMIT (SELECT total_limit + 1 FROM merge_plan)
), merge_limits AS (
	SELECT count(*) > (SELECT total_limit FROM merge_plan) AS over_limit,
		count(*) > (SELECT inline_limit FROM merge_plan) AS needs_drain FROM event_ids
), moved_hashes AS (
	UPDATE issue_events_issuehash hash SET issue_id = (SELECT id FROM target)
	FROM sources
	WHERE hash.project_id = (SELECT project_id FROM merge_plan) AND hash.issue_id = sources.id
		AND NOT (SELECT over_limit FROM merge_limits)
), moved_events AS (
	UPDATE issue_events_issueevent event SET issue_id = (SELECT id FROM target)
	FROM (SELECT id, organization_id FROM event_ids LIMIT (SELECT inline_limit FROM merge_plan)) picked
	WHERE event.id = picked.id AND event.organization_id = picked.organization_id
		AND NOT (SELECT over_limit FROM merge_limits)
	RETURNING event.id
), added_count AS (
	UPDATE issue_events_issueindex observed
	SET count = observed.count + (SELECT count(*) FROM moved_events)
	FROM target
	WHERE observed.issue_id = target.id AND observed.organization_id = target.organization_id
		AND EXISTS (SELECT 1 FROM moved_events)
), retired AS (
	UPDATE issue_events_issue issue SET is_deleted = true
	FROM sources
	WHERE issue.id = sources.id AND NOT (SELECT needs_drain FROM merge_limits)
)
`
