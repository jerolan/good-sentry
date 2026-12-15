package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
)

func (p *portal) projectKeyCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid || strings.ContainsAny(projectSlug, "/\x00") {
		orgID, orgSlug, projectSlug = 0, "", ""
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
visible_keys AS NOT MATERIALIZED (
	SELECT k.id, k.project_id, k.public_key, k.name, k.created, k.rate_limit_count, k.rate_limit_window
	FROM projects_projectkey k JOIN projects_project p ON p.id = k.project_id
	JOIN organization_scope o ON o.id = p.organization_id
	WHERE o.viewer_allowed AND NOT p.is_deleted AND p.slug = $7
),
page AS (
	SELECT k.* FROM visible_keys k
	WHERE ($12::timestamptz IS NULL AND ($9::timestamptz IS NULL OR k.created %s $9))
		OR ($12 IS NOT NULL AND (k.created, k.id) %s ($12, $13::bigint))
	ORDER BY k.created %s, k.id %s
	OFFSET $10 LIMIT $11
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_keys LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', k.id, 'position', k.created, 'document', jsonb_build_object(
				'projectID', k.project_id, 'publicID', k.public_key, 'name', k.name,
				'rateLimit', `+projectKeyRateLimitJSON+`)
		) ORDER BY k.created %s, k.id %s)
		FROM page k
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var authenticated, scoped bool
	var hits int
	var items []datedCatalogItem
	err := p.db.QueryRow(r.Context(), query,
		session.accountID, session.passwordVersion[:], token, projectReadScopes, orgID, orgSlug, projectSlug,
		[]int64{projectReadScope, projectReadScopes, projectReadScopes, projectReadScopes},
		cursor.Position, offset, limit+1, cursor.Keyset.Position, cursor.Keyset.ID,
	).Scan(&authenticated, &scoped, &hits, &items)
	if err != nil {
		slog.ErrorContext(r.Context(), "project key catalog database read failed")
		writeAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "The API token requires a project scope.")
		return
	}

	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	if cursor.Reverse {
		slices.Reverse(page)
	}
	result := make([]map[string]any, 0, len(page))
	for _, item := range page {
		var record projectKeyAPIRecord
		if err := json.Unmarshal(item.Document, &record); err != nil {
			slog.ErrorContext(r.Context(), "project key catalog document could not be read")
			writeAPIError(w, http.StatusInternalServerError, "Internal server error")
			return
		}
		result = append(result, p.projectKeyDocument(record, item.Position))
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(result)
}
