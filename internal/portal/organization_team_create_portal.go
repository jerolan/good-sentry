package portal

import (
	"net/http"
	"strings"
	"time"
)

const organizationTeamCreatePortalPath = "/{organization}/settings/teams/new"

type organizationTeamCreatePage struct {
	OrganizationName string
	OrganizationSlug string
	Draft            string
	Error            string
}

func canCreateOrganizationTeam(role int) bool {
	return role >= 0 && role < len(organizationTeamCatalogScopesByRole) &&
		organizationTeamCatalogScopesByRole[role]&glitchTipTeamCreateScopes != 0
}

func (p *portal) organizationTeamCreatePortal(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	data, err := p.readOrganizationTeamCatalog(r.Context(), session, "", orgID, slug, 0, catalogCursor[time.Time]{})
	switch {
	case err != nil:
		readError(w, r, "read organization team form", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case data.organizationSlug == "":
		http.NotFound(w, r)
		return
	case !canCreateOrganizationTeam(data.viewerRole):
		http.Error(w, "You do not have permission to create a team.", http.StatusForbidden)
		return
	}

	page := organizationTeamCreatePage{OrganizationName: data.organizationName, OrganizationSlug: data.organizationSlug}
	if r.Method != http.MethodPost {
		render(w, "create-organization-team", page)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil || !r.PostForm.Has("slug") {
		page.Error = "Enter a team slug."
		renderStatus(w, http.StatusUnprocessableEntity, "create-organization-team", page)
		return
	}
	page.Draft = strings.ReplaceAll(r.PostForm.Get("slug"), " ", "-")
	if issue := validateOrganizationTeamSlug(page.Draft); issue != nil {
		page.Error = issue.Message
		renderStatus(w, http.StatusUnprocessableEntity, "create-organization-team", page)
		return
	}
	created, err := p.createOrganizationTeam(r.Context(), session, "", orgID, slug, &page.Draft)
	switch {
	case err != nil:
		readError(w, r, "create organization team from the browser", err)
	case !created.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	case created.viewerRole < 0:
		http.NotFound(w, r)
	case !created.roleAllowed:
		http.Error(w, "You do not have permission to create a team.", http.StatusForbidden)
	case len(created.document) == 0:
		page.Error = organizationTeamConflictMessage
		renderStatus(w, http.StatusConflict, "create-organization-team", page)
	default:
		http.Redirect(w, r, "/"+page.OrganizationSlug+"/settings/teams", http.StatusSeeOther)
	}
}
