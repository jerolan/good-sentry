package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func (p *portal) projectKeyAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if r.Method == http.MethodPost || r.Method == http.MethodDelete {
		if session.accountID > 0 && !p.loginTransportAllowed(r) {
			writeAPIError(w, http.StatusForbidden, "Project key changes require HTTPS")
			return
		}
		if token == "" && session.accountID <= 0 {
			writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
			return
		}
	}
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	if strings.ContainsAny(projectSlug, "/\x00") {
		writeAPIError(w, http.StatusNotFound, "Not found.")
		return
	}
	keyID := r.PathValue("key")
	query, scopes := projectKeyDetailSQL, projectReadScopes
	creating := r.Method == http.MethodPost
	deleting := r.Method == http.MethodDelete
	var creation projectKeyCreation
	valid := true
	if creating {
		query, scopes = projectKeyCreateSQL, projectWriteScopes
		creation, valid = readProjectKeyCreation(readAPIFields(w, r, p.ingestLimits.requestBytes))
		keyID = randomEventID()
	} else {
		var key pgtype.UUID
		if key.Scan(keyID) != nil || key.String() != keyID {
			writeAPIError(w, http.StatusNotFound, "Not found.")
			return
		}
		if deleting {
			query, scopes = projectKeyDeleteSQL, projectAdminScope
		}
	}
	params := []any{session.accountID, session.passwordVersion[:], token, scopes, orgID, orgSlug, projectSlug,
		[]int64{projectReadScope, projectReadScopes, projectReadScopes, projectReadScopes}, keyID}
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
		writeAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}

	switch {
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, "Expected a project key name and an optional count and window.")
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "The API token requires a project scope.")
	case !member:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeAPIError(w, http.StatusForbidden, "The project scope exceeds the organization's role.")
	case record.ProjectID == 0 || created == nil:
		writeAPIError(w, http.StatusNotFound, "Not found.")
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

const projectKeyDetailSQL = scopedProjectAccessSQL + `,
key_result AS (
	SELECT k.project_id, k.public_key, k.name, k.created, k.rate_limit_count, k.rate_limit_window
	FROM projects_projectkey k
	JOIN reachable_project p ON p.id = k.project_id
	WHERE k.public_key = $9::text::uuid
)
` + projectKeyResultSQL

const projectKeyCreateSQL = scopedProjectAccessSQL + `,
key_result AS (
	INSERT INTO projects_projectkey (project_id, public_key, name, created, is_active, rate_limit_count, rate_limit_window)
	SELECT p.id, $9::text::uuid, $10, CURRENT_TIMESTAMP, true, $11::smallint, $12::smallint
	FROM reachable_project p WHERE $13::boolean
	RETURNING project_id, public_key, name, created, rate_limit_count, rate_limit_window
)
` + projectKeyResultSQL

const projectKeyDeleteSQL = scopedProjectAccessSQL + `,
key_result AS (
	DELETE FROM projects_projectkey AS k
	USING reachable_project p
	WHERE p.id = k.project_id AND k.public_key = $9::text::uuid
	RETURNING k.project_id, k.public_key, k.name, k.created, k.rate_limit_count, k.rate_limit_window
)
` + projectKeyResultSQL

const projectKeyResultSQL = `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM organization_scope),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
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
	if json.Unmarshal(fields["name"], &name) != nil || name == nil || !validAPIText(*name, 64) {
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
	count, validCount := aPINonnegativeInt16(quota.Count)
	window, validWindow := aPINonnegativeInt16(quota.Window)
	if !validCount || !validWindow {
		return projectKeyCreation{}, false
	}
	result.count, result.window = &count, &window
	return result, true
}
