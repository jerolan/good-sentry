package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

var errResolutionTooLarge = errors.New("resolution exceeds queue reader size")

const maxResolutionBytes = 4096

// Both the initial batch and its continuation must select the same
// environments, even when the excluded issue is below the maximum ID.
func resolutionEnvironmentSQL(parameter int) string {
	return fmt.Sprintf(`
	AND ($%[1]d::text[] IS NULL OR EXISTS (
		SELECT 1
		FROM issue_events_issuetag tag
		JOIN issue_events_tagkey k ON k.id = tag.tag_key_id
		JOIN issue_events_tagvalue v ON v.id = tag.tag_value_id
		WHERE tag.issue_id = issue.id AND tag.organization_id = project.organization_id
			AND k.key = 'environment' AND v.value = ANY($%[1]d::text[])
	))`, parameter)
}

// A resolution across selected projects freezes the upper issue ID at submission. The first
// batch must stay excluded even if a later occurrence has reopened an issue.
type queuedProjectResolution struct {
	target       issueStatus
	search       issueListQuery
	Organization string  `json:"organization_slug"`
	UserID       int64   `json:"user_id"`
	MaxID        int64   `json:"max_id"`
	Excluded     []int64 `json:"exclude_ids"`
	Filters      struct {
		Projects     []int64    `json:"project"`
		IDs          []int64    `json:"id"`
		Query        string     `json:"query"`
		Start        *time.Time `json:"start"`
		End          *time.Time `json:"end"`
		Environments []string   `json:"environment"`
	} `json:"filter_params"`
	Update struct {
		Release  json.RawMessage  `json:"resolved_in_release_id,omitempty"`
		Status   string           `json:"status"`
		Details  *json.RawMessage `json:"status_details"`
		Merge    *int64           `json:"merge"`
		Assignee *json.RawMessage `json:"assigned_to"`
	} `json:"update_params"`
}

func resolutionSearchSQL(first int) string {
	return issueTagMatchSQL + issueTextSQL(first) + fmt.Sprintf(`
        AND ($%[1]d::smallint IS NULL OR observed.level = $%[1]d)
        AND ($%[2]d::timestamptz IS NULL OR issue.first_seen >= $%[2]d)
        AND ($%[3]d::timestamptz IS NULL OR issue.first_seen <= $%[3]d)
    `, first+4, first+5, first+6)
}

func (q issueListQuery) appendResolutionFilters(args []any, start, end *time.Time) []any {
	return append(args, q.text, q.hasTags, q.tagKeys, q.tagValues, q.level, start, end)
}

func readProjectResolution(data []byte) (queuedProjectResolution, bool) {
	var envelope struct {
		Function string            `json:"func"`
		Args     []json.RawMessage `json:"args"`
		Params   json.RawMessage   `json:"kwargs"`
	}
	var task queuedProjectResolution
	if json.Unmarshal(data, &envelope) != nil || envelope.Function != issueMergeTaskFunction || len(envelope.Args) != 0 {
		return task, false
	}
	// Only an explicit JSON null selects all projects in the organization.
	// Missing and empty selections must fail closed.
	task.Filters.Projects = []int64{}
	decoder := json.NewDecoder(bytes.NewReader(envelope.Params))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&task) != nil {
		return task, false
	}
	f, u := task.Filters, task.Update
	search, valid := parseIssueListQuery(f.Query)
	if !valid || search.status == nil {
		return task, false
	}
	task.search = search
	task.target, valid = parseIssueStatus(u.Status)
	if !valid || !task.target.canQueueFrom(search.status) {
		return task, false
	}
	// Ignoring or reopening clears the release binding. Leave other release changes to their handler.
	if len(u.Release) != 0 && (task.target == issueResolved || string(u.Release) != "null") {
		return task, false
	}
	if task.Organization == "" || task.UserID <= 0 || task.MaxID <= 0 ||
		(f.Projects != nil && (len(f.Projects) == 0 || slices.Min(f.Projects) <= 0)) || f.IDs != nil ||
		(f.Environments != nil && len(f.Environments) == 0) || !validIssueEnvironmentFilters(f.Environments) ||
		u.Details != nil || u.Merge != nil || u.Assignee != nil || len(task.Excluded) != projectStatusSelectionLimit {
		return task, false
	}
	slices.Sort(task.Filters.Projects)
	task.Filters.Projects = slices.Compact(task.Filters.Projects)
	slices.Sort(task.Excluded)
	return task, task.Excluded[0] > 0 && task.Excluded[len(task.Excluded)-1] <= task.MaxID &&
		len(slices.Compact(task.Excluded)) == projectStatusSelectionLimit
}

const queuedResolutionProjectsSQL = queuedIssueProjectPrefix + "($1::bigint[] IS NULL OR p.id = ANY($1::bigint[]))" + queuedIssueProjectAccess

// Each batch must remove its matches from the search so the worker makes progress.
func (status issueStatus) canQueueFrom(prior *issueStatus) bool {
	if prior == nil {
		return false
	}
	if status == issueUnresolved {
		return *prior == issueResolved || *prior == issueIgnored
	}
	return *prior == issueUnresolved && (status == issueResolved || status == issueIgnored)
}

func clearClosedReleaseSQL(parameter int) string {
	return fmt.Sprintf(`), cleared AS (
	UPDATE issue_events_issue issue SET resolved_in_release_id = NULL
	FROM changed WHERE changed.issue_id = issue.id AND $%d::smallint <> %d
		AND issue.resolved_in_release_id IS NOT NULL
`, parameter, issueResolved)
}

var resolvePendingIssuesSQL = queuedResolutionProjectsSQL + ", " + requestedIssueTagsSQL(11) + `,
authorized_scope AS (
	SELECT count(*) > 0 AND ($1::bigint[] IS NULL OR count(*) = cardinality($1::bigint[])) AS allowed
	FROM visible_project
), pending AS (
	SELECT issue.id, project.organization_id
	FROM visible_project project
	JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
	JOIN issue_events_issueindex observed ON observed.issue_id = issue.id AND observed.organization_id = project.organization_id
	WHERE (SELECT allowed FROM authorized_scope)
		AND issue.id <= $4 AND issue.id <> ALL($5::bigint[]) AND observed.status = $6` + resolutionEnvironmentSQL(9) + resolutionSearchSQL(10) + `
	ORDER BY issue.id LIMIT $8
), changed AS (
	UPDATE issue_events_issueindex x SET status = $7 FROM pending
	WHERE x.issue_id = pending.id AND x.organization_id = pending.organization_id AND x.status = $6
	RETURNING x.issue_id
` + clearClosedReleaseSQL(7) + `)
SELECT (SELECT allowed FROM authorized_scope), count(*) FROM changed`

func continueProjectResolution(ctx context.Context, tx pgx.Tx, id string, task queuedProjectResolution) error {
	var visible bool
	var changed int
	args := []any{task.Filters.Projects, task.Organization, task.UserID,
		task.MaxID, task.Excluded, *task.search.status, task.target, projectStatusSelectionLimit, task.Filters.Environments}
	err := tx.QueryRow(ctx, resolvePendingIssuesSQL, task.search.appendResolutionFilters(args, task.Filters.Start, task.Filters.End)...).Scan(&visible, &changed)
	if err != nil || !visible || changed == projectStatusSelectionLimit {
		return err
	}
	_, err = tx.Exec(ctx, "DELETE FROM db_queuedtask WHERE id = $1::uuid", id)
	return err
}

// The caller holds the project locks. Choose the newest matching IDs first so
// the same bounded selection supplies the maximum issue ID for the worker.
var firstResolutionBatchSQL = ", " + requestedIssueTagsSQL(14) + `,
batch AS (
	SELECT issue.id, project.organization_id FROM visible_project project
	JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
	JOIN issue_events_issueindex observed ON observed.issue_id = issue.id AND observed.organization_id = project.organization_id
	WHERE project.id = ANY($8::bigint[]) AND observed.status = $9` + resolutionEnvironmentSQL(12) + resolutionSearchSQL(13) + `
	ORDER BY issue.id DESC LIMIT $10
), changed AS (
	UPDATE issue_events_issueindex x SET status = $11
	FROM batch b
	WHERE x.issue_id = b.id AND x.organization_id = b.organization_id AND x.status = $9
	RETURNING x.issue_id
` + clearClosedReleaseSQL(11) + `)
SELECT o.slug, c.user_id, ARRAY(SELECT issue_id FROM changed ORDER BY issue_id DESC)
FROM visible_project p
JOIN organizations_ext_organization o ON o.id = p.organization_id
JOIN credential c ON c.allowed
WHERE p.id = ANY($8::bigint[]) LIMIT 1`

var startResolutionSQL = projectEventAccessSQL + firstResolutionBatchSQL
var startOrganizationResolutionSQL = organizationIssueVisibleProjectsSQL + firstResolutionBatchSQL

func startResolution(ctx context.Context, tx pgx.Tx, statement string, args []any, projects []int64, input issueBulkStatusInput) error {
	var task queuedProjectResolution
	args = append(args, projects, *input.prior, projectStatusSelectionLimit, input.status, input.environments)
	err := tx.QueryRow(ctx, statement, input.search.appendResolutionFilters(args, input.start, input.end)...).
		Scan(&task.Organization, &task.UserID, &task.Excluded)
	if err != nil || len(task.Excluded) < projectStatusSelectionLimit {
		return err
	}
	task.MaxID = task.Excluded[0]
	task.Filters.Projects = projects
	task.Filters.Query = input.query
	if input.search.status == nil {
		task.Filters.Query = "is:" + input.prior.Code()
		if input.query != "" {
			task.Filters.Query += " " + input.query
		}
	}
	// A relative window must keep the instants selected by the original request.
	task.Filters.Start, task.Filters.End = input.start, input.end
	task.Filters.Environments = input.environments
	task.Update.Status = input.status.Code()
	if input.status != issueResolved {
		task.Update.Release = json.RawMessage("null")
	}
	now := time.Now().UTC()
	// Preserve the function-first envelope used by the queue reader.
	job := struct {
		Function   string                  `json:"func"`
		Args       []any                   `json:"args"`
		Params     queuedProjectResolution `json:"kwargs"`
		Queue      string                  `json:"queue"`
		Timestamp  float64                 `json:"ts"`
		Priority   int                     `json:"priority"`
		Retries    int                     `json:"retries"`
		MaxRescues int                     `json:"max_rescues"`
	}{Function: issueMergeTaskFunction, Args: []any{}, Params: task, Queue: "default", Timestamp: float64(now.UnixMilli()) / 1000, MaxRescues: 3}
	data, err := json.Marshal(job)
	if err != nil {
		return err
	}
	if len(data) > maxResolutionBytes {
		return errResolutionTooLarge
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO db_queuedtask (id, queue, data, status, created_at, priority)
		VALUES (gen_random_uuid(), 'default', $1, 'QUEUED', $2, 0)`, data, now)
	return err
}
