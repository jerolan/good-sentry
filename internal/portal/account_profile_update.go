package portal

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
)

var updateAccountProfileSQL = sharedAccountAPIAuthSQL + `,
updated AS (
	UPDATE users_user AS u
	SET name = $5, options = $6::jsonb
	FROM authenticated a
	WHERE u.id = a.id AND $4::boolean AND ($7::bigint IS NULL OR u.id = $7)
	RETURNING u.*
)
SELECT EXISTS (SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	(SELECT ` + accountProfileDocumentSQL + ` FROM updated u)`

func (p *portal) updateAccountProfileAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	id, validTarget := accountProfileTarget(r.PathValue("user"))
	name, options, validBody := readAccountProfileUpdate(readGlitchTipAPIFields(w, r, 16<<10))
	var authenticated bool
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), updateAccountProfileSQL, session.accountID, session.passwordVersion[:],
		bearer, validTarget && validBody, name, options, id).Scan(&authenticated, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "account profile database update failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !validTarget:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
	case !validBody:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a name and valid profile options.")
	case document == nil:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_ = json.NewEncoder(w).Encode(document)
	}
}

func readAccountProfileUpdate(fields map[string]json.RawMessage) (string, json.RawMessage, bool) {
	var name *string
	if json.Unmarshal(fields["name"], &name) != nil || name == nil || !validGlitchTipAPIText(*name, 255) {
		return "", nil, false
	}
	var options map[string]json.RawMessage
	if json.Unmarshal(fields["options"], &options) != nil {
		return "", nil, false
	}
	if options == nil {
		return *name, json.RawMessage("null"), true
	}

	normalized := make(map[string]any, 5)
	for _, field := range [...]struct{ wire, stored string }{
		{"timezone", "timezone"}, {"stacktraceOrder", "stacktrace_order"}, {"language", "language"},
		{"clock24Hours", "clock24_hours"}, {"preferredTheme", "preferred_theme"},
	} {
		raw, present := options[field.wire]
		if !present {
			raw = options[field.stored]
		}
		normalized[field.stored] = nil
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		value, valid := decodeAccountProfileOption(field.wire, raw)
		if !valid {
			return "", nil, false
		}
		normalized[field.stored] = value
	}
	encoded, err := json.Marshal(normalized)
	return *name, encoded, err == nil
}

func decodeAccountProfileOption(field string, raw json.RawMessage) (any, bool) {
	text := string(raw)
	if raw[0] == '"' && json.Unmarshal(raw, &text) != nil {
		return nil, false
	}

	switch field {
	case "stacktraceOrder":
		text = strings.TrimSpace(text)
		if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
			return integer, true
		}
		fraction, err := strconv.ParseFloat(text, 64)
		if err == nil && math.Abs(fraction) < 1<<53 && math.Trunc(fraction) == fraction {
			return int64(fraction), true
		}
		if string(raw) == "true" {
			return int64(1), true
		}
		return int64(0), string(raw) == "false"
	case "clock24Hours":
		switch strings.ToLower(text) {
		case "1", "true", "t", "y", "yes", "on":
			return true, true
		case "0", "false", "f", "n", "no", "off":
			return false, true
		default:
			return nil, false
		}
	default:
		return text, raw[0] == '"'
	}
}
