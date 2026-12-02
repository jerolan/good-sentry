package portal

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

const accountWebAuthnRegistrationPath = accountAuthenticatorsPath + "/webauthn"

const insertSecurityKeySQL = `
WITH registered AS (
	INSERT INTO mfa_authenticator (user_id, type, data, created_at)
	VALUES ($1, 'webauthn', jsonb_build_object('name', $2::text, 'credential', $3::jsonb), $4)
	RETURNING id, type, created_at, last_used_at
)
SELECT ` + accountAuthenticatorCommonSQL + ` || jsonb_build_object('id', m.id, 'name', $2::text)
	|| CASE WHEN jsonb_typeof($3::jsonb#>'{clientExtensionResults,credProps,rk}') = 'boolean'
		THEN jsonb_build_object('is_passwordless', $3::jsonb#>'{clientExtensionResults,credProps,rk}')
		ELSE '{}'::jsonb
	END
FROM registered m`

type keyRegistration struct {
	ceremony *webauthn.SessionData
	cancel   context.CancelFunc
}

func (s *sessionRegistry) clearKeyRegistrationLocked(token string) {
	if pending := s.keyRegistrations[token]; pending != nil && pending.cancel != nil {
		pending.cancel()
	}
	delete(s.keyRegistrations, token)
}

func (s *sessionRegistry) setKeyRegistration(token string, actor browserIdentity, ceremony *webauthn.SessionData, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[token]
	if !ok || session.browserIdentity != actor || !now.Before(session.expires) {
		return false
	}
	s.clearKeyRegistrationLocked(token)
	s.keyRegistrations[token] = &keyRegistration{ceremony: ceremony}
	return true
}

func (s *sessionRegistry) claimKeyRegistration(ctx context.Context, token string, actor browserIdentity, now time.Time) (context.Context, *keyRegistration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[token]
	pending := s.keyRegistrations[token]
	if !ok || session.browserIdentity != actor || !now.Before(session.expires) ||
		pending == nil || pending.cancel != nil || !now.Before(pending.ceremony.Expires) {
		return nil, nil
	}
	deadline := session.expires
	if pending.ceremony.Expires.Before(deadline) {
		deadline = pending.ceremony.Expires
	}
	ctx, pending.cancel = context.WithDeadline(ctx, deadline)
	return ctx, pending
}

func (s *sessionRegistry) finishKeyRegistration(token string, pending *keyRegistration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keyRegistrations[token] == pending {
		s.clearKeyRegistrationLocked(token)
	}
}

type keyRegistrationDB interface {
	accountTOTPQuerier
	securityKeyQuery
}

func accountKeyRegistrationUser(w http.ResponseWriter, r *http.Request, db keyRegistrationDB, actor browserIdentity) (securityKeyUser, bool) {
	enrollment, err := readTOTPEnrollment(r.Context(), db, actor)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return securityKeyUser{}, false
	}
	if err != nil {
		readError(w, r, "read security key enrollment eligibility", err)
		return securityKeyUser{}, false
	}
	if !enrollment.enrolled || !enrollment.eligible {
		writeAuthenticatorError(w, http.StatusConflict, "registration_unavailable", "Adding a security key requires an authenticator app and verified email addresses.", "")
		return securityKeyUser{}, false
	}
	user, err := readAccountSecurityKeys(r.Context(), db, actor)
	if errors.Is(err, pgx.ErrNoRows) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return securityKeyUser{}, false
	}
	if err != nil {
		readError(w, r, "read registered security keys", err)
		return securityKeyUser{}, false
	}
	return user, true
}

func (p *portal) beginSecurityKeyRegistration(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := sessionToken(r)
	session, ok := p.sessions.get(token, time.Now())
	if !ok {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	user, eligible := accountKeyRegistrationUser(w, r, p.db, session.browserIdentity)
	if !eligible {
		return
	}
	if requested, _ := parseGlitchTipBoolean(r.URL.Query().Get("passwordless")); requested {
		writeAuthenticatorError(w, http.StatusConflict, "registration_unavailable", "Passwordless security key enrollment is unavailable.", "")
		return
	}
	server, err := p.securityKeyProtocol()
	if err != nil {
		readError(w, r, "configure security key registration", err)
		return
	}
	exclusions := make([]protocol.CredentialDescriptor, 0, len(user.credentials))
	for _, key := range user.credentials {
		exclusions = append(exclusions, key.Descriptor())
	}
	options, ceremony, err := server.BeginRegistration(user,
		webauthn.WithExclusions(exclusions),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementDiscouraged,
			UserVerification: protocol.VerificationDiscouraged,
		}),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
		webauthn.WithExtensions(webauthn.WithExtensionCredProps()),
	)
	if err != nil {
		readError(w, r, "prepare security key registration", err)
		return
	}
	if !p.sessions.setKeyRegistration(token, session.browserIdentity, ceremony, time.Now()) {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data":   map[string]any{"creation_options": options},
	})
}

func (p *portal) completeSecurityKeyRegistration(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := sessionToken(r)
	session, ok := p.sessions.get(token, time.Now())
	if !ok {
		writeAccountUnauthenticated(w, http.StatusUnauthorized)
		return
	}
	var name string
	fields := readGlitchTipAPIFields(w, r, 64<<10)
	if rawName, present := fields["name"]; present {
		if err := json.Unmarshal(rawName, &name); err != nil {
			writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "Enter a valid security key name.", "name")
			return
		}
	}
	name = strings.TrimSpace(name)
	if !validGlitchTipAPIText(name, 100) {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "Enter a security key name of up to 100 characters.", "name")
		return
	}
	rawCredential := fields["credential"]
	response, err := protocol.ParseCredentialCreationResponseBytes(rawCredential)
	if err != nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "The security key could not be registered.", "credential")
		return
	}

	ctx, registration := p.sessions.claimKeyRegistration(r.Context(), token, session.browserIdentity, time.Now())
	if registration == nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "Request new security key options.", "credential")
		return
	}
	defer p.sessions.finishKeyRegistration(token, registration)
	tx, err := p.db.Begin(ctx)
	if err != nil {
		readError(w, r, "start security key registration", err)
		return
	}
	defer tx.Rollback(r.Context())
	if err := lockRecoveryAccount(ctx, tx, session.accountID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeAccountUnauthenticated(w, http.StatusUnauthorized)
		} else {
			readError(w, r, "lock account for security key registration", err)
		}
		return
	}
	user, eligible := accountKeyRegistrationUser(w, r.WithContext(ctx), tx, session.browserIdentity)
	if !eligible {
		return
	}
	server, err := p.securityKeyProtocol()
	if err != nil {
		readError(w, r, "configure security key registration", err)
		return
	}
	credential, err := server.CreateCredential(user, *registration.ceremony, response)
	if err != nil {
		writeAuthenticatorError(w, http.StatusBadRequest, "invalid", "The security key could not be registered.", "credential")
		return
	}
	for _, registered := range user.credentials {
		if bytes.Equal(registered.ID, credential.ID) {
			writeAuthenticatorError(w, http.StatusBadRequest, "duplicate", "This security key is already registered.", "credential")
			return
		}
	}
	if name == "" {
		switch len(user.credentials) {
		case 0:
			name = "Master key"
		case 1:
			name = "Backup key"
		default:
			name = fmt.Sprintf("Key nr. %d", len(user.credentials)+1)
		}
	}

	now := time.Now()
	var metadata json.RawMessage
	if err := tx.QueryRow(ctx, insertSecurityKeySQL, user.id, name, rawCredential, now).Scan(&metadata); err != nil {
		readError(w, r, "insert registered security key", err)
		return
	}
	recovery, err := tx.Exec(ctx, insertEnrollmentRecoverySQL, user.id, hex.EncodeToString(randomBytes(40)), now)
	if err != nil {
		readError(w, r, "prepare backup codes after security key registration", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		readError(w, r, "finish security key registration", err)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusOK,
		"data":   metadata,
		"meta":   map[string]bool{"recovery_codes_generated": recovery.RowsAffected() > 0},
	})
}
