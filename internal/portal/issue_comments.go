package portal

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type issueComment struct {
	ID        int64
	Author    string
	Text      string
	CreatedAt time.Time
}

func (s *nativeStore) issueComments(ctx context.Context, projectID, issueID int64) ([]issueComment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT c.id, c.author, c.body, c.created_at
		FROM issue_comments c JOIN issues i ON i.id = c.issue_id
		WHERE i.project_id = $1 AND i.id = $2 ORDER BY c.created_at DESC, c.id DESC`, projectID, issueID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[issueComment])
}

func (s *glitchTipV7Store) issueComments(ctx context.Context, projectID, issueID int64) ([]issueComment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT c.id, COALESCE(u.email, 'Deleted user'), COALESCE(c.text, ''), c.created
		FROM issue_events_comment c JOIN issue_events_issue i ON i.id = c.issue_id
		LEFT JOIN users_user u ON u.id = c.user_id
		WHERE i.project_id = $1 AND i.id = $2 AND NOT i.is_deleted ORDER BY c.created DESC, c.id DESC`, projectID, issueID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[issueComment])
}

func (s *nativeStore) addIssueComment(ctx context.Context, projectID, issueID int64, body string) error {
	var id int64
	return s.db.QueryRow(ctx, `
		INSERT INTO issue_comments (issue_id, author, body)
		SELECT i.id, 'Operator', $3 FROM issues i WHERE i.project_id = $1 AND i.id = $2
		RETURNING id`, projectID, issueID, body).Scan(&id)
}

func (s *glitchTipV7Store) addIssueComment(ctx context.Context, projectID, issueID int64, body string) error {
	var id int64
	return s.db.QueryRow(ctx, `
		INSERT INTO issue_events_comment (issue_id, user_id, text, created)
		SELECT $3, u.id, $4, CURRENT_TIMESTAMP `+glitchTipProjectMemberScope+`
			AND EXISTS (SELECT 1 FROM issue_events_issue i WHERE i.project_id = p.id AND i.id = $3 AND NOT i.is_deleted)
		RETURNING id`, projectID, s.operatorEmail, issueID, body).Scan(&id)
}

func (p *portal) addIssueComment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["text"]) != 1 {
		http.Error(w, "Enter a comment", http.StatusBadRequest)
		return
	}
	body := r.PostForm.Get("text")
	if strings.TrimSpace(body) == "" || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		http.Error(w, "Enter a comment", http.StatusBadRequest)
		return
	}
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	if err := p.projectEditor.addIssueComment(r.Context(), projectID, issueID, body); err != nil {
		readError(w, r, "add issue comment", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10)+"/issues/"+strconv.FormatInt(issueID, 10), http.StatusSeeOther)
}
