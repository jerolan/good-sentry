package portal

import (
	"context"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

func TestPasskeySignInReplacementCancelsClaim(t *testing.T) {
	now := time.Now()
	registry := newSessionRegistry()
	actor := browserIdentity{accountID: 27}
	ceremony := &webauthn.SessionData{Expires: now.Add(time.Minute)}
	firstToken := registry.openPasskeySignIn("", ceremony, now)
	ctx, first := registry.claimPasskeySignIn(context.Background(), firstToken, now)
	if first == nil || ctx.Err() != nil {
		t.Fatal("fresh passkey ceremony was unavailable")
	}
	if _, second := registry.claimPasskeySignIn(context.Background(), firstToken, now); second != nil {
		t.Fatal("two submissions claimed the same ceremony")
	}
	if err := registry.reservePasskeySession(firstToken, first, now); err != nil {
		t.Fatal(err)
	}

	replacement := registry.openPasskeySignIn(firstToken, ceremony, now)
	if ctx.Err() != context.Canceled {
		t.Fatal("replacing the ceremony did not cancel its outstanding verification")
	}
	if token := registry.finishPasskeySession(firstToken, "", first, actor, true, now); token != "" {
		t.Fatal("a replaced ceremony issued a browser session")
	}
	_, pending := registry.claimPasskeySignIn(context.Background(), replacement, now)
	if pending == nil {
		t.Fatal("stale completion removed the replacement ceremony")
	}
	defer registry.closePasskeySignIn(replacement, pending)
	if err := registry.reservePasskeySession(replacement, pending, now); err != nil {
		t.Fatal(err)
	}
	token := registry.finishPasskeySession(replacement, "", pending, actor, true, now)
	session, ok := registry.get(token, now)
	if !ok || session.browserIdentity != actor {
		t.Fatal("verified passkey did not issue a session for the owner")
	}
}
