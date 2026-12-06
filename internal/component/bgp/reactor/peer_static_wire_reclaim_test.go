// Design: docs/architecture/behavior/peer-lifecycle.md -- session teardown releases staticWire references.
// Related: peer_static_wire.go -- Peer.clearStaticWire.
// Related: peer_run.go -- runOnce teardown defer.
package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestClearStaticWireDropsMatchingSessionOnly verifies clearStaticWire clears
// staticWire when it names the ended session and leaves a successor untouched.
//
// VALIDATES: clearStaticWire zeros staticWire.session, routes, and nextHops for
// the matching session while ignoring a stale call for a different session.
// PREVENTS: Disconnected peers pinning dead *Session objects, or a stale
// teardown clearing a newer session's staticWire record.
func TestClearStaticWireDropsMatchingSessionOnly(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)
	s1 := NewSession(settings)
	s2 := NewSession(settings)

	route := staticRouteAt("10.0.0.0/24", "192.0.2.254")
	peer.staticMu.Lock()
	peer.staticWire = staticWireSet{
		session:  s1,
		routes:   []StaticRoute{route},
		nextHops: map[string]netip.Addr{route.RouteKey(): netip.MustParseAddr("192.0.2.254")},
	}
	peer.staticMu.Unlock()

	// Clearing a different session leaves s1's record intact.
	peer.clearStaticWire(s2)
	peer.staticMu.Lock()
	assert.Same(t, s1, peer.staticWire.session)
	assert.Len(t, peer.staticWire.routes, 1)
	peer.staticMu.Unlock()

	// Clearing s1 drops session, routes, and nextHops.
	peer.clearStaticWire(s1)
	peer.staticMu.Lock()
	assert.Nil(t, peer.staticWire.session)
	assert.Nil(t, peer.staticWire.routes)
	assert.Nil(t, peer.staticWire.nextHops)
	peer.staticMu.Unlock()
}

// TestRunOnceClearsStaticWireOnTeardown verifies that Peer.runOnce clears
// p.staticWire when an established session disconnects.
//
// VALIDATES: After a real established session receives Cease and runOnce exits,
// Peer.staticWire holds no *Session pointer, static route slice, or next-hop map.
// PREVENTS: Dead *Session structs (and their per-session prefix sets and buffers)
// remaining pinned by Peer.staticWire after peer disconnect.
func TestRunOnceClearsStaticWireOnTeardown(t *testing.T) {
	n, clk := startSyncJoinNeighbor(t)

	conn := n.accept(t)
	n.establish(t, conn, 90)
	awaitSessionsEstablished(t, n.peer, 1)

	// Wait for sendInitialRoutes to record p.staticWire for the live session.
	require.Eventually(t, func() bool {
		n.peer.staticMu.Lock()
		defer n.peer.staticMu.Unlock()
		return n.peer.staticWire.session != nil
	}, 5*time.Second, time.Millisecond, "initial sync never recorded staticWire.session")

	// End the session from the far side and wait for runOnce to finish teardown.
	backoffCease(t, conn)
	clk.awaitWait(t)

	n.peer.staticMu.Lock()
	assert.Nil(t, n.peer.staticWire.session, "runOnce teardown must clear staticWire.session")
	assert.Nil(t, n.peer.staticWire.routes, "runOnce teardown must clear staticWire.routes")
	assert.Nil(t, n.peer.staticWire.nextHops, "runOnce teardown must clear staticWire.nextHops")
	n.peer.staticMu.Unlock()
}
