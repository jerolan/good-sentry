package portal

import (
	"errors"
	"net/http"
	"net/url"
)

const organizationTeamJoinPortalPath = "/{organization}/settings/teams/{team}/join"

type browserTeamMembershipAction int

const (
	joinTeamFromDirectory browserTeamMembershipAction = iota
	leaveTeamFromDirectory
	leaveTeamFromRoster
)

func (p *portal) joinOrganizationTeamFromDirectory(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	teamSlug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(teamSlug) {
		http.NotFound(w, r)
		return
	}
	p.submitOrganizationTeamSelfMembership(w, r, session, teamSlug, joinTeamFromDirectory)
}

func (p *portal) submitOrganizationTeamSelfMembership(w http.ResponseWriter, r *http.Request,
	session browserSession, teamSlug string, action browserTeamMembershipAction,
) {
	organization := r.PathValue("organization")
	orgID, orgSlug := parseOrganizationSelector(organization)
	target := organizationTeamMembershipTarget{self: true}
	if action == leaveTeamFromRoster {
		target.minimumRole = 1
	}
	_, err := p.changeOrganizationTeamMembership(r.Context(), session, "",
		orgID, orgSlug, teamSlug, target, action != joinTeamFromDirectory)
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		if failure.status == http.StatusUnauthorized {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		http.Error(w, failure.detail, failure.status)
	case err != nil:
		readError(w, r, "change team membership from the browser", err)
	default:
		http.Redirect(w, r, organizationTeamSelfMembershipReturnPath(organization, teamSlug, action)+organizationTeamsPageQuery(r.URL.Query()), http.StatusSeeOther)
	}
}

func organizationTeamSelfMembershipReturnPath(organization, teamSlug string, action browserTeamMembershipAction) string {
	path := "/" + url.PathEscape(organization) + "/settings/teams"
	if action == leaveTeamFromRoster {
		path += "/" + teamSlug + "/members"
	}
	return path
}

func organizationTeamsPageQuery(source url.Values) string {
	if _, _, valid := catalogQuery(source); !valid {
		return ""
	}
	query := make(url.Values)
	for _, key := range []string{"limit", "cursor"} {
		if value := source.Get(key); value != "" {
			query.Set(key, value)
		}
	}
	if encoded := query.Encode(); encoded != "" {
		return "?" + encoded
	}
	return ""
}
