package portal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// AccountEmailConfig supplies the signing secret shared with GlitchTip and optional SMTP delivery.
type AccountEmailConfig struct {
	SigningSecret string
	SMTP          *AccountEmailSMTP
}

const addAccountEmailSQL = sharedAccountAPIAuthSQL + `,
added AS (
	INSERT INTO account_emailaddress (user_id, email, "primary", verified)
	SELECT id, $6::varchar, false, false FROM authenticated
	WHERE id IS NOT NULL AND $5::boolean AND ($4::bigint IS NULL OR id = $4)
		AND NOT EXISTS (SELECT 1 FROM account_emailaddress WHERE email = $6::varchar AND verified)
	ON CONFLICT (user_id, email) DO NOTHING
	RETURNING id
)
SELECT EXISTS(SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	EXISTS(SELECT 1 FROM authenticated WHERE id IS NOT NULL AND ($4::bigint IS NULL OR id = $4)),
	COALESCE((SELECT id FROM added), 0)`

func (p *portal) addAccountEmailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	target, validTarget := accountProfileTarget(r.PathValue("user"))
	email, validEmail := readAccountEmail(readGlitchTipAPIFields(w, r, 16<<10))
	authenticated, owned, addressID, err := p.addSecondaryEmail(r.Context(), session, bearer, target, validTarget && validEmail, email)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "account email addition database write failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !validTarget:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a numeric account ID or me.")
		return
	case !validEmail:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a valid email address.")
		return
	case !owned:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	case addressID == 0:
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Email already exists")
		return
	}

	if err := p.deliverSecondaryEmailConfirmation(r.Context(), addressID, email); err != nil {
		writeAccountEmailDeliveryError(w, r)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(accountEmailAddress{Email: email})
}

func (p *portal) addSecondaryEmail(ctx context.Context, session browserSession, bearer string, target *int64, valid bool, email string) (bool, bool, int64, error) {
	var authenticated, owned bool
	var addressID int64
	err := p.db.QueryRow(ctx, addAccountEmailSQL, session.accountID, session.passwordVersion[:],
		bearer, target, valid, email).Scan(&authenticated, &owned, &addressID)
	return authenticated, owned, addressID, err
}

func (p *portal) deliverSecondaryEmailConfirmation(ctx context.Context, addressID int64, email string) error {
	if p.accountEmailSMTP == nil {
		return nil
	}
	confirmation := p.publicURL
	confirmation.Path = accountProfileEmailConfirmationPath + "/" + p.signSecondaryEmailConfirmation(addressID, time.Now()) + "/"
	return p.accountEmailSMTP.sendConfirmation(ctx, email, confirmation.String())
}

func writeAccountEmailDeliveryError(w http.ResponseWriter, r *http.Request) {
	slog.ErrorContext(r.Context(), "account email confirmation delivery failed")
	writeGlitchTipAPIError(w, http.StatusInternalServerError, "Email confirmation delivery failed")
}

func (p *portal) signSecondaryEmailConfirmation(id int64, now time.Time) string {
	var encodedTimestamp [11]byte
	offset := len(encodedTimestamp) - 1
	unix := now.Unix()
	for unix >= 62 {
		encodedTimestamp[offset] = emailConfirmationAlphabet[unix%62]
		offset--
		unix /= 62
	}
	encodedTimestamp[offset] = emailConfirmationAlphabet[unix]
	payload := base64.RawURLEncoding.EncodeToString(strconv.AppendInt(nil, id, 10))
	unsigned := payload + ":" + string(encodedTimestamp[offset:])
	return unsigned + ":" + base64.RawURLEncoding.EncodeToString(p.emailConfirmationSignature(unsigned))
}
