package portal

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

const organizationTeamRemoveMemberPortalPath = "/{organization}/settings/teams/{team}/members/{member}/remove"

const organizationTeamRemovalConfirmationSQL = organizationTeamMembershipTargetSQL + `
removal_target AS (
	SELECT scope.slug, COALESCE(account.email, member.email) AS email,
		assignment.can_change AS allowed
	FROM team_assignment assignment
	JOIN teams_team_members link ON link.team_id = assignment.team_id
		AND link.organizationuser_id = assignment.member_id
	JOIN organizations_ext_organizationuser member ON member.id = link.organizationuser_id
	LEFT JOIN users_user account ON account.id = member.user_id
	CROSS JOIN organization_scope scope
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM removal_target),
	EXISTS (SELECT 1 FROM removal_target WHERE allowed),
	COALESCE((SELECT slug FROM removal_target WHERE allowed), ''),
	COALESCE((SELECT email FROM removal_target WHERE allowed), '')`

type organizationTeamRemoveMemberPage struct {
	TeamSlug string
	Email    string
	Action   string
	Roster   string
}

func (p *portal) organizationTeamRemoveMemberPortal(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	teamSlug := r.PathValue("team")
	memberID := positiveID(r.PathValue("member"))
	if !projectRESTSlugPattern.MatchString(teamSlug) || memberID == 0 {
		http.NotFound(w, r)
		return
	}
	organization := r.PathValue("organization")
	orgID, orgSlug := glitchTipAPIOrganization(organization)
	if r.Method == http.MethodPost {
		p.removeOrganizationTeamMemberFromRoster(w, r, session, orgID, orgSlug, teamSlug, memberID)
		return
	}

	var authenticated, found, permitted bool
	var canonicalSlug, email string
	err := p.db.QueryRow(r.Context(), organizationTeamRemovalConfirmationSQL, session.accountID, session.passwordVersion[:],
		"", organizationTeamDetailReadScopes, orgID, orgSlug, teamSlug, organizationTeamCatalogScopesByRole[:],
		false, memberID, glitchTipTeamWriteScopes, true, 0,
	).Scan(&authenticated, &found, &permitted, &canonicalSlug, &email)
	switch {
	case err != nil:
		readError(w, r, "read browser team member removal confirmation", err)
	case !authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case !found:
		http.NotFound(w, r)
	case !permitted:
		http.Error(w, "You do not have permission to remove this team member.", http.StatusForbidden)
	default:
		path := "/" + canonicalSlug + "/settings/teams/" + teamSlug + "/members"
		query := organizationTeamsPageQuery(r.URL.Query())
		render(w, "organization-team-remove-member", organizationTeamRemoveMemberPage{
			TeamSlug: teamSlug,
			Email:    email,
			Action:   path + "/" + strconv.FormatInt(memberID, 10) + "/remove" + query,
			Roster:   path + query,
		})
	}
}

func (p *portal) removeOrganizationTeamMemberFromRoster(w http.ResponseWriter, r *http.Request,
	session browserSession, orgID int, orgSlug, teamSlug string, memberID int64,
) {
	_, err := p.changeOrganizationTeamMembership(r.Context(), session, "",
		orgID, orgSlug, teamSlug, organizationTeamMembershipTarget{memberID: memberID, delegated: true}, true)
	var failure *organizationMemberWriteError
	switch {
	case errors.As(err, &failure):
		if failure.status == http.StatusUnauthorized {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		http.Error(w, failure.detail, failure.status)
	case err != nil:
		readError(w, r, "remove team member from the browser", err)
	default:
		path := "/" + url.PathEscape(r.PathValue("organization")) + "/settings/teams/" + teamSlug + "/members"
		http.Redirect(w, r, path+organizationTeamsPageQuery(r.URL.Query()), http.StatusSeeOther)
	}
}
