package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
)

func (p *portal) organizationEnvironmentsAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	query := r.URL.Query()
	visibility := environmentVisibility(query.Get("visibility"))
	if !query.Has("visibility") {
		visibility = environmentsVisible
	}
	limit, cursor, valid := catalogQuery(query)
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	known := visibility == environmentsVisible || visibility == environmentsHidden || visibility == environmentsAll
	if !known || !valid {
		orgID, slug = 0, ""
	}

	order, seek := "DESC", "<"
	if cursor.Reverse {
		order, seek = "ASC", ">"
	}
	// A filtered list has one row per matching project, so identical
	// environments can span pages. Keep the cursor's offset within ties.
	sql := organizationScopedViewerSQL + fmt.Sprintf(`,
matches AS NOT MATERIALIZED (
 SELECT e.id, e.name, e.created
 FROM organization_scope o
 JOIN environments_environment e ON e.organization_id = o.id
 LEFT JOIN environments_environmentproject ep ON NOT $9 AND ep.environment_id = e.id
 WHERE o.viewer_allowed AND ($9 OR ep.is_hidden = $10)
),
page AS (
 SELECT * FROM matches WHERE $7::timestamptz IS NULL OR created %s $7
 ORDER BY created %s, id %s OFFSET $11 LIMIT $12
)
SELECT EXISTS (SELECT 1 FROM credential),
 EXISTS (SELECT 1 FROM credential WHERE allowed),
 (SELECT count(*) FROM (SELECT DISTINCT id FROM matches LIMIT %d) AS ids),
 COALESCE((SELECT jsonb_agg(jsonb_build_object(
 'id', id, 'position', created, 'document', jsonb_build_object('id',id,'name',name))
 ORDER BY created %s, id %s) FROM page), '[]'::jsonb)`, seek, order, order, catalogMaxHits, order, order)
	var authenticated, scoped bool
	var hits int
	var items []datedCatalogItem
	err := p.db.QueryRow(r.Context(), sql, session.accountID, session.passwordVersion[:], token,
		organizationReadScopes, orgID, slug, cursor.Position, organizationDetailScopeByRole[:],
		visibility == environmentsAll, visibility == environmentsHidden, cursor.Offset, limit+1).Scan(&authenticated, &scoped, &hits, &items)
	switch {
	case err != nil:
		readError(w, r, "list organization environments", err)
		return
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !known:
		const choices = "'all', 'hidden' or 'visible'"
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{"detail": []any{map[string]any{
			"type": "literal_error", "loc": []string{"query", "visibility"}, "msg": "Input should be " + choices,
			"ctx": map[string]string{"expected": choices},
		}}})
		return
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+organizationDetailReadScopeNames+"; your token grants none of them.")
		return
	}
	page, previous, next := datedCatalogPage(items, limit, cursor)
	if previous == nil && next == nil {
		hits = len(page)
	}
	docs := make([]json.RawMessage, 0, len(page))
	for _, item := range page {
		docs = append(docs, item.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(docs)
}
