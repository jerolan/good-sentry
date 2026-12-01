package portal

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/text/unicode/norm"
)

// The reference confirmation foreign key is deferred. Delete confirmation rows
// for the addresses returned by the owner-scoped DELETE in the same statement.
const removeAccountEmailSQL = sharedAccountAPIAuthSQL + `,
removed AS (
	DELETE FROM account_emailaddress e USING authenticated a
	WHERE e.user_id = a.id AND $5::boolean AND ($4::bigint IS NULL OR a.id = $4)
		AND e.email = $6 AND NOT e."primary"
	RETURNING e.id
),
removed_confirmations AS (
	DELETE FROM account_emailconfirmation c USING removed e WHERE c.email_address_id = e.id
)
SELECT EXISTS (SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	EXISTS (SELECT 1 FROM removed)`

func (p *portal) removeAccountEmailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	id, validTarget := accountProfileTarget(r.PathValue("user"))
	email, validEmail := readAccountEmail(readGlitchTipAPIFields(w, r, 16<<10))
	authenticated, removed, err := p.removeAccountEmail(r.Context(), session, bearer, id, validTarget && validEmail, email)
	if err != nil {
		slog.ErrorContext(r.Context(), "account email removal database write failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !validTarget:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
	case !validEmail:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a valid email address.")
	case !removed:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.Header().Del("Content-Type")
		w.WriteHeader(http.StatusNoContent)
	}
}

func (p *portal) removeAccountEmail(ctx context.Context, session browserSession, bearer string, id *int64, valid bool, email string) (bool, bool, error) {
	var authenticated, removed bool
	err := p.db.QueryRow(ctx, removeAccountEmailSQL, session.accountID,
		session.passwordVersion[:], bearer, id, valid, email).Scan(&authenticated, &removed)
	return authenticated, removed, err
}

func readAccountEmail(fields map[string]json.RawMessage) (string, bool) {
	var value string
	if json.Unmarshal(fields["email"], &value) != nil {
		return "", false
	}
	return normalizeAccountEmail(value)
}

func normalizeAccountEmail(value string) (string, bool) {
	value = strings.TrimSpace(value)
	address, err := mail.ParseAddress(value)
	if err != nil {
		return "", false
	}
	raw := value
	if start := strings.LastIndexByte(value, '<'); start >= 0 && strings.HasSuffix(value, ">") {
		raw = strings.TrimSpace(value[start+1 : len(value)-1])
	}
	if raw != address.Address {
		return "", false
	}
	at := strings.LastIndexByte(raw, '@')
	local, domain := norm.NFC.String(raw[:at]), raw[at+1:]
	ascii, err := idna.Lookup.ToASCII(domain)
	if err != nil || len(local)+1+len(ascii) > 254 || len(local) > 64 {
		return "", false
	}
	lastDot := strings.LastIndexByte(ascii, '.')
	if lastDot <= 0 || lastDot == len(ascii)-1 {
		return "", false
	}
	suffix := ascii[lastDot+1:]
	switch suffix {
	case "localhost", "invalid", "test", "example", "local", "onion":
		return "", false
	}
	if suffix[0] < 'a' || suffix[0] > 'z' {
		return "", false
	}
	unicodeDomain, err := idna.Lookup.ToUnicode(ascii)
	return local + "@" + unicodeDomain, err == nil
}
