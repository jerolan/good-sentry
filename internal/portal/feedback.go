package portal

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

//go:embed templates/feedback.js
var feedbackWidget string

const feedbackWidgetPath = "/api/embed/error-page/"

type userReport struct {
	EventID  string `json:"event_id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Comments string `json:"comments"`
	Created  time.Time
}

func reportEventID(raw string) string {
	if len(raw) == 36 && raw[8] == '-' && raw[13] == '-' && raw[18] == '-' && raw[23] == '-' {
		raw = strings.ReplaceAll(raw, "-", "")
	}
	if !validEventID(raw) {
		return ""
	}
	return strings.ToLower(raw)
}

func parseUserReport(kind string, raw []byte) (userReport, error) {
	var report userReport
	if kind == "feedback" {
		var payload struct {
			Contexts struct {
				Feedback struct {
					EventID  string `json:"associated_event_id"`
					Name     string `json:"name"`
					Email    string `json:"contact_email"`
					Comments string `json:"message"`
				} `json:"feedback"`
			} `json:"contexts"`
		}
		if json.Unmarshal(raw, &payload) != nil {
			return userReport{}, errInvalidEnvelope
		}
		info := payload.Contexts.Feedback
		report = userReport{EventID: info.EventID, Name: info.Name, Email: info.Email, Comments: info.Comments}
	} else if json.Unmarshal(raw, &report) != nil {
		return userReport{}, errInvalidEnvelope
	}
	if report.EventID == "" {
		report.EventID = randomEventID()
	} else {
		report.EventID = reportEventID(report.EventID)
	}
	if report.EventID == "" || strings.ContainsRune(report.Name+report.Email+report.Comments, 0) {
		return userReport{}, errInvalidEnvelope
	}
	report.Name = truncateText(report.Name, 128)
	report.Email = truncateText(report.Email, 254)
	return report, nil
}

func truncateText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func (s *nativeStore) userReports(ctx context.Context, projectID, issueID int64) ([]userReport, error) {
	rows, err := s.db.Query(ctx, `
		SELECT event_id, name, email, comments, created_at FROM user_reports
		WHERE project_id = $1 AND issue_id = $2
		ORDER BY created_at DESC, event_id`, projectID, issueID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[userReport])
}

func (s *nativeStore) saveUserReport(ctx context.Context, projectID int64, report userReport) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_reports (project_id, event_id, issue_id, name, email, comments)
		VALUES ($1, $2, (
			SELECT issue_id FROM events WHERE project_id = $1 AND id = $2
			AND received_at >= CURRENT_TIMESTAMP - INTERVAL '7 days'
		), $3, $4, $5)
		ON CONFLICT (project_id, event_id) DO NOTHING`,
		projectID, report.EventID, report.Name, report.Email, report.Comments)
	return err
}

func (s *glitchTipV7Store) userReports(ctx context.Context, projectID, issueID int64) ([]userReport, error) {
	rows, err := s.db.Query(ctx, `
		SELECT replace(event_id::text, '-', ''), name, email, comments, created
		FROM issue_events_userreport WHERE project_id = $1 AND issue_id = $2
		ORDER BY created DESC, event_id`, projectID, issueID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[userReport])
}

func (s *glitchTipV7Store) saveUserReport(ctx context.Context, projectID int64, report userReport) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO issue_events_userreport (project_id, event_id, issue_id, name, email, comments, created)
		VALUES ($1, $2::text::uuid, (
			SELECT i.id FROM issue_events_issueevent e
			JOIN issue_events_issue i ON i.id = e.issue_id
			JOIN projects_project p ON p.id = i.project_id AND p.organization_id = e.organization_id
			WHERE p.id = $1 AND e.event_id = $2::text::uuid AND NOT i.is_deleted
				AND e.created >= CURRENT_TIMESTAMP - INTERVAL '7 days'
			ORDER BY e.id DESC LIMIT 1
		), $3, $4, $5, CURRENT_TIMESTAMP)
		ON CONFLICT (project_id, event_id) DO NOTHING`,
		projectID, report.EventID, report.Name, report.Email, report.Comments)
	return err
}

func (p *portal) embedFeedback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	query := r.URL.Query()
	dsn, err := url.Parse(query.Get("dsn"))
	if err != nil || dsn.User == nil {
		http.Error(w, "Invalid DSN", http.StatusUnauthorized)
		return
	}
	projectID := positiveID(strings.TrimPrefix(dsn.Path, "/"))
	_, err = p.authenticateProject(r.Context(), projectID, dsn.User.Username())
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Invalid DSN", http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "authenticate feedback", err)
		return
	}
	eventID := reportEventID(query.Get("eventId"))
	if eventID == "" {
		http.Error(w, "Invalid event ID", http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodGet {
		config := map[string]string{
			"title": "Send feedback", "subtitle": "Tell us what happened.",
			"subtitle2": "", "label_name": "Name", "label_email": "Email",
			"label_comments": "What happened?", "label_close": "Close", "label_submit": "Send feedback",
			"error_generic": "We could not send your feedback.", "error_form_entry": "Check the form and try again.",
			"success_message": "Your feedback was sent.", "name": "", "email": "",
		}
		for field := range config {
			if query.Has(field) {
				config[field] = query.Get(field)
			}
		}
		data, _ := json.Marshal(config)
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Write([]byte(strings.Replace(feedbackWidget, "__CONFIG__", string(data), 1)))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if r.ParseForm() != nil {
		http.Error(w, "Invalid feedback form", http.StatusBadRequest)
		return
	}
	report := userReport{
		EventID: eventID, Name: strings.TrimSpace(r.PostForm.Get("name")),
		Email: strings.TrimSpace(r.PostForm.Get("email")), Comments: strings.TrimSpace(r.PostForm.Get("comments")),
	}
	fields := make(map[string][]string)
	if report.Name == "" || len([]rune(report.Name)) > 128 || strings.ContainsRune(report.Name, 0) {
		fields["name"] = []string{"Enter a name up to 128 characters."}
	}
	address, err := mail.ParseAddress(report.Email)
	if err != nil || address.Address != report.Email || len([]rune(report.Email)) > 75 {
		fields["email"] = []string{"Enter a valid email address up to 75 characters."}
	}
	if report.Comments == "" || strings.ContainsRune(report.Comments, 0) {
		fields["comments"] = []string{"Enter your feedback."}
	}
	if len(fields) != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"errors": fields})
		return
	}
	if err := p.saveUserReport(r.Context(), projectID, report); err != nil {
		readError(w, r, "save feedback", err)
		return
	}
	w.WriteHeader(http.StatusOK)
}
