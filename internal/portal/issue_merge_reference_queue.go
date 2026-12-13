package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// django-vtasks writes small, unkeyed tasks as JSON with func first. Keep
// compressed, keyed and unrelated jobs available to their handlers.
const referenceIssueMergeTaskPrefix = `{"func":"` + issueMergeTaskFunction + `",`
const referenceIssueMergeLookupSQL = `
	SELECT id::text, data FROM db_queuedtask
	WHERE queue = 'default' AND status = 'QUEUED' AND unique_key IS NULL
		AND (run_after IS NULL OR run_after <= now())
		AND (NULLIF($1, '')::uuid IS NULL OR id > NULLIF($1, '')::uuid)
		AND octet_length(data) <= $3
		AND substring(data FOR octet_length($2::bytea)) = $2
	ORDER BY id
	LIMIT 16 FOR UPDATE SKIP LOCKED
`

type referenceIssueMergeRow struct {
	id   string
	data []byte
}

func runReferenceIssueMergeTask(ctx context.Context, tx pgx.Tx, cursor *string) error {
	rows, err := tx.Query(ctx, referenceIssueMergeLookupSQL, *cursor, []byte(referenceIssueMergeTaskPrefix), maxResolutionBytes)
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
		if resolution, ok := readProjectResolution(job.data); ok {
			return continueProjectResolution(ctx, tx, job.id, resolution)
		}
		if len(job.data) > 1024 {
			continue
		}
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
			task.Filters.IDs, task.Update.Merge, projectIssueMergeEventLimit, task.prior).Scan(&visible, &overLimit); err != nil {
			return err
		}
		if !visible || overLimit {
			continue
		}
		if _, err := tx.Exec(ctx, "DELETE FROM db_queuedtask WHERE id = $1::uuid", job.id); err != nil {
			return err
		}
		slog.InfoContext(ctx, "completed issue merge continuation", "task_id", job.id)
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

	requested := input.Filters.IDs
	selected := input.ExcludeIDs
	if input.Organization == "" || input.UserID <= 0 || len(requested) < 2 || len(requested) > projectStatusSelectionLimit ||
		len(selected) < 2 || len(selected) > len(requested) || len(input.Filters.Projects) > 1 ||
		input.Filters.Start != nil || input.Filters.End != nil || input.Filters.Environment != nil ||
		input.Update.Status != nil || input.Update.StatusDetails != nil || input.Update.AssignedTo != nil ||
		slices.Min(requested) <= 0 || input.MaxID != slices.Max(selected) || input.Update.Merge != input.MaxID {
		return issueMergeTaskInput{}, false
	}
	var prior *issueStatus
	if input.Filters.Query == nil {
		if !slices.Equal(slices.Sorted(slices.Values(requested)), slices.Sorted(slices.Values(selected))) {
			return issueMergeTaskInput{}, false
		}
	} else {
		value, statusOnly := strings.CutPrefix(*input.Filters.Query, "is:")
		status, known := parseIssueStatus(value)
		if !statusOnly || !known || len(input.Filters.Projects) != 1 || input.Filters.Projects[0] <= 0 {
			return issueMergeTaskInput{}, false
		}
		for _, id := range selected {
			if !slices.Contains(requested, id) {
				return issueMergeTaskInput{}, false
			}
		}
		prior = &status
	}
	return issueMergeTaskInput{
		Organization: input.Organization, UserID: input.UserID,
		Filters: issueMergeFilters{IDs: selected, Projects: input.Filters.Projects},
		Update:  input.Update.issueMergeUpdate, ExcludeIDs: selected, MaxID: input.MaxID,
		prior: prior,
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
