package portal

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"rsc.io/qr"
)

const accountTOTPEnrollmentPath = accountAuthenticatorsPath + "/totp"

const accountAddressesVerifiedSQL = `NOT EXISTS (
	SELECT 1 FROM account_emailaddress e WHERE e.user_id = a.id AND NOT e.verified
)`

const accountTOTPEnrollmentSQL = sharedAccountSessionSQL + `
SELECT u.email, ` + accountAddressesVerifiedSQL + `, m.id IS NOT NULL, ` + accountAuthenticatorCommonSQL + `
FROM current_account a JOIN users_user u ON u.id = a.id ` + accountTOTPJoinSQL

const insertTOTPEnrollmentSQL = `
WITH new_authenticator AS (
	INSERT INTO mfa_authenticator (user_id, type, data, created_at)
	VALUES ($1, 'totp', jsonb_build_object('secret', $2::text), $3)
	RETURNING id, user_id, type, data, created_at, last_used_at
)
SELECT ` + accountAuthenticatorCommonSQL + `, ` + accountTOTPVersionSQL + `
FROM new_authenticator m JOIN users_user u ON u.id = m.user_id`

const insertEnrollmentRecoverySQL = `
INSERT INTO mfa_authenticator (user_id, type, data, created_at)
SELECT $1, 'recovery_codes', jsonb_build_object('seed', $2::text, 'used_mask', 0), $3
WHERE NOT EXISTS (
	SELECT 1 FROM mfa_authenticator m WHERE m.user_id = $1 AND m.type = 'recovery_codes'
)`

type accountTOTPEnrollment struct {
	email    string
	eligible bool
	enrolled bool
	data     json.RawMessage
}

type accountTOTPQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readTOTPEnrollment(ctx context.Context, db accountTOTPQuerier, actor browserIdentity) (accountTOTPEnrollment, error) {
	var state accountTOTPEnrollment
	err := db.QueryRow(ctx, accountTOTPEnrollmentSQL, actor.accountID, actor.passwordVersion[:]).
		Scan(&state.email, &state.eligible, &state.enrolled, &state.data)
	return state, err
}

func (s *sessionRegistry) replaceTOTPPreview(token string, actor browserIdentity, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, present := s.sessions[token]
	if !present || !now.Before(current.expires) || current.browserIdentity != actor {
		return ""
	}
	seed := base32.StdEncoding.EncodeToString(randomBytes(20))
	s.totpPreviews[token] = seed
	return seed
}

func (s *sessionRegistry) getTOTPPreview(token string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.totpPreviews[token]
}

func (s *sessionRegistry) claimTOTPPreview(token string, actor browserIdentity, preview string, now time.Time) ([]string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, present := s.sessions[token]
	if !present || !now.Before(current.expires) || current.browserIdentity != actor || s.totpPreviews[token] != preview {
		return nil, false
	}
	preexisting, claimed := s.beginTOTPChangeLocked(actor, now)
	if claimed {
		delete(s.totpPreviews, token)
	}
	return preexisting, claimed
}

func (s *sessionRegistry) beginTOTPChangeLocked(actor browserIdentity, now time.Time) ([]string, bool) {
	if s.totpChanges[actor.accountID] != nil {
		return nil, false
	}
	s.totpChanges[actor.accountID] = make(chan struct{})
	var preexisting []string
	for key, session := range s.sessions {
		if session.browserIdentity == actor && now.Before(session.expires) {
			preexisting = append(preexisting, key)
		}
	}
	return preexisting, true
}

func (s *sessionRegistry) finishTOTPChange(preexisting []string, actor browserIdentity, version [sha256.Size]byte, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, token := range preexisting {
		session, present := s.sessions[token]
		if present && session.browserIdentity == actor && now.Before(session.expires) {
			session.passwordVersion = version
			s.sessions[token] = session
			delete(s.totpPreviews, token)
			s.clearKeyRegistrationLocked(token)
		}
	}
	s.endTOTPChangeLocked(actor.accountID)
}

func (s *sessionRegistry) abortTOTPChange(accountID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endTOTPChangeLocked(accountID)
}

func (s *sessionRegistry) endTOTPChangeLocked(accountID int64) {
	if done := s.totpChanges[accountID]; done != nil {
		delete(s.totpChanges, accountID)
		close(done)
	}
}

func (s *sessionRegistry) refreshAfterTOTPChange(ctx context.Context, token string, prior browserIdentity) (browserSession, bool) {
	s.mu.Lock()
	done := s.totpChanges[prior.accountID]
	s.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return browserSession{}, false
		}
	}
	rec, found := s.get(token, time.Now())
	return rec, found && rec.accountID == prior.accountID && rec.browserIdentity != prior
}

func (s *sessionRegistry) discardStaleAccountSession(token string, prior browserIdentity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, present := s.sessions[token]; present && current.browserIdentity == prior &&
		s.totpChanges[prior.accountID] == nil {
		s.removeSessionLocked(token)
	}
}

func writeTOTPEnrollment(w http.ResponseWriter, data json.RawMessage) {
	_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusOK, "data": data})
}

func writeAuthenticatorError(w http.ResponseWriter, status int, code, message, field string) {
	issue := map[string]string{"code": code, "message": message}
	if field != "" {
		issue["param"] = field
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "errors": []map[string]string{issue}})
}

func (p *portal) inspectTOTPEnrollment(w http.ResponseWriter, r *http.Request) {
	p.inspectTOTPPreview(w, r, false)
}

func (p *portal) inspectTOTPSetup(w http.ResponseWriter, r *http.Request) {
	p.inspectTOTPPreview(w, r, true)
}

func (p *portal) inspectTOTPPreview(w http.ResponseWriter, r *http.Request, includeQRCode bool) {
	setGlitchTipAPIHeaders(w)
	token := sessionToken(r)
	session, _ := p.sessions.get(token, time.Now())
	if session.accountID <= 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	state, err := readTOTPEnrollment(r.Context(), p.db, session.browserIdentity)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "read TOTP enrollment", err)
		return
	}
	if state.enrolled {
		writeTOTPEnrollment(w, state.data)
		return
	}
	if !state.eligible {
		writeAuthenticatorError(w, http.StatusConflict, "unverified_email", "Verify your email addresses before enabling an authenticator.", "")
		return
	}
	secret := p.sessions.replaceTOTPPreview(token, session.browserIdentity, time.Now())
	if secret == "" {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	issuer := p.publicURL.Hostname()
	uri := url.URL{
		Scheme: "otpauth", Host: "totp", Path: "/" + issuer + ":" + state.email,
		RawQuery: url.Values{"issuer": {issuer}, "secret": {secret}}.Encode(),
	}
	meta := map[string]string{"secret": secret, "totp_url": uri.String()}
	if includeQRCode {
		code, err := qr.Encode(uri.String(), qr.M)
		if err != nil {
			readError(w, r, "render TOTP setup QR", err)
			return
		}
		meta["qr_png"] = base64.StdEncoding.EncodeToString(code.PNG())
	}
	w.WriteHeader(http.StatusNotFound)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusNotFound,
		"meta":   meta,
	})
}

func (p *portal) activateAccountTOTP(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := sessionToken(r)
	session, _ := p.sessions.get(token, time.Now())
	if session.accountID <= 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var input struct {
		Code string `json:"code"`
	}
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "Invalid activation request.", "code")
		return
	}
	code := strings.TrimSpace(input.Code)
	if code == "" {
		writeAuthenticatorError(w, http.StatusBadRequest, "required", "This field is required.", "code")
		return
	}

	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start TOTP activation", err)
		return
	}
	defer tx.Rollback(ctx)

	// Serialize enrollment before checking the live account in a fresh
	// statement. A later activation sees whatever the first one committed.
	var locked int64
	err = tx.QueryRow(ctx, ` SELECT id FROM users_user WHERE id = $1 FOR UPDATE `, session.accountID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "lock account for TOTP activation", err)
		return
	}
	// Lock existing addresses after the account lock so the verified
	// address check remains valid through the enrollment transaction.
	if _, err := tx.Exec(ctx, ` SELECT id FROM account_emailaddress WHERE user_id = $1 FOR SHARE `, session.accountID); err != nil {
		readError(w, r, "lock email addresses for TOTP activation", err)
		return
	}
	state, err := readTOTPEnrollment(ctx, tx, session.browserIdentity)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "check TOTP activation", err)
		return
	}
	if !state.eligible {
		writeAuthenticatorError(w, http.StatusBadRequest, "unverified_email", "Verify your email addresses before enabling an authenticator.", "code")
		return
	}
	preview := p.sessions.getTOTPPreview(token)
	now := time.Now()
	if state.enrolled || preview == "" || !matchesTOTP(preview, code, now) {
		writeAuthenticatorError(w, http.StatusBadRequest, "incorrect_code", "The code is incorrect.", "code")
		return
	}
	preexisting, claimed := p.sessions.claimTOTPPreview(token, session.browserIdentity, preview, now)
	if !claimed {
		writeAuthenticatorError(w, http.StatusBadRequest, "incorrect_code", "The code is incorrect.", "code")
		return
	}

	completed := false
	defer func() {
		if !completed {
			p.sessions.abortTOTPChange(session.accountID)
		}
	}()
	var data json.RawMessage
	var version []byte
	err = tx.QueryRow(ctx, insertTOTPEnrollmentSQL, session.accountID, preview, now).Scan(&data, &version)
	if err != nil {
		readError(w, r, "persist TOTP enrollment", err)
		return
	}
	if _, err = tx.Exec(ctx, insertEnrollmentRecoverySQL, session.accountID, hex.EncodeToString(randomBytes(40)), now); err != nil {
		readError(w, r, "persist enrollment recovery codes", err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		readError(w, r, "finish TOTP activation", err)
		return
	}

	p.sessions.finishTOTPChange(preexisting, session.browserIdentity, [sha256.Size]byte(version), time.Now())
	completed = true
	writeTOTPEnrollment(w, data)
}
