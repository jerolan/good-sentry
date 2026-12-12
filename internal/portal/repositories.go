package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type repository struct {
	ID       int64
	Name     string
	URL      string
	Status   string
	Provider json.RawMessage
}

func (r repository) Link() string {
	target, err := url.ParseRequestURI(r.URL)
	if err == nil && target.Hostname() != "" && target.User == nil && (target.Scheme == "http" || target.Scheme == "https") {
		return r.URL
	}
	return ""
}

func (s *glitchTipV7Store) repositories(ctx context.Context, projectID int64) ([]repository, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.id, r.name, r.url, r.status, r.provider FROM sourcecode_repository r
		JOIN projects_project p ON p.organization_id = r.organization_id
		WHERE p.id = $1 ORDER BY r.created DESC, r.id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[repository])
}

const glitchTipRepositoryWriterScope = glitchTipProjectMemberScope + " AND m.role IN (2, 3)"

func (s *glitchTipV7Store) canRegisterRepository(ctx context.Context, projectID int64) (bool, error) {
	var allowed bool
	err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 "+glitchTipRepositoryWriterScope+")",
		projectID, s.operatorEmail).Scan(&allowed)
	return allowed, err
}

func (s *glitchTipV7Store) createRepository(ctx context.Context, projectID int64, repo repository) error {
	var id int64
	return s.db.QueryRow(ctx, `
		INSERT INTO sourcecode_repository (organization_id, name, url, provider, status, created)
		SELECT p.organization_id, $3, $4, $5, 'active', CURRENT_TIMESTAMP `+glitchTipRepositoryWriterScope+`
		RETURNING id`, projectID, s.operatorEmail, repo.Name, repo.URL, repo.Provider).Scan(&id)
}

func (p *portal) showRepositories(w http.ResponseWriter, r *http.Request) {
	projectID := positiveID(r.PathValue("project"))
	selected, err := p.project(r.Context(), projectID)
	if err != nil {
		readError(w, r, "read project", err)
		return
	}
	items, err := p.repositories(r.Context(), projectID)
	if err != nil {
		readError(w, r, "list repositories", err)
		return
	}
	var canRegister bool
	if p.projectEditor != nil && currentAccountID(r.Context()) == 0 {
		canRegister, err = p.projectEditor.canRegisterRepository(r.Context(), projectID)
		if err != nil {
			readError(w, r, "check repository permissions", err)
			return
		}
	}
	render(w, "repositories", struct {
		Project     project
		Items       []repository
		CanRegister bool
	}{selected, items, canRegister})
}

func (p *portal) createRepository(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid repository form", http.StatusBadRequest)
		return
	}
	repo := repository{Name: r.PostForm.Get("name"), URL: r.PostForm.Get("url"), Provider: json.RawMessage("{}")}
	if strings.TrimSpace(repo.Name) == "" || !validReleaseMetadata(repo.Name) || !validReleaseMetadata(repo.URL) ||
		utf8.RuneCountInString(repo.Name) > 200 || utf8.RuneCountInString(repo.URL) > 200 {
		http.Error(w, "Enter a repository name and an optional URL of up to 200 characters", http.StatusBadRequest)
		return
	}
	if raw := strings.TrimSpace(r.PostForm.Get("provider")); raw != "" {
		var values map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &values) != nil || values == nil {
			http.Error(w, "Provider metadata must be a JSON object", http.StatusBadRequest)
			return
		}
		repo.Provider = json.RawMessage(raw)
	}
	projectID := positiveID(r.PathValue("project"))
	if err := p.projectEditor.createRepository(r.Context(), projectID, repo); err != nil {
		var databaseError *pgconn.PgError
		if errors.As(err, &databaseError) && databaseError.Code == "23505" {
			http.Error(w, "A repository with this name already exists", http.StatusConflict)
		} else {
			readError(w, r, "register repository", err)
		}
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10)+"/repositories", http.StatusSeeOther)
}
