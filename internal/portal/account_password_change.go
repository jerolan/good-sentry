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

type accountPasswordChangeInput struct {
	current            string
	replacement        string
	invalidCurrent     bool
	invalidReplacement bool
	formError          *accountFieldError
}

type accountPasswordChangeResult struct {
	status  int
	issues  []accountFieldError
	user    json.RawMessage
	session browserSession
}

func (p *portal) changeAccountPasswordAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	result := p.applyAccountPasswordChange(w, r, func() accountPasswordChangeInput {
		fields := readGlitchTipAPIFields(w, r, 16<<10)
		current, invalidCurrent := readPasswordChangeField(fields["current_password"])
		replacement, invalidReplacement := readPasswordChangeField(fields["new_password"])
		return accountPasswordChangeInput{
			current: current, replacement: replacement,
			invalidCurrent: invalidCurrent, invalidReplacement: invalidReplacement,
		}
	})
	switch result.status {
	case http.StatusOK:
		if result.user == nil {
			writeAccountUnauthenticated(w, http.StatusOK)
			return
		}
		writeAccountAuthentication(w, result.user, result.session)
	case http.StatusBadRequest:
		writeAccountFieldErrors(w, result.issues...)
	case http.StatusUnauthorized:
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
	case http.StatusForbidden:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Password change requires HTTPS")
	case http.StatusTooManyRequests:
		writePasswordChangeLimit(w)
	default:
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Could not change password")
	}
}

func (p *portal) applyAccountPasswordChange(w http.ResponseWriter, r *http.Request, read func() accountPasswordChangeInput) accountPasswordChangeResult {
	if !p.loginTransportAllowed(r) {
		return accountPasswordChangeResult{status: http.StatusForbidden}
	}
	now := time.Now()
	token := sessionToken(r)
	session, _ := p.sessions.get(token, now)
	result := accountPasswordChangeResult{status: http.StatusUnauthorized, session: session}
	if session.accountID <= 0 {
		return result
	}
	var email, previousHash string
	err := p.db.QueryRow(r.Context(), accountPasswordForChangeSQL, session.accountID,
		session.passwordVersion[:]).Scan(&email, &previousHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return result
	}
	if err != nil {
		return passwordChangeFailed(r)
	}
	select {
	case p.sessions.workers <- struct{}{}:
		defer func() { <-p.sessions.workers }()
	default:
		result.status = http.StatusTooManyRequests
		return result
	}
	if !p.sessions.allowPasswordChange(session.accountID, now) {
		result.status = http.StatusTooManyRequests
		return result
	}

	input := read()
	if input.formError != nil {
		result.status = http.StatusBadRequest
		result.issues = []accountFieldError{*input.formError}
		return result
	}
	policy, err := commonAccountPasswords()
	if err != nil {
		return passwordChangeFailed(r)
	}
	replacement, issues := validatePasswordChange(input, email, previousHash, policy)
	if len(issues) > 0 {
		result.status = http.StatusBadRequest
		result.issues = issues
		return result
	}
	nextHash, err := encodeAccountPassword(replacement)
	if err != nil {
		return passwordChangeFailed(r)
	}
	active, ok := p.sessions.get(token, time.Now())
	if !ok || active.browserIdentity != session.browserIdentity {
		return result
	}
	var user json.RawMessage
	err = p.db.QueryRow(r.Context(), changeAccountPasswordSQL, session.accountID,
		previousHash, nextHash).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		return result
	}
	if err != nil {
		return passwordChangeFailed(r)
	}
	result.status = http.StatusOK
	now = time.Now()
	rotated := p.sessions.rotatePassword(token, session.browserIdentity, sha256.Sum256([]byte(nextHash)), now)
	if rotated != "" {
		http.SetCookie(w, p.browserCookie(rotated, max(1, int(session.expires.Sub(now).Seconds()))))
		result.user = user
	}
	// A committed change is successful even if the initiating session ended concurrently.
	return result
}

func validatePasswordChange(input accountPasswordChangeInput, email, previousHash string, common map[string]struct{}) (string, []accountFieldError) {
	var issues []accountFieldError
	current := trimAccountPassword(input.current)
	switch {
	case current == "" && !input.invalidCurrent:
		issues = append(issues, accountFieldError{"required", "This field is required.", "current_password"})
	case strings.ContainsRune(current, 0):
		issues = append(issues, accountFieldError{"null_characters_not_allowed", "Null characters are not allowed.", "current_password"})
	case input.invalidCurrent || len(current) > maxBrowserPasswordBytes || strings.HasPrefix(previousHash, "!") ||
		!verifyReferencePassword(current, previousHash):
		issues = append(issues, accountFieldError{"enter_current_password", "Please type your current password.", "current_password"})
	}
	replacement := trimAccountPassword(input.replacement)
	switch {
	case input.invalidReplacement:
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
	return value, false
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

func passwordChangeFailed(r *http.Request) accountPasswordChangeResult {
	slog.ErrorContext(r.Context(), "account password change failed")
	return accountPasswordChangeResult{status: http.StatusInternalServerError}
}
