package portal

import (
	"encoding/json"
	"net/http"
)

const organizationTeamsPortalPath = "/{organization}/settings/teams"

type organizationTeamRow struct {
	Slug        string
	MembersPath string
	IsMember    bool
	MemberCount int
	Projects    []json.RawMessage
}

type organizationTeamsPage struct {
	OrganizationName string
	OrganizationSlug string
	Joined           []organizationTeamRow
	Other            []organizationTeamRow
	CanCreate        bool
	Empty            bool
	NoJoined         bool
	Previous         string
	Next             string
}

func (p *portal) showOrganizationTeams(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	query := r.URL.Query()
	limit, cursor, valid := catalogQuery(query)
	if !valid {
		http.Error(w, "Invalid team page.", http.StatusUnprocessableEntity)
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	data, err := p.readOrganizationTeamCatalog(r.Context(), session, "", orgID, slug, limit, cursor)
	switch {
	case err != nil:
		readError(w, r, "read browser organization teams", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case data.organizationSlug == "":
		http.NotFound(w, r)
		return
	}
	items, previous, next := datedCatalogPage(data.items, limit, cursor)
	page := organizationTeamsPage{
		OrganizationName: data.organizationName,
		OrganizationSlug: data.organizationSlug,
		CanCreate:        canCreateOrganizationTeam(data.viewerRole),
		Empty:            data.hits == 0,
		Previous:         datedCatalogPageLink(query, previous),
		Next:             datedCatalogPageLink(query, next),
	}
	for _, item := range items {
		var team organizationTeamRow
		if err := json.Unmarshal(item.Document, &team); err != nil {
			readError(w, r, "decode browser organization team", err)
			return
		}
		team.MembersPath = "/" + data.organizationSlug + "/settings/teams/" + team.Slug + "/members"
		if team.IsMember {
			page.Joined = append(page.Joined, team)
		} else {
			page.Other = append(page.Other, team)
		}
	}
	page.NoJoined = len(page.Joined) == 0 && len(page.Other) > 0 && data.hits == len(items)
	render(w, "organization-teams", page)
}
