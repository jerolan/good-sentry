package portal

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

const oidcCookieName = "goodsentry_oidc"
const oidcLifetime = 5 * time.Minute

type oidcApp struct {
	ID                            int64
	Org, Provider, Issuer, Client string
}

type oidcAttempt struct {
	browserAPI             bool
	loginIdentity          [sha256.Size]byte
	app                    oidcApp
	state, nonce, verifier string
	expires                time.Time
}

func oidcRandom() string { return base64.RawURLEncoding.EncodeToString(randomBytes(32)) }

func (s *sessionRegistry) startOIDC(a oidcAttempt, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpired(now)
	if len(s.oidcAttempts) >= maxBrowserSessions {
		return ""
	}
	key := oidcRandom()
	s.oidcAttempts[key] = a
	return key
}

func (s *sessionRegistry) consumeOIDC(key, state, provider string, now time.Time) (oidcAttempt, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	attempt, ok := s.oidcAttempts[key]
	delete(s.oidcAttempts, key)
	return attempt, ok && attempt.state == state && attempt.app.Provider == provider && now.Before(attempt.expires)
}

func (a oidcAttempt) matches(t *oidc.IDToken) bool {
	return t.Issuer == a.app.Issuer && t.Nonce == a.nonce && t.Subject != "" &&
		len(t.Audience) == 1 && t.Audience[0] == a.app.Client &&
		!t.IssuedAt.IsZero() && !t.IssuedAt.After(time.Now().Add(time.Minute))
}

func (p *portal) oidcCookie(value string, age int) *http.Cookie {
	c := p.browserCookie(value, age)
	c.Name = oidcCookieName
	c.Path = "/"
	return c
}

func (p *portal) clearOIDC(w http.ResponseWriter, r *http.Request) {
	if prior, err := r.Cookie(oidcCookieName); err == nil {
		p.sessions.mu.Lock()
		delete(p.sessions.oidcAttempts, prior.Value)
		p.sessions.mu.Unlock()
		http.SetCookie(w, p.oidcCookie("", -1))
	}
}

func (p *portal) cancelOIDC(w http.ResponseWriter, r *http.Request) {
	if !p.loginTransportAllowed(r) {
		http.Error(w, "Sign-in requires HTTPS", 403)
		return
	}
	p.clearOIDC(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func oidcIssuer(raw string) string {
	return strings.TrimSuffix(strings.TrimRight(raw, "/"), "/.well-known/openid-configuration")
}

// Require the same scope at authorization and callback.
const oidcAppSQL = `SELECT a.id,a.client_id,a.settings->>'server_url',a.secret
 FROM socialaccount_socialapp a` + oidcBindingsSQL + `
 WHERE a.provider_id=$1 AND a.provider='openid_connect' AND COALESCE(o.slug,'')=$2
 AND ` + activeOIDCScopeSQL + `
 AND NOT EXISTS (SELECT 1 FROM socialaccount_socialapp other
 WHERE other.provider_id=a.provider_id AND other.id<>a.id)`

func (p *portal) oidcConfiguration(ctx context.Context, slug, provider string) (oidcApp, string, error) {
	app := oidcApp{Provider: provider, Org: slug}
	var secret string
	err := p.db.QueryRow(ctx, oidcAppSQL, provider, slug).Scan(&app.ID, &app.Client, &app.Issuer, &secret)
	app.Issuer = oidcIssuer(app.Issuer)
	return app, secret, err
}

func (p *portal) beginOrganizationOIDC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if !p.loginTransportAllowed(r) || r.ParseForm() != nil {
		http.Error(w, "Invalid sign-in request", 403)
		return
	}
	api := r.URL.Path == oidcRedirectPath
	if api && !p.validProviderForm(r) {
		http.Error(w, "Invalid provider form", http.StatusForbidden)
		return
	}
	provider := r.PostForm.Get("provider")
	if provider == "" || strings.ContainsAny(provider, "/?#\\") || !validAPIText(provider, 200) {
		http.NotFound(w, r)
		return
	}
	// A reverse proxy can represent many unrelated browsers. Keep the
	// short-lived attempt limit separate from the session-bound state.
	browser, err := r.Cookie("goodsentry_oidc_window")
	if err != nil || len(browser.Value) != 43 {
		browser = p.browserCookie(oidcRandom(), int(loginAttemptWindow/time.Second))
		browser.Name = "goodsentry_oidc_window"
		browser.Path = "/"
		http.SetCookie(w, browser)
	}
	identity := sha256.Sum256([]byte("oidc:" + browser.Value))
	if !p.sessions.allowLogin(identity, time.Now()) {
		http.Error(w, "Try again shortly", 429)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	slug := r.PathValue("loginOrg")
	if api {
		slug, err = p.providerOrganization(ctx, provider)
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	app, _, err := p.oidcConfiguration(ctx, slug, provider)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, config, err := p.discoverOIDC(ctx, app)
	if err != nil {
		http.Error(w, "Provider unavailable", 502)
		return
	}
	now := time.Now()
	p.clearOIDC(w, r)
	attempt := oidcAttempt{browserAPI: api, loginIdentity: identity, app: app, state: oidcRandom(), nonce: oidcRandom(), verifier: oauth2.GenerateVerifier(), expires: now.Add(oidcLifetime)}
	key := p.sessions.startOIDC(attempt, now)
	if key == "" {
		http.Error(w, "Try again shortly", 429)
		return
	}
	http.SetCookie(w, p.oidcCookie(key, int(oidcLifetime/time.Second)))
	target := config.AuthCodeURL(attempt.state, oidc.Nonce(attempt.nonce), oauth2.S256ChallengeOption(attempt.verifier))
	if api {
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	endpoint, _ := url.Parse(config.Endpoint.AuthURL)
	render(w, "oidc-continue", struct{ Host, URL string }{endpoint.Host, target})
}

func (p *portal) finishOrganizationOIDC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func() { http.Error(w, "Unable to sign in. Use an existing linked account or return to sign-in.", 401) }
	cookie, err := r.Cookie(oidcCookieName)
	if err != nil || !p.loginTransportAllowed(r) {
		fail()
		return
	}
	http.SetCookie(w, p.oidcCookie("", -1))
	q := r.URL.Query()
	attempt, ok := p.sessions.consumeOIDC(cookie.Value, q.Get("state"), r.PathValue("provider"), time.Now())
	if !ok || q.Has("error") || q.Get("code") == "" || len(q["code"]) != 1 || len(q["state"]) != 1 {
		fail()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	app, secret, err := p.oidcConfiguration(ctx, attempt.app.Org, attempt.app.Provider)
	if err != nil || app != attempt.app {
		fail()
		return
	}
	client := p.oidcClient(app)
	ctx = oidc.ClientContext(ctx, client)
	server, config, err := p.discoverOIDC(ctx, app)
	if err != nil {
		fail()
		return
	}
	config.ClientSecret = secret
	token, err := config.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(attempt.verifier))
	if err != nil {
		fail()
		return
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := server.VerifierContext(ctx, &oidc.Config{ClientID: app.Client}).Verify(ctx, raw)
	if err != nil || !attempt.matches(id) {
		fail()
		return
	}
	var claims struct {
		AuthorizedParty string `json:"azp"`
	}
	if id.Claims(&claims) != nil || claims.AuthorizedParty != "" && claims.AuthorizedParty != app.Client {
		fail()
		return
	}
	actor, err := p.linkedOIDCAccount(ctx, app, id.Subject)
	if (app.Org != "" || p.allowSocialSignup) && errors.Is(err, pgx.ErrNoRows) {
		if err = p.registerOIDCAccount(ctx, app, id); err == nil {
			actor, err = p.linkedOIDCAccount(ctx, app, id.Subject)
		}
	}
	if err != nil {
		fail()
		return
	}
	actor.oidc = oidcLogin{provider: app.Provider, subject: id.Subject, at: time.Now()}
	destination := "/"
	if app.Org != "" {
		destination += "?organization=" + url.QueryEscape(app.Org)
	}
	if attempt.browserAPI {
		destination = oidcFinalizePath
	}
	p.completeBrowserSignIn(w, r, actor, attempt.loginIdentity, destination)
}

// Never link by email. The stored issuer remains authoritative if a manager
// changes the provider configuration. Recheck membership after the exchange.
func (p *portal) linkedOIDCAccount(ctx context.Context, app oidcApp, subject string) (browserAccountLogin, error) {
	const query = `SELECT u.id, ` + accountSessionVersionSQL + `,m.id IS NOT NULL,
 EXISTS(SELECT 1 FROM mfa_authenticator k WHERE k.user_id=u.id AND k.type='webauthn'),
 EXISTS(SELECT 1 FROM mfa_authenticator k WHERE k.user_id=u.id AND k.type='recovery_codes')
 FROM socialaccount_socialaccount s JOIN users_user u ON u.id=s.user_id ` + accountTOTPJoinSQL + `
 JOIN socialaccount_socialapp a ON a.provider_id=s.provider AND a.id=$1
 AND a.provider='openid_connect'` + oidcBindingsSQL + `
 LEFT JOIN organizations_ext_organizationuser member ON member.organization_id=o.id AND member.user_id=u.id
 WHERE s.provider=$2 AND s.uid=$3 AND s.extra_data->'id_token'->>'iss'=$4
 AND s.extra_data->'id_token'->>'sub'=$3 AND a.client_id=$5 AND COALESCE(o.slug,'')=$6
 AND a.settings->>'server_url' IN ($4,$4::text || '/.well-known/openid-configuration')
 AND u.is_active AND ` + activeOIDCScopeSQL + `
 AND (l.social_app_id IS NULL OR member.id IS NOT NULL)`
	var actor browserAccountLogin
	var version []byte
	err := p.db.QueryRow(ctx, query, app.ID, app.Provider, subject, app.Issuer, app.Client, app.Org).Scan(&actor.accountID, &version, &actor.TOTP, &actor.WebAuthn, &actor.Recovery)
	if err != nil {
		return actor, err
	}
	if len(version) != sha256.Size {
		return actor, errors.New("invalid account session version")
	}
	actor.passwordVersion = [sha256.Size]byte(version)
	return actor, nil
}

var errOIDCURL = errors.New("invalid provider endpoint")

type oidcTransport struct{ base *http.Transport }
type oidcBody struct {
	io.Reader
	io.Closer
}

func (t oidcTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !validHTTPProbeURL(r.URL) || r.URL.Scheme != "https" {
		return nil, errOIDCURL
	}
	resp, err := t.base.RoundTrip(r)
	if err == nil {
		resp.Body = oidcBody{io.LimitReader(resp.Body, 1<<20), resp.Body}
	}
	return resp, err
}

func (p *portal) oidcClient(app oidcApp) *http.Client {
	dial := dialPublicHTTPDestination
	if origin := p.privateOIDCOrigin; origin != "" {
		issuer, err := url.Parse(app.Issuer)
		if err == nil && "https://"+issuer.Host == origin {
			dial = func(ctx context.Context, network, address string) (net.Conn, error) {
				if address == activeHTTPAuthority(issuer) {
					return (&net.Dialer{}).DialContext(ctx, network, address)
				}
				return dialPublicHTTPDestination(ctx, network, address)
			}
		}
	}
	return &http.Client{
		Timeout:       8 * time.Second,
		Transport:     oidcTransport{&http.Transport{DialContext: dial, DisableKeepAlives: true, MaxResponseHeaderBytes: 65536}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (p *portal) discoverOIDC(ctx context.Context, app oidcApp) (*oidc.Provider, oauth2.Config, error) {
	var config oauth2.Config
	server, err := oidc.NewProvider(oidc.ClientContext(ctx, p.oidcClient(app)), app.Issuer)
	if err != nil {
		return nil, config, err
	}
	config.Endpoint = server.Endpoint()
	for _, raw := range []string{config.Endpoint.AuthURL, config.Endpoint.TokenURL} {
		u, err := url.Parse(raw)
		if err != nil || !validHTTPProbeURL(u) || u.Scheme != "https" || u.Fragment != "" {
			return nil, config, errOIDCURL
		}
	}
	config.ClientID = app.Client
	config.Scopes = []string{"openid", "profile", "email"}
	config.RedirectURL = strings.TrimRight(p.publicURL.String(), "/") + "/accounts/oidc/" + url.PathEscape(app.Provider) + "/login/callback/"
	return server, config, nil
}
