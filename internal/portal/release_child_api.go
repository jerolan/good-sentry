package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

// Commit and deployment routes accept project:write, project:admin, and project:releases.
const glitchTipReleaseChildScope = (1 << 1) | (1 << 2) | glitchTipReleaseScope

const glitchTipReleaseChildTarget = glitchTipAPICredential + `
, membership AS (
	SELECT o.id, (c.scopes & CASE WHEN m.role = 0 THEN $6::bigint ELSE $2::bigint END) <> 0 AS permitted
	FROM organizations_ext_organization o
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
	JOIN credential c ON c.user_id = m.user_id
	WHERE NOT o.is_deleted AND m.role IN (0, 1, 2, 3)
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
), visible_release AS (
	SELECT r.id FROM releases_release r JOIN membership m ON r.organization_id = m.id
	WHERE m.permitted AND r.version = $5
)
`

const glitchTipReleaseChildResult = `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership WHERE NOT permitted),
	(SELECT document FROM result)
`

func (s *glitchTipV7Store) releaseChildAPI(w http.ResponseWriter, r *http.Request, read, write string,
	writeStatus int, validationMessage string, parse func() ([]any, bool),
) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	version := r.PathValue("version")
	if !validReleaseMetadata(version) || strings.ContainsRune(version, '/') {
		orgID, slug, version = 0, "", ""
	}
	query := read
	params := []any{token, glitchTipReleaseChildScope, orgID, slug, version, glitchTipReleaseScope}
	valid := true
	status := http.StatusOK
	if r.Method == http.MethodPost {
		var input []any
		input, valid = parse()
		query, status = write, writeStatus
		params = append(params, input...)
		params = append(params, valid)
	}
	var authenticated, hasScope, roleDenied bool
	var document json.RawMessage
	err := s.db.QueryRow(r.Context(), query, params...).Scan(&authenticated, &hasScope, &roleDenied, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "release subresource API database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, validationMessage)
	case !hasScope || roleDenied:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The token or organization role lacks permission for this release operation.")
	case len(document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(status)
		_, _ = w.Write(document)
	}
}
