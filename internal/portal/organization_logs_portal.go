package portal

import (
	_ "embed"
	"net/http"
	"slices"
	"strconv"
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

type organizationLogProjectFilter struct {
	ID        int64
	Label     string
	Selected  bool
	Available bool
}

type organizationLogsPage struct {
	Switcher         organizationSwitcher
	OrganizationName string
	OrganizationSlug string
	Query            string
	Service          string
	TimePreset       string
	Levels           []organizationLogLevelFilter
	Projects         []organizationLogProjectFilter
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
	selectedProjects, valid := parseProjectIssueIDs(query["project"])
	if !valid {
		http.Error(w, "Invalid project filter.", http.StatusUnprocessableEntity)
		return
	}
	projects, err := p.sharedAccounts.projectsForOrganization(r.Context(), &orgSlug)
	if err != nil {
		readError(w, r, "read log projects", err)
		return
	}
	levelSelection := structuredLogLevelSelection(query["level"])
	service := organizationLogScalarSelector(query["service"])
	timePreset := organizationLogScalarSelector(query["start"])
	switch timePreset {
	case "", "now-1h", "now-1d", "now-7d", "now-14d", "now-30d":
	default:
		timePreset = "custom"
	}
	if organizationLogScalarSelector(query["end"]) != "" {
		timePreset = "custom"
	}
	switcher := newOrganizationSwitcher(organizations, orgSlug, "logs")
	page := organizationLogsPage{
		Switcher:         switcher,
		OrganizationName: organizations[index].Name,
		OrganizationSlug: orgSlug,
		Query:            query.Get("query"),
		Service:          service,
		TimePreset:       timePreset,
		HasFilters:       query.Get("query") != "" || len(levelSelection) != 0 || service != "" || len(selectedProjects) != 0 || timePreset != "",
		Integrity:        setPortalScriptPolicy(w, organizationLogsScript, switcher.Integrity),
	}
	for index, level := range structuredLogLevels {
		page.Levels = append(page.Levels, organizationLogLevelFilter{
			Name: level, Label: strings.ToUpper(level[:1]) + level[1:],
			Selected: slices.Contains(levelSelection, int16(index)),
		})
	}
	remaining := make(map[int64]bool, len(selectedProjects))
	for _, id := range selectedProjects {
		remaining[id] = true
	}
	for _, item := range projects {
		page.Projects = append(page.Projects, organizationLogProjectFilter{
			ID: item.ID, Label: item.Name, Selected: remaining[item.ID], Available: true,
		})
		delete(remaining, item.ID)
	}
	for _, id := range selectedProjects {
		if remaining[id] {
			page.Projects = append(page.Projects, organizationLogProjectFilter{
				ID: id, Label: "Unavailable project (" + strconv.FormatInt(id, 10) + ")", Selected: true,
			})
			delete(remaining, id)
		}
	}
	const csp = "Content-Security-Policy"
	w.Header().Set(csp, w.Header().Get(csp)+"; connect-src 'self'")
	render(w, "organization-logs", page)
}
