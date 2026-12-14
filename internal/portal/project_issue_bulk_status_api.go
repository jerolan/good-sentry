package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const projectIssueBulkStatusPath = "/api/0/projects/{organization}/{project}/issues/{$}"
const eventWriteScopes = (1 << 8) | (1 << 9)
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

var issueBulkStatusChangeSQL = ", " + requestedIssueTagsSQL(17) + `,
selected AS MATERIALIZED (
	SELECT issue.id, project.organization_id
	FROM issue_events_issue issue
	JOIN visible_project project ON project.id = issue.project_id
	JOIN issue_events_issueindex observed
		ON observed.issue_id = issue.id AND observed.organization_id = project.organization_id
	WHERE project.id = ANY($8::bigint[]) AND NOT issue.is_deleted
		AND ($9::bigint[] IS NULL OR issue.id = ANY($9::bigint[]))
		AND ($11::smallint IS NULL OR observed.status = $11)
		AND ($20::smallint IS NULL OR observed.level = $20)
` + issueTagAndTextSQL + `
		AND ($13::timestamptz IS NULL OR issue.first_seen >= $13)
		AND ($14::timestamptz IS NULL OR issue.first_seen <= $14)
		AND ($15::text[] IS NULL OR EXISTS (
			SELECT 1
			FROM issue_events_issuetag tag
			JOIN issue_events_tagkey tag_key ON tag_key.id = tag.tag_key_id
			JOIN issue_events_tagvalue tag_value ON tag_value.id = tag.tag_value_id
			WHERE tag.issue_id = issue.id AND tag.organization_id = project.organization_id
				AND tag_key.key = 'environment' AND tag_value.value = ANY($15::text[])
		))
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
`

var projectIssueBulkStatusChangeSQL = projectEventAccessSQL + issueBulkStatusChangeSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_project WHERE id = ANY($8::bigint[])),
	(SELECT over_limit FROM selection_size)
`

type issueBulkStatusInput struct {
	search       issueListQuery
	hasQuery     bool
	ids          []int64
	projects     []int64
	environments []string
	start, end   *time.Time
	status       issueStatus
	prior        *issueStatus
	merge        int64
	errorCode    int
	errorText    string
}

func (input issueBulkStatusInput) statusArgs(scope []any, lockedProjects []int64) []any {
	return append(scope, lockedProjects, input.ids, input.status, input.prior, projectStatusSelectionLimit,
		input.start, input.end, input.environments, input.search.text, input.search.hasTags,
		input.search.tagKeys, input.search.tagValues, input.search.level)
}

func readIssueBulkStatus(w http.ResponseWriter, r *http.Request) issueBulkStatusInput {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid query parameters."}
	}
	projectRoute := r.PathValue("project") != ""
	projects, validProjects := parseProjectIssueIDs(query["project"])
	if !validProjects || (projectRoute && query.Has("project")) || (!projectRoute && query.Has("status")) {
		return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid issue selection filter."}
	}
	values := query["id"]
	for key := range query {
		if key != "project" && key != "id" && key != "status" && key != "environment" && key != "start" && key != "end" && key != "query" {
			return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity,
				errorText: "Unsupported issue selection filter."}
		}
	}
	ids, validIDs := parseProjectIssueIDs(values)
	if !validIDs {
		return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid issue ID."}
	}
	fields := readAPIFields(w, r, 16<<10)
	if len(ids) == 0 {
		for name := range fields {
			if name != "status" && name != "statusDetails" && name != "status_details" {
				return issueBulkStatusInput{errorCode: http.StatusBadRequest, errorText: "Only a status change may omit id"}
			}
		}
	}
	now := time.Now()
	start, validStart := parseIssueDateBound(query, "start", now)
	end, validEnd := parseIssueDateBound(query, "end", now)
	environments := query["environment"]
	if !validStart || !validEnd || len(query["start"]) > 1 || len(query["end"]) > 1 || !validIssueEnvironmentFilters(environments) {
		return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid first-seen interval or environment."}
	}
	raw := strings.TrimSpace(query.Get("query"))
	search, valid := parseIssueListQuery(raw)
	if !valid || len(query["query"]) > 1 || search.status != nil && query.Has("status") {
		return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid issue selection query."}
	}
	input := issueBulkStatusInput{projects: projects, ids: ids, start: start, end: end, environments: environments, search: search, hasQuery: raw != ""}
	if len(fields) == 1 && fields["merge"] != nil {
		if len(projects) != 0 || start != nil || end != nil || len(environments) != 0 || query.Has("query") {
			return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Search, date and environment filters require a status change."}
		}
		if len(ids) > projectStatusSelectionLimit {
			return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Select at most 50 issues to merge."}
		}

		if string(fields["merge"]) == "true" {
			input.merge = 1
		} else if json.Unmarshal(fields["merge"], &input.merge) != nil || input.merge <= 0 {
			return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Provide a merge flag or a positive merge value."}
		}
	} else {
		var name string
		if len(fields) != 1 || json.Unmarshal(fields["status"], &name) != nil {
			return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Provide an issue status."}
		}
		status, valid := parseBulkIssueStatus(name)
		if !valid {
			return issueBulkStatusInput{errorCode: http.StatusUnprocessableEntity, errorText: "Invalid issue status."}
		}
		input.status = status
	}
	prior := search.status
	if selected := query["status"]; len(selected) > 0 {
		filter, valid := parseBulkIssueStatus(selected[len(selected)-1])
		if !valid {
			return issueBulkStatusInput{errorCode: http.StatusBadRequest, errorText: "Invalid status filter."}
		}
		prior = &filter
	} else if projectRoute && len(ids) == 0 && !input.hasQuery {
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
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	input := readIssueBulkStatus(w, r)
	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	arguments := []any{session.accountID, session.passwordVersion[:], token, eventWriteScopes,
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
			return mergeSelectedProjectIssues(ctx, tx, arguments, projectID, input, &authenticated, &allowed, &visible, &overLimit)
		}
		// Bound the writes for an implicit selection while holding that lock.
		err := tx.QueryRow(ctx, projectIssueBulkStatusChangeSQL,
			input.statusArgs(arguments, []int64{projectID})...).
			Scan(&authenticated, &allowed, &visible, &overLimit)
		if err != nil || !overLimit || input.status != issueResolved || input.prior == nil ||
			*input.prior != issueUnresolved || !input.search.onlyStatusAndText() || input.start != nil || input.end != nil {
			return err
		}
		// The over-limit branch above never writes. Commit the first 50 and
		// their continuation together, or roll back both.
		overLimit = false
		return startResolution(ctx, tx, startResolutionSQL, arguments, []int64{projectID}, input.environments, input.search.text)
	})
	switch {
	case errors.Is(err, errResolutionTooLarge):
		writeAPIError(w, http.StatusUnprocessableEntity, "Select fewer environments or provide issue IDs.")
	case errors.Is(err, errIssueMergePending):
		writeAPIError(w, http.StatusConflict, "A merge is already finishing in this project.")
	case err != nil:
		readError(w, r, "update selected project issue statuses", err)
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, issueMergeScopeError)
	case !visible:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	case input.errorCode != 0:
		writeAPIError(w, input.errorCode, input.errorText)
	case overLimit && input.merge > 0:
		writeIssueMergeEventLimit(w)
	case overLimit:
		writeAPIError(w, http.StatusUnprocessableEntity,
			"Select at most "+strconv.Itoa(projectStatusSelectionLimit)+" matching issues, or provide issue IDs.")
	case input.merge > 0:
		writeIssueMergeResult(w, input.merge)
	default:
		writeIssueStatusResult(w, input.status)
	}
}

func writeIssueStatusResult(w http.ResponseWriter, status issueStatus) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": status.Code(), "status_details": nil, "merge": nil, "assigned_to": nil,
	})
}
