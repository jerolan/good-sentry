package portal

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const statusPageCreatePath = "/api/0/organizations/{organization}/status-pages/{$}"
const statusPageNameLimit = 200

const statusPageCreateSQL = organizationScopedViewerSQL + `,
created AS (
	INSERT INTO uptime_statuspage (name, slug, is_public, organization_id, created)
	SELECT $9, $10, $11, o.id, statement_timestamp()
	FROM organization_scope o
	WHERE o.viewer_allowed AND $7::boolean
	ON CONFLICT (organization_id, slug) DO NOTHING
	RETURNING name, slug, is_public
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(SELECT jsonb_build_object('name', name, 'slug', slug, 'isPublic', is_public, 'monitors', '[]'::jsonb)
		FROM created)
`

func (p *portal) createStatusPageAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Status page creation requires HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}

	name, public, issues := readStatusPageCreateInput(readGlitchTipAPIFields(w, r, 16<<10))
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	base := slugFromName(name, statusPageNameLimit)
	first := 1
	if base == "" {
		first = 2
	}

	// Let the existing uniqueness constraint choose the next available slug under concurrent creates.
	for suffix := first; ; suffix++ {
		pageSlug := base
		if suffix > 1 {
			ending := "-" + strconv.Itoa(suffix)
			pageSlug = strings.TrimRight(base[:min(len(base), statusPageNameLimit-len(ending))], "-_") + ending
		}
		var created scopedOrganizationResult
		err := p.db.QueryRow(r.Context(), statusPageCreateSQL, session.accountID, session.passwordVersion[:],
			token, organizationProjectWriteOnlyScope, orgID, slug, len(issues) == 0, organizationProjectWriteScopesByRole[:],
			name, pageSlug, public).
			Scan(&created.authenticated, &created.scoped, &created.viewerRole, &created.roleAllowed, &created.document)
		switch {
		case err != nil:
			readError(w, r, "create status page", err)
		case !created.authenticated:
			writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
		case len(issues) != 0:
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string][]glitchTipValidationIssue{"detail": issues})
		case !created.scoped:
			writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
				organizationProjectWriteScopeNames+"; your token grants none of them.")
		case created.viewerRole < 0:
			writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
		case !created.roleAllowed:
			writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(created.viewerRole,
				organizationProjectWriteScopesByRole[:], organizationProjectWriteOnlyScope, organizationProjectWriteScopeNames))
		case len(created.document) == 0:
			continue
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write(created.document)
		}
		return
	}
}

func readStatusPageCreateInput(fields map[string]json.RawMessage) (string, bool, []glitchTipValidationIssue) {
	var name string
	var public bool
	var issues []glitchTipValidationIssue
	add := func(field, category, message string, context map[string]any) {
		issues = append(issues, glitchTipValidationIssue{
			Type: category, Location: []string{"body", "payload", field}, Message: message, Context: context,
		})
	}

	switch raw := fields["name"]; {
	case raw == nil:
		add("name", "missing", "Field required", nil)
	case string(raw) == "null" || json.Unmarshal(raw, &name) != nil:
		add("name", "string_type", "Input should be a valid string", nil)
	case strings.IndexByte(name, 0) >= 0:
		add("name", "value_error", "Input contains a null character", nil)
	case utf8.RuneCountInString(name) > statusPageNameLimit:
		add("name", "string_too_long", "String should have at most 200 characters",
			map[string]any{"max_length": statusPageNameLimit})
	}

	field := "isPublic"
	raw := fields[field]
	if raw == nil && fields["is_public"] != nil {
		field, raw = "is_public", fields["is_public"]
	}
	if raw != nil {
		value := string(raw)
		if raw[0] == '"' {
			_ = json.Unmarshal(raw, &value)
		}
		var valid bool
		public, valid = parseGlitchTipBoolean(value)
		if !valid {
			add(field, "bool_parsing", "Input should be a valid boolean", nil)
		}
	}
	return name, public, issues
}
