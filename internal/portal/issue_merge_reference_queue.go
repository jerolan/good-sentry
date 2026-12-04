package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5"
)

// django-vtasks writes small, unkeyed tasks as JSON with func first. Keep
// compressed, keyed and unrelated jobs available to the GlitchTip worker.
const referenceIssueMergeTaskPrefix = `{"func":"` + issueMergeTaskFunction + `",`
const referenceIssueMergeLookupSQL = `
	SELECT id::text, data FROM db_queuedtask
	WHERE queue = 'default' AND status = 'QUEUED' AND unique_key IS NULL
		AND (run_after IS NULL OR run_after <= now())
		AND (NULLIF($1, '')::uuid IS NULL OR id > NULLIF($1, '')::uuid)
		AND octet_length(data) <= 1024
		AND substring(data FOR octet_length($2::bytea)) = $2
	ORDER BY id
	LIMIT 16 FOR UPDATE SKIP LOCKED
`

type referenceIssueMergeRow struct {
	id   string
	data []byte
}

func runReferenceIssueMergeTask(ctx context.Context, tx pgx.Tx, cursor *string) error {
	rows, err := tx.Query(ctx, referenceIssueMergeLookupSQL, *cursor, []byte(referenceIssueMergeTaskPrefix))
	if err != nil {
		return err
	}
	jobs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (referenceIssueMergeRow, error) {
		var job referenceIssueMergeRow
		err := row.Scan(&job.id, &job.data)
		return job, err
	})
	if err != nil {
		return err
	}
	if len(jobs) == 0 {
		*cursor = ""
		return nil
	}
	for _, job := range jobs {
		*cursor = job.id
		task, supported := readReferenceIssueMergeTask(job.data)
		if !supported {
			continue
		}
		projectID, err := referenceIssueMergeProject(ctx, tx, task)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		var visible, overLimit bool
		if err := tx.QueryRow(ctx, issueMergeContinuationSQL, projectID, task.Organization, task.UserID,
			task.Filters.IDs, task.Update.Merge, projectIssueMergeEventLimit).Scan(&visible, &overLimit); err != nil {
			return err
		}
		if !visible || overLimit {
			continue
		}
		if _, err := tx.Exec(ctx, "DELETE FROM db_queuedtask WHERE id = $1::uuid", job.id); err != nil {
			return err
		}
		slog.InfoContext(ctx, "completed GlitchTip issue merge continuation", "task_id", job.id)
		return nil
	}
	return nil
}

func readReferenceIssueMergeTask(raw []byte) (issueMergeTaskInput, bool) {
	var envelope struct {
		Function string          `json:"func"`
		Args     []any           `json:"args"`
		Keywords json.RawMessage `json:"kwargs"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Function != issueMergeTaskFunction || len(envelope.Args) != 0 {
		return issueMergeTaskInput{}, false
	}

	var input struct {
		Organization string `json:"organization_slug"`
		UserID       int64  `json:"user_id"`
		Filters      struct {
			issueMergeFilters
			Start       *string   `json:"start"`
			End         *string   `json:"end"`
			Environment *[]string `json:"environment"`
			Query       *string   `json:"query"`
		} `json:"filter_params"`
		Update struct {
			issueMergeUpdate
			Status        *string          `json:"status"`
			StatusDetails *json.RawMessage `json:"status_details"`
			AssignedTo    *string          `json:"assigned_to"`
		} `json:"update_params"`
		ExcludeIDs []int64 `json:"exclude_ids"`
		MaxID      int64   `json:"max_id"`
	}
	decoder := json.NewDecoder(bytes.NewReader(envelope.Keywords))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return issueMergeTaskInput{}, false
	}

	ids := input.Filters.IDs
	if input.Organization == "" || input.UserID <= 0 || len(ids) < 2 || len(ids) > projectStatusSelectionLimit ||
		len(input.Filters.Projects) > 1 || input.Filters.Start != nil || input.Filters.End != nil ||
		input.Filters.Environment != nil || input.Filters.Query != nil ||
		input.Update.Status != nil || input.Update.StatusDetails != nil || input.Update.AssignedTo != nil ||
		slices.Min(ids) <= 0 || input.MaxID != slices.Max(ids) || input.Update.Merge != input.MaxID ||
		!slices.Equal(slices.Sorted(slices.Values(ids)), slices.Sorted(slices.Values(input.ExcludeIDs))) {
		return issueMergeTaskInput{}, false
	}
	return issueMergeTaskInput{
		Organization: input.Organization, UserID: input.UserID,
		Filters: input.Filters.issueMergeFilters, Update: input.Update.issueMergeUpdate,
		ExcludeIDs: input.ExcludeIDs, MaxID: input.MaxID,
	}, true
}

func referenceIssueMergeProject(ctx context.Context, tx pgx.Tx, task issueMergeTaskInput) (int64, error) {
	var boundProject int64
	if len(task.Filters.Projects) == 1 {
		boundProject = task.Filters.Projects[0]
	}
	var projectID int64
	err := tx.QueryRow(ctx, `
		SELECT p.id
		FROM issue_events_issue target
		JOIN projects_project p ON p.id = target.project_id AND NOT p.is_deleted
		JOIN organizations_ext_organization o ON o.id = p.organization_id AND NOT o.is_deleted
		WHERE target.id = $1 AND NOT target.is_deleted AND o.slug = $2
			AND ($3::bigint = 0 OR p.id = $3)
			AND (SELECT count(*) FROM issue_events_issue selected
				WHERE selected.id = ANY($4::bigint[]) AND selected.project_id = p.id) = cardinality($4::bigint[])
	`, task.Update.Merge, task.Organization, boundProject, task.Filters.IDs).Scan(&projectID)
	return projectID, err
}
