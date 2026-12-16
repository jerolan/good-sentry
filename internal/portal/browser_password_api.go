package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	browserSessionPath = "/_allauth/browser/v1/auth/session"
	browserLoginPath   = "/_allauth/browser/v1/auth/login"
	browserFactorPath  = "/_allauth/browser/v1/auth/2fa/authenticate"
)

func (p *portal) allowBrowserAuth(w http.ResponseWriter, r *http.Request) bool {
	setAPIHeaders(w)
	if p.sharedAccounts == nil || !p.loginTransportAllowed(r) {
		writeAccountStatus(w, 403)
		return false
	}
	return true
}

func (p *portal) browserPasswordLogin(w http.ResponseWriter, r *http.Request) {
	if !p.allowBrowserAuth(w, r) {
		return
	}
	active, err := p.hasActiveSignupSession(r)
	if err != nil {
		readError(w, r, "check login session", err)
		return
	}
	if active {
		writeAccountStatus(w, http.StatusConflict)
		return
	}
	fields := readAPIFields(w, r, 32<<10)
	var email, password string
	if json.Unmarshal(fields["email"], &email) != nil {
		email = ""
	}
	email, issues := validateAccountEmailInput(email, false)
	if json.Unmarshal(fields["password"], &password) != nil || password == "" {
		issues = append(issues, accountFieldError{"required", "This field is required.", "password"})
	} else if len(password) > maxBrowserPasswordBytes {
		issues = append(issues, accountFieldError{"max_length", "Password too long.", "password"})
	}
	if len(issues) > 0 {
		writeAccountFieldErrors(w, issues...)
		return
	}
	p.signInPassword(w, r, email, password, true)
}

func (p *portal) writeLoginFlows(w http.ResponseWriter, r *http.Request, pending totpChallenge) {
	flows := []map[string]any{{"id": "login"}}
	if p.allowSignup {
		flows = append(flows, map[string]any{"id": "signup"})
	}
	// The public session lists provider IDs only. Names and client settings
	// remain scoped to the relevant login page.
	const query = `SELECT a.provider_id FROM socialaccount_socialapp a
 WHERE a.provider='openid_connect' AND a.provider_id <> ''
 AND (NOT EXISTS (SELECT 1 FROM organizations_ext_organizationsocialapp l WHERE l.social_app_id=a.id)
 OR EXISTS (SELECT 1 FROM organizations_ext_organizationsocialapp l
 JOIN organizations_ext_organization o ON o.id=l.organization_id
 WHERE l.social_app_id=a.id AND o.is_active AND NOT o.is_deleted))
 ORDER BY a.id`
	rows, err := p.db.Query(r.Context(), query)
	if err != nil {
		readError(w, r, "read sign-in providers", err)
		return
	}
	providers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		readError(w, r, "read sign-in providers", err)
		return
	}
	if len(providers) > 0 {
		for _, flow := range []string{"provider_redirect", "provider_token"} {
			flows = append(flows, map[string]any{"id": flow, "providers": providers})
		}
	}
	flows = append(flows, map[string]any{"id": "mfa_login_webauthn"})
	if pending.api {
		types := []string{}
		if pending.totp {
			types = append(types, "totp")
		}
		if pending.webAuthn {
			types = append(types, "webauthn")
		}
		if pending.recovery {
			types = append(types, "recovery_codes")
		}
		flows = append(flows, map[string]any{"id": "mfa_authenticate", "is_pending": true, "types": types})
	}
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": 401, "data": map[string]any{"flows": flows}, "meta": map[string]bool{"is_authenticated": false}})
}

func (p *portal) browserAuthSession(w http.ResponseWriter, r *http.Request) {
	if !p.allowBrowserAuth(w, r) {
		return
	}
	if r.Method == http.MethodDelete {
		p.clearBrowserSession(w, r)
		p.writeLoginFlows(w, r, totpChallenge{})
		return
	}
	p.issueProviderCSRF(w, r)
	p.sendBrowserSession(w, r, sessionToken(r))
}

func (p *portal) browserTOTPLogin(w http.ResponseWriter, r *http.Request) {
	if !p.allowBrowserAuth(w, r) {
		return
	}
	key := totpChallengeToken(r)
	pending, ok := p.sessions.getTOTP(key, time.Now())
	if !ok || !pending.api || (!pending.totp && !pending.recovery) {
		writeAccountStatus(w, 409)
		return
	}
	if !p.sessions.allowTOTP(pending.actor.accountID, time.Now()) {
		writeAccountStatus(w, 429)
		return
	}
	var code string
	fields := readAPIFields(w, r, 1024)
	if json.Unmarshal(fields["code"], &code) != nil {
		code = ""
	}
	code = strings.TrimSpace(code)
	if pending.recovery && (!pending.totp || len(code) != 6) {
		p.submitRecoverySignIn(w, r, pending, factorPrompt{}, code)
		return
	}
	id, err := p.sharedAccounts.authenticateTOTP(r.Context(), pending.actor, code)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		p.clearTOTPSignIn(w, r)
		p.writeLoginFlows(w, r, totpChallenge{})
		return
	case errors.Is(err, errIncorrectTOTP):
		writeAccountFieldErrors(w, accountFieldError{"incorrect_code", "Incorrect code.", "code"})
		return
	case err != nil:
		readError(w, r, "verify browser code", err)
		return
	}
	token, current := p.sessions.finishTOTP(key, sessionToken(r), time.Now())
	http.SetCookie(w, p.totpCookie("", -1))
	if !current {
		writeAccountStatus(w, 409)
		return
	}
	if token == "" {
		writeAccountStatus(w, 429)
		return
	}
	p.sessions.recordLoginFactor(token, pending, "totp", id)
	p.sendBrowserSession(w, r, token)
}

func (p *portal) sendBrowserSession(w http.ResponseWriter, r *http.Request, token string) {
	session, _ := p.sessions.get(token, time.Now())
	if session.accountID <= 0 {
		pending, valid := p.sessions.getTOTP(totpChallengeToken(r), time.Now())
		if !valid {
			pending = totpChallenge{}
		}
		p.writeLoginFlows(w, r, pending)
		return
	}
	var email string
	var usable bool
	err := p.db.QueryRow(r.Context(), sharedAccountSessionSQL+`
 SELECT u.email, left(u.password,1)<>'!'
 FROM current_account a JOIN users_user u ON u.id=a.id`, session.accountID, session.passwordVersion[:]).Scan(&email, &usable)
	if err != nil && r.Method == http.MethodPost {
		p.sessions.remove(token)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		p.writeLoginFlows(w, r, totpChallenge{})
		return
	}
	if err != nil {
		readError(w, r, "read browser session", err)
		return
	}
	if r.Method == http.MethodPost {
		http.SetCookie(w, p.browserCookie(token, int(browserSessionTTL/time.Second)))
	}
	user := map[string]any{"id": session.accountID, "email": email, "display": email, "has_usable_password": usable}
	methods := []map[string]any{}
	if login := session.oidc; !login.at.IsZero() {
		methods = append(methods, map[string]any{"method": "socialaccount", "provider": login.provider, "uid": login.subject, "at": float64(login.at.UnixMicro()) / 1e6})
	}
	if !session.passwordAt.IsZero() {
		methods = append(methods, map[string]any{"method": "password", "email": email, "at": float64(session.passwordAt.UnixMicro()) / 1e6})
	}
	if session.factorID > 0 {
		methods = append(methods, map[string]any{"method": "mfa", "type": session.factorType, "id": session.factorID, "at": float64(session.expires.Add(-browserSessionTTL).UnixMicro()) / 1e6})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": 200, "data": map[string]any{"user": user, "methods": methods}, "meta": map[string]bool{"is_authenticated": true}})
}
