package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
)

func (p *portal) projectCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	limit, cursor, valid := readCatalogQuery(r.URL.Query(), catalogText, catalogText)
	invalidDetail := "Invalid catalog cursor or limit."
	accessSQL := projectCatalogAccountAccessSQL
	visibilitySQL := ""
	extraFieldsSQL := ", 'organization', " + projectOrganizationSQL
	documentJoinsSQL := "JOIN organizations_ext_organization o ON o.id = p.organization_id"
	var scopeArgs []any
	if organization := r.PathValue("organization"); organization != "" {
		orgID, orgSlug := parseOrganizationSelector(organization)
		accessSQL = projectCatalogScopedAccessSQL
		extraFieldsSQL, documentJoinsSQL = "", ""
		if team := r.PathValue("team"); team != "" {
			if !projectRESTSlugPattern.MatchString(team) {
				orgID, orgSlug = 0, ""
			}
			visibilitySQL = projectCatalogForTeamSQL
			scopeArgs = []any{orgID, orgSlug, team}
		} else {
			visibilitySQL, extraFieldsSQL = projectCatalogForOrganizationSQL, projectCatalogTeamFieldsSQL
			included, excluded, filtersValid := projectCatalogTeamFilters(r.URL.Query().Get("query"))
			if valid && !filtersValid {
				invalidDetail, valid = "Invalid team filter.", false
			}
			scopeArgs = []any{orgID, orgSlug, included, excluded}
		}
	}
	requestedScope := projectReadScope
	if !valid {
		requestedScope = 0
	}

	order, seek := "ASC", ">"
	if cursor.Reverse {
		order, seek = "DESC", "<"
	}
	offset := cursor.Offset
	if cursor.Keyset.Position != nil {
		offset = 0
	}
	query := accessSQL + fmt.Sprintf(`,
visible_projects AS NOT MATERIALIZED (
	SELECT p.*
	FROM membership m
	JOIN projects_project p ON p.organization_id = m.organization_id
	WHERE NOT p.is_deleted `+visibilitySQL+`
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
			'document', jsonb_build_object(`+projectFieldsSQL+`,
				'isMember', `+projectIsMemberSQL+extraFieldsSQL+`)
		) ORDER BY p.name %s, p.id %s)
		FROM page p CROSS JOIN credential c `+documentJoinsSQL+`
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var authenticated, scoped bool
	var hits int
	var items []catalogItem[string]
	args := []any{session.accountID, session.passwordVersion[:], token, requestedScope,
		cursor.Position, offset, limit + 1, cursor.Keyset.Position, cursor.Keyset.ID}
	err := p.db.QueryRow(r.Context(), query, append(args, scopeArgs...)...).
		Scan(&authenticated, &scoped, &hits, &items)
	if err != nil {
		slog.ErrorContext(r.Context(), "project catalog database read failed")
		writeAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, invalidDetail)
		return
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "The API token requires project:read.")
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

const projectCatalogMembershipSQL = organizationAPICredentialSQL + `,
membership AS (
	SELECT o.id AS organization_id
	FROM credential c
	JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE c.allowed AND NOT o.is_deleted AND m.role IN (0, 1, 2, 3)
`

const projectCatalogAccountAccessSQL = projectCatalogMembershipSQL + "\n)\n"

const projectCatalogScopedAccessSQL = projectCatalogMembershipSQL + `
		AND (($10 <> 0 AND o.id = $10) OR ($10 = 0 AND $11 <> '' AND o.slug = $11))
)`

const projectCatalogForTeamSQL = `
	AND EXISTS (
		SELECT 1 FROM teams_team_projects tp
		JOIN teams_team t ON t.id = tp.team_id
		WHERE tp.project_id = p.id AND t.organization_id = p.organization_id AND t.slug = $12
	)`

const projectCatalogForOrganizationSQL = `
	AND NOT EXISTS (
		SELECT 1 FROM unnest($12::text[]) AS included(slug)
		WHERE NOT EXISTS (
			SELECT 1 FROM teams_team_projects tp
			JOIN teams_team t ON t.id = tp.team_id
			WHERE tp.project_id = p.id AND t.organization_id = p.organization_id AND t.slug = included.slug
		)
	)
	AND NOT EXISTS (
		SELECT 1 FROM teams_team_projects tp
		JOIN teams_team t ON t.id = tp.team_id
		WHERE tp.project_id = p.id AND t.organization_id = p.organization_id AND t.slug = ANY($13::text[])
	)`

const projectCatalogTeamFieldsSQL = `,
	'teams', COALESCE((
		SELECT jsonb_agg(jsonb_build_object('id', t.id::text, 'slug', t.slug) ORDER BY t.id)
		FROM teams_team_projects tp
		JOIN teams_team t ON t.id = tp.team_id
		WHERE tp.project_id = p.id AND t.organization_id = p.organization_id
	), '[]'::jsonb)`

func projectCatalogTeamFilters(query string) (included, excluded []string, valid bool) {
	for _, term := range strings.Fields(query) {
		key, slug, found := strings.Cut(term, ":")
		if !found || (key != "team" && key != "!team") {
			continue
		}
		if _, valid := catalogText(slug); !valid {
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
