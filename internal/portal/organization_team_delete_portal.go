package portal

import (
	"encoding/json"
	"net/http"
)

const organizationTeamDeletePortalPath = organizationTeamSettingsPortalPath + "/delete"

type organizationTeamDeletePage struct {
	TeamSlug string
	TeamID   int64
	Settings string
}

func canDeleteOrganizationTeam(role int) bool {
	scopes := organizationTeamCatalogScopesByRole
	return role >= 0 && role < len(scopes) && scopes[role]&organizationTeamDeleteScope != 0
}

func (p *portal) organizationTeamDeletePortal(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	team := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(team) {
		http.NotFound(w, r)
		return
	}
	organization := r.PathValue("organization")
	orgID, orgSlug := parseOrganizationSelector(organization)
	if r.Method == http.MethodPost {
		p.submitOrganizationTeamDeletion(w, r, session, orgID, orgSlug, team)
		return
	}

	found, err := p.readOrganizationTeamDetail(r.Context(), session, "", orgID, orgSlug, team)
	switch {
	case err != nil:
		readError(w, r, "read team deletion confirmation", err)
		return
	case !found.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case len(found.document) == 0:
		http.NotFound(w, r)
		return
	case !canDeleteOrganizationTeam(found.viewerRole):
		http.Error(w, "You do not have permission to delete this team.", http.StatusForbidden)
		return
	}
	var result struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(found.document, &result); err != nil {
		readError(w, r, "decode team deletion confirmation", err)
		return
	}
	render(w, "organization-team-delete", organizationTeamDeletePage{
		TeamSlug: team,
		TeamID:   positiveID(result.ID),
		Settings: "/" + found.organizationSlug + "/settings/teams/" + team + "/settings",
	})
}

func (p *portal) submitOrganizationTeamDeletion(w http.ResponseWriter, r *http.Request, session browserSession,
	orgID int, orgSlug, slug string,
) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Open team Settings to confirm deletion.", http.StatusBadRequest)
		return
	}
	teamID := positiveID(r.PostForm.Get("team_id"))
	if teamID == 0 {
		http.Error(w, "Open team Settings to confirm deletion.", http.StatusBadRequest)
		return
	}
	deleted, err := p.deleteOrganizationTeam(r.Context(), session, "", orgID, orgSlug, slug, teamID)
	switch {
	case err != nil:
		readError(w, r, "delete team from the browser", err)
	case !deleted.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case deleted.viewerRole < 0:
		http.NotFound(w, r)
	case !deleted.roleAllowed:
		http.Error(w, "You do not have permission to delete this team.", http.StatusForbidden)
	case deleted.teamID == 0:
		http.NotFound(w, r)
	default:
		http.Redirect(w, r, "/"+r.PathValue("organization")+"/settings/teams", http.StatusSeeOther)
	}
}
