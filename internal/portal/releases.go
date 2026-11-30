package portal

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type projectRelease struct {
	Version        string
	CreatedAt      time.Time
	Ref            string
	ReleasedAt     *time.Time
	RepositoryID   int64
	RepositoryName string
}

type releaseRegistration struct {
	Version    string
	Ref        string
	ReleasedAt *time.Time
}

func (s *nativeStore) projectReleases(ctx context.Context, projectID int64, version string) ([]projectRelease, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.version, r.created_at, r.ref, r.released_at, COALESCE(src.id, 0), COALESCE(src.name, '')
		FROM release_projects rp
		JOIN projects p ON p.id = rp.project_id
		JOIN releases r ON r.id = rp.release_id AND r.organization_id = p.organization_id
		LEFT JOIN repositories src ON src.id = r.repository_id AND src.organization_id = r.organization_id
		WHERE p.id = $1 AND ($2 = '' OR r.version = $2)
		ORDER BY r.created_at DESC, r.id DESC`, projectID, version)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectRelease])
}

func (s *glitchTipV7Store) projectReleases(ctx context.Context, projectID int64, version string) ([]projectRelease, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.version, r.created, COALESCE(r.ref, ''), r.released, COALESCE(src.id, 0), COALESCE(src.name, '')
		FROM releases_release_projects rp
		JOIN projects_project p ON p.id = rp.project_id
		JOIN releases_release r ON r.id = rp.release_id AND r.organization_id = p.organization_id
		LEFT JOIN sourcecode_repository src ON src.id = r.repository_id AND src.organization_id = r.organization_id
		WHERE p.id = $1 AND ($2 = '' OR r.version = $2)
		ORDER BY r.created DESC, r.id DESC`, projectID, version)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectRelease])
}

func registerNativeRelease(ctx context.Context, tx pgx.Tx, projectID int64, release releaseRegistration) (int64, error) {
	if release.Version == "" {
		return 0, nil
	}
	var orgID int64
	if err := tx.QueryRow(ctx, "SELECT organization_id FROM projects WHERE id = $1", projectID).Scan(&orgID); err != nil {
		return 0, err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO releases (organization_id, version, ref, released_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (organization_id, version) DO NOTHING`, orgID, release.Version, release.Ref, release.ReleasedAt)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, "SELECT id FROM releases WHERE organization_id = $1 AND version = $2", orgID, release.Version).Scan(&id)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO release_projects (project_id, release_id) VALUES ($1, $2)
		ON CONFLICT (project_id, release_id) DO NOTHING`, projectID, id)
	return id, err
}

func registerGlitchTipRelease(ctx context.Context, tx pgx.Tx, orgID, projectID int64, release releaseRegistration, observed time.Time) (int64, error) {
	if release.Version == "" {
		return 0, nil
	}
	var ref *string
	if release.Ref != "" {
		ref = &release.Ref
	}
	id, err := ensureGlitchTipRelease(ctx, tx, orgID, release.Version, ref, release.ReleasedAt, observed)
	if err != nil {
		return 0, err
	}
	return id, linkGlitchTipReleaseProjects(ctx, tx, id, []int64{projectID})
}

func ensureGlitchTipRelease(ctx context.Context, tx pgx.Tx, orgID int64, version string, ref *string, date *time.Time, observed time.Time) (int64, error) {
	for range 2 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO releases_release (version, organization_id, created, data, commit_count, deploy_count, ref, released)
			VALUES ($1, $2, $3, '{}'::jsonb, 0, 0, $4, $5) ON CONFLICT (organization_id, version) DO NOTHING`,
			version, orgID, observed, ref, date); err != nil {
			return 0, err
		}
		var id int64
		err := tx.QueryRow(ctx, `
			SELECT id FROM releases_release WHERE organization_id = $1 AND version = $2 FOR KEY SHARE`,
			orgID, version).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return id, err
		}
		// A concurrent delete can remove the conflicting row before the lookup.
	}
	return 0, pgx.ErrNoRows
}

func linkGlitchTipReleaseProjects(ctx context.Context, tx pgx.Tx, releaseID int64, projects []int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO releases_release_projects (release_id, project_id)
		SELECT $1, project_id FROM unnest($2::bigint[]) AS selected(project_id) ORDER BY project_id
		ON CONFLICT (release_id, project_id) DO NOTHING`, releaseID, projects)
	return err
}

func (p *portal) showReleases(w http.ResponseWriter, r *http.Request) {
	projectID := positiveID(r.PathValue("project"))
	selected, err := p.project(r.Context(), projectID)
	if err != nil {
		readError(w, r, "read project", err)
		return
	}
	version := r.URL.Query().Get("version")
	if !validReleaseMetadata(version) {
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
	var deploys []releaseDeployment
	var commits releaseCommitList
	if version != "" {
		deploys, err = p.releaseDeployments(r.Context(), projectID, version)
		if err != nil {
			readError(w, r, "list deployments", err)
			return
		}
		commits, err = p.releaseCommits(r.Context(), projectID, version)
		if err != nil {
			readError(w, r, "list release commits", err)
			return
		}
	}
	var canRegister bool
	if p.projectEditor != nil && currentAccountID(r.Context()) == 0 {
		canRegister, err = p.projectEditor.hasProjectOperatorMembership(r.Context(), projectID)
		if err != nil {
			readError(w, r, "check release permissions", err)
			return
		}
	}
	canAssignRepository := version != "" && p.managedProjects != nil
	var repositories []repository
	if canAssignRepository {
		repositories, err = p.repositories(r.Context(), projectID)
		if err != nil {
			readError(w, r, "list organization repositories", err)
			return
		}
	}
	render(w, "releases", struct {
		Project             project
		Items               []projectRelease
		Version             string
		CanRegister         bool
		Deploys             []releaseDeployment
		Commits             releaseCommitList
		CanAssignRepository bool
		Repositories        []repository
	}{selected, items, version, canRegister, deploys, commits, canAssignRepository, repositories})
}

func (s *nativeStore) createRelease(ctx context.Context, projectID int64, release releaseRegistration) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		_, err := registerNativeRelease(ctx, tx, projectID, release)
		return err
	})
}

func (s *glitchTipV7Store) createRelease(ctx context.Context, projectID int64, release releaseRegistration) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var organizationID int64
		if err := tx.QueryRow(ctx, "SELECT p.organization_id "+glitchTipProjectMemberScope+" FOR UPDATE OF p",
			projectID, s.operatorEmail).Scan(&organizationID); err != nil {
			return err
		}
		_, err := registerGlitchTipRelease(ctx, tx, organizationID, projectID, release, time.Now().UTC())
		return err
	})
}

func (p *portal) createRelease(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid release form", http.StatusBadRequest)
		return
	}
	version, ref := r.PostForm.Get("version"), r.PostForm.Get("ref")
	if strings.TrimSpace(version) == "" || !validReleaseMetadata(version) || !validReleaseMetadata(ref) {
		http.Error(w, "Enter a release version and an optional source reference of up to 255 characters", http.StatusBadRequest)
		return
	}
	projectID := positiveID(r.PathValue("project"))
	released := time.Now().UTC()
	if err := p.projectEditor.createRelease(r.Context(), projectID, releaseRegistration{version, ref, &released}); err != nil {
		readError(w, r, "register project release", err)
		return
	}
	http.Redirect(w, r, releaseDetailPath(projectID, version), http.StatusSeeOther)
}

func (s *nativeStore) editRelease(ctx context.Context, projectID int64, version, ref string, date *time.Time) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE releases r SET ref = $3, released_at = $4
		FROM release_projects rp JOIN projects p ON p.id = rp.project_id
		WHERE rp.release_id = r.id AND p.id = $1 AND p.organization_id = r.organization_id AND r.version = $2
		RETURNING r.id`, projectID, version, ref, date).Scan(&id)
}

func (s *glitchTipV7Store) editRelease(ctx context.Context, projectID int64, version, ref string, date *time.Time) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE releases_release r SET ref = NULLIF($4, ''), released = $5
		FROM releases_release_projects rp
		WHERE rp.release_id = r.id AND rp.project_id = $1 AND r.version = $3
			AND EXISTS (SELECT 1 `+glitchTipProjectMemberScope+` AND p.organization_id = r.organization_id)
		RETURNING r.id`, projectID, s.operatorEmail, version, ref, date).Scan(&id)
}

func (p *portal) editRelease(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid release form", http.StatusBadRequest)
		return
	}
	version, ref := r.PostForm.Get("version"), r.PostForm.Get("ref")
	if strings.TrimSpace(version) == "" || !validReleaseMetadata(version) || !validReleaseMetadata(ref) ||
		len(r.PostForm["ref"]) != 1 || len(r.PostForm["date_released"]) != 1 {
		http.Error(w, "Enter a release version and an optional source reference of up to 255 characters", http.StatusBadRequest)
		return
	}
	var released *time.Time
	if date := strings.TrimSpace(r.PostForm.Get("date_released")); date != "" {
		value, err := time.Parse(time.RFC3339Nano, date)
		utc := value.UTC()
		if err != nil || utc.Year() < 1 || utc.Year() > 9999 {
			http.Error(w, "Enter an ISO 8601 release date with an explicit time zone", http.StatusBadRequest)
			return
		}
		released = &utc
	}
	projectID := positiveID(r.PathValue("project"))
	if err := p.projectEditor.editRelease(r.Context(), projectID, version, ref, released); err != nil {
		readError(w, r, "edit release metadata", err)
		return
	}
	http.Redirect(w, r, releaseDetailPath(projectID, version), http.StatusSeeOther)
}

func validReleaseMetadata(value string) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= 255 && !strings.ContainsRune(value, 0)
}

func releaseDetailPath(projectID int64, version string) string {
	return "/projects/" + strconv.FormatInt(projectID, 10) + "/releases?" + url.Values{"version": {version}}.Encode()
}
