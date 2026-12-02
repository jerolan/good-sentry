package portal

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"time"
)

const organizationTeamSettingsPortalPath = "/{organization}/settings/teams/{team}/settings"
const organizationTeamSlugEditorPath = "/organization-team-slug-editor.js"

//go:embed templates/organization-team-slug-editor.js
var organizationTeamSlugEditorScript []byte

func serveOrganizationTeamSlugEditorScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(organizationTeamSlugEditorScript)
}

type organizationTeamSettingsPage struct {
	organizationTeamPageHeader
	Draft     string
	CanRename bool
	CanDelete bool
	Error     string
	Integrity string
}

func (p *portal) showOrganizationTeamSettings(w http.ResponseWriter, r *http.Request) {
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
	data, err := p.readOrganizationTeamDetail(r.Context(), session, "", orgID, orgSlug, teamSlug)
	switch {
	case err != nil:
		readError(w, r, "read browser team settings", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case len(data.document) == 0:
		http.NotFound(w, r)
		return
	}
	var team struct {
		DateCreated time.Time
	}
	if err := json.Unmarshal(data.document, &team); err != nil {
		readError(w, r, "decode browser team settings", err)
		return
	}
	roles := organizationTeamCatalogScopesByRole
	page := organizationTeamSettingsPage{
		organizationTeamPageHeader: organizationTeamPageHeader{
			OrganizationSlug: data.organizationSlug,
			TeamSlug:         teamSlug,
			Created:          team.DateCreated.UTC(),
			View:             "settings",
		},
		Draft:     teamSlug,
		CanRename: data.viewerRole >= 0 && data.viewerRole < len(roles) && roles[data.viewerRole]&glitchTipTeamWriteScopes != 0,
		CanDelete: canDeleteOrganizationTeam(data.viewerRole),
	}
	if page.CanRename {
		page.Integrity = setPortalScriptPolicy(w, organizationTeamSlugEditorScript)
	}
	if r.Method == http.MethodPost {
		p.submitOrganizationTeamSlug(w, r, session, orgID, orgSlug, page)
		return
	}
	render(w, "organization-team-settings", page)
}

func (p *portal) submitOrganizationTeamSlug(w http.ResponseWriter, r *http.Request, session browserSession,
	orgID int, orgSlug string, page organizationTeamSettingsPage,
) {
	if !page.CanRename {
		http.Error(w, "You do not have permission to rename this team.", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		page.Error = "Enter a team slug."
		renderStatus(w, http.StatusUnprocessableEntity, "organization-team-settings", page)
		return
	}
	page.Draft = r.PostForm.Get("slug")
	if issue := validateOrganizationTeamSlug(page.Draft); issue != nil {
		page.Error = issue.Message
		renderStatus(w, http.StatusUnprocessableEntity, "organization-team-settings", page)
		return
	}
	path := "/" + page.OrganizationSlug + "/settings/teams/"
	if page.Draft == page.TeamSlug {
		http.Redirect(w, r, path+page.TeamSlug+"/settings", http.StatusSeeOther)
		return
	}
	data, err := p.renameOrganizationTeam(r.Context(), session, "", orgID, orgSlug, page.TeamSlug, &page.Draft)
	switch {
	case organizationTeamRenameConflict(err):
		page.Error = organizationTeamConflictMessage
		renderStatus(w, http.StatusConflict, "organization-team-settings", page)
	case err != nil:
		readError(w, r, "rename team from the browser", err)
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case data.viewerRole < 0 || (data.roleAllowed && len(data.document) == 0):
		http.NotFound(w, r)
	case !data.roleAllowed:
		http.Error(w, "You do not have permission to rename this team.", http.StatusForbidden)
	default:
		http.Redirect(w, r, path+page.Draft+"/settings", http.StatusSeeOther)
	}
}
