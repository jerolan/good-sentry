package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var issueUserReportRowsSQL = issueEventAccessSQL + `,
reports AS NOT MATERIALIZED (
	SELECT report.id, report.created, report.event_id, report.name, report.email, report.comments
	FROM visible_issue scope
	JOIN issue_events_userreport report ON report.issue_id = scope.id AND report.project_id = scope.project_id
	WHERE ($9::bigint = 0 OR scope.project_id = $9)
), page AS (
	SELECT report.* FROM reports report
	WHERE ($11::timestamptz IS NULL AND ($10::timestamptz IS NULL OR report.created < $10))
		OR ($11 IS NOT NULL AND (report.created, report.id) < ($11, $12::bigint))
	ORDER BY report.created DESC, report.id DESC
	OFFSET $13 LIMIT $14
)
` + issueRecordAccessResultSQL + `,
	(SELECT count(*) FROM (SELECT 1 FROM reports LIMIT 1000) counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', report.id, 'position', report.created, 'document', jsonb_build_object(
				'id', report.id, 'dateCreated', ` + fmt.Sprintf(accountProfileDateSQL, "report.created") + `,
				'eventID', replace(report.event_id::text, '-', ''),
				'event', jsonb_build_object('eventId', replace(report.event_id::text, '-', '')),
				'user', NULL, 'name', report.name, 'email', report.email, 'comments', report.comments
			)
		) ORDER BY report.created DESC, report.id DESC)
		FROM page report
	), '[]'::jsonb)
`

var issueUserReportRowsReverseSQL = strings.NewReplacer(" < ", " > ", " DESC", " ASC").Replace(issueUserReportRowsSQL)

type issueUserReportCatalog struct {
	authenticated       bool
	allowed             bool
	organizationVisible bool
	hits                int
	rows                []datedCatalogItem
}

func (p *portal) readIssueUserReports(r *http.Request, projectID int64, limit int, cursor catalogCursor[time.Time]) (issueUserReportCatalog, error) {
	session, token := p.accountAPICredentials(r)
	organization := r.PathValue("organization")
	orgID, orgSlug := glitchTipAPIOrganization(organization)
	statement := issueUserReportRowsSQL
	if cursor.Reverse {
		statement = issueUserReportRowsReverseSQL
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}
	var data issueUserReportCatalog
	err := p.db.QueryRow(r.Context(), statement, session.accountID, session.passwordVersion[:], token,
		glitchTipEventScopes, organization != "", orgID, orgSlug, positiveID(r.PathValue("issue")), projectID,
		cursor.Position, cursor.Keyset.Position, cursor.Keyset.ID, offset, limit+1,
	).Scan(&data.authenticated, &data.allowed, &data.organizationVisible, &data.hits, &data.rows)
	return data, err
}

func (p *portal) issueUserReportsAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid {
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	}
	data, err := p.readIssueUserReports(r, 0, limit, cursor)
	switch {
	case err != nil:
		readError(w, r, "read issue user reports", err)
	case !data.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !data.allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied.")
	case !data.organizationVisible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	default:
		page, previous, next := datedCatalogPage(data.rows, limit, cursor)
		writeCatalogHeaders(w, r, p.publicURL, data.hits, previous, next, formatCatalogTime)
		documents := make([]json.RawMessage, 0, len(page))
		for _, item := range page {
			documents = append(documents, item.Document)
		}
		_ = json.NewEncoder(w).Encode(documents)
	}
}

type issueUserReportListItem struct {
	EventID  string    `json:"eventID"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	Comments string    `json:"comments"`
	Created  time.Time `json:"dateCreated"`
}

func (p *portal) showIssueUserReports(w http.ResponseWriter, r *http.Request) {
	if _, allowed := p.organizationBrowserSession(w, r); !allowed {
		return
	}
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	selectedProject, err := p.project(r.Context(), projectID)
	if err != nil {
		readError(w, r, "read report project", err)
		return
	}
	selectedIssue, err := p.issue(r.Context(), projectID, issueID)
	if err != nil {
		readError(w, r, "read report issue", err)
		return
	}
	query := r.URL.Query()
	limit, cursor, valid := catalogQuery(query)
	if !valid {
		http.Error(w, "Invalid report page.", http.StatusUnprocessableEntity)
		return
	}
	data, err := p.readIssueUserReports(r, projectID, limit, cursor)
	switch {
	case err != nil:
		readError(w, r, "read browser issue user reports", err)
		return
	case !data.authenticated:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case !data.allowed:
		http.Error(w, "Permission denied.", http.StatusForbidden)
		return
	}
	items, previous, next := datedCatalogPage(data.rows, limit, cursor)
	reports := make([]issueUserReportListItem, len(items))
	for index, item := range items {
		if err := json.Unmarshal(item.Document, &reports[index]); err != nil {
			readError(w, r, "decode issue user report", err)
			return
		}
	}
	selectedIssue.ShortID = displayShortID(selectedProject, selectedIssue.ShortNumber)
	render(w, "issue-user-reports", struct {
		Project  project
		Issue    issue
		Reports  []issueUserReportListItem
		Previous string
		Next     string
	}{selectedProject, selectedIssue, reports, datedCatalogPageLink(query, previous), datedCatalogPageLink(query, next)})
}
