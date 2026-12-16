package portal

import (
	"encoding/json"
	"net/http"
)

const organizationTeamsPortalPath = "/{organization}/settings/teams"

type organizationTeamRow struct {
	Slug        string
	MembersPath string
	JoinPath    string
	LeavePath   string
	IsMember    bool
	MemberCount int
	Projects    []json.RawMessage
}

type organizationTeamTable struct {
	Rows     []organizationTeamRow
	CanJoin  bool
	CanLeave bool
}

type organizationTeamsPage struct {
	Switcher         organizationSwitcher `json:"-"`
	OrganizationName string
	OrganizationSlug string
	Joined           organizationTeamTable
	Other            organizationTeamTable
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
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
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
	switcher, ok := p.settingsSwitcher(w, r, data.organizationSlug, "settings/teams")
	if !ok {
		return
	}
	page := organizationTeamsPage{
		Switcher:         switcher,
		OrganizationName: data.organizationName,
		OrganizationSlug: data.organizationSlug,
		CanCreate:        canCreateOrganizationTeam(data.viewerRole),
		Joined:           organizationTeamTable{CanLeave: canLeaveOrganizationTeam(data.openMembership, data.viewerRole)},
		Other:            organizationTeamTable{CanJoin: data.openMembership || data.viewerRole == 2 || data.viewerRole == 3},
		Empty:            data.hits == 0,
		Previous:         datedCatalogPageLink(query, previous),
		Next:             datedCatalogPageLink(query, next),
	}
	returnQuery := organizationTeamsPageQuery(query)
	for _, item := range items {
		var team organizationTeamRow
		if err := json.Unmarshal(item.Document, &team); err != nil {
			readError(w, r, "decode browser organization team", err)
			return
		}
		teamPath := "/" + data.organizationSlug + "/settings/teams/" + team.Slug
		team.MembersPath = teamPath + "/members"
		if team.IsMember {
			team.LeavePath = teamPath + "/leave" + returnQuery
			page.Joined.Rows = append(page.Joined.Rows, team)
		} else {
			team.JoinPath = teamPath + "/join" + returnQuery
			page.Other.Rows = append(page.Other.Rows, team)
		}
	}
	page.NoJoined = len(page.Joined.Rows) == 0 && len(page.Other.Rows) > 0 && data.hits == len(items)
	render(w, "organization-teams", page)
}
