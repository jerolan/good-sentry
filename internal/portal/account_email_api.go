package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

const accountEmailAddressesSQL = sharedAccountAPIAuthSQL + `
SELECT EXISTS (SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	(
		SELECT COALESCE((
			SELECT jsonb_agg(jsonb_build_object(
				'email', e.email,
				'isPrimary', e."primary",
				'isVerified', e.verified
			) ORDER BY e.email, e.id)
			FROM (
				SELECT id, email, "primary", verified
				FROM account_emailaddress
				WHERE user_id = a.id
				ORDER BY email, id
				LIMIT 200
			) e
		), '[]'::jsonb)
		FROM authenticated a
		WHERE a.id IS NOT NULL AND $5::boolean AND ($4::bigint IS NULL OR a.id = $4)
	)`

func (p *portal) accountEmailAddressesAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	id, valid := accountProfileTarget(r.PathValue("user"))
	var authenticated bool
	var document json.RawMessage
	err := p.db.QueryRow(r.Context(), accountEmailAddressesSQL, session.accountID,
		session.passwordVersion[:], bearer, id, valid).Scan(&authenticated, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "account email list database read failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
	case document == nil:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_ = json.NewEncoder(w).Encode(document)
	}
}
