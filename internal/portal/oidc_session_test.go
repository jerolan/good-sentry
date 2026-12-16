package portal

import (
	"testing"
	"time"
)

func TestOIDCIdentitySurvivesSecondFactorOnlyForItsOwnSession(t *testing.T) {
	now := time.Now()
	actor := browserIdentity{accountID: 42}
	login := oidcLogin{provider: "team", subject: "member", at: now}
	for _, method := range []string{"totp", "recovery"} {
		t.Run(method, func(t *testing.T) {
			registry := newSessionRegistry()
			pending := totpChallenge{actor: actor, oidc: login, totp: true, recovery: true, expires: now.Add(totpSignInTTL)}
			challenge := registry.openTOTP("", pending, now)
			later := now.Add(time.Second)
			var token string
			if method == "totp" {
				token, _ = registry.finishTOTP(challenge, "", later)
			} else {
				if err := registry.reserveRecoverySession(challenge, func() {}, later); err != nil {
					t.Fatal(err)
				}
				token, _ = registry.finishFactorSession(challenge, "", true, later)
			}
			registry.recordLoginFactor(token, pending, method, 7)
			if session, ok := registry.get(token, later); !ok || session.factorID != 7 || session.oidc != login || !session.passwordAt.IsZero() {
				t.Fatal("session lost its original OIDC login or reported a password")
			}
			next := registry.createPasswordSession(actor, [32]byte{}, token, later)
			if session, ok := registry.get(next, later); !ok || session.oidc != (oidcLogin{}) {
				t.Fatal("password login inherited a prior OIDC identity")
			}
		})
	}
}
