package portal

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
)

const (
	organizationTeamDetailPath       = "/api/0/teams/{organization}/{team}/{$}"
	organizationTeamDetailReadScopes = 7 << 4
	organizationTeamDetailScopeNames = "['team:admin', 'team:read', 'team:write']"
)

var organizationTeamDetailSQL = organizationScopedViewerSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	COALESCE((SELECT slug FROM organization_scope WHERE viewer_allowed), ''),
	COALESCE((SELECT open_membership FROM organization_scope WHERE viewer_allowed), false),
	(
		SELECT ` + organizationTeamProjectsDocumentSQL + `
		FROM organization_scope o
		JOIN teams_team t ON t.organization_id = o.id
		CROSS JOIN credential c
		WHERE o.viewer_allowed AND t.slug = $7
	)`

type organizationTeamDetailData struct {
	scopedOrganizationResult
	organizationSlug string
	openMembership   bool
}

func (p *portal) readOrganizationTeamDetail(ctx context.Context, session browserSession, token string,
	orgID int, orgSlug, teamSlug string,
) (organizationTeamDetailData, error) {
	return loadOrganizationTeamDetail(ctx, p.db.QueryRow, session, token, orgID, orgSlug, teamSlug)
}

func loadOrganizationTeamDetail(ctx context.Context, queryRow func(context.Context, string, ...any) pgx.Row,
	session browserSession, token string, orgID int, orgSlug, teamSlug string,
) (organizationTeamDetailData, error) {
	var data organizationTeamDetailData
	err := queryRow(ctx, organizationTeamDetailSQL, session.accountID, session.passwordVersion[:],
		token, organizationTeamDetailReadScopes, orgID, orgSlug, teamSlug, organizationTeamCatalogScopesByRole[:],
	).Scan(&data.authenticated, &data.scoped, &data.viewerRole, &data.roleAllowed, &data.organizationSlug, &data.openMembership, &data.document)
	return data, err
}

func (p *portal) organizationTeamDetailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	teamSlug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(teamSlug) {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	data, err := p.readOrganizationTeamDetail(r.Context(), session, token, orgID, orgSlug, teamSlug)
	switch {
	case err != nil:
		readError(w, r, "read organization team detail", err)
	case !data.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !data.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+organizationTeamDetailScopeNames+"; your token grants none of them.")
	case data.viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !data.roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(data.viewerRole,
			organizationTeamCatalogScopesByRole[:], organizationTeamDetailReadScopes, organizationTeamDetailScopeNames))
	case len(data.document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	default:
		_ = json.NewEncoder(w).Encode(data.document)
	}
}
