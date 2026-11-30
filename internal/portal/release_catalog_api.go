package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func (s *glitchTipV7Store) releaseCatalogAPI(w http.ResponseWriter, r *http.Request, publicURL url.URL) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	organization, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	project := r.PathValue("project")
	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid || strings.ContainsAny(project, "/\x00") {
		organization, slug, project = 0, "", ""
	}
	order, seek := "DESC", "<"
	if cursor.Reverse {
		order, seek = "ASC", ">"
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}
	statement := glitchTipAPICredential + ", visible_release AS NOT MATERIALIZED (" + glitchTipReleaseAPIReachable + ")," +
		fmt.Sprintf(`
	page AS (
		SELECT r.* FROM visible_release r
		WHERE ($9::timestamptz IS NULL AND ($6::timestamptz IS NULL OR r.created %s $6))
			OR ($9 IS NOT NULL AND (r.created, r.id) %s ($9, $10::bigint))
		ORDER BY r.created %s, r.id %s
		OFFSET $7 LIMIT $8
	)
	SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
		(SELECT count(*) FROM (SELECT 1 FROM visible_release LIMIT %d) AS counted),
		COALESCE((
			SELECT jsonb_agg(
				jsonb_build_object('id', r.id, 'position', r.created, 'document', `+glitchTipReleaseAPIJSON+`)
				ORDER BY r.created %s, r.id %s
			)
			FROM page r
			LEFT JOIN sourcecode_repository src ON src.id = r.repository_id AND src.organization_id = r.organization_id
		), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)
	var authenticated, allowed bool
	var hits int
	var rows []datedCatalogItem
	err := s.db.QueryRow(r.Context(), statement, token, glitchTipReleaseScope, organization, slug, project,
		cursor.Position, offset, limit+1, cursor.Keyset.Position, cursor.Keyset.ID).Scan(&authenticated, &allowed, &hits, &rows)
	if err != nil {
		slog.ErrorContext(r.Context(), "release catalog database read failed")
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
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires project:releases.")
		return
	}

	page := rows[:min(len(rows), limit)]
	previous, next := catalogLinks(page, rows[len(page):], cursor)
	publicURL.Path, publicURL.RawPath, publicURL.RawQuery = r.URL.Path, r.URL.RawPath, r.URL.RawQuery
	w.Header().Set("Link", catalogLink(publicURL, "previous", previous, formatCatalogTime)+", "+catalogLink(publicURL, "next", next, formatCatalogTime))
	w.Header().Set("X-Max-Hits", strconv.Itoa(catalogMaxHits))
	w.Header().Set("X-Hits", strconv.Itoa(hits))
	if cursor.Reverse {
		slices.Reverse(page)
	}
	result := make([]json.RawMessage, 0, len(page))
	for _, release := range page {
		result = append(result, release.Document)
	}
	_ = json.NewEncoder(w).Encode(result)
}
