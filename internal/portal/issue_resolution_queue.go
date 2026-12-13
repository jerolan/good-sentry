package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	"github.com/jackc/pgx/v5"
)

// A project-wide resolve freezes the upper issue ID at submission. The first
// batch must stay excluded even if a later occurrence has reopened an issue.
type queuedProjectResolution struct {
	Organization string  `json:"organization_slug"`
	UserID       int64   `json:"user_id"`
	MaxID        int64   `json:"max_id"`
	Excluded     []int64 `json:"exclude_ids"`
	Filters      struct {
		Projects     []int64  `json:"project"`
		IDs          []int64  `json:"id"`
		Query        string   `json:"query"`
		Start        *string  `json:"start"`
		End          *string  `json:"end"`
		Environments []string `json:"environment"`
	} `json:"filter_params"`
	Update struct {
		Status   string           `json:"status"`
		Details  *json.RawMessage `json:"status_details"`
		Merge    *int64           `json:"merge"`
		Assignee *json.RawMessage `json:"assigned_to"`
	} `json:"update_params"`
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
	decoder := json.NewDecoder(bytes.NewReader(envelope.Params))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&task) != nil {
		return task, false
	}
	f, u := task.Filters, task.Update
	if task.Organization == "" || task.UserID <= 0 || task.MaxID <= 0 ||
		len(f.Projects) != 1 || f.Projects[0] <= 0 || f.IDs != nil || f.Query != "is:unresolved" ||
		f.Start != nil || f.End != nil || f.Environments != nil || u.Status != "resolved" ||
		u.Details != nil || u.Merge != nil || u.Assignee != nil || len(task.Excluded) != projectStatusSelectionLimit {
		return task, false
	}
	slices.Sort(task.Excluded)
	return task, task.Excluded[0] > 0 && task.Excluded[len(task.Excluded)-1] <= task.MaxID &&
		len(slices.Compact(task.Excluded)) == projectStatusSelectionLimit
}

const resolvePendingIssuesSQL = queuedIssueProjectSQL + `,
pending AS (
	SELECT i.id, p.organization_id
	FROM visible_project p
	JOIN issue_events_issue i ON i.project_id = p.id AND NOT i.is_deleted
	JOIN issue_events_issueindex x ON x.issue_id = i.id AND x.organization_id = p.organization_id
	WHERE i.id <= $4 AND i.id <> ALL($5::bigint[]) AND x.status = $6
	ORDER BY i.id LIMIT $8
), changed AS (
	UPDATE issue_events_issueindex x SET status = $7 FROM pending
	WHERE x.issue_id = pending.id AND x.organization_id = pending.organization_id AND x.status = $6
	RETURNING x.issue_id
)
SELECT EXISTS (SELECT 1 FROM visible_project), count(*) FROM changed`

func continueProjectResolution(ctx context.Context, tx pgx.Tx, id string, task queuedProjectResolution) error {
	var visible bool
	var changed int
	err := tx.QueryRow(ctx, resolvePendingIssuesSQL, task.Filters.Projects[0], task.Organization, task.UserID,
		task.MaxID, task.Excluded, issueUnresolved, issueResolved, projectStatusSelectionLimit).Scan(&visible, &changed)
	if err != nil || !visible || changed == projectStatusSelectionLimit {
		return err
	}
	_, err = tx.Exec(ctx, "DELETE FROM db_queuedtask WHERE id = $1::uuid", id)
	return err
}
