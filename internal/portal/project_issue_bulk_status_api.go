package portal

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

const projectIssueBulkStatusPath = "/api/0/projects/{organization}/{project}/issues/{$}"
const glitchTipEventWriteScopes = (1 << 8) | (1 << 9)
const projectStatusSelectionLimit = 50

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
selected AS MATERIALIZED (
	SELECT issue.id, project.organization_id
	FROM issue_events_issue issue
	JOIN visible_project project ON project.id = issue.project_id
	JOIN issue_events_issueindex observed
		ON observed.issue_id = issue.id AND observed.organization_id = project.organization_id
	WHERE project.id = $8 AND NOT issue.is_deleted
		AND ($9::bigint[] IS NULL OR issue.id = ANY($9::bigint[]))
		AND ($11::smallint IS NULL OR observed.status = $11)
	LIMIT CASE WHEN $9::bigint[] IS NULL THEN $12::int + 1 END
), selection_size AS (
	SELECT $9::bigint[] IS NULL AND COUNT(*) > $12::int AS over_limit FROM selected
), updated AS (
	UPDATE issue_events_issueindex observed SET status = $10
	FROM selected
	WHERE observed.issue_id = selected.id AND observed.organization_id = selected.organization_id
		AND NOT (SELECT over_limit FROM selection_size)
		AND ($11::smallint IS NULL OR observed.status = $11)
	RETURNING selected.id
), cleared AS (
	UPDATE issue_events_issue issue SET resolved_in_release_id = NULL
	FROM updated WHERE updated.id = issue.id AND $10::smallint <> 1
	RETURNING issue.id
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_project WHERE id = $8),
	(SELECT over_limit FROM selection_size)
`

type projectIssueBulkStatusInput struct {
	ids       []int64
	status    issueStatus
	prior     *issueStatus
	merge     int64
	errorCode int
	errorText string
}

func readProjectIssueBulkStatus(w http.ResponseWriter, r *http.Request) projectIssueBulkStatusInput {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid query parameters."}
	}
	values := query["id"]
	for key := range query {
		if key != "id" && key != "status" {
			return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity,
				errorText: "Only issue IDs and a status filter are supported here."}
		}
	}
	ids, validIDs := parseProjectIssueIDs(values)
	if !validIDs {
		return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid issue ID."}
	}
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	if len(ids) == 0 {
		for name := range fields {
			if name != "status" && name != "statusDetails" && name != "status_details" {
				return projectIssueBulkStatusInput{errorCode: http.StatusBadRequest, errorText: "Only a status change may omit id"}
			}
		}
	}
	input := projectIssueBulkStatusInput{ids: ids}
	if len(fields) == 1 && fields["merge"] != nil {
		if len(ids) > projectStatusSelectionLimit {
			return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Select at most 50 issues to merge."}
		}

		if string(fields["merge"]) == "true" {
			input.merge = 1
		} else if json.Unmarshal(fields["merge"], &input.merge) != nil || input.merge <= 0 {
			return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Provide a merge flag or a positive merge value."}
		}
	} else {
		var name string
		if len(fields) != 1 || json.Unmarshal(fields["status"], &name) != nil {
			return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Provide an issue status."}
		}
		status, valid := parseBulkIssueStatus(name)
		if !valid {
			return projectIssueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid issue status."}
		}
		input.status = status
	}
	var prior *issueStatus
	if selected := query["status"]; len(selected) > 0 {
		filter, valid := parseBulkIssueStatus(selected[len(selected)-1])
		if !valid {
			return projectIssueBulkStatusInput{errorCode: http.StatusBadRequest, errorText: "Invalid status filter."}
		}
		prior = &filter
	} else if len(ids) == 0 {
		unresolved := issueUnresolved
		prior = &unresolved
	}
	input.prior = prior
	return input
}

func parseProjectIssueIDs(values []string) ([]int64, bool) {
	var ids []int64
	for _, value := range values {
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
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
	var authenticated, allowed, visible, overLimit bool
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
		if input.merge > 0 {
			return tx.QueryRow(ctx, projectIssueMergeSQL,
				append(arguments, projectID, input.ids, input.prior, projectIssueMergeEventLimit)...).
				Scan(&authenticated, &allowed, &visible, &overLimit)
		}
		// Bound the writes for an implicit selection while holding that lock.
		return tx.QueryRow(ctx, projectIssueBulkStatusChangeSQL,
			append(arguments, projectID, input.ids, input.status, input.prior, projectStatusSelectionLimit)...).
			Scan(&authenticated, &allowed, &visible, &overLimit)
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
	case overLimit && input.merge > 0:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "A merge can move at most "+
			strconv.Itoa(projectIssueMergeEventLimit)+" events at a time.")
	case overLimit:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity,
			"Select at most "+strconv.Itoa(projectStatusSelectionLimit)+" matching issues, or provide issue IDs.")
	case input.merge > 0:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": nil, "status_details": nil, "merge": input.merge, "assigned_to": nil,
		})
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": input.status.Code(), "status_details": nil, "merge": nil, "assigned_to": nil,
		})
	}
}
