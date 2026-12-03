package portal

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

const projectIssueBulkStatusPath = "/api/0/projects/{organization}/{project}/issues/{$}"
const glitchTipEventWriteScopes = (1 << 8) | (1 << 9)

var projectIssueBulkStatusLockSQL = projectEventAccessSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_project),
	COALESCE((
		SELECT project.id
		FROM projects_project project JOIN visible_project visible ON visible.id = project.id
		WHERE $8::boolean
		FOR UPDATE OF project
	), 0)
`

var projectIssueBulkStatusChangeSQL = projectEventAccessSQL + `,
updated AS (
	UPDATE issue_events_issueindex observed SET status = $10
	FROM issue_events_issue issue, visible_project project
	WHERE project.id = $8 AND issue.project_id = project.id AND NOT issue.is_deleted
		AND issue.id = ANY($9::bigint[])
		AND observed.issue_id = issue.id AND observed.organization_id = project.organization_id
		AND ($11::smallint IS NULL OR observed.status = $11)
	RETURNING issue.id
), cleared AS (
	UPDATE issue_events_issue issue SET resolved_in_release_id = NULL
	FROM updated WHERE updated.id = issue.id AND $10::smallint <> 1
	RETURNING issue.id
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_project WHERE id = $8)
`

type projectIssueBulkStatusInput struct {
	ids       []int64
	status    issueStatus
	prior     *issueStatus
	errorCode int
	errorText string
}

func readProjectIssueBulkStatus(w http.ResponseWriter, r *http.Request) projectIssueBulkStatusInput {
	query := r.URL.Query()
	values := query["id"]
	if len(values) == 0 {
		return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Provide one or more issue IDs."}
	}
	for key := range query {
		if key != "id" && key != "status" {
			return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity,
				errorText: "Only an issue ID list and a status filter are supported here."}
		}
	}
	ids := make([]int64, 0, len(values))
	for _, value := range values {
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid issue ID."}
		}
		ids = append(ids, id)
	}
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	var name string
	if len(fields) != 1 || json.Unmarshal(fields["status"], &name) != nil {
		return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Provide an issue status."}
	}
	status, valid := parseBulkIssueStatus(name)
	if !valid {
		return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid issue status."}
	}
	var prior *issueStatus
	if selected := query["status"]; len(selected) > 0 {
		filter, valid := parseBulkIssueStatus(selected[len(selected)-1])
		if !valid {
			return projectIssueBulkStatusInput{errorCode: http.StatusBadRequest, errorText: "Invalid status filter."}
		}
		prior = &filter
	}
	return projectIssueBulkStatusInput{ids: ids, status: status, prior: prior}
}

func parseBulkIssueStatus(name string) (issueStatus, bool) {
	if name == "muted" {
		return issueIgnored, true
	}
	return parseIssueStatus(name)
}

func (p *portal) projectIssueBulkStatusAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	input := readProjectIssueBulkStatus(w, r)
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	arguments := []any{session.accountID, session.passwordVersion[:], token, glitchTipEventWriteScopes,
		orgID, orgSlug, r.PathValue("project")}
	ctx := r.Context()
	var authenticated, allowed, visible bool
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var projectID int64
		if err := tx.QueryRow(ctx, projectIssueBulkStatusLockSQL, append(arguments, input.errorCode == 0)...).
			Scan(&authenticated, &allowed, &visible, &projectID); err != nil {
			return err
		}
		if projectID == 0 {
			return nil
		}
		// The capture writer holds the same row lock while it updates issue status.
		// The mutation query checks actor and project visibility again after the lock.
		return tx.QueryRow(ctx, projectIssueBulkStatusChangeSQL,
			append(arguments, projectID, input.ids, input.status, input.prior)...).
			Scan(&authenticated, &allowed, &visible)
	})
	switch {
	case err != nil:
		readError(w, r, "update selected project issue statuses", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden,
			"Permission denied. This endpoint requires one of ['event:admin', 'event:write']; your token grants none of them.")
	case !visible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case input.errorCode != 0:
		writeGlitchTipAPIError(w, input.errorCode, input.errorText)
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": input.status.Code(), "status_details": nil, "merge": nil, "assigned_to": nil,
		})
	}
}
