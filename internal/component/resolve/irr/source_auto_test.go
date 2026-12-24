// Design: docs/architecture/config/yang-config-design.md -- source-address auto before conversion

package irr

import (
	"context"
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestSourceAutoBeforeConversion verifies IRR treats an absent source-address
// and explicit "auto" identically (both reach the server), while refusing
// unspecified addresses before opening a socket.
//
// VALIDATES: Phase 1 -- IRR reader routes source-address through network.ParseSourceAddress.
// PREVENTS: auto failing as an invalid IP address or 0.0.0.0 dialing silently.
func TestSourceAutoBeforeConversion(t *testing.T) {
	addr, cleanup := fakeIRRServer(t, handleASSetQuery)
	defer cleanup()

	for _, src := range []string{"", "auto"} {
		c := NewIRR(addr)
		c.SetSourceAddress(src)
		if _, err := c.query(context.Background(), "!iAS-EMPTY\n"); err != nil {
			t.Errorf("source %q failed to reach server: %v", src, err)
		}
	}

	c := NewIRR(addr)
	c.SetSourceAddress("0.0.0.0")
	if _, err := c.query(context.Background(), "!iAS-EMPTY\n"); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Errorf("source 0.0.0.0 err = %v, want ErrUnspecifiedSource", err)
	}
}
