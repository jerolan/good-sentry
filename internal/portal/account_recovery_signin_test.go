package portal

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestRecoverySessionKeepsCapacityUntilCommit(t *testing.T) {
	registry := newSessionRegistry()
	now := time.Now()
	pending := totpChallenge{
		actor: browserIdentity{accountID: 42}, recovery: true, expires: now.Add(totpSignInTTL),
	}
	for slot := 0; slot < maxBrowserSessions; slot++ {
		registry.sessions[fmt.Sprintf("session-%d", slot)] = browserSession{expires: now.Add(browserSessionTTL)}
	}
	token := registry.openTOTP("", pending, now)
	if err := registry.reserveRecoverySession(token, func() {}, now); !errors.Is(err, errSignInCapacity) {
		t.Fatalf("full registry returned %v", err)
	}
	if _, found := registry.getTOTP(token, now); !found {
		t.Fatal("a full registry discarded an otherwise usable challenge")
	}

	registry.remove("session-0")
	if err := registry.reserveRecoverySession(token, func() {}, now); err != nil {
		t.Fatal(err)
	}
	if ordinary := registry.create(browserIdentity{}, [32]byte{}, "", now); ordinary != "" {
		t.Fatal("an ordinary sign-in took the reserved slot")
	}
	if err := registry.reserveRecoverySession(token, func() {}, now); !errors.Is(err, errSignInCapacity) {
		t.Fatalf("second completion of the same challenge returned %v", err)
	}
	issued, active := registry.finishRecoverySession(token, "", true, now)
	if session, found := registry.get(issued, now); !active || !found || session.accountID != pending.actor.accountID {
		t.Fatal("committed recovery did not issue the reserved session")
	}
}

func TestRecoveryRollbackReleasesSessionCapacity(t *testing.T) {
	registry := newSessionRegistry()
	now := time.Now()
	pending := totpChallenge{expires: now.Add(totpSignInTTL)}
	token := registry.openTOTP("", pending, now)
	if err := registry.reserveRecoverySession(token, func() {}, now); err != nil {
		t.Fatal(err)
	}
	if issued, _ := registry.finishRecoverySession(token, "", false, now); issued != "" {
		t.Fatal("failed commit issued a browser session")
	}
	if registry.reservedSessions != 0 {
		t.Fatal("failed commit retained a reservation")
	}
}

func TestCancellingRecoveryPreventsSessionAfterCommit(t *testing.T) {
	registry := newSessionRegistry()
	now := time.Now()
	pending := totpChallenge{expires: now.Add(totpSignInTTL)}
	token := registry.openTOTP("", pending, now)
	cancelled := false
	if err := registry.reserveRecoverySession(token, func() { cancelled = true }, now); err != nil {
		t.Fatal(err)
	}
	if issued, current := registry.finishTOTP(token, "", now); issued != "" || current {
		t.Fatal("another factor finished the reserved challenge")
	}
	registry.closeTOTP(token)
	if !cancelled {
		t.Fatal("cancelling the challenge left its database operation running")
	}
	if issued, active := registry.finishRecoverySession(token, "", true, now); issued != "" || active {
		t.Fatal("cancelled recovery issued a browser session")
	}
	if registry.reservedSessions != 0 {
		t.Fatal("cancelled recovery retained a reservation")
	}
}

func TestExpiredRecoveryPreventsSessionAfterCommit(t *testing.T) {
	registry := newSessionRegistry()
	now := time.Now()
	pending := totpChallenge{expires: now.Add(totpSignInTTL)}
	token := registry.openTOTP("", pending, now)
	if err := registry.reserveRecoverySession(token, func() {}, now); err != nil {
		t.Fatal(err)
	}
	if issued, active := registry.finishRecoverySession(token, "", true, pending.expires); issued != "" || active {
		t.Fatal("expired recovery issued a browser session")
	}
	if registry.reservedSessions != 0 {
		t.Fatal("expired recovery retained a reservation")
	}
}
