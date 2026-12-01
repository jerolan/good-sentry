package portal

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountRecoveryRotationEligibilitySQL = sharedAccountSessionSQL + `
SELECT EXISTS (
	SELECT 1 FROM mfa_authenticator m WHERE m.user_id = a.id AND m.type <> 'recovery_codes'
)
FROM current_account a`

const insertViewedRecoveryEnrollmentSQL = `
INSERT INTO mfa_authenticator AS m (user_id, type, data, created_at)
VALUES ($1, 'recovery_codes',
	jsonb_build_object('seed', $2::text, 'used_mask', 0, 'viewed_at', $4::double precision), $3)
RETURNING ` + accountAuthenticatorCommonSQL

func (p *portal) rotateAccountRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if session.accountID <= 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var options map[string]json.RawMessage
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&options); err != io.EOF && (err != nil || decoder.Decode(new(any)) != io.EOF) {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "Invalid backup-code rotation request.", "")
		return
	}

	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start backup-code rotation", err)
		return
	}
	defer tx.Rollback(ctx)

	// Lock the account before reading its current factor and replacing the set.
	accountID := session.accountID
	if err := lockRecoveryAccount(ctx, tx, accountID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeAccountUnauthenticated(w, http.StatusUnauthorized)
		} else {
			readError(w, r, "lock account for backup-code rotation", err)
		}
		return
	}

	var eligible bool
	err = tx.QueryRow(ctx, accountRecoveryRotationEligibilitySQL, accountID, session.passwordVersion[:]).Scan(&eligible)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	case err != nil:
		readError(w, r, "check backup-code rotation account", err)
		return
	case !eligible:
		writeAuthenticatorError(w, http.StatusBadRequest, "cannot_generate_recovery_codes", "Recovery codes require an enrolled authenticator.", "")
		return
	}

	if _, err := tx.Exec(ctx, ` DELETE FROM mfa_authenticator WHERE user_id = $1 AND type = 'recovery_codes' `, accountID); err != nil {
		readError(w, r, "replace previous recovery enrollment", err)
		return
	}

	enrollment := recoveryEnrollment{Seed: hex.EncodeToString(randomBytes(40))}
	now := time.Now()
	viewedAt := float64(now.UnixNano()) / float64(time.Second)
	var metadata json.RawMessage
	err = tx.QueryRow(ctx, insertViewedRecoveryEnrollmentSQL, accountID, enrollment.Seed, now, viewedAt).Scan(&metadata)
	if err != nil {
		readError(w, r, "store replacement recovery enrollment", err)
		return
	}
	response, err := recoveryCodeResponse(enrollment, metadata)
	if err != nil {
		readError(w, r, "prepare replacement recovery codes", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish backup-code rotation", err)
		return
	}
	writeRecoveryCodeResponse(w, response)
}
