package portal

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountTOTPRemovalSQL = sharedAccountSessionSQL + `
SELECT m.id IS NOT NULL, NOT EXISTS (
	SELECT 1 FROM mfa_authenticator factor
	WHERE factor.user_id = u.id AND factor.type NOT IN ('totp', 'webauthn', 'recovery_codes')
), ` + accountWebAuthnKeysSQL + ` IS NOT NULL,
COALESCE(` + accountWebAuthnSessionVersionSQL + `, ` + accountPasswordSessionVersionSQL + `)
FROM current_account a JOIN users_user u ON u.id = a.id ` + accountTOTPJoinSQL

func (s *sessionRegistry) claimAccountFactorRemoval(token string, actor browserIdentity, now time.Time) ([]string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, present := s.sessions[token]
	if !present || !now.Before(current.expires) || current.browserIdentity != actor {
		return nil, false
	}
	return s.beginTOTPChangeLocked(actor, now)
}

func (p *portal) removeAccountTOTP(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := sessionToken(r)
	session, _ := p.sessions.get(token, time.Now())
	if session.accountID <= 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}

	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start authenticator removal", err)
		return
	}
	defer tx.Rollback(ctx)

	// Use the account lock shared with the enrollment and backup-code changes.
	err = lockRecoveryAccount(ctx, tx, session.accountID)
	var enrolled, supportedFactors, remainingKey bool
	var nextVersion []byte
	if err == nil {
		err = tx.QueryRow(ctx, accountTOTPRemovalSQL, session.accountID, session.passwordVersion[:]).
			Scan(&enrolled, &supportedFactors, &remainingKey, &nextVersion)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "verify authenticator removal", err)
		return
	}
	if !enrolled {
		writeAuthenticatorRemoved(w)
		return
	}
	if !supportedFactors {
		writeAuthenticatorError(w, http.StatusConflict, "additional_authenticator",
			"The authenticator app cannot be removed while an unsupported sign-in factor is registered.", "")
		return
	}

	preexisting, claimed := p.sessions.claimAccountFactorRemoval(token, session.browserIdentity, time.Now())
	if !claimed {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	committed := false
	defer func() {
		if !committed {
			p.sessions.abortTOTPChange(session.accountID)
		}
	}()
	if _, err := tx.Exec(ctx, `DELETE FROM mfa_authenticator
		WHERE user_id = $1 AND (type = 'totp' OR (NOT $2 AND type = 'recovery_codes'))`, session.accountID, remainingKey); err != nil {
		readError(w, r, "remove authenticator app", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish authenticator removal", err)
		return
	}
	p.sessions.finishTOTPChange(preexisting, session.browserIdentity, [sha256.Size]byte(nextVersion), time.Now())
	committed = true
	writeAuthenticatorRemoved(w)
}

func writeAuthenticatorRemoved(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]int{"status": http.StatusOK})
}
