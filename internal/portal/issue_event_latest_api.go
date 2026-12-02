package portal

import (
	"encoding/json"
	"net/http"
)

const (
	issueLatestEventPath             = "/api/0/issues/{issue}/events/latest/{$}"
	organizationIssueLatestEventPath = "/api/0/organizations/{organization}/issues/{issue}/events/latest/{$}"
)

var issueLatestEventSQL = organizationAPICredentialSQL + `,
visible_issue AS (
	SELECT issue.id, project.id AS project_id, project.organization_id
	FROM issue_events_issue issue
	JOIN projects_project project ON project.id = issue.project_id
	JOIN organizations_ext_organization organization ON organization.id = project.organization_id
	WHERE issue.id = $8 AND NOT issue.is_deleted AND NOT project.is_deleted AND NOT organization.is_deleted
		AND (NOT $5::boolean OR ($6::int <> 0 AND organization.id = $6)
			OR ($6 = 0 AND $7 <> '' AND organization.slug = $7))
		AND EXISTS (
			SELECT 1 FROM credential c
			JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
			WHERE c.allowed AND member.organization_id = organization.id AND member.role IN (0, 1, 2, 3)
		)
), recent AS (
	SELECT event.*, scope.project_id
	FROM visible_issue scope
	JOIN issue_events_issueevent event ON event.issue_id = scope.id AND event.organization_id = scope.organization_id
	ORDER BY event.id DESC LIMIT 1
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT jsonb_build_object(` + projectEventDocumentFieldsSQL + `,
		'previousEventID', (
			SELECT replace(older.id::text, '-', '')
			FROM issue_events_issueevent older
			WHERE older.organization_id = event.organization_id
				AND older.issue_id = event.issue_id AND older.id < event.id
			ORDER BY older.id DESC LIMIT 1
		),
		'nextEventID', NULL,
		` + projectEventReportFieldSQL + `
	) FROM recent event)
`

func (p *portal) issueLatestEventAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	organization := r.PathValue("organization")
	orgID, orgSlug := glitchTipAPIOrganization(organization)
	var authenticated, scoped bool
	var raw json.RawMessage
	err := p.db.QueryRow(r.Context(), issueLatestEventSQL, session.accountID, session.passwordVersion[:], token,
		glitchTipEventScopes, organization != "", orgID, orgSlug, positiveID(r.PathValue("issue")),
	).Scan(&authenticated, &scoped, &raw)
	switch {
	case err != nil:
		readError(w, r, "read latest issue event", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, projectEventScopeError)
	case len(raw) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		writeProjectEventDetail(w, r, raw)
	}
}
