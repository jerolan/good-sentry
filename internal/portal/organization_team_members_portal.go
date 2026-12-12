package portal

import (
	"encoding/json"
	"net/http"
	"time"
)

const organizationTeamMembersPortalPath = "/{organization}/settings/teams/{team}/members"

type organizationTeamPageHeader struct {
	OrganizationSlug string
	TeamSlug         string
	Created          time.Time
	View             string
}

type organizationTeamRosterRow struct {
	organizationMemberRow
	RemovePath string
	LeavePath  string
}

type organizationTeamMembersPage struct {
	organizationTeamPageHeader
	Members          []organizationTeamRosterRow
	CanManageMembers bool
	MemberChoices    []organizationTeamMemberChoice
	AddMemberPath    string
	Empty            bool
	Previous         string
	Next             string
}

func (p *portal) showOrganizationTeamMembers(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	teamSlug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(teamSlug) {
		http.NotFound(w, r)
		return
	}
	query := r.URL.Query()
	limit, cursor, valid := catalogQuery(query)
	if !valid {
		http.Error(w, "Invalid member page.", http.StatusUnprocessableEntity)
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	data, err := p.readOrganizationMemberCatalog(r.Context(), session, "", orgID, slug, teamSlug, limit, cursor, true)
	switch {
	case err != nil:
		readError(w, r, "read browser team members", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case data.teamCreated == nil:
		http.NotFound(w, r)
		return
	}

	items, previous, next := datedCatalogPage(data.items, limit, cursor)
	rosterPath := "/" + data.organizationSlug + "/settings/teams/" + teamSlug + "/members"
	pageQuery := organizationTeamsPageQuery(query)
	page := organizationTeamMembersPage{
		organizationTeamPageHeader: organizationTeamPageHeader{
			OrganizationSlug: data.organizationSlug,
			TeamSlug:         teamSlug,
			Created:          data.teamCreated.UTC(),
			View:             "members",
		},
		Members:          make([]organizationTeamRosterRow, len(items)),
		CanManageMembers: data.canAssignTeam,
		MemberChoices:    data.memberChoices,
		AddMemberPath:    rosterPath + pageQuery,
		Empty:            data.hits == 0,
		Previous:         datedCatalogPageLink(query, previous),
		Next:             datedCatalogPageLink(query, next),
	}
	for i, item := range items {
		if err := json.Unmarshal(item.Document, &page.Members[i]); err != nil {
			readError(w, r, "decode browser team members", err)
			return
		}
		if data.canAssignTeam {
			if page.Members[i].ID == data.viewerMemberID {
				page.Members[i].LeavePath = rosterPath + "/leave" + pageQuery
			} else {
				page.Members[i].RemovePath = rosterPath + "/" + page.Members[i].ID + "/remove" + pageQuery
			}
		}
	}
	render(w, "organization-team-members", page)
}
