package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"
)

const (
	projectEventListPath           = "/api/0/projects/{organization}/{project}/events/{$}"
	issueEventListPath             = "/api/0/issues/{issue}/events/{$}"
	organizationIssueEventListPath = "/api/0/organizations/{organization}/issues/{issue}/events/{$}"
)

var projectEventListAccessSQL = projectEventAccessSQL + `,
list_access AS (SELECT true AS visible),
visible_events AS NOT MATERIALIZED (
	SELECT event.*, p.id AS project_id
	FROM visible_project p
	JOIN issue_events_issue issue ON issue.project_id = p.id AND NOT issue.is_deleted
	JOIN issue_events_issueevent event ON event.issue_id = issue.id AND event.organization_id = p.organization_id
)
`

var issueEventListAccessSQL = issueEventAccessSQL + `,
list_access AS (
	SELECT NOT $5::boolean OR EXISTS (
		SELECT 1 FROM credential c
		JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
		JOIN organizations_ext_organization organization ON organization.id = member.organization_id
		WHERE c.allowed AND member.role IN (0, 1, 2, 3) AND NOT organization.is_deleted
			AND (($6::int <> 0 AND organization.id = $6)
				OR ($6 = 0 AND $7 <> '' AND organization.slug = $7))
	) AS visible
),
visible_events AS NOT MATERIALIZED (
	SELECT event.*, issue.project_id
	FROM visible_issue issue
	JOIN issue_events_issueevent event ON event.issue_id = issue.id
		AND event.organization_id = issue.organization_id
)
`

func (p *portal) eventListAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	limit, cursor, valid := readCatalogQuery(r.URL.Query(), parseUUIDCatalogPosition, parseUUIDCatalogPosition)
	cursor.Keyset = catalogKeyset[string]{}
	var position pgtype.UUID
	if cursor.Position != nil {
		_ = position.Scan(*cursor.Position)
	}

	organization := r.PathValue("organization")
	orgID, orgSlug := glitchTipAPIOrganization(organization)
	issue := r.PathValue("issue")
	accessSQL := projectEventListAccessSQL
	arguments := []any{session.accountID, session.passwordVersion[:], token, glitchTipEventScopes}
	if issue == "" {
		arguments = append(arguments, orgID, orgSlug, r.PathValue("project"))
	} else {
		accessSQL = issueEventListAccessSQL
		arguments = append(arguments, organization != "", orgID, orgSlug, positiveID(issue))
	}
	query := accessSQL + storedEventPageSQL(len(arguments)+1, cursor.Reverse)
	arguments = append(arguments, position, cursor.Offset, limit+1)

	var authenticated, scoped, visible bool
	var hits int
	var items []catalogItem[string]
	err := p.db.QueryRow(r.Context(), query, arguments...).Scan(&authenticated, &scoped, &visible, &hits, &items)
	switch {
	case err != nil:
		readError(w, r, "read stored event list", err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid event cursor or limit.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, projectEventScopeError)
		return
	case !visible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
		return
	}

	page, previous, next := uuidCatalogPage(items, limit, cursor)
	documents := make([]map[string]any, 0, len(page))
	for _, item := range page {
		var row projectEventRow
		if err := json.Unmarshal(item.Document, &row); err != nil {
			readError(w, r, "decode stored event list", err)
			return
		}
		document := row.document()
		if issue != "" {
			issueEventListWireNames(document)
		}
		documents = append(documents, document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, func(s string) string { return s })
	_ = json.NewEncoder(w).Encode(documents)
}

func storedEventPageSQL(position int, reverse bool) string {
	order, seek := "DESC", "<"
	if reverse {
		order, seek = "ASC", ">"
	}
	return fmt.Sprintf(`,
page AS (
	SELECT * FROM visible_events
	WHERE $%[1]d::uuid IS NULL OR id %[4]s $%[1]d::uuid
	ORDER BY id %[5]s
	OFFSET $%[2]d LIMIT $%[3]d
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT visible FROM list_access),
	(SELECT count(*) FROM (SELECT id FROM visible_events LIMIT %[6]d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'position', event.id::text,
			'document', jsonb_build_object(`+projectEventDocumentFieldsSQL+`)
		) ORDER BY event.id %[5]s)
		FROM page event
	), '[]'::jsonb)
`, position, position+1, position+2, seek, order, catalogMaxHits)
}

func uuidCatalogPage(items []catalogItem[string], limit int, cursor catalogCursor[string]) (
	[]catalogItem[string], *catalogCursor[string], *catalogCursor[string],
) {
	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	// A server event UUID uniquely identifies a page position in the scoped list.
	for _, link := range []*catalogCursor[string]{previous, next} {
		if link != nil {
			link.Keyset = catalogKeyset[string]{}
		}
	}
	if cursor.Reverse {
		slices.Reverse(page)
	}
	return page, previous, next
}

func parseUUIDCatalogPosition(value string) (string, bool) {
	var position pgtype.UUID
	if position.Scan(value) != nil || !position.Valid {
		return "", false
	}
	return position.String(), true
}

var issueEventListDocumentNames = map[string]string{
	"eventID": "event_id", "projectID": "project_id", "groupID": "group_id",
	"dateCreated": "date_created", "dateReceived": "date_received",
}

var issueEventListRequestNames = map[string]string{
	"apiTarget": "api_target", "bodySize": "body_size", "query": "query_string",
	"inferredContentType": "inferred_content_type",
}

func issueEventListWireNames(document map[string]any) {
	for from, to := range issueEventListDocumentNames {
		document[to] = document[from]
		delete(document, from)
	}
	entries, _ := document["entries"].([]projectEventEntry)
	for _, entry := range entries {
		if entry.Type == "request" {
			request, _ := entry.Data.(map[string]any)
			for from, to := range issueEventListRequestNames {
				request[to] = request[from]
				delete(request, from)
			}
		}
	}
}
