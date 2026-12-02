package portal

import (
	"context"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

func TestSecurityKeyRegistrationEndsWithBrowserSession(t *testing.T) {
	now := time.Now()
	sessions := newSessionRegistry()
	actor := browserIdentity{accountID: 19}
	token := sessions.create(actor, [32]byte{}, "", now)
	ceremony := &webauthn.SessionData{Expires: now.Add(time.Minute)}
	if !sessions.setKeyRegistration(token, actor, ceremony, now) {
		t.Fatal("registration options were unavailable in a live session")
	}
	ctx, registration := sessions.claimKeyRegistration(context.Background(), token, actor, now)
	if registration == nil || ctx.Err() != nil {
		t.Fatal("registration could not start in a live session")
	}
	if deadline, ok := ctx.Deadline(); !ok || !deadline.Equal(ceremony.Expires) {
		t.Fatal("registration lifetime did not match its challenge")
	}
	if _, second := sessions.claimKeyRegistration(context.Background(), token, actor, now); second != nil {
		t.Fatal("a second request claimed the same registration")
	}
	sessions.remove(token)
	if ctx.Err() != context.Canceled {
		t.Fatal("sign-out did not cancel pending registration")
	}
	sessions.finishKeyRegistration(token, registration)
	if _, later := sessions.claimKeyRegistration(context.Background(), token, actor, now); later != nil {
		t.Fatal("registration survived sign-out")
	}
}
