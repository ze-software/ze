// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address

package rpki

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestRPKISourceAutoBeforeConversion verifies RTR sessions refuse empty,
// unspecified, and unresolved listener sources without dialing, and accept
// "auto" to reach TCP connect.
//
// VALIDATES: Phase 3 / AC-3, AC-26, AC-28 -- absent source-address never dials silently.
// PREVENTS: an unstated source opening an RTR socket from an OS-chosen address.
func TestRPKISourceAutoBeforeConversion(t *testing.T) {
	stopCh := make(chan struct{})
	defer close(stopCh)

	for _, tc := range []struct {
		name string
		src  string
		want error
	}{
		{name: "empty", src: "", want: network.ErrUnstatedSource},
		{name: "unspecified", src: "0.0.0.0", want: network.ErrUnspecifiedSource},
		{name: "listener", src: "listener", want: network.ErrListenerSourceUnresolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newRTRSession("127.0.0.1", 1, 100, tc.src, newROACache(), nil, stopCh)
			if err := s.connectAndSync(); !errors.Is(err, tc.want) {
				t.Fatalf("connectAndSync(%q) err = %v, want %v", tc.src, err, tc.want)
			}
		})
	}

	// auto must pass source parsing and reach TCP connect (failing on port 1, not source parse).
	sAuto := newRTRSession("127.0.0.1", 1, 100, "auto", newROACache(), nil, stopCh)
	err := sAuto.connectAndSync()
	if err == nil {
		t.Fatal("expected connect error on port 1, got nil")
	}
	if errors.Is(err, network.ErrUnspecifiedSource) || errors.Is(err, network.ErrUnstatedSource) || errors.Is(err, network.ErrListenerSourceUnresolved) {
		t.Fatalf("connectAndSync(auto) failed source parse: %v", err)
	}
}
