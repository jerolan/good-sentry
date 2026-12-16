package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

const (
	totpSignInPath  = "/login/totp"
	totpCookieName  = "goodsentry_totp"
	totpSignInTTL   = 15 * time.Minute
	totpPeriod      = 30 * time.Second
	totpMaxAttempts = 5
)

type totpChallenge struct {
	oidc           oidcLogin
	api            bool
	actor          browserIdentity
	loginIdentity  [sha256.Size]byte
	destination    string
	recovery       bool
	totp           bool
	webAuthn       bool
	keyCeremony    *webauthn.SessionData
	cancelRecovery context.CancelFunc
	expires        time.Time
}

func (s *sessionRegistry) openTOTP(prior string, pending totpChallenge, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)
	s.cancelTOTPLocked(prior)
	if len(s.totpChallenges) >= maxBrowserSessions {
		return ""
	}
	token := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	s.totpChallenges[token] = pending
	return token
}

func (s *sessionRegistry) getTOTP(token string, now time.Time) (totpChallenge, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, found := s.totpChallenges[token]
	return pending, found && now.Before(pending.expires)
}

func (s *sessionRegistry) allowTOTP(accountID int64, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)
	attempt := s.totpAttempts[accountID]
	if !now.Before(attempt.expires) {
		if attempt.expires.IsZero() && len(s.totpAttempts) >= maxLoginIdentities {
			return false
		}
		attempt = attemptWindow{expires: now.Add(loginAttemptWindow)}
	}
	if attempt.count >= totpMaxAttempts {
		return false
	}
	attempt.count++
	s.totpAttempts[accountID] = attempt
	return true
}

func (s *sessionRegistry) closeTOTP(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelTOTPLocked(token)
}

func (s *sessionRegistry) cancelTOTPLocked(token string) {
	pending := s.totpChallenges[token]
	delete(s.totpChallenges, token)
	if pending.cancelRecovery != nil {
		pending.cancelRecovery()
	}
}

func (s *sessionRegistry) finishTOTP(token, priorSession string, now time.Time) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, found := s.totpChallenges[token]
	if !found || pending.cancelRecovery != nil || !now.Before(pending.expires) {
		return "", false
	}
	delete(s.totpChallenges, token)
	replacement := s.createLoginLocked(pending.actor, pending.oidc, pending.loginIdentity, priorSession, now)
	if replacement != "" {
		delete(s.totpAttempts, pending.actor.accountID)
	}
	return replacement, true
}

func totpChallengeToken(r *http.Request) string {
	cookie, err := r.Cookie(totpCookieName)
	if err != nil || len(cookie.Value) != base64.RawURLEncoding.EncodedLen(32) {
		return ""
	}
	return cookie.Value
}

func (p *portal) totpCookie(value string, maxAge int) *http.Cookie {
	cookie := p.browserCookie(value, maxAge)
	cookie.Name = totpCookieName
	return cookie
}

func (p *portal) clearTOTPSignIn(w http.ResponseWriter, r *http.Request) {
	if token := totpChallengeToken(r); token != "" {
		p.sessions.closeTOTP(token)
		http.SetCookie(w, p.totpCookie("", -1))
	}
}

func (p *portal) beginTOTPSignIn(w http.ResponseWriter, r *http.Request, account browserAccountLogin, loginIdentity [sha256.Size]byte, destination string) {
	now := time.Now()
	pending := totpChallenge{
		api:   r.URL.Path == browserLoginPath || destination == oidcFinalizePath,
		actor: account.browserIdentity, oidc: account.oidc, loginIdentity: loginIdentity, destination: destination,
		recovery: account.Recovery, totp: account.TOTP, webAuthn: account.WebAuthn, expires: now.Add(totpSignInTTL),
	}
	token := p.sessions.openTOTP(totpChallengeToken(r), pending, now)
	if token == "" {
		if pending.api {
			writeAccountStatus(w, 429)
			return
		}
		http.Error(w, "Try signing in again shortly", http.StatusTooManyRequests)
		return
	}
	if prior := sessionToken(r); prior != "" {
		p.sessions.remove(prior)
		http.SetCookie(w, p.browserCookie("", -1))
	}
	http.SetCookie(w, p.totpCookie(token, int(totpSignInTTL/time.Second)))
	if destination == oidcFinalizePath {
		http.Redirect(w, r, destination, http.StatusFound)
		return
	}
	if pending.api {
		p.writeLoginFlows(w, r, pending)
		return
	}
	http.Redirect(w, r, totpSignInPath, http.StatusSeeOther)
}

func (p *portal) requireTOTPSignIn(w http.ResponseWriter, r *http.Request) (totpChallenge, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Sign-in requires HTTPS", http.StatusForbidden)
		return totpChallenge{}, false
	}
	pending, found := p.sessions.getTOTP(totpChallengeToken(r), time.Now())
	if !found {
		p.clearTOTPSignIn(w, r)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
	return pending, found
}

type factorPrompt struct {
	RecoveryAvailable bool
	TOTPAvailable     bool
	UsingRecovery     bool
	WebAuthn          bool
	Error             string
}

func (p *portal) showTOTPSignIn(w http.ResponseWriter, r *http.Request) {
	if pending, found := p.requireTOTPSignIn(w, r); found {
		method := r.URL.Query().Get("method")
		prompt := factorPrompt{
			RecoveryAvailable: pending.recovery,
			TOTPAvailable:     pending.totp,
			UsingRecovery:     pending.recovery && method == "recovery",
			WebAuthn:          pending.webAuthn,
		}
		if pending.webAuthn && !prompt.UsingRecovery && !(pending.totp && method == "totp") {
			showSecurityKeySignIn(w, prompt)
			return
		}
		render(w, "signin-totp", prompt)
	}
}

func (p *portal) submitTOTPSignIn(w http.ResponseWriter, r *http.Request) {
	pending, found := p.requireTOTPSignIn(w, r)
	if !found {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256)
	if r.ParseForm() != nil {
		http.Error(w, "Invalid sign-in form", http.StatusBadRequest)
		return
	}
	if r.PostForm.Get("cancel") == "yes" {
		p.clearTOTPSignIn(w, r)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	prompt := factorPrompt{
		RecoveryAvailable: pending.recovery,
		TOTPAvailable:     pending.totp,
		UsingRecovery:     pending.recovery && r.PostForm.Get("factor") == "recovery",
		WebAuthn:          pending.webAuthn,
	}
	if pending.webAuthn && !pending.totp && !prompt.UsingRecovery {
		http.Redirect(w, r, totpSignInPath, http.StatusSeeOther)
		return
	}
	if !p.sessions.allowTOTP(pending.actor.accountID, time.Now()) {
		prompt.Error = "Too many attempts. Try again shortly."
		renderStatus(w, http.StatusTooManyRequests, "signin-totp", prompt)
		return
	}
	code := strings.TrimSpace(r.PostForm.Get("code"))
	if prompt.UsingRecovery {
		p.submitRecoverySignIn(w, r, pending, prompt, code)
		return
	}
	_, err := p.sharedAccounts.authenticateTOTP(r.Context(), pending.actor, code)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		p.clearTOTPSignIn(w, r)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case errors.Is(err, errIncorrectTOTP):
		prompt.Error = "Verification code is incorrect or has expired."
		renderStatus(w, http.StatusBadRequest, "signin-totp", prompt)
		return
	case err != nil:
		readError(w, r, "verify TOTP", err)
		return
	}
	token, current := p.sessions.finishTOTP(totpChallengeToken(r), sessionToken(r), time.Now())
	http.SetCookie(w, p.totpCookie("", -1))
	if !current {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if token == "" {
		http.Error(w, "Try signing in again shortly", http.StatusTooManyRequests)
		return
	}
	p.redirectAfterFactor(w, r, token, pending.destination)
}

func (p *portal) redirectAfterFactor(w http.ResponseWriter, r *http.Request, token, destination string) {
	http.SetCookie(w, p.browserCookie(token, int(browserSessionTTL/time.Second)))
	http.Redirect(w, r, destination, http.StatusSeeOther)
}

var errIncorrectTOTP = errors.New("incorrect verification code")

func (s *postgresStore) authenticateTOTP(ctx context.Context, actor browserIdentity, code string) (int64, error) {
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return 0, errIncorrectTOTP
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var id int64
	var seed string
	err = tx.QueryRow(ctx, `
		SELECT m.id, m.data->>'secret'
		FROM users_user u JOIN mfa_authenticator m ON m.user_id = u.id AND m.type = 'totp'
		WHERE u.id = $1 AND u.is_active AND `+accountTOTPVersionSQL+` = $2
		FOR NO KEY UPDATE OF u, m`, actor.accountID, actor.passwordVersion[:]).Scan(&id, &seed)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	if !matchesTOTP(seed, code, now) {
		return 0, errIncorrectTOTP
	}

	// The stored replay record uses Django's version-1 cache key and a base64
	// protocol-5 pickle of "y" for a used code with a 30-second lifetime.
	const used = "gAWVBQAAAAAAAACMAXmULg=="
	key := ":1:allauth.mfa.totp.used?user=" + strconv.FormatInt(actor.accountID, 10) + "&code=" + code
	claim, err := tx.Exec(ctx, `
		INSERT INTO django_cache AS existing (cache_key, value, expires) VALUES ($1, $2, $3)
		ON CONFLICT (cache_key) DO UPDATE SET value = EXCLUDED.value, expires = EXCLUDED.expires
		WHERE existing.expires <= $4 OR existing.value IS DISTINCT FROM EXCLUDED.value`,
		key, used, now.Add(totpPeriod).Truncate(time.Second), now)
	if err != nil {
		return 0, err
	}
	if claim.RowsAffected() == 0 {
		return 0, errIncorrectTOTP
	}
	if _, err = tx.Exec(ctx, ` UPDATE mfa_authenticator SET last_used_at = $2 WHERE id = $1 `, id, now); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

func matchesTOTP(seed, code string, now time.Time) bool {
	if len(seed) > 128 {
		return false
	}
	key, err := base32.StdEncoding.DecodeString(strings.ToUpper(seed))
	if err != nil || len(key) == 0 {
		return false
	}
	counter := now.Unix() / int64(totpPeriod/time.Second)
	for _, step := range []int64{-1, 0, 1} {
		var input [8]byte
		binary.BigEndian.PutUint64(input[:], uint64(counter+step))
		mac := hmac.New(sha1.New, key)
		mac.Write(input[:])
		sum := mac.Sum(nil)
		offset := sum[len(sum)-1] & 15
		value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
		if subtle.ConstantTimeCompare([]byte(fmt.Sprintf("%06d", value%1000000)), []byte(code)) == 1 {
			return true
		}
	}
	return false
}
