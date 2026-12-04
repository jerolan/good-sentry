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

var issueStatusOptions = [...]issueStatus{issueUnresolved, issueResolved, issueIgnored}

func parseIssueStatus(code string) (issueStatus, bool) {
	for _, status := range issueStatusOptions {
		if status.Code() == code {
			return status, true
		}
	}
	return issueUnresolved, false
}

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
const glitchTipProjectMembers = `
	FROM projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
	JOIN users_user u ON u.id = m.user_id
	WHERE p.id = $1 AND NOT p.is_deleted AND NOT o.is_deleted
		AND u.is_active AND m.role IN (0, 1, 2, 3)`

const glitchTipProjectMemberScope = glitchTipProjectMembers + " AND u.email = $2"

func (s *glitchTipV7Store) hasProjectOperatorMembership(ctx context.Context, projectID int64) (bool, error) {
	var allowed bool
	err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 "+glitchTipProjectMemberScope+")",
		projectID, s.operatorEmail).Scan(&allowed)
	return allowed, err
}

func (s *glitchTipV7Store) setIssueStatus(ctx context.Context, projectID, issueID int64, status issueStatus) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var updatedID int64
		if err := tx.QueryRow(ctx, `
			UPDATE issue_events_issueindex x SET status = $4
			FROM issue_events_issue i
			WHERE x.issue_id = i.id AND i.project_id = $1 AND i.id = $3 AND NOT i.is_deleted
				AND EXISTS (SELECT 1 `+glitchTipProjectMemberScope+` AND p.organization_id = x.organization_id)
			RETURNING x.issue_id`, projectID, s.operatorEmail, issueID, status).Scan(&updatedID); err != nil {
			return err
		}
		if status == issueResolved {
			return nil
		}
		_, err := tx.Exec(ctx, `
			UPDATE issue_events_issue SET resolved_in_release_id = NULL
			WHERE project_id = $1 AND id = $2 AND NOT is_deleted`, projectID, updatedID)
		return err
	})
}

func (p *portal) setIssueStatus(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid issue status form", http.StatusBadRequest)
		return
	}
	status, valid := parseIssueStatus(r.PostForm.Get("status"))
	if !valid {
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

// changeAccountIssueStatus applies the same mutation as the issue update API.
func (p *portal) changeAccountIssueStatus(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm["status"]) != 1 {
		http.Error(w, "Invalid issue status form", http.StatusBadRequest)
		return
	}
	value := r.PostForm.Get("status")
	nextRelease := value == "resolvedInNextRelease"
	if nextRelease {
		value = "resolved"
	}
	status, valid := parseIssueStatus(value)
	if !valid {
		http.Error(w, "Invalid issue status", http.StatusBadRequest)
		return
	}
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	arguments := []any{session.accountID, session.passwordVersion[:], "", glitchTipEventWriteScopes,
		false, 0, "", issueID}

	ctx := r.Context()
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var authenticated, scoped, organizationVisible, issueVisible bool
		var lockedProject int64
		if err := tx.QueryRow(ctx, issueRecordStatusLockSQL, append(arguments, true)...).
			Scan(&authenticated, &scoped, &organizationVisible, &issueVisible, &lockedProject); err != nil {
			return err
		}
		if !issueVisible || lockedProject != projectID || projectID == 0 {
			return pgx.ErrNoRows
		}

		var written, targetMissing bool
		if err := tx.QueryRow(ctx, issueRecordStatusWriteSQL, append(arguments, projectID, status, "", nextRelease)...).
			Scan(&authenticated, &scoped, &organizationVisible, &written, &targetMissing); err != nil {
			return err
		}
		if !written {
			return pgx.ErrNoRows
		}
		return nil
	})
	if err != nil {
		readError(w, r, "update signed-in issue status", err)
		return
	}
	path := "/projects/" + strconv.FormatInt(projectID, 10) + "/issues/" + strconv.FormatInt(issueID, 10)
	http.Redirect(w, r, path+"#issue-status-heading", http.StatusSeeOther)
}
