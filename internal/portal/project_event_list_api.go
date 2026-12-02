package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"
)

const projectEventListPath = "/api/0/projects/{organization}/{project}/events/{$}"

func (p *portal) projectEventListAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	limit, cursor, valid := readCatalogQuery(r.URL.Query(), parseProjectEventCursor, parseProjectEventCursor)
	cursor.Keyset = catalogKeyset[string]{}
	var position pgtype.UUID
	if cursor.Position != nil {
		_ = position.Scan(*cursor.Position)
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	order, seek := "DESC", "<"
	if cursor.Reverse {
		order, seek = "ASC", ">"
	}
	query := projectEventAccessSQL + fmt.Sprintf(`,
visible_events AS NOT MATERIALIZED (
	SELECT event.id, event.event_id, event.issue_id, event.timestamp, event.title,
		event.transaction, event.type, event.data, event.tags, p.id AS project_id
	FROM visible_project p
	JOIN issue_events_issue issue ON issue.project_id = p.id AND NOT issue.is_deleted
	JOIN issue_events_issueevent event ON event.issue_id = issue.id AND event.organization_id = p.organization_id
), page AS (
	SELECT * FROM visible_events
	WHERE $8::uuid IS NULL OR id %s $8::uuid
	ORDER BY id %s
	OFFSET $9 LIMIT $10
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT id FROM visible_events LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'position', event.id::text,
			'document', jsonb_build_object(`+projectEventDocumentFieldsSQL+`)
		) ORDER BY event.id %s)
		FROM page event
	), '[]'::jsonb)
`, seek, order, catalogMaxHits, order)

	var authenticated, scoped bool
	var hits int
	var items []catalogItem[string]
	err := p.db.QueryRow(r.Context(), query, session.accountID, session.passwordVersion[:], token,
		glitchTipEventScopes, orgID, orgSlug, r.PathValue("project"), position, cursor.Offset, limit+1,
	).Scan(&authenticated, &scoped, &hits, &items)
	switch {
	case err != nil:
		readError(w, r, "read project events", err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid project event cursor or limit.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, projectEventScopeError)
		return
	}
	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	// The event UUID uniquely pins a position within the scoped project.
	for _, link := range []*catalogCursor[string]{previous, next} {
		if link != nil {
			link.Keyset = catalogKeyset[string]{}
		}
	}
	if cursor.Reverse {
		slices.Reverse(page)
	}
	documents := make([]map[string]any, 0, len(page))
	for _, item := range page {
		var row projectEventRow
		if err := json.Unmarshal(item.Document, &row); err != nil {
			readError(w, r, "decode project event list", err)
			return
		}
		documents = append(documents, row.document())
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, func(s string) string { return s })
	_ = json.NewEncoder(w).Encode(documents)
}

func parseProjectEventCursor(value string) (string, bool) {
	var position pgtype.UUID
	if position.Scan(value) != nil || !position.Valid {
		return "", false
	}
	return position.String(), true
}
