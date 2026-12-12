package portal

import (
	"errors"
	"net/http"
	"net/url"
)

func (p *portal) addOrganizationTeamMemberFromRoster(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	teamSlug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(teamSlug) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Choose an organization member.", http.StatusUnprocessableEntity)
		return
	}
	memberID := positiveID(r.PostForm.Get("member"))
	if memberID == 0 {
		http.Error(w, "Choose an organization member.", http.StatusUnprocessableEntity)
		return
	}
	organization := r.PathValue("organization")
	orgID, orgSlug := parseOrganizationSelector(organization)
	_, err := p.changeOrganizationTeamMembership(r.Context(), session, "",
		orgID, orgSlug, teamSlug, organizationTeamMembershipTarget{memberID: memberID, delegated: true}, false)
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		if failure.status == http.StatusUnauthorized {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		http.Error(w, failure.detail, failure.status)
	case err != nil:
		readError(w, r, "add team member from the browser", err)
	default:
		path := "/" + url.PathEscape(organization) + "/settings/teams/" + teamSlug + "/members"
		http.Redirect(w, r, path+organizationTeamsPageQuery(r.URL.Query()), http.StatusSeeOther)
	}
}
