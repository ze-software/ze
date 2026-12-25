// Design: docs/architecture/resolve.md
package irr

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// VALIDATES: AC-2(c) -- NewIRR refuses an empty or whitespace-only server
// instead of falling back to a built-in whois host.
// PREVENTS: a caller passing an empty config leaf silently contacting
// whois.radb.net.
func TestEmptyServerIsRefused(t *testing.T) {
	for _, input := range []string{"", "   ", "\t\n"} {
		c, err := NewIRR(input)
		if err == nil {
			t.Errorf("NewIRR(%q) = %+v, want error", input, c)
			continue
		}
		if !errors.Is(err, ErrEmptyServer) {
			t.Errorf("NewIRR(%q) error = %v, want ErrEmptyServer", input, err)
		}
		if !strings.Contains(err.Error(), "set system irr server "+SuggestedWhoisServer) {
			t.Errorf("NewIRR(%q) error = %q, want fix line naming %s", input, err.Error(), SuggestedWhoisServer)
		}
	}
}

// VALIDATES: AC-27 -- an IRR client whose source-address is unset or
// unspecified ("0.0.0.0") refuses the query without opening a socket to the
// server (returning network.ErrUnspecifiedSource for "0.0.0.0"), while an
// explicit "auto" source-address succeeds through (*IRR).query.
// PREVENTS: a silent fallback to OS-chosen source address when system irr
// source-address is omitted, 0.0.0.0 dialing silently, or "auto" failing as an
// invalid IP address.
func TestIRRClientWithoutSourceOpensNoSocket(t *testing.T) {
	var accepted atomic.Int32
	addr, cleanup := fakeIRRServer(t, func(conn net.Conn) {
		accepted.Add(1)
		handleASSetQuery(conn)
	})
	defer cleanup()

	c, err := NewIRR(addr)
	if err != nil {
		t.Fatalf("NewIRR: %v", err)
	}

	if _, err := c.LookupPrefixes(context.Background(), "AS-TEST"); err == nil {
		t.Fatal("LookupPrefixes without source-address succeeded, want error")
	}
	if _, err := c.ResolveASSet(context.Background(), "AS-TEST"); err == nil {
		t.Fatal("ResolveASSet without source-address succeeded, want error")
	}
	if got := accepted.Load(); got != 0 {
		t.Fatalf("server accepted %d connection(s) with empty source-address, want 0", got)
	}

	// Unspecified source-address must return ErrUnspecifiedSource without opening a socket.
	c.SetSourceAddress("0.0.0.0")
	if _, err := c.query(context.Background(), "!iAS-EMPTY\n"); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Errorf("source 0.0.0.0 err = %v, want ErrUnspecifiedSource", err)
	}
	if got := accepted.Load(); got != 0 {
		t.Fatalf("server accepted %d connection(s) with 0.0.0.0 source-address, want 0", got)
	}

	// Explicit "auto" source-address routes through ParseSourceAddress and reaches the server.
	c.SetSourceAddress("auto")
	if _, err := c.query(context.Background(), "!iAS-EMPTY\n"); err != nil {
		t.Errorf("source %q failed to reach server: %v", "auto", err)
	}
	if got := accepted.Load(); got != 1 {
		t.Fatalf("server accepted %d connection(s) with explicit auto, want 1", got)
	}
}
