package portal

import (
	_ "embed"
	"net/http"
	"slices"
	"strings"
)

const organizationLogsPortalPath = "/{organization}/logs"
const organizationLogsScriptPath = "/organization-logs.js"

//go:embed templates/organization-logs.js
var organizationLogsScript []byte

func serveOrganizationLogsScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(organizationLogsScript)
}

type organizationLogLevelFilter struct {
	Name     string
	Label    string
	Selected bool
}

type organizationLogsPage struct {
	OrganizationName string
	OrganizationSlug string
	Query            string
	Service          string
	Levels           []organizationLogLevelFilter
	HasFilters       bool
	Integrity        string
}

func (p *portal) showOrganizationLogs(w http.ResponseWriter, r *http.Request) {
	if _, allowed := p.organizationBrowserSession(w, r); !allowed {
		return
	}
	orgSlug := r.PathValue("organization")
	organizations, err := p.issueOrganizations(r.Context())
	if err != nil {
		readError(w, r, "read log organizations", err)
		return
	}
	index := slices.IndexFunc(organizations, func(org issueOrganization) bool { return org.Slug == orgSlug })
	if index < 0 {
		http.NotFound(w, r)
		return
	}
	query := r.URL.Query()
	levelSelection := structuredLogLevelSelection(query["level"])
	service := organizationLogScalarSelector(query["service"])
	page := organizationLogsPage{
		OrganizationName: organizations[index].Name,
		OrganizationSlug: orgSlug,
		Query:            query.Get("query"),
		Service:          service,
		HasFilters:       query.Get("query") != "" || len(levelSelection) != 0 || service != "",
		Integrity:        setPortalScriptPolicy(w, organizationLogsScript),
	}
	for index, level := range structuredLogLevels {
		page.Levels = append(page.Levels, organizationLogLevelFilter{
			Name: level, Label: strings.ToUpper(level[:1]) + level[1:],
			Selected: slices.Contains(levelSelection, int16(index)),
		})
	}
	const csp = "Content-Security-Policy"
	w.Header().Set(csp, w.Header().Get(csp)+"; connect-src 'self'")
	render(w, "organization-logs", page)
}
