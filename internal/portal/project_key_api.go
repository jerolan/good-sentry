package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// The first three v7 API token bits grant project:read, project:write, and project:admin.
const glitchTipProjectReadScope = 1 << 0
const glitchTipProjectKeyDetailScopes = glitchTipProjectReadScope | 1<<1 | 1<<2

func (p *portal) projectKeyDetailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	keyID := r.PathValue("key")
	var key pgtype.UUID
	if key.Scan(keyID) != nil || key.String() != keyID || strings.ContainsAny(projectSlug, "/\x00") {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	var authenticated, scoped, member, permitted bool
	var projectID int64
	var publicID, name string
	var created *time.Time
	var rateLimit json.RawMessage
	err := p.db.QueryRow(r.Context(), glitchTipProjectKeyDetailSQL,
		token, glitchTipProjectKeyDetailScopes, orgID, orgSlug, projectSlug, key, glitchTipProjectReadScope,
	).Scan(&authenticated, &scoped, &member, &permitted, &projectID, &publicID, &name, &created, &rateLimit)
	if err != nil {
		slog.ErrorContext(r.Context(), "project key API database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}

	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires a project scope.")
	case !member:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The project scope exceeds the organization's role.")
	case projectID == 0 || created == nil:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		view := p.projectKeyView(projectID, projectKey{PublicKey: strings.ReplaceAll(publicID, "-", "")})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": publicID, "public": publicID, "projectID": projectID,
			"label": name, "name": name, "dateCreated": created.UTC().Truncate(time.Millisecond),
			"rateLimit": rateLimit,
			"dsn": map[string]string{
				"public": view.DSN, "secret": view.DSN, "security": view.SecurityURL,
			},
		})
	}
}

const glitchTipProjectKeyDetailSQL = glitchTipAPICredential + `,
membership AS (
	SELECT o.id AS organization_id,
		c.allowed AND (m.role IN (1, 2, 3) OR (m.role = 0 AND (c.scopes & $7::bigint) <> 0)) AS permitted
	FROM credential c
	JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE NOT o.is_deleted
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
),
visible_key AS (
	SELECT k.project_id, k.public_key, k.name, k.created, k.rate_limit_count, k.rate_limit_window
	FROM projects_projectkey k
	JOIN projects_project p ON p.id = k.project_id
	WHERE k.public_key = $6::uuid AND p.slug = $5 AND NOT p.is_deleted
		AND EXISTS (SELECT 1 FROM membership m WHERE m.organization_id = p.organization_id AND m.permitted)
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership),
	EXISTS (SELECT 1 FROM membership WHERE permitted),
	COALESCE(k.project_id, 0), COALESCE(k.public_key::text, ''), COALESCE(k.name, ''), k.created,
	CASE WHEN k.rate_limit_count > 0 AND k.rate_limit_window IS NOT NULL THEN
		jsonb_build_object('count', k.rate_limit_count, 'window', k.rate_limit_window)
	END
FROM (VALUES (1)) AS result(singleton)
LEFT JOIN visible_key k ON true`
