package reactor

import (
	"bufio"
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// newInitialSyncPeer returns a peer primed to run sendInitialRoutes with the
// given negotiated families. When established is true it is backed by an
// Established Session writing into the returned recordingConn, so a test can
// assert on the bytes that actually reached the wire; when false the Session is
// left in Idle, which is the state a session that went away mid-establishment
// presents to sendUpdateHeld (session_write.go: ErrInvalidState, nothing written).
func newInitialSyncPeer(t *testing.T, established bool, families ...family.Family) (*Peer, *recordingConn) {
	t.Helper()
	settings := &PeerSettings{
		Connection: ConnectionBoth,
		Address:    netip.MustParseAddr("10.0.0.2"),
		LocalAS:    65000,
		PeerAS:     65001,
		RouterID:   0x01020301,
	}
	peer := NewPeer(settings)
	peer.state.Store(int32(PeerStateEstablished))

	nc := &NegotiatedCapabilities{families: make(map[family.Family]bool, len(families))}
	for _, f := range families {
		nc.families[f] = true
	}
	peer.negotiated.Store(nc)

	session := NewSession(settings)
	// The session writes the peer's own Adj-RIB-Out, as every session the peer
	// runs does (peer_run.go binds it after newSession).
	session.adjOut = &peer.adjOut
	if established {
		require.NoError(t, session.fsm.Event(fsm.EventManualStart))
		require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
		require.NoError(t, session.fsm.Event(fsm.EventBGPOpen))
		require.NoError(t, session.fsm.Event(fsm.EventKeepaliveMsg))
		require.Equal(t, fsm.StateEstablished, session.fsm.State())
	}

	conn := &recordingConn{}
	session.mu.Lock()
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, 4096)
	session.mu.Unlock()

	peer.mu.Lock()
	peer.session = session
	// The peer is Established, so the plugins were told it is up
	// (Peer.announceEstablished).
	peer.upSession = session
	peer.upPhase = sessionUpDelivered
	peer.mu.Unlock()

	// What enterEstablished does on this session before it publishes
	// Established: close the queueing gate (1, which sendInitialRoutes upgrades
	// to 2) and mark the End-of-RIB owed.
	peer.setTestInitialSync(1, true)
	return peer, conn
}

// TestInitialSyncEORCountedOncePerFamilyOnTheWire pins the success half of the
// eor-sent contract: one End-of-RIB per negotiated family, counted only after the
// frame reached the socket.
//
// VALIDATES: RFC 4724 Section 4 -- an EOR per negotiated family at the end of the
// initial update -- and that eor-sent reports exactly those frames.
// PREVENTS: an over-strict error guard silently zeroing a counter that operators
// (`show bgp peer <sel>`) and ~20 functional tests depend on.
func TestInitialSyncEORCountedOncePerFamilyOnTheWire(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast, family.IPv6Unicast)

	peer.runInitialSyncNow()

	want := append(eorWire(family.IPv4Unicast), eorWire(family.IPv6Unicast)...)
	assert.Equal(t, want, conn.written(),
		"both negotiated families' End-of-RIB markers must reach the wire, AFI order")
	assert.Equal(t, uint32(2), peer.Stats().EORSent, "one counted EOR per family sent")
}

// TestInitialSyncEORReachesTheSilentFamilyToo pins the clause that decides WHICH
// families get a marker: the loop walks the NEGOTIATED families, not the families
// that happened to carry a route. One family announces a prefix here and the other
// announces nothing, and both still get their End-of-RIB.
//
// RFC requirement: RFC4724-4-1 positive -- "The End-of-RIB marker MUST be sent by a
// BGP speaker to its peer once it completes the initial routing update (including
// the case when there is no update to send) for an address family after the BGP
// session is established" (RFC 4724 Section 4). ipv6/unicast is the parenthesised
// case: it has no update to send and its marker is owed all the same.
// RFC requirement: RFC4724-4.2-9 positive -- the same frame satisfies the Receiving
// Speaker's obligation to mark the end of its initial update per address family.
//
// VALIDATES: the End-of-RIB loop in sendInitialRoutes iterates nc.Families().
// PREVENTS: the reading three deleted tests in peer_test.go asserted on -- that a
// family is owed a marker only when a route was sent for it. Those tests populated
// their own local map and never called production code, so they were green against
// any implementation, and one session read them as proof of a conformance gap.
func TestInitialSyncEORReachesTheSilentFamilyToo(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast, family.IPv6Unicast)
	peer.settings.StaticRoutes = []StaticRoute{{
		Prefix:  netip.MustParsePrefix("192.0.2.0/24"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.1")),
	}}

	peer.runInitialSyncNow()

	markers := append(eorWire(family.IPv4Unicast), eorWire(family.IPv6Unicast)...)
	written := conn.written()
	assert.True(t, bytes.HasSuffix(written, markers),
		"both negotiated families' markers must close the initial update, the silent one included")
	assert.Greater(t, len(written), len(markers),
		"the ipv4 route UPDATE must precede the markers, or the fixture sent no route and the "+
			"silent-family case is not the one under test")
	assert.Equal(t, uint32(2), peer.Stats().EORSent, "one counted EOR per negotiated family")
}

// TestInitialSyncEORAlsoCountsAsAnUpdateSent pins the counter ARITHMETIC that every
// "did a route reach this peer" gate in the functional suite is built on.
//
// RFC 4724 Section 2 makes the End-of-RIB an UPDATE message with no reachable NLRI
// and no withdrawn routes, so it travels the ordinary UPDATE write path and
// notifyMessageReceiver (reactor_notify.go) counts it in updates-sent exactly like a
// route: the sent branch switches on the message TYPE and nothing there separates
// the marker from a route. eor-sent is the second counter that names the subset, so
// updates-sent MINUS eor-sent is the count of frames that were not the marker, and
// that difference is the only reading that witnesses a route.
//
// VALIDATES: updates-sent includes the initial-sync End-of-RIB, and the difference
// against eor-sent is zero for a peer that was sent nothing else.
// PREVENTS: an observer gating on `updates-sent >= 1` and reading establishment as
// delivery. test/plugin/remove-private-as-replace-peer.ci did exactly that and then
// dispatched `request shutdown`, so under load the daemon was torn down before it
// forwarded and the peer got a Cease NOTIFICATION where the UPDATE was due.
func TestInitialSyncEORAlsoCountsAsAnUpdateSent(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	addr := netip.MustParseAddr("10.0.0.2")
	require.NoError(t, r.AddPeer(NewPeerSettings(addr, 65000, 65001, 0x01020301)))

	r.mu.RLock()
	peer, found := r.findPeerByAddr(addr)
	r.mu.RUnlock()
	require.True(t, found, "the peer just added must resolve, or the counters below belong to nobody")

	peer.state.Store(int32(PeerStateEstablished))
	nc := &NegotiatedCapabilities{families: map[family.Family]bool{family.IPv4Unicast: true}}
	peer.negotiated.Store(nc)

	session := NewSession(peer.Settings())
	require.NoError(t, session.fsm.Event(fsm.EventManualStart))
	require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
	require.NoError(t, session.fsm.Event(fsm.EventBGPOpen))
	require.NoError(t, session.fsm.Event(fsm.EventKeepaliveMsg))
	require.Equal(t, fsm.StateEstablished, session.fsm.State())

	// The peer's own callback, the one AddPeer installed, so the counters move
	// through the production path rather than through a stub the test wrote.
	session.SetMessageCallback(peer.messageCallback)
	conn := &recordingConn{}
	session.mu.Lock()
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, 4096)
	session.mu.Unlock()

	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()
	peer.testInitialSync().sendingInitialRoutes.Store(1)

	peer.runInitialSyncNow()

	require.Equal(t, eorWire(family.IPv4Unicast), conn.written(),
		"the initial sync must have put the End-of-RIB and nothing else on the wire, or the "+
			"arithmetic below is measuring a route as well as the marker")

	stats := peer.Stats()
	assert.Equal(t, uint32(1), stats.EORSent, "the marker is counted as an End-of-RIB")
	assert.Equal(t, uint32(1), stats.UpdatesSent,
		"the marker is ALSO counted as an UPDATE, so `updates-sent >= 1` is already true "+
			"with no route sent")
	assert.Equal(t, uint32(0), stats.UpdatesSent-stats.EORSent,
		"updates-sent minus eor-sent is the count of frames that were not the marker")
}

// TestNoTestBuildsItsOwnFamiliesSentMap refuses the return of the three tests the
// two above replaced: a test that re-implements the End-of-RIB family tracking in a
// local map and then asserts on its own copy.
//
// VALIDATES: the End-of-RIB family set is asserted from production code, never
// simulated inside the test that names it.
// PREVENTS: the reason those tests survived for so long: they DO assert, so the
// assert-nothing detector (`./le test sensitivity check`) never saw them, and
// their names read as coverage of RFC 4724.
//
// Two limitations, stated rather than hidden. It greps ONE identifier, so the same
// defect written with a different variable name is invisible to it. And
// filepath.Glob resolves against the package directory, so its reach is THIS
// package and no other -- which is where the three tests lived, and is all the
// claim it makes. No gate in this repository catches the general class
// (`ai/rules/testing.md`, "A test that re-implements the logic it names").
func TestNoTestBuildsItsOwnFamiliesSentMap(t *testing.T) {
	// Split so the guard does not match its own source.
	needle := "families" + "Sent"

	files, err := filepath.Glob("*_test.go")
	require.NoError(t, err)
	require.NotEmpty(t, files,
		"the glob saw no test file, so this guard would pass while checking nothing")

	for _, name := range files {
		src, err := os.ReadFile(name)
		require.NoError(t, err)
		// The NotContains form of this check prints the whole file as its haystack,
		// leaving the reader to hunt for the one line that matched.
		assert.False(t, strings.Contains(string(src), needle),
			"%s re-implements the End-of-RIB family tracking in a local map. Drive "+
				"sendInitialRoutes and assert on the wire instead: see "+
				"TestInitialSyncEORReachesTheSilentFamilyToo", name)
	}
}

// TestInitialSyncEORNotCountedWhenSessionLeftEstablished is the failure half: when
// the session drops between sendInitialRoutes reading p.session and the EOR write,
// sendUpdateHeld returns ErrInvalidState WITHOUT writing anything, and the counter
// must not move.
//
// VALIDATES: the incrEORSent contract (peer_stats.go): "eor-sent >= 1 means the
// marker is on the wire", which compiled functional observers use as the
// initial-sync barrier before asserting the EOR frame.
// PREVENTS: the pre-fix `_ = sendFn(...)` followed by an unconditional
// incrEORSent, which published an End-of-RIB the peer never received and so turned
// every barrier built on the counter into one that waits for nothing.
func TestInitialSyncEORNotCountedWhenSessionLeftEstablished(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, false, family.IPv4Unicast, family.IPv6Unicast)

	peer.runInitialSyncNow()

	assert.Empty(t, conn.written(), "no EOR can reach a session that is not Established")
	assert.Equal(t, uint32(0), peer.Stats().EORSent,
		"a failed EOR send must not be counted: the peer never received the marker")
}

// TestInitialSyncEORStopsAtFirstSendFailure verifies the loop stops on the first
// error instead of walking the remaining families. One failure here is
// session-level (ErrNotConnected / ErrInvalidState / a write error), so every
// later family would fail identically.
//
// VALIDATES: the connection-error convention already used by this file's queue
// drain (stop, do not spin per item).
// PREVENTS: one log line and one counter decision per negotiated family for a
// single session-down event.
func TestInitialSyncEORStopsAtFirstSendFailure(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01020304)
	peer := NewPeer(settings)
	nc := &NegotiatedCapabilities{families: map[family.Family]bool{
		family.IPv4Unicast: true,
		family.IPv6Unicast: true,
	}}
	peer.negotiated.Store(nc)
	// The gate lives on the session, so the sync needs one: testInitialSync
	// builds a session that never connected. Its first End-of-RIB write fails
	// at session level (ErrInvalidState or ErrNotConnected), as the peer with no
	// session used to.
	peer.testInitialSync().sendingInitialRoutes.Store(1)

	peer.runInitialSyncNow()

	assert.Equal(t, uint32(0), peer.Stats().EORSent,
		"no EOR is on the wire when the peer has no session")
}

// TestInitialSyncEORWaitsForPeerUpBarrier is the one test that pins the barrier
// to the thing it exists to gate: no End-of-RIB reaches the wire while a barrier
// plugin still owes an acknowledgement for this session's peer-up event.
//
// VALIDATES: sendInitialRoutes calls waitPeerUpBarrier BEFORE it writes the
// marker, so "End-of-RIB sent" implies "every plugin that registers this peer as
// a forward target has processed the peer-up event".
// PREVENTS: the barrier becoming dead code. Every other barrier test drives
// waitPeerUpBarrier directly; delete the single call in peer_initial_sync.go and
// they all stay green while the guarantee silently disappears
// (ai/rules/evidence.md, "drive the guard from the entry point").
//
// The oracle is triggerClock.waiting, which receives when waitPeerUpBarrier
// evaluates its select operands, i.e. exactly when sendInitialRoutes is inside
// the wait and has not passed it. Without that signal the test would be a race
// between the goroutine and an assertion, and it would pass with the wait
// deleted; with it, deleting the wait means the receive below never happens and
// the test fails. Its clock's After() only fires when the test says so, so a
// timeout cannot substitute for the acknowledgement either.
func TestInitialSyncEORWaitsForPeerUpBarrier(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	tc := newTriggerClock()
	peer.SetClock(tc)
	peer.ResetPeerUpBarrier()
	peer.SetPeerUpBarrier(1) // one plugin registers this peer; it has not acknowledged

	done := make(chan struct{})
	go func() {
		peer.runInitialSyncNow()
		close(done)
	}()

	select {
	case <-tc.waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("sendInitialRoutes never entered the peer-up barrier: the end-of-rib does not " +
			"wait for the plugins that register this peer as a forward target")
	}
	assert.Empty(t, conn.written(),
		"the end-of-rib must not reach the wire while a barrier plugin still owes an acknowledgement")

	peer.SignalPeerUpBarrier()

	require.Eventually(t, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, 2*time.Second, time.Millisecond, "sendInitialRoutes must resume once the barrier opens")
	assert.Equal(t, eorWire(family.IPv4Unicast), conn.written(),
		"the end-of-rib must reach the wire once every barrier plugin has acknowledged")
	assert.Equal(t, uint32(1), peer.Stats().EORSent)
}

// TestInitialSyncShutsTheQueueGateAndFreesTheRailsWithTheMarker pins the SPLIT
// of the two facts sendingInitialRoutes used to carry at once.
//
// RFC requirement: RFC4724-4-1 positive -- "The End-of-RIB marker MUST be sent by
// a BGP speaker to its peer once it completes the initial routing update ... for
// an address family" (RFC 4724 Section 4). The process here declares no replay
// fence, so that update is ze's own table: a process which only creates routes
// stands where a peer stands (owner ruling, 2026-09-18, recorded by
// `./le rfc approve`). The marker follows the table, and the split is what keeps
// the queueing gate from outliving it. TestMarkerFollowsReplayReport has the
// other case, a marker that waits for a fence owner.
//
// VALIDATES: when sendInitialRoutes returns, the marker is on the wire, the
// QUEUEING gate is shut, the forwarding rails are free, and the peer is settled.
// PREVENTS: the gate or the rails outliving the marker. One flag used to carry
// both facts, so any hold taken before the marker also parked the forwarding
// rails and queued every route op behind it; a 500ms hold measured on
// 2026-08-08 made test/plugin/role-otc-rs-withdraw-eor.ci deliver the same
// relayed route twice.
func TestInitialSyncShutsTheQueueGateAndFreesTheRailsWithTheMarker(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	setTestPeerBus(t, peer, testBusBlockForGrants(sendUpdateOnly("pusher")))
	peer.resetAPISync([]string{"pusher"}) // named, and it never reports

	peer.runInitialSyncNow()

	assert.Equal(t, eorWire(family.IPv4Unicast), conn.written(),
		"the marker follows ze's own table and waits for no process")
	assert.False(t, peer.shouldQueue(),
		"the queueing gate must be shut once the marker is out, or route ops queue behind nothing")
	assert.False(t, peer.forwardOrderHold(false),
		"the forwarding rails must be free, or a relayed route is held behind a barrier that has "+
			"nothing to do with it")
	assert.False(t, peer.pendingSync(),
		"the marker is written, so the peer is settled and `request quiesce` may return")
	assert.Equal(t, uint32(1), peer.Stats().EORSent, "exactly one marker per family per session")
}

// TestInitialSyncSuppressesAnotherProducersEORWhileItsOwnIsOwed covers the one
// thing the shut queueing gate must NOT let through.
//
// On a reactor without a forward pool, which only a test builds, AnnounceEOR
// defers to the initial sync while the sync still owes the marker, and it used
// to read shouldQueue for that. Splitting the two facts moved the end of
// shouldQueue earlier, so the deferral now reads initialSyncEOROwed. With no
// queue to hold it, a caller's marker inside that window would be written at
// once, ahead of anything still owed. With a pool, a requested marker waits in
// the forward queue and only a replay's defers
// (reactor_api_forward_test.go, TestExplicitEndOfRIBDuringSyncFollowsQueuedRoutes
// and TestReplayEndOfRIBStandsDownWhileSyncOwesItsMarker).
//
// VALIDATES: AnnounceEOR on a reactor without a forward pool writes nothing,
// and reports the marker handled, while the session owes its own marker.
// PREVENTS: a route-server replay finishing mid-barrier and closing this peer's
// initial update on another producer's behalf.
func TestInitialSyncSuppressesAnotherProducersEORWhileItsOwnIsOwed(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusBlockForGrants(sendUpdateOnly("caller"))
	peer.resetAPISync([]string{"caller"})

	// The owed marker is the whole condition, so it is set directly. It used to
	// be held open by the api-sync wait, and that wait is gone: ze no longer
	// holds its own End-of-RIB for a process that creates routes (owner ruling,
	// 2026-09-18). Reading the flag rather than a window also stops this test
	// depending on how long anything takes.
	peer.testInitialSync().initialSyncEOROwed.Store(true)

	// The reactor this test means has no forward pool, so it is built here
	// rather than by newSendPermissionReactor, whose reactor has one: there the
	// caller's marker is queued and claims the family instead of standing down,
	// which TestExplicitEndOfRIBDuringSyncFollowsQueuedRoutes proves.
	r := &Reactor{
		config: &Config{LocalAS: 65000},
		clock:  clock.RealClock{},
		peers:  map[netip.AddrPort]*Peer{peer.settings.PeerKey(): peer},
	}
	peer.reactor = r
	publishTestBusGraph(t, r)
	api := &reactorAPIAdapter{r: r}
	require.NoError(t,
		api.AnnounceEOR(selector.All(), uint16(family.AFIIPv4), uint8(family.SAFIUnicast),
			plugin.SenderOf("caller")),
		"a suppressed marker is reported handled, so its caller sees no error")
	assert.Empty(t, conn.written(),
		"another producer's end-of-rib must not overtake the one this initial sync still owes")

	peer.testInitialSync().initialSyncEOROwed.Store(false)
	peer.runInitialSyncNow()
	assert.Equal(t, eorWire(family.IPv4Unicast), conn.written(),
		"the marker the initial sync owed is the one that reaches the wire")
	assert.Equal(t, uint32(1), peer.Stats().EORSent, "exactly one marker per family per session")
}

// TestRoutePushingBindingsCountBothRails pins the population the initial-sync
// barrier waits for: every binding that can put a route on the wire, by either
// rail that reaches it.
//
// RFC requirement: RFC4724-4-1 positive -- the marker is owed once the initial
// routing update completes, and the owner ruled on 2026-08-30 that a
// plugin-injected route belongs to that update however the plugin injects it.
//
// VALIDATES: MayPushRoutes reads `send [ update ]` and `send [ raw ]`, and the
// wildcard that grants both.
// PREVENTS: the undercount that let a hand-built UPDATE sit outside the barrier.
// `ze-bgp:peer-raw` was gated on attachment alone, so a raw-capable binding was
// invisible to a count keyed on `send [ update ]` and its routes could arrive
// after the marker that claimed the update was complete.
func TestRoutePushingBindingsCountBothRails(t *testing.T) {
	cases := []struct {
		name  string
		grant testPeerEndpointGrant
		want  bool
	}{
		{"update", sendUpdateOnly("p"), true},
		{"raw", sendRawOnly("p"), true},
		{"wildcard", testPeerEndpointGrant{Name: "p", SendAll: true}, true},
		{"refresh only", testPeerEndpointGrant{Name: "p", Send: []string{bgpevents.SendRefresh}}, false},
		{"attached only", testPeerEndpointGrant{Name: "p", Receive: []string{bgpevents.EventState}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			peer, _ := newAttachedPeer(t, "192.0.2.1", tc.grant)
			newSendPermissionReactor(t, peer)
			g := peer.reactor.DeliveryGraph()
			mayPush := g.MaySend(peer.addrString, "p", bgpevents.SendUpdate) || g.MaySend(peer.addrString, "p", bgpevents.SendRaw)
			assert.Equal(t, tc.want, mayPush)
		})
	}
}

// TestDefaultOriginateFilterFailsClosedWithoutReactor verifies that the
// default-originate conditional filter fails closed when the peer has no
// reactor attached.
//
// VALIDATES: cmd-2 AC-7 guardrail -- a filter that cannot be evaluated
// must not silently originate the default route.
// PREVENTS: A missing reactor/API causing default routes to leak out
// unfiltered while the operator believes the filter is enforcing policy.
func TestDefaultOriginateFilterFailsClosedWithoutReactor(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01020304)
	peer := NewPeer(settings)

	// No reactor attached -- fail-closed branch.
	ok := peer.defaultOriginateFilterAccepts("policy:drop-all", nil)
	assert.False(t, ok, "missing reactor must fail closed to prevent unfiltered origination")
}

// TestDefaultOriginateFilterFailsClosedOnMalformedRef verifies that a
// malformed filter reference (no "<plugin>:<filter>" colon) fails closed
// instead of being silently ignored.
//
// VALIDATES: cmd-2 AC-7 guardrail -- invalid config must not let a
// default route escape without filtering.
// PREVENTS: Typos in filter names ("drop" instead of "policy:drop")
// silently disabling the filter and originating the default.
func TestDefaultOriginateFilterFailsClosedOnMalformedRef(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01020304)
	peer := NewPeer(settings)
	// Attach a reactor so the nil-reactor branch is not taken.
	r := &Reactor{}
	peer.SetReactor(r)

	ok := peer.defaultOriginateFilterAccepts("missing-colon", nil)
	assert.False(t, ok, "malformed filter ref must fail closed")
}

// fakeFilterRawInfo is a filterRawInfo stub that reports a fixed raw flag and
// records the plugin/filter names it was queried with.
type fakeFilterRawInfo struct {
	raw       bool
	gotPlugin string
	gotFilter string
}

func (f *fakeFilterRawInfo) FilterReadsRaw(pluginName, filterName string) bool {
	f.gotPlugin, f.gotFilter = pluginName, filterName
	return f.raw
}

// TestDefaultOriginateRejectsRawFilter verifies a filter declared raw=true is
// rejected as a default-originate gate: the synthetic default route has no wire
// bytes, so a raw filter would evaluate empty hex and decide on nothing.
//
// VALIDATES: L119 -- raw filters bound to default-originate-filter must not
// silently gate on empty hex; fail-closed instead.
// PREVENTS: a raw filter accepting/rejecting the default route based on an empty
// raw payload, silently emitting or suppressing 0.0.0.0/0.
func TestDefaultOriginateRejectsRawFilter(t *testing.T) {
	info := &fakeFilterRawInfo{raw: true}
	rejected := defaultOriginateRejectsRawFilter(info, "policy:raw-thing", "192.0.2.1")
	assert.True(t, rejected, "a raw=true filter must be rejected for default-originate")
	assert.Equal(t, "policy", info.gotPlugin, "ref must be split on ':' before the raw lookup")
	assert.Equal(t, "raw-thing", info.gotFilter)
}

// TestDefaultOriginateAllowsNonRawFilter verifies a text (raw=false) filter is
// not blocked by the raw guard and proceeds to the normal dry-run.
//
// VALIDATES: L119 -- the raw guard only blocks raw filters, leaving text gates working.
// PREVENTS: the raw guard over-reaching and disabling legitimate text filters.
func TestDefaultOriginateAllowsNonRawFilter(t *testing.T) {
	info := &fakeFilterRawInfo{raw: false}
	rejected := defaultOriginateRejectsRawFilter(info, "policy:text-gate", "192.0.2.1")
	assert.False(t, rejected, "a text filter must not be blocked by the raw guard")
}

// TestDefaultOriginateRawGuardIgnoresMalformedRef verifies the raw guard leaves a
// ref without a ':' alone (the caller's colon check already fails it closed), and
// does not perform a lookup on a bogus split.
//
// VALIDATES: L119 -- the raw guard defers malformed refs to the existing check.
// PREVENTS: double-handling / a lookup with an empty filter name.
func TestDefaultOriginateRawGuardIgnoresMalformedRef(t *testing.T) {
	info := &fakeFilterRawInfo{raw: true}
	rejected := defaultOriginateRejectsRawFilter(info, "no-colon", "192.0.2.1")
	assert.False(t, rejected, "malformed ref must be left to the caller's colon check")
	assert.Empty(t, info.gotPlugin, "no lookup should happen on a malformed ref")
}

// The local endpoint and link-local address every default-originate fixture
// shares; each test varies only the peer address against them.
const (
	defaultOriginateLocalAddress = "2001:db8:1::1"
	defaultOriginateLinkLocal    = "fe80::1"
)

// newDefaultOriginatePeer returns a peer with IPv6 default-originate enabled and
// an Established session recording what reaches the wire.
//
// peerAddr decides the peer half of RFC 2545 Section 3's condition, and
// defaultOriginateLocalAddress is both the session's local endpoint and the
// default route's next hop (defaultRouteForAFI, peer_initial_sync.go).
func newDefaultOriginatePeer(t *testing.T, peerAddr string) (*Peer, *recordingConn) {
	t.Helper()
	settings := &PeerSettings{
		Connection:       ConnectionBoth,
		Address:          netip.MustParseAddr(peerAddr),
		LocalAddress:     netip.MustParseAddr(defaultOriginateLocalAddress),
		LinkLocal:        netip.MustParseAddr(defaultOriginateLinkLocal),
		LocalAS:          65000,
		PeerAS:           65001,
		RouterID:         0x01020301,
		DefaultOriginate: map[string]bool{"ipv6/unicast": true},
	}
	peer := NewPeer(settings)
	peer.state.Store(int32(PeerStateEstablished))

	nc := &NegotiatedCapabilities{families: map[family.Family]bool{family.IPv6Unicast: true}}
	peer.negotiated.Store(nc)

	session := NewSession(settings)
	require.NoError(t, session.fsm.Event(fsm.EventManualStart))
	require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
	require.NoError(t, session.fsm.Event(fsm.EventBGPOpen))
	require.NoError(t, session.fsm.Event(fsm.EventKeepaliveMsg))

	conn := &recordingConn{}
	session.mu.Lock()
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, 4096)
	session.mu.Unlock()

	peer.mu.Lock()
	peer.session = session
	negotiateForwardTestFamilies(peer, family.IPv6Unicast)
	peer.mu.Unlock()

	// setEncodingContexts (peer.go) refreshes the link scope at establishment.
	peer.refreshLinkScope()
	peer.testInitialSync().sendingInitialRoutes.Store(1)
	return peer, conn
}

// mpReachIPv6Attr builds the MP_REACH_NLRI attribute a conforming encoder writes
// for an IPv6 unicast route with the given NLRI bytes and next-hop addresses.
//
// RFC 2545 Section 3 wire form: AFI(2) SAFI(1) Length(1) address(es) Reserved(1)
// NLRI. The Length octet is 16 for one address and 32 for two, and the global
// address is always first.
func mpReachIPv6Attr(t *testing.T, nlriBytes []byte, addrs ...string) []byte {
	t.Helper()
	var nh []byte
	for _, a := range addrs {
		b := netip.MustParseAddr(a).As16()
		nh = append(nh, b[:]...)
	}
	value := []byte{0x00, 0x02, 0x01, byte(len(nh))}
	value = append(value, nh...)
	value = append(value, 0x00) // Reserved
	value = append(value, nlriBytes...)
	return append([]byte{0x80, 0x0E, byte(len(value))}, value...)
}

// defaultRouteNLRI is ::/0 on the wire: a prefix length of zero and no address
// octets.
var defaultRouteNLRI = []byte{0x00}

// TestDefaultOriginateAppendsLinkLocalWhenSection3Holds drives RFC 2545 Section 3
// through the default-originate rail, from sendInitialRoutes to the socket.
//
// RFC requirement: RFC2545-3-1 positive -- the Next Hop field of the originated
// default route carries the global IPv6 address of the next hop followed by the
// link-local IPv6 address of the next hop.
//
// RFC requirement: RFC2545-3-2 positive -- the Length of Next Hop Network Address
// octet is 32 (0x20) because a link-local address is also included.
//
// RFC requirement: RFC2545-3-3 positive -- both halves of the condition hold: the
// speaker's connected-scope snapshot includes the entity named by the global
// next hop (2001:db8:1::1) and the peer (2001:db8:1::2).
//
// VALIDATES: the originated ::/0 leaves with the 32-octet form, global first.
// PREVENTS: the default-originate rail emitting the 16-octet form in a case
// Section 3 requires the second address, which no other test covers -- the
// exabgp-compat pair drives the STATIC route rail.
//
// The default's advertised global is this speaker's configured unicast IPv6
// address, distinct from the recipient. The explicit connected-prefix snapshot
// supplies the scope predicate without depending on host interface provisioning
// or claiming third-party entity-adjacency proof.
func TestDefaultOriginateAppendsLinkLocalWhenSection3Holds(t *testing.T) {
	peer, conn := newDefaultOriginatePeer(t, "2001:db8:1::2")
	peer.refreshLinkScopeFrom([]netip.Prefix{
		netip.MustParsePrefix("2001:db8:1::/64"),
	})

	peer.runInitialSyncNow()

	assert.Contains(t, string(conn.written()), string(mpReachIPv6Attr(t, defaultRouteNLRI, "2001:db8:1::1", "fe80::1")),
		"RFC 2545 Section 3: global address first, link-local second, length octet 0x20")
}

// TestDefaultOriginateOmitsLinkLocalWhenPeerOffLink is the other polarity.
//
// RFC requirement: RFC2545-3-3 negative -- the peer half of the condition fails
// (2001:db8:dead:beef::2 sits on no locally connected subnet), so the link-local
// address is NOT included even though the leaf names one.
//
// RFC requirement: RFC2545-3-4 positive -- "in all other cases" the speaker
// advertises only the global address and sets the length octet to 16.
//
// VALIDATES: the same rail emits the 16-octet form when Section 3 excludes the
// second address. Without this row an encoder that always appended would pass the
// positive test above.
func TestDefaultOriginateOmitsLinkLocalWhenPeerOffLink(t *testing.T) {
	peer, conn := newDefaultOriginatePeer(t, "2001:db8:dead:beef::2")
	peer.refreshLinkScopeFrom([]netip.Prefix{
		netip.MustParsePrefix("2001:db8:1::/64"),
	})

	peer.runInitialSyncNow()

	written := string(conn.written())
	assert.Contains(t, written, string(mpReachIPv6Attr(t, defaultRouteNLRI, "2001:db8:1::1")),
		"RFC 2545 Section 3: the global address alone, length octet 0x10")
	assert.NotContains(t, written, string(mpReachIPv6Attr(t, defaultRouteNLRI, "2001:db8:1::1", "fe80::1")),
		"no link-local may be appended when the peer shares no subnet with the speaker")
}

// TestDefaultOriginateRefusesUnusableIPv6NextHop drives default-originate through
// initial synchronization and checks the bytes delivered by the real Session.
//
// RFC requirement: RFC2545-3-1 negative -- unusable IPv6 next hops do not reach
// the originated default route's global-address field.
// RFC requirement: RFC2545-3-1 positive -- a genuine global IPv6 next hop still
// reaches the originated default route's sixteen-octet next-hop field.
// MUTATION: bypass BuildUnicast's IPv6 next-hop admission; the invalid cases must
// emit only End-of-RIB, not an UPDATE announcing ::/0.
func TestDefaultOriginateRefusesUnusableIPv6NextHop(t *testing.T) {
	cases := []struct {
		name     string
		local    netip.Addr
		announce bool
	}{
		{"loopback", netip.MustParseAddr("::1"), false},
		{"unset", netip.Addr{}, false},
		{"ipv4", netip.MustParseAddr("192.0.2.1"), false},
		{"unspecified", netip.MustParseAddr("::"), false},
		{"multicast", netip.MustParseAddr("ff0e::1"), false},
		{"mapped", netip.MustParseAddr("::ffff:192.0.2.1"), true},
		{"link-local", netip.MustParseAddr("fe80::1"), false},
		{"global", netip.MustParseAddr("2001:db8:1::1"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The recipient differs from every candidate next hop: peer-own
			// withholding must not hide a malformed announcement.
			peer, conn := newDefaultOriginatePeer(t, "2001:db8:2::2")
			peer.settings.LocalAddress = tc.local
			peer.refreshLinkScopeFrom(nil)

			// RFC 2545 Section 3 applies to default routes too.
			peer.runInitialSyncNow()

			want := eorWire(family.IPv6Unicast)
			if tc.announce {
				// Header, no withdrawn routes, MP_REACH(::/0) first (RFC 7606
				// Section 5.1), ORIGIN IGP, and AS_SEQUENCE containing four-octet
				// local AS 65000.
				update := []byte{
					0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
					0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
					0x00, 0x3d, 0x02, 0x00, 0x00, 0x00, 0x26,
				}
				wireHop := "2001:db8:1::1"
				if tc.name == "mapped" {
					wireHop = "::ffff:192.0.2.1"
				}
				update = append(update, mpReachIPv6Attr(t, defaultRouteNLRI, wireHop)...)
				update = append(update,
					0x40, 0x01, 0x01, 0x00,
					0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe8,
				)
				want = append(update, want...)
			}
			if got := conn.written(); !bytes.Equal(got, want) {
				t.Fatalf("default-originate with local address %v: wire = %x, want %x", tc.local, got, want)
			}
		})
	}
}

// TestInitialSyncEORSentWhenNeitherSideDeclaredAFamily drives the whole chain a
// peer with no `family` block walks: capability.Negotiate over two OPENs that
// carry no Multiprotocol capability, NewNegotiatedCapabilities over the result,
// then sendInitialRoutes. The minimum-length UPDATE that closes the initial
// routing update must reach the socket.
//
// RFC requirement: RFC4724-4-1 positive -- "The End-of-RIB marker MUST be sent by
// a BGP speaker to its peer once it completes the initial routing update
// (including the case when there is no update to send) for an address family
// after the BGP session is established" (RFC 4724 Section 4). A session where
// neither side advertised a Multiprotocol capability still exchanges IPv4 unicast
// under RFC 4271, so IPv4 unicast is "an address family" here and its marker is
// owed.
//
// VALIDATES: AC-1 and AC-5 -- the marker reaches the wire for a peer configured
// with no family block, and the counter operators and the functional suite's
// initial-sync barrier read moves with it.
// PREVENTS: the silent skip this spec exists to remove. Before the fix in
// capability.Negotiate, both sides contributed the empty set, nc.Families() was
// empty, the End-of-RIB loop never ran, and nothing logged or counted the
// absence: the peer waited forever for a barrier that never arrived.
//
// It negotiates rather than populating the family map, which is the point: the
// sibling tests above build NegotiatedCapabilities directly and so cannot see a
// defect in the producer that fills it.
func TestInitialSyncEORSentWhenNeitherSideDeclaredAFamily(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true)
	peer.negotiated.Store(NewNegotiatedCapabilities(capability.Negotiate(nil, nil, capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001})))

	peer.runInitialSyncNow()

	assert.Equal(t, eorWire(family.IPv4Unicast), conn.written(),
		"a session that declared no Multiprotocol capability still exchanges IPv4 "+
			"unicast, so its End-of-RIB marker is owed (RFC 4724 Section 4)")
	assert.Equal(t, uint32(1), peer.Stats().EORSent, "the marker is counted once")
}

// TestInitialSyncMarkerWaitsForNoProcess pins WHEN the End-of-RIB goes out.
//
// RFC requirement: RFC4724-4-1 positive -- "The End-of-RIB marker MUST be sent by
// a BGP speaker to its peer once it completes the initial routing update ... for
// an address family" (RFC 4724 Section 4). A process which only creates routes
// owns no part of that update: it stands where a peer stands, and ze never
// holds its own marker for a peer's (owner ruling, 2026-09-18, recorded by
// `./le rfc approve`). Such a process declares no replay fence. So the marker
// is owed the moment ze's table is on the wire, and a process that has not
// reported cannot postpone it. TestMarkerFollowsReplayReport has the other
// case: a process that does declare the fence owes a part of the update, and
// the marker follows its report.
//
// VALIDATES: the marker reaches the wire with a route-pushing process named and
// SILENT, and it is the initial-sync marker rather than a second one.
// PREVENTS: the marker waiting on a report again. It used to, and the wait was
// a window rather than a barrier: the queue gate closed and the forwarding rail
// reopened before it, so a route forwarded from another peer could already
// precede the marker that claims to end the initial table, while which side a
// process's own routes landed on depended on a two-second timer.
func TestInitialSyncMarkerWaitsForNoProcess(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	setTestPeerBus(t, peer, testBusBlockForGrants(
		sendUpdateOnly("pusher-one"),
		sendRawOnly("pusher-two"),
		testPeerEndpointGrant{Name: "listener", Receive: []string{bgpevents.EventState}}, // receives events; pushes no route
	))
	peer.resetAPISync([]string{"pusher-one", "pusher-two"})
	peer.raiseReplayFence()

	done := make(chan struct{})
	go func() {
		peer.runInitialSyncNow()
		close(done)
	}()

	require.Eventually(t, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, 2*time.Second, time.Millisecond,
		"the marker must not wait for a process that creates routes")

	assert.False(t, peer.initialUpdateOwed.Load(),
		"neither named process declares the replay fence, so the session raised none")
	assert.Zero(t, creditedReports(peer),
		"neither named process reported, so the session credited no report")
	assert.Equal(t, eorWire(family.IPv4Unicast), conn.written(),
		"the marker follows ze's own table and waits for nobody")
}

// TestInitialSyncBarrierCreditsOnlyTheProcessesItNames pins whose report the
// session credits, and when the reports lower the replay fence. The fence
// (Peer.initialUpdateOwed) parks live forwards behind the peer-up replay of its
// owners, and the automatic End-of-RIB waits for it too. So crediting the wrong
// process would let a live forward, or the marker, overtake that replay.
//
// It reads the credit set and the fence directly rather than the wire: the
// wire says nothing about who was credited.
//
// VALIDATES: a report from a process the expectation set does not name is not
// credited, a repeat report from one it does name is not credited twice, and
// the fence lowers only on the last named process's report.
// PREVENTS: a plugin attached for events alone answering for one that still owes
// its replay, and one talkative process lowering a fence that names two.
func TestInitialSyncBarrierCreditsOnlyTheProcessesItNames(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	setTestPeerBus(t, peer, testBusBlockForGrants(
		sendUpdateOnly("pusher-one"),
		sendRawOnly("pusher-two"),
		testPeerEndpointGrant{Name: "listener", Receive: []string{bgpevents.EventState}}, // receives events; pushes no route
	))
	peer.resetAPISync([]string{"pusher-one", "pusher-two"})
	raiseTestReplayFence(peer, "pusher-one", "pusher-two")

	require.NoError(t, peer.SignalAPIReady(plugin.SenderOf("listener"), peer.session.initialReplay.Load()))
	assert.Zero(t, creditedReports(peer),
		"a report from a process this peer does not name must not be credited: it pushes "+
			"no route into this initial routing update")
	assert.True(t, peer.initialUpdateOwed.Load(),
		"a report from a process this peer does not name must not lower the replay fence")

	require.NoError(t, peer.SignalAPIReady(plugin.SenderOf("pusher-one"), peer.session.initialReplay.Load()))
	require.NoError(t, peer.SignalAPIReady(plugin.SenderOf("pusher-one"), peer.session.initialReplay.Load()))
	assert.Equal(t, 1, creditedReports(peer),
		"a second report from the same process must not be credited twice")
	assert.True(t, peer.initialUpdateOwed.Load(),
		"a second report from the same process must not stand in for the fence owner that has not reported")

	require.NoError(t, peer.SignalAPIReady(plugin.SenderOf("pusher-two"), peer.session.initialReplay.Load()))
	assert.Equal(t, 2, creditedReports(peer),
		"the last named process's report is credited")
	assert.False(t, peer.initialUpdateOwed.Load(),
		"the last named process's report lowers the replay fence")
}

// creditedReports answers how many processes this session has credited a
// `plugin session ready` report from. It reads the set SignalAPIReady writes,
// so it settles the moment SignalAPIReady returns: waiting for an effect on
// the wire would make the negative case a race the test wins by default.
func creditedReports(p *Peer) int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.apiSyncSignalled)
}

// apiSyncReleased reports whether every process in this session's expectation
// set has been credited a report: the fact the deleted apiSyncReady channel
// published, read from the set it was derived from. In the tests that raise
// the replay fence over the same names, it answers what the fence answers.
// An empty set answers false, as the channel did: no report can be credited
// to it, so it never closed. The read settles the moment SignalAPIReady
// returns, so a negative case is not a race the test wins by default.
func apiSyncReleased(p *Peer) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.apiSyncExpected) == 0 {
		return false
	}
	return len(p.apiSyncSignalled) >= len(p.apiSyncExpected)
}

// TestQuiesceWaitsForAPeerStillInItsHandshake pins what "settled" means for a
// peer that has not reached Established.
//
// pendingSync is the fact the bgp-peer-sync quiescer waits on, so it is what
// `request quiesce` answers from. Its other three facts are all set by setState
// AT Established, so before that a peer had none of them and read as settled --
// "no work pending" and "work not started" giving the same answer, which is the
// shape ai/rules/principles.md bans.
//
// VALIDATES: a peer whose session is in OpenSent or OpenConfirm is PENDING,
// because a TCP connection exists and the far end answered, so the session
// resolves either way inside the OPEN hold timer. A peer with no session, or one
// still waiting for its TCP connect, is NOT pending.
// PREVENTS: the daemon being torn down between the OPEN exchange and the
// End-of-RIB. test/plugin/dns-cache-show.ci failed exactly so in a verification
// sweep: its peer received ze's OPEN and then a Cease NOTIFICATION where the
// marker belonged, because the observer's quiesce had answered "done".
// The exclusions matter as much: 52 cases under test/plugin configure a peer
// with nothing listening on the far end, which sits pre-socket for the life of
// the run, and counting THAT as pending would hang every one of their quiesces
// until the 10s subsystem timeout.
func TestQuiesceWaitsForAPeerStillInItsHandshake(t *testing.T) {
	settings := &PeerSettings{
		Connection: ConnectionBoth,
		Address:    netip.MustParseAddr("10.0.0.2"),
		LocalAS:    65000,
		PeerAS:     65001,
		RouterID:   0x01020301,
	}

	peer := NewPeer(settings)
	assert.False(t, peer.pendingSync(),
		"a peer with no session at all owes nothing: there is no handshake to resolve")

	session := NewSession(settings)
	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()

	require.NoError(t, session.fsm.Event(fsm.EventManualStart))
	assert.False(t, peer.pendingSync(),
		"before the TCP connect completes there is no counterparty, and a peer dialing a "+
			"port nobody listens on stays here for the life of the process")

	require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
	require.Equal(t, fsm.StateOpenSent, session.fsm.State())
	assert.True(t, peer.pendingSync(),
		"OpenSent means the socket is up and ze has sent its OPEN, so this peer's whole "+
			"initial routing update is owed and a quiesce must not call it settled")

	require.NoError(t, session.fsm.Event(fsm.EventBGPOpen))
	require.Equal(t, fsm.StateOpenConfirm, session.fsm.State())
	assert.True(t, peer.pendingSync(),
		"OpenConfirm is still mid-handshake: the marker has not been sent and is still owed")

	require.NoError(t, session.fsm.Event(fsm.EventKeepaliveMsg))
	require.Equal(t, fsm.StateEstablished, session.fsm.State())
	assert.False(t, peer.pendingSync(),
		"at Established the handshake arm stands down, and the three initial-sync facts "+
			"setState publishes are what answer from here on")
}

// TestDefaultOriginateFilterReadsDeclaredFields proves a default-originate
// filter that declared route fields judges the default route like any other
// route: it is sent the prefix and next hop of the UPDATE the peer would be
// sent (defaultRouteWire), and its accept lets the route go, where before the
// synthetic route carried no UPDATE and the filter's on-error decided.
func TestDefaultOriginateFilterReadsDeclaredFields(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65000, 65001, 1)
	settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peer := NewPeer(settings)
	transport := &fieldsTransport{reads: map[string][]string{"guard": {"prefix", "next-hop"}}}
	peer.reactor = &Reactor{api: liveFilterServer(t), filterTransportSeam: transport}

	prefix, nextHop := netip.MustParsePrefix("0.0.0.0/0"), netip.MustParseAddr("192.0.2.254")
	ub := message.GetUpdateBuilder(65000, false, true, false)
	defer message.PutUpdateBuilder(ub)
	update, err := ub.BuildUnicast(&message.UnicastParams{Prefix: prefix, NextHop: nextHop, Origin: attribute.OriginIGP})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	sendCtxID, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionSend))
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	wire := defaultRouteWire(update, sendCtxID)
	if !peer.defaultOriginateFilterAccepts("test:guard", wire) {
		t.Fatalf("the default route was refused; the filter was sent %+v", transport.sent)
	}
	if len(transport.sent) != 1 {
		t.Fatalf("the filter was called %d times, want 1", len(transport.sent))
	}
	want := `{"prefix":{"ipv4/unicast":["0.0.0.0/0"]},"next-hop":{"ipv4/unicast":"192.0.2.254"}}`
	if got := string(transport.sent[0].Fields); got != want {
		t.Fatalf("fields = %s, want %s", got, want)
	}
}

// TestDefaultOriginateFilterReadsTheDestinationFacts proves the
// default-originate condition filter runs under the export session the live
// step builds: a filter that declared peer-name is sent the destination
// peer's name. The condition ran under a session holding only the EBGP flag,
// so peer-name answered absent and the filter was sent no fields.
func TestDefaultOriginateFilterReadsTheDestinationFacts(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65000, 65001, 1)
	settings.Name = "edge"
	settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peer := NewPeer(settings)
	transport := &fieldsTransport{reads: map[string][]string{"guard": {"peer-name", "source-peer-name"}}}
	peer.reactor = &Reactor{api: liveFilterServer(t), filterTransportSeam: transport}

	prefix, nextHop := netip.MustParsePrefix("0.0.0.0/0"), netip.MustParseAddr("192.0.2.254")
	ub := message.GetUpdateBuilder(65000, false, true, false)
	defer message.PutUpdateBuilder(ub)
	update, err := ub.BuildUnicast(&message.UnicastParams{Prefix: prefix, NextHop: nextHop, Origin: attribute.OriginIGP})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	sendCtxID, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionSend))
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	peer.defaultOriginateFilterAccepts("test:guard", defaultRouteWire(update, sendCtxID))
	if len(transport.sent) != 1 {
		t.Fatalf("the filter was called %d times, want 1", len(transport.sent))
	}
	want := `{"peer-name":"edge"}`
	if got := string(transport.sent[0].Fields); got != want {
		t.Fatalf("fields = %s, want %s", got, want)
	}
}

// stubLibraryChain stands for a compiled library chain the default-originate
// condition must not inherit: the condition runs its one filter alone.
type stubLibraryChain struct{}

func (stubLibraryChain) Refused() uint64 { return 0 }

func (stubLibraryChain) SameDecisions(other filterapi.LibraryChain) bool {
	_, same := other.(stubLibraryChain)
	return same
}

// SameMembers answers as SameDecisions: the stub runs no member and has no final.
func (s stubLibraryChain) SameMembers(other filterapi.LibraryChain) bool {
	return s.SameDecisions(other)
}

// NamesExternalFilter answers false: the stub runs no member.
func (stubLibraryChain) NamesExternalFilter(_, _ string) bool { return false }

// ExternalFilters answers none: the stub runs no member.
func (stubLibraryChain) ExternalFilters() []filterapi.ExternalFilter { return nil }

// CanAcceptEarly answers false: the stub runs no early-accepting statement.
func (stubLibraryChain) CanAcceptEarly() bool { return false }

// TestDefaultOriginateConditionRunsBesideALibraryChain proves the named
// condition filter is called when the peer's export chain carries a library
// chain. The condition borrows only the export policy's end and compiles its
// own one-member chain (defaultOriginateChain): running the export library in
// its place would skip the condition and send the default route ungated.
func TestDefaultOriginateConditionRunsBesideALibraryChain(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65000, 65001, 1)
	settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept).WithLibrary(stubLibraryChain{})
	peer := NewPeer(settings)
	transport := &fieldsTransport{reads: map[string][]string{"guard": {"prefix"}}}
	peer.reactor = &Reactor{api: liveFilterServer(t), filterTransportSeam: transport}

	prefix, nextHop := netip.MustParsePrefix("0.0.0.0/0"), netip.MustParseAddr("192.0.2.254")
	ub := message.GetUpdateBuilder(65000, false, true, false)
	defer message.PutUpdateBuilder(ub)
	update, err := ub.BuildUnicast(&message.UnicastParams{Prefix: prefix, NextHop: nextHop, Origin: attribute.OriginIGP})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	sendCtxID, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionSend))
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	peer.defaultOriginateFilterAccepts("test:guard", defaultRouteWire(update, sendCtxID))
	if len(transport.sent) != 1 {
		t.Fatalf("the condition filter was called %d times, want 1", len(transport.sent))
	}
}
