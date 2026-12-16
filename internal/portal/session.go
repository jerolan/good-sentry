package portal

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	browserCookieName       = "goodsentry_session"
	browserSessionTTL       = 8 * time.Hour
	loginAttemptWindow      = 5 * time.Minute
	maxLoginAttempts        = 8
	maxGlobalLoginAttempts  = 180
	maxLoginIdentities      = 4096
	maxBrowserSessions      = 512
	maxAliasLoginCandidates = 16
)

// LoginTransport defines which frontends may terminate HTTPS for the portal.
type LoginTransport struct {
	ProxyCIDRs  []netip.Prefix
	RailwayEdge bool
}

type browserIdentity struct {
	accountID       int64
	passwordVersion [sha256.Size]byte // Also binds the enrolled TOTP factor when present.
}

// Retain only the public identity used at sign-in, independent of account changes.
type oidcLogin struct {
	provider, subject string
	at                time.Time
}

type browserSession struct {
	oidc       oidcLogin
	passwordAt time.Time
	factorID   int64
	factorType string
	browserIdentity
	expires time.Time
}

type attemptWindow struct {
	count   int
	expires time.Time
}

type sessionRegistry struct {
	oidcAttempts     map[string]oidcAttempt
	mu               sync.Mutex
	sessions         map[string]browserSession
	reservedSessions int
	attempts         map[[sha256.Size]byte]attemptWindow
	passwordChanges  map[int64]attemptWindow
	totpChallenges   map[string]totpChallenge
	totpPreviews     map[string]string
	keyRegistrations map[string]*keyRegistration
	passkeySignIns   map[string]*passkeySignIn
	totpChanges      map[int64]chan struct{}
	totpAttempts     map[int64]attemptWindow
	workers          chan struct{}
	global           attemptWindow
	sweepAt          time.Time
}

type browserSessionKey struct{}

func currentBrowserSession(ctx context.Context) (browserSession, bool) {
	session, ok := ctx.Value(browserSessionKey{}).(browserSession)
	return session, ok
}

func currentAccountID(ctx context.Context) int64 {
	session, _ := currentBrowserSession(ctx)
	return session.accountID
}

func newSessionRegistry() *sessionRegistry {
	return &sessionRegistry{
		oidcAttempts:     make(map[string]oidcAttempt),
		sessions:         make(map[string]browserSession),
		attempts:         make(map[[sha256.Size]byte]attemptWindow),
		passwordChanges:  make(map[int64]attemptWindow),
		totpChallenges:   make(map[string]totpChallenge),
		totpPreviews:     make(map[string]string),
		keyRegistrations: make(map[string]*keyRegistration),
		passkeySignIns:   make(map[string]*passkeySignIn),
		totpChanges:      make(map[int64]chan struct{}),
		totpAttempts:     make(map[int64]attemptWindow),
		workers:          make(chan struct{}, 3),
	}
}

func (s *sessionRegistry) allowLogin(identity [sha256.Size]byte, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sweepExpired(now)
	if !now.Before(s.global.expires) {
		s.global = attemptWindow{expires: now.Add(time.Minute)}
	}
	if s.global.count >= maxGlobalLoginAttempts {
		return false
	}
	attempt, exists := s.attempts[identity]
	if !exists && len(s.attempts) >= maxLoginIdentities {
		return false
	}
	if !now.Before(attempt.expires) {
		attempt = attemptWindow{expires: now.Add(loginAttemptWindow)}
	}
	if attempt.count >= maxLoginAttempts {
		return false
	}
	attempt.count++
	s.attempts[identity] = attempt
	s.global.count++
	return true
}

func (s *sessionRegistry) allowPasswordChange(accountID int64, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)

	const maxAttempts = 5
	attempt := s.passwordChanges[accountID]
	if !now.Before(attempt.expires) {
		attempt = attemptWindow{expires: now.Add(time.Minute)}
	}
	if attempt.count >= maxAttempts {
		return false
	}
	attempt.count++
	s.passwordChanges[accountID] = attempt
	return true
}

func (s *sessionRegistry) sweepExpired(now time.Time) {
	if now.Before(s.sweepAt) {
		return
	}
	for key, attempt := range s.attempts {
		if !now.Before(attempt.expires) {
			delete(s.attempts, key)
		}
	}
	for accountID, attempt := range s.passwordChanges {
		if !now.Before(attempt.expires) {
			delete(s.passwordChanges, accountID)
		}
	}
	for key, session := range s.sessions {
		if !now.Before(session.expires) {
			s.removeSessionLocked(key)
		}
	}
	for token, pending := range s.oidcAttempts {
		if !now.Before(pending.expires) {
			delete(s.oidcAttempts, token)
		}
	}
	for token, pending := range s.passkeySignIns {
		if !now.Before(pending.ceremony.Expires) {
			s.cancelPasskeySignInLocked(token)
		}
	}
	for token, challenge := range s.totpChallenges {
		if !now.Before(challenge.expires) {
			s.cancelTOTPLocked(token)
		}
	}
	for accountID, attempt := range s.totpAttempts {
		if !now.Before(attempt.expires) {
			delete(s.totpAttempts, accountID)
		}
	}
	s.sweepAt = now.Add(time.Minute)
}

func (s *sessionRegistry) create(actor browserIdentity, identity [sha256.Size]byte, prior string, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createLocked(actor, identity, prior, now)
}

func (s *sessionRegistry) createBrowserLogin(actor browserAccountLogin, identity [sha256.Size]byte, prior string, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createLoginLocked(actor.browserIdentity, actor.oidc, identity, prior, now)
}

// Record the authentication event before giving the new cookie to the browser.
// A later change to the enrolled authenticators must not rewrite its history.
func (s *sessionRegistry) recordLoginFactor(token string, pending totpChallenge, kind string, id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if session, ok := s.sessions[token]; ok {
		if pending.oidc.at.IsZero() {
			session.passwordAt = pending.expires.Add(-totpSignInTTL)
		}
		session.factorID = id
		session.factorType = kind
		s.sessions[token] = session
	}
}

func (s *sessionRegistry) createPasswordSession(actor browserIdentity, identity [sha256.Size]byte, prior string, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	token := s.createLocked(actor, identity, prior, now)
	if token != "" {
		session := s.sessions[token]
		session.passwordAt = now
		s.sessions[token] = session
	}
	return token
}
func (s *sessionRegistry) createLocked(actor browserIdentity, identity [sha256.Size]byte, prior string, now time.Time) string {
	return s.createLoginLocked(actor, oidcLogin{}, identity, prior, now)
}

func (s *sessionRegistry) createLoginLocked(actor browserIdentity, oidc oidcLogin, identity [sha256.Size]byte, prior string, now time.Time) string {
	delete(s.attempts, identity)
	s.removeSessionLocked(prior)
	if len(s.sessions)+s.reservedSessions >= maxBrowserSessions {
		return ""
	}
	token := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	s.sessions[token] = browserSession{browserIdentity: actor, oidc: oidc, expires: now.Add(browserSessionTTL)}
	return token
}

func (s *sessionRegistry) get(token string, now time.Time) (browserSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[token]
	if ok && !now.Before(session.expires) {
		s.removeSessionLocked(token)
		return browserSession{}, false
	}
	return session, ok
}

func (s *sessionRegistry) rotatePassword(token string, previous browserIdentity, version [sha256.Size]byte, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, found := s.sessions[token]
	if !found || session.browserIdentity != previous || !now.Before(session.expires) {
		return ""
	}
	replacement := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	session.passwordVersion = version
	s.removeSessionLocked(token)
	s.sessions[replacement] = session
	return replacement
}

func (s *sessionRegistry) remove(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeSessionLocked(token)
}

func (s *sessionRegistry) removeSessionLocked(token string) {
	delete(s.sessions, token)
	delete(s.totpPreviews, token)
	s.clearKeyRegistrationLocked(token)
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(browserCookieName)
	if err != nil || len(cookie.Value) != base64.RawURLEncoding.EncodedLen(32) {
		return ""
	}
	return cookie.Value
}

func (p *portal) operatorCredentials(user, password string) bool {
	userHash := sha256.Sum256([]byte(user))
	passwordHash := sha256.Sum256([]byte(password))
	return (subtle.ConstantTimeCompare(userHash[:], p.operator[:]) &
		subtle.ConstantTimeCompare(passwordHash[:], p.password[:])) == 1
}

const accountTOTPJoinSQL = `
	LEFT JOIN mfa_authenticator m ON m.user_id = u.id AND m.type = 'totp'`

const accountTOTPVersionSQL = `sha256(convert_to(u.password || ':' || m.id::text || ':' || (m.data->>'secret'), 'UTF8'))`

const accountWithoutMFASQL = "NOT EXISTS (SELECT 1 FROM mfa_authenticator a WHERE a.user_id = u.id)"

// An account can save backup codes before enrolling its first primary factor.
const accountWithoutPrimaryFactorSQL = "NOT EXISTS (SELECT 1 FROM mfa_authenticator a WHERE a.user_id = u.id AND a.type <> 'recovery_codes')"

const accountWebAuthnKeysSQL = `(SELECT string_agg(key.id::text, ',' ORDER BY key.id)
	FROM mfa_authenticator key WHERE key.user_id = u.id AND key.type = 'webauthn')`

const accountPasswordSessionVersionSQL = `sha256(convert_to(u.password, 'UTF8'))`

const accountWebAuthnSessionVersionSQL = `sha256(convert_to(u.password || ':webauthn:' || ` + accountWebAuthnKeysSQL + `, 'UTF8'))`

const accountSessionVersionSQL = `CASE
	WHEN m.id IS NOT NULL THEN ` + accountTOTPVersionSQL + `
	WHEN ` + accountWithoutPrimaryFactorSQL + `
	THEN ` + accountPasswordSessionVersionSQL + `
	WHEN NOT EXISTS (SELECT 1 FROM mfa_authenticator a WHERE a.user_id = u.id AND a.type NOT IN ('webauthn', 'recovery_codes'))
	THEN ` + accountWebAuthnSessionVersionSQL + `
END `

const passwordLoginCandidatesSQL = `
WITH registered AS (
	SELECT user_id, verified FROM account_emailaddress WHERE email = $2
),
matching_accounts AS (
	SELECT id FROM users_user WHERE email IN ($1, $2)
	UNION
	SELECT user_id FROM registered
	WHERE verified OR NOT EXISTS (SELECT 1 FROM registered WHERE verified)
)
SELECT u.id, u.password, u.email IN ($1, $2) AS canonical, m.id IS NOT NULL,
	EXISTS (SELECT 1 FROM mfa_authenticator r WHERE r.user_id = u.id AND r.type = 'recovery_codes'),
	EXISTS (SELECT 1 FROM mfa_authenticator k WHERE k.user_id = u.id AND k.type = 'webauthn'),
	` + accountSessionVersionSQL + `
FROM matching_accounts matched JOIN users_user u ON u.id = matched.id ` + accountTOTPJoinSQL + `
WHERE u.is_active AND (` + accountSessionVersionSQL + `) IS NOT NULL
ORDER BY (u.email = $1) DESC, canonical DESC, u.id
LIMIT $3`

type passwordLoginCandidate struct {
	ID        int64
	Password  string
	Canonical bool
	TOTP      bool
	Recovery  bool
	WebAuthn  bool
	Version   []byte
}

type browserAccountLogin struct {
	oidc oidcLogin
	browserIdentity
	TOTP     bool
	Recovery bool
	WebAuthn bool
}

func (s *postgresStore) signInAccount(ctx context.Context, email, password string) (browserAccountLogin, error) {
	rows, err := s.db.Query(ctx, passwordLoginCandidatesSQL, email, strings.ToLower(email), maxAliasLoginCandidates+1)
	if err != nil {
		return browserAccountLogin{}, err
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[passwordLoginCandidate])
	if err != nil {
		return browserAccountLogin{}, err
	}

	const dummyPassword = "pbkdf2_sha256$1200000$goodsentry-password-check$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	if len(candidates) == 0 {
		verifyReferencePassword(password, dummyPassword)
		return browserAccountLogin{}, pgx.ErrNoRows
	}
	passwordForms := []string{password}
	if normalized := trimAccountPassword(password); normalized != password && normalized != "" {
		passwordForms = append(passwordForms, normalized)
	}
	for _, form := range passwordForms {
		var matched browserAccountLogin
		for _, candidate := range candidates {
			if err := ctx.Err(); err != nil {
				return browserAccountLogin{}, err
			}
			if !candidate.Canonical && len(candidates) > maxAliasLoginCandidates {
				verifyReferencePassword(form, dummyPassword)
				break
			}
			if !verifyReferencePassword(form, candidate.Password) {
				continue
			}
			actor := browserAccountLogin{
				browserIdentity: browserIdentity{accountID: candidate.ID, passwordVersion: [sha256.Size]byte(candidate.Version)},
				TOTP:            candidate.TOTP,
				Recovery:        candidate.Recovery,
				WebAuthn:        candidate.WebAuthn,
			}
			if candidate.Canonical {
				return actor, nil
			}
			if matched.accountID != 0 {
				return browserAccountLogin{}, pgx.ErrNoRows
			}
			matched = actor
		}
		if matched.accountID != 0 {
			return matched, nil
		}
	}
	return browserAccountLogin{}, pgx.ErrNoRows
}

func verifyReferencePassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" || parts[2] == "" || len(parts[2]) > 128 {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 || iterations > 3_000_000 {
		return false
	}
	expected, err := base64.StdEncoding.Strict().DecodeString(parts[3])
	if err != nil || len(expected) != sha256.Size {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, []byte(parts[2]), iterations, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(actual, expected) == 1
}

const sharedAccountSessionSQL = `
WITH current_account AS (
	SELECT u.id FROM users_user u ` + accountTOTPJoinSQL + `
	WHERE u.id = $1 AND u.is_active AND (` + accountSessionVersionSQL + `) = $2
)`

func (s *postgresStore) browserAccountCurrent(ctx context.Context, identity browserIdentity) (bool, error) {
	var active bool
	err := s.db.QueryRow(ctx, sharedAccountSessionSQL+` SELECT EXISTS (SELECT 1 FROM current_account)`,
		identity.accountID, identity.passwordVersion[:]).Scan(&active)
	return active, err
}

func (p *portal) showLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Sign-in requires HTTPS", http.StatusForbidden)
		return
	}
	var options []loginOption
	if slug := r.PathValue("loginOrg"); p.sharedAccounts != nil {
		var err error
		options, err = p.organizationLoginOptions(r.Context(), slug)
		if err != nil {
			readError(w, r, "load login options", err)
			return
		}
	}
	var invitationID int64
	if p.sharedAccounts != nil && r.URL.Query().Get("continue") == organizationInviteContinuation {
		invitationID = positiveID(r.URL.Query().Get("invitation"))
	}
	render(w, "signin", struct {
		LoginOrg                   string
		Options                    []loginOption
		ResumeEmailConfirmation    bool
		ResumeOrganizationCreation bool
		SignupEnabled              bool
		PasswordRecoveryEnabled    bool
		OrganizationInvitation     int64
		PasswordChanged            bool
		BackupCodeUsed             bool
	}{
		LoginOrg:                   r.PathValue("loginOrg"),
		Options:                    options,
		ResumeEmailConfirmation:    p.sharedAccounts != nil && r.URL.Query().Get("continue") == "email-confirmation",
		ResumeOrganizationCreation: p.sharedAccounts != nil && r.URL.Query().Get("continue") == organizationCreateContinuation,
		SignupEnabled:              p.sharedAccounts != nil && p.allowSignup,
		PasswordRecoveryEnabled:    p.sharedAccounts != nil,
		OrganizationInvitation:     invitationID,
		PasswordChanged:            p.sharedAccounts != nil && r.URL.Query().Get("password") == "changed",
		BackupCodeUsed:             p.sharedAccounts != nil && r.URL.Query().Get("backup") == "used",
	})
}

func (p *portal) loginTransportAllowed(r *http.Request) bool {
	if !strings.EqualFold(r.Host, p.publicURL.Host) {
		return false
	}
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	ip := peer.Addr().Unmap()
	knownProxy := p.loginTransport.trustsProxy(ip)
	if p.publicURL.Scheme == "https" {
		railwayEdge := p.loginTransport.RailwayEdge && r.Header.Get("X-Railway-Edge") != ""
		return r.TLS != nil || ((knownProxy || railwayEdge) && r.Header.Get("X-Forwarded-Proto") == "https")
	}
	host := p.publicURL.Hostname()
	address, _ := netip.ParseAddr(host)
	return (host == "localhost" || address.IsLoopback()) && (ip.IsLoopback() || knownProxy)
}

func (p *portal) signIn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Sign-in requires HTTPS", http.StatusForbidden)
		return
	}
	formLimit := int64(8192)
	if p.sharedAccounts != nil {
		formLimit = 3*(maxBrowserPasswordBytes+254) + 128
	}
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	if r.ParseForm() != nil {
		http.Error(w, "Invalid sign-in form", http.StatusBadRequest)
		return
	}
	user := r.PostForm.Get("identity")
	if p.sharedAccounts != nil {
		user = strings.TrimSpace(user)
	}
	password := r.PostForm.Get("password")
	if user == "" || len(user) > 254 || strings.ContainsRune(user, 0) || password == "" || len(password) > maxBrowserPasswordBytes {
		http.Error(w, "Invalid sign-in credentials", http.StatusUnauthorized)
		return
	}
	p.signInPassword(w, r, user, password, false)
}

func (p *portal) signInPassword(w http.ResponseWriter, r *http.Request, user, password string, api bool) {
	limited := func() {
		if api {
			writeAccountStatus(w, http.StatusTooManyRequests)
			return
		}
		http.Error(w, "Try signing in again shortly", http.StatusTooManyRequests)
	}
	source, _, _ := net.SplitHostPort(r.RemoteAddr)
	identity := sha256.Sum256([]byte(source + "\x00" + strings.ToLower(user)))
	select {
	case p.sessions.workers <- struct{}{}:
		defer func() { <-p.sessions.workers }()
	default:
		limited()
		return
	}
	now := time.Now()
	if !p.sessions.allowLogin(identity, now) {
		limited()
		return
	}

	destination := "/"
	if p.sharedAccounts != nil && r.PostForm.Get("resume_email_confirmation") == "yes" {
		destination = accountProfileEmailConfirmationPath
	} else if p.sharedAccounts != nil && r.PostForm.Get("continue") == organizationCreateContinuation {
		destination = organizationCreatePortalPath
	} else if p.sharedAccounts != nil && r.PostForm.Get("continue") == organizationInviteContinuation {
		if id := positiveID(r.PostForm.Get("invitation")); id > 0 {
			destination = organizationInviteResumeURL(id)
		}
	}
	var actor browserAccountLogin
	if p.sharedAccounts != nil {
		var err error
		actor, err = p.sharedAccounts.signInAccount(r.Context(), user, password)
		if errors.Is(err, pgx.ErrNoRows) {
			if api {
				writeAccountFieldErrors(w, accountFieldError{"email_password_mismatch", "The email address and/or password you specified are not correct.", "password"})
				return
			}
			http.Error(w, "Invalid sign-in credentials", http.StatusUnauthorized)
			return
		}
		if err != nil {
			readError(w, r, "sign in", err)
			return
		}
	} else if !p.operatorCredentials(user, password) {
		http.Error(w, "Invalid sign-in credentials", http.StatusUnauthorized)
		return
	}

	if api {
		p.clearOIDC(w, r)
		if actor.TOTP || actor.WebAuthn {
			p.beginTOTPSignIn(w, r, actor, identity, "/")
			return
		}
		token := p.sessions.createPasswordSession(actor.browserIdentity, identity, sessionToken(r), time.Now())
		if token == "" {
			limited()
			return
		}
		p.clearTOTPSignIn(w, r)
		p.sendBrowserSession(w, r, token)
		return
	}
	p.completeBrowserSignIn(w, r, actor, identity, destination)
}

func (p *portal) completeBrowserSignIn(w http.ResponseWriter, r *http.Request, actor browserAccountLogin, identity [sha256.Size]byte, destination string) {
	if r.URL.Path == "/login" {
		p.clearOIDC(w, r)
	}
	if actor.TOTP || actor.WebAuthn {
		p.beginTOTPSignIn(w, r, actor, identity, destination)
		return
	}
	token := p.sessions.createBrowserLogin(actor, identity, sessionToken(r), time.Now())
	if token == "" {
		http.Error(w, "Try signing in again shortly", http.StatusTooManyRequests)
		return
	}
	http.SetCookie(w, p.browserCookie(token, int(browserSessionTTL/time.Second)))
	p.clearTOTPSignIn(w, r)
	status := http.StatusSeeOther
	if destination == oidcFinalizePath {
		status = http.StatusFound
	}
	http.Redirect(w, r, destination, status)
}

func (p *portal) signOut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p.clearBrowserSession(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
func (p *portal) clearBrowserSession(w http.ResponseWriter, r *http.Request) {
	p.sessions.remove(sessionToken(r))
	p.clearOIDC(w, r)
	p.clearTOTPSignIn(w, r)
	p.clearPasskeySignIn(w, r)
	http.SetCookie(w, p.browserCookie("", -1))
}

func (p *portal) browserCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: browserCookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: p.publicURL.Scheme == "https", SameSite: http.SameSiteLaxMode,
	}
}
