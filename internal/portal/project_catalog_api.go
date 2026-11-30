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

func (p *portal) projectCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	limit, cursor, valid := readCatalogQuery(r.URL.Query(), projectCatalogText, projectCatalogText)
	invalidDetail := "Invalid catalog cursor or limit."
	visibilitySQL, teamFieldsSQL := projectCatalogForTeamSQL, ""
	var filterArgs []any
	if team := r.PathValue("team"); team != "" {
		if !projectRESTSlugPattern.MatchString(team) {
			orgID, orgSlug = 0, ""
		}
		filterArgs = []any{team}
	} else {
		visibilitySQL, teamFieldsSQL = projectCatalogForOrganizationSQL, projectCatalogTeamFieldsSQL
		included, excluded, filtersValid := projectCatalogTeamFilters(r.URL.Query().Get("query"))
		if valid && !filtersValid {
			invalidDetail, valid = "Invalid team filter.", false
		}
		filterArgs = []any{included, excluded}
	}
	if !valid {
		orgID, orgSlug = 0, ""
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
	JOIN projects_project p ON p.organization_id = m.organization_id
	WHERE m.permitted AND NOT p.is_deleted `+visibilitySQL+`
),
page AS (
	SELECT p.* FROM visible_projects p
	WHERE ($8::text IS NULL AND ($5::text IS NULL OR p.name %s $5))
		OR ($8 IS NOT NULL AND (p.name, p.id) %s ($8, $9::bigint))
	ORDER BY p.name %s, p.id %s
	OFFSET $6 LIMIT $7
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_projects LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', p.id,
			'position', p.name,
			'document', jsonb_build_object(`+glitchTipProjectFieldsSQL+`,
				'isMember', `+glitchTipProjectIsMemberSQL+teamFieldsSQL+`)
		) ORDER BY p.name %s, p.id %s)
		FROM page p CROSS JOIN credential c
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var authenticated, scoped bool
	var hits int
	var items []catalogItem[string]
	args := []any{token, glitchTipProjectReadScope, orgID, orgSlug,
		cursor.Position, offset, limit + 1, cursor.Keyset.Position, cursor.Keyset.ID}
	err := p.db.QueryRow(r.Context(), query, append(args, filterArgs...)...).
		Scan(&authenticated, &scoped, &hits, &items)
	if err != nil {
		slog.ErrorContext(r.Context(), "project catalog database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, invalidDetail)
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

const projectCatalogForTeamSQL = `
	AND EXISTS (
		SELECT 1 FROM teams_team_projects tp
		JOIN teams_team t ON t.id = tp.team_id
		WHERE tp.project_id = p.id AND t.organization_id = p.organization_id AND t.slug = $10
	)`

const projectCatalogForOrganizationSQL = `
	AND NOT EXISTS (
		SELECT 1 FROM unnest($10::text[]) AS included(slug)
		WHERE NOT EXISTS (
			SELECT 1 FROM teams_team_projects tp
			JOIN teams_team t ON t.id = tp.team_id
			WHERE tp.project_id = p.id AND t.organization_id = p.organization_id AND t.slug = included.slug
		)
	)
	AND NOT EXISTS (
		SELECT 1 FROM teams_team_projects tp
		JOIN teams_team t ON t.id = tp.team_id
		WHERE tp.project_id = p.id AND t.organization_id = p.organization_id AND t.slug = ANY($11::text[])
	)`

const projectCatalogTeamFieldsSQL = `,
	'teams', COALESCE((
		SELECT jsonb_agg(jsonb_build_object('id', t.id::text, 'slug', t.slug) ORDER BY t.id)
		FROM teams_team_projects tp
		JOIN teams_team t ON t.id = tp.team_id
		WHERE tp.project_id = p.id AND t.organization_id = p.organization_id
	), '[]'::jsonb)`

func projectCatalogText(value string) (string, bool) {
	return value, utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func projectCatalogTeamFilters(query string) (included, excluded []string, valid bool) {
	for _, term := range strings.Fields(query) {
		key, slug, found := strings.Cut(term, ":")
		if !found || (key != "team" && key != "!team") {
			continue
		}
		if _, valid := projectCatalogText(slug); !valid {
			return nil, nil, false
		}
		if key == "team" {
			included = append(included, slug)
		} else {
			excluded = append(excluded, slug)
		}
	}
	return included, excluded, true
}
