package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	accountPasswordResetPath    = "/_allauth/browser/v1/auth/password/reset"
	djangoAccountTokenKeySalt   = "django.contrib.auth.tokens.PasswordResetTokenGenerator"
	passwordResetMaxAge         = 3 * 24 * time.Hour
	invalidPasswordResetMessage = "Invalid or expired password reset key."
)

var (
	djangoAccountTokenEpoch  = time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	errPasswordResetInvalid  = errors.New("invalid password recovery key")
	errPasswordResetCapacity = errors.New("password recovery capacity exhausted")
)

const passwordResetPrimaryEmailSQL = `
SELECT COALESCE((
	SELECT email FROM account_emailaddress WHERE user_id = $1 AND "primary"
	ORDER BY id LIMIT 1
), $2)`

const passwordResetAccountSQL = `
SELECT id, email, password, last_login FROM users_user WHERE id = $1 AND is_active`

type passwordResetLink struct {
	accountID int64
	timestamp int64
	signature string
}

type passwordResetAccount struct {
	id        int64
	email     string
	password  string
	lastLogin *time.Time
}

func parsePasswordResetLink(text string) (passwordResetLink, bool) {
	if len(text) > 200 {
		return passwordResetLink{}, false
	}
	account, token, found := strings.Cut(text, "-")
	accountID, err := strconv.ParseInt(account, 36, 64)
	timestamp, signature, valid := parseDjangoAccountToken(token)
	if !found || err != nil || accountID <= 0 || !valid {
		return passwordResetLink{}, false
	}
	return passwordResetLink{accountID: accountID, timestamp: timestamp, signature: signature}, true
}

func parseDjangoAccountToken(token string) (int64, string, bool) {
	if len(token) > 200 {
		return 0, "", false
	}
	issued, signature, found := strings.Cut(token, "-")
	timestamp, err := strconv.ParseInt(issued, 36, 64)
	valid := found && err == nil && timestamp >= 0 &&
		strconv.FormatInt(timestamp, 36) == issued && len(signature) == sha256.Size
	return timestamp, signature, valid
}

func (p *portal) validPasswordResetLink(link passwordResetLink, account passwordResetAccount, now time.Time) bool {
	if p.djangoTokenKey == nil || link.accountID != account.id ||
		link.timestamp < now.Unix()-djangoAccountTokenEpoch.Unix()-int64(passwordResetMaxAge/time.Second) {
		return false
	}
	signature := p.passwordResetSignature(account, link.timestamp)
	return hmac.Equal(signature[:], []byte(link.signature))
}

func (p *portal) newPasswordResetKey(account passwordResetAccount, now time.Time) string {
	timestamp := now.Unix() - djangoAccountTokenEpoch.Unix()
	signature := p.passwordResetSignature(account, timestamp)
	return strconv.FormatInt(account.id, 36) + "-" + strconv.FormatInt(timestamp, 36) + "-" + string(signature[:])
}

func (p *portal) passwordResetSignature(account passwordResetAccount, timestamp int64) [sha256.Size]byte {
	login := ""
	if account.lastLogin != nil {
		login = account.lastLogin.UTC().Format("2006-01-02 15:04:05")
	}
	// Bind the proof to the account's current password and sign-in timestamp.
	value := strconv.FormatInt(account.id, 10) + account.password + login +
		strconv.FormatInt(timestamp, 10) + account.email
	return p.djangoAccountTokenSignature(value)
}

func (p *portal) djangoAccountTokenSignature(value string) [sha256.Size]byte {
	mac := hmac.New(sha256.New, p.djangoTokenKey[:])
	_, _ = mac.Write([]byte(value))
	var signature [sha256.Size]byte
	const hex = "0123456789abcdef"
	for i, b := range mac.Sum(nil) {
		signature[i] = hex[b>>4]
	}
	return signature
}

func readPasswordResetAccount(row pgx.Row) (passwordResetAccount, error) {
	var account passwordResetAccount
	err := row.Scan(&account.id, &account.email, &account.password, &account.lastLogin)
	return account, err
}

func (p *portal) lookupPasswordReset(ctx context.Context, link passwordResetLink) (passwordResetAccount, error) {
	account, err := readPasswordResetAccount(p.db.QueryRow(ctx, passwordResetAccountSQL, link.accountID))
	if err != nil {
		return passwordResetAccount{}, err
	}
	if !p.validPasswordResetLink(link, account, time.Now()) {
		return passwordResetAccount{}, errPasswordResetInvalid
	}
	return account, nil
}

func (p *portal) inspectPasswordReset(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Password recovery requires HTTPS")
		return
	}
	link, valid := parsePasswordResetLink(r.Header.Get("X-Password-Reset-Key"))
	if !valid || p.djangoTokenKey == nil {
		writeInvalidPasswordReset(w)
		return
	}
	account, err := p.lookupPasswordReset(r.Context(), link)
	switch {
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, errPasswordResetInvalid):
		writeInvalidPasswordReset(w)
	case err != nil:
		readError(w, r, "inspect password recovery", err)
	default:
		var primaryEmail string
		if err := p.db.QueryRow(r.Context(), passwordResetPrimaryEmailSQL, account.id, account.email).Scan(&primaryEmail); err != nil {
			readError(w, r, "load password recovery primary address", err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": http.StatusOK,
			"data": map[string]any{"user": map[string]any{
				"id": account.id, "email": primaryEmail, "display": account.email,
				"has_usable_password": !strings.HasPrefix(account.password, "!"),
			}},
		})
	}
}

func (p *portal) resetAccountPassword(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Password recovery requires HTTPS")
		return
	}
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	var key string
	if json.Unmarshal(fields["key"], &key) != nil || strings.TrimSpace(key) == "" {
		writeAccountFieldErrors(w, accountFieldError{"required", "This field is required.", "key"})
		return
	}
	password, invalid := readAccountFormField(fields["password"])
	issues, err := p.applyPasswordReset(r.Context(), key, password, invalid)
	switch {
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, errPasswordResetInvalid):
		writeInvalidPasswordReset(w)
	case errors.Is(err, errPasswordResetCapacity):
		writeAccountStatus(w, http.StatusTooManyRequests)
	case err != nil:
		readError(w, r, "reset account password", err)
	case len(issues) != 0:
		writeAccountFieldErrors(w, issues...)
	default:
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
	}
}

func (p *portal) applyPasswordReset(ctx context.Context, key string, password string, invalid bool) ([]accountFieldError, error) {
	link, valid := parsePasswordResetLink(strings.TrimSpace(key))
	if !valid || p.djangoTokenKey == nil {
		return nil, errPasswordResetInvalid
	}
	account, err := p.lookupPasswordReset(ctx, link)
	if err != nil {
		return nil, err
	}
	password = trimAccountPassword(password)
	issues, err := appendNewPasswordErrors(nil, password, account.email, invalid)
	if err != nil || len(issues) != 0 {
		return issues, err
	}
	return nil, p.persistPasswordReset(ctx, link, password)
}

func (p *portal) persistPasswordReset(ctx context.Context, link passwordResetLink, password string) error {
	select {
	case p.sessions.workers <- struct{}{}:
		defer func() { <-p.sessions.workers }()
	default:
		return errPasswordResetCapacity
	}
	hash, err := encodeAccountPassword(password)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		account, err := readPasswordResetAccount(tx.QueryRow(ctx, passwordResetAccountSQL+" FOR UPDATE", link.accountID))
		if err != nil {
			return err
		}
		if !p.validPasswordResetLink(link, account, time.Now()) {
			return errPasswordResetInvalid
		}
		_, err = tx.Exec(ctx, "UPDATE users_user SET password = $2 WHERE id = $1", account.id, hash)
		return err
	})
}

func writeInvalidPasswordReset(w http.ResponseWriter) {
	writeAccountFieldErrors(w, accountFieldError{"invalid_password_reset", invalidPasswordResetMessage, "key"})
}
