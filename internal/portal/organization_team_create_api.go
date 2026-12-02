package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"unicode/utf8"
)

const (
	glitchTipTeamCreateScopes       = (3 << 5) | (3 << 11)
	organizationTeamConflictMessage = "A team with this slug already exists."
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

	created, err := p.createOrganizationTeam(r.Context(), session, token, orgID, orgSlug, teamSlug)
	switch {
	case err != nil:
		readError(w, r, "create organization team", err)
	case !created.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !created.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			organizationTeamWriteScopeNames+"; your token grants none of them.")
	case created.viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !created.roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(created.viewerRole,
			organizationTeamCatalogScopesByRole[:], glitchTipTeamCreateScopes, organizationTeamWriteScopeNames))
	case validation != nil:
		writeOrganizationTeamSlugIssue(w, validation)
	case len(created.document) == 0:
		writeGlitchTipAPIError(w, http.StatusConflict, organizationTeamConflictMessage)
	default:
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(created.document)
	}
}

func (p *portal) createOrganizationTeam(ctx context.Context, session browserSession, token string,
	orgID int, orgSlug string, teamSlug *string,
) (scopedOrganizationResult, error) {
	var created scopedOrganizationResult
	err := p.db.QueryRow(ctx, organizationTeamCreateSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipTeamCreateScopes, orgID, orgSlug, teamSlug, organizationTeamCatalogScopesByRole[:],
	).Scan(&created.authenticated, &created.scoped, &created.viewerRole, &created.roleAllowed, &created.document)
	return created, err
}

type organizationTeamSlugIssue struct {
	Type     string         `json:"type"`
	Location []string       `json:"loc"`
	Message  string         `json:"msg"`
	Context  map[string]any `json:"ctx,omitempty"`
}

func writeOrganizationTeamSlugIssue(w http.ResponseWriter, issue *organizationTeamSlugIssue) {
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(map[string][]*organizationTeamSlugIssue{"detail": {issue}})
}

func newOrganizationTeamSlugIssue(kind, message string, fields map[string]any) *organizationTeamSlugIssue {
	return &organizationTeamSlugIssue{Type: kind, Location: []string{"body", "payload", "slug"}, Message: message, Context: fields}
}

func readOrganizationTeamSlug(w http.ResponseWriter, r *http.Request) (*string, *organizationTeamSlugIssue) {
	field := readGlitchTipAPIFields(w, r, 8<<10)["slug"]
	if field == nil {
		return nil, newOrganizationTeamSlugIssue("missing", "Field required", nil)
	}
	var slug *string
	if json.Unmarshal(field, &slug) != nil || slug == nil {
		return nil, newOrganizationTeamSlugIssue("string_type", "Input should be a valid string", nil)
	}
	if issue := validateOrganizationTeamSlug(*slug); issue != nil {
		return nil, issue
	}
	return slug, nil
}

func validateOrganizationTeamSlug(slug string) *organizationTeamSlugIssue {
	if utf8.RuneCountInString(slug) > organizationTeamSlugLimit {
		return newOrganizationTeamSlugIssue("string_too_long", "String should have at most 50 characters",
			map[string]any{"max_length": organizationTeamSlugLimit})
	}
	if !projectRESTSlugPattern.MatchString(slug) {
		return newOrganizationTeamSlugIssue("string_pattern_mismatch",
			"String should match pattern '"+organizationTeamSlugPattern+"'",
			map[string]any{"pattern": organizationTeamSlugPattern})
	}
	return nil
}
