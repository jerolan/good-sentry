package portal

import "net/http"

type organizationSwitcher struct {
	Organizations []issueOrganization
	Current       string
	Section       string
	Integrity     string
}

func newOrganizationSwitcher(organizations []issueOrganization, current, section string) organizationSwitcher {
	if len(organizations) < 2 {
		return organizationSwitcher{}
	}
	return organizationSwitcher{organizations, current, section, portalScriptIntegrity(organizationNavigationScript)}
}

func (p *portal) settingsSwitcher(w http.ResponseWriter, r *http.Request, slug, section string) (organizationSwitcher, bool) {
	organizations, err := p.issueOrganizations(r.Context())
	if err != nil {
		readError(w, r, "list organization memberships", err)
		return organizationSwitcher{}, false
	}
	switcher := newOrganizationSwitcher(organizations, slug, section)
	if switcher.Integrity != "" {
		setPortalScriptPolicy(w, organizationNavigationScript)
	}
	return switcher, true
}
