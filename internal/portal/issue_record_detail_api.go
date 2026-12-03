package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const (
	issueCommitListPath               = "/api/0/issues/{issue}/commits/{$}"
	organizationIssueCommitListPath   = "/api/0/organizations/{organization}/issues/{issue}/commits/{$}"
	issueRecordDetailPath             = "/api/0/issues/{issue}/{$}"
	organizationIssueRecordDetailPath = "/api/0/organizations/{organization}/issues/{issue}/{$}"
)

var issueRecordDocumentFieldsSQL = fmt.Sprintf(`
		'id', issue.id::text,
		'title', issue.title,
		'culprit', COALESCE(issue.culprit, ''),
		'count', observed.count::text,
		'type', (ARRAY['default', 'error', 'csp'])[issue.type + 1],
		'level', (ARRAY['sample', 'debug', 'info', 'warning', 'error', 'fatal'])[observed.level + 1],
		'status', (ARRAY['unresolved', 'resolved', 'ignored'])[observed.status + 1],
		'metadata', issue.metadata,
		'project', jsonb_build_object('id', project.id::text, 'slug', project.slug,
			'name', project.name, 'platform', project.platform),
		'numComments', (SELECT COUNT(*) FROM issue_events_comment WHERE issue_id = issue.id),
		'stats', '{"24h":[]}'::jsonb,
		'shareId', NULL, 'logger', NULL, 'subscriptionDetails', NULL,
		'userCount', 0, 'matchingEventId', NULL,
		'permalink', $9::text || '/' || project.slug || '/issues/' || issue.id::text,
		'statusDetails', CASE WHEN observed.status = 1 AND resolved_release.id IS NOT NULL
			THEN jsonb_build_object('inRelease', resolved_release.version) ELSE '{}'::jsonb END,
		'firstRelease', CASE WHEN first_release.id IS NOT NULL THEN jsonb_build_object(
			'version', first_release.version, 'shortVersion', first_release.version,
			'dateCreated', %s, 'dateReleased', %s) END,
		'lastRelease', CASE WHEN last_release.id IS NOT NULL THEN jsonb_build_object(
			'version', last_release.version, 'shortVersion', last_release.version,
			'dateCreated', %s, 'dateReleased', %s) END,
		'firstSeen', %s,
		'lastSeen', %s,
		'assignedTo', CASE
			WHEN assignee.id IS NOT NULL THEN jsonb_build_object(
				'type', 'user', 'id', assignee.id::text, 'email', assignee.email, 'username', assignee.email,
				'name', COALESCE(NULLIF(assignee.name, ''), assignee.email), 'slug', NULL)
			WHEN team.id IS NOT NULL THEN jsonb_build_object(
				'type', 'team', 'id', team.id::text, 'name', team.slug, 'slug', team.slug,
				'username', NULL, 'email', NULL)
		END
`, fmt.Sprintf(accountProfileDateSQL, "first_release.created"), fmt.Sprintf(accountProfileDateSQL, "first_release.released"),
	fmt.Sprintf(accountProfileDateSQL, "last_release.created"), fmt.Sprintf(accountProfileDateSQL, "last_release.released"),
	fmt.Sprintf(accountProfileDateSQL, "issue.first_seen"), fmt.Sprintf(accountProfileDateSQL, "observed.last_seen"))

const issueRecordDocumentJoinsSQL = `
	JOIN issue_events_issue issue ON issue.id = scope.id
	JOIN projects_project project ON project.id = scope.project_id
	JOIN issue_events_issueindex observed ON observed.issue_id = scope.id AND observed.organization_id = scope.organization_id
	LEFT JOIN releases_release first_release ON first_release.id = issue.first_release_id
		AND first_release.organization_id = scope.organization_id
	LEFT JOIN releases_release last_release ON last_release.id = observed.last_release_id
		AND last_release.organization_id = scope.organization_id
	LEFT JOIN releases_release resolved_release ON resolved_release.id = issue.resolved_in_release_id
		AND resolved_release.organization_id = scope.organization_id
	LEFT JOIN organizations_ext_organizationuser assigned_member ON assigned_member.id = issue.assigned_to_org_user_id
		AND assigned_member.organization_id = scope.organization_id
	LEFT JOIN users_user assignee ON assignee.id = assigned_member.user_id
	LEFT JOIN teams_team team ON team.id = issue.assigned_to_team_id AND team.organization_id = scope.organization_id
`

var issueRecordDetailSQL = issueEventAccessSQL + `,
document AS (
	SELECT project.slug, issue.short_id, jsonb_build_object(
		` + issueRecordDocumentFieldsSQL + `,
		'userReportCount', (SELECT COUNT(*) FROM issue_events_userreport
			WHERE issue_id = issue.id AND project_id = scope.project_id)
	) AS value
	FROM visible_issue scope` + issueRecordDocumentJoinsSQL + `
)
` + issueRecordAccessResultSQL + `,
	(SELECT value FROM document),
	COALESCE((SELECT slug FROM document), ''),
	COALESCE((SELECT short_id FROM document), -1)
`

const issueRecordAccessResultSQL = `SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	NOT $5::boolean OR EXISTS (
		SELECT 1 FROM credential c
		JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
		JOIN organizations_ext_organization organization ON organization.id = member.organization_id
		WHERE NOT organization.is_deleted AND (
			($6::int <> 0 AND organization.id = $6) OR ($6 = 0 AND $7 <> '' AND organization.slug = $7)
		)
	)
`

var issueCommitListSQL = issueEventAccessSQL + `,
document AS (
    SELECT ` + glitchTipReleaseCommitDocumentSQL + ` AS value
    FROM visible_issue scope
    JOIN issue_events_issue issue ON issue.id = scope.id
    LEFT JOIN releases_release r ON r.id = issue.first_release_id AND r.organization_id = scope.organization_id
)
` + issueRecordAccessResultSQL + `, (SELECT value FROM document)`

func (p *portal) issueRecordDetailAPI(w http.ResponseWriter, r *http.Request) {
	p.serveIssueRecordRead(w, r, false)
}

func (p *portal) issueCommitListAPI(w http.ResponseWriter, r *http.Request) {
	p.serveIssueRecordRead(w, r, true)
}

func (p *portal) serveIssueRecordRead(w http.ResponseWriter, r *http.Request, commits bool) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	organization := r.PathValue("organization")
	orgID, orgSlug := glitchTipAPIOrganization(organization)
	issueID, parseErr := strconv.ParseUint(r.PathValue("issue"), 10, 63)
	if parseErr != nil {
		issueID = 0
	}
	var authenticated, allowed, organizationVisible bool
	var raw json.RawMessage
	var slug string
	var shortID int64
	query := issueRecordDetailSQL
	arguments := []any{session.accountID, session.passwordVersion[:], token, glitchTipEventScopes,
		organization != "", orgID, orgSlug, int64(issueID)}
	destination := []any{&authenticated, &allowed, &organizationVisible, &raw}
	if commits {
		query = issueCommitListSQL
	} else {
		arguments = append(arguments, strings.TrimRight(p.publicURL.String(), "/"))
		destination = append(destination, &slug, &shortID)
	}
	err := p.db.QueryRow(r.Context(), query, arguments...).Scan(destination...)
	switch {
	case err != nil:
		readError(w, r, "read issue detail", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case issueID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	case !allowed:
		detail := "Permission denied"
		if organization != "" {
			detail = projectEventScopeError
		}
		writeGlitchTipAPIError(w, http.StatusForbidden, detail)
	case !organizationVisible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case len(raw) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	case commits:
		_, _ = w.Write(raw)
	default:
		writeIssueRecordDocument(w, r, raw, slug, shortID)
	}
}

func writeIssueRecordDocument(w http.ResponseWriter, r *http.Request, raw json.RawMessage, slug string, shortID int64) {
	document, err := decodeIssueRecordDocument(raw, slug, shortID)
	if err != nil {
		readError(w, r, "decode issue detail", err)
		return
	}
	_ = json.NewEncoder(w).Encode(document)
}

func decodeIssueRecordDocument(raw json.RawMessage, slug string, shortID int64) (map[string]json.RawMessage, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	document["shortId"], _ = json.Marshal(displayShortID(project{Slug: slug}, shortID))
	return document, nil
}
