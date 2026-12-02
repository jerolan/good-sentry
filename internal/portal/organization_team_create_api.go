package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"unicode/utf8"
)

const (
	glitchTipTeamCreateScopes       = (3 << 5) | (3 << 11)
	organizationTeamSlugLimit       = 50
	organizationTeamSlugPattern     = "^[-a-zA-Z0-9_]+$"
	organizationTeamWriteScopeNames = "['org:admin', 'org:write', 'team:admin', 'team:write']"
)

var organizationTeamCreateSQL = organizationScopedViewerSQL + fmt.Sprintf(`,
created_team AS (
	INSERT INTO teams_team (slug, organization_id, created)
	SELECT $7::text, o.id, statement_timestamp()
	FROM organization_scope o
	WHERE o.viewer_allowed AND $7::text IS NOT NULL
	ON CONFLICT (slug, organization_id) DO NOTHING
	RETURNING id, slug, organization_id, created
),
creator_membership AS (
	INSERT INTO teams_team_members (team_id, organizationuser_id)
	SELECT t.id, o.viewer_member_id FROM created_team t
	JOIN organization_scope o ON o.id = t.organization_id
	RETURNING team_id
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(
		SELECT jsonb_build_object(
			'id', t.id::text, 'slug', t.slug, 'dateCreated', %s,
			'isMember', true, 'memberCount', 1, 'projects', '[]'::jsonb
		)
		FROM created_team t JOIN creator_membership member ON member.team_id = t.id
	)`, fmt.Sprintf(accountProfileDateSQL, "t.created"))

func (p *portal) organizationTeamCreateAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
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
	teamSlug, validation := readOrganizationTeamSlug(w, r)

	var authenticated, scoped, roleAllowed bool
	var viewerRole int
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), organizationTeamCreateSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipTeamCreateScopes, orgID, orgSlug, teamSlug, organizationTeamCatalogScopesByRole[:],
	).Scan(&authenticated, &scoped, &viewerRole, &roleAllowed, &document)
	switch {
	case err != nil:
		readError(w, r, "create organization team", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			organizationTeamWriteScopeNames+"; your token grants none of them.")
	case viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(viewerRole,
			organizationTeamCatalogScopesByRole[:], glitchTipTeamCreateScopes, organizationTeamWriteScopeNames))
	case validation != nil:
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string][]map[string]any{"detail": {validation}})
	case len(document) == 0:
		writeGlitchTipAPIError(w, http.StatusConflict, "A team with this slug already exists.")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(document)
	}
}

func readOrganizationTeamSlug(w http.ResponseWriter, r *http.Request) (*string, map[string]any) {
	field := readGlitchTipAPIFields(w, r, 8<<10)["slug"]
	issue := map[string]any{"loc": []string{"body", "payload", "slug"}}
	var slug *string
	switch {
	case field == nil:
		issue["type"], issue["msg"] = "missing", "Field required"
	case json.Unmarshal(field, &slug) != nil || slug == nil:
		issue["type"], issue["msg"] = "string_type", "Input should be a valid string"
	case utf8.RuneCountInString(*slug) > organizationTeamSlugLimit:
		issue["type"], issue["msg"] = "string_too_long", "String should have at most 50 characters"
		issue["ctx"] = map[string]int{"max_length": organizationTeamSlugLimit}
	case !projectRESTSlugPattern.MatchString(*slug):
		issue["type"], issue["msg"] = "string_pattern_mismatch", "String should match pattern '"+organizationTeamSlugPattern+"'"
		issue["ctx"] = map[string]string{"pattern": organizationTeamSlugPattern}
	default:
		return slug, nil
	}
	return nil, issue
}
