package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var (
	errIncorrectRecoveryCode = errors.New("incorrect backup code")
	errFactorChallengeGone   = errors.New("second-factor challenge expired or cancelled")
	errSignInCapacity        = errors.New("no available browser session")
)

func (s *sessionRegistry) reserveRecoverySession(token string, cancel context.CancelFunc, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)
	pending, present := s.totpChallenges[token]
	if !present || !now.Before(pending.expires) {
		return errFactorChallengeGone
	}
	return s.reserveFactorSessionLocked(token, pending, cancel)
}

func (s *sessionRegistry) reserveFactorSessionLocked(token string, pending totpChallenge, cancel context.CancelFunc) error {
	if pending.cancelRecovery != nil || len(s.sessions)+s.reservedSessions >= maxBrowserSessions {
		return errSignInCapacity
	}
	pending.cancelRecovery = cancel
	s.totpChallenges[token] = pending
	s.reservedSessions++
	return nil
}

func (s *sessionRegistry) finishFactorSession(challenge, prior string, committed bool, now time.Time) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reservedSessions--
	pending, active := s.totpChallenges[challenge]
	delete(s.totpChallenges, challenge)
	if !active || !now.Before(pending.expires) {
		return "", false
	}
	if !committed {
		return "", true
	}
	token := s.createLoginLocked(pending.actor, pending.oidc, pending.loginIdentity, prior, now)
	delete(s.totpAttempts, pending.actor.accountID)
	return token, true
}

func (p *portal) submitRecoverySignIn(w http.ResponseWriter, r *http.Request, pending totpChallenge, prompt factorPrompt, code string) {
	ctx, cancel := context.WithDeadline(r.Context(), pending.expires)
	defer cancel()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "verify backup code", err)
		return
	}
	defer tx.Rollback(ctx)

	api := r.URL.Path == browserFactorPath
	id, err := consumeRecoveryCode(ctx, tx, pending.actor, code)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		p.clearTOTPSignIn(w, r)
		if api {
			_ = tx.Rollback(ctx)
			p.writeLoginFlows(w, r, totpChallenge{})
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case errors.Is(err, errIncorrectRecoveryCode):
		if api {
			writeAccountFieldErrors(w, accountFieldError{"incorrect_code", "Incorrect code.", "code"})
			return
		}
		prompt.Error = "Backup code is incorrect or has already been used."
		renderStatus(w, http.StatusBadRequest, "signin-totp", prompt)
		return
	case err != nil:
		readError(w, r, "verify backup code", err)
		return
	}

	// Keep the one-use code available if the challenge has closed or the
	// browser session cannot be issued. The update is still uncommitted.
	challenge := totpChallengeToken(r)
	err = p.sessions.reserveRecoverySession(challenge, cancel, time.Now())
	if errors.Is(err, errFactorChallengeGone) {
		p.clearTOTPSignIn(w, r)
		if api {
			_ = tx.Rollback(ctx)
			p.writeLoginFlows(w, r, totpChallenge{})
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err != nil {
		if api {
			writeAccountStatus(w, 429)
			return
		}
		prompt.Error = "Try signing in again shortly."
		renderStatus(w, http.StatusTooManyRequests, "signin-totp", prompt)
		return
	}

	err = tx.Commit(ctx)
	token, active := p.sessions.finishFactorSession(challenge, sessionToken(r), err == nil, time.Now())
	http.SetCookie(w, p.totpCookie("", -1))
	if !active {
		if api {
			writeAccountStatus(w, 409)
			return
		}
		destination := "/login"
		if err == nil {
			destination = "/login?backup=used"
		}
		http.Redirect(w, r, destination, http.StatusSeeOther)
		return
	}
	if err != nil {
		readError(w, r, "finish backup-code sign-in", err)
		return
	}
	if api {
		p.sessions.recordLoginFactor(token, pending, "recovery_codes", id)
		p.sendBrowserSession(w, r, token)
		return
	}
	p.redirectAfterFactor(w, r, token, pending.destination)
}

const generatedRecoveryCodeCount = 10

type recoveryEnrollment struct {
	Seed          string   `json:"seed"`
	UsedMask      uint16   `json:"used_mask"`
	MigratedCodes []string `json:"migrated_codes"`
}

func consumeRecoveryCode(ctx context.Context, tx pgx.Tx, actor browserIdentity, code string) (int64, error) {
	if err := lockRecoveryAccount(ctx, tx, actor.accountID); err != nil {
		return 0, err
	}
	var id int64
	var stored json.RawMessage
	err := tx.QueryRow(ctx, sharedAccountSessionSQL+`
		SELECT r.id, r.data FROM current_account a
		JOIN mfa_authenticator r ON r.user_id = a.id AND r.type = 'recovery_codes'
		WHERE EXISTS (
			SELECT 1 FROM mfa_authenticator factor
			WHERE factor.user_id = a.id AND factor.type IN ('totp', 'webauthn')
		)
		FOR NO KEY UPDATE OF r`, actor.accountID, actor.passwordVersion[:]).Scan(&id, &stored)
	if err != nil {
		return 0, err
	}

	var enrollment recoveryEnrollment
	if err = json.Unmarshal(stored, &enrollment); err != nil {
		return 0, errIncorrectRecoveryCode
	}
	index := enrollment.match(code)
	if index < 0 {
		return 0, errIncorrectRecoveryCode
	}
	now := time.Now()
	if enrollment.MigratedCodes != nil {
		_, err = tx.Exec(ctx, ` UPDATE mfa_authenticator
			SET data = jsonb_set(data, '{migrated_codes}', (data->'migrated_codes') - $2::integer), last_used_at = $3
			WHERE id = $1 `, id, index, now)
	} else {
		mask := enrollment.UsedMask | (1 << index)
		_, err = tx.Exec(ctx, ` UPDATE mfa_authenticator
			SET data = jsonb_set(data, '{used_mask}', to_jsonb($2::integer)), last_used_at = $3
			WHERE id = $1 `, id, int32(mask), now)
	}
	return id, err
}

func (e recoveryEnrollment) match(code string) int {
	eightDigits := len(code) == 8 && strings.Trim(code, "0123456789") == ""
	if e.MigratedCodes != nil {
		if !eightDigits && utf8.RuneCountInString(code) != 16 {
			return -1
		}
		for i, entry := range e.MigratedCodes {
			if subtle.ConstantTimeCompare([]byte(entry), []byte(code)) == 1 {
				return i
			}
		}
		return -1
	}
	if !eightDigits {
		return -1
	}
	entered, err := strconv.ParseUint(code, 10, 32)
	if err != nil {
		return -1
	}
	values, valid := e.generatedValues()
	if !valid {
		return -1
	}
	for slot, value := range values {
		if e.UsedMask&(1<<slot) == 0 && subtle.ConstantTimeEq(int32(value), int32(entered)) == 1 {
			return slot
		}
	}
	return -1
}

func (e recoveryEnrollment) generatedValues() ([generatedRecoveryCodeCount]uint32, bool) {
	var values [generatedRecoveryCodeCount]uint32
	// The pinned default adapter stores an 80-character hexadecimal seed.
	if len(e.Seed) != 80 || strings.Trim(e.Seed, "0123456789abcdef") != "" {
		return values, false
	}
	mac := hmac.New(sha1.New, []byte(e.Seed))
	for slot := range values {
		// Each slot extends the authenticated transcript with a right-aligned
		// index and comma. Use the first four digest bytes.
		label := [4]byte{' ', ' ', byte('0' + slot), ','}
		mac.Write(label[:])
		values[slot] = binary.BigEndian.Uint32(mac.Sum(nil)[:4]) % 100000000
	}
	return values, true
}
