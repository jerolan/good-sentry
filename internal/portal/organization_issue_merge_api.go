package portal

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

const organizationIssueMergeScriptPath = "/organization-issue-merge.js"

//go:embed templates/organization-issue-merge.js
var issueSelectionScript string

//go:embed templates/issue-trends.js
var issueTrendScript string

var organizationIssueMergeScript = []byte(issueSelectionScript + "\n" + issueTrendScript)

var organizationIssueMergeProjectsSQL = organizationAPICredentialSQL + `,
visible_organization AS (
	SELECT o.id FROM organizations_ext_organization o
	WHERE NOT o.is_deleted AND (($5::int <> 0 AND o.id = $5) OR ($5 = 0 AND o.slug = $6))
		AND EXISTS (
			SELECT 1 FROM credential c JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
			WHERE c.allowed AND member.organization_id = o.id AND member.role IN (0, 1, 2, 3)
		)
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_organization),
	ARRAY(
		SELECT DISTINCT project.slug
		FROM visible_organization o JOIN projects_project project ON project.organization_id = o.id
		JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
		JOIN issue_events_issueindex observed ON observed.issue_id = issue.id AND observed.organization_id = o.id
		WHERE NOT project.is_deleted AND issue.id = ANY($7::bigint[])
	)
`

func (p *portal) organizationIssueMergeAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	input := readProjectIssueBulkStatus(w, r)
	if input.errorCode == 0 && (input.merge == 0 || input.prior != nil) {
		input.errorCode, input.errorText = http.StatusUnprocessableEntity, "Select issue IDs and provide a merge flag."
	}

	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	scope := []any{session.accountID, session.passwordVersion[:], token, eventWriteScopes, orgID, slug}
	ctx := r.Context()
	var authenticated, allowed, visible, overLimit, mixed bool
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var projects []string
		if err := tx.QueryRow(ctx, organizationIssueMergeProjectsSQL, append(scope, input.ids)...).
			Scan(&authenticated, &allowed, &visible, &projects); err != nil {
			return err
		}
		if input.errorCode != 0 || len(projects) == 0 {
			return nil
		}
		if len(projects) > 1 {
			mixed = true
			return nil
		}

		arguments := append(scope, projects[0])
		var projectID int64
		if err := tx.QueryRow(ctx, projectIssueBulkStatusLockSQL, append(arguments, true)...).
			Scan(&authenticated, &allowed, &visible, &projectID); err != nil || projectID == 0 {
			return err
		}
		return mergeSelectedProjectIssues(ctx, tx, arguments, projectID, input, &authenticated, &allowed, &visible, &overLimit)
	})

	switch {
	case errors.Is(err, errIssueMergePending):
		writeAPIError(w, http.StatusConflict, "A merge is already finishing in this project.")
	case err != nil:
		readError(w, r, "merge selected organization issues", err)
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, issueMergeScopeError)
	case !visible:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	case input.errorCode != 0:
		writeAPIError(w, input.errorCode, input.errorText)
	case mixed:
		writeAPIError(w, http.StatusBadRequest, "Cannot merge issues from different projects")
	case overLimit:
		writeIssueMergeEventLimit(w)
	default:
		writeIssueMergeResult(w, input.merge)
	}
}

const issueMergeScopeError = "Permission denied. This endpoint requires one of ['event:admin', 'event:write']; your token grants none of them."

func writeIssueMergeEventLimit(w http.ResponseWriter) {
	writeAPIError(w, http.StatusUnprocessableEntity, "This issue merge exceeds the supported event limit.")
}

func writeIssueMergeResult(w http.ResponseWriter, merge int64) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": nil, "status_details": nil, "merge": merge, "assigned_to": nil,
	})
}

func serveOrganizationIssueMergeScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write(organizationIssueMergeScript)
}
