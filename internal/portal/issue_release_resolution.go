package portal

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *nativeStore) resolveIssueInRelease(ctx context.Context, projectID, issueID int64, version string) error {
	var updated int64
	return s.db.QueryRow(ctx, `
		UPDATE issues i SET status = $4, resolved_in_release_id = r.id
		FROM projects p JOIN release_projects rp ON rp.project_id = p.id
		JOIN releases r ON r.id = rp.release_id AND r.organization_id = p.organization_id
		WHERE p.id = $1 AND i.project_id = p.id AND i.id = $2 AND r.version = $3
		RETURNING i.id`, projectID, issueID, version, issueResolved).Scan(&updated)
}

func (s *glitchTipV7Store) resolveIssueInRelease(ctx context.Context, projectID, issueID int64, version string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var updated int64
		return tx.QueryRow(ctx, `
			WITH chosen AS (
				SELECT r.id, r.organization_id FROM releases_release r
				JOIN releases_release_projects rp ON rp.release_id = r.id
				WHERE rp.project_id = $1 AND r.version = $4 AND EXISTS (
					SELECT 1 `+glitchTipProjectMemberScope+` AND p.organization_id = r.organization_id
				)
				FOR KEY SHARE OF r
			), resolved AS (
				-- Match the ingest transaction's index-before-issue update order.
				UPDATE issue_events_issueindex x SET status = $5
				FROM issue_events_issue i, chosen
				WHERE i.project_id = $1 AND i.id = $3 AND NOT i.is_deleted
					AND x.issue_id = i.id AND x.organization_id = chosen.organization_id
				RETURNING x.issue_id, chosen.id AS release_id
			)
			UPDATE issue_events_issue i SET resolved_in_release_id = resolved.release_id
			FROM resolved WHERE i.id = resolved.issue_id
			RETURNING i.id`, projectID, s.operatorEmail, issueID, version, issueResolved).Scan(&updated)
	})
}

func (p *portal) resolveIssueInRelease(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil || len(r.PostForm["version"]) != 1 {
		http.Error(w, "Select a release", http.StatusBadRequest)
		return
	}
	version := r.PostForm.Get("version")
	if strings.TrimSpace(version) == "" || !validReleaseMetadata(version) {
		http.Error(w, "Select a valid release", http.StatusBadRequest)
		return
	}
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	if err := p.projectEditor.resolveIssueInRelease(r.Context(), projectID, issueID, version); err != nil {
		readError(w, r, "resolve issue in release", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10)+"/issues/"+strconv.FormatInt(issueID, 10), http.StatusSeeOther)
}
