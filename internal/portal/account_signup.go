package portal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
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
RETURNING user_id`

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
	prior := sessionToken(r)
	now := time.Now()
	session, _ := p.sessions.get(prior, now)
	if session.accountID > 0 {
		current, err := p.sharedAccounts.browserAccountCurrent(r.Context(), session.browserIdentity)
		if err != nil {
			readError(w, r, "validate account session before registration", err)
			return
		}
		if current {
			writeSignupStatus(w, http.StatusConflict)
			return
		}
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

	source, _, _ := net.SplitHostPort(r.RemoteAddr)
	attempt := sha256.Sum256([]byte("signup\x00" + source + "\x00" + email))
	select {
	case p.sessions.workers <- struct{}{}:
		defer func() { <-p.sessions.workers }()
	default:
		writeSignupStatus(w, http.StatusTooManyRequests)
		return
	}
	if !p.sessions.allowLogin(attempt, now) || !p.sessions.reserveSignupSession(now) {
		writeSignupStatus(w, http.StatusTooManyRequests)
		return
	}

	actor, err := p.sharedAccounts.createPasswordAccount(r.Context(), email, password)
	registeredAt := time.Now()
	token := p.sessions.finishSignupSession(actor, attempt, prior, registeredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountFieldErrors(w, accountFieldError{"email_taken", "An account already exists with this email address.", "email"})
		return
	}
	if err != nil {
		readError(w, r, "register password account", err)
		return
	}

	p.clearTOTPSignIn(w, r)
	p.clearPasskeySignIn(w, r)
	http.SetCookie(w, p.browserCookie(token, int(browserSessionTTL/time.Second)))
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data": map[string]any{
			"user": map[string]any{
				"id": actor.accountID, "display": email, "email": email, "has_usable_password": true,
			},
			"methods": []map[string]any{{"method": "signup", "at": registeredAt.Unix()}},
		},
		"meta": map[string]bool{"is_authenticated": true},
	})
}

func readAccountSignup(w http.ResponseWriter, r *http.Request) (string, string, []accountFieldError, error) {
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	email, invalidEmail := readAccountFormField(fields["email"])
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

	password, invalidPassword := readAccountFormField(fields["password"])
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

func (s *glitchTipV7Store) createPasswordAccount(ctx context.Context, email, password string) (browserIdentity, error) {
	hash, err := encodeAccountPassword(password)
	if err != nil {
		return browserIdentity{}, err
	}
	var id int64
	if err := s.db.QueryRow(ctx, createPasswordAccountSQL, email, hash).Scan(&id); err != nil {
		return browserIdentity{}, err
	}
	return browserIdentity{accountID: id, passwordVersion: sha256.Sum256([]byte(hash))}, nil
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
