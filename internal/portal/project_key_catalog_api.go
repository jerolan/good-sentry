package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

func (p *portal) projectKeyCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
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
	if cursor.Keyset.Created != nil {
		offset = 0
	}
	query := glitchTipProjectKeyAccessSQL + fmt.Sprintf(`,
visible_keys AS NOT MATERIALIZED (
	SELECT k.id, k.project_id, k.public_key, k.name, k.created, k.rate_limit_count, k.rate_limit_window
	FROM projects_projectkey k JOIN reachable_project p ON p.id = k.project_id
),
page AS (
	SELECT k.* FROM visible_keys k
	WHERE ($9::timestamptz IS NULL AND ($6::timestamptz IS NULL OR k.created %s $6))
		OR ($9 IS NOT NULL AND (k.created, k.id) %s ($9, $10::bigint))
	ORDER BY k.created %s, k.id %s
	OFFSET $7 LIMIT $8
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_keys LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', k.id, 'created', k.created, 'document', jsonb_build_object(
				'projectID', k.project_id, 'publicID', k.public_key, 'name', k.name,
				'rateLimit', `+projectKeyRateLimitJSON+`)
		) ORDER BY k.created %s, k.id %s)
		FROM page k
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var authenticated, scoped bool
	var hits int
	var items []catalogItem
	err := p.db.QueryRow(r.Context(), query,
		token, glitchTipProjectKeyReadScopes, orgID, orgSlug, projectSlug,
		cursor.Position, offset, limit+1, cursor.Keyset.Created, cursor.Keyset.ID,
	).Scan(&authenticated, &scoped, &hits, &items)
	if err != nil {
		slog.ErrorContext(r.Context(), "project key catalog database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires a project scope.")
		return
	}

	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	publicURL := p.publicURL
	publicURL.Path, publicURL.RawPath = r.URL.Path, r.URL.RawPath
	linkQuery := r.URL.Query()
	linkQuery.Del("cursor")
	publicURL.RawQuery = linkQuery.Encode()
	if cursor.Reverse {
		slices.Reverse(page)
	}
	result := make([]map[string]any, 0, len(page))
	for _, item := range page {
		var record projectKeyAPIRecord
		if err := json.Unmarshal(item.Document, &record); err != nil {
			slog.ErrorContext(r.Context(), "project key catalog document could not be read")
			writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
			return
		}
		result = append(result, p.projectKeyDocument(record, item.Created))
	}
	w.Header().Set("Link", catalogLink(publicURL, "previous", previous)+", "+catalogLink(publicURL, "next", next))
	w.Header().Set("X-Max-Hits", strconv.Itoa(catalogMaxHits))
	w.Header().Set("X-Hits", strconv.Itoa(hits))
	_ = json.NewEncoder(w).Encode(result)
}
