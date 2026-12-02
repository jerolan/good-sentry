package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const organizationTeamCatalogMissingScope = "Permission denied. This endpoint requires one of ['org:admin', 'org:read', 'org:write', 'team:admin', 'team:read', 'team:write']; your token grants none of them."

var organizationTeamCatalogScopesByRole = [...]int64{
	organizationDetailScopeByRole[0] | (1 << 4),
	organizationDetailScopeByRole[1] | (7 << 4),
	organizationDetailScopeByRole[2] | (7 << 4),
	organizationDetailScopeByRole[3] | (7 << 4),
}

const nestedTeamProjectDocumentSQL = `jsonb_build_object(` + glitchTipProjectFieldsSQL + `,
	'isMember', ` + glitchTipProjectIsMemberSQL + `)`

var organizationTeamProjectsDocumentSQL = organizationTeamDocumentSQL + ` || jsonb_build_object(
	'projects', COALESCE((
		SELECT jsonb_agg(` + nestedTeamProjectDocumentSQL + ` ORDER BY p.id)
		FROM teams_team_projects link
		JOIN projects_project p ON p.id = link.project_id AND p.organization_id = t.organization_id
		WHERE link.team_id = t.id AND NOT p.is_deleted
	), '[]'::jsonb)
)`

func (p *portal) organizationTeamCatalogAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	limit, cursor, valid := catalogQuery(r.URL.Query())
	if !valid {
		orgID, slug = 0, ""
	}
	data, err := p.readOrganizationTeamCatalog(r.Context(), session, token, orgID, slug, limit, cursor)
	switch {
	case err != nil:
		readError(w, r, "read organization teams", err)
		return
	case !data.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Invalid catalog cursor or limit.")
		return
	case !data.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationTeamCatalogMissingScope)
		return
	}
	page, previous, next := datedCatalogPage(data.items, limit, cursor)
	documents := make([]json.RawMessage, 0, len(page))
	for _, item := range page {
		documents = append(documents, item.Document)
	}
	writeCatalogHeaders(w, r, p.publicURL, data.hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(documents)
}

type organizationTeamCatalogData struct {
	authenticated    bool
	scoped           bool
	organizationName string
	organizationSlug string
	viewerRole       int
	openMembership   bool
	hits             int
	items            []datedCatalogItem
}

func (p *portal) readOrganizationTeamCatalog(ctx context.Context, session browserSession, token string,
	orgID int, slug string, limit int, cursor catalogCursor[time.Time],
) (organizationTeamCatalogData, error) {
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
	SELECT t.* FROM teams_team t
	JOIN organization_scope o ON o.id = t.organization_id
	WHERE o.viewer_allowed
),
page AS (
	SELECT t.* FROM visible_teams t
	WHERE ($11::timestamptz IS NULL AND ($7::timestamptz IS NULL OR t.created %s $7))
		OR ($11 IS NOT NULL AND (t.created, t.id) %s ($11, $12::bigint))
	ORDER BY t.created %s, t.id %s
	OFFSET $9 LIMIT $10
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT name FROM organization_scope WHERE viewer_allowed), ''),
	COALESCE((SELECT slug FROM organization_scope WHERE viewer_allowed), ''),
	COALESCE((SELECT viewer_role FROM organization_scope WHERE viewer_allowed), -1),
	COALESCE((SELECT open_membership FROM organization_scope WHERE viewer_allowed), false),
	(SELECT count(*) FROM (SELECT 1 FROM visible_teams LIMIT %d) AS counted),
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', t.id, 'position', t.created, 'document', `+organizationTeamProjectsDocumentSQL+`
		) ORDER BY t.created %s, t.id %s)
		FROM page t JOIN organization_scope o ON o.id = t.organization_id
		CROSS JOIN credential c
	), '[]'::jsonb)`, seek, seek, order, order, catalogMaxHits, order, order)

	var data organizationTeamCatalogData
	err := p.db.QueryRow(ctx, query, session.accountID, session.passwordVersion[:], token,
		glitchTipTeamCatalogReadScopes, orgID, slug, cursor.Position, organizationTeamCatalogScopesByRole[:],
		offset, limit+1, cursor.Keyset.Position, cursor.Keyset.ID,
	).Scan(&data.authenticated, &data.scoped, &data.organizationName, &data.organizationSlug, &data.viewerRole, &data.openMembership, &data.hits, &data.items)
	return data, err
}
