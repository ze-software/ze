package reactor

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
)

// TestSendUpdateHeldTakesNoSessionMutex pins that sendUpdateHeld needs no s.mu.
// Its caller holds writeMu. While closeConn still waited for writeMu under s.mu,
// a sendUpdateHeld that waited on s.mu deadlocked against it: a prefix-limit
// teardown landed during the initial sync and the peer never ran again
// (test/plugin/prefix-teardown-reconnect-backoff.ci timed out under load).
// Nothing waits for writeMu under s.mu now (the lock hierarchy of Session,
// session_lock_order_test.go), and this pins the other half of that cycle.
//
// The test takes the two locks in that holder's position (s.mu held) and in the
// initial sync's position (writeMu held), and asks sendUpdateHeld to finish.
func TestSendUpdateHeldTakesNoSessionMutex(t *testing.T) {
	settings := NewPeerSettings(
		netip.MustParseAddr("192.0.2.1"),
		65001, 65002, 0x01020301,
	)
	session := NewSession(settings)

	session.holdWrites()
	defer session.releaseWrites()

	// The position closeConn had: a holder of s.mu that next wants writeMu.
	session.mu.Lock()
	defer session.mu.Unlock()

	done := make(chan error, 1)
	go func() {
		done <- session.sendUpdateHeld(&message.Update{})
	}()

	select {
	case err := <-done:
		// The session never reached Established, so the answer is the refusal.
		if !errors.Is(err, ErrInvalidState) {
			t.Fatalf("sendUpdateHeld = %v, want ErrInvalidState", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("sendUpdateHeld blocked on s.mu while its caller held writeMu")
	}
}
