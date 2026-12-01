package portal

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"
)

func TestTOTPEnrollmentOnlyUpgradesPreexistingLiveSessions(t *testing.T) {
	registry := newSessionRegistry()
	now := time.Now()
	actor := browserIdentity{accountID: 42, passwordVersion: sha256.Sum256([]byte("previous"))}
	other := browserIdentity{accountID: 43}
	var loginIdentity [sha256.Size]byte
	owner := registry.create(actor, loginIdentity, "", now)
	control := registry.create(actor, loginIdentity, "", now)
	closed := registry.create(actor, loginIdentity, "", now)
	isolated := registry.create(other, loginIdentity, "", now)
	first := registry.replaceTOTPPreview(owner, actor, now)
	latest := registry.replaceTOTPPreview(owner, actor, now)
	if first == "" || latest == "" || latest == first {
		t.Fatal("the active browser did not receive a refreshed preview")
	}
	if _, claimed := registry.claimTOTPPreview(owner, actor, first, now); claimed {
		t.Fatal("a replaced preview was still accepted")
	}
	if _, claimed := registry.claimTOTPPreview(control, actor, latest, now); claimed {
		t.Fatal("the preview was accepted in a different browser")
	}
	snapshot, claimed := registry.claimTOTPPreview(owner, actor, latest, now)
	if !claimed {
		t.Fatal("the active browser could not use the current preview")
	}

	registry.remove(closed)
	late := registry.create(actor, loginIdentity, "", now)
	enrolledVersion := sha256.Sum256([]byte("enrolled"))
	registry.updateTOTPEnrollmentSessions(snapshot, actor, enrolledVersion, now)
	for _, token := range []string{owner, control} {
		if session, present := registry.get(token, now); !present || session.passwordVersion != enrolledVersion {
			t.Fatal("an existing live session lost access")
		}
	}
	if _, present := registry.get(closed, now); present {
		t.Fatal("activation recreated a signed-out session")
	}
	if session, present := registry.get(late, now); !present || session.passwordVersion != actor.passwordVersion {
		t.Fatal("activation upgraded a session created after authorization")
	}
	if session, present := registry.get(isolated, now); !present || session.browserIdentity != other {
		t.Fatal("activation changed the independent account")
	}
	if registry.getTOTPPreview(owner) != "" {
		t.Fatal("activation retained the used preview")
	}
}

func TestTOTPEnrollmentProtectsSessionsFromStaleValidation(t *testing.T) {
	registry := newSessionRegistry()
	now := time.Now()
	actor := browserIdentity{accountID: 42}
	owner := registry.create(actor, [sha256.Size]byte{}, "", now)
	control := registry.create(actor, [sha256.Size]byte{}, "", now)
	preview := registry.replaceTOTPPreview(owner, actor, now)
	snapshot, claimed := registry.claimTOTPPreview(owner, actor, preview, now)
	if !claimed {
		t.Fatal("active preview was unavailable")
	}
	registry.discardStaleAccountSession(control, actor)
	if _, present := registry.get(control, now); !present {
		t.Fatal("in-flight activation lost the previously live session")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result := make(chan bool, 1)
	newVersion := sha256.Sum256([]byte("enrolled"))
	go func() {
		refreshed, ok := registry.refreshAfterTOTPEnrollment(ctx, control, actor)
		result <- ok && refreshed.passwordVersion == newVersion
	}()
	registry.updateTOTPEnrollmentSessions(snapshot, actor, newVersion, now)
	if !<-result {
		t.Fatal("stale validation could not retry with the enrolled version")
	}
	registry.discardStaleAccountSession(control, actor)
	if _, present := registry.get(control, now); !present {
		t.Fatal("a stale validation discarded the upgraded session")
	}
}

func TestExpiredSessionDropsTOTPPreview(t *testing.T) {
	registry := newSessionRegistry()
	now := time.Now()
	actor := browserIdentity{accountID: 42}
	token := registry.create(actor, [sha256.Size]byte{}, "", now)
	if preview := registry.replaceTOTPPreview(token, actor, now); preview == "" {
		t.Fatal("active session had no setup preview")
	}
	registry.sweepExpired(now.Add(browserSessionTTL))
	if registry.getTOTPPreview(token) != "" {
		t.Fatal("expired session retained its setup preview")
	}
}
