package portal

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

const accountWebAuthnSignInPath = "/_allauth/browser/v1/auth/webauthn/authenticate"

//go:embed templates/account-webauthn-signin.js
var securityKeySignInScript []byte

const accountSecurityKeysSQL = sharedAccountSessionSQL + `
SELECT u.email, m.id, COALESCE(m.data, '{}'::jsonb)
FROM current_account a
JOIN users_user u ON u.id = a.id
LEFT JOIN mfa_authenticator m ON m.user_id = a.id AND m.type = 'webauthn'
	AND (NOT $3::boolean OR m.data#>'{credential,clientExtensionResults,credProps,rk}' = 'true'::jsonb)
ORDER BY m.id`

type securityKeyQuery interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type securityKeyUser struct {
	id          int64
	email       string
	credentials []webauthn.Credential
	rowIDs      []int64
}

func (u securityKeyUser) WebAuthnID() []byte {
	// The reference adapter encodes integer account IDs in base 36.
	return []byte(strconv.FormatInt(u.id, 36))
}

func (u securityKeyUser) WebAuthnName() string {
	return u.email
}

func (u securityKeyUser) WebAuthnDisplayName() string {
	return u.email
}

func (u securityKeyUser) WebAuthnCredentials() []webauthn.Credential {
	return u.credentials
}

type securityKeyUsage struct {
	Count uint32                      `json:"count"`
	Flags protocol.AuthenticatorFlags `json:"flags"`
}

func readSecurityKeyUser(ctx context.Context, db securityKeyQuery, actor browserIdentity) (securityKeyUser, error) {
	user, err := readAccountSecurityKeys(ctx, db, actor, false)
	if err == nil && len(user.credentials) == 0 {
		err = pgx.ErrNoRows
	}
	return user, err
}

func readAccountSecurityKeys(ctx context.Context, db securityKeyQuery, actor browserIdentity, residentOnly bool) (securityKeyUser, error) {
	result := securityKeyUser{id: actor.accountID}
	rows, err := db.Query(ctx, accountSecurityKeysSQL, actor.accountID, actor.passwordVersion[:], residentOnly)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	var found bool
	for rows.Next() {
		found = true
		var rowID *int64
		var document struct {
			Credential json.RawMessage   `json:"credential"`
			Usage      *securityKeyUsage `json:"goodsentry_usage"`
		}
		if err := rows.Scan(&result.email, &rowID, &document); err != nil {
			return result, err
		}
		if rowID == nil {
			continue
		}
		parsed, err := protocol.ParseCredentialCreationResponseBytes(document.Credential)
		if err != nil {
			continue
		}
		key, err := webauthn.NewCredential(nil, parsed)
		if err != nil || len(key.ID) == 0 || len(key.PublicKey) == 0 {
			continue
		}
		if document.Usage != nil {
			key.Authenticator.SignCount = document.Usage.Count
			key.Flags = webauthn.NewCredentialFlags(document.Usage.Flags)
		}
		result.credentials = append(result.credentials, *key)
		result.rowIDs = append(result.rowIDs, *rowID)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if !found {
		return result, pgx.ErrNoRows
	}
	return result, nil
}

func (u securityKeyUser) keyRowID(credentialID []byte) int64 {
	for i, registered := range u.credentials {
		if bytes.Equal(credentialID, registered.ID) {
			return u.rowIDs[i]
		}
	}
	return 0
}

func recordSecurityKeyUse(ctx context.Context, tx pgx.Tx, accountID, keyID int64, key *webauthn.Credential, at time.Time) error {
	usage := securityKeyUsage{Count: key.Authenticator.SignCount, Flags: key.Flags.ProtocolValue()}
	_, err := tx.Exec(ctx, `UPDATE mfa_authenticator
		SET last_used_at = $3, data = jsonb_set(data, '{goodsentry_usage}', $4::jsonb)
		WHERE id = $1 AND user_id = $2 AND type = 'webauthn'`, keyID, accountID, at, usage)
	return err
}

func (p *portal) securityKeyProtocol() (*webauthn.WebAuthn, error) {
	origin := p.publicURL.Scheme + "://" + p.publicURL.Host
	return webauthn.New(&webauthn.Config{
		RPID:          p.publicURL.Hostname(),
		RPDisplayName: "GoodSentry",
		RPOrigins:     []string{origin},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true},
			Registration: webauthn.TimeoutConfig{Enforce: true},
		},
	})
}

func (s *sessionRegistry) setSecurityKeyCeremony(token string, actor browserIdentity, ceremony *webauthn.SessionData, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, present := s.totpChallenges[token]
	if !present || pending.actor != actor || !pending.webAuthn || !now.Before(pending.expires) || pending.cancelRecovery != nil {
		return false
	}
	pending.keyCeremony = ceremony
	s.totpChallenges[token] = pending
	return true
}

func (s *sessionRegistry) reserveSecurityKeySession(token string, ceremony *webauthn.SessionData, cancel context.CancelFunc, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)
	pending, present := s.totpChallenges[token]
	if !present || pending.keyCeremony != ceremony || !now.Before(pending.expires) {
		return errFactorChallengeGone
	}
	return s.reserveFactorSessionLocked(token, pending, cancel)
}

func (p *portal) pendingSecurityKey(w http.ResponseWriter, r *http.Request) (totpChallenge, bool) {
	setAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeAccountUnauthenticated(w, http.StatusForbidden)
		return totpChallenge{}, false
	}
	pending, present := p.sessions.getTOTP(totpChallengeToken(r), time.Now())
	if !present || !pending.webAuthn {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return totpChallenge{}, false
	}
	return pending, true
}

func (p *portal) beginSecurityKeyChallenge(w http.ResponseWriter, r *http.Request) {
	pending, present := p.pendingSecurityKey(w, r)
	if !present {
		return
	}
	user, err := readSecurityKeyUser(r.Context(), p.db, pending.actor)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "read account security keys", err)
		return
	}
	server, err := p.securityKeyProtocol()
	if err != nil {
		readError(w, r, "configure security key sign-in", err)
		return
	}
	options, ceremony, err := server.BeginLogin(user, webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		readError(w, r, "prepare security key challenge", err)
		return
	}
	if !p.sessions.setSecurityKeyCeremony(totpChallengeToken(r), pending.actor, ceremony, time.Now()) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data":   map[string]any{"request_options": options},
	})
}

func (p *portal) completeSecurityKeyChallenge(w http.ResponseWriter, r *http.Request) {
	pending, present := p.pendingSecurityKey(w, r)
	if !present {
		return
	}
	if pending.keyCeremony == nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "incorrect_code", "Request a new security key challenge.", "credential")
		return
	}
	if !p.sessions.allowTOTP(pending.actor.accountID, time.Now()) {
		writeAuthenticatorError(w, http.StatusTooManyRequests, "too_many_login_attempts", "Try again shortly.", "")
		return
	}
	fields := readAPIFields(w, r, 32<<10)
	assertion, err := protocol.ParseCredentialRequestResponseBytes(fields["credential"])
	if err != nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "incorrect_code", "The security key could not be verified.", "credential")
		return
	}

	ctx, cancel := context.WithDeadline(r.Context(), pending.expires)
	defer cancel()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start security key sign-in", err)
		return
	}
	defer tx.Rollback(ctx)
	if err := lockRecoveryAccount(ctx, tx, pending.actor.accountID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeAccountUnauthenticated(w, http.StatusUnauthorized)
		} else {
			readError(w, r, "lock security key account", err)
		}
		return
	}
	user, err := readSecurityKeyUser(ctx, tx, pending.actor)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "read security keys for verification", err)
		return
	}
	server, err := p.securityKeyProtocol()
	if err != nil {
		readError(w, r, "configure security key sign-in", err)
		return
	}
	key, err := server.ValidateLogin(user, *pending.keyCeremony, assertion)
	if err != nil || key.Authenticator.CloneWarning {
		writeAuthenticatorError(w, http.StatusBadRequest, "incorrect_code", "The security key could not be verified.", "credential")
		return
	}
	keyID := user.keyRowID(key.ID)
	if keyID == 0 {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	usedAt := time.Now()
	if err := recordSecurityKeyUse(ctx, tx, user.id, keyID, key, usedAt); err != nil {
		readError(w, r, "record security key sign-in", err)
		return
	}
	challenge := totpChallengeToken(r)
	err = p.sessions.reserveSecurityKeySession(challenge, pending.keyCeremony, cancel, time.Now())
	if errors.Is(err, errFactorChallengeGone) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		writeAuthenticatorError(w, http.StatusTooManyRequests, "too_many_login_attempts", "Try again shortly.", "")
		return
	}
	err = tx.Commit(ctx)
	token, active := p.sessions.finishFactorSession(challenge, sessionToken(r), err == nil, time.Now())
	h := w.Header()
	http.SetCookie(w, p.totpCookie("", -1))
	if err != nil {
		readError(w, r, "finish security key sign-in", err)
		return
	}
	if !active || token == "" {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	if pending.api {
		p.sessions.recordLoginFactor(token, pending, "webauthn", keyID)
		p.sendBrowserSession(w, r, token)
		return
	}
	http.SetCookie(w, p.browserCookie(token, int(browserSessionTTL/time.Second)))
	h.Set("Location", pending.destination)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data": map[string]any{
			"user": map[string]any{"id": strconv.FormatInt(user.id, 10), "email": user.email, "display": user.email, "has_usable_password": true},
			"methods": []map[string]any{
				{"method": "password", "at": pending.expires.Add(-totpSignInTTL).Unix()},
				{"method": "mfa", "type": "webauthn", "id": keyID, "at": usedAt.Unix()},
			},
		},
		"meta": map[string]bool{"is_authenticated": true},
	})
}

func showSecurityKeySignIn(w http.ResponseWriter, prompt factorPrompt) {
	integrity := setPortalScriptPolicy(w, securityKeySignInScript)
	const csp = "Content-Security-Policy"
	w.Header().Set(csp, w.Header().Get(csp)+"; connect-src 'self'")
	render(w, "signin-security-key", struct {
		factorPrompt
		Integrity string
	}{factorPrompt: prompt, Integrity: integrity})
}

func serveSecurityKeySignInScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(securityKeySignInScript)
}
