package portal

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

type issueStatus int16

const (
	issueUnresolved issueStatus = iota
	issueResolved
	issueIgnored
)

func (s issueStatus) Code() string {
	switch s {
	case issueUnresolved:
		return "unresolved"
	case issueResolved:
		return "resolved"
	case issueIgnored:
		return "ignored"
	default:
		return "unknown"
	}
}

func (s issueStatus) Label() string {
	switch s {
	case issueUnresolved:
		return "Unresolved"
	case issueResolved:
		return "Resolved"
	case issueIgnored:
		return "Ignored"
	default:
		return "Unknown"
	}
}

func (s *nativeStore) hasProjectOperatorMembership(context.Context, int64) (bool, error) {
	return true, nil
}

func (s *nativeStore) setIssueStatus(ctx context.Context, projectID, issueID int64, status issueStatus) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE issues SET status = $3 WHERE project_id = $1 AND id = $2 RETURNING id`,
		projectID, issueID, status).Scan(&id)
}

// These actions require a live organization membership for the configured operator.
const glitchTipProjectMemberScope = `
	FROM projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
	JOIN users_user u ON u.id = m.user_id
	WHERE p.id = $1 AND NOT p.is_deleted AND NOT o.is_deleted
		AND u.email = $2 AND u.is_active AND m.role IN (0, 1, 2, 3)`

func (s *glitchTipV7Store) hasProjectOperatorMembership(ctx context.Context, projectID int64) (bool, error) {
	var allowed bool
	err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 "+glitchTipProjectMemberScope+")",
		projectID, s.operatorEmail).Scan(&allowed)
	return allowed, err
}

func (s *glitchTipV7Store) setIssueStatus(ctx context.Context, projectID, issueID int64, status issueStatus) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var organizationID int64
		if err := tx.QueryRow(ctx, "SELECT p.organization_id "+glitchTipProjectMemberScope+" FOR UPDATE OF p",
			projectID, s.operatorEmail).Scan(&organizationID); err != nil {
			return err
		}
		if status != issueResolved {
			if _, err := tx.Exec(ctx, `
				UPDATE issue_events_issue SET resolved_in_release_id = NULL
				WHERE project_id = $1 AND id = $2 AND NOT is_deleted`, projectID, issueID); err != nil {
				return err
			}
		}
		var updatedID int64
		return tx.QueryRow(ctx, `
			UPDATE issue_events_issueindex x SET status = $4
			FROM issue_events_issue i
			WHERE x.issue_id = i.id AND x.organization_id = $3
				AND i.project_id = $1 AND i.id = $2 AND NOT i.is_deleted
			RETURNING x.issue_id`, projectID, issueID, organizationID, status).Scan(&updatedID)
	})
}

func (p *portal) setIssueStatus(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid issue status form", http.StatusBadRequest)
		return
	}
	var status issueStatus
	switch r.PostForm.Get("status") {
	case "unresolved":
		status = issueUnresolved
	case "resolved":
		status = issueResolved
	case "ignored":
		status = issueIgnored
	default:
		http.Error(w, "Invalid issue status", http.StatusBadRequest)
		return
	}
	projectID := positiveID(r.PathValue("project"))
	issueID := positiveID(r.PathValue("issue"))
	if err := p.projectEditor.setIssueStatus(r.Context(), projectID, issueID, status); err != nil {
		readError(w, r, "update issue status", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10)+"/issues/"+strconv.FormatInt(issueID, 10), http.StatusSeeOther)
}
