package portal

import (
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

func TestOrganizationLoginBinding(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		state, app string
		after      time.Duration
		ok         bool
	}{
		{"right", "north", 0, true}, {"wrong", "north", 0, false}, {"right", "south", 0, false}, {"right", "north", time.Hour, false},
	} {
		sessions := newSessionRegistry()
		pending := oidcAttempt{app: oidcApp{Provider: "north"}, state: "right", expires: now.Add(time.Minute)}
		cookie := sessions.startOIDC(pending, now)
		if cookie == "" {
			t.Fatal("no cookie")
		}
		_, ok := sessions.consumeOIDC(cookie, tc.state, tc.app, now.Add(tc.after))
		if ok != tc.ok {
			t.Errorf("unexpected match %v", tc)
		}
		if _, ok := sessions.consumeOIDC(cookie, "right", "north", now); ok {
			t.Error("attempt reused")
		}
	}
}

func TestOIDCClaims(t *testing.T) {
	attempt := oidcAttempt{nonce: "expected", app: oidcApp{Client: "client", Issuer: "https://example.org"}}
	valid := oidc.IDToken{Nonce: "expected", Subject: "subject", Audience: []string{"client"}, Issuer: "https://example.org", IssuedAt: time.Now()}
	if !attempt.matches(&valid) {
		t.Fatal("valid claims rejected")
	}
	for _, change := range []func(*oidc.IDToken){
		func(token *oidc.IDToken) { token.Nonce = "other" },
		func(token *oidc.IDToken) { token.Subject = "" },
		func(token *oidc.IDToken) { token.Issuer = "https://other.example.org" },
		func(token *oidc.IDToken) { token.Audience = []string{"other"} },
		func(token *oidc.IDToken) { token.Audience = []string{"client", "other"} },
	} {
		token := valid
		change(&token)
		if attempt.matches(&token) {
			t.Error("unbound claims accepted")
		}
	}
}
