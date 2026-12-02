package portal

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

const (
	accountPasskeySignInPath = "/_allauth/browser/v1/auth/webauthn/login"
	passkeySignInCookieName  = "goodsentry_passkey"
)

const verifiedPasskeyAccountSQL = `
SELECT ` + accountAuthenticationUserSQL + `, ` + accountSessionVersionSQL + `
FROM users_user u ` + accountTOTPJoinSQL + `
WHERE u.id = $1 AND u.is_active AND EXISTS (
	SELECT 1 FROM account_emailaddress e WHERE e.user_id = u.id AND e.verified
)`

type passkeySignIn struct {
	ceremony *webauthn.SessionData
	cancel   context.CancelFunc
}

func (s *sessionRegistry) cancelPasskeySignInLocked(token string) {
	if pending := s.passkeySignIns[token]; pending != nil && pending.cancel != nil {
		pending.cancel()
	}
	delete(s.passkeySignIns, token)
}

func (s *sessionRegistry) openPasskeySignIn(prior string, ceremony *webauthn.SessionData, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)
	s.cancelPasskeySignInLocked(prior)
	if len(s.passkeySignIns) >= maxBrowserSessions {
		return ""
	}
	token := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	s.passkeySignIns[token] = &passkeySignIn{ceremony: ceremony}
	return token
}

func (s *sessionRegistry) claimPasskeySignIn(ctx context.Context, token string, now time.Time) (context.Context, *passkeySignIn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.passkeySignIns[token]
	if pending == nil || pending.cancel != nil || !now.Before(pending.ceremony.Expires) {
		return nil, nil
	}
	ctx, pending.cancel = context.WithDeadline(ctx, pending.ceremony.Expires)
	return ctx, pending
}

func (s *sessionRegistry) closePasskeySignIn(token string, claimed *passkeySignIn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if claimed == nil || s.passkeySignIns[token] == claimed {
		s.cancelPasskeySignInLocked(token)
	}
}

func (s *sessionRegistry) reservePasskeySession(token string, claimed *passkeySignIn, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)
	if s.passkeySignIns[token] != claimed || !now.Before(claimed.ceremony.Expires) {
		return errFactorChallengeGone
	}
	if len(s.sessions)+s.reservedSessions >= maxBrowserSessions {
		return errSignInCapacity
	}
	s.reservedSessions++
	return nil
}

func (s *sessionRegistry) finishPasskeySession(token, prior string, claimed *passkeySignIn, actor browserIdentity, committed bool, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reservedSessions--
	if !committed || s.passkeySignIns[token] != claimed || !now.Before(claimed.ceremony.Expires) {
		return ""
	}
	s.cancelPasskeySignInLocked(token)
	delete(s.totpAttempts, actor.accountID)
	return s.createLocked(actor, [sha256.Size]byte{}, prior, now)
}

func passkeySignInToken(r *http.Request) string {
	cookie, err := r.Cookie(passkeySignInCookieName)
	if err != nil || len(cookie.Value) != base64.RawURLEncoding.EncodedLen(32) {
		return ""
	}
	return cookie.Value
}

func (p *portal) passkeySignInCookie(value string, maxAge int) *http.Cookie {
	cookie := p.browserCookie(value, maxAge)
	cookie.Name = passkeySignInCookieName
	return cookie
}

func (p *portal) clearPasskeySignIn(w http.ResponseWriter, r *http.Request) {
	if token := passkeySignInToken(r); token != "" {
		p.sessions.closePasskeySignIn(token, nil)
		http.SetCookie(w, p.passkeySignInCookie("", -1))
	}
}

func (p *portal) beginAccountPasskeySignIn(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeAuthenticatorError(w, http.StatusForbidden, "secure_transport_required", "Sign-in requires HTTPS.", "")
		return
	}
	server, err := p.securityKeyProtocol()
	if err != nil {
		readError(w, r, "configure direct passkey sign-in", err)
		return
	}
	options, ceremony, err := server.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		readError(w, r, "prepare direct passkey sign-in", err)
		return
	}
	now := time.Now()
	token := p.sessions.openPasskeySignIn(passkeySignInToken(r), ceremony, now)
	if token == "" {
		writeAuthenticatorError(w, http.StatusTooManyRequests, "too_many_login_attempts", "Try again shortly.", "")
		return
	}
	http.SetCookie(w, p.passkeySignInCookie(token, int(ceremony.Expires.Sub(now)/time.Second)))
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data":   map[string]any{"request_options": options},
	})
}

func writeInvalidPasskey(w http.ResponseWriter) {
	writeAuthenticatorError(w, http.StatusBadRequest, "incorrect_code", "The passkey could not be verified.", "credential")
}

func (p *portal) completeAccountPasskeySignIn(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeAuthenticatorError(w, http.StatusForbidden, "secure_transport_required", "Sign-in requires HTTPS.", "")
		return
	}
	challenge := passkeySignInToken(r)
	ctx, pending := p.sessions.claimPasskeySignIn(r.Context(), challenge, time.Now())
	if pending == nil {
		writeInvalidPasskey(w)
		return
	}
	defer p.sessions.closePasskeySignIn(challenge, pending)
	http.SetCookie(w, p.passkeySignInCookie("", -1))

	fields := readGlitchTipAPIFields(w, r, 32<<10)
	assertion, err := protocol.ParseCredentialRequestResponseBytes(fields["credential"])
	if err != nil || !assertion.Response.AuthenticatorData.Flags.HasUserVerified() {
		writeInvalidPasskey(w)
		return
	}
	handle := string(assertion.Response.UserHandle)
	accountID, err := strconv.ParseInt(handle, 36, 64)
	if err != nil || accountID <= 0 || strconv.FormatInt(accountID, 36) != handle {
		writeInvalidPasskey(w)
		return
	}
	if !p.sessions.allowTOTP(accountID, time.Now()) {
		writeAuthenticatorError(w, http.StatusTooManyRequests, "too_many_login_attempts", "Try again shortly.", "")
		return
	}

	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start direct passkey sign-in", err)
		return
	}
	defer tx.Rollback(r.Context())
	var account json.RawMessage
	var version []byte
	err = lockRecoveryAccount(ctx, tx, accountID)
	if err == nil {
		err = tx.QueryRow(ctx, verifiedPasskeyAccountSQL, accountID).Scan(&account, &version)
	}
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(version) != sha256.Size) {
		writeInvalidPasskey(w)
		return
	}
	if err != nil {
		readError(w, r, "read verified passkey owner", err)
		return
	}

	actor := browserIdentity{accountID: accountID, passwordVersion: [sha256.Size]byte(version)}
	user, err := readAccountSecurityKeys(ctx, tx, actor, true)
	if errors.Is(err, pgx.ErrNoRows) {
		writeInvalidPasskey(w)
		return
	}
	if err != nil {
		readError(w, r, "read resident security keys", err)
		return
	}
	server, err := p.securityKeyProtocol()
	if err != nil {
		readError(w, r, "configure direct passkey verification", err)
		return
	}
	_, key, err := server.ValidatePasskeyLogin(func(_, _ []byte) (webauthn.User, error) { return user, nil },
		*pending.ceremony, assertion)
	if err != nil || key.Authenticator.CloneWarning {
		writeInvalidPasskey(w)
		return
	}
	keyID := user.keyRowID(key.ID)
	if keyID == 0 {
		writeInvalidPasskey(w)
		return
	}
	usedAt := time.Now()
	if err := recordSecurityKeyUse(ctx, tx, accountID, keyID, key, usedAt); err != nil {
		readError(w, r, "record direct passkey sign-in", err)
		return
	}
	if err := p.sessions.reservePasskeySession(challenge, pending, time.Now()); err != nil {
		if errors.Is(err, errFactorChallengeGone) {
			writeInvalidPasskey(w)
		} else {
			writeAuthenticatorError(w, http.StatusTooManyRequests, "too_many_login_attempts", "Try again shortly.", "")
		}
		return
	}
	err = tx.Commit(ctx)
	token := p.sessions.finishPasskeySession(challenge, sessionToken(r), pending, actor, err == nil, time.Now())
	if err != nil {
		readError(w, r, "finish direct passkey sign-in", err)
		return
	}
	if token == "" {
		writeInvalidPasskey(w)
		return
	}

	p.clearTOTPSignIn(w, r)
	http.SetCookie(w, p.browserCookie(token, int(browserSessionTTL/time.Second)))
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data": map[string]any{
			"user": account,
			"methods": []map[string]any{
				{"method": "mfa", "type": "webauthn", "id": keyID, "at": usedAt.Unix(), "passwordless": true},
			},
		},
		"meta": map[string]bool{"is_authenticated": true},
	})
}
