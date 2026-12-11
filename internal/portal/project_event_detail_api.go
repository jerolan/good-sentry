package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const projectEventScopeError = "Permission denied. This endpoint requires one of ['event:admin', 'event:read', 'event:write']; your token grants none of them."
const projectEventDetailPath = "/api/0/projects/{organization}/{project}/events/{event}/{$}"

var projectEventAccessSQL = organizationAPICredentialSQL + `,
visible_project AS (
	SELECT p.id, p.organization_id
	FROM projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	WHERE NOT p.is_deleted AND NOT o.is_deleted AND p.slug = $7
		AND (($5::int <> 0 AND o.id = $5) OR ($5 = 0 AND $6 <> '' AND o.slug = $6))
		AND EXISTS (
			SELECT 1 FROM credential c
			JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
			WHERE c.allowed AND member.organization_id = o.id AND member.role IN (0, 1, 2, 3)
		)
)`

var projectEventDocumentFieldsSQL = `
		'id', replace(event.id::text, '-', ''),
		'eventID', replace(COALESCE(event.event_id, event.id)::text, '-', ''),
		'projectID', event.project_id,
		'groupID', event.issue_id::text,
		'dateCreated', ` + fmt.Sprintf(accountProfileDateSQL, "event.timestamp") + `,
		'title', event.title,
		'culprit', event.transaction,
		'kind', event.type,
		'payload', event.data,
		'tags', COALESCE((
			SELECT jsonb_agg(jsonb_build_object('key', pair.key, 'value', pair.value) ORDER BY pair.ordinality)
			FROM jsonb_each_text(CASE WHEN jsonb_typeof(event.tags) = 'object' THEN event.tags ELSE '{}'::jsonb END)
				WITH ORDINALITY AS pair(key, value, ordinality)
		), '[]'::jsonb)`

var projectEventReportFieldSQL = `		'userReport', (
			SELECT jsonb_build_object(
				'eventID', replace(report.event_id::text, '-', ''),
				'event', jsonb_build_object('eventId', replace(report.event_id::text, '-', '')),
				'dateCreated', ` + fmt.Sprintf(accountProfileDateSQL, "report.created") + `,
				'user', NULL, 'id', report.id, 'name', report.name, 'email', report.email, 'comments', report.comments
			)
			FROM issue_events_userreport report
			WHERE report.event_id = event.id AND report.project_id = event.project_id
		)`

var projectEventDetailSQL = projectEventAccessSQL + `, selected_event AS (
	SELECT event.*, p.id AS project_id
	FROM visible_project p
	JOIN issue_events_issue issue ON issue.project_id = p.id AND NOT issue.is_deleted
	JOIN issue_events_issueevent event ON event.issue_id = issue.id AND event.organization_id = p.organization_id
	WHERE ($9::boolean AND event.id = $8::uuid) OR (NOT $9 AND event.event_id = $8::uuid)
	ORDER BY event.id
	LIMIT 1
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT jsonb_build_object(` + projectEventDocumentFieldsSQL + `,
		'previousEventID', (
			SELECT replace(other.id::text, '-', '')
			FROM issue_events_issueevent other
			JOIN issue_events_issue issue ON issue.id = other.issue_id AND issue.project_id = event.project_id
			WHERE other.organization_id = event.organization_id AND other.id < event.id AND NOT issue.is_deleted
			ORDER BY other.id DESC LIMIT 1
		),
		'nextEventID', (
			SELECT replace(other.id::text, '-', '')
			FROM issue_events_issueevent other
			JOIN issue_events_issue issue ON issue.id = other.issue_id AND issue.project_id = event.project_id
			WHERE other.organization_id = event.organization_id AND other.id > event.id AND NOT issue.is_deleted
			ORDER BY other.id LIMIT 1
		),
		` + projectEventReportFieldSQL + `
	) FROM selected_event event),
	(SELECT organization_id FROM visible_project),
	(SELECT id FROM visible_project)
`

type projectEventRow struct {
	ID              string                     `json:"id"`
	EventID         string                     `json:"eventID"`
	ProjectID       int64                      `json:"projectID"`
	GroupID         string                     `json:"groupID"`
	DateCreated     string                     `json:"dateCreated"`
	Title           string                     `json:"title"`
	Culprit         string                     `json:"culprit"`
	Kind            int                        `json:"kind"`
	Payload         map[string]json.RawMessage `json:"payload"`
	Tags            json.RawMessage            `json:"tags"`
	PreviousEventID *string                    `json:"previousEventID"`
	NextEventID     *string                    `json:"nextEventID"`
	UserReport      json.RawMessage            `json:"userReport"`
}

func (p *portal) projectEventDetailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	var selected pgtype.UUID
	idValid := selected.Scan(r.PathValue("event")) == nil && selected.Valid
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	var authenticated, scoped bool
	var raw json.RawMessage
	var archiveOrganization, archiveProject pgtype.Int8
	err := p.db.QueryRow(r.Context(), projectEventDetailSQL, session.accountID, session.passwordVersion[:], token,
		glitchTipEventScopes, orgID, orgSlug, r.PathValue("project"), selected, selected.Bytes[6]>>4 == 7,
	).Scan(&authenticated, &scoped, &raw, &archiveOrganization, &archiveProject)
	if err == nil && authenticated && scoped && idValid && len(raw) == 0 && selected.Bytes[6]>>4 == 7 &&
		archiveOrganization.Valid && archiveProject.Valid {
		// The UUID locates the row in the organization's archive. Projection checks
		// that its current issue belongs to the requested project before returning it.
		raw, err = p.archivedIssueEventDocument(r.Context(), archiveOrganization.Int64, archiveProject.Int64,
			0, r.PathValue("event"), false)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
	}
	switch {
	case err != nil:
		readError(w, r, "read project event detail", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !idValid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid event ID.")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden,
			projectEventScopeError)
	case len(raw) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		writeProjectEventDetail(w, r, raw)
	}
}

func writeProjectEventDetail(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	var row projectEventRow
	if err := json.Unmarshal(raw, &row); err != nil {
		readError(w, r, "decode project event detail", err)
		return
	}
	_ = json.NewEncoder(w).Encode(row.detailDocument())
}

func (r projectEventRow) document() map[string]any {
	kind := "default"
	switch r.Kind {
	case glitchTipV7Error:
		kind = "error"
	case glitchTipV7CSP:
		kind = "csp"
	}
	message := any(r.Title)
	if value := r.Payload["message"]; len(value) != 0 {
		message = value
	}
	metadata := any(map[string]string{"title": r.Title})
	if value := r.Payload["metadata"]; len(value) != 0 {
		metadata = value
	}
	millis, _ := strconv.ParseInt(r.ID[:12], 16, 64)
	received := time.UnixMilli(millis).UTC()
	dateReceived := received.Format(time.RFC3339)
	if received.Nanosecond() != 0 {
		dateReceived = received.Format("2006-01-02T15:04:05.000Z")
	}
	return map[string]any{
		"id": r.ID, "eventID": r.EventID, "projectID": r.ProjectID, "groupID": r.GroupID,
		"dateCreated": r.DateCreated, "dateReceived": dateReceived, "title": r.Title,
		"culprit": r.Culprit, "type": kind, "message": message, "metadata": metadata,
		"platform": r.Payload["platform"], "errors": r.Payload["errors"], "dist": nil,
		"packages": r.Payload["modules"], "tags": r.Tags, "entries": projectEventEntries(r.Payload),
		"contexts": r.Payload["contexts"], "context": r.Payload["extra"], "user": r.Payload["user"], "sdk": r.Payload["sdk"],
	}
}

func (r projectEventRow) detailDocument() map[string]any {
	document := r.document()
	document["contexts"] = normalizedSDKDetailContexts(r.Payload["contexts"])
	document["userReport"] = r.UserReport
	document["previousEventID"] = r.PreviousEventID
	document["nextEventID"] = r.NextEventID
	return document
}
