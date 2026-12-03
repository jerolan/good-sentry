package portal

import (
	"net/http"
	"net/url"
)

const organizationIssueListPath = "/api/0/organizations/{organization}/issues/{$}"

func (p *portal) organizationIssueListAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	parameters, err := url.ParseQuery(r.URL.RawQuery)
	limit, cursor, valid := catalogQuery(parameters)
	projects, validProjects := parseProjectIssueIDs(parameters["project"])
	environments := parameters["environment"]
	query, eventID, validQuery := parseIssueListSearch(parameters.Get("query"))
	valid = valid && validProjects && validQuery && validIssueEnvironmentFilters(environments) && err == nil &&
		(!parameters.Has("sort") || parameters.Get("sort") == "-last_seen")
	for key := range parameters {
		switch key {
		case "limit", "cursor", "sort", "project", "environment", "query":
		default:
			valid = false
		}
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	input := issueListRequest{
		credentials:  []any{session.accountID, session.passwordVersion[:], token, glitchTipEventScopes, orgID, orgSlug},
		projectIDs:   projects,
		environments: environments,
		query:        query,
		eventID:      eventID,
		column:       "last_seen",
		descending:   true,
		valid:        valid,
	}
	serveIssueListPage(p, w, r, input, limit, cursor, formatCatalogTime)
}
