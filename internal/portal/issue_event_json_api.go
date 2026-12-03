package portal

import (
	"fmt"
	"net/http"
)

const issueEventJSONPath = "/api/0/organizations/{organization}/issues/{issue}/events/{event}/json/{$}"

var issueEventJSONSQL = issueEventSelectionSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	(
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
	)
`

func (p *portal) issueEventJSONAPI(w http.ResponseWriter, r *http.Request) {
	p.serveIssueEvent(w, r, true)
}
