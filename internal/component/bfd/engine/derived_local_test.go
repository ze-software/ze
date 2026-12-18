// Design: docs/architecture/bfd.md -- one session per neighbor, whatever asks for it
// Related: session_join_test.go -- the joins that need no link table
//
// VALIDATES: a local address api.SessionRequest.Canonical chose from the link
// table never tells a client apart from one that pinned another address of the
// same link. The two share one session (RFC 5882 Section 4.4, RFC 5881 Section
// 3), which sends from the pinned address and takes a first packet sent to
// either. Method: requests go through Canonical over one link holding three
// addresses in the peer's prefix, then into Loop.EnsureSession.
// PREVENTS: the choice being read as a pin, which opened a second session to
// the neighbor and gave a client with another authentication a session instead
// of the refusal (TestRFC5882AuthJoinDifferentAuthRefused, 2026-12-17).
package engine

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
)

const (
	derivedPeer   = "172.30.0.10"
	derivedLocal  = "172.30.0.2"
	pinnedLocal   = "172.30.0.3"
	pinnedLocal2  = "172.30.0.4"
	derivedDevice = "eth0"
)

// onSharedLink canonicalizes a request over eth0, which holds derivedLocal,
// pinnedLocal and pinnedLocal2 in that order, so an unset local address is
// derived as derivedLocal.
func onSharedLink(local string) api.SessionRequest {
	link := api.Link{Name: derivedDevice, VRF: api.DefaultVRF}
	for _, addr := range []string{derivedLocal, pinnedLocal, pinnedLocal2} {
		link.Addrs = append(link.Addrs, api.LinkAddress{
			Addr: netip.MustParseAddr(addr), Prefix: netip.MustParsePrefix("172.30.0.0/24"),
		})
	}
	return singleHop(derivedPeer, local, "").Canonical(api.Topology{Links: []api.Link{link}})
}

// sentFrom answers the source address of the next Control packet of the loop's
// only session.
func sentFrom(t *testing.T, l *Loop, ct *captureTransport) netip.Addr {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.sessions) != 1 {
		t.Fatalf("loop holds %d sessions, want 1", len(l.sessions))
	}
	ct.sent = false
	for _, entry := range l.sessions {
		l.sendLocked(entry, entry.machine.Build())
	}
	if !ct.sent {
		t.Fatal("the session sent no packet")
	}
	return ct.last.Local
}

// TestDerivedLocalSharesThePinnedSession: whichever client comes first, the
// loop holds one session at refcount 2 and sends from the pinned address, the
// one the pinned client's neighbor expects.
func TestDerivedLocalSharesThePinnedSession(t *testing.T) {
	unpinned, pinned := onSharedLink(""), onSharedLink(pinnedLocal)
	if unpinned.Local != netip.MustParseAddr(derivedLocal) {
		t.Fatalf("setup: derived local = %v, want %s", unpinned.Local, derivedLocal)
	}
	for name, order := range map[string][]api.SessionRequest{
		"pinned first":   {pinned, unpinned},
		"unpinned first": {unpinned, pinned},
	} {
		t.Run(name, func(t *testing.T) {
			ct := &captureTransport{}
			l := NewLoop(ct, &steppedClock{now: time.Unix(1_000_000, 0)})
			snap := ensureAll(t, l, order...)
			if len(snap) != 1 || snap[0].Refcount != 2 {
				t.Fatalf("refcounts %v, want one session at 2", refcounts(snap))
			}
			if got := sentFrom(t, l, ct); got != pinned.Local {
				t.Errorf("packet source = %v, want the pinned %v", got, pinned.Local)
			}
		})
	}
}

// TestDerivedLocalRefusesAnotherAuthentication: the join is also what refuses a
// client whose authentication differs, so neither order opens a second session.
func TestDerivedLocalRefusesAnotherAuthentication(t *testing.T) {
	unpinned, pinned := onSharedLink(""), onSharedLink(pinnedLocal)
	pinned.Auth = &api.AuthSettings{Type: packet.AuthTypeKeyedSHA1, KeyID: 7, Secret: []byte("JOIN-SECRET")}
	for name, order := range map[string][2]api.SessionRequest{
		"authenticated first":   {pinned, unpinned},
		"unauthenticated first": {unpinned, pinned},
	} {
		t.Run(name, func(t *testing.T) {
			l := joinLoop(api.SingleHop)
			if _, err := l.EnsureSession(order[0]); err != nil {
				t.Fatalf("EnsureSession first: %v", err)
			}
			if _, err := l.EnsureSession(order[1]); !errors.Is(err, ErrAuthMismatch) {
				t.Fatalf("EnsureSession second: err %v, want ErrAuthMismatch", err)
			}
			if n := len(l.Snapshot()); n != 1 {
				t.Errorf("loop holds %d sessions, want 1", n)
			}
		})
	}
}

// TestDerivedLocalTakesAFirstPacketToThePinnedAddress is RFC 5881 Section 3:
// "any BFD packet from the remote machine with a zero value of Your
// Discriminator MUST be associated with the session bound to the remote
// system, interface, and protocol." The session was created on the derived
// address, and the packet goes to the one a later client pinned. Removing the
// session then leaves no first-packet index behind.
func TestDerivedLocalTakesAFirstPacketToThePinnedAddress(t *testing.T) {
	unpinned, pinned := onSharedLink(""), onSharedLink(pinnedLocal)

	l := joinLoop(api.SingleHop)
	ensureAll(t, l, unpinned, pinned)
	l.handleInbound(firstPacketFrom(peerMyDiscr, pinnedLocal))
	if got := machineFor(t, l, unpinned.NamedKey()).RemoteDiscriminator(); got != peerMyDiscr {
		t.Errorf("RemoteDiscriminator = %#x, want the peer's %#x", got, peerMyDiscr)
	}

	removed := joinLoop(api.SingleHop)
	h, err := removed.EnsureSession(unpinned)
	if err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	if err := removed.ReleaseSession(h); err != nil {
		t.Fatalf("ReleaseSession: %v", err)
	}
	if n := len(removed.byKey); n != 0 {
		t.Errorf("%d first-packet indexes left after the session was removed, want 0", n)
	}
}

// TestDerivedLocalNarrowsOnlyWhileAPinHolds: two pinned addresses stay two
// sessions while both clients hold them, and a pin leaves with its client, so
// the session sends from the derived address again and the next pinned client
// joins it.
func TestDerivedLocalNarrowsOnlyWhileAPinHolds(t *testing.T) {
	unpinned := onSharedLink("")
	pinned, elsewhere := onSharedLink(pinnedLocal), onSharedLink(pinnedLocal2)

	if snap := ensureAll(t, joinLoop(api.SingleHop), unpinned, pinned, elsewhere); len(snap) != 2 {
		t.Fatalf("two pinned addresses: %d sessions, want 2 (refcounts %v)", len(snap), refcounts(snap))
	}

	ct := &captureTransport{}
	l := NewLoop(ct, &steppedClock{now: time.Unix(1_000_000, 0)})
	if _, err := l.EnsureSession(unpinned); err != nil {
		t.Fatalf("EnsureSession unpinned: %v", err)
	}
	h, err := l.EnsureSession(pinned)
	if err != nil {
		t.Fatalf("EnsureSession pinned: %v", err)
	}
	if err := l.ReleaseSession(h); err != nil {
		t.Fatalf("ReleaseSession pinned: %v", err)
	}
	if got := sentFrom(t, l, ct); got != unpinned.Local {
		t.Errorf("packet source after the pin left = %v, want the derived %v", got, unpinned.Local)
	}
	if snap := ensureAll(t, l, elsewhere); len(snap) != 1 {
		t.Errorf("next pinned client: %d sessions, want 1 (refcounts %v)", len(snap), refcounts(snap))
	}
}

// TestEditPinningTheDerivedLocalNarrowsTheSession: an operator who writes the
// address Canonical had derived edits the client under the same key, and from
// then on a client pinned to another address is told apart.
func TestEditPinningTheDerivedLocalNarrowsTheSession(t *testing.T) {
	l := joinLoop(api.SingleHop)
	h, err := l.EnsureSession(onSharedLink(""))
	if err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	if err := l.UpdateSession(h, onSharedLink(derivedLocal)); err != nil {
		t.Fatalf("UpdateSession: %v", err)
	}
	if snap := ensureAll(t, l, onSharedLink(pinnedLocal)); len(snap) != 2 {
		t.Errorf("after the edit: %d sessions, want 2 (refcounts %v)", len(snap), refcounts(snap))
	}
}

// TestUnpinnedMultiHopSessionSendsFromTheJoiningPin: a multi-hop session opened
// with no local address sends from the address a later client pins, for as long
// as that client holds it (RFC 5883 Section 4.1).
func TestUnpinnedMultiHopSessionSendsFromTheJoiningPin(t *testing.T) {
	ct := &captureTransport{}
	l := NewLoop(ct, &steppedClock{now: time.Unix(1_000_000, 0)})
	if _, err := l.EnsureSession(multiHop("203.0.113.9", "")); err != nil {
		t.Fatalf("EnsureSession unpinned: %v", err)
	}
	h, err := l.EnsureSession(multiHop("203.0.113.9", pinnedLocal))
	if err != nil {
		t.Fatalf("EnsureSession pinned: %v", err)
	}
	if got := sentFrom(t, l, ct); got != netip.MustParseAddr(pinnedLocal) {
		t.Errorf("packet source = %v, want the pinned %s", got, pinnedLocal)
	}
	if err := l.ReleaseSession(h); err != nil {
		t.Fatalf("ReleaseSession pinned: %v", err)
	}
	if got := sentFrom(t, l, ct); got.IsValid() {
		t.Errorf("packet source after the pin left = %v, want none (the kernel chooses)", got)
	}
}
