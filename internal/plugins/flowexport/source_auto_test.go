// Design: docs/architecture/config/yang-config-design.md -- source-address auto before conversion

package flowexport

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestFlowExportSourceAutoBeforeConversion verifies flow export treats absent
// and "auto" identically and refuses unspecified addresses and "listener".
//
// VALIDATES: Phase 1 -- flow export opens UDP sockets through network.DialUDP.
// PREVENTS: auto failing as an invalid IP address or 0.0.0.0 binding silently.
func TestFlowExportSourceAutoBeforeConversion(t *testing.T) {
	for _, raw := range []string{"", "auto"} {
		sender, err := NewSender("127.0.0.1", 6343, raw, DatagramSizeDefault)
		if err != nil {
			t.Fatalf("NewSender(%q): %v", raw, err)
		}
		if err := sender.Close(); err != nil {
			t.Fatalf("Close(%q): %v", raw, err)
		}
	}
	if _, err := NewSender("127.0.0.1", 6343, "0.0.0.0", DatagramSizeDefault); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Fatalf("NewSender(0.0.0.0) err = %v, want ErrUnspecifiedSource", err)
	}
	if _, err := NewSender("127.0.0.1", 6343, "listener", DatagramSizeDefault); !errors.Is(err, network.ErrListenerSourceUnresolved) {
		t.Fatalf("NewSender(listener) err = %v, want ErrListenerSourceUnresolved", err)
	}
}
