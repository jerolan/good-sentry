package portal

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type releaseDeployment struct {
	ID          int64
	Environment string
	URL         string
	StartedAt   *time.Time
	FinishedAt  *time.Time
}

func (d releaseDeployment) Link() string {
	target, err := url.ParseRequestURI(d.URL)
	if err == nil && target.Hostname() != "" && target.User == nil && (target.Scheme == "http" || target.Scheme == "https") {
		return d.URL
	}
	return ""
}

func (s *nativeStore) releaseDeployments(ctx context.Context, projectID int64, version string) ([]releaseDeployment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT d.id, d.environment, d.url, d.started_at, d.finished_at FROM release_deploys d
		JOIN releases r ON r.id = d.release_id
		JOIN release_projects rp ON rp.release_id = r.id
		JOIN projects p ON p.id = rp.project_id AND p.organization_id = r.organization_id
		WHERE p.id = $1 AND r.version = $2 ORDER BY d.created_at DESC, d.id DESC`, projectID, version)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[releaseDeployment])
}

func (s *glitchTipV7Store) releaseDeployments(ctx context.Context, projectID int64, version string) ([]releaseDeployment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT d.id, d.environment, d.url, d.date_started, d.date_finished FROM releases_deploy d
		JOIN releases_release r ON r.id = d.release_id
		JOIN releases_release_projects rp ON rp.release_id = r.id
		JOIN projects_project p ON p.id = rp.project_id AND p.organization_id = r.organization_id
		WHERE p.id = $1 AND r.version = $2 ORDER BY d.created DESC, d.id DESC`, projectID, version)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[releaseDeployment])
}

func (s *nativeStore) createDeployment(ctx context.Context, projectID int64, version string, deploy releaseDeployment) error {
	var id int64
	return s.db.QueryRow(ctx, `
		INSERT INTO release_deploys (release_id, environment, url, started_at, finished_at)
		SELECT r.id, $3, $4, $5, $6 FROM releases r
		JOIN release_projects rp ON rp.release_id = r.id
		JOIN projects p ON p.id = rp.project_id AND p.organization_id = r.organization_id
		WHERE p.id = $1 AND r.version = $2 RETURNING id`,
		projectID, version, deploy.Environment, deploy.URL, deploy.StartedAt, deploy.FinishedAt).Scan(&id)
}

func (s *glitchTipV7Store) createDeployment(ctx context.Context, projectID int64, version string, deploy releaseDeployment) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var releaseID int64
		if err := tx.QueryRow(ctx, `
			SELECT r.id FROM releases_release r JOIN releases_release_projects rp ON r.id = rp.release_id
			WHERE rp.project_id = $1 AND r.version = $3 AND EXISTS (
				SELECT 1 `+glitchTipProjectMemberScope+` AND p.organization_id = r.organization_id
			) FOR UPDATE OF r`, projectID, s.operatorEmail, version).Scan(&releaseID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO releases_deploy (release_id, environment, url, date_started, date_finished, created)
			VALUES ($1, $2, $3, $4, $5, now())`,
			releaseID, deploy.Environment, deploy.URL, deploy.StartedAt, deploy.FinishedAt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE releases_release SET deploy_count = deploy_count + 1 WHERE id = $1", releaseID)
		return err
	})
}

func parseDeployTime(input string) (*time.Time, error) {
	if input == "" {
		return nil, nil
	}
	value, err := time.Parse("2006-01-02T15:04:05", input)
	if err != nil {
		value, err = time.Parse("2006-01-02T15:04", input)
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func (p *portal) createDeployment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid deployment form", http.StatusBadRequest)
		return
	}
	version := r.PostForm.Get("version")
	deploy := releaseDeployment{
		Environment: strings.TrimSpace(r.PostForm.Get("environment")),
		URL:         strings.TrimSpace(r.PostForm.Get("url")),
	}
	if strings.TrimSpace(version) == "" || !validReleaseMetadata(version) ||
		deploy.Environment == "" || !validReleaseMetadata(deploy.Environment) || utf8.RuneCountInString(deploy.Environment) > 64 {
		http.Error(w, "Enter a release version and an environment of up to 64 characters", http.StatusBadRequest)
		return
	}
	if deploy.URL != "" && (utf8.RuneCountInString(deploy.URL) > 200 || deploy.Link() == "") {
		http.Error(w, "Enter an HTTP or HTTPS deployment URL of up to 200 characters", http.StatusBadRequest)
		return
	}
	started, startErr := parseDeployTime(r.PostForm.Get("date_started"))
	finished, finishErr := parseDeployTime(r.PostForm.Get("date_finished"))
	if startErr != nil || finishErr != nil {
		http.Error(w, "Enter deployment times in UTC", http.StatusBadRequest)
		return
	}
	deploy.StartedAt, deploy.FinishedAt = started, finished
	projectID := positiveID(r.PathValue("project"))
	if err := p.projectEditor.createDeployment(r.Context(), projectID, version, deploy); err != nil {
		readError(w, r, "register deployment", err)
		return
	}
	http.Redirect(w, r, releaseDetailPath(projectID, version), http.StatusSeeOther)
}
