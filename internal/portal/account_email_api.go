package portal

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
)

type accountEmailAddress struct {
	Email      string `json:"email"`
	IsPrimary  bool   `json:"isPrimary"`
	IsVerified bool   `json:"isVerified"`
}

const accountEmailDocumentTemplateSQL = `COALESCE((
	SELECT jsonb_agg(jsonb_build_object(
		'email', e.email,
		'isPrimary', e."primary",
		'isVerified', e.verified
	) ORDER BY %[1]s)
	FROM (
		SELECT id, email, "primary", verified
		FROM account_emailaddress
		WHERE user_id = u.id
		ORDER BY %[1]s
		LIMIT 200
	) e
), '[]'::jsonb)`

var (
	accountEmailDocumentSQL       = fmt.Sprintf(accountEmailDocumentTemplateSQL, "email, id")
	accountEmailPortalDocumentSQL = fmt.Sprintf(accountEmailDocumentTemplateSQL, `"primary" DESC, email, id`)
)

var accountEmailAddressesSQL = sharedAccountAPIAuthSQL + `
SELECT EXISTS (SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	(
		SELECT ` + accountEmailDocumentSQL + `
		FROM authenticated a JOIN users_user u ON u.id = a.id
		WHERE $5::boolean AND ($4::bigint IS NULL OR a.id = $4)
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
