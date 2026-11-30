package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type environmentVisibility string

const (
	environmentsVisible environmentVisibility = "visible"
	environmentsHidden  environmentVisibility = "hidden"
	environmentsAll     environmentVisibility = "all"
)

type projectEnvironment struct {
	ID     int64
	Name   string
	Hidden bool
}

func eventEnvironment(raw json.RawMessage) string {
	var name string
	if json.Unmarshal(raw, &name) != nil || utf8.RuneCountInString(name) > 255 || strings.ContainsRune(name, 0) {
		return ""
	}
	return name
}

func (s *nativeStore) projectEnvironments(ctx context.Context, projectID int64, visibility environmentVisibility) ([]projectEnvironment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, name, is_hidden FROM project_environments
		WHERE project_id = $1 AND ($2 OR is_hidden = $3)
		ORDER BY name, id`, projectID, visibility == environmentsAll, visibility == environmentsHidden)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectEnvironment])
}

func (s *nativeStore) setEnvironmentHidden(ctx context.Context, projectID, environmentID int64, hidden bool) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE project_environments SET is_hidden = $3
		WHERE project_id = $1 AND id = $2 RETURNING id`,
		projectID, environmentID, hidden).Scan(&id)
}

func (s *glitchTipV7Store) projectEnvironments(ctx context.Context, projectID int64, visibility environmentVisibility) ([]projectEnvironment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT ep.id, e.name, ep.is_hidden FROM environments_environmentproject ep
		JOIN environments_environment e ON e.id = ep.environment_id
		WHERE ep.project_id = $1 AND ($2 OR ep.is_hidden = $3)
		ORDER BY e.name, ep.id`, projectID, visibility == environmentsAll, visibility == environmentsHidden)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectEnvironment])
}

func (s *glitchTipV7Store) setEnvironmentHidden(ctx context.Context, projectID, environmentID int64, hidden bool) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE environments_environmentproject SET is_hidden = $4
		WHERE project_id = $1 AND id = $3 AND EXISTS (`+glitchTipProjectEditScope+`)
		RETURNING id`, projectID, s.operatorEmail, environmentID, hidden).Scan(&id)
}

func registerGlitchTipEnvironment(ctx context.Context, tx pgx.Tx, orgID, projectID int64, name string, now time.Time) error {
	if name == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO environments_environment (organization_id, name, created) VALUES ($1, $2, $3)
		ON CONFLICT (organization_id, name) DO NOTHING`, orgID, name, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO environments_environmentproject (project_id, environment_id, created, is_hidden)
		SELECT $3, id, $4, false FROM environments_environment WHERE organization_id = $1 AND name = $2
		ON CONFLICT (project_id, environment_id) DO NOTHING`, orgID, name, projectID, now)
	return err
}

func indexGlitchTipEnvironment(ctx context.Context, tx pgx.Tx, organizationID, issueID int64, name string, received time.Time) error {
	if name == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO issue_events_tagkey (key) VALUES ('environment') ON CONFLICT (key) DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO issue_events_tagvalue (value) VALUES ($1) ON CONFLICT (value) DO NOTHING`, name); err != nil {
		return err
	}
	day := received.UTC().Truncate(24 * time.Hour)
	_, err := tx.Exec(ctx, `
		INSERT INTO issue_events_issuetag (date, issue_id, organization_id, tag_key_id, tag_value_id, count)
		SELECT $1, $2, $3, k.id, v.id, 1 FROM issue_events_tagkey k CROSS JOIN issue_events_tagvalue v
		WHERE k.key = 'environment' AND v.value = $4
		ON CONFLICT (issue_id, organization_id, tag_key_id, tag_value_id, date)
		DO UPDATE SET count = issue_events_issuetag.count + 1`, day, issueID, organizationID, name)
	return err
}

func (p *portal) showEnvironments(w http.ResponseWriter, r *http.Request) {
	projectID := positiveID(r.PathValue("project"))
	visibility := environmentVisibility(r.URL.Query().Get("visibility"))
	switch visibility {
	case "":
		visibility = environmentsVisible
	case environmentsVisible, environmentsHidden, environmentsAll:
	default:
		http.Error(w, "Invalid environment visibility", http.StatusBadRequest)
		return
	}
	selected, err := p.project(r.Context(), projectID)
	if err != nil {
		readError(w, r, "read project", err)
		return
	}
	items, err := p.projectEnvironments(r.Context(), projectID, visibility)
	if err != nil {
		readError(w, r, "list project environments", err)
		return
	}
	var editable bool
	if p.projectEditor != nil && currentAccountID(r.Context()) == 0 {
		editable, err = p.projectEditor.canEditProject(r.Context(), projectID)
		if err != nil {
			readError(w, r, "check project permissions", err)
			return
		}
	}
	render(w, "environments", struct {
		Project    project
		Items      []projectEnvironment
		Visibility environmentVisibility
		Editable   bool
	}{selected, items, visibility, editable})
}

func (p *portal) setEnvironmentHidden(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid environment form", http.StatusBadRequest)
		return
	}
	var hidden bool
	switch r.PostForm.Get("hidden") {
	case "true":
		hidden = true
	case "false":
	default:
		http.Error(w, "Invalid environment visibility", http.StatusBadRequest)
		return
	}
	projectID := positiveID(r.PathValue("project"))
	environmentID := positiveID(r.PathValue("environment"))
	if err := p.projectEditor.setEnvironmentHidden(r.Context(), projectID, environmentID, hidden); err != nil {
		readError(w, r, "update environment visibility", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10)+"/environments?visibility=all", http.StatusSeeOther)
}
