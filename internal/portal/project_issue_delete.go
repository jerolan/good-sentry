package portal

import (
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

// The reference cleans up in batches of 1000. The browser route handles one
// bounded batch per relation in a transaction so partial deletion cannot escape.
const projectIssueDeleteBatchLimit = 1000

var errIssueDeleteBatchLimit = errors.New("selected issues exceed the inline deletion limit")

var issueDeletionRelations = []struct {
	table       string
	partitioned bool
}{
	{"issue_events_issueevent", true},
	{"issue_events_issueaggregate", true},
	{"issue_events_issuetag", true},
	{"issue_events_issueindex", true},
	{"alerts_notification_issues", false},
	{"issue_events_issuehash", false},
	{"issue_events_comment", false},
	{"issue_events_userreport", false},
}

func (p *portal) deleteSelectedProjectIssues(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}

	values := r.URL.Query()["id"]
	ids, valid := parseProjectIssueIDs(values)
	if !valid || len(ids) == 0 || len(ids) > projectStatusSelectionLimit || slices.Min(ids) <= 0 {
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Select between 1 and 50 issues to delete.")
		return
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)

	ctx := r.Context()
	projectID := positiveID(r.PathValue("project"))
	project, err := p.project(ctx, projectID)
	if err != nil {
		readError(w, r, "read project for selected issue deletion", err)
		return
	}

	err = pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		// Coordinate with capture and merge, and bound waits on other writers.
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '2s'; SET LOCAL statement_timeout = '3s'"); err != nil {
			return err
		}
		var authenticated, scoped, visible bool
		var lockedProject int64
		if err := tx.QueryRow(ctx, projectIssueBulkStatusLockSQL, session.accountID, session.passwordVersion[:],
			"", glitchTipEventWriteScopes, project.OrganizationID, "", project.Slug, true).
			Scan(&authenticated, &scoped, &visible, &lockedProject); err != nil {
			return err
		}
		if !authenticated || !scoped || !visible || lockedProject != projectID {
			return pgx.ErrNoRows
		}

		rows, err := tx.Query(ctx, `
			SELECT id FROM issue_events_issue WHERE project_id = $1 AND id = ANY($2) AND NOT is_deleted
			ORDER BY id FOR UPDATE`, projectID, ids)
		if err != nil {
			return err
		}
		selected, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if !slices.Equal(ids, selected) {
			return pgx.ErrNoRows
		}

		// Table names and predicates are fixed. Include the partition key
		// where available to limit cleanup to this project's organization.
		for _, relation := range issueDeletionRelations {
			predicate := " WHERE issue_id = ANY($1)"
			args := []any{ids}
			if relation.partitioned {
				predicate += " AND organization_id = $2"
				args = append(args, project.OrganizationID)
			}

			var size int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM (SELECT 1 FROM "+relation.table+predicate+
				" LIMIT 1001) bounded", args...).Scan(&size); err != nil {
				return err
			}
			if size > projectIssueDeleteBatchLimit {
				return errIssueDeleteBatchLimit
			}
			if size != 0 {
				if _, err := tx.Exec(ctx, "DELETE FROM "+relation.table+predicate, args...); err != nil {
					return err
				}
			}
		}

		_, err = tx.Exec(ctx, "DELETE FROM issue_events_issue WHERE project_id = $1 AND id = ANY($2)", projectID, ids)
		return err
	})
	switch {
	case errors.Is(err, errIssueDeleteBatchLimit):
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "This selection has too much history to delete here. Try fewer issues.")
	case errors.Is(err, pgx.ErrNoRows):
		writeGlitchTipAPIError(w, http.StatusNotFound, "The selection changed. Reload the issue list and select again.")
	case err != nil:
		readError(w, r, "delete selected project issues", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
