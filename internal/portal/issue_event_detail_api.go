package portal

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	issueLatestEventPath             = "/api/0/issues/{issue}/events/latest/{$}"
	organizationIssueLatestEventPath = "/api/0/organizations/{organization}/issues/{issue}/events/latest/{$}"
	issueEventDetailPath             = "/api/0/issues/{issue}/events/{event}/{$}"
	organizationIssueEventDetailPath = "/api/0/organizations/{organization}/issues/{issue}/events/{event}/{$}"
)

var issueEventAccessSQL = organizationAPICredentialSQL + `,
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
)`

var issueEventPriorFieldSQL = `		'previousEventID', (
			SELECT replace(older.id::text, '-', '')
			FROM issue_events_issueevent older
			WHERE older.organization_id = event.organization_id
				AND older.issue_id = event.issue_id AND older.id < event.id
			ORDER BY older.id DESC LIMIT 1
		)`

var issueLatestEventSQL = issueEventAccessSQL + `, recent AS (
	SELECT event.*, scope.project_id
	FROM visible_issue scope
	JOIN issue_events_issueevent event ON event.issue_id = scope.id AND event.organization_id = scope.organization_id
	ORDER BY event.id DESC LIMIT 1
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT jsonb_build_object(` + projectEventDocumentFieldsSQL + `,
		` + issueEventPriorFieldSQL + `,
		'nextEventID', NULL,
		` + projectEventReportFieldSQL + `
	) FROM recent event),
	(SELECT organization_id FROM visible_issue),
	(SELECT project_id FROM visible_issue)
`

var issueEventSelectionSQL = issueEventAccessSQL + `, requested AS (
	SELECT event.*, scope.project_id
	FROM visible_issue scope
	JOIN issue_events_issueevent event ON event.issue_id = scope.id AND event.organization_id = scope.organization_id
	WHERE ($10::boolean AND event.id = $9::uuid) OR (NOT $10 AND event.event_id = $9::uuid)
	ORDER BY event.id LIMIT 1
)
`

var issueEventDetailSQL = issueEventSelectionSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT jsonb_build_object(` + projectEventDocumentFieldsSQL + `,
		` + issueEventPriorFieldSQL + `,
		'nextEventID', (
			SELECT replace(newer.id::text, '-', '')
			FROM issue_events_issueevent newer
			WHERE newer.organization_id = event.organization_id
				AND newer.issue_id = event.issue_id AND newer.id > event.id
			ORDER BY newer.id LIMIT 1
		),
		` + projectEventReportFieldSQL + `
	) FROM requested event),
	(SELECT organization_id FROM visible_issue),
	(SELECT project_id FROM visible_issue)
`

func (p *portal) issueEventDetailAPI(w http.ResponseWriter, r *http.Request) {
	p.serveIssueEvent(w, r, false)
}

func (p *portal) serveIssueEvent(w http.ResponseWriter, r *http.Request, exportJSON bool) {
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
	query := issueLatestEventSQL
	arguments := []any{session.accountID, session.passwordVersion[:], token,
		glitchTipEventScopes, organization != "", orgID, orgSlug, positiveID(r.PathValue("issue"))}
	idValid := true
	var selected pgtype.UUID
	value := r.PathValue("event")
	if value != "" {
		query = issueEventDetailSQL
		if exportJSON {
			query = issueEventJSONSQL
		}
		idValid = selected.Scan(value) == nil && selected.Valid
		arguments = append(arguments, selected, selected.Bytes[6]>>4 == 7)
	}
	var archiveOrganization, archiveProject pgtype.Int8
	err := p.db.QueryRow(r.Context(), query, arguments...).
		Scan(&authenticated, &scoped, &raw, &archiveOrganization, &archiveProject)
	canReadArchive := value == "" || selected.Bytes[6]>>4 == 7
	if err == nil && authenticated && scoped && idValid && len(raw) == 0 &&
		canReadArchive && archiveOrganization.Valid && archiveProject.Valid {
		raw, err = p.archivedIssueEventDocument(r.Context(), archiveOrganization.Int64, archiveProject.Int64,
			positiveID(r.PathValue("issue")), value, exportJSON)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
	}
	switch {
	case err != nil:
		readError(w, r, "read latest issue event", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !idValid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid event ID.")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, projectEventScopeError)
	case len(raw) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case exportJSON:
		_, _ = w.Write(raw)
	default:
		writeProjectEventDetail(w, r, raw)
	}
}
