package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
)

const repositoryDocumentSQL = `jsonb_build_object(
    'id', r.id::text, 'name', r.name, 'status', r.status, 'url', r.url, 'provider', r.provider,
    'dateCreated', to_char(r.created AT TIME ZONE 'UTC',
        CASE WHEN r.created = date_trunc('second', r.created)
            THEN 'YYYY-MM-DD"T"HH24:MI:SS"Z"'
            ELSE 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'
        END)
)`

func (p *portal) repositoryCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid {
		orgID, slug = 0, ""
	}
	order, seek := "DESC", "<"
	if cursor.Reverse {
		order, seek = "ASC", ">"
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}
	query := organizationScopedViewerSQL + fmt.Sprintf(`,
visible_repositories AS NOT MATERIALIZED (
    SELECT r.* FROM sourcecode_repository r
    JOIN organization_scope o ON o.id = r.organization_id
    WHERE o.viewer_allowed
),
page AS (
    SELECT r.* FROM visible_repositories r
    WHERE ($11::timestamptz IS NULL AND ($7::timestamptz IS NULL OR r.created %s $7))
        OR ($11 IS NOT NULL AND (r.created, r.id) %s ($11, $12::bigint))
    ORDER BY r.created %s, r.id %s
    OFFSET $9 LIMIT $10
)
SELECT EXISTS (SELECT 1 FROM credential),
    EXISTS (SELECT 1 FROM credential WHERE allowed),
    (SELECT count(*) FROM (SELECT 1 FROM visible_repositories LIMIT %d) counted),
    COALESCE((
        SELECT jsonb_agg(jsonb_build_object(
            'id', r.id, 'position', r.created, 'document', `+repositoryDocumentSQL+`
        ) ORDER BY r.created %s, r.id %s) FROM page r
    ), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var authenticated, scoped bool
	var hits int
	var items []datedCatalogItem
	err := p.db.QueryRow(r.Context(), query, session.accountID, session.passwordVersion[:], token,
		organizationReadScopes, orgID, slug, cursor.Position, organizationDetailScopeByRole[:],
		offset, limit+1, cursor.Keyset.Position, cursor.Keyset.ID,
	).Scan(&authenticated, &scoped, &hits, &items)
	switch {
	case err != nil:
		readError(w, r, "read organization repositories", err)
		return
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+organizationDetailReadScopeNames+"; your token grants none of them.")
		return
	}
	page, previous, next := datedCatalogPage(items, limit, cursor)
	documents := make([]json.RawMessage, 0, len(page))
	for _, item := range page {
		documents = append(documents, item.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(documents)
}
