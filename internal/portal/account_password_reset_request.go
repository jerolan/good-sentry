package portal

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	accountPasswordResetRequestPath = "/_allauth/browser/v1/auth/password/request"
	maxRecoveryRequestsPerSource    = 20
	maxRecoveryRequestsPerAddress   = 5
	maxRecoveryKeys                 = 4096
)

const passwordResetRecipientSQL = `
SELECT u.id, u.email, u.password, u.last_login, e.email
FROM users_user u JOIN account_emailaddress e ON e.user_id = u.id
WHERE u.is_active AND e.verified AND e.email COLLATE case_insensitive = $1`

const knownRecoveryAddressSQL = `
SELECT EXISTS (SELECT 1 FROM users_user u WHERE u.is_active AND u.email = $1)
	OR EXISTS (
		SELECT 1 FROM account_emailaddress e JOIN users_user u ON u.id = e.user_id
		WHERE u.is_active AND e.email COLLATE case_insensitive = $1
	)`

type passwordRecoveryLimiter struct {
	mu        sync.Mutex
	sources   map[[sha256.Size]byte]attemptWindow
	addresses map[[sha256.Size]byte]attemptWindow
	sweepAt   time.Time
}

func (l *passwordRecoveryLimiter) allow(source, address string, now time.Time) bool {
	ip := sha256.Sum256([]byte(source))
	email := sha256.Sum256([]byte(address))
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sources == nil {
		l.sources = make(map[[sha256.Size]byte]attemptWindow)
		l.addresses = make(map[[sha256.Size]byte]attemptWindow)
	}
	if !now.Before(l.sweepAt) {
		for key, window := range l.sources {
			if !now.Before(window.expires) {
				delete(l.sources, key)
			}
		}
		for key, window := range l.addresses {
			if !now.Before(window.expires) {
				delete(l.addresses, key)
			}
		}
		l.sweepAt = now.Add(time.Minute)
	}
	from, fromExists := l.sources[ip]
	to, toExists := l.addresses[email]
	if (!fromExists && len(l.sources) >= maxRecoveryKeys) || (!toExists && len(l.addresses) >= maxRecoveryKeys) {
		return false
	}
	if !now.Before(from.expires) {
		from = attemptWindow{expires: now.Add(time.Minute)}
	}
	if !now.Before(to.expires) {
		to = attemptWindow{expires: now.Add(time.Minute)}
	}
	if from.count >= maxRecoveryRequestsPerSource || to.count >= maxRecoveryRequestsPerAddress {
		return false
	}
	from.count++
	to.count++
	l.sources[ip] = from
	l.addresses[email] = to
	return true
}

func (p *portal) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Password recovery requires HTTPS")
		return
	}
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	raw, invalid := readAccountFormField(fields["email"])
	email, issues := validateAccountEmailInput(raw, invalid)
	if len(issues) != 0 {
		writeAccountFieldErrors(w, issues...)
		return
	}
	if !p.acceptPasswordRecoveryRequest(r, email) {
		writeAccountStatus(w, http.StatusTooManyRequests)
		return
	}
	writeAccountStatus(w, http.StatusOK)
}

func (p *portal) acceptPasswordRecoveryRequest(r *http.Request, email string) bool {
	source, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !p.recoveryAttempts.allow(source, email, time.Now()) {
		return false
	}
	if err := p.deliverPasswordRecovery(r.Context(), email); err != nil {
		slog.WarnContext(r.Context(), "password recovery mail delivery failed")
	}
	return true
}

func (p *portal) deliverPasswordRecovery(ctx context.Context, email string) error {
	if p.accountEmailSMTP == nil || p.passwordResetKey == nil {
		return nil
	}
	var account passwordResetAccount
	var recipient string
	err := p.db.QueryRow(ctx, passwordResetRecipientSQL, email).Scan(
		&account.id, &account.email, &account.password, &account.lastLogin, &recipient,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		var known bool
		if err := p.db.QueryRow(ctx, knownRecoveryAddressSQL, email).Scan(&known); err != nil {
			return err
		}
		if known {
			return nil
		}
		login := p.publicURL
		login.Path = "/login"
		login.RawPath = ""
		return p.accountEmailSMTP.sendMessage(ctx, email, "Password recovery request for GoodSentry",
			"A password recovery request was made for this email address. No matching account was found.\r\n\r\n"+login.String()+"\r\n")
	}
	if err != nil {
		return err
	}
	link := p.publicURL
	link.Path = accountPasswordResetPortalPath + "/" + p.newPasswordResetKey(account, time.Now())
	link.RawPath = ""
	return p.accountEmailSMTP.sendMessage(ctx, recipient, "Reset your GoodSentry password",
		"Use this link to set a new password:\r\n\r\n"+link.String()+"\r\n")
}
