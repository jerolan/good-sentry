package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
)

const organizationDetailTokenReadScope = 1 << 10

var organizationDetailScopeByRole = [...]int64{
	organizationDetailTokenReadScope,
	organizationDetailTokenReadScope,
	organizationDetailTokenReadScope | glitchTipOrganizationWriteScope,
	glitchTipOrganizationReadScopes,
}

var organizationAccessByRole = [...][]string{
	{
		"project:read", "project:releases", "team:read",
		"event:read", "event:write", "event:admin", "org:read", "member:read",
	},
	{
		"project:read", "project:write", "project:admin", "project:releases",
		"team:read", "team:write", "team:admin", "event:read", "event:write", "event:admin",
		"org:read", "member:read", "org:integrations",
	},
	{
		"project:read", "project:write", "project:admin", "project:releases",
		"team:read", "team:write", "team:admin", "event:read", "event:write", "event:admin",
		"org:read", "org:write", "member:read", "member:write", "member:admin", "org:integrations",
	},
	organizationOwnerAccess,
}

var organizationDetailTeamDocumentSQL = fmt.Sprintf(`jsonb_build_object(
	'id', t.id::text, 'slug', t.slug, 'dateCreated', %s,
	'isMember', EXISTS (
		SELECT 1 FROM teams_team_members link
		WHERE link.team_id = t.id AND link.organizationuser_id = o.viewer_member_id
	),
	'memberCount', (
		SELECT count(*) FROM teams_team_members link
		JOIN organizations_ext_organizationuser m ON m.id = link.organizationuser_id
		WHERE link.team_id = t.id AND m.organization_id = t.organization_id
	)
)`, fmt.Sprintf(accountProfileDateSQL, "t.created"))

const organizationDetailProjectDocumentSQL = `jsonb_build_object(` + glitchTipProjectFieldsSQL + `,
	'isMember', ` + glitchTipProjectIsMemberSQL + projectCatalogTeamFieldsSQL + `
)`

var organizationDetailSQL = organizationAPICredentialSQL + `,
organization_detail AS (
	SELECT o.*, m.id AS viewer_member_id, m.role AS viewer_role,
		(c.scopes & COALESCE(($8::bigint[])[m.role + 1], 0)) <> 0 AS viewer_allowed
	FROM credential c
	JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE c.allowed AND NOT o.is_deleted
		AND (($5 <> 0 AND o.id = $5) OR ($5 = 0 AND $6 <> '' AND o.slug = $6))
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_detail), -1),
	(
		SELECT ` + organizationCatalogDocumentSQL + ` || jsonb_build_object(
			'openMembership', o.open_membership,
			'access', COALESCE($7::jsonb -> o.viewer_role::int, '[]'::jsonb),
			'projects', COALESCE((
				SELECT jsonb_agg(` + organizationDetailProjectDocumentSQL + ` ORDER BY p.id)
				FROM projects_project p
				WHERE p.organization_id = o.id AND NOT p.is_deleted
			), '[]'::jsonb),
			'teams', COALESCE((
				SELECT jsonb_agg(` + organizationDetailTeamDocumentSQL + ` ORDER BY t.id)
				FROM teams_team t
				WHERE t.organization_id = o.id
			), '[]'::jsonb)
		)
		FROM organization_detail o CROSS JOIN credential c
		WHERE o.viewer_allowed
	)
`

func (p *portal) organizationDetailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	var authenticated, scoped bool
	var viewerRole int
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), organizationDetailSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipOrganizationReadScopes, orgID, slug, organizationAccessByRole, organizationDetailScopeByRole[:],
	).Scan(&authenticated, &scoped, &viewerRole, &document)
	switch {
	case err != nil:
		readError(w, r, "read organization detail", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of ['org:admin', 'org:read', 'org:write']; your token grants none of them.")
	case viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case len(document) == 0 && viewerRole < len(organizationRoleNames):
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of ['org:admin', 'org:read', 'org:write']; your role ("+
			organizationRoleNames[viewerRole]+") grants them but the API token you used does not.")
	case len(document) == 0:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied")
	default:
		_ = json.NewEncoder(w).Encode(document)
	}
}
