package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

const issueEventJSONPath = "/api/0/organizations/{organization}/issues/{issue}/events/{event}/json/{$}"

var issueEventJSONDocumentSQL = `(
		SELECT jsonb_object_agg(field.key, field.value)
		FROM requested event
		CROSS JOIN LATERAL jsonb_each(jsonb_build_object(
			'event_id', replace(COALESCE(event.event_id, event.id)::text, '-', ''),
			'timestamp', extract(epoch FROM event.timestamp)::double precision,
			'datetime', ` + fmt.Sprintf(accountProfileDateSQL, "event.timestamp") + `,
			'project', event.project_id,
			'level', CASE event.level
				WHEN 0 THEN 'sample' WHEN 1 THEN 'debug' WHEN 2 THEN 'info'
				WHEN 3 THEN 'warning' WHEN 4 THEN 'error' WHEN 5 THEN 'fatal' END,
			'type', CASE event.type WHEN 0 THEN 'default' WHEN 1 THEN 'error' WHEN 2 THEN 'csp' END,
			'title', event.title, 'transaction', event.transaction,
			'hashes', event.hashes, 'tags', event.tags,
			'platform', event.data->'platform', 'errors', event.data->'errors',
			'exception', event.data->'exception', 'breadcrumbs', event.data->'breadcrumbs',
			'contexts', event.data->'contexts', 'request', event.data->'request',
			'environment', event.data->'environment', 'extra', event.data->'extra',
			'user', CASE WHEN jsonb_typeof(event.data->'user') = 'object' THEN
				jsonb_strip_nulls(jsonb_build_object(
					'id', event.data#>'{user,id}', 'username', event.data#>'{user,username}',
					'email', event.data#>'{user,email}', 'ip_address', event.data#>'{user,ip_address}',
					'geo', CASE WHEN jsonb_typeof(event.data#>'{user,geo}') = 'object' THEN jsonb_build_object(
						'city', event.data#>'{user,geo,city}', 'country_code', event.data#>'{user,geo,country_code}',
						'region', event.data#>'{user,geo,region}', 'subdivision', event.data#>'{user,geo,subdivision}'
					) END
				)) || CASE WHEN jsonb_typeof(event.data#>'{user,data}') = 'object'
					THEN jsonb_build_object('data', event.data#>'{user,data}') ELSE '{}'::jsonb END
			END,
			'modules', COALESCE(event.data->'modules', '{}'::jsonb),
			'sdk', COALESCE(event.data->'sdk', '{}'::jsonb)
		)) field
		WHERE field.value <> 'null'::jsonb
	)`

var issueEventJSONSQL = issueEventSelectionSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	` + issueEventJSONDocumentSQL + `,
	(SELECT organization_id FROM visible_issue),
	(SELECT project_id FROM visible_issue)
`

const archivedIssueEventSourceSQL = `
WITH requested AS (
	SELECT $1::text::uuid AS id, $2::text::uuid AS event_id, $3::timestamptz AS timestamp,
		$4::bigint AS project_id, $5::smallint AS level, $6::smallint AS type,
		$7::text AS title, COALESCE($8::text, '') AS transaction, $9::jsonb AS hashes,
		$10::jsonb AS tags, $11::jsonb AS data, $12::bigint AS issue_id
	WHERE EXISTS (
		SELECT 1 FROM issue_events_issue issue
		JOIN projects_project project ON project.id = issue.project_id
		WHERE issue.id = $12 AND project.id = $4 AND project.organization_id = $13
			AND NOT issue.is_deleted AND NOT project.is_deleted
	)
)
`

var archivedIssueEventJSONSQL = archivedIssueEventSourceSQL + `SELECT ` + issueEventJSONDocumentSQL

var archivedIssueEventDetailSQL = archivedIssueEventSourceSQL + `
SELECT jsonb_build_object(` + projectEventDocumentFieldsSQL + `,
	'previousEventID', NULL,
	'nextEventID', NULL,
	` + projectEventReportFieldSQL + `
) || jsonb_build_object('dateCreated', rtrim(` + fmt.Sprintf(accountProfileDateSQL, "event.timestamp") + `, 'Z'))
FROM requested event
`

func (p *portal) archivedIssueEventDocument(ctx context.Context, organizationID, projectID, issueID int64,
	requested string, exportJSON bool,
) (json.RawMessage, error) {
	row, err := p.findArchivedIssueEvent(ctx, organizationID, issueID, requested)
	if err != nil {
		return nil, err
	}
	var body json.RawMessage
	query := archivedIssueEventDetailSQL
	if exportJSON {
		query = archivedIssueEventJSONSQL
	}
	err = p.db.QueryRow(ctx, query, row.ID, row.EventID, row.Timestamp, projectID,
		row.Level, row.Type, row.Title, row.Transaction, row.Hashes, row.Tags, row.Data, row.IssueID, organizationID).Scan(&body)
	return body, err
}

func (p *portal) issueEventJSONAPI(w http.ResponseWriter, r *http.Request) {
	p.serveIssueEvent(w, r, true)
}
