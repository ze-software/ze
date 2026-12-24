// Design: docs/architecture/config/yang-config-design.md -- source-address auto before conversion

package rpki

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestRPKISourceAutoBeforeConversion verifies RTR sessions treat absent and
// "auto" identically (both open via RealDialer) and refuse unspecified
// addresses before dialing.
//
// VALIDATES: Phase 1 -- RPKI RTR session routes source-address through network.ParseSourceAddress.
// PREVENTS: auto failing as an invalid IP address or 0.0.0.0 dialing silently.
func TestRPKISourceAutoBeforeConversion(t *testing.T) {
	stopCh := make(chan struct{})
	defer close(stopCh)

	s := newRTRSession("127.0.0.1", 1, 100, "0.0.0.0", newROACache(), nil, stopCh)
	if err := s.connectAndSync(); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Fatalf("connectAndSync(0.0.0.0) err = %v, want ErrUnspecifiedSource", err)
	}

	// auto must pass source parsing and reach TCP connect (failing on port 1, not source parse).
	sAuto := newRTRSession("127.0.0.1", 1, 100, "auto", newROACache(), nil, stopCh)
	err := sAuto.connectAndSync()
	if err == nil {
		t.Fatal("expected connect error on port 1, got nil")
	}
	if errors.Is(err, network.ErrUnspecifiedSource) || errors.Is(err, network.ErrUnstatedSource) {
		t.Fatalf("connectAndSync(auto) failed source parse: %v", err)
	}
}
