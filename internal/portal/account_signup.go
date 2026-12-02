package portal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

const accountSignupPath = "/_allauth/browser/v1/auth/signup"

const createPasswordAccountSQL = `
WITH created AS (
	INSERT INTO users_user (email, password, name, created, last_login, subscribe_by_default, options,
		is_superuser, is_staff, is_active)
	SELECT $1::varchar, $2, '', statement_timestamp(), statement_timestamp(), true, '{}'::jsonb,
		false, false, true
	WHERE NOT EXISTS (
		SELECT FROM account_emailaddress WHERE verified AND email COLLATE case_insensitive = $1
	)
	ON CONFLICT (email) DO NOTHING
	RETURNING id
)
INSERT INTO account_emailaddress (user_id, email, "primary", verified)
SELECT id, $1, true, false FROM created
RETURNING user_id, id`

type passwordSignup struct {
	accountID int64
	addressID int64
	token     string
	at        time.Time
}

var errSignupCapacity = errors.New("signup limit reached")

func (p *portal) signupAccount(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Registration requires HTTPS")
		return
	}
	if !p.allowSignup {
		writeSignupStatus(w, http.StatusForbidden)
		return
	}
	active, err := p.hasActiveSignupSession(r)
	if err != nil {
		readError(w, r, "validate account session before registration", err)
		return
	}
	if active {
		writeSignupStatus(w, http.StatusConflict)
		return
	}

	email, password, issues, err := readAccountSignup(w, r)
	if err != nil {
		readError(w, r, "load account password policy", err)
		return
	}
	if len(issues) > 0 {
		writeAccountFieldErrors(w, issues...)
		return
	}

	registration, err := p.registerPasswordAccount(r, email, password)
	switch {
	case errors.Is(err, errSignupCapacity):
		writeSignupStatus(w, http.StatusTooManyRequests)
		return
	case errors.Is(err, pgx.ErrNoRows):
		writeAccountFieldErrors(w, accountFieldError{"email_taken", "An account already exists with this email address.", "email"})
		return
	case err != nil:
		readError(w, r, "register password account", err)
		return
	}

	p.completePasswordSignup(w, r, registration, email)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data": map[string]any{
			"user": map[string]any{
				"id": registration.accountID, "display": email, "email": email, "has_usable_password": true,
			},
			"methods": []map[string]any{{"method": "signup", "at": registration.at.Unix()}},
		},
		"meta": map[string]bool{"is_authenticated": true},
	})
}

func (p *portal) hasActiveSignupSession(r *http.Request) (bool, error) {
	session, _ := p.sessions.get(sessionToken(r), time.Now())
	if session.accountID <= 0 {
		return false, nil
	}
	return p.sharedAccounts.browserAccountCurrent(r.Context(), session.browserIdentity)
}

func (p *portal) completePasswordSignup(w http.ResponseWriter, r *http.Request, registration passwordSignup, email string) {
	if err := p.deliverEmailConfirmation(r.Context(), registration.addressID, email); err != nil {
		slog.WarnContext(r.Context(), "signup confirmation delivery failed")
	}

	p.clearTOTPSignIn(w, r)
	p.clearPasskeySignIn(w, r)
	http.SetCookie(w, p.browserCookie(registration.token, int(browserSessionTTL/time.Second)))
}

func (p *portal) registerPasswordAccount(r *http.Request, email, password string) (passwordSignup, error) {
	source, _, _ := net.SplitHostPort(r.RemoteAddr)
	attempt := sha256.Sum256([]byte("signup\x00" + source + "\x00" + email))
	select {
	case p.sessions.workers <- struct{}{}:
		defer func() { <-p.sessions.workers }()
	default:
		return passwordSignup{}, errSignupCapacity
	}
	now := time.Now()
	if !p.sessions.allowLogin(attempt, now) || !p.sessions.reserveSignupSession(now) {
		return passwordSignup{}, errSignupCapacity
	}

	actor, addressID, err := p.sharedAccounts.createPasswordAccount(r.Context(), email, password)
	registeredAt := time.Now()
	token := p.sessions.finishSignupSession(actor, attempt, sessionToken(r), registeredAt)
	return passwordSignup{accountID: actor.accountID, addressID: addressID, token: token, at: registeredAt}, err
}

func readAccountSignup(w http.ResponseWriter, r *http.Request) (string, string, []accountFieldError, error) {
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	email, invalidEmail := readAccountFormField(fields["email"])
	password, invalidPassword := readAccountFormField(fields["password"])
	return validateAccountSignup(email, password, invalidEmail, invalidPassword)
}

func validateAccountSignup(email, password string, invalidEmail, invalidPassword bool) (string, string, []accountFieldError, error) {
	email = cases.Lower(language.Und).String(strings.TrimSpace(email))
	var issues []accountFieldError
	switch {
	case !invalidEmail && email == "":
		issues = append(issues, accountFieldError{"required", "This field is required.", "email"})
	case strings.ContainsRune(email, 0):
		issues = append(issues, accountFieldError{"null_characters_not_allowed", "Null characters are not allowed.", "email"})
	default:
		normalized, valid := normalizeAccountEmail(email)
		if invalidEmail || !valid || strings.ContainsAny(email, "<>") {
			email = ""
			issues = append(issues, accountFieldError{"invalid", "Enter a valid email address.", "email"})
		} else {
			email = normalized
		}
	}

	password = trimAccountPassword(password)
	switch {
	case invalidPassword:
		issues = append(issues, accountFieldError{"invalid", "Enter a valid password.", "password"})
	case password == "":
		issues = append(issues, accountFieldError{"required", "This field is required.", "password"})
	case strings.ContainsRune(password, 0):
		issues = append(issues, accountFieldError{"null_characters_not_allowed", "Null characters are not allowed.", "password"})
	case len(password) > maxBrowserPasswordBytes:
		issues = append(issues, accountFieldError{"max_length", "This password must be at most 4096 bytes.", "password"})
	default:
		common, err := commonAccountPasswords()
		if err != nil {
			return "", "", nil, err
		}
		issues = appendPasswordPolicyErrors(issues, password, email, "password", common)
	}
	return email, password, issues, nil
}

func (s *glitchTipV7Store) createPasswordAccount(ctx context.Context, email, password string) (browserIdentity, int64, error) {
	hash, err := encodeAccountPassword(password)
	if err != nil {
		return browserIdentity{}, 0, err
	}
	var id, addressID int64
	if err := s.db.QueryRow(ctx, createPasswordAccountSQL, email, hash).Scan(&id, &addressID); err != nil {
		return browserIdentity{}, 0, err
	}
	actor := browserIdentity{accountID: id, passwordVersion: sha256.Sum256([]byte(hash))}
	return actor, addressID, nil
}

func (s *sessionRegistry) reserveSignupSession(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)
	if len(s.sessions)+s.reservedSessions >= maxBrowserSessions {
		return false
	}
	s.reservedSessions++
	return true
}

func (s *sessionRegistry) finishSignupSession(actor browserIdentity, identity [sha256.Size]byte, prior string, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reservedSessions--
	if actor.accountID == 0 {
		return ""
	}
	return s.createLocked(actor, identity, prior, now)
}

func writeSignupStatus(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]int{"status": status})
}
