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
		UPDATE issues i SET status = $4, resolved_in_release_id = COALESCE(chosen.id, i.resolved_in_release_id)
		FROM projects p LEFT JOIN LATERAL (
			SELECT r.id FROM releases r JOIN release_projects rp ON rp.release_id = r.id
			WHERE rp.project_id = p.id AND r.organization_id = p.organization_id
				AND ($3 = '' OR r.version = $3)
			ORDER BY r.created_at DESC, r.id DESC LIMIT 1
		) chosen ON true
		WHERE p.id = $1 AND i.project_id = p.id AND i.id = $2 AND ($3 = '' OR chosen.id IS NOT NULL)
		RETURNING i.id`, projectID, issueID, version, issueResolved).Scan(&updated)
}

func (s *glitchTipV7Store) resolveIssueInRelease(ctx context.Context, projectID, issueID int64, version string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var updated int64
		return tx.QueryRow(ctx, `
			WITH project_scope AS (
				SELECT p.id, p.organization_id `+glitchTipProjectMemberScope+`
			), chosen AS (
				SELECT p.organization_id, selected.id
				FROM project_scope p LEFT JOIN LATERAL (
					SELECT r.id FROM releases_release r
					JOIN releases_release_projects rp ON rp.release_id = r.id
					WHERE rp.project_id = p.id AND r.organization_id = p.organization_id
						AND ($4 = '' OR r.version = $4)
					ORDER BY r.created DESC, r.id DESC LIMIT 1
					FOR KEY SHARE OF r
				) selected ON true
				WHERE $4 = '' OR selected.id IS NOT NULL
			), resolved AS (
				-- Match the ingest transaction's index-before-issue update order.
				UPDATE issue_events_issueindex x SET status = $5
				FROM issue_events_issue i, chosen
				WHERE i.project_id = $1 AND i.id = $3 AND NOT i.is_deleted
					AND x.issue_id = i.id AND x.organization_id = chosen.organization_id
				RETURNING x.issue_id, chosen.id AS release_id
			)
			UPDATE issue_events_issue i SET resolved_in_release_id = COALESCE(resolved.release_id, i.resolved_in_release_id)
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
	p.applyIssueResolution(w, r, version)
}

func (p *portal) resolveIssueInNextRelease(w http.ResponseWriter, r *http.Request) {
	p.applyIssueResolution(w, r, "")
}

func (p *portal) applyIssueResolution(w http.ResponseWriter, r *http.Request, version string) {
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	if err := p.projectEditor.resolveIssueInRelease(r.Context(), projectID, issueID, version); err != nil {
		readError(w, r, "resolve issue in release", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10)+"/issues/"+strconv.FormatInt(issueID, 10), http.StatusSeeOther)
}
