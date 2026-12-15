package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
)

func (p *portal) projectTeamCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid || !projectRESTSlugPattern.MatchString(projectSlug) {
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
visible_teams AS NOT MATERIALIZED (
	SELECT t.id, t.slug, t.created, t.organization_id
	FROM organization_scope o
	-- List links to a soft-deleted project until cleanup removes them.
	JOIN projects_project p ON p.organization_id = o.id AND p.slug = $7
	JOIN teams_team_projects tp ON tp.project_id = p.id
	JOIN teams_team t ON t.id = tp.team_id AND t.organization_id = o.id
	WHERE o.viewer_allowed
),
page AS (
	SELECT t.* FROM visible_teams t
	WHERE ($12::timestamptz IS NULL AND ($9::timestamptz IS NULL OR t.created %s $9))
		OR ($12 IS NOT NULL AND (t.created, t.id) %s ($12, $13::bigint))
	ORDER BY t.created %s, t.id %s
	OFFSET $10 LIMIT $11
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(SELECT count(*) FROM (SELECT 1 FROM visible_teams LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', t.id, 'position', t.created, 'document', jsonb_build_object(
				'id', t.id::text,
				'slug', t.slug,
				'dateCreated', to_char(t.created AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
				'isMember', EXISTS (
					SELECT 1 FROM teams_team_members tm
					JOIN organizations_ext_organizationuser m ON m.id = tm.organizationuser_id
					WHERE tm.team_id = t.id AND m.organization_id = t.organization_id AND m.user_id = c.user_id
				),
				'memberCount', (SELECT count(*) FROM teams_team_members tm WHERE tm.team_id = t.id)
			)
		) ORDER BY t.created %s, t.id %s)
		FROM page t CROSS JOIN credential c
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)
	var authenticated, scoped bool
	var hits int
	var items []datedCatalogItem
	err := p.db.QueryRow(r.Context(), query, session.accountID, session.passwordVersion[:], token, teamCatalogReadScopes, orgID, orgSlug, projectSlug, organizationTeamCatalogScopesByRole[:],
		cursor.Position, offset, limit+1, cursor.Keyset.Position, cursor.Keyset.ID,
	).Scan(&authenticated, &scoped, &hits, &items)
	if err != nil {
		slog.ErrorContext(r.Context(), "project team catalog database read failed")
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
		writeAPIError(w, http.StatusForbidden, "The API token requires a team or organization scope.")
		return
	}
	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	if cursor.Reverse {
		slices.Reverse(page)
	}
	documents := make([]json.RawMessage, 0, len(page))
	for _, item := range page {
		documents = append(documents, item.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(documents)
}
