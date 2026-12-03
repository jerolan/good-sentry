package portal

import (
	"encoding/json"
	"net/http"
	"strings"
)

const organizationIssueShortPath = "/api/0/organizations/{organization}/shortids/{short}/{$}"

var organizationIssueShortSQL = projectEventAccessSQL + `,
visible_issue AS (
	SELECT issue.id, project.id AS project_id, project.organization_id
	FROM visible_project project
	JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
	WHERE issue.short_id = $8::integer
	ORDER BY issue.id
	LIMIT 1
), document AS (
	SELECT organization.slug, jsonb_build_object(` + issueRecordDocumentFieldsSQL + `) AS summary
	FROM visible_issue scope` + issueRecordDocumentJoinsSQL + `
	JOIN organizations_ext_organization organization ON organization.id = scope.organization_id
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT slug FROM document), ''), (SELECT summary FROM document)
`

func (p *portal) organizationIssueShortAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	projectSlug, shortNumber := parseGlitchTipIssueShortID(r.PathValue("short"))
	var authenticated, allowed bool
	var matchedOrganization string
	var raw json.RawMessage
	err := p.db.QueryRow(r.Context(), organizationIssueShortSQL,
		session.accountID, session.passwordVersion[:], token, glitchTipEventScopes, orgID, orgSlug,
		projectSlug, shortNumber, strings.TrimRight(p.publicURL.String(), "/"),
	).Scan(&authenticated, &allowed, &matchedOrganization, &raw)
	switch {
	case err != nil:
		readError(w, r, "resolve organization issue short ID", err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, projectEventScopeError)
		return
	case shortNumber == nil || len(raw) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	summary, err := decodeIssueRecordDocument(raw, projectSlug, int64(*shortNumber))
	if err != nil {
		readError(w, r, "decode issue short ID result", err)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"organizationSlug": matchedOrganization,
		"projectSlug":      projectSlug,
		"groupId":          summary["id"],
		"group":            summary,
		"shortId":          summary["shortId"],
	})
}
