package portal

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
)

const organizationTeamProjectRemovePortalPath = organizationTeamProjectsPortalPath + "/{project}/remove"

type organizationTeamProjectRemovePage struct {
	TeamSlug string
	TeamID   int64
	Project  organizationTeamProjectRow
	Projects string
}

func (p *portal) organizationTeamProjectRemovePortal(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	team, projectID := r.PathValue("team"), positiveID(r.PathValue("project"))
	if !projectRESTSlugPattern.MatchString(team) || projectID == 0 {
		http.NotFound(w, r)
		return
	}
	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil || len(r.PostForm["team_id"]) != 1 {
			http.Error(w, "Open the Team Projects confirmation to remove the link.", http.StatusBadRequest)
			return
		}
		teamID := positiveID(r.PostForm.Get("team_id"))
		if teamID == 0 {
			http.Error(w, "Open the Team Projects confirmation to remove the link.", http.StatusBadRequest)
			return
		}
		p.writeOrganizationTeamProject(w, r, session, orgID, orgSlug, team, projectID, teamID, organizationTeamRemoveProjectSQL)
		return
	}

	found, err := p.readOrganizationTeamDetail(r.Context(), session, "", orgID, orgSlug, team)
	switch {
	case err != nil:
		readError(w, r, "read team project removal confirmation", err)
		return
	case !found.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case len(found.document) == 0:
		http.NotFound(w, r)
		return
	case !canEditOrganizationTeamProjects(found.viewerRole):
		http.Error(w, "Managers and owners can change projects on this team.", http.StatusForbidden)
		return
	}
	var detail organizationTeamProjectsDocument
	if err := json.Unmarshal(found.document, &detail); err != nil {
		readError(w, r, "decode team project removal confirmation", err)
		return
	}
	id := strconv.FormatInt(projectID, 10)
	index := slices.IndexFunc(detail.Projects, func(project organizationTeamProjectRow) bool { return project.ID == id })
	if index < 0 {
		http.NotFound(w, r)
		return
	}
	render(w, "organization-team-project-remove", organizationTeamProjectRemovePage{
		TeamSlug: team,
		TeamID:   positiveID(detail.ID),
		Project:  detail.Projects[index],
		Projects: "/" + found.organizationSlug + "/settings/teams/" + team + "/projects",
	})
}
