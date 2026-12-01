package portal

import (
	"context"
	"log/slog"
	"net/http"
)

const resendAccountEmailSQL = sharedAccountAPIAuthSQL + `
SELECT EXISTS (SELECT 1 FROM authenticated WHERE id IS NOT NULL),
	COALESCE((
		SELECT e.id FROM account_emailaddress e JOIN authenticated a ON a.id = e.user_id
		WHERE $4::boolean AND e.email = $5::varchar
			AND (NOT $6::boolean OR NOT e.verified)
	), 0)`

func (p *portal) resendAccountEmailConfirmationAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, bearer := p.accountAPICredentials(r)
	if bearer == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	// The pinned route accepts the selector syntax and looks up the caller's address.
	_, validTarget := accountProfileTarget(r.PathValue("user"))
	email, validEmail := readAccountEmail(readGlitchTipAPIFields(w, r, 16<<10))
	authenticated, addressID, err := p.lookupEmailConfirmationAddress(
		r.Context(), session, bearer, validTarget && validEmail, email, false,
	)
	switch {
	case err != nil:
		slog.ErrorContext(r.Context(), "account email confirmation address read failed")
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
	case addressID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	if err := p.deliverEmailConfirmation(r.Context(), addressID, email); err != nil {
		writeAccountEmailDeliveryError(w, r)
		return
	}
	w.Header().Del("Content-Type")
	w.WriteHeader(http.StatusNoContent)
}

func (p *portal) lookupEmailConfirmationAddress(ctx context.Context, session browserSession, bearer string, valid bool, email string, pendingOnly bool) (bool, int64, error) {
	var authenticated bool
	var addressID int64
	err := p.db.QueryRow(ctx, resendAccountEmailSQL, session.accountID, session.passwordVersion[:],
		bearer, valid, email, pendingOnly).Scan(&authenticated, &addressID)
	return authenticated, addressID, err
}
