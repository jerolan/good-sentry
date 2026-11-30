package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

func (p *portal) teamProjectCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	teamSlug := r.PathValue("team")
	parseName := func(value string) (string, bool) {
		return value, utf8.ValidString(value) && !strings.ContainsRune(value, 0)
	}
	limit, cursor, valid := readCatalogQuery(r.URL.Query(), parseName, parseName)
	if !valid || !projectRESTSlugPattern.MatchString(teamSlug) {
		orgID, orgSlug, teamSlug = 0, "", ""
	}

	order, seek := "ASC", ">"
	if cursor.Reverse {
		order, seek = "DESC", "<"
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}
	query := glitchTipOrganizationAccessSQL + fmt.Sprintf(`,
visible_projects AS NOT MATERIALIZED (
	SELECT p.*
	FROM membership m
	JOIN teams_team t ON t.organization_id = m.organization_id AND t.slug = $5
	JOIN teams_team_projects tp ON tp.team_id = t.id
	JOIN projects_project p ON p.id = tp.project_id AND p.organization_id = m.organization_id
	WHERE m.permitted AND NOT p.is_deleted
),
page AS (
	SELECT p.* FROM visible_projects p
	WHERE ($9::text IS NULL AND ($6::text IS NULL OR p.name %s $6))
		OR ($9 IS NOT NULL AND (p.name, p.id) %s ($9, $10::bigint))
	ORDER BY p.name %s, p.id %s
	OFFSET $7 LIMIT $8
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_projects LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', p.id,
			'position', p.name,
			'document', jsonb_build_object(`+glitchTipProjectFieldsSQL+`,
				'isMember', `+glitchTipProjectIsMemberSQL+`)
		) ORDER BY p.name %s, p.id %s)
		FROM page p CROSS JOIN credential c
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var authenticated, scoped bool
	var hits int
	var items []catalogItem[string]
	err := p.db.QueryRow(r.Context(), query, token, glitchTipProjectReadScope, orgID, orgSlug, teamSlug,
		cursor.Position, offset, limit+1, cursor.Keyset.Position, cursor.Keyset.ID,
	).Scan(&authenticated, &scoped, &hits, &items)
	if err != nil {
		slog.ErrorContext(r.Context(), "team project catalog database read failed")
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
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires project:read.")
		return
	}
	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	if cursor.Reverse {
		slices.Reverse(page)
	}
	result := make([]json.RawMessage, 0, len(page))
	for _, item := range page {
		result = append(result, item.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, func(name string) string { return name })
	_ = json.NewEncoder(w).Encode(result)
}
