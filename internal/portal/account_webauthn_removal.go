package portal

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountSecurityKeyRemovalStateSQL = sharedAccountSessionSQL + `
SELECT EXISTS (SELECT 1 FROM mfa_authenticator m WHERE m.user_id = a.id AND m.type = 'totp'),
	(SELECT COUNT(*) FROM mfa_authenticator m WHERE m.user_id = a.id AND m.type = 'webauthn')
FROM current_account a`

const accountVersionAfterKeyRemovalSQL = `SELECT COALESCE(` + accountWebAuthnSessionVersionSQL + `, ` + accountPasswordSessionVersionSQL + `)
FROM users_user u WHERE u.id = $1`

const selectedAccountSecurityKeysSQL = `
SELECT id FROM mfa_authenticator
WHERE user_id = $1 AND type = 'webauthn' AND id = ANY($2::bigint[])`

const deleteAccountSecurityKeysSQL = `
DELETE FROM mfa_authenticator
WHERE user_id = $1 AND (
	(type = 'webauthn' AND id = ANY($2::bigint[]))
	OR ($3 AND type = 'recovery_codes')
)`

func (p *portal) removeAccountSecurityKeys(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := sessionToken(r)
	session, ok := p.sessions.get(token, time.Now())
	if !ok {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	var ids []int64
	fields := readGlitchTipAPIFields(w, r, 8192)
	if raw := fields["authenticators"]; raw != nil && json.Unmarshal(raw, &ids) != nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid_list", "Enter a list of security key IDs.", "authenticators")
		return
	}
	if len(ids) == 0 {
		writeAuthenticatorError(w, http.StatusBadRequest, "required", "This field is required.", "authenticators")
		return
	}
	var expectedLast *bool
	if raw := fields["expect_last_key"]; raw != nil && json.Unmarshal(raw, &expectedLast) != nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "Enter a boolean value.", "expect_last_key")
		return
	}

	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start security key removal", err)
		return
	}
	defer tx.Rollback(ctx)
	err = lockRecoveryAccount(ctx, tx, session.accountID)
	var appEnrolled bool
	var keyCount int
	if err == nil {
		err = tx.QueryRow(ctx, accountSecurityKeyRemovalStateSQL, session.accountID, session.passwordVersion[:]).Scan(&appEnrolled, &keyCount)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "verify security key removal owner", err)
		return
	}
	rows, err := tx.Query(ctx, selectedAccountSecurityKeysSQL, session.accountID, ids)
	if err != nil {
		readError(w, r, "read security keys to remove", err)
		return
	}
	selected, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		readError(w, r, "read selected security keys", err)
		return
	}
	owned := make(map[int64]bool, len(selected))
	for _, id := range selected {
		owned[id] = true
	}
	for _, id := range ids {
		if !owned[id] {
			writeAuthenticatorError(w, http.StatusBadRequest, "invalid_choice",
				fmt.Sprintf("Select a valid choice. %d is not one of the available choices.", id), "authenticators")
			return
		}
	}

	dropBackupCodes := !appEnrolled && len(selected) == keyCount
	if expectedLast != nil && *expectedLast != dropBackupCodes {
		writeAuthenticatorError(w, http.StatusConflict, "sign_in_methods_changed", "Your sign-in methods have changed.", "")
		return
	}

	active, ok := p.sessions.get(token, time.Now())
	if !ok || active.browserIdentity != session.browserIdentity {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	var sessions []string
	finished := false
	if !appEnrolled {
		snapshot, claimed := p.sessions.claimAccountFactorRemoval(token, session.browserIdentity, time.Now())
		if !claimed {
			writeAccountUnauthenticated(w, http.StatusUnauthorized)
			return
		}
		sessions = snapshot
		defer func() {
			if !finished {
				p.sessions.abortTOTPChange(session.accountID)
			}
		}()
	}
	if _, err := tx.Exec(ctx, deleteAccountSecurityKeysSQL, session.accountID, selected, dropBackupCodes); err != nil {
		readError(w, r, "remove selected security keys", err)
		return
	}
	var version []byte
	if !appEnrolled {
		if err := tx.QueryRow(ctx, accountVersionAfterKeyRemovalSQL, session.accountID).Scan(&version); err != nil {
			readError(w, r, "read account session version after removing security keys", err)
			return
		}
		if len(version) != sha256.Size {
			readError(w, r, "read account session version after removing security keys", errors.New("invalid account session version"))
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish security key removal", err)
		return
	}
	if !appEnrolled {
		p.sessions.finishTOTPChange(sessions, session.browserIdentity, [sha256.Size]byte(version), time.Now())
		finished = true
	}
	writeAuthenticatorRemoved(w)
}
