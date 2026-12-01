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
	passwordVersion [sha256.Size]byte
}

type browserSession struct {
	browserIdentity
	expires time.Time
}

type attemptWindow struct {
	count   int
	expires time.Time
}

type sessionRegistry struct {
	mu              sync.Mutex
	sessions        map[string]browserSession
	attempts        map[[sha256.Size]byte]attemptWindow
	passwordChanges map[int64]attemptWindow
	workers         chan struct{}
	global          attemptWindow
	sweepAt         time.Time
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
		sessions:        make(map[string]browserSession),
		attempts:        make(map[[sha256.Size]byte]attemptWindow),
		passwordChanges: make(map[int64]attemptWindow),
		workers:         make(chan struct{}, 3),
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
			delete(s.sessions, key)
		}
	}
	s.sweepAt = now.Add(time.Minute)
}

func (s *sessionRegistry) create(actor browserIdentity, identity [sha256.Size]byte, prior string, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.attempts, identity)
	delete(s.sessions, prior)
	if len(s.sessions) >= maxBrowserSessions {
		return ""
	}
	token := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	s.sessions[token] = browserSession{browserIdentity: actor, expires: now.Add(browserSessionTTL)}
	return token
}

func (s *sessionRegistry) get(token string, now time.Time) (browserSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[token]
	if ok && !now.Before(session.expires) {
		delete(s.sessions, token)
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
	delete(s.sessions, token)
	s.sessions[replacement] = session
	return replacement
}

func (s *sessionRegistry) remove(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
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
SELECT u.id, u.password, u.email IN ($1, $2) AS canonical
FROM matching_accounts m JOIN users_user u ON u.id = m.id
WHERE u.is_active AND NOT EXISTS (
	SELECT 1 FROM mfa_authenticator a WHERE a.user_id = u.id
)
ORDER BY (u.email = $1) DESC, canonical DESC, u.id
LIMIT $3`

type passwordLoginCandidate struct {
	ID        int64
	Password  string
	Canonical bool
}

func (s *glitchTipV7Store) signInAccount(ctx context.Context, email, password string) (browserIdentity, error) {
	rows, err := s.db.Query(ctx, passwordLoginCandidatesSQL, email, strings.ToLower(email), maxAliasLoginCandidates+1)
	if err != nil {
		return browserIdentity{}, err
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[passwordLoginCandidate])
	if err != nil {
		return browserIdentity{}, err
	}

	const dummyPassword = "pbkdf2_sha256$1200000$goodsentry-password-check$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	if len(candidates) == 0 {
		verifyReferencePassword(password, dummyPassword)
		return browserIdentity{}, pgx.ErrNoRows
	}
	passwordForms := []string{password}
	if normalized := trimAccountPassword(password); normalized != password && normalized != "" {
		passwordForms = append(passwordForms, normalized)
	}
	for _, form := range passwordForms {
		var matched browserIdentity
		for _, candidate := range candidates {
			if err := ctx.Err(); err != nil {
				return browserIdentity{}, err
			}
			if !candidate.Canonical && len(candidates) > maxAliasLoginCandidates {
				verifyReferencePassword(form, dummyPassword)
				break
			}
			if !verifyReferencePassword(form, candidate.Password) {
				continue
			}
			actor := browserIdentity{accountID: candidate.ID, passwordVersion: sha256.Sum256([]byte(candidate.Password))}
			if candidate.Canonical {
				return actor, nil
			}
			if matched.accountID != 0 {
				return browserIdentity{}, pgx.ErrNoRows
			}
			matched = actor
		}
		if matched.accountID != 0 {
			return matched, nil
		}
	}
	return browserIdentity{}, pgx.ErrNoRows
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
	SELECT u.id FROM users_user u
	WHERE u.id = $1 AND u.is_active AND sha256(convert_to(u.password, 'UTF8')) = $2
		AND NOT EXISTS (SELECT 1 FROM mfa_authenticator m WHERE m.user_id = u.id)
)`

func (s *glitchTipV7Store) browserAccountCurrent(ctx context.Context, identity browserIdentity) (bool, error) {
	var encoded string
	err := s.db.QueryRow(ctx, `
		SELECT u.password FROM users_user u WHERE u.id = $1 AND u.is_active AND NOT EXISTS (
			SELECT 1 FROM mfa_authenticator m WHERE m.user_id = u.id
		)`, identity.accountID).Scan(&encoded)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	version := sha256.Sum256([]byte(encoded))
	return subtle.ConstantTimeCompare(version[:], identity.passwordVersion[:]) == 1, nil
}

func (p *portal) showLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Sign-in requires HTTPS", http.StatusForbidden)
		return
	}
	render(w, "signin", struct {
		ResumeEmailConfirmation bool
		PasswordChanged         bool
	}{
		ResumeEmailConfirmation: p.sharedAccounts != nil && r.URL.Query().Get("continue") == "email-confirmation",
		PasswordChanged:         p.sharedAccounts != nil && r.URL.Query().Get("password") == "changed",
	})
}

func (p *portal) loginTransportAllowed(r *http.Request) bool {
	if !strings.EqualFold(r.Host, p.publicURL.Host) {
		return false
	}
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	ip := peer.Addr().Unmap()
	knownProxy := false
	for _, network := range p.loginTransport.ProxyCIDRs {
		if network.Contains(ip) {
			knownProxy = true
			break
		}
	}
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
		formLimit = 3*(maxBrowserPasswordBytes+254) + 64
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
	source, _, _ := net.SplitHostPort(r.RemoteAddr)
	identity := sha256.Sum256([]byte(source + "\x00" + strings.ToLower(user)))
	select {
	case p.sessions.workers <- struct{}{}:
		defer func() { <-p.sessions.workers }()
	default:
		http.Error(w, "Try signing in again shortly", http.StatusTooManyRequests)
		return
	}
	now := time.Now()
	if !p.sessions.allowLogin(identity, now) {
		http.Error(w, "Try signing in again shortly", http.StatusTooManyRequests)
		return
	}

	var actor browserIdentity
	if p.sharedAccounts != nil {
		var err error
		actor, err = p.sharedAccounts.signInAccount(r.Context(), user, password)
		if errors.Is(err, pgx.ErrNoRows) {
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

	token := p.sessions.create(actor, identity, sessionToken(r), time.Now())
	if token == "" {
		http.Error(w, "Try signing in again shortly", http.StatusTooManyRequests)
		return
	}
	http.SetCookie(w, p.browserCookie(token, int(browserSessionTTL/time.Second)))
	destination := "/"
	if p.sharedAccounts != nil && r.PostForm.Get("resume_email_confirmation") == "yes" {
		destination = accountProfileEmailConfirmationPath
	}
	http.Redirect(w, r, destination, http.StatusSeeOther)
}

func (p *portal) signOut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p.sessions.remove(sessionToken(r))
	http.SetCookie(w, p.browserCookie("", -1))
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (p *portal) browserCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: browserCookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: p.publicURL.Scheme == "https", SameSite: http.SameSiteLaxMode,
	}
}
