package portal

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const accountPasswordChangePath = "/_allauth/browser/v1/account/password/change"
const accountPasswordIterations = 1_500_000
const maxBrowserPasswordBytes = 4096

const accountPasswordForChangeSQL = sharedAccountSessionSQL + `
SELECT u.email, u.password FROM current_account a JOIN users_user u ON u.id = a.id`

const changeAccountPasswordSQL = `
UPDATE users_user u SET password = $3
WHERE u.id = $1 AND u.password = $2 AND u.is_active
	AND NOT EXISTS (SELECT 1 FROM mfa_authenticator m WHERE m.user_id = u.id)
RETURNING ` + accountAuthenticationUserSQL

func (p *portal) changeAccountPasswordAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Password change requires HTTPS")
		return
	}
	now := time.Now()
	token := sessionToken(r)
	session, _ := p.sessions.get(token, now)
	if session.accountID <= 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	var email, previousHash string
	err := p.db.QueryRow(r.Context(), accountPasswordForChangeSQL, session.accountID,
		session.passwordVersion[:]).Scan(&email, &previousHash)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		writePasswordChangeFailure(w, r)
		return
	}
	select {
	case p.sessions.workers <- struct{}{}:
		defer func() { <-p.sessions.workers }()
	default:
		writePasswordChangeLimit(w)
		return
	}
	if !p.sessions.allowPasswordChange(session.accountID, now) {
		writePasswordChangeLimit(w)
		return
	}

	fields := readGlitchTipAPIFields(w, r, 16<<10)
	policy, err := commonAccountPasswords()
	if err != nil {
		writePasswordChangeFailure(w, r)
		return
	}
	replacement, issues := validatePasswordChange(fields, email, previousHash, policy)
	if len(issues) > 0 {
		writeAccountFieldErrors(w, issues...)
		return
	}
	nextHash, err := encodeAccountPassword(replacement)
	if err != nil {
		writePasswordChangeFailure(w, r)
		return
	}
	active, ok := p.sessions.get(token, time.Now())
	if !ok || active.browserIdentity != session.browserIdentity {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	var user json.RawMessage
	err = p.db.QueryRow(r.Context(), changeAccountPasswordSQL, session.accountID,
		previousHash, nextHash).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		writePasswordChangeFailure(w, r)
		return
	}
	now = time.Now()
	rotated := p.sessions.rotatePassword(token, session.browserIdentity, sha256.Sum256([]byte(nextHash)), now)
	if rotated == "" {
		// The password was committed, and the initiating session ended concurrently.
		writeAccountUnauthenticated(w, http.StatusOK)
		return
	}
	http.SetCookie(w, p.browserCookie(rotated, max(1, int(session.expires.Sub(now).Seconds()))))
	writeAccountAuthentication(w, user, session)
}

func validatePasswordChange(fields map[string]json.RawMessage, email, previousHash string, common map[string]struct{}) (string, []accountFieldError) {
	var issues []accountFieldError
	current, currentInvalid := readPasswordChangeField(fields["current_password"])
	switch {
	case current == "" && !currentInvalid:
		issues = append(issues, accountFieldError{"required", "This field is required.", "current_password"})
	case strings.ContainsRune(current, 0):
		issues = append(issues, accountFieldError{"null_characters_not_allowed", "Null characters are not allowed.", "current_password"})
	case currentInvalid || len(current) > maxBrowserPasswordBytes || strings.HasPrefix(previousHash, "!") ||
		!verifyReferencePassword(current, previousHash):
		issues = append(issues, accountFieldError{"enter_current_password", "Please type your current password.", "current_password"})
	}
	replacement, invalid := readPasswordChangeField(fields["new_password"])
	switch {
	case invalid:
		issues = append(issues, accountFieldError{"invalid", "Enter a valid password.", "new_password"})
	case replacement == "":
		issues = append(issues, accountFieldError{"required", "This field is required.", "new_password"})
	case strings.ContainsRune(replacement, 0):
		issues = append(issues, accountFieldError{"null_characters_not_allowed", "Null characters are not allowed.", "new_password"})
	case len(replacement) > maxBrowserPasswordBytes:
		issues = append(issues, accountFieldError{"max_length", "This password must be at most 4096 bytes.", "new_password"})
	default:
		issues = appendPasswordPolicyErrors(issues, replacement, email, common)
	}
	return replacement, issues
}

func readPasswordChangeField(raw json.RawMessage) (string, bool) {
	var value string
	if len(raw) == 0 {
		return "", false
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		switch string(raw) {
		case "[]", "{}":
			return "", false
		default:
			return "", true
		}
	}
	return trimAccountPassword(value), false
}

func encodeAccountPassword(password string) (string, error) {
	salt := base64.RawURLEncoding.EncodeToString(randomBytes(16))
	digest, err := pbkdf2.Key(sha256.New, password, []byte(salt), accountPasswordIterations, sha256.Size)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s", accountPasswordIterations, salt,
		base64.StdEncoding.EncodeToString(digest)), nil
}

func writePasswordChangeLimit(w http.ResponseWriter) {
	w.WriteHeader(http.StatusTooManyRequests)
	_ = json.NewEncoder(w).Encode(map[string]int{"status": http.StatusTooManyRequests})
}

func writePasswordChangeFailure(w http.ResponseWriter, r *http.Request) {
	slog.ErrorContext(r.Context(), "account password change failed")
	writeGlitchTipAPIError(w, http.StatusInternalServerError, "Could not change password")
}
