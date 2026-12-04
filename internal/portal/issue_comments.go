package portal

import (
	"context"
	"errors"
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
	CanManage bool
}

var errCommentModerationDenied = errors.New("comment moderation denied")

const glitchTipCommentMembership = glitchTipProjectMembers + `
		AND (($5::bigint = 0 AND u.email = $2) OR ($5 <> 0 AND u.id = $5))`

const glitchTipCommentActor = "SELECT p.id AS project_id, u.id AS user_id, m.role " + glitchTipCommentMembership
const glitchTipCanManageComment = "(c.user_id = a.user_id OR ($5::bigint = 0 AND a.role IN (2, 3)))"

const issueDiscussionCommentPath = "/projects/{project}/issues/{issue}/discussion/comments"

func (s *nativeStore) issueComments(ctx context.Context, projectID, issueID int64, editable bool) ([]issueComment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT c.id, c.author, c.body, c.created_at, $3::boolean
		FROM issue_comments c JOIN issues i ON i.id = c.issue_id
		WHERE i.project_id = $1 AND i.id = $2 ORDER BY c.created_at DESC, c.id DESC`, projectID, issueID, editable)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[issueComment])
}

func (s *glitchTipV7Store) issueComments(ctx context.Context, projectID, issueID int64, editable bool) ([]issueComment, error) {
	rows, err := s.db.Query(ctx, `
		WITH actor AS (`+glitchTipCommentActor+` AND ($4::boolean OR $5 <> 0))
		SELECT c.id, COALESCE(u.email, 'Deleted user'), COALESCE(c.text, ''), c.created,
			COALESCE(`+glitchTipCanManageComment+`, false)
		FROM issue_events_comment c JOIN issue_events_issue i ON i.id = c.issue_id
		LEFT JOIN users_user u ON u.id = c.user_id
		LEFT JOIN actor a ON a.project_id = i.project_id
		WHERE i.project_id = $1 AND i.id = $3 AND NOT i.is_deleted ORDER BY c.created DESC, c.id DESC`,
		projectID, s.operatorEmail, issueID, editable, currentAccountID(ctx))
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
		SELECT $3, u.id, $4, CURRENT_TIMESTAMP `+glitchTipCommentMembership+`
			AND EXISTS (SELECT 1 FROM issue_events_issue i WHERE i.project_id = p.id AND i.id = $3 AND NOT i.is_deleted)
		RETURNING id`, projectID, s.operatorEmail, issueID, body, currentAccountID(ctx)).Scan(&id)
}

func readIssueCommentBody(w http.ResponseWriter, r *http.Request) (string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	if err := r.ParseForm(); err != nil || len(r.PostForm["text"]) != 1 {
		http.Error(w, "Enter a comment", http.StatusBadRequest)
		return "", false
	}
	body := r.PostForm.Get("text")
	if strings.TrimSpace(body) == "" || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		http.Error(w, "Enter a comment", http.StatusBadRequest)
		return "", false
	}
	return body, true
}

func (p *portal) addIssueComment(w http.ResponseWriter, r *http.Request) {
	body, valid := readIssueCommentBody(w, r)
	if !valid {
		return
	}
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	if err := p.issueCommentEditor(r.Context()).addIssueComment(r.Context(), projectID, issueID, body); err != nil {
		readError(w, r, "add issue comment", err)
		return
	}
	redirectToIssueComments(w, r, projectID, issueID)
}

func (s *nativeStore) changeIssueComment(ctx context.Context, projectID, issueID, commentID int64, body *string) error {
	var id int64
	if body == nil {
		return s.db.QueryRow(ctx, `
			DELETE FROM issue_comments c USING issues i
			WHERE c.issue_id = i.id AND i.project_id = $1 AND i.id = $2 AND c.id = $3
			RETURNING c.id`, projectID, issueID, commentID).Scan(&id)
	}
	return s.db.QueryRow(ctx, `
		UPDATE issue_comments c SET body = $4 FROM issues i
		WHERE c.issue_id = i.id AND i.project_id = $1 AND i.id = $2 AND c.id = $3
		RETURNING c.id`, projectID, issueID, commentID, *body).Scan(&id)
}

func (s *glitchTipV7Store) changeIssueComment(ctx context.Context, projectID, issueID, commentID int64, body *string) error {
	mutation := `DELETE FROM issue_events_comment c USING target t`
	params := []any{projectID, s.operatorEmail, issueID, commentID, currentAccountID(ctx)}
	if body != nil {
		mutation = `UPDATE issue_events_comment c SET text = $6 FROM target t`
		params = append(params, *body)
	}
	var found, permitted, changed bool
	err := s.db.QueryRow(ctx, `
		WITH actor AS (`+glitchTipCommentActor+`), target AS (
			SELECT c.id, `+glitchTipCanManageComment+` AS permitted
			FROM issue_events_comment c JOIN issue_events_issue i ON i.id = c.issue_id
			JOIN actor a ON a.project_id = i.project_id
			WHERE i.id = $3 AND NOT i.is_deleted AND c.id = $4
		), changed AS (
			`+mutation+` WHERE c.id = t.id AND t.permitted RETURNING c.id
		)
		SELECT EXISTS (SELECT 1 FROM target), EXISTS (SELECT 1 FROM target WHERE permitted),
			EXISTS (SELECT 1 FROM changed)`, params...).Scan(&found, &permitted, &changed)
	if err != nil {
		return err
	}
	if !found || (permitted && !changed) {
		return pgx.ErrNoRows
	}
	if !permitted {
		return errCommentModerationDenied
	}
	return nil
}

func (p *portal) editIssueComment(w http.ResponseWriter, r *http.Request) {
	body, valid := readIssueCommentBody(w, r)
	if valid {
		p.moderateIssueComment(w, r, &body)
	}
}

func (p *portal) deleteIssueComment(w http.ResponseWriter, r *http.Request) {
	p.moderateIssueComment(w, r, nil)
}

func (p *portal) moderateIssueComment(w http.ResponseWriter, r *http.Request, body *string) {
	projectID := positiveID(r.PathValue("project"))
	issueID := positiveID(r.PathValue("issue"))
	commentID := positiveID(r.PathValue("comment"))
	err := p.issueCommentEditor(r.Context()).changeIssueComment(r.Context(), projectID, issueID, commentID, body)
	if errors.Is(err, errCommentModerationDenied) {
		message := "Only the author or an organization manager can change this comment"
		if currentAccountID(r.Context()) != 0 {
			message = "Only the author can change this comment"
		}
		http.Error(w, message, http.StatusForbidden)
		return
	}
	if err != nil {
		readError(w, r, "moderate issue comment", err)
		return
	}
	redirectToIssueComments(w, r, projectID, issueID)
}

func (p *portal) issueCommentEditor(ctx context.Context) projectEditor {
	if currentAccountID(ctx) != 0 {
		return p.sharedAccounts
	}
	return p.projectEditor
}

func (p *portal) accountIssueCommentAction(action http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, allowed := p.organizationBrowserSession(w, r); allowed {
			action(w, r)
		}
	}
}

func redirectToIssueComments(w http.ResponseWriter, r *http.Request, projectID, issueID int64) {
	path := "/projects/" + strconv.FormatInt(projectID, 10) + "/issues/" + strconv.FormatInt(issueID, 10)
	if currentAccountID(r.Context()) != 0 {
		path += "#issue-comments"
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}
