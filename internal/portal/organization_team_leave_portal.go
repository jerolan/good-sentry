package portal

import (
	"encoding/json"
	"net/http"
)

const organizationTeamLeavePortalPath = "/{organization}/settings/teams/{team}/leave"
const organizationTeamRosterLeavePortalPath = organizationTeamMembersPortalPath + "/leave"

type organizationTeamLeavePage struct {
	TeamSlug   string
	Action     string
	ReturnPath string
}

func (p *portal) organizationTeamLeavePortal(w http.ResponseWriter, r *http.Request) {
	p.organizationTeamLeaveConfirmation(w, r, leaveTeamFromDirectory)
}

func (p *portal) organizationTeamRosterLeavePortal(w http.ResponseWriter, r *http.Request) {
	p.organizationTeamLeaveConfirmation(w, r, leaveTeamFromRoster)
}

func (p *portal) organizationTeamLeaveConfirmation(w http.ResponseWriter, r *http.Request, action browserTeamMembershipAction) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	teamSlug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(teamSlug) {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		p.submitOrganizationTeamSelfMembership(w, r, session, teamSlug, action)
		return
	}
	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	data, err := p.readOrganizationTeamDetail(r.Context(), session, "", orgID, orgSlug, teamSlug)
	switch {
	case err != nil:
		readError(w, r, "read browser team leave confirmation", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case len(data.document) == 0:
		http.NotFound(w, r)
		return
	}
	var team struct{ IsMember bool }
	if err := json.Unmarshal(data.document, &team); err != nil {
		readError(w, r, "decode browser team membership", err)
		return
	}
	if !team.IsMember {
		http.NotFound(w, r)
		return
	}
	if !canLeaveOrganizationTeam(data.openMembership, data.viewerRole) ||
		(action == leaveTeamFromRoster && data.viewerRole < 1) {
		http.Error(w, "You do not have permission to leave this team.", http.StatusForbidden)
		return
	}
	returnPath := organizationTeamSelfMembershipReturnPath(data.organizationSlug, teamSlug, action)
	formPath := returnPath
	if action != leaveTeamFromRoster {
		formPath += "/" + teamSlug
	}
	pageQuery := organizationTeamsPageQuery(r.URL.Query())
	render(w, "organization-team-leave", organizationTeamLeavePage{
		TeamSlug:   teamSlug,
		Action:     formPath + "/leave" + pageQuery,
		ReturnPath: returnPath + pageQuery,
	})
}

func canLeaveOrganizationTeam(openMembership bool, role int) bool {
	return openMembership || (role >= 1 && role < len(organizationTeamCatalogScopesByRole))
}
