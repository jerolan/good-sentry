package portal

import (
	"encoding/json"
	"net/http"
	"strings"
)

const updateProjectEnvironmentSQL = organizationScopedViewerSQL + `,
changed AS (
 UPDATE environments_environmentproject ep SET is_hidden = $10
 FROM organization_scope o
 JOIN projects_project p ON p.organization_id = o.id AND NOT p.is_deleted
 JOIN environments_environment e ON e.organization_id = o.id
 WHERE o.viewer_allowed AND p.slug = $7 AND e.name = $9
 AND ep.project_id = p.id AND ep.environment_id = e.id AND $11
 RETURNING ep.id, ep.is_hidden, e.name
)
SELECT EXISTS (SELECT 1 FROM credential),
 EXISTS (SELECT 1 FROM credential WHERE allowed),
 COALESCE((SELECT viewer_role FROM organization_scope), -1),
 EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
 (SELECT jsonb_build_object('id',id,'name',name,'isHidden',is_hidden) FROM changed)`

func (p *portal) updateProjectEnvironmentAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Environment changes require HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	name := r.PathValue("environment")
	if strings.ContainsAny(name, "/\x00") || !projectRESTSlugPattern.MatchString(r.PathValue("project")) {
		writeAPIError(w, http.StatusNotFound, "Not Found")
		return
	}
	fields := readAPIFields(w, r, 64<<10)
	hidden, issues := environmentChange(fields)
	roles := []int64{0, projectWriteScopes, projectWriteScopes, projectWriteScopes}
	const names = "['project:admin', 'project:write']"
	var authenticated, scoped, allowed bool
	var role int
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), updateProjectEnvironmentSQL, session.accountID, session.passwordVersion[:], token,
		projectWriteScopes, orgID, slug, r.PathValue("project"), roles, name, hidden, len(issues) == 0).Scan(&authenticated, &scoped, &role, &allowed, &document)
	switch {
	case err != nil:
		readError(w, r, "update project environment", err)
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case len(issues) > 0:
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{"detail": issues})
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+names+"; your token grants none of them.")
	case role < 0:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(role, roles, projectWriteScopes, names))
	case len(document) == 0:
		writeAPIError(w, http.StatusNotFound, "Not Found")
	default:
		_, _ = w.Write(document)
	}
}

// The path selects the environment. The required body name never renames it.
func environmentChange(fields map[string]json.RawMessage) (bool, []map[string]any) {
	var issues []map[string]any
	add := func(field, kind, message string) {
		issues = append(issues, map[string]any{"type": kind, "loc": []string{"body", "payload", field}, "msg": message})
	}
	if raw := fields["name"]; len(raw) == 0 {
		add("name", "missing", "Field required")
	} else if raw[0] != '"' {
		add("name", "string_type", "Input should be a valid string")
	}
	raw := fields["isHidden"]
	if raw == nil {
		raw = fields["is_hidden"]
	}
	if len(raw) == 0 {
		add("isHidden", "missing", "Field required")
		return false, issues
	}
	value := string(raw)
	if raw[0] == '"' {
		_ = json.Unmarshal(raw, &value)
	}
	hidden, ok := parseBoolean(value)
	if !ok {
		add("isHidden", "bool_parsing", "Input should be a valid boolean, unable to interpret input")
	}
	return hidden, issues
}
