package portal

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const glitchTipAPICredential = `
WITH credential AS (
	SELECT t.user_id, t.scopes, (t.scopes & $2::bigint) <> 0 AS allowed
	FROM api_tokens_apitoken t JOIN users_user u ON u.id = t.user_id
	WHERE t.token = $1 AND u.is_active
)
`

// The first three v7 API token bits grant project:read, project:write, and project:admin.
const glitchTipProjectAdminScope = 1 << 2
const glitchTipProjectWriteScopes = 1<<1 | glitchTipProjectAdminScope
const glitchTipProjectReadScope = 1 << 0
const glitchTipProjectReadScopes = glitchTipProjectReadScope | glitchTipProjectWriteScopes
const glitchTipOrganizationWriteScope = 1 << 11
const glitchTipTeamCatalogReadScopes = (7 << 4) | (7 << 10)
const glitchTipTeamWriteScopes = 3 << 5

const glitchTipOrganizationMembershipSQL = glitchTipAPICredential + `,
membership AS (
	SELECT o.id AS organization_id,
		(c.scopes & $2::bigint & CASE m.role
			-- v7 project, team, and organization bits start at 0, 4, and 10.
			WHEN 0 THEN 1 | (1 << 4) | (1 << 10)
			WHEN 1 THEN 7 | (7 << 4) | (1 << 10)
			WHEN 2 THEN 7 | (7 << 4) | (3 << 10)
			WHEN 3 THEN 7 | (7 << 4) | (7 << 10)
			ELSE 0
		END) <> 0 AS permitted
	FROM credential c
	JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
	JOIN organizations_ext_organization o ON o.id = m.organization_id
	WHERE NOT o.is_deleted
`

const glitchTipOrganizationAccessSQL = glitchTipOrganizationMembershipSQL + `
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
)
`

const glitchTipProjectAccessSQL = glitchTipOrganizationAccessSQL + `,
reachable_project AS (
	SELECT p.id
	FROM projects_project p
	WHERE p.slug = $5 AND NOT p.is_deleted
		AND EXISTS (SELECT 1 FROM membership m WHERE m.organization_id = p.organization_id AND m.permitted)
)
`

func glitchTipAPIOrganization(segment string) (int, string) {
	if segment == "" || strings.ContainsAny(segment, "/\x00") {
		return 0, ""
	}
	if strings.Trim(segment, "0123456789") != "" {
		return 0, segment
	}
	id, err := strconv.ParseInt(segment, 10, 32)
	if err != nil || id < 1 || segment[0] == '0' {
		return 0, ""
	}
	return int(id), ""
}

func setGlitchTipAPIHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
}

func glitchTipAPIToken(r *http.Request) string {
	authorization := strings.Fields(r.Header.Get("Authorization"))
	if len(authorization) != 2 || !strings.EqualFold(authorization[0], "Bearer") || len(authorization[1]) != 64 {
		return ""
	}
	token := authorization[1]
	if _, err := hex.DecodeString(token); err != nil {
		return ""
	}
	return token
}

func writeGlitchTipAPIError(w http.ResponseWriter, status int, detail string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"detail": detail})
}

func readGlitchTipAPIFields(w http.ResponseWriter, r *http.Request, limit int64) map[string]json.RawMessage {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return nil
	}
	return fields
}

func validGlitchTipAPIText(name string, limit int) bool {
	return !strings.ContainsRune(name, 0) && utf8.RuneCountInString(name) <= limit
}

func parseGlitchTipBoolean(text string) (bool, bool) {
	switch strings.ToLower(text) {
	case "1", "true", "t", "y", "yes", "on":
		return true, true
	case "0", "false", "f", "n", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func glitchTipAPINonnegativeInt16(number json.Number) (int16, bool) {
	value, err := number.Float64()
	if err != nil || value < 0 || value > math.MaxInt16 || math.Trunc(value) != value {
		return 0, false
	}
	return int16(value), true
}
