package portal

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
)

// The first three v7 API token bits grant project:read, project:write, and project:admin.
const glitchTipProjectKeyAdminScope = 1 << 2
const glitchTipProjectKeyWriteScopes = 1<<1 | glitchTipProjectKeyAdminScope
const glitchTipProjectKeyReadScopes = 1<<0 | glitchTipProjectKeyWriteScopes

func (p *portal) projectKeyAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	if strings.ContainsAny(projectSlug, "/\x00") {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}
	keyID := r.PathValue("key")
	query, scopes := glitchTipProjectKeyDetailSQL, glitchTipProjectKeyReadScopes
	creating := r.Method == http.MethodPost
	deleting := r.Method == http.MethodDelete
	var creation projectKeyCreation
	valid := true
	if creating {
		query, scopes = glitchTipProjectKeyCreateSQL, glitchTipProjectKeyWriteScopes
		creation, valid = readProjectKeyCreation(readGlitchTipAPIFields(w, r, p.ingestLimits.requestBytes))
		keyID = randomEventID()
	} else {
		var key pgtype.UUID
		if key.Scan(keyID) != nil || key.String() != keyID {
			writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
			return
		}
		if deleting {
			query, scopes = glitchTipProjectKeyDeleteSQL, glitchTipProjectKeyAdminScope
		}
	}
	params := []any{token, scopes, orgID, orgSlug, projectSlug, keyID}
	if creating {
		params = append(params, creation.name, creation.count, creation.window, valid)
	}

	var authenticated, scoped, member, permitted bool
	var record projectKeyAPIRecord
	var created *time.Time
	err := p.db.QueryRow(r.Context(), query, params...).Scan(
		&authenticated, &scoped, &member, &permitted,
		&record.ProjectID, &record.PublicID, &record.Name, &created, &record.RateLimit,
	)
	if err != nil {
		slog.ErrorContext(r.Context(), "project key API database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}

	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a project key name and an optional count and window.")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires a project scope.")
	case !member:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The project scope exceeds the organization's role.")
	case record.ProjectID == 0 || created == nil:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case deleting:
		w.WriteHeader(http.StatusNoContent)
	default:
		if creating {
			w.WriteHeader(http.StatusCreated)
		}
		_ = json.NewEncoder(w).Encode(p.projectKeyDocument(record, *created))
	}
}

type projectKeyAPIRecord struct {
	ProjectID int64           `json:"projectID"`
	PublicID  string          `json:"publicID"`
	Name      string          `json:"name"`
	RateLimit json.RawMessage `json:"rateLimit"`
}

func (p *portal) projectKeyDocument(record projectKeyAPIRecord, created time.Time) map[string]any {
	view := p.projectKeyView(record.ProjectID, projectKey{PublicKey: strings.ReplaceAll(record.PublicID, "-", "")})
	return map[string]any{
		"id": record.PublicID, "public": record.PublicID, "projectID": record.ProjectID,
		"label": record.Name, "name": record.Name, "dateCreated": created.UTC().Truncate(time.Millisecond),
		"rateLimit": record.RateLimit,
		"dsn": map[string]string{
			"public": view.DSN, "secret": view.DSN, "security": view.SecurityURL,
		},
	}
}

const glitchTipProjectKeyAccessSQL = glitchTipAPICredential + `,
membership AS (
	SELECT o.id AS organization_id,
		c.allowed AND (m.role IN (1, 2, 3) OR (m.role = 0 AND (c.scopes & $2::bigint & 1) <> 0)) AS permitted
	FROM credential c
	JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE NOT o.is_deleted
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
),
reachable_project AS (
	SELECT p.id
	FROM projects_project p
	WHERE p.slug = $5 AND NOT p.is_deleted
		AND EXISTS (SELECT 1 FROM membership m WHERE m.organization_id = p.organization_id AND m.permitted)
)
`

const glitchTipProjectKeyDetailSQL = glitchTipProjectKeyAccessSQL + `,
key_result AS (
	SELECT k.project_id, k.public_key, k.name, k.created, k.rate_limit_count, k.rate_limit_window
	FROM projects_projectkey k
	JOIN reachable_project p ON p.id = k.project_id
	WHERE k.public_key = $6::text::uuid
)
` + glitchTipProjectKeyResultSQL

const glitchTipProjectKeyCreateSQL = glitchTipProjectKeyAccessSQL + `,
key_result AS (
	INSERT INTO projects_projectkey (project_id, public_key, name, created, is_active, rate_limit_count, rate_limit_window)
	SELECT p.id, $6::text::uuid, $7, CURRENT_TIMESTAMP, true, $8::smallint, $9::smallint
	FROM reachable_project p WHERE $10::boolean
	RETURNING project_id, public_key, name, created, rate_limit_count, rate_limit_window
)
` + glitchTipProjectKeyResultSQL

const glitchTipProjectKeyDeleteSQL = glitchTipProjectKeyAccessSQL + `,
key_result AS (
	DELETE FROM projects_projectkey AS k
	USING reachable_project p
	WHERE p.id = k.project_id AND k.public_key = $6::text::uuid
	RETURNING k.project_id, k.public_key, k.name, k.created, k.rate_limit_count, k.rate_limit_window
)
` + glitchTipProjectKeyResultSQL

const glitchTipProjectKeyResultSQL = `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership),
	EXISTS (SELECT 1 FROM membership WHERE permitted),
	COALESCE(k.project_id, 0), COALESCE(k.public_key::text, ''), COALESCE(k.name, ''), k.created,
	` + projectKeyRateLimitJSON + `
FROM (VALUES (1)) AS result(singleton)
LEFT JOIN key_result k ON true`

const projectKeyRateLimitJSON = `CASE WHEN k.rate_limit_count > 0 AND k.rate_limit_window IS NOT NULL THEN
	jsonb_build_object('count', k.rate_limit_count, 'window', k.rate_limit_window)
END`

type projectKeyCreation struct {
	name   string
	count  *int16
	window *int16
}

func readProjectKeyCreation(fields map[string]json.RawMessage) (projectKeyCreation, bool) {
	var name *string
	if json.Unmarshal(fields["name"], &name) != nil || name == nil || !validProjectKeyName(*name) {
		return projectKeyCreation{}, false
	}
	result := projectKeyCreation{name: *name}
	raw, exists := fields["rateLimit"]
	if !exists {
		raw = fields["rate_limit"]
	}
	var quota *struct {
		Count  json.Number
		Window json.Number
	}
	if len(raw) != 0 && json.Unmarshal(raw, &quota) != nil {
		return projectKeyCreation{}, false
	}
	if quota == nil {
		return result, true
	}
	count, validCount := projectKeyQuotaInteger(quota.Count)
	window, validWindow := projectKeyQuotaInteger(quota.Window)
	if !validCount || !validWindow {
		return projectKeyCreation{}, false
	}
	result.count, result.window = &count, &window
	return result, true
}

func validProjectKeyName(name string) bool {
	return !strings.ContainsRune(name, 0) && utf8.RuneCountInString(name) <= 64
}

func projectKeyQuotaInteger(number json.Number) (int16, bool) {
	value, err := number.Float64()
	if err != nil || value < 0 || value > math.MaxInt16 || math.Trunc(value) != value {
		return 0, false
	}
	return int16(value), true
}
