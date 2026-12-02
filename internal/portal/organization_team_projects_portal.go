package portal

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

const organizationTeamProjectsPortalPath = "/{organization}/settings/teams/{team}/projects"

type organizationTeamProjectRow struct {
	ID       string
	Name     string
	Platform string
}

type organizationTeamProjectsPage struct {
	organizationTeamPageHeader
	Projects          []organizationTeamProjectRow
	CanAddProject     bool
	AvailableProjects []organizationTeamProjectRow
}

func (p *portal) showOrganizationTeamProjects(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	teamSlug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(teamSlug) {
		http.NotFound(w, r)
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	if r.Method == http.MethodPost {
		p.addOrganizationTeamProject(w, r, session, orgID, orgSlug, teamSlug)
		return
	}
	data, err := p.readOrganizationTeamDetail(r.Context(), session, "", orgID, orgSlug, teamSlug)
	switch {
	case err != nil:
		readError(w, r, "read browser team projects", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case len(data.document) == 0:
		http.NotFound(w, r)
		return
	}

	var detail struct {
		DateCreated time.Time
		Projects    []organizationTeamProjectRow
	}
	if err := json.Unmarshal(data.document, &detail); err != nil {
		readError(w, r, "decode browser team projects", err)
		return
	}
	slices.SortStableFunc(detail.Projects, func(a, b organizationTeamProjectRow) int {
		return strings.Compare(a.Name, b.Name)
	})
	page := organizationTeamProjectsPage{
		organizationTeamPageHeader: organizationTeamPageHeader{
			OrganizationSlug: data.organizationSlug,
			TeamSlug:         teamSlug,
			Created:          detail.DateCreated.UTC(),
			View:             "projects",
		},
		Projects:      detail.Projects,
		CanAddProject: canEditOrganizationTeamProjects(data.viewerRole),
	}
	if page.CanAddProject {
		page.AvailableProjects, err = p.organizationTeamAvailableProjects(r.Context(), session, orgID, orgSlug, teamSlug)
		if err != nil {
			readError(w, r, "list eligible team project choices", err)
			return
		}
	}
	render(w, "organization-team-projects", page)
}
