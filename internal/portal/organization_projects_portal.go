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
	LastEvent            *time.Time
	Unresolved           int64
	Teams                []string
	CanEdit              bool
}

const organizationProjectsJoin = `
 FROM current_account a
 JOIN organizations_ext_organizationuser m ON m.user_id = a.id
 JOIN organizations_ext_organization o ON o.id = m.organization_id
 JOIN projects_project p ON p.organization_id = o.id
`

const organizationProjectsFilter = ` WHERE o.slug = $3 AND NOT o.is_deleted AND NOT p.is_deleted`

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
   activity.last_event, activity.unresolved,
   ARRAY(SELECT t.slug FROM teams_team_projects link JOIN teams_team t ON t.id = link.team_id
         WHERE link.project_id = p.id AND t.organization_id = o.id ORDER BY t.slug),
   m.role IN (1, 2, 3)`+organizationProjectsJoin+`
 LEFT JOIN LATERAL (
   SELECT max(x.last_seen) AS last_event, count(*) FILTER (WHERE x.status = $4) AS unresolved
   FROM issue_events_issue i
   JOIN issue_events_issueindex x ON x.issue_id = i.id AND x.organization_id = p.organization_id
   WHERE i.project_id = p.id AND NOT i.is_deleted
 ) activity ON true`+organizationProjectsFilter+" ORDER BY p.name, p.id",
		session.accountID, session.passwordVersion[:], slug, issueUnresolved)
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
	err := p.db.QueryRow(r.Context(), sharedAccountSessionSQL+" SELECT p.id "+organizationProjectsJoin+organizationProjectsFilter+" AND p.slug = $4",
		session.accountID, session.passwordVersion[:], r.PathValue("organization"), r.PathValue("project")).Scan(&id)
	if err != nil {
		readError(w, r, "find organization project", err)
		return
	}
	r.SetPathValue("project", strconv.FormatInt(id, 10))
	p.projectSettings(w, r)
}

func (p organizationProjectRow) PlatformLabel() string {
	switch p.Platform {
	case "go":
		return "Go"
	case "python":
		return "Python"
	case "javascript":
		return "JavaScript"
	case "javascript-react":
		return "React"
	case "node":
		return "Node.js"
	case "csharp":
		return "C#"
	case "java":
		return "Java"
	case "other":
		return ""
	default:
		return p.Platform
	}
}

func (p organizationProjectRow) EventAge() string {
	return projectEventAge(time.Since(*p.LastEvent))
}

func projectEventAge(elapsed time.Duration) string {
	for _, unit := range []struct {
		duration time.Duration
		label    string
	}{{24 * time.Hour, "day"}, {time.Hour, "hour"}, {time.Minute, "minute"}, {time.Second, "second"}} {
		if elapsed >= unit.duration {
			n := int(elapsed / unit.duration)
			label := unit.label
			if n != 1 {
				label += "s"
			}
			return strconv.Itoa(n) + " " + label + " ago"
		}
	}
	return "0 seconds ago"
}
