package portal

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type projectKey struct {
	ID        int64
	PublicKey string
	Name      string
	Active    bool
}

type projectKeyView struct {
	projectKey
	DSN         string
	SecurityURL string
}

type projectKeyManager interface {
	canManageProjectKeys(context.Context, int64) (bool, error)
	addProjectKey(context.Context, int64, string) error
	revokeProjectKey(context.Context, int64, int64) error
}

func (s *nativeStore) projectKeys(ctx context.Context, projectID int64) ([]projectKey, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, public_key, name, true FROM project_keys
		WHERE project_id = $1 AND revoked_at IS NULL ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectKey])
}

func (s *nativeStore) canManageProjectKeys(context.Context, int64) (bool, error) {
	return true, nil
}

func (s *nativeStore) addProjectKey(ctx context.Context, projectID int64, name string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var lockedID int64
		if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE id = $1 FOR UPDATE", projectID).Scan(&lockedID); err != nil {
			return err
		}
		key := randomEventID()
		if _, err := tx.Exec(ctx, "INSERT INTO project_keys (project_id, public_key, name) VALUES ($1, $2, $3)", projectID, key, name); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE projects SET ingest_key = $2 WHERE id = $1 AND ingest_key IS NULL", projectID, key)
		return err
	})
}

func (s *nativeStore) revokeProjectKey(ctx context.Context, projectID, keyID int64) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Serialize changes to the fallback DSN used by the preceding release.
		var lockedID int64
		if err := tx.QueryRow(ctx, "SELECT id FROM projects WHERE id = $1 FOR UPDATE", projectID).Scan(&lockedID); err != nil {
			return err
		}
		var key string
		if err := tx.QueryRow(ctx, `
			UPDATE project_keys SET revoked_at = now()
			WHERE project_id = $1 AND id = $2 AND revoked_at IS NULL RETURNING public_key`,
			projectID, keyID).Scan(&key); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE projects SET ingest_key = (
				SELECT public_key FROM project_keys WHERE project_id = $1 AND revoked_at IS NULL ORDER BY id LIMIT 1
			) WHERE id = $1 AND ingest_key = $2`, projectID, key)
		return err
	})
}

func (s *glitchTipV7Store) projectKeys(ctx context.Context, projectID int64) ([]projectKey, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, replace(public_key::text, '-', ''), name, is_active
		FROM projects_projectkey WHERE project_id = $1 ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectKey])
}

const glitchTipManageProjectKeys = `
	SELECT 1 FROM projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
	JOIN users_user u ON u.id = m.user_id
	WHERE p.id = $1 AND u.email = $2 AND u.is_active
		AND NOT p.is_deleted AND NOT o.is_deleted AND m.role IN (1, 2, 3)`

func (s *glitchTipV7Store) canManageProjectKeys(ctx context.Context, projectID int64) (bool, error) {
	var allowed bool
	err := s.db.QueryRow(ctx, "SELECT EXISTS ("+glitchTipManageProjectKeys+")", projectID, s.operatorEmail).Scan(&allowed)
	return allowed, err
}

func (s *glitchTipV7Store) addProjectKey(ctx context.Context, projectID int64, name string) error {
	var id int64
	return s.db.QueryRow(ctx, `
		INSERT INTO projects_projectkey (project_id, public_key, name, created, is_active)
		SELECT $1, $3::text::uuid, $4, CURRENT_TIMESTAMP, true
		WHERE EXISTS (`+glitchTipManageProjectKeys+`) RETURNING id`,
		projectID, s.operatorEmail, randomEventID(), name).Scan(&id)
}

func (s *glitchTipV7Store) revokeProjectKey(ctx context.Context, projectID, keyID int64) error {
	var id int64
	return s.db.QueryRow(ctx, `
		DELETE FROM projects_projectkey WHERE project_id = $1 AND id = $3
		AND EXISTS (`+glitchTipManageProjectKeys+`) RETURNING id`, projectID, s.operatorEmail, keyID).Scan(&id)
}

func (p *portal) projectKeyView(projectID int64, key projectKey) projectKeyView {
	origin := p.publicURL
	origin.User = url.User(key.PublicKey)
	id := strconv.FormatInt(projectID, 10)
	origin.Path = "/" + id
	reporting := p.publicURL
	reporting.Path = "/api/" + id + "/security/"
	reporting.RawQuery = url.Values{"glitchtip_key": {key.PublicKey}}.Encode()
	return projectKeyView{projectKey: key, DSN: origin.String(), SecurityURL: reporting.String()}
}

func (p *portal) addProjectKey(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid key form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostForm.Get("name"))
	if utf8.RuneCountInString(name) > 64 {
		http.Error(w, "Key names must contain at most 64 characters", http.StatusBadRequest)
		return
	}
	projectID := positiveID(r.PathValue("project"))
	if err := p.keyManager.addProjectKey(r.Context(), projectID, name); err != nil {
		readError(w, r, "add project key", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10), http.StatusSeeOther)
}

func (p *portal) revokeProjectKey(w http.ResponseWriter, r *http.Request) {
	keyID := positiveID(r.PathValue("key"))
	projectID := positiveID(r.PathValue("project"))
	if err := p.keyManager.revokeProjectKey(r.Context(), projectID, keyID); err != nil {
		readError(w, r, "revoke project key", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10), http.StatusSeeOther)
}
