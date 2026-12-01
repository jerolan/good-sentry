package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountRecoveryCodesPath = accountAuthenticatorsPath + "/recovery-codes"

const accountRecoveryReadSQL = sharedAccountSessionSQL + `
SELECT m.id, m.data, ` + accountAuthenticatorCommonSQL + `,
	COALESCE(m.data->'viewed_at' NOT IN ('null', '0', 'false', '""', '[]', '{}'), false)
FROM current_account a
JOIN mfa_authenticator m ON m.user_id = a.id AND m.type = 'recovery_codes'
FOR NO KEY UPDATE OF m`

type accountRecoveryCodeData struct {
	Type            string          `json:"type"`
	CreatedAt       json.RawMessage `json:"created_at"`
	LastUsedAt      json.RawMessage `json:"last_used_at"`
	TotalCodeCount  int             `json:"total_code_count"`
	UnusedCodeCount int             `json:"unused_code_count"`
	UnusedCodes     []string        `json:"unused_codes"`
}

func (e recoveryEnrollment) availableCodes() ([]string, int, bool) {
	if e.MigratedCodes != nil {
		return e.MigratedCodes, len(e.MigratedCodes), true
	}
	values, valid := e.generatedValues()
	if !valid {
		return nil, 0, false
	}
	codes := make([]string, 0, len(values))
	for slot, value := range values {
		if e.UsedMask&(1<<slot) == 0 {
			codes = append(codes, fmt.Sprintf("%08d", value))
		}
	}
	return codes, len(values), true
}

func lockRecoveryAccount(ctx context.Context, tx pgx.Tx, accountID int64) error {
	var locked int64
	return tx.QueryRow(ctx, ` SELECT id FROM users_user WHERE id = $1 FOR NO KEY UPDATE `, accountID).Scan(&locked)
}

func (p *portal) accountRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if session.accountID <= 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}

	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start recovery-code read", err)
		return
	}
	defer tx.Rollback(ctx)

	// A fresh read after the account lock sees a complete rotation even
	// when the first request began while the previous row was being replaced.
	if err := lockRecoveryAccount(ctx, tx, session.accountID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeAccountUnauthenticated(w, http.StatusUnauthorized)
		} else {
			readError(w, r, "lock account for recovery-code read", err)
		}
		return
	}

	var id int64
	var stored, metadata json.RawMessage
	var viewed bool
	err = tx.QueryRow(ctx, accountRecoveryReadSQL, session.accountID, session.passwordVersion[:]).
		Scan(&id, &stored, &metadata, &viewed)
	if errors.Is(err, pgx.ErrNoRows) {
		var active bool
		err = tx.QueryRow(ctx, sharedAccountSessionSQL+` SELECT EXISTS (SELECT 1 FROM current_account)`,
			session.accountID, session.passwordVersion[:]).Scan(&active)
		switch {
		case err != nil:
			readError(w, r, "check recovery-code account", err)
		case !active:
			writeAccountUnauthenticated(w, http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]int{"status": http.StatusNotFound})
		}
		return
	}
	if err != nil {
		readError(w, r, "read recovery enrollment", err)
		return
	}

	var enrollment recoveryEnrollment
	if err := json.Unmarshal(stored, &enrollment); err != nil {
		readError(w, r, "read recovery data format", err)
		return
	}
	response, err := recoveryCodeResponse(enrollment, metadata)
	if err != nil {
		readError(w, r, "read recovery response", err)
		return
	}

	if !viewed {
		seconds := float64(time.Now().UnixNano()) / float64(time.Second)
		_, err = tx.Exec(ctx, `
			UPDATE mfa_authenticator SET data = jsonb_set(data, '{viewed_at}', to_jsonb($2::double precision))
			WHERE id = $1`, id, seconds)
		if err != nil {
			readError(w, r, "record first recovery-code view", err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish recovery-code read", err)
		return
	}
	writeRecoveryCodeResponse(w, response)
}

func recoveryCodeResponse(enrollment recoveryEnrollment, metadata json.RawMessage) (accountRecoveryCodeData, error) {
	var response accountRecoveryCodeData
	if err := json.Unmarshal(metadata, &response); err != nil {
		return response, err
	}
	codes, total, valid := enrollment.availableCodes()
	if !valid {
		return response, errors.New("unsupported recovery data")
	}
	response.TotalCodeCount = total
	response.UnusedCodeCount = len(codes)
	response.UnusedCodes = codes
	return response, nil
}

func writeRecoveryCodeResponse(w http.ResponseWriter, response accountRecoveryCodeData) {
	_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusOK, "data": response})
}
