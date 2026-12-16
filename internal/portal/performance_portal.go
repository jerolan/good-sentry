package portal

import (
	_ "embed"
	"net/http"
	"slices"
)

//go:embed templates/performance.js
var performanceScript []byte

func (p *portal) showPerformance(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.organizationBrowserSession(w, r); !ok {
		return
	}
	slug := r.PathValue("organization")
	organizations, err := p.issueOrganizations(r.Context())
	if err != nil {
		readError(w, r, "read performance organizations", err)
		return
	}
	i := slices.IndexFunc(organizations, func(item issueOrganization) bool { return item.Slug == slug })
	group := r.PathValue("group")
	if i < 0 || (group != "" && positiveID(group) == 0) {
		http.NotFound(w, r)
		return
	}
	projects, err := p.sharedAccounts.projectsForOrganization(r.Context(), &slug)
	if err != nil {
		readError(w, r, "read performance projects", err)
		return
	}
	names := make(map[int64]string)
	for _, project := range projects {
		names[project.ID] = project.Name
	}
	switcher := newOrganizationSwitcher(organizations, slug, "performance/transaction-groups")
	integrity := setPortalScriptPolicy(w, performanceScript, switcher.Integrity)
	const csp = "Content-Security-Policy"
	w.Header().Set(csp, w.Header().Get(csp)+"; connect-src 'self'")
	render(w, "performance", struct {
		Switcher         organizationSwitcher
		Organization     issueOrganization
		Group, Integrity string
		Projects         map[int64]string
	}{switcher, organizations[i], group, integrity, names})
}
