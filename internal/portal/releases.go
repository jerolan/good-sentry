package portal

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type projectRelease struct {
	Version   string
	CreatedAt time.Time
}

func (s *nativeStore) projectReleases(ctx context.Context, projectID int64, version string) ([]projectRelease, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.version, r.created_at FROM release_projects rp
		JOIN projects p ON p.id = rp.project_id
		JOIN releases r ON r.id = rp.release_id AND r.organization_id = p.organization_id
		WHERE p.id = $1 AND ($2 = '' OR r.version = $2)
		ORDER BY r.created_at DESC, r.id DESC`, projectID, version)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectRelease])
}

func (s *glitchTipV7Store) projectReleases(ctx context.Context, projectID int64, version string) ([]projectRelease, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.version, r.created FROM releases_release_projects rp
		JOIN projects_project p ON p.id = rp.project_id
		JOIN releases_release r ON r.id = rp.release_id AND r.organization_id = p.organization_id
		WHERE p.id = $1 AND ($2 = '' OR r.version = $2)
		ORDER BY r.created DESC, r.id DESC`, projectID, version)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectRelease])
}

func registerNativeRelease(ctx context.Context, tx pgx.Tx, projectID int64, version string) (int64, error) {
	if version == "" {
		return 0, nil
	}
	var orgID int64
	if err := tx.QueryRow(ctx, "SELECT organization_id FROM projects WHERE id = $1", projectID).Scan(&orgID); err != nil {
		return 0, err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO releases (organization_id, version) VALUES ($1, $2)
		ON CONFLICT (organization_id, version) DO NOTHING`, orgID, version)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, "SELECT id FROM releases WHERE organization_id = $1 AND version = $2", orgID, version).Scan(&id)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO release_projects (project_id, release_id) VALUES ($1, $2)
		ON CONFLICT (project_id, release_id) DO NOTHING`, projectID, id)
	return id, err
}

func registerGlitchTipRelease(ctx context.Context, tx pgx.Tx, orgID, projectID int64, version string, observed time.Time) (int64, error) {
	if version == "" {
		return 0, nil
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO releases_release (version, organization_id, created, data, commit_count, deploy_count)
		VALUES ($1, $2, $3, '{}'::jsonb, 0, 0) ON CONFLICT (organization_id, version) DO NOTHING`,
		version, orgID, observed)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, "SELECT id FROM releases_release WHERE organization_id = $1 AND version = $2", orgID, version).Scan(&id)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO releases_release_projects (release_id, project_id) VALUES ($1, $2)
		ON CONFLICT (release_id, project_id) DO NOTHING`, id, projectID)
	return id, err
}

func (p *portal) showReleases(w http.ResponseWriter, r *http.Request) {
	projectID := positiveID(r.PathValue("project"))
	selected, err := p.project(r.Context(), projectID)
	if err != nil {
		readError(w, r, "read project", err)
		return
	}
	version := r.URL.Query().Get("version")
	if utf8.RuneCountInString(version) > 255 || strings.ContainsRune(version, 0) {
		http.Error(w, "Invalid release version", http.StatusBadRequest)
		return
	}
	items, err := p.projectReleases(r.Context(), projectID, version)
	if err != nil {
		readError(w, r, "list project releases", err)
		return
	}
	if version != "" && len(items) == 0 {
		http.NotFound(w, r)
		return
	}
	render(w, "releases", struct {
		Project project
		Items   []projectRelease
		Version string
	}{selected, items, version})
}
