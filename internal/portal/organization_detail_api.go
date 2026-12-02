package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"unicode/utf8"
)

const (
	organizationDetailPath             = "/api/0/organizations/{organization}/{$}"
	organizationDetailTokenReadScope   = 1 << 10
	organizationDetailTokenWriteScopes = 3 << 11
	organizationDetailReadScopeNames   = "['org:admin', 'org:read', 'org:write']"
	organizationDetailWriteScopeNames  = "['org:admin', 'org:write']"
)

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

var organizationTeamDocumentSQL = fmt.Sprintf(`jsonb_build_object(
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

const organizationScopedViewerSQL = organizationAPICredentialSQL + `,
organization_scope AS (
	SELECT o.*, m.id AS viewer_member_id, m.role AS viewer_role,
		(c.scopes & $4::bigint & COALESCE(($8::bigint[])[m.role + 1], 0)) <> 0 AS viewer_allowed
	FROM credential c
	JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE c.allowed AND NOT o.is_deleted
		AND (($5 <> 0 AND o.id = $5) OR ($5 = 0 AND $6 <> '' AND o.slug = $6))
)`

var organizationDetailSQL = organizationScopedViewerSQL + `,
organization_detail AS (
	SELECT * FROM organization_scope WHERE viewer_allowed
)
` + organizationDetailResponseSQL

var organizationNameUpdateSQL = organizationScopedViewerSQL + `,
organization_detail AS (
	UPDATE organizations_ext_organization AS target
	SET name = $9::text, modified = statement_timestamp()
	FROM organization_scope scope
	WHERE target.id = scope.id AND scope.viewer_allowed AND NOT target.is_deleted
		AND $9::text IS NOT NULL
	RETURNING target.*, scope.viewer_member_id, scope.viewer_role
)
` + organizationDetailResponseSQL

var organizationDetailResponseSQL = `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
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
				SELECT jsonb_agg(` + organizationTeamDocumentSQL + ` ORDER BY t.id)
				FROM teams_team t
				WHERE t.organization_id = o.id
			), '[]'::jsonb)
		)
		FROM organization_detail o CROSS JOIN credential c
	)
`

func (p *portal) organizationDetailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	writing := r.Method == http.MethodPut
	scopeMask, scopeNames := int64(glitchTipOrganizationReadScopes), organizationDetailReadScopeNames
	var name *string
	var issue *organizationNameInputIssue
	if writing {
		if !p.loginTransportAllowed(r) {
			writeGlitchTipAPIError(w, http.StatusForbidden, "Organization name changes require HTTPS")
			return
		}
		scopeMask, scopeNames = organizationDetailTokenWriteScopes, organizationDetailWriteScopeNames
		name, issue = readOrganizationNameUpdate(w, r)
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	result, err := p.queryOrganizationDetail(r.Context(), session, token, orgID, slug, writing, name)
	switch {
	case err != nil:
		readError(w, r, "read or update organization detail", err)
	case !result.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !result.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+scopeNames+"; your token grants none of them.")
	case result.viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !result.roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(result.viewerRole, organizationDetailScopeByRole[:], scopeMask, scopeNames))
	case issue != nil:
		detail := map[string]any{"loc": []string{"body", "payload", "name"}, "type": issue.kind, "msg": issue.message}
		if issue.kind == "string_too_long" {
			detail["ctx"] = map[string]int{"max_length": organizationNameLimit}
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string][]map[string]any{"detail": {detail}})
	case len(result.document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	default:
		_ = json.NewEncoder(w).Encode(result.document)
	}
}

type scopedOrganizationResult struct {
	authenticated bool
	scoped        bool
	viewerRole    int
	roleAllowed   bool
	document      json.RawMessage
}

func (p *portal) queryOrganizationDetail(ctx context.Context, session browserSession, token string,
	orgID int, slug string, writing bool, name *string,
) (scopedOrganizationResult, error) {
	query := organizationDetailSQL
	scope := int64(glitchTipOrganizationReadScopes)
	if writing {
		query, scope = organizationNameUpdateSQL, organizationDetailTokenWriteScopes
	}
	args := []any{session.accountID, session.passwordVersion[:], token, scope,
		orgID, slug, organizationAccessByRole, organizationDetailScopeByRole[:]}
	if writing {
		args = append(args, name)
	}
	var result scopedOrganizationResult
	err := p.db.QueryRow(ctx, query, args...).Scan(
		&result.authenticated, &result.scoped, &result.viewerRole, &result.roleAllowed, &result.document)
	return result, err
}

func organizationRoleScopeDenial(role int, roleScopes []int64, scopes int64, scopeNames string) string {
	if role >= len(roleScopes) || role >= len(organizationRoleNames) {
		return "Permission denied"
	}
	prefix := "Permission denied. This endpoint requires one of " + scopeNames + "; "
	name := organizationRoleNames[role]
	if roleScopes[role]&scopes == 0 {
		return prefix + "your role in this organization (" + name + ") holds none of them."
	}
	return prefix + "your role (" + name + ") grants them but the API token you used does not."
}

type organizationNameInputIssue struct {
	kind    string
	message string
}

func readOrganizationNameUpdate(w http.ResponseWriter, r *http.Request) (*string, *organizationNameInputIssue) {
	field := readGlitchTipAPIFields(w, r, 16<<10)["name"]
	if field == nil {
		return nil, &organizationNameInputIssue{"missing", "Field required"}
	}
	var name *string
	if json.Unmarshal(field, &name) != nil || name == nil {
		return nil, &organizationNameInputIssue{"string_type", "Input should be a valid string"}
	}
	if issue := validateOrganizationNameUpdate(*name); issue != nil {
		return nil, issue
	}
	return name, nil
}

func validateOrganizationNameUpdate(name string) *organizationNameInputIssue {
	if utf8.RuneCountInString(name) > organizationNameLimit {
		return &organizationNameInputIssue{"string_too_long", "String should have at most 200 characters"}
	}
	if !validGlitchTipAPIText(name, organizationNameLimit) {
		return &organizationNameInputIssue{"value_error", "Enter a valid organization name"}
	}
	return nil
}
