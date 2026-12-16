package portal

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type organizationProjectRow struct {
	ID                   int64
	Name, Slug, Platform string
	Created              time.Time
	HasEvents            bool
	Teams                []string
	CanEdit              bool
}

const organizationProjectsScope = `
 FROM current_account a
 JOIN organizations_ext_organizationuser m ON m.user_id = a.id
 JOIN organizations_ext_organization o ON o.id = m.organization_id
 JOIN projects_project p ON p.organization_id = o.id
 WHERE o.slug = $3 AND NOT o.is_deleted AND NOT p.is_deleted`

func (p *portal) organizationProjects(w http.ResponseWriter, r *http.Request, section string) {
	session, ok := p.organizationBrowserSession(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("organization")
	organizations, err := p.issueOrganizations(r.Context())
	if err != nil {
		readError(w, r, "read project organizations", err)
		return
	}
	index := slices.IndexFunc(organizations, func(o issueOrganization) bool { return o.Slug == slug })
	if index < 0 {
		http.NotFound(w, r)
		return
	}
	rows, err := p.db.Query(r.Context(), sharedAccountSessionSQL+`
 SELECT p.id, p.name, p.slug, COALESCE(p.platform, ''), p.created, p.first_event IS NOT NULL,
   ARRAY(SELECT t.slug FROM teams_team_projects link JOIN teams_team t ON t.id = link.team_id
         WHERE link.project_id = p.id AND t.organization_id = o.id ORDER BY t.slug),
   m.role IN (1, 2, 3)`+organizationProjectsScope+" ORDER BY p.name, p.id",
		session.accountID, session.passwordVersion[:], slug)
	if err != nil {
		readError(w, r, "list organization projects", err)
		return
	}
	projects, err := pgx.CollectRows(rows, pgx.RowToStructByPos[organizationProjectRow])
	if err != nil {
		readError(w, r, "read organization projects", err)
		return
	}
	teams, err := p.organizationProjectTeams(r.Context(), session, slug)
	if err != nil {
		readError(w, r, "read project creation teams", err)
		return
	}
	switcher := newOrganizationSwitcher(organizations, slug, section)
	if switcher.Integrity != "" {
		setPortalScriptPolicy(w, organizationNavigationScript)
	}
	render(w, "organization-projects", struct {
		Organization        issueOrganization
		Switcher            organizationSwitcher
		Projects            []organizationProjectRow
		Settings, CanCreate bool
	}{organizations[index], switcher, projects, section == "settings/projects", len(teams) > 0})
}

func (p *portal) organizationProjectSettings(w http.ResponseWriter, r *http.Request) {
	session, ok := p.organizationBrowserSession(w, r)
	if !ok {
		return
	}
	var id int64
	err := p.db.QueryRow(r.Context(), sharedAccountSessionSQL+" SELECT p.id "+organizationProjectsScope+" AND p.slug = $4",
		session.accountID, session.passwordVersion[:], r.PathValue("organization"), r.PathValue("project")).Scan(&id)
	if err != nil {
		readError(w, r, "find organization project", err)
		return
	}
	r.SetPathValue("project", strconv.FormatInt(id, 10))
	p.projectSettings(w, r)
}
