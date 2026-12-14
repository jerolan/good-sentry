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

var organizationIssueAccessSQL = organizationAPICredentialSQL + `,
visible_organization AS (
	SELECT o.id FROM organizations_ext_organization o
	WHERE NOT o.is_deleted AND (($5::int <> 0 AND o.id = $5) OR ($5 = 0 AND o.slug = $6))
		AND EXISTS (
			SELECT 1 FROM credential c JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
			WHERE c.allowed AND member.organization_id = o.id AND member.role IN (0, 1, 2, 3)
		)
)`

var organizationIssueProjectsSQL = organizationIssueAccessSQL + `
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

// Lock affected projects in a consistent order before changing statuses.
// The second statement rechecks access and issue ownership after waiting.
var organizationIssueLockSQL = organizationIssueAccessSQL + `
SELECT p.id FROM projects_project p
JOIN visible_organization o ON o.id = p.organization_id
WHERE NOT p.is_deleted AND ($7::bigint[] IS NULL OR p.id = ANY($7::bigint[]))
	AND ($8::bigint[] IS NULL OR EXISTS (
	SELECT 1 FROM issue_events_issue i
	WHERE i.project_id = p.id AND NOT i.is_deleted AND i.id = ANY($8::bigint[])
))
ORDER BY p.id FOR UPDATE OF p`

var organizationIssueVisibleProjectsSQL = organizationIssueAccessSQL + `,
visible_project AS (
	SELECT p.id, p.organization_id
	FROM projects_project p JOIN visible_organization o ON o.id = p.organization_id
	WHERE NOT p.is_deleted AND ($7::bigint[] IS NULL OR p.id = ANY($7::bigint[]))
)`

var organizationIssueStatusSQL = organizationIssueVisibleProjectsSQL + issueBulkStatusChangeSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_organization), (SELECT over_limit FROM selection_size)`

// Only queue a search when every condition survives the handoff.
func (input issueBulkStatusInput) canQueueOrganizationResolution() bool {
	search := input.search
	return len(input.projects) > 0 && len(input.ids) == 0 && input.status == issueResolved &&
		search.status != nil && *search.status == issueUnresolved && input.start == nil && input.end == nil &&
		search.level == nil && search.text == "" && len(search.hasTags) == 0 && len(search.tagKeys) == 0
}

func (p *portal) organizationIssueBulkAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	input := readIssueBulkStatus(w, r)
	unfiltered := len(input.projects) == 0 && !input.hasQuery && input.start == nil && input.end == nil && len(input.environments) == 0
	if input.errorCode == 0 && ((len(input.ids) == 0 && unfiltered) || len(input.ids) > projectStatusSelectionLimit) {
		input.errorCode, input.errorText = http.StatusUnprocessableEntity, "Select up to 50 issue IDs or provide filters."
	}

	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	scope := []any{session.accountID, session.passwordVersion[:], token, eventWriteScopes, orgID, slug}
	ctx := r.Context()
	var authenticated, allowed, visible, overLimit, mixed bool
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		if input.errorCode == 0 && input.merge == 0 {
			args := append(scope, input.projects)
			rows, err := tx.Query(ctx, organizationIssueLockSQL, append(args, input.ids)...)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			err = tx.QueryRow(ctx, organizationIssueStatusSQL, input.statusArgs(args, ids)...).
				Scan(&authenticated, &allowed, &visible, &overLimit)
			if err != nil || !overLimit || !input.canQueueOrganizationResolution() {
				return err
			}
			overLimit = false
			return startResolution(ctx, tx, startOrganizationResolutionSQL, args, ids, input.environments, input.search.text)
		}
		var projects []string
		if err := tx.QueryRow(ctx, organizationIssueProjectsSQL, append(scope, input.ids)...).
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
	case errors.Is(err, errResolutionTooLarge):
		writeAPIError(w, http.StatusUnprocessableEntity, "Select fewer projects or environments.")
	case errors.Is(err, errIssueMergePending):
		writeAPIError(w, http.StatusConflict, "A merge is already finishing in this project.")
	case err != nil:
		readError(w, r, "update selected organization issues", err)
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
	case overLimit && input.merge > 0:
		writeIssueMergeEventLimit(w)
	case overLimit:
		writeAPIError(w, http.StatusUnprocessableEntity, "Select at most 50 matching issues.")
	case input.merge > 0:
		writeIssueMergeResult(w, input.merge)
	default:
		writeIssueStatusResult(w, input.status)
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
