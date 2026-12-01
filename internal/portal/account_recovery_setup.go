package portal

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	accountRecoverySetupPath = "/api/0/generate-recovery-codes/{$}"
	recoveryPreviewTTL       = 5 * time.Minute

	// The pinned database cache stores a single version-5 framed string.
	// The frame, memo and stop bytes are fixed around the 80-digit seed.
	recoveryPreviewPrefix = "\x80\x05\x95\x54\x00\x00\x00\x00\x00\x00\x00\x8c\x50"
	recoveryPreviewSuffix = "\x94."
	recoveryPreviewSize   = len(recoveryPreviewPrefix) + 80 + len(recoveryPreviewSuffix)
)

func recoveryPreviewEnrollment(stored string) recoveryEnrollment {
	if len(stored) != base64.StdEncoding.EncodedLen(recoveryPreviewSize) {
		return recoveryEnrollment{}
	}
	encoded, err := base64.StdEncoding.Strict().DecodeString(stored)
	if err != nil || len(encoded) != recoveryPreviewSize {
		return recoveryEnrollment{}
	}
	seed, prefix := strings.CutPrefix(string(encoded), recoveryPreviewPrefix)
	seed, suffix := strings.CutSuffix(seed, recoveryPreviewSuffix)
	if !prefix || !suffix {
		return recoveryEnrollment{}
	}
	return recoveryEnrollment{Seed: seed}
}

func (p *portal) accountRecoverySetup(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	confirm := r.Method == http.MethodPost
	var code string
	if confirm {
		fields := readGlitchTipAPIFields(w, r, 1024)
		switch {
		case fields == nil:
			writeGlitchTipAPIError(w, http.StatusBadRequest, "Cannot parse request body")
			return
		case len(fields["code"]) == 0 || fields["code"][0] != '"' || json.Unmarshal(fields["code"], &code) != nil:
			writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a recovery code as a string")
			return
		}
	}

	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start recovery code setup", err)
		return
	}
	defer tx.Rollback(ctx)

	// Use the same ownership lock as enrollment and replacement so a browser
	// confirmation and a new preview always see a coherent account state.
	accountID := session.accountID
	err = lockRecoveryAccount(ctx, tx, accountID)
	if err == nil {
		var owner int64
		err = tx.QueryRow(ctx, sharedAccountSessionSQL+" SELECT id FROM current_account",
			accountID, session.passwordVersion[:]).Scan(&owner)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	if err != nil {
		readError(w, r, "verify recovery setup session", err)
		return
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	key := ":1:users:recovery-seed:" + strconv.FormatInt(accountID, 10)
	now := time.Now()
	if confirm {
		p.confirmRecoverySetup(w, r, tx, accountID, key, code, now)
		return
	}

	enrollment := recoveryEnrollment{Seed: hex.EncodeToString(randomBytes(40))}
	stored := base64.StdEncoding.EncodeToString([]byte(recoveryPreviewPrefix + enrollment.Seed + recoveryPreviewSuffix))
	_, err = tx.Exec(ctx, `INSERT INTO django_cache (cache_key, value, expires) VALUES ($1, $2, $3)
	ON CONFLICT (cache_key) DO UPDATE SET value = EXCLUDED.value, expires = EXCLUDED.expires`,
		key, stored, now.Add(recoveryPreviewTTL).Truncate(time.Second))
	if err != nil {
		readError(w, r, "store recovery code preview", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish recovery code preview", err)
		return
	}
	codes, _, _ := enrollment.availableCodes()
	_ = json.NewEncoder(w).Encode(struct {
		Codes []string `json:"codes"`
	}{Codes: codes})
}

func (p *portal) confirmRecoverySetup(w http.ResponseWriter, r *http.Request, tx pgx.Tx, accountID int64, key, code string, now time.Time) {
	ctx := r.Context()
	var stored string
	err := tx.QueryRow(ctx, `SELECT value FROM django_cache WHERE cache_key = $1 AND expires > $2`,
		key, now).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		writeGlitchTipAPIError(w, http.StatusBadRequest, "No recovery codes set, use GET first")
		return
	}
	if err != nil {
		readError(w, r, "read recovery code preview", err)
		return
	}
	enrollment := recoveryPreviewEnrollment(stored)
	if enrollment.match(code) < 0 {
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Invalid code")
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mfa_authenticator WHERE user_id = $1 AND type = 'recovery_codes'`, accountID); err != nil {
		readError(w, r, "replace previous recovery setup", err)
		return
	}
	if _, err := tx.Exec(ctx, insertEnrollmentRecoverySQL, accountID, enrollment.Seed, now); err != nil {
		readError(w, r, "store confirmed recovery codes", err)
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM django_cache WHERE cache_key = $1`, key); err != nil {
		readError(w, r, "clear confirmed recovery preview", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish recovery code setup", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
