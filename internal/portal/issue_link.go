package portal

import (
	"net/http"
	"strconv"
)

const organizationIssueLinkPath = "/{organization}/issues/{issue}"

const organizationIssueLinkProjectSQL = `
SELECT p.id FROM issue_events_issue i
JOIN projects_project p ON p.id = i.project_id
JOIN issue_events_issueindex x ON x.issue_id = i.id AND x.organization_id = p.organization_id
JOIN organizations_ext_organization o ON o.id = p.organization_id
WHERE o.slug = $1 AND i.id = $2 AND NOT i.is_deleted AND NOT p.is_deleted AND NOT o.is_deleted
	AND ($3::bigint = 0 OR EXISTS (
		SELECT 1 FROM organizations_ext_organizationuser m
		WHERE m.organization_id = o.id AND m.user_id = $3
	))
`

func (p *portal) showOrganizationIssueLink(w http.ResponseWriter, r *http.Request) {
	issueID := positiveID(r.PathValue("issue"))
	if issueID == 0 {
		http.NotFound(w, r)
		return
	}

	var projectID int64
	ctx := r.Context()
	err := p.db.QueryRow(ctx, organizationIssueLinkProjectSQL, r.PathValue("organization"),
		issueID, currentAccountID(ctx)).Scan(&projectID)
	if err != nil {
		readError(w, r, "resolve organization issue link", err)
		return
	}
	detail := "/projects/" + strconv.FormatInt(projectID, 10) + "/issues/" + strconv.FormatInt(issueID, 10)
	http.Redirect(w, r, detail, http.StatusFound)
}
