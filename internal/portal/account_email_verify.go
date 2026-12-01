package portal

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const secondaryEmailVerificationPath = "/_allauth/browser/v1/auth/email/verify"
const emailConfirmationMaxAge = 3 * 24 * time.Hour
const emailConfirmationAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

const emailVerificationUserSQL = `jsonb_build_object(
	'id', u.id::text, 'display', u.email, 'email', u.email, 'has_usable_password', left(u.password, 1) <> '!'
)`

const inspectSecondaryEmailVerificationSQL = `
SELECT e.email, ` + emailVerificationUserSQL + `,
	EXISTS (SELECT 1 FROM account_emailaddress existing WHERE existing.email = e.email AND existing.verified)
FROM account_emailaddress e JOIN users_user u ON u.id = e.user_id
WHERE e.id = $1 AND NOT e."primary" AND NOT e.verified`

const verifySecondaryEmailSQL = sharedAccountSessionSQL + `,
verified AS (
	UPDATE account_emailaddress SET verified = true
	WHERE id = $3 AND NOT "primary" AND NOT verified
		AND (NOT $4::boolean OR EXISTS (SELECT 1 FROM current_account))
	RETURNING id
)
SELECT EXISTS (SELECT 1 FROM verified),
	(SELECT ` + emailVerificationUserSQL + ` FROM current_account a JOIN users_user u ON u.id = a.id)`

func (p *portal) inspectSecondaryEmailVerification(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	id := p.secondaryEmailConfirmationID(r.Header.Get("X-Email-Verification-Key"), time.Now())
	if id == 0 {
		writeEmailVerificationError(w, "invalid_or_expired_key", "Invalid or expired key.")
		return
	}

	var email string
	var user json.RawMessage
	var emailTaken bool
	err := p.db.QueryRow(r.Context(), inspectSecondaryEmailVerificationSQL, id).Scan(&email, &user, &emailTaken)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeEmailVerificationError(w, "invalid_or_expired_key", "Invalid or expired key.")
	case err != nil:
		writeEmailVerificationFailure(w, r)
	case emailTaken:
		writeEmailVerificationError(w, "email_taken", "This email address is already associated with another account.")
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": http.StatusOK,
			"data":   map[string]any{"email": email, "user": user},
			"meta":   map[string]bool{"is_authenticating": false},
		})
	}
}

func (p *portal) verifySecondaryEmail(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	var key string
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	if json.Unmarshal(fields["key"], &key) != nil || strings.TrimSpace(key) == "" {
		writeEmailVerificationError(w, "required", "This field is required.")
		return
	}
	now := time.Now()
	id := p.secondaryEmailConfirmationID(strings.TrimSpace(key), now)
	if id == 0 {
		writeEmailVerificationError(w, "invalid_or_expired_key", "Invalid or expired key.")
		return
	}
	session, _ := p.sessions.get(sessionToken(r), now)
	verified, user, err := p.applySecondaryEmailVerification(r.Context(), session, id, false)
	if err != nil {
		if verifiedEmailConflict(err) {
			writeEmailVerificationError(w, "email_taken", "This email address is already associated with another account.")
			return
		}
		writeEmailVerificationFailure(w, r)
		return
	}
	if !verified {
		writeEmailVerificationError(w, "invalid_or_expired_key", "Invalid or expired key.")
		return
	}
	if user == nil {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": http.StatusUnauthorized,
			"data":   map[string]any{"flows": []map[string]string{{"id": "login"}}},
			"meta":   map[string]bool{"is_authenticated": false},
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data": map[string]any{
			"user": user,
			"methods": []map[string]any{
				{"method": "password", "at": session.expires.Add(-browserSessionTTL).Unix()},
			},
		},
		"meta": map[string]bool{"is_authenticated": true},
	})
}

func (p *portal) applySecondaryEmailVerification(ctx context.Context, session browserSession, id int64, requireSession bool) (bool, json.RawMessage, error) {
	var verified bool
	var user json.RawMessage
	err := p.db.QueryRow(ctx, verifySecondaryEmailSQL, session.accountID,
		session.passwordVersion[:], id, requireSession).Scan(&verified, &user)
	return verified, user, err
}

func verifiedEmailConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "unique_verified_email"
}

// Allauth signs the address ID with Django's timestamped account signer.
func (p *portal) secondaryEmailConfirmationID(value string, now time.Time) int64 {
	if p.emailConfirmKey == nil || len(value) > 200 {
		return 0
	}
	payload, timestamp, ok := strings.Cut(value, ":")
	if !ok {
		return 0
	}
	timestamp, signature, ok := strings.Cut(timestamp, ":")
	if !ok || len(timestamp) == 0 || len(timestamp) > 10 {
		return 0
	}
	signatureBytes, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return 0
	}
	if !hmac.Equal(signatureBytes, p.emailConfirmationSignature(payload+":"+timestamp)) {
		return 0
	}

	var seconds int64
	for _, char := range timestamp {
		value := strings.IndexRune(emailConfirmationAlphabet, char)
		if value < 0 {
			return 0
		}
		seconds = seconds*62 + int64(value)
	}
	if now.Sub(time.Unix(seconds, 0)) > emailConfirmationMaxAge {
		return 0
	}
	idBytes, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return 0
	}
	id, err := strconv.ParseInt(string(idBytes), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

func (p *portal) emailConfirmationSignature(value string) []byte {
	mac := hmac.New(sha256.New, p.emailConfirmKey[:])
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func writeEmailVerificationError(w http.ResponseWriter, code, message string) {
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusBadRequest,
		"errors": []map[string]string{{"code": code, "message": message, "param": "key"}},
	})
}

func writeEmailVerificationFailure(w http.ResponseWriter, r *http.Request) {
	slog.ErrorContext(r.Context(), "secondary email verification database operation failed")
	writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
}
