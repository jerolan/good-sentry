package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const renameAccountSecurityKeySQL = sharedAccountSessionSQL + `,
renamed AS (
	UPDATE mfa_authenticator m
	SET data = jsonb_set(m.data, '{name}', to_jsonb($4::text))
	FROM current_account a
	WHERE m.user_id = a.id AND m.type = 'webauthn' AND m.id = $3
	RETURNING ` + accountAuthenticatorCommonSQL + ` || ` + accountSecurityKeyMetadataSQL + ` AS metadata
)
SELECT (SELECT metadata FROM renamed) FROM current_account`

func (p *portal) renameAccountSecurityKey(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := sessionToken(r)
	session, ok := p.sessions.get(token, time.Now())
	if !ok {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}

	fields := readGlitchTipAPIFields(w, r, 4096)
	var keyID *int64
	if raw := fields["id"]; raw != nil && json.Unmarshal(raw, &keyID) != nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid_choice", "Select a valid choice.", "id")
		return
	}
	if keyID == nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "required", "This field is required.", "id")
		return
	}

	var name string
	if raw := fields["name"]; raw != nil && json.Unmarshal(raw, &name) != nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "Enter a valid security key name.", "name")
		return
	}
	name = strings.TrimSpace(name)
	if name == "" {
		writeAuthenticatorError(w, http.StatusBadRequest, "required", "This field is required.", "name")
		return
	}
	if strings.ContainsRune(name, 0) {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "Enter a valid security key name.", "name")
		return
	}
	if length := utf8.RuneCountInString(name); length > 100 {
		writeAuthenticatorError(w, http.StatusBadRequest, "max_length",
			fmt.Sprintf("Ensure this value has at most 100 characters (it has %d).", length), "name")
		return
	}

	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start security key rename", err)
		return
	}
	defer tx.Rollback(ctx)
	if err := lockRecoveryAccount(ctx, tx, session.accountID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeAccountUnauthenticated(w, http.StatusUnauthorized)
		} else {
			readError(w, r, "lock account for key rename", err)
		}
		return
	}
	active, ok := p.sessions.get(token, time.Now())
	if !ok || active.browserIdentity != session.browserIdentity {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}

	var data json.RawMessage
	err = tx.QueryRow(ctx, renameAccountSecurityKeySQL, session.accountID, session.passwordVersion[:], *keyID, name).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "rename selected account security key", err)
		return
	}
	if data == nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid_choice", "Select a valid choice.", "id")
		return
	}

	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish security key rename", err)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusOK, "data": data})
}
