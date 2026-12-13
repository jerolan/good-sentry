package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const issueMergeQueuePrefix = "goodsentry:issue-merge:"
const issueMergeTaskFunction = "apps.issue_events.tasks.update_issues_task"
const issueMergeQueueExistsSQL = "SELECT to_regclass('db_queuedtask') IS NOT NULL"

var errIssueMergePending = errors.New("an issue merge is finishing in this project")
var errIssueMergeDrainLimit = errors.New("pending issue merge exceeds its remaining event limit")

type issueMergeTaskInput struct {
	Organization string            `json:"organization_slug"`
	UserID       int64             `json:"user_id"`
	Filters      issueMergeFilters `json:"filter_params"`
	Update       issueMergeUpdate  `json:"update_params"`
	ExcludeIDs   []int64           `json:"exclude_ids"`
	MaxID        int64             `json:"max_id"`
	prior        *issueStatus
}

type issueMergeFilters struct {
	IDs      []int64 `json:"id"`
	Projects []int64 `json:"project"`
}

type issueMergeUpdate struct {
	Merge int64 `json:"merge"`
}

func issueMergeQueueKey(projectID int64) string {
	return issueMergeQueuePrefix + strconv.FormatInt(projectID, 10)
}

func mergeSelectedProjectIssues(ctx context.Context, tx pgx.Tx, arguments []any, projectID int64,
	input issueBulkStatusInput, authenticated, allowed, visible, overLimit *bool,
) error {
	var queueAvailable bool
	if err := tx.QueryRow(ctx, issueMergeQueueExistsSQL).Scan(&queueAvailable); err != nil {
		return err
	}
	limit := projectIssueMergeEventLimit
	key := issueMergeQueueKey(projectID)
	if queueAvailable {
		var pending bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM db_queuedtask
				WHERE queue = 'default' AND unique_key = $1 AND status IN ('QUEUED', 'PROCESSING'))
		`, key).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return errIssueMergePending
		}
		limit = projectIssueMergeTotalLimit
	}

	var needsDrain bool
	var target, userID int64
	var ids []int64
	var organization string
	err := tx.QueryRow(ctx, projectIssueMergeSQL,
		append(arguments, projectID, input.ids, input.prior, projectIssueMergeEventLimit, limit)...,
	).Scan(authenticated, allowed, visible, overLimit, &needsDrain, &target, &ids, &userID, &organization)
	if err != nil || *overLimit || !needsDrain {
		return err
	}
	task := issueMergeTaskInput{
		Organization: organization,
		UserID:       userID,
		// The inline selection already applied the status filter. Freeze those
		// IDs on handoff so later status changes cannot add an unselected issue.
		Filters:    issueMergeFilters{IDs: ids, Projects: []int64{projectID}},
		Update:     issueMergeUpdate{Merge: target},
		ExcludeIDs: ids,
		MaxID:      target,
	}
	return enqueueIssueMerge(ctx, tx, key, task)
}

func enqueueIssueMerge(ctx context.Context, tx pgx.Tx, key string, task issueMergeTaskInput) error {
	now := time.Now().UTC()
	data, err := json.Marshal(map[string]any{
		"func": issueMergeTaskFunction, "args": []any{}, "kwargs": task,
		"queue": "default", "priority": 0, "ts": float64(now.UnixMilli()) / 1000,
		"retries": 0, "unique": true, "unique_key": key, "ttl": nil,
		"remove_unique_on_complete": true, "max_rescues": 3, "_rescue_count": 0, "run_after": nil,
	})
	if err != nil {
		return err
	}
	// The pinned PostgreSQL queue accepts uncompressed JSON. Enqueueing is part
	// of the inline merge transaction, so a rollback leaves neither partial work nor a stale task.
	_, err = tx.Exec(ctx, `
		INSERT INTO db_queuedtask (id, queue, unique_key, data, status, created_at, priority)
		VALUES (gen_random_uuid(), 'default', $1, $2, 'QUEUED', $3, 0)
	`, key, data, now)
	return err
}

// RunIssueMergeWorker consumes bounded merge and resolution continuations from either writer.
// Leave unrelated queued jobs available to their handlers.
func RunIssueMergeWorker(ctx context.Context, db *pgxpool.Pool) {
	var queueAvailable bool
	if err := db.QueryRow(ctx, issueMergeQueueExistsSQL).Scan(&queueAvailable); err != nil || !queueAvailable {
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var retryAfter time.Time
	var referenceCursor string
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if now.Before(retryAfter) {
				continue
			}
			work, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := runIssueMergeTask(work, db, &referenceCursor)
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "continue queued issue update", "error", err)
				retryAfter = now.Add(15 * time.Second)
			}
		}
	}
}

func runIssueMergeTask(ctx context.Context, db *pgxpool.Pool, referenceCursor *string) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var id, key string
		var raw []byte
		err := tx.QueryRow(ctx, `
			SELECT id::text, unique_key, data FROM db_queuedtask
			WHERE queue = 'default' AND status = 'QUEUED' AND unique_key LIKE $1
				AND (run_after IS NULL OR run_after <= now()) AND octet_length(data) <= 8192
			ORDER BY priority DESC, created_at, id
			FOR UPDATE SKIP LOCKED LIMIT 1
		`, issueMergeQueuePrefix+"%").Scan(&id, &key, &raw)
		if errors.Is(err, pgx.ErrNoRows) {
			return runReferenceIssueMergeTask(ctx, tx, referenceCursor)
		}
		if err != nil {
			return err
		}
		task, projectID, err := readIssueMergeTask(raw, key)
		if err != nil {
			return err
		}
		var visible, overLimit bool
		if err := tx.QueryRow(ctx, issueMergeContinuationSQL, projectID, task.Organization, task.UserID,
			task.Filters.IDs, task.Update.Merge, projectIssueMergeEventLimit, task.prior).Scan(&visible, &overLimit); err != nil {
			return err
		}
		if overLimit {
			return errIssueMergeDrainLimit
		}
		if !visible {
			slog.InfoContext(ctx, "queued issue merge is no longer applicable", "project_id", projectID)
		}
		// A restart rolls the event move and this acknowledgment back together.
		_, err = tx.Exec(ctx, "DELETE FROM db_queuedtask WHERE id = $1::uuid", id)
		return err
	})
}

func readIssueMergeTask(raw []byte, key string) (issueMergeTaskInput, int64, error) {
	var payload struct {
		Function string              `json:"func"`
		Task     issueMergeTaskInput `json:"kwargs"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return issueMergeTaskInput{}, 0, fmt.Errorf("read queued issue merge: %w", err)
	}
	task := payload.Task
	ids := task.Filters.IDs
	if payload.Function != issueMergeTaskFunction || task.Organization == "" || task.UserID <= 0 ||
		len(task.Filters.Projects) != 1 || task.Filters.Projects[0] <= 0 || len(ids) < 2 ||
		len(ids) > projectStatusSelectionLimit || !slices.Equal(ids, task.ExcludeIDs) ||
		task.MaxID != slices.Max(ids) || task.Update.Merge != task.MaxID || key != issueMergeQueueKey(task.Filters.Projects[0]) {
		return issueMergeTaskInput{}, 0, errors.New("queued issue merge has an unexpected format")
	}
	return task, task.Filters.Projects[0], nil
}

const queuedIssueProjectPrefix = `
WITH visible_project AS MATERIALIZED (
	SELECT p.id, p.organization_id FROM projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	WHERE `

const queuedIssueProjectAccess = ` AND NOT p.is_deleted AND NOT o.is_deleted AND o.slug = $2
		AND EXISTS (
			SELECT 1 FROM organizations_ext_organizationuser member
			JOIN users_user account ON account.id = member.user_id AND account.is_active
			WHERE member.organization_id = o.id AND member.user_id = $3 AND member.role IN (0, 1, 2, 3)
		)
	ORDER BY p.id FOR UPDATE OF p
)`

const queuedIssueProjectSQL = queuedIssueProjectPrefix + "p.id = $1" + queuedIssueProjectAccess

const issueMergeContinuationSQL = queuedIssueProjectSQL + `, merge_plan AS (
	SELECT $1::bigint AS project_id, $4::bigint[] AS issue_ids, $7::smallint AS prior,
		$6::int AS inline_limit, $6::int AS total_limit, $5::bigint AS required_target, ($7::smallint IS NOT NULL) AS require_all
)
` + projectIssueMergeMutationSQL + `
SELECT EXISTS (SELECT 1 FROM target), (SELECT over_limit FROM merge_limits)
`
