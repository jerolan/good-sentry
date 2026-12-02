package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	organizationTeamRenameScopes     = 3 << 5
	organizationTeamRenameScopeNames = "['team:admin', 'team:write']"
)

var organizationTeamRenameSQL = organizationScopedViewerSQL + `,
renamed_team AS (
	UPDATE teams_team target
	SET slug = $9::text
	FROM organization_scope scope
	WHERE scope.viewer_allowed AND target.organization_id = scope.id AND target.slug = $7
		AND $9::text IS NOT NULL
	RETURNING target.*
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(
		SELECT ` + organizationTeamProjectsDocumentSQL + `
		FROM organization_scope o
		JOIN renamed_team t ON t.organization_id = o.id
		CROSS JOIN credential c
	)`

func (p *portal) organizationTeamRenameAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	oldSlug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(oldSlug) {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Organization team changes require HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	newSlug, validation := readOrganizationTeamSlug(w, r)
	data, err := p.renameOrganizationTeam(r.Context(), session, token, orgID, orgSlug, oldSlug, newSlug)
	switch {
	case organizationTeamRenameConflict(err):
		writeGlitchTipAPIError(w, http.StatusConflict, organizationTeamConflictMessage)
	case err != nil:
		readError(w, r, "rename organization team", err)
	case !data.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !data.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			organizationTeamRenameScopeNames+"; your token grants none of them.")
	case data.viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !data.roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(data.viewerRole,
			organizationTeamCatalogScopesByRole[:], organizationTeamRenameScopes, organizationTeamRenameScopeNames))
	case validation != nil:
		writeOrganizationTeamSlugIssue(w, validation)
	case len(data.document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	default:
		_ = json.NewEncoder(w).Encode(data.document)
	}
}

func organizationTeamRenameConflict(err error) bool {
	var constraint *pgconn.PgError
	return errors.As(err, &constraint) && constraint.Code == "23505"
}

func (p *portal) renameOrganizationTeam(ctx context.Context, session browserSession, token string,
	orgID int, orgSlug, oldSlug string, newSlug *string,
) (scopedOrganizationResult, error) {
	var data scopedOrganizationResult
	err := p.db.QueryRow(ctx, organizationTeamRenameSQL, session.accountID, session.passwordVersion[:],
		token, organizationTeamRenameScopes, orgID, orgSlug, oldSlug, organizationTeamCatalogScopesByRole[:], newSlug,
	).Scan(&data.authenticated, &data.scoped, &data.viewerRole, &data.roleAllowed, &data.document)
	return data, err
}
