// Design: docs/guide/bfd.md -- Editing live
// Related: bfd.go -- applyPinned
// Related: derived_local_auth_test.go -- loadLinkTable
//
// VALIDATES: a commit that writes `local` on a single-hop-session, with the
// address Ze had derived for it, gives that entry a session of its own when a
// protocol client that pinned another address of the link holds the one they
// shared. Method: a link table with two addresses, a pinned entry and a runtime
// client on one unstarted loop, then a second apply.
// PREVENTS: the entry staying on the other client's session and sending from
// that client's address, or the commit failing.
package bfd

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
)

func TestPinningTheDerivedLocalLeavesASharedSession(t *testing.T) {
	const derived = "192.0.2.3"
	loadLinkTable(t, "eth0", derived, bgpLocalAddr.String())
	near, _ := transport.Pair(api.SingleHop, bgpLocalAddr, bgpPeerAddr)
	loop := engine.NewLoop(near, clock.RealClock{})
	state := newRuntimeState()
	state.loops[loopKey{vrf: api.DefaultVRF, mode: api.SingleHop}] = loop
	apply := func(entry map[string]any) {
		t.Helper()
		session, err := parseSingleHopSession(bgpPeerAddr.String(), entry)
		if err != nil {
			t.Fatalf("parseSingleHopSession: %v", err)
		}
		if err := state.applyPinned(&pluginConfig{enabled: true, sessions: []sessionConfig{session}}); err != nil {
			t.Fatalf("applyPinned(%v): %v", entry, err)
		}
	}

	apply(map[string]any{})
	if _, err := (&pluginService{state: state}).EnsureSession(api.SessionRequest{
		Peer: bgpPeerAddr, Local: bgpLocalAddr, Mode: api.SingleHop,
	}); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	if snap := loop.Snapshot(); len(snap) != 1 || snap[0].Refcount != 2 {
		t.Fatalf("setup: %+v, want one session at refcount 2", snap)
	}

	apply(map[string]any{"local": derived})
	locals := map[netip.Addr]int{}
	for _, session := range loop.Snapshot() {
		locals[netip.MustParseAddr(session.Local)] = session.Refcount
	}
	if len(locals) != 2 || locals[netip.MustParseAddr(derived)] != 1 || locals[bgpLocalAddr] != 1 {
		t.Errorf("sessions by local address %v, want one client on %s and one on %s", locals, derived, bgpLocalAddr)
	}
}
