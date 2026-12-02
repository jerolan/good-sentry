package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountSecurityKeyRemovalStateSQL = sharedAccountSessionSQL + `
SELECT EXISTS (SELECT 1 FROM mfa_authenticator m WHERE m.user_id = a.id AND m.type = 'totp')
FROM current_account a`

const selectedAccountSecurityKeysSQL = `
SELECT id FROM mfa_authenticator
WHERE user_id = $1 AND type = 'webauthn' AND id = ANY($2::bigint[])`

const deleteAccountSecurityKeysSQL = `
DELETE FROM mfa_authenticator
WHERE user_id = $1 AND type = 'webauthn' AND id = ANY($2::bigint[])`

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

	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start security key removal", err)
		return
	}
	defer tx.Rollback(ctx)
	err = lockRecoveryAccount(ctx, tx, session.accountID)
	var appEnrolled bool
	if err == nil {
		err = tx.QueryRow(ctx, accountSecurityKeyRemovalStateSQL, session.accountID, session.passwordVersion[:]).Scan(&appEnrolled)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "verify security key removal owner", err)
		return
	}
	if !appEnrolled {
		writeAuthenticatorError(w, http.StatusConflict, "removal_unavailable", "Removing a security key requires an active authenticator app.", "")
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

	active, ok := p.sessions.get(token, time.Now())
	if !ok || active.browserIdentity != session.browserIdentity {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if _, err := tx.Exec(ctx, deleteAccountSecurityKeysSQL, session.accountID, selected); err != nil {
		readError(w, r, "remove selected security keys", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish security key removal", err)
		return
	}
	writeAuthenticatorRemoved(w)
}
