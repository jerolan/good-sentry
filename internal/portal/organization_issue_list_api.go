package portal

import (
	"net/http"
	"net/url"
	"time"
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
	projects, validProjects := parseProjectIssueIDs(parameters["project"])
	ids, validIDs := parseProjectIssueIDs(parameters["id"])
	environments := parameters["environment"]
	rawQuery := parameters.Get("query")
	query, eventID, validQuery := parseIssueListSearch(rawQuery)
	shortProject, shortNumber := parseIssueListShortLookup(parameters.Get("shortIdLookup"), rawQuery)
	now := time.Now()
	start, validStart := parseIssueDateBound(parameters, "start", now)
	end, validEnd := parseIssueDateBound(parameters, "end", now)
	valid := validProjects && validIDs && validQuery && validStart && validEnd && validIssueEnvironmentFilters(environments) && err == nil
	for key := range parameters {
		switch key {
		case "limit", "cursor", "sort", "project", "id", "environment", "query", "shortIdLookup", "start", "end":
		default:
			valid = false
		}
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	input := issueListRequest{
		credentials:  []any{session.accountID, session.passwordVersion[:], token, glitchTipEventScopes, orgID, orgSlug},
		projectIDs:   projects,
		ids:          ids,
		environments: environments,
		query:        query,
		eventID:      eventID,
		shortProject: shortProject,
		shortNumber:  shortNumber,
		start:        start,
		end:          end,
		valid:        valid,
	}
	p.serveIssueList(w, r, parameters, input)
}
