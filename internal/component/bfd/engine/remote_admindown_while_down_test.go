// Design: docs/architecture/bfd.md -- what a state change tells a client.
// Related: loop.go -- handleInbound
// Related: engine.go -- publishRemoteAdminDownLocked, makeNotify
// RFC: standards/rfc/short/rfc5882.md -- Section 4.1
package engine

import (
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/core/clock"
)

// queued takes every change waiting on sub. handleInbound publishes before it
// returns, so nothing arrives later.
func queued(sub <-chan api.StateChange) []api.StateChange {
	var changes []api.StateChange
	for len(sub) > 0 {
		changes = append(changes, <-sub)
	}
	return changes
}

// TestRemoteAdminDownWhileDownIsPublished sends a neighbor's AdminDown to a
// session that is already Down, so that no local state changes.
//
// RFC 5882 Section 4.1: "If the session state on either the local or remote
// system (if known) is AdminDown, BFD has been administratively disabled, and
// the establishment of a control protocol adjacency MUST be allowed."
//
// VALIDATES: the first AdminDown publishes one Down with RemoteAdminDown and the
// When of the snapshot, and records no transition. A second one publishes
// nothing. A plain Down from the neighbor then publishes Init without the flag.
// PREVENTS: a client that waits for BFD never learning that BFD is off.
// MUTATION: drop the publishRemoteAdminDownLocked call, or its remoteBefore test.
func TestRemoteAdminDownWhileDownIsPublished(t *testing.T) {
	l := NewLoop(&captureTransport{}, clock.RealClock{})
	req := reqFor(addrB, addrA)
	h, err := l.EnsureSession(req)
	if err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	key := req.Key()
	sub := h.Subscribe()
	opening := queued(sub)
	if len(opening) != 1 || !opening[0].Initial || opening[0].State != packet.StateDown {
		t.Fatalf("snapshot = %+v, want one Initial Down", opening)
	}
	discr := machineFor(t, l, key).LocalDiscriminator()
	receive := func(state packet.State) []api.StateChange {
		l.handleInbound(inboundControlState(key.Peer, key.Local, key.Interface, discr, state))
		return queued(sub)
	}

	got := receive(packet.StateAdminDown)
	if len(got) != 1 {
		t.Fatalf("the first AdminDown published %d changes, want 1: %+v", len(got), got)
	}
	if got[0].State != packet.StateDown || !got[0].RemoteAdminDown || got[0].Initial {
		t.Fatalf("change = %+v, want a Down with RemoteAdminDown that is not Initial", got[0])
	}
	if !got[0].When.Equal(opening[0].When) {
		t.Fatalf("When = %v, want %v: the session did not enter Down again", got[0].When, opening[0].When)
	}
	l.mu.Lock()
	recorded := len(l.sessions[key].transitions)
	l.mu.Unlock()
	if recorded != 0 {
		t.Fatalf("transitions recorded = %d, want 0", recorded)
	}

	if got = receive(packet.StateAdminDown); len(got) != 0 {
		t.Fatalf("a repeated AdminDown published %+v, want nothing", got)
	}
	got = receive(packet.StateDown)
	if len(got) != 1 || got[0].State != packet.StateInit || got[0].RemoteAdminDown {
		t.Fatalf("after a plain Down: %+v, want one Init without RemoteAdminDown", got)
	}
}

// TestRemoteAdminDownFromUpIsPublishedOnce is the case makeNotify covers.
//
// VALIDATES: a neighbor's AdminDown in Up publishes one Down, with the flag.
// PREVENTS: the same AdminDown reaching the clients twice.
// MUTATION: drop the stateBefore test in handleInbound.
func TestRemoteAdminDownFromUpIsPublishedOnce(t *testing.T) {
	l, key, m, sub := upSessionWithSubscriber(t)
	queued(sub)
	l.handleInbound(inboundControlState(key.Peer, key.Local, key.Interface, m.LocalDiscriminator(), packet.StateAdminDown))
	got := queued(sub)
	if len(got) != 1 || got[0].State != packet.StateDown || !got[0].RemoteAdminDown {
		t.Fatalf("changes = %+v, want one Down with RemoteAdminDown", got)
	}
}
