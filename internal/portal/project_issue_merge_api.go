package portal

const projectIssueMergeEventLimit = 1000

var projectIssueMergeSQL = projectEventAccessSQL + `,
selected AS MATERIALIZED (
	SELECT issue.id, project.organization_id
	FROM issue_events_issue issue
	JOIN visible_project project ON project.id = issue.project_id
	JOIN issue_events_issueindex observed
		ON observed.issue_id = issue.id AND observed.organization_id = project.organization_id
	WHERE project.id = $8 AND NOT issue.is_deleted AND issue.id = ANY($9::bigint[])
		AND ($10::smallint IS NULL OR observed.status = $10)
), target AS (
	SELECT id, organization_id FROM selected ORDER BY id DESC LIMIT 1
), sources AS MATERIALIZED (
	SELECT id, organization_id FROM selected WHERE id <> (SELECT id FROM target)
), event_ids AS MATERIALIZED (
	SELECT event.id, event.organization_id
	FROM issue_events_issueevent event
	JOIN sources ON sources.id = event.issue_id AND sources.organization_id = event.organization_id
	LIMIT ($11::int + 1)
), limit_reached AS (
	SELECT count(*) > $11::int AS over_limit FROM event_ids
), moved_hashes AS (
	UPDATE issue_events_issuehash hash SET issue_id = (SELECT id FROM target)
	FROM sources
	WHERE hash.project_id = $8 AND hash.issue_id = sources.id
		AND NOT (SELECT over_limit FROM limit_reached)
), moved_events AS (
	UPDATE issue_events_issueevent event SET issue_id = (SELECT id FROM target)
	FROM event_ids
	WHERE event.id = event_ids.id AND event.organization_id = event_ids.organization_id
		AND NOT (SELECT over_limit FROM limit_reached)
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
	WHERE issue.id = sources.id AND NOT (SELECT over_limit FROM limit_reached)
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_project WHERE id = $8),
	(SELECT over_limit FROM limit_reached)
`
