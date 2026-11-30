package portal

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const glitchTipAPICredential = `
WITH credential AS (
	SELECT t.user_id, t.scopes, (t.scopes & $2::bigint) <> 0 AS allowed
	FROM api_tokens_apitoken t JOIN users_user u ON u.id = t.user_id
	WHERE t.token = $1 AND u.is_active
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
