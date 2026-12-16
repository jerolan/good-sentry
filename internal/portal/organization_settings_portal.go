package portal

import (
	"encoding/json"
	"net/http"
	"strconv"
)

const organizationSettingsPortalPath = "/{organization}/settings"

type signInProvider struct {
	ID                                            int64
	Provider, ClientID                            string
	Name, Brand, ServerURL, CallbackURL, LoginURL string
}

type organizationSettingsPage struct {
	Switcher  organizationSwitcher `json:"-"`
	Providers []signInProvider
	Editing   *signInProvider
	Name      string
	Slug      string
	Projects  []json.RawMessage
	Teams     []json.RawMessage
	CanEdit   bool
	Draft     string
	Error     string
}

func (p *portal) organizationSettings(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	organization, err := p.queryOrganizationDetail(r.Context(), session, "", orgID, slug, false, nil)
	if err != nil {
		readError(w, r, "read organization settings", err)
		return
	}
	if !organization.authenticated {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if len(organization.document) == 0 {
		http.NotFound(w, r)
		return
	}
	var page organizationSettingsPage
	if err := json.Unmarshal(organization.document, &page); err != nil {
		readError(w, r, "decode organization settings", err)
		return
	}
	role := organization.viewerRole
	page.CanEdit = role >= 0 && role < len(organizationDetailScopeByRole) &&
		organizationDetailScopeByRole[role]&organizationDetailTokenWriteScopes != 0
	if page.CanEdit {
		providers, err := p.organizationProviders(r.Context(), session, "", orgID, slug)
		if err != nil {
			readError(w, r, "load sign-in providers", err)
			return
		}
		if !providers.roleAllowed {
			http.NotFound(w, r)
			return
		}
		if err := json.Unmarshal(providers.document, &page.Providers); err != nil {
			readError(w, r, "decode sign-in providers", err)
			return
		}
	}
	if selection := r.URL.Query().Get("editProvider"); selection != "" {
		for i, provider := range page.Providers {
			if provider.Provider == "openid_connect" && strconv.FormatInt(provider.ID, 10) == selection {
				page.Editing = &page.Providers[i]
				break
			}
		}
		if page.Editing == nil {
			http.NotFound(w, r)
			return
		}
	}
	page.Switcher, allowed = p.settingsSwitcher(w, r, page.Slug, "settings")
	if !allowed {
		return
	}
	page.Draft = page.Name
	if r.Method == http.MethodPost {
		p.submitOrganizationSettings(w, r, session, orgID, slug, page)
		return
	}
	render(w, "organization-settings", page)
}

func (p *portal) submitOrganizationSettings(w http.ResponseWriter, r *http.Request, session browserSession,
	orgID int, slug string, page organizationSettingsPage,
) {
	if !page.CanEdit {
		http.Error(w, "You do not have permission to change this organization.", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		page.Error = "Enter a valid organization name."
		renderStatus(w, http.StatusUnprocessableEntity, "organization-settings", page)
		return
	}
	page.Draft = r.PostForm.Get("name")
	if !r.PostForm.Has("name") {
		page.Error = "Enter an organization name."
		renderStatus(w, http.StatusUnprocessableEntity, "organization-settings", page)
		return
	}
	if issue := validateOrganizationNameUpdate(page.Draft); issue != nil {
		page.Error = issue.message
		renderStatus(w, http.StatusUnprocessableEntity, "organization-settings", page)
		return
	}
	if page.Draft != page.Name {
		updated, err := p.queryOrganizationDetail(r.Context(), session, "", orgID, slug, true, &page.Draft)
		switch {
		case err != nil:
			readError(w, r, "change organization name from settings", err)
			return
		case !updated.authenticated:
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		case updated.viewerRole < 0:
			http.NotFound(w, r)
			return
		case !updated.roleAllowed:
			http.Error(w, "You do not have permission to change this organization.", http.StatusForbidden)
			return
		case len(updated.document) == 0:
			http.NotFound(w, r)
			return
		}
	}
	http.Redirect(w, r, "/"+page.Slug+"/settings", http.StatusSeeOther)
}
