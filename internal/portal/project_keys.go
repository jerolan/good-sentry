package portal

import (
	"context"
	_ "embed"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Keep the public query field used in existing report and log collector URLs.
//
//go:embed wire/project-key-query.txt
var legacyProjectKeyQueryParameter string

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

func (s *postgresStore) projectKeys(ctx context.Context, projectID int64) ([]projectKey, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, replace(public_key::text, '-', ''), name, is_active
		FROM projects_projectkey WHERE project_id = $1 ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectKey])
}

const projectEditScope = `
	SELECT 1 FROM projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
	JOIN users_user u ON u.id = m.user_id
	WHERE p.id = $1 AND u.email = $2 AND u.is_active
		AND NOT p.is_deleted AND NOT o.is_deleted AND m.role IN (1, 2, 3)`

func (s *postgresStore) canEditProject(ctx context.Context, projectID int64) (bool, error) {
	var allowed bool
	err := s.db.QueryRow(ctx, "SELECT EXISTS ("+projectEditScope+")", projectID, s.operatorEmail).Scan(&allowed)
	return allowed, err
}

// A signed-in account always acts as itself, even on an installation with
// a configured operator. Recheck membership in the statement that writes.
const projectSettingsTargetSQL = sharedAccountSessionSQL + `,
editable_project AS (
 SELECT p.id, m.role FROM projects_project p
 JOIN organizations_ext_organization o ON o.id = p.organization_id
 JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
 JOIN users_user u ON u.id = m.user_id
 WHERE p.id = $3 AND NOT p.is_deleted AND NOT o.is_deleted AND u.is_active
  AND m.role IN (1, 2, 3)
  AND (u.id IN (SELECT id FROM current_account)
       OR ($1 = 0 AND u.email = NULLIF($4, '')))
)`

func (s *postgresStore) canManageProjectSettings(ctx context.Context, projectID int64) (bool, error) {
	session, _ := currentBrowserSession(ctx)
	var allowed bool
	err := s.db.QueryRow(ctx, projectSettingsTargetSQL+" SELECT EXISTS (SELECT 1 FROM editable_project)",
		session.accountID, session.passwordVersion[:], projectID, s.operatorEmail).Scan(&allowed)
	return allowed, err
}

func (s *postgresStore) addProjectKey(ctx context.Context, projectID int64, name string) error {
	session, _ := currentBrowserSession(ctx)
	var id int64
	return s.db.QueryRow(ctx, projectSettingsTargetSQL+`
  INSERT INTO projects_projectkey (project_id, public_key, name, created, is_active)
  SELECT id, $5::text::uuid, $6, CURRENT_TIMESTAMP, true FROM editable_project RETURNING id`,
		session.accountID, session.passwordVersion[:], projectID, s.operatorEmail, randomEventID(), name).Scan(&id)
}

func (s *postgresStore) revokeProjectKey(ctx context.Context, projectID, keyID int64) error {
	session, _ := currentBrowserSession(ctx)
	var id int64
	return s.db.QueryRow(ctx, projectSettingsTargetSQL+`
  DELETE FROM projects_projectkey WHERE project_id IN (SELECT id FROM editable_project)
  AND id = $5 RETURNING id`, session.accountID, session.passwordVersion[:], projectID, s.operatorEmail, keyID).Scan(&id)
}

func (p *portal) projectKeyWriteAllowed(w http.ResponseWriter, r *http.Request) bool {
	if currentAccountID(r.Context()) > 0 && !p.loginTransportAllowed(r) {
		http.Error(w, "Project key changes require HTTPS", http.StatusForbidden)
		return false
	}
	return true
}

func (p *portal) projectKeyView(projectID int64, key projectKey) projectKeyView {
	origin := p.publicURL
	origin.User = url.User(key.PublicKey)
	id := strconv.FormatInt(projectID, 10)
	origin.Path = "/" + id
	reporting := p.publicURL
	reporting.Path = "/api/" + id + "/security/"
	reporting.RawQuery = url.Values{legacyProjectKeyQueryParameter: {key.PublicKey}}.Encode()
	return projectKeyView{projectKey: key, DSN: origin.String(), SecurityURL: reporting.String()}
}

func (p *portal) addProjectKey(w http.ResponseWriter, r *http.Request) {
	if !p.projectKeyWriteAllowed(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid key form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostForm.Get("name"))
	if !utf8.ValidString(name) || !validAPIText(name, 64) {
		http.Error(w, "Key names must contain at most 64 characters", http.StatusBadRequest)
		return
	}
	projectID := positiveID(r.PathValue("project"))
	if err := p.sharedAccounts.addProjectKey(r.Context(), projectID, name); err != nil {
		readError(w, r, "add project key", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10), http.StatusSeeOther)
}

func (p *portal) revokeProjectKey(w http.ResponseWriter, r *http.Request) {
	if !p.projectKeyWriteAllowed(w, r) {
		return
	}
	keyID := positiveID(r.PathValue("key"))
	projectID := positiveID(r.PathValue("project"))
	if err := p.sharedAccounts.revokeProjectKey(r.Context(), projectID, keyID); err != nil {
		readError(w, r, "revoke project key", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10), http.StatusSeeOther)
}
