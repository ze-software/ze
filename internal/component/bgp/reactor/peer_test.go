package reactor

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

func mustParseAddr(s string) netip.Addr {
	return netip.MustParseAddr(s)
}

// freePort returns a port from the OS ephemeral range for tests that need to bind listeners.
func freePort(t *testing.T) int {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("freePort: unexpected address type")
	}
	port := addr.Port
	if err := ln.Close(); err != nil {
		t.Fatalf("freePort close: %v", err)
	}
	return port
}

// testRoute creates a valid route for testing.
func testRoute(prefixStr string) *rib.Route {
	prefix := netip.MustParsePrefix(prefixStr)
	fam := family.IPv4Unicast
	n := nlri.NewINET(fam, prefix, 0, false)
	return rib.NewRouteWithASPath(n, netip.MustParseAddr("10.0.0.1"), nil, nil)
}

// TestPeerNew verifies Peer creation with correct initial state.
//
// VALIDATES: Peer starts in stopped state with nil session.
//
// PREVENTS: Peer starting automatically or with invalid state.
func TestPeerNew(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)

	peer := NewPeer(settings)

	require.NotNil(t, peer, "NewPeer must return non-nil")
	require.Equal(t, PeerStateStopped, peer.State(), "initial state must be Stopped")
	require.Equal(t, settings, peer.Settings(), "Settings() must return peer settings")
}

// TestPeerStartStop verifies basic start/stop lifecycle.
//
// VALIDATES: Peer can be started and stopped cleanly.
//
// PREVENTS: Resource leaks or goroutine leaks on stop.
func TestPeerStartStop(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	settings.Port = 0 // Invalid port to prevent actual connection

	peer := NewPeer(settings)

	// Start peer
	peer.Start()

	require.Eventually(t, func() bool {
		return peer.State() != PeerStateStopped
	}, time.Second, time.Millisecond, "state should change after Start")

	// Stop peer
	peer.Stop()

	// Wait for stop
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = peer.Wait(ctx)

	require.Equal(t, PeerStateStopped, peer.State(), "state must be Stopped after Stop")
}

// TestPeerReconnect verifies reconnection logic with backoff.
//
// VALIDATES: Peer attempts reconnection after connection failure.
//
// PREVENTS: Peer giving up after first failure or flooding with
// connection attempts without backoff.
func TestPeerReconnect(t *testing.T) {
	// Use a listener that immediately closes connections
	listener, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // Test code
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()

	addr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok, "expected TCPAddr")

	var connectCount atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			connectCount.Add(1)
			_ = conn.Close() // Immediately close to trigger reconnect
		}
	}()

	settings := NewPeerSettings(
		mustParseAddr("127.0.0.1"),
		65000, 65001, 0x01010101,
	)
	settings.Port = uint16(addr.Port) //nolint:gosec // Port fits in uint16

	peer := NewPeer(settings)
	peer.setReconnectDelay(10*time.Millisecond, 50*time.Millisecond)

	peer.Start()

	// Wait for multiple reconnect attempts
	require.Eventually(t, func() bool {
		return connectCount.Load() >= 2
	}, time.Second, time.Millisecond, "peer should reconnect at least twice")

	peer.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = peer.Wait(ctx)
}

// TestPeerContextCancellation verifies peer stops on context cancellation.
//
// VALIDATES: Peer respects context cancellation for clean shutdown.
//
// PREVENTS: Orphaned goroutines when parent context is canceled.
func TestPeerContextCancellation(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	settings.Port = 0 // Invalid port

	peer := NewPeer(settings)

	ctx, cancel := context.WithCancel(context.Background())
	peer.StartWithContext(ctx)

	require.Eventually(t, func() bool {
		return peer.State() != PeerStateStopped
	}, time.Second, time.Millisecond, "peer should leave Stopped state")

	// Cancel context
	cancel()

	// Should stop within reasonable time
	waitCtx, waitCancel := context.WithTimeout(context.Background(), time.Second)
	defer waitCancel()
	err := peer.Wait(waitCtx)

	require.NoError(t, err, "peer should stop on context cancellation")
	require.Equal(t, PeerStateStopped, peer.State())
}

// TestPeerStateTransitions verifies state changes during connection lifecycle.
//
// VALIDATES: Peer reports correct state (Connecting, Connected, etc).
//
// PREVENTS: Incorrect state reporting to callers.
func TestPeerStateTransitions(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // Test code
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()

	addr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok, "expected TCPAddr")

	// Accept connections but don't respond (peer stays connecting).
	// Connections held open until listener closes (deferred above).
	go func() {
		var held []net.Conn
		defer func() {
			for _, c := range held {
				c.Close() //nolint:errcheck // test cleanup
			}
		}()
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return // listener closed
			}
			held = append(held, conn)
		}
	}()

	settings := NewPeerSettings(
		mustParseAddr("127.0.0.1"),
		65000, 65001, 0x01010101,
	)
	settings.Port = uint16(addr.Port) //nolint:gosec // Port fits in uint16

	peer := NewPeer(settings)
	peer.Start()

	// Should transition to Connecting
	require.Eventually(t, func() bool {
		s := peer.State()
		return s == PeerStateConnecting || s == PeerStatePassive
	}, time.Second, time.Millisecond, "state should be Connecting or Active")

	peer.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = peer.Wait(ctx)
}

// TestPeerCallback verifies state change callbacks are invoked.
//
// VALIDATES: Callback is called on state transitions.
//
// PREVENTS: Missing notifications to observers.
func TestPeerCallback(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	settings.Port = 0

	peer := NewPeer(settings)

	var callbackCalled atomic.Bool
	var transitions []PeerState
	peer.SetCallback(func(from, to PeerState) {
		transitions = append(transitions, to)
		callbackCalled.Store(true)
	})

	peer.Start()
	require.Eventually(t, callbackCalled.Load, 2*time.Second, time.Millisecond, "callback should be invoked at least once")
	peer.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = peer.Wait(ctx)

	require.NotEmpty(t, transitions, "callback should be invoked at least once")
}

// TestBuildStaticRouteUpdateIPv6 verifies UPDATE generation for IPv6 unicast.
//
// VALIDATES: IPv6 unicast routes include MP_REACH_NLRI attribute and have
// empty inline NLRI field.
//
// PREVENTS: IPv6 routes being sent with inline NLRI (which violates RFC 4760).
func TestBuildStaticRouteUpdateIPv6(t *testing.T) {
	nextHop := netip.MustParseAddr("2001:db8::ffff")
	route := StaticRoute{
		Prefix:             netip.MustParsePrefix("2001:db8::1/128"),
		NextHop:            bgptypes.NewNextHopExplicit(nextHop),
		Origin:             0,
		LocalPreference:    100,
		HasLocalPreference: true,
	}

	ub := message.NewUpdateBuilder(65000, true, true, false)                              // iBGP, ASN4, no ADD-PATH
	update := mustBuildStaticRouteUpdate(t, ub, &route, nextHop, netip.Addr{}, nil, true) // no link-local, no ExtNH, iBGP keeps the Prefix-SID

	// IPv6 routes must NOT have inline NLRI
	require.Empty(t, update.NLRI, "IPv6 route must not have inline NLRI")

	// Path attributes must contain MP_REACH_NLRI
	require.NotEmpty(t, update.PathAttributes, "must have path attributes")

	// Look for MP_REACH_NLRI (code 14) in attributes
	found := false
	offset := 0
	for offset < len(update.PathAttributes) {
		if offset+2 > len(update.PathAttributes) {
			break
		}
		flags := update.PathAttributes[offset]
		code := update.PathAttributes[offset+1]

		var attrLen int
		if flags&0x10 == 0 {
			if offset+3 > len(update.PathAttributes) {
				break
			}
			attrLen = int(update.PathAttributes[offset+2])
			offset += 3
		} else {
			if offset+4 > len(update.PathAttributes) {
				break
			}
			attrLen = int(binary.BigEndian.Uint16(update.PathAttributes[offset+2 : offset+4]))
			offset += 4
		}

		if code == byte(attribute.AttrMPReachNLRI) {
			found = true
			break
		}
		offset += attrLen
	}

	require.True(t, found, "IPv6 UPDATE must contain MP_REACH_NLRI attribute")
}

// TestBuildStaticRouteUpdateWithCommunities verifies communities are included.
//
// VALIDATES: Routes with communities produce COMMUNITIES attribute (code 8).
//
// PREVENTS: Communities being silently dropped from announcements.
func TestBuildStaticRouteUpdateWithCommunities(t *testing.T) {
	nextHop := netip.MustParseAddr("192.0.2.1")
	route := StaticRoute{
		Prefix:      netip.MustParsePrefix("192.0.2.0/24"),
		NextHop:     bgptypes.NewNextHopExplicit(nextHop),
		Origin:      0,
		Communities: []uint32{0x78140000, 0x78147814}, // 30740:0, 30740:30740
	}

	ub := message.NewUpdateBuilder(65000, false, true, false)                             // eBGP, ASN4, no ADD-PATH
	update := mustBuildStaticRouteUpdate(t, ub, &route, nextHop, netip.Addr{}, nil, true) // no link-local, no ExtNH; this route carries no Prefix-SID
	require.NotEmpty(t, update.PathAttributes, "must have path attributes")

	// Look for COMMUNITIES (code 8) in attributes
	found := false
	offset := 0
	for offset < len(update.PathAttributes) {
		if offset+2 > len(update.PathAttributes) {
			break
		}
		flags := update.PathAttributes[offset]
		code := update.PathAttributes[offset+1]

		var attrLen int
		if flags&0x10 == 0 {
			if offset+3 > len(update.PathAttributes) {
				break
			}
			attrLen = int(update.PathAttributes[offset+2])
			offset += 3
		} else {
			if offset+4 > len(update.PathAttributes) {
				break
			}
			attrLen = int(binary.BigEndian.Uint16(update.PathAttributes[offset+2 : offset+4]))
			offset += 4
		}

		if code == byte(attribute.AttrCommunity) {
			found = true
			require.Equal(t, 8, attrLen, "communities length must be 8 (2 x 4 bytes)")
			break
		}
		offset += attrLen
	}

	require.True(t, found, "UPDATE with communities must contain COMMUNITIES attribute")
}

// TestPeerOpQueueOrdering verifies operation queue maintains order.
//
// VALIDATES: Operations queued when not connected are processed in order.
//
// PREVENTS: Out-of-order route announcements or teardowns.
func TestPeerOpQueueOrdering(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)

	peer := NewPeer(settings)

	// Queue operations while not connected
	route1 := testRoute("10.0.0.0/8")
	route2 := testRoute("20.0.0.0/8")

	require.NoError(t, peer.QueueAnnounce(route1, bgptypes.NextHopExplicit, bgptypes.ReplayNone))
	require.NoError(t, peer.QueueAnnounce(route2, bgptypes.NextHopExplicit, bgptypes.ReplayNone))

	// Verify queue order
	peer.mu.RLock()
	require.Len(t, peer.opQueue, 2, "queue should have 2 items")
	require.Equal(t, PeerOpAnnounce, peer.opQueue[0].Type)
	require.Equal(t, route1, peer.opQueue[0].Route)
	require.Equal(t, PeerOpAnnounce, peer.opQueue[1].Type)
	require.Equal(t, route2, peer.opQueue[1].Route)
	peer.mu.RUnlock()
}

// TestPeerShouldQueue verifies shouldQueue returns correct state.
//
// VALIDATES: shouldQueue returns true when not established, when initial routes
// are in progress, or when opQueue is non-empty. Returns false only when
// established AND no initial routes running AND queue empty.
//
// PREVENTS: Route ordering race where direct sends bypass queued routes.
func TestPeerShouldQueue(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Not established → should queue
	require.True(t, peer.shouldQueue(), "should queue when not established")

	// Simulate established state. enterEstablished closes the session's
	// initial-sync gate before it publishes Established (source_policy_reload.go),
	// so the peer queues until its sync ends.
	peer.setTestInitialSync(1, true)
	peer.setState(PeerStateEstablished)
	require.True(t, peer.shouldQueue(), "should queue while the initial sync is still owed")

	// What sendInitialRoutes does when its drain and End-of-RIB are done.
	peer.testInitialSync().sendingInitialRoutes.Store(0)
	require.False(t, peer.shouldQueue(), "should not queue when established with empty queue")

	// The gate is open, so the queue refuses: nothing would drain the route.
	route := testRoute("10.0.0.0/8")
	require.ErrorIs(t, peer.QueueAnnounce(route, bgptypes.NextHopExplicit, bgptypes.ReplayNone), errQueueGateOpen)
	require.ErrorIs(t, peer.QueueWithdraw(route.NLRI(), &queuedWithdrawal{}), errQueueGateOpen)
	require.False(t, peer.shouldQueue(), "a refused operation must not close the gate")

	// Queue has items → should queue (preserves insertion order)
	peer.mu.Lock()
	peer.opQueue = append(peer.opQueue, peerOp{Type: PeerOpAnnounce, Route: route})
	peer.mu.Unlock()
	require.True(t, peer.shouldQueue(), "should queue when opQueue non-empty")
	require.NoError(t, peer.QueueAnnounce(route, bgptypes.NextHopExplicit, bgptypes.ReplayNone), "a closed gate queues")

	// Clear queue, still established → should not queue
	peer.mu.Lock()
	peer.opQueue = peer.opQueue[:0]
	peer.mu.Unlock()
	require.False(t, peer.shouldQueue(), "should not queue after clearing opQueue")

	// Initial routes in progress → should queue
	peer.testInitialSync().sendingInitialRoutes.Store(1)
	require.True(t, peer.shouldQueue(), "should queue when sendingInitialRoutes flag set")

	// Clear flag → should not queue
	peer.testInitialSync().sendingInitialRoutes.Store(0)
	require.False(t, peer.shouldQueue(), "should not queue after flag cleared")
}

// TestPeerTeardownQueuesWhenNotConnected verifies teardown is queued when no session.
//
// VALIDATES: Teardown called without active session queues the operation.
//
// PREVENTS: Lost teardown requests when session is not established.
func TestPeerTeardownQueuesWhenNotConnected(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)

	peer := NewPeer(settings)

	// Teardown with no session should queue
	require.NoError(t, peer.Teardown(4, "")) // AdminReset subcode

	peer.mu.RLock()
	require.Len(t, peer.opQueue, 1, "queue should have 1 item")
	require.Equal(t, PeerOpTeardown, peer.opQueue[0].Type)
	require.Equal(t, uint8(4), peer.opQueue[0].Notice.subcode)
	peer.mu.RUnlock()
}

// TestPeerOpQueueMixedOperations verifies mixed announce/teardown ordering.
//
// VALIDATES: Interleaved announce and teardown operations maintain order.
//
// PREVENTS: Teardowns being processed before preceding announces.
func TestPeerOpQueueMixedOperations(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)

	peer := NewPeer(settings)

	// Simulate: announce → teardown → announce
	route1 := testRoute("10.0.0.0/8")
	route2 := testRoute("20.0.0.0/8")

	require.NoError(t, peer.QueueAnnounce(route1, bgptypes.NextHopExplicit, bgptypes.ReplayNone))
	require.NoError(t, peer.Teardown(4, ""))
	require.NoError(t, peer.QueueAnnounce(route2, bgptypes.NextHopExplicit, bgptypes.ReplayNone))

	peer.mu.RLock()
	require.Len(t, peer.opQueue, 3, "queue should have 3 items")

	// Verify order: Route1, Teardown, Route2
	require.Equal(t, PeerOpAnnounce, peer.opQueue[0].Type)
	require.Equal(t, route1, peer.opQueue[0].Route)

	require.Equal(t, PeerOpTeardown, peer.opQueue[1].Type)
	require.Equal(t, uint8(4), peer.opQueue[1].Notice.subcode)

	require.Equal(t, PeerOpAnnounce, peer.opQueue[2].Type)
	require.Equal(t, route2, peer.opQueue[2].Route)
	peer.mu.RUnlock()
}

// TestPeerOpQueueMultipleTeardowns verifies consecutive teardowns are queued.
//
// VALIDATES: Multiple teardowns without intervening announces are all queued.
//
// PREVENTS: Teardown coalescing that might lose subcode information.
func TestPeerOpQueueMultipleTeardowns(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)

	peer := NewPeer(settings)

	require.NoError(t, peer.Teardown(2, "")) // AdminShutdown
	require.NoError(t, peer.Teardown(4, "")) // AdminReset

	peer.mu.RLock()
	require.Len(t, peer.opQueue, 2, "queue should have 2 items")
	require.Equal(t, uint8(2), peer.opQueue[0].Notice.subcode)
	require.Equal(t, uint8(4), peer.opQueue[1].Notice.subcode)
	peer.mu.RUnlock()
}

// TestPeerOpQueueOverflow verifies queue respects DefaultOpQueueSize limit.
//
// VALIDATES: Operations are dropped when queue reaches DefaultOpQueueSize.
//
// PREVENTS: Unbounded memory growth when session is disconnected.
func TestPeerOpQueueOverflow(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)

	peer := NewPeer(settings)

	// Fill queue to capacity with valid routes
	route := testRoute("10.0.0.0/8")
	for range DefaultOpQueueSize {
		require.NoError(t, peer.QueueAnnounce(route, bgptypes.NextHopExplicit, bgptypes.ReplayNone))
	}

	peer.mu.RLock()
	require.Len(t, peer.opQueue, DefaultOpQueueSize, "queue should be at max capacity")
	peer.mu.RUnlock()

	// Past the cap the route is DROPPED, not delayed, and the caller is told.
	require.ErrorIs(t, peer.QueueAnnounce(route, bgptypes.NextHopExplicit, bgptypes.ReplayNone), ErrOpQueueFull)
	require.ErrorIs(t, peer.Teardown(4, ""), ErrOpQueueFull)

	peer.mu.RLock()
	require.Len(t, peer.opQueue, DefaultOpQueueSize, "queue should not exceed max capacity")
	peer.mu.RUnlock()
}

// TestRouteFamilyIPv4Unicast verifies IPv4 unicast routes return correct family.
//
// VALIDATES: IPv4 unicast route returns AFI=1, SAFI=1.
//
// PREVENTS: EOR being sent for wrong family.
func TestRouteFamilyIPv4Unicast(t *testing.T) {
	route := StaticRoute{
		Prefix:  netip.MustParsePrefix("192.0.2.0/24"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
	}

	fam := route.Family()

	require.Equal(t, family.AFIIPv4, fam.AFI, "AFI should be IPv4")
	require.Equal(t, family.SAFIUnicast, fam.SAFI, "SAFI should be unicast")
}

// TestRouteFamilyIPv6Unicast verifies IPv6 unicast routes return correct family.
//
// VALIDATES: IPv6 unicast route returns AFI=2, SAFI=1.
//
// PREVENTS: EOR being sent for wrong family.
func TestRouteFamilyIPv6Unicast(t *testing.T) {
	route := StaticRoute{
		Prefix:  netip.MustParsePrefix("2001:db8::/32"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("2001:db8::1")),
	}

	fam := route.Family()

	require.Equal(t, family.AFIIPv6, fam.AFI, "AFI should be IPv6")
	require.Equal(t, family.SAFIUnicast, fam.SAFI, "SAFI should be unicast")
}

// TestRouteFamilyVPNv4 verifies VPNv4 routes return correct family.
//
// VALIDATES: VPNv4 route (with RD) returns AFI=1, SAFI=128.
//
// PREVENTS: VPN routes being counted as unicast for EOR.
func TestRouteFamilyVPNv4(t *testing.T) {
	route := StaticRoute{
		Prefix:  netip.MustParsePrefix("10.0.0.0/24"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
		RD:      "100:100", // Has RD = VPN
	}

	fam := route.Family()

	require.Equal(t, family.AFIIPv4, fam.AFI, "AFI should be IPv4")
	require.Equal(t, family.SAFI(128), fam.SAFI, "SAFI should be MPLS-VPN (128)")
}

// TestRouteFamilyVPNv6 verifies VPNv6 routes return correct family.
//
// VALIDATES: VPNv6 route (with RD) returns AFI=2, SAFI=128.
//
// PREVENTS: VPN routes being counted as unicast for EOR.
func TestRouteFamilyVPNv6(t *testing.T) {
	route := StaticRoute{
		Prefix:  netip.MustParsePrefix("2001:db8::/32"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("2001:db8::1")),
		RD:      "100:100", // Has RD = VPN
	}

	fam := route.Family()

	require.Equal(t, family.AFIIPv6, fam.AFI, "AFI should be IPv6")
	require.Equal(t, family.SAFI(128), fam.SAFI, "SAFI should be MPLS-VPN (128)")
}

// Three End-of-RIB "families sent" tests stood here until 2026-08-09. Each built
// a local map, filled it inline, and asserted on its own fill; none called
// production code, so all three were green against any implementation while their
// names and VALIDATES comments claimed RFC 4724 coverage they did not have. One
// session read them as proof that ze sends End-of-RIB only for families that
// carried routes, and was about to escalate a conformance violation that does not
// exist. The behavior they named is driven from sendInitialRoutes and asserted on
// the bytes that reach the wire, by TestInitialSyncEORCountedOncePerFamilyOnTheWire
// (both families silent) and TestInitialSyncEORReachesTheSilentFamilyToo (one
// family carries a route, the other does not) in peer_initial_sync_test.go. Both
// go red when the End-of-RIB loop is disabled, and red again when it is narrowed
// to route-carrying families, which is the reading the deleted tests encoded.

// =============================================================================
// ADD-PATH Tests (RFC 7911)
// =============================================================================

// TestPeerAddPathNilSendCtx verifies AddPath returns false when sendCtx is nil.
//
// VALIDATES: AddPath returns false when session not established (nil sendCtx).
//
// PREVENTS: Nil pointer dereference when building NLRI before session established.
func TestPeerAddPathNilSendCtx(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// No sendCtx set (session not established)
	require.Nil(t, peer.sendCtx.Load(), "sendCtx should be nil")
}

// TestPeerAddPathIPv4Unicast verifies IPv4 unicast ADD-PATH context.
//
// VALIDATES: sendCtx.AddPath returns true for IPv4 unicast when negotiated.
//
// PREVENTS: Missing path ID in IPv4 unicast NLRI when ADD-PATH is negotiated.
func TestPeerAddPathIPv4Unicast(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Set sendCtx with ADD-PATH enabled for IPv4 unicast
	peer.sendCtx.Store(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{
		{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}: true,
		{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast}: false,
	}))

	addPath := peer.sendCtx.Load().AddPath(family.IPv4Unicast)
	require.True(t, addPath, "AddPath should be true for IPv4 unicast")
}

// TestPeerAddPathIPv6Unicast verifies IPv6 unicast ADD-PATH context.
//
// VALIDATES: sendCtx.AddPath returns true for IPv6 unicast when negotiated.
//
// PREVENTS: Missing path ID in IPv6 unicast NLRI when ADD-PATH is negotiated.
func TestPeerAddPathIPv6Unicast(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Set sendCtx with ADD-PATH enabled for IPv6 unicast
	peer.sendCtx.Store(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{
		{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}: false,
		{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast}: true,
	}))

	addPath := peer.sendCtx.Load().AddPath(family.IPv6Unicast)
	require.True(t, addPath, "AddPath should be true for IPv6 unicast")
}

// TestPeerAddPathLabeledUnicast verifies labeled-unicast ADD-PATH context.
//
// VALIDATES: sendCtx.AddPath returns true for labeled-unicast when negotiated.
//
// PREVENTS: Missing path ID in labeled-unicast NLRI when ADD-PATH is negotiated.
func TestPeerAddPathLabeledUnicast(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Set sendCtx with ADD-PATH enabled for labeled-unicast
	peer.sendCtx.Store(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{
		{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}: true,
		{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel}: true,
	}))

	// IPv4 labeled-unicast (SAFI 4)
	addPath4 := peer.sendCtx.Load().AddPath(family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel})
	require.True(t, addPath4, "AddPath should be true for IPv4 labeled-unicast")

	// IPv6 labeled-unicast (SAFI 4)
	addPath6 := peer.sendCtx.Load().AddPath(family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel})
	require.True(t, addPath6, "AddPath should be true for IPv6 labeled-unicast")
}

// TestPeerAddPathNoAddPath verifies non-ADD-PATH families return AddPath=false.
//
// VALIDATES: sendCtx.AddPath returns false for families without ADD-PATH.
//
// PREVENTS: Spurious path ID prepended to NLRI for non-ADD-PATH sessions.
func TestPeerAddPathNoAddPath(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Set sendCtx WITHOUT ADD-PATH
	peer.sendCtx.Store(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{
		{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}: false,
		{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast}: false,
	}))

	addPath4 := peer.sendCtx.Load().AddPath(family.IPv4Unicast)
	require.False(t, addPath4, "AddPath should be false for IPv4 unicast without ADD-PATH")

	addPath6 := peer.sendCtx.Load().AddPath(family.IPv6Unicast)
	require.False(t, addPath6, "AddPath should be false for IPv6 unicast without ADD-PATH")
}

// TestPeerAddPathOtherFamilies verifies non-unicast families return AddPath=false.
//
// VALIDATES: sendCtx.AddPath returns false for families not in AddPath map.
//
// PREVENTS: Spurious path ID in NLRI for families without ADD-PATH negotiated.
func TestPeerAddPathOtherFamilies(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	peer.sendCtx.Store(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{
		{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}: true,
		// VPN not in map = AddPath false
	}))

	// VPN family - not in AddPath map so should be false
	vpnFamily := family.Family{AFI: family.AFIIPv4, SAFI: 128}
	addPath := peer.sendCtx.Load().AddPath(vpnFamily)
	require.False(t, addPath, "VPN family should have AddPath=false")
	require.True(t, peer.sendCtx.Load().ASN4(), "ASN4 should still be accessible from sendCtx")
}

// TestPeerEncodingContextASN4 verifies sendCtx includes ASN4 from negotiated state.
//
// VALIDATES: sendCtx.ASN4() reflects negotiated 4-byte AS number capability.
// RFC 6793 Section 4.1: NEW speakers use 4-byte AS numbers when both support it.
//
// PREVENTS: AS_PATH encoded with wrong ASN size, causing protocol violations.
func TestPeerEncodingContextASN4(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Session with ASN4=true
	peer.sendCtx.Store(bgpctx.EncodingContextForASN4(true))
	require.True(t, peer.sendCtx.Load().ASN4(), "ASN4 should be true when negotiated")

	// Session with ASN4=false (OLD speaker)
	peer.sendCtx.Store(bgpctx.EncodingContextForASN4(false))
	require.False(t, peer.sendCtx.Load().ASN4(), "ASN4 should be false for OLD speaker")
}

// =============================================================================
// Peer EncodingContext Tests
// =============================================================================
//
// These tests verify the integration of EncodingContext with Peer lifecycle:
//
//	Test                              | Scenario
//	----------------------------------|------------------------------------------
//	TestPeerEncodingContextNilInitially | Contexts nil before session established
//	TestPeerSetEncodingContexts         | Contexts created from Negotiated
//	TestPeerClearEncodingContexts       | Contexts cleared on teardown
//	TestPeerEncodingContextAddPath      | Asymmetric ADD-PATH (Send/Receive case)
//
// Note: Full ADD-PATH permutation testing is in internal/core/bgp/context/rfc7911_negotiated_test.go.
// These tests focus on Peer integration, not the FromNegotiated logic itself.
// =============================================================================

// TestPeerEncodingContextNilInitially verifies contexts are nil after creation.
//
// VALIDATES: recvCtx/sendCtx are nil before session established.
//
// PREVENTS: Using uninitialized context for encoding.
func TestPeerEncodingContextNilInitially(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	require.Nil(t, peer.recvContext(), "recvCtx should be nil initially")
	require.Nil(t, peer.sendContext(), "sendCtx should be nil initially")
	require.Equal(t, bgpctx.ContextID(0), peer.recvContextID(), "recvCtxID should be 0 initially")
	require.Equal(t, bgpctx.ContextID(0), peer.sendContextID(), "sendCtxID should be 0 initially")
}

// TestPeerSetEncodingContexts verifies context setting.
//
// VALIDATES: setEncodingContexts correctly stores contexts and IDs.
//
// PREVENTS: Wrong context used for encoding/decoding.
func TestPeerSetEncodingContexts(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Create mock negotiated state
	local := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: 65000},
	}
	remote := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: 65001},
	}
	neg := capability.Negotiate(local, remote, capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001})

	// Set contexts
	peer.setEncodingContexts(neg)

	require.NotNil(t, peer.recvContext(), "recvCtx should be set")
	require.NotNil(t, peer.sendContext(), "sendCtx should be set")
	require.True(t, peer.recvContext().ASN4(), "recvCtx should have ASN4=true")
	require.True(t, peer.sendContext().ASN4(), "sendCtx should have ASN4=true")
}

// TestPeerClearEncodingContexts verifies context clearing on teardown.
//
// VALIDATES: clearEncodingContexts sets contexts to nil.
//
// PREVENTS: Stale context after session end.
func TestPeerClearEncodingContexts(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Set contexts first
	local := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: 65000},
	}
	remote := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: 65001},
	}
	neg := capability.Negotiate(local, remote, capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001})
	peer.setEncodingContexts(neg)

	require.NotNil(t, peer.recvContext(), "recvCtx should be set before clear")

	// Clear contexts
	peer.clearEncodingContexts()

	require.Nil(t, peer.recvContext(), "recvCtx should be nil after clear")
	require.Nil(t, peer.sendContext(), "sendCtx should be nil after clear")
	require.Equal(t, bgpctx.ContextID(0), peer.recvContextID(), "recvCtxID should be 0 after clear")
	require.Equal(t, bgpctx.ContextID(0), peer.sendContextID(), "sendCtxID should be 0 after clear")
}

// TestPeerEncodingContextAddPath verifies ADD-PATH context asymmetry.
//
// VALIDATES: recv/send contexts have correct ADD-PATH based on mode.
//
// PREVENTS: Wrong path ID handling for asymmetric ADD-PATH.
func TestPeerEncodingContextAddPath(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)
	peer := NewPeer(settings)

	// Local wants to send, remote wants to receive -> we can send, can't receive
	local := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: 65000},
		&capability.AddPath{Families: []capability.AddPathFamily{
			{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast, Mode: capability.AddPathSend},
		}},
	}
	remote := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: 65001},
		&capability.AddPath{Families: []capability.AddPathFamily{
			{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast, Mode: capability.AddPathReceive},
		}},
	}
	neg := capability.Negotiate(local, remote, capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001})
	peer.setEncodingContexts(neg)

	ipv4 := bgpctx.Family{AFI: 1, SAFI: 1}

	// We can send but not receive
	require.False(t, peer.recvContext().AddPathFor(ipv4), "recv should NOT have AddPath (we can't receive)")
	require.True(t, peer.sendContext().AddPathFor(ipv4), "send should have AddPath (we can send)")
}

// TestToStaticRouteUnicastParams_CopiesReflectorAttrs verifies RFC 4456 fields.
//
// VALIDATES: OriginatorID and ClusterList are copied to UnicastParams.
// PREVENTS: Silent data loss for route reflector attributes.
func TestToStaticRouteUnicastParams_CopiesReflectorAttrs(t *testing.T) {
	nextHop := netip.MustParseAddr("192.168.1.1")
	route := StaticRoute{
		Prefix:       netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:      bgptypes.NewNextHopExplicit(nextHop),
		OriginatorID: 0xC0A80101,
		ClusterList:  []uint32{0xC0A80102, 0xC0A80103},
	}

	params := toStaticRouteUnicastParams(&route, nextHop, netip.Addr{}, nil, true) // no link-local, nil sendCtx - no ExtNH needed; this route carries no Prefix-SID

	require.Equal(t, route.OriginatorID, params.OriginatorID,
		"OriginatorID not copied: got %x, want %x", params.OriginatorID, route.OriginatorID)
	require.Equal(t, len(route.ClusterList), len(params.ClusterList),
		"ClusterList length mismatch: got %d, want %d", len(params.ClusterList), len(route.ClusterList))
	for i, v := range route.ClusterList {
		require.Equal(t, v, params.ClusterList[i],
			"ClusterList[%d] mismatch: got %x, want %x", i, params.ClusterList[i], v)
	}
}

// TestRouteGroupKey_IncludesReflectorAttrs verifies grouping key includes RFC 4456 fields.
//
// VALIDATES: Routes with different OriginatorID get different keys.
// PREVENTS: Silent data loss when grouping routes with different reflector attrs.
func TestRouteGroupKey_IncludesReflectorAttrs(t *testing.T) {
	route1 := StaticRoute{
		Prefix:       netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:      bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.168.1.1")),
		OriginatorID: 0xC0A80101,
	}
	route2 := StaticRoute{
		Prefix:       netip.MustParsePrefix("10.0.1.0/24"),
		NextHop:      bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.168.1.1")),
		OriginatorID: 0xC0A80102, // Different!
	}

	key1 := routeGroupKey(&route1)
	key2 := routeGroupKey(&route2)

	require.NotEqual(t, key1, key2,
		"Routes with different OriginatorID should have different keys\nkey1: %s\nkey2: %s", key1, key2)
}

// TestRouteGroupKey_IncludesClusterList verifies ClusterList affects grouping.
//
// VALIDATES: Routes with different ClusterList get different keys.
// PREVENTS: Silent data loss when grouping routes with different cluster lists.
func TestRouteGroupKey_IncludesClusterList(t *testing.T) {
	route1 := StaticRoute{
		Prefix:      netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:     bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.168.1.1")),
		ClusterList: []uint32{0xC0A80101},
	}
	route2 := StaticRoute{
		Prefix:      netip.MustParsePrefix("10.0.1.0/24"),
		NextHop:     bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.168.1.1")),
		ClusterList: []uint32{0xC0A80101, 0xC0A80102}, // Different!
	}

	key1 := routeGroupKey(&route1)
	key2 := routeGroupKey(&route2)

	require.NotEqual(t, key1, key2,
		"Routes with different ClusterList should have different keys")
}

// TestRouteGroupKey_IncludesEmittedAttrs verifies every attribute the grouped
// UPDATE writes from the first route takes part in the key.
//
// VALIDATES: Routes differing only in raw attributes, Prefix-SID or the
// aggregator flag get different keys; identical raw lists share one.
// PREVENTS: One route's attributes written for another prefix, which also let
// the RFC 9774 send guard withdraw a clean route with its AS_SET twin.
func TestRouteGroupKey_IncludesEmittedAttrs(t *testing.T) {
	base := StaticRoute{
		Prefix:  netip.MustParsePrefix("10.0.0.0/24"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.168.1.1")),
	}
	raw := []RawAttribute{{Code: 2, Flags: 0x40, Value: []byte{1, 1, 0xfd, 0xea}}}
	variants := map[string]StaticRoute{
		"raw attribute": {RawAttributes: raw},
		"raw flags":     {RawAttributes: []RawAttribute{{Code: 2, Flags: 0x50, Value: raw[0].Value}}},
		"raw code":      {RawAttributes: []RawAttribute{{Code: 3, Flags: 0x40, Value: raw[0].Value}}},
		"prefix-sid":    {PrefixSIDBytes: []byte{1, 0, 7, 0, 0, 0, 0, 0, 0, 100}},
		"aggregator":    {HasAggregator: true},
	}
	baseKey := routeGroupKey(&base)
	for name, variant := range variants {
		variant.Prefix = netip.MustParsePrefix("10.0.1.0/24")
		variant.NextHop = base.NextHop
		require.NotEqual(t, baseKey, routeGroupKey(&variant), "%s must split the group", name)
	}

	same := base
	same.Prefix = netip.MustParsePrefix("10.0.2.0/24")
	withRaw := base
	withRaw.RawAttributes = raw
	same.RawAttributes = []RawAttribute{{Code: 2, Flags: 0x40, Value: []byte{1, 1, 0xfd, 0xea}}}
	require.Equal(t, routeGroupKey(&withRaw), routeGroupKey(&same), "identical raw lists still group")
}

// =============================================================================
// RouteNextHop Resolution Tests
// =============================================================================

// TestResolveNextHop_Explicit verifies explicit next-hop resolution.
//
// VALIDATES: Explicit policy returns the configured address.
// PREVENTS: Explicit addresses being modified or rejected.
func TestResolveNextHop_Explicit(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	addr := netip.MustParseAddr("10.0.0.1")
	nh := bgptypes.NewNextHopExplicit(addr)

	got, err := peer.resolveNextHop(peer.session, nh, family.IPv4Unicast)
	require.NoError(t, err)
	require.Equal(t, addr, got)
}

// TestResolveNextHop_Self verifies self next-hop resolution.
//
// VALIDATES: Self names the connected endpoint for both IP and BGP-LS NLRI.
// PREVENTS: A configured bind address replacing the actual socket endpoint.
func TestResolveNextHop_Self(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	settings.LocalAddress = netip.MustParseAddr("10.0.0.100")
	peer := NewPeer(settings)
	peer.session, _ = newConnectedLocalSession(t, settings, "127.0.0.1")

	nh := bgptypes.NewNextHopSelf()

	for _, fam := range []family.Family{family.IPv4Unicast, {AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}} {
		got, err := peer.resolveNextHop(peer.session, nh, fam)
		require.NoError(t, err)
		require.Equal(t, netip.MustParseAddr("127.0.0.1"), got)
	}
}

// TestNextHopIncompatibleNamesFamiliesAndFix reads the refusal of a next hop
// the session cannot carry, for an explicit IPv6 next hop on an IPv4 route
// and for self on an IPv4 session announcing an IPv6 route.
//
// VALIDATES: AC-7 -- the error names the route family, the next hop, the
// session family and the peer, and the three fixes (a next hop of the route's
// family, IPv4-mapped for an IPv6 route; next-hop self on a session of the
// route's family; each in its update text form, since update text refuses
// nhop set, and in its update hex or b64 form; the extended next hop
// capability); it is an operator error;
// errors.Is still finds ErrNextHopIncompatible; the capability fix is a config
// line the BGP schema accepts.
// PREVENTS: "next-hop incompatible with family", which named no family, no
// next hop and no fix.
func TestNextHopIncompatibleNamesFamiliesAndFix(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	settings.Name = "peer1"
	peer := NewPeer(settings)
	peer.session, _ = newConnectedLocalSession(t, settings, "127.0.0.1")

	tests := []struct {
		name string
		nh   bgptypes.RouteNextHop
		fam  family.Family
		want string
		line string // the capability fix as a set line
	}{
		{
			name: "explicit IPv6 next hop for an IPv4 route",
			nh:   bgptypes.NewNextHopExplicit(netip.MustParseAddr("2001:db8::1")),
			fam:  family.IPv4Unicast,
			want: "next hop 2001:db8::1 cannot be sent for route family ipv4/unicast to peer peer1\n" +
				"the IPv4 session did not negotiate the extended next hop capability (RFC 8950) for ipv4/unicast " +
				"with next-hop family IPv6, and without it route family ipv4/unicast takes only an IPv4 next hop: " +
				"next-hop incompatible with family\n" +
				"fix: update text next-hop <an IPv4 address> (update hex or b64: nhop set with the address encoded), " +
				"or update text next-hop self on an IPv4 session (update hex or b64: nhop set self), or " +
				"set bgp peer peer1 session capability nexthop ipv4/unicast nhafi ipv6",
			line: "set bgp peer peer1 session capability nexthop ipv4/unicast nhafi ipv6",
		},
		{
			name: "self on an IPv4 session for an IPv6 route",
			nh:   bgptypes.NewNextHopSelf(),
			fam:  family.IPv6Unicast,
			want: "next hop 127.0.0.1 cannot be sent for route family ipv6/unicast to peer peer1\n" +
				"the IPv4 session did not negotiate the extended next hop capability (RFC 8950) for ipv6/unicast " +
				"with next-hop family IPv4, and without it route family ipv6/unicast takes only an IPv6 next hop: " +
				"next-hop incompatible with family\n" +
				"fix: update text next-hop ::ffff:127.0.0.1 (update hex or b64: nhop set with the address encoded), " +
				"or update text next-hop self on an IPv6 session (update hex or b64: nhop set self), or " +
				"set bgp peer peer1 session capability nexthop ipv6/unicast nhafi ipv4",
			line: "set bgp peer peer1 session capability nexthop ipv6/unicast nhafi ipv4",
		},
	}
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := peer.resolveNextHop(peer.session, tt.nh, tt.fam)
			require.ErrorIs(t, err, ErrNextHopIncompatible)
			require.Equal(t, tt.want, err.Error())
			var operr *opererr.Error
			require.True(t, errors.As(err, &operr), "the refusal is an operator error")
			require.Contains(t, operr.Fix(), tt.line)
			_, parseErr := config.NewSetParser(schema).Parse(tt.line + "\n")
			require.NoError(t, parseErr, "the fix %q is a config line the schema accepts", tt.line)
		})
	}
}

// TestResolveNextHop_SelfNoLocal verifies self cannot invent a socket endpoint.
//
// VALIDATES: A configured address without a connected endpoint is not self.
// PREVENTS: A missing transport snapshot falling back to configured state.
func TestResolveNextHop_SelfNoLocal(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	settings.LocalAddress = netip.MustParseAddr("10.0.0.100")
	peer := NewPeer(settings)
	peer.session = NewSession(settings)

	nh := bgptypes.NewNextHopSelf()

	_, err := peer.resolveNextHop(peer.session, nh, family.IPv4Unicast)
	require.ErrorIs(t, err, ErrNextHopSelfNoLocal)
}

// TestResolveNextHop_Unset verifies error for unset policy.
//
// VALIDATES: Unset policy returns ErrNextHopUnset.
// PREVENTS: Using zero-value RouteNextHop silently.
func TestResolveNextHop_Unset(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	var nh bgptypes.RouteNextHop // zero value = NextHopUnset

	_, err := peer.resolveNextHop(peer.session, nh, family.IPv4Unicast)
	require.ErrorIs(t, err, ErrNextHopUnset)
}

// TestResolveNextHop_Unknown refuses an API policy outside the named set without resolving its address.
func TestResolveNextHop_Unknown(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)
	nh := bgptypes.RouteNextHop{
		Policy: bgptypes.NextHopPolicy(255),
		Addr:   mustParseAddr("192.0.2.2"),
	}

	got, err := peer.resolveNextHop(peer.session, nh, family.IPv4Unicast)
	require.ErrorIs(t, err, ErrNextHopUnset)
	require.False(t, got.IsValid(), "an unknown policy must not use its supplied address")
}

// TestResolveNextHop_ExplicitInvalid verifies explicit with invalid addr.
//
// VALIDATES: Explicit with invalid addr returns that addr (no error).
// PREVENTS: Blocking explicit addresses unnecessarily.
func TestResolveNextHop_ExplicitInvalid(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	nh := bgptypes.NewNextHopExplicit(netip.Addr{}) // invalid addr

	got, err := peer.resolveNextHop(peer.session, nh, family.IPv4Unicast)
	require.NoError(t, err, "explicit bypasses validation")
	require.False(t, got.IsValid(), "should return invalid addr as-is")
}

// TestCanUseNextHopFor_IPv4Natural verifies IPv4 addr for IPv4 family.
//
// VALIDATES: IPv4 address is valid next-hop for IPv4 unicast.
// PREVENTS: Natural match being rejected.
func TestCanUseNextHopFor_IPv4Natural(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	addr := netip.MustParseAddr("10.0.0.1")
	ok := peer.canUseNextHopFor(addr, family.IPv4Unicast)
	require.True(t, ok, "IPv4 addr should be valid for IPv4 family")
}

// TestCanUseNextHopFor_IPv6Natural verifies IPv6 addr for IPv6 family.
//
// VALIDATES: IPv6 address is valid next-hop for IPv6 unicast.
// PREVENTS: Natural match being rejected.
func TestCanUseNextHopFor_IPv6Natural(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	addr := netip.MustParseAddr("2001:db8::1")
	ok := peer.canUseNextHopFor(addr, family.IPv6Unicast)
	require.True(t, ok, "IPv6 addr should be valid for IPv6 family")
}

// TestCanUseNextHopFor_ExtendedNH verifies cross-family with Extended NH.
//
// VALIDATES: IPv6 addr for IPv4 family allowed when Extended NH negotiated.
// PREVENTS: Rejecting valid RFC 5549/8950 configuration.
//
// RFC requirement: RFC8950-4-1 positive -- when the Extended Next Hop capability for
// IPv4/Unicast -> IPv6 next-hop is present in the send context, canUseNextHopFor permits an
// IPv6 next-hop for IPv4 NLRI, so the speaker may advertise it (internal/component/bgp/reactor/peer.go:694).
//
// RFC requirement: RFC5549-4-1 positive -- with Extended Next Hop negotiated for IPv4/Unicast -> IPv6,
// canUseNextHopFor permits the IPv6 next-hop for IPv4 NLRI, so the speaker may advertise it; RFC 5549
// shares ze's RFC 8950 extended-next-hop code path (internal/component/bgp/reactor/peer.go:694).
// RFC requirement: RFC5549-4-4 positive -- the MUST-only-advertise condition permits
// the IPv6-next-hop-for-IPv4 advertisement when the relevant ExtNH tuple is
// negotiated: canUseNextHopFor returns true.
func TestCanUseNextHopFor_ExtendedNH(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	// Set up sendCtx with Extended NH for IPv4 unicast → IPv6 next-hop
	peer.sendCtx.Store(bgpctx.NewEncodingContext(nil, &capability.EncodingCaps{
		ExtendedNextHop: map[capability.Family]capability.AFI{
			{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast}: capability.AFIIPv6,
		},
	}, bgpctx.DirectionSend))

	addr := netip.MustParseAddr("2001:db8::1") // IPv6 addr
	ok := peer.canUseNextHopFor(addr, family.IPv4Unicast)
	require.True(t, ok, "IPv6 addr should be valid for IPv4 family with Extended NH")
}

// TestCanUseNextHopFor_CrossFamilyNoCap verifies cross-family without cap fails.
//
// VALIDATES: IPv6 addr for IPv4 family rejected without Extended NH.
// PREVENTS: Invalid next-hop going on wire.
//
// RFC requirement: RFC8950-4-1 negative -- without the Extended Next Hop capability negotiated,
// canUseNextHopFor denies an IPv6 next-hop for IPv4 NLRI, so the speaker MUST NOT advertise it
// (internal/component/bgp/reactor/peer.go:694).
//
// RFC requirement: RFC5549-4-1 negative -- without Extended Next Hop negotiated, canUseNextHopFor
// denies an IPv6 next-hop for IPv4 NLRI, so peer support has not been ascertained and the speaker
// must not advertise it (internal/component/bgp/reactor/peer.go:694).
// RFC requirement: RFC5549-4-4 negative -- a peer that has not advertised ExtNH must not be sent an
// IPv6 next-hop for IPv4 NLRI: canUseNextHopFor returns false (internal/component/bgp/reactor/peer.go:694).
func TestCanUseNextHopFor_CrossFamilyNoCap(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)
	// No sendCtx or ExtendedNextHop

	addr := netip.MustParseAddr("2001:db8::1") // IPv6 addr
	ok := peer.canUseNextHopFor(addr, family.IPv4Unicast)
	require.False(t, ok, "cross-family should fail without Extended NH")
}

// TestCanUseNextHopFor_NilSendCtx verifies nil sendCtx cross-family fails.
//
// VALIDATES: Cross-family fails gracefully when sendCtx is nil.
// PREVENTS: Panic on nil pointer dereference.
//
// RFC requirement: RFC8950-4-1 negative -- with no send context at all there is no negotiated
// Extended Next Hop capability, so canUseNextHopFor denies an IPv6 next-hop for IPv4 NLRI
// (internal/component/bgp/reactor/peer.go:694,704).
//
// RFC requirement: RFC5549-4-4 negative -- with no send context there is no negotiated ExtNH, so
// canUseNextHopFor denies the IPv6 next-hop for IPv4 NLRI and the speaker MUST NOT send it
// (internal/component/bgp/reactor/peer.go:694,704).
func TestCanUseNextHopFor_NilSendCtx(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)
	peer.sendCtx.Store(nil)

	addr := netip.MustParseAddr("2001:db8::1") // IPv6 addr
	ok := peer.canUseNextHopFor(addr, family.IPv4Unicast)
	require.False(t, ok, "cross-family should fail with nil sendCtx")
}

// --- Backpressure pause/resume tests ---
// VALIDATES: AC-5, AC-6 — Peer.PauseReading() delegates to session, handles nil session
// PREVENTS: Panic when pausing a peer with no active session

func TestPeerPauseReadingDelegates(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)

	t.Run("with active session", func(t *testing.T) {
		peer := NewPeer(settings)
		session := NewSession(settings)

		peer.mu.Lock()
		peer.session = session
		peer.mu.Unlock()

		// PauseReading should delegate to session.Pause().
		peer.pauseReading()
		require.True(t, session.IsPaused(), "session should be paused after PauseReading()")

		// ResumeReading should delegate to session.Resume().
		peer.resumeReading()
		require.False(t, session.IsPaused(), "session should not be paused after ResumeReading()")

		// IsReadPaused should reflect session state.
		require.False(t, peer.isReadPaused())
		peer.pauseReading()
		require.True(t, peer.isReadPaused())
		peer.resumeReading()
	})

	t.Run("with nil session", func(t *testing.T) {
		peer := NewPeer(settings)
		// session is nil by default.

		// Should not panic.
		peer.pauseReading()
		peer.resumeReading()
		require.False(t, peer.isReadPaused())
	})
}

// VALIDATES: RFC 9552 Section 5.5 lets either IP family carry BGP-LS next hops.
// PREVENTS: applying Extended Next Hop requirements to LS, or accepting every
// non-IP family or a non-unicast address under an overly broad exception.
func TestCanUseNextHopFor_BGPls(t *testing.T) {
	peer := NewPeer(NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	ls := family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}
	vpn := family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkStateVPN}
	for _, tc := range []struct {
		name string
		fam  family.Family
		addr netip.Addr
		want bool
	}{
		{"ls-ipv4", ls, netip.MustParseAddr("192.0.2.1"), true},
		{"ls-ipv6", ls, netip.MustParseAddr("2001:db8::1"), true},
		{"ls-vpn-ipv4", vpn, netip.MustParseAddr("192.0.2.1"), true},
		{"ls-vpn-ipv6", vpn, netip.MustParseAddr("2001:db8::1"), true},
		{"unknown-safi", family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIUnicast}, netip.MustParseAddr("192.0.2.1"), false},
		{"unknown-afi", family.Family{AFI: 999, SAFI: family.SAFIBGPLinkState}, netip.MustParseAddr("192.0.2.1"), false},
		{"missing", ls, netip.Addr{}, false},
		{"unspecified", ls, netip.MustParseAddr("0.0.0.0"), false},
		{"multicast", ls, netip.MustParseAddr("ff02::1"), false},
		{"broadcast", ls, netip.MustParseAddr("255.255.255.255"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, peer.canUseNextHopFor(tc.addr, tc.fam))
		})
	}
}

// TestPeerTeardownQueuesMessage verifies that Teardown preserves the RFC 8203
// shutdown communication message in the operation queue.
//
// VALIDATES: Teardown with a non-empty message stores the message in the queued peerOp.
//
// PREVENTS: Shutdown communication message being silently dropped when queued.
func TestPeerTeardownQueuesMessage(t *testing.T) {
	settings := NewPeerSettings(
		mustParseAddr("192.0.2.1"),
		65000, 65001, 0x01010101,
	)

	peer := NewPeer(settings)

	// Teardown with shutdown message, no session
	require.NoError(t, peer.Teardown(2, "maintenance"))

	peer.mu.RLock()
	require.Len(t, peer.opQueue, 1, "queue should have 1 item")
	require.Equal(t, PeerOpTeardown, peer.opQueue[0].Type)
	require.Equal(t, uint8(2), peer.opQueue[0].Notice.subcode)
	require.Equal(t, message.BuildCeaseData(2, "maintenance"), peer.opQueue[0].Notice.data, "the queued Cease carries the message as its Shutdown Communication")
	peer.mu.RUnlock()
}

// MVPNRoute / mvpnRouteGroupKey / groupMVPNRoutesByKey were removed by
// spec-route-config-plugin-migration. MVPN route grouping is now the reactor's generic
// pluginRouteGroupKey (keyed on family + next-hop + AS_PATH + LOCAL_PREF + raw attrs,
// which carry origin/MED/ext-comm/originator/cluster); grouping is verified byte-for-byte
// by test/encode/mvpn-encode.ci. The per-attribute separation cases are subsumed by that key.
