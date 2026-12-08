// Design: docs/architecture/behavior/peer-lifecycle.md -- the initial sync drains the announcements queued for its session
// Related: peer_queued_announce.go -- queuedAnnounceRunLocked and buildQueuedAnnounceLocked, the framing these tests pin
// Related: peer_initial_sync_join_test.go -- startSyncJoinNeighborWith and holdStaticPhase, which hold the sync while routes are queued
// Related: rfc4724_rapid_reconnect_test.go -- readInitialUpdate, the UPDATEs a session is sent before its End-of-RIB

package reactor

import (
	"bufio"
	"encoding/binary"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// queuedRunPrefixes are the three routes the wire tests queue, and
// queuedRunNLRIs each one's NLRI as an UPDATE carries it: the prefix length,
// then the three octets of the /24.
var (
	queuedRunPrefixes = []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24"}
	queuedRunNLRIs    = [][]byte{{24, 192, 0, 2}, {24, 198, 51, 100}, {24, 203, 0, 113}}
)

// updateNLRI returns the NLRI field of the UPDATE in frame, a whole BGP message
// (RFC 4271 Section 4.3: withdrawn routes length, withdrawn routes, total path
// attribute length, path attributes, then the NLRI to the end of the message).
func updateNLRI(t *testing.T, frame []byte) []byte {
	t.Helper()
	require.GreaterOrEqual(t, len(frame), message.HeaderLen+4, "an UPDATE holds its two length fields")
	withdrawn := int(binary.BigEndian.Uint16(frame[message.HeaderLen:]))
	attrsAt := message.HeaderLen + 2 + withdrawn
	require.GreaterOrEqual(t, len(frame), attrsAt+2, "the withdrawn routes run past the UPDATE")
	attrs := int(binary.BigEndian.Uint16(frame[attrsAt:]))
	require.GreaterOrEqual(t, len(frame), attrsAt+2+attrs, "the path attributes run past the UPDATE")
	return frame[attrsAt+2+attrs:]
}

// queuedRunCommand is one command announcing prefixes, IPv4 unicast with an
// explicit next hop, as queueAnnounceForPeerWithFallback hands it to the peer.
func queuedRunCommand(prefixes ...string) *queuedAnnounceBatch {
	nlris := make([]nlri.NLRI, 0, len(prefixes))
	for _, prefix := range prefixes {
		nlris = append(nlris, nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(prefix), 0, false))
	}
	return &queuedAnnounceBatch{nlris: nlris, nextHop: netip.MustParseAddr("10.0.0.1"), nextHopPolicy: bgptypes.NextHopExplicit, replay: bgptypes.ReplayNone}
}

// queueHeldSyncRoutes starts a neighbor whose first session's sync is held
// before its queue drain, queues queuedRunPrefixes for that session (the first
// two as one command would, under one batch number, the third on its own), lets
// the sync go and returns the NLRI field of every UPDATE the far end read
// before the IPv4 End-of-RIB.
func queueHeldSyncRoutes(t *testing.T, configure func(*PeerSettings)) [][]byte {
	t.Helper()
	// RFC 8212 Section 3: an EBGP peer with no export policy is sent no routes,
	// so the peer accepts at the end of its export chain.
	n, _ := startSyncJoinNeighborWith(t, func(settings *PeerSettings) {
		settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
		configure(settings)
	})
	static := holdStaticPhase(t, n.peer)
	conn := n.accept(t)
	n.establish(t, conn, 90)
	awaitSessionsEstablished(t, n.peer, 1)

	queued, err := n.peer.queueAnnounceBatch(queuedRunCommand(queuedRunPrefixes[:2]...))
	require.NoError(t, err, "the session's queue gate must be closed while its sync is held")
	require.Equal(t, 2, queued, "the queue takes the whole command")
	require.NoError(t, n.peer.QueueAnnounce(testRoute(queuedRunPrefixes[2]), bgptypes.NextHopExplicit, bgptypes.ReplayNone),
		"the session's queue gate must be closed while its sync is held")
	static.release()

	updates := readInitialUpdate(t, conn)
	fields := make([][]byte, len(updates))
	for i, update := range updates {
		fields[i] = updateNLRI(t, update)
	}
	return fields
}

// TestQueuedCommandBatchLeavesAsOneUpdate checks that the routes one command
// queued before the initial sync ended reach the wire framed as the direct
// write frames them: together.
//
// VALIDATES: two routes queued under one batch number while the session's sync
// is held, then a third queued on its own, leave as two UPDATEs before the
// End-of-RIB: the first carries both NLRIs of the batch, in order, the second
// the lone route.
// PREVENTS: one UPDATE per queued route, which made a command's framing depend
// on whether it arrived before or after the sync ended
// (test/exabgp-compat api-attributes-path).
func TestQueuedCommandBatchLeavesAsOneUpdate(t *testing.T) {
	fields := queueHeldSyncRoutes(t, func(*PeerSettings) {})

	grouped := append(append([]byte{}, queuedRunNLRIs[0]...), queuedRunNLRIs[1]...)
	require.Equal(t, [][]byte{grouped, queuedRunNLRIs[2]}, fields,
		"the command's two routes must share one UPDATE, and the route queued alone must follow in its own")
}

// TestQueuedCommandBatchUngroupedPeer checks the other half of the pair: a peer
// that does not group updates is sent one UPDATE per route by the drain, as by
// the direct write.
//
// VALIDATES: with `group-updates false` the same three queued routes leave as
// three UPDATEs of one NLRI each, in queue order.
// PREVENTS: a drain that groups a command's routes for a peer whose operator
// asked for one route per UPDATE.
func TestQueuedCommandBatchUngroupedPeer(t *testing.T) {
	fields := queueHeldSyncRoutes(t, func(settings *PeerSettings) {
		settings.GroupUpdates = false
	})

	require.Equal(t, queuedRunNLRIs, fields,
		"a peer that does not group updates must be sent each queued route in its own UPDATE")
}

// queuedRunRoute is a queued announcement of the index-th /32 under 10.0.0.0/8.
func queuedRunRoute(index int) *rib.Route {
	addr := netip.AddrFrom4([4]byte{10, byte(index >> 16), byte(index >> 8), byte(index)})
	n := nlri.NewINET(family.IPv4Unicast, netip.PrefixFrom(addr, 32), 0, false)
	return rib.NewRouteWithASPath(n, netip.MustParseAddr("192.0.2.1"), nil, nil)
}

// TestQueuedAnnounceRunBoundaries checks where a run ends, on the queue alone.
//
// VALIDATES: a run takes the announcements of the same batch that follow
// without a gap, counts a retired one as part of it, ends at a withdrawal, at
// another batch and at a route queued alone, never starts from a route queued
// alone, holds one route for a peer that does not group updates, and ends
// before the NLRI that would pass the NLRI build buffer.
// PREVENTS: a run that reorders a command's routes around another caller's
// operation, joins two commands, or outgrows the one build buffer.
func TestQueuedAnnounceRunBoundaries(t *testing.T) {
	announce := func(index int, batch uint64, retired bool) peerOp {
		return peerOp{Type: PeerOpAnnounce, Route: queuedRunRoute(index), Batch: batch, Retired: retired}
	}
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))

	peer.mu.Lock()
	defer peer.mu.Unlock()
	peer.opQueue = []peerOp{
		announce(0, 1, false),
		announce(1, 1, true),
		announce(2, 1, false),
		{Type: PeerOpWithdraw},
		announce(3, 1, false),
		announce(4, 2, false),
		announce(5, 2, false),
		announce(6, 0, false),
		announce(7, 0, false),
	}

	require.Len(t, peer.queuedAnnounceRunLocked(0, false, queuedBuildOctets), 2, "the run holds the retired entry and the route after it, and ends at the withdrawal")
	require.Empty(t, peer.queuedAnnounceRunLocked(4, false, queuedBuildOctets), "a run ends at the first route of another batch")
	require.Len(t, peer.queuedAnnounceRunLocked(5, false, queuedBuildOctets), 1, "the second batch is a run of its own, and ends at a route queued alone")
	require.Empty(t, peer.queuedAnnounceRunLocked(7, false, queuedBuildOctets), "a route queued alone starts no run, whatever follows it")
	require.Empty(t, peer.queuedAnnounceRunLocked(8, false, queuedBuildOctets), "a run ends with the queue")

	unit := peer.buildQueuedAnnounceLocked(make([]byte, queuedBuildOctets), make([]byte, queuedBuildOctets), 0, netip.MustParseAddr("192.0.2.1"), false, "192.0.2.1")
	require.NotNil(t, unit.update, "a run of two /32 routes fits the build buffer")
	require.Equal(t, 3, unit.entries, "the unit answers for the retired entry too")
	require.Equal(t, 2, unit.routes, "the retired entry carries no route")
	require.Equal(t, []byte{32, 10, 0, 0, 0, 32, 10, 0, 0, 2}, unit.update.NLRI,
		"the unit carries the two live routes in queue order and leaves the retired one out")

	peer.settings.GroupUpdates = false
	require.Empty(t, peer.queuedAnnounceRunLocked(0, false, queuedBuildOctets), "a peer that does not group updates is sent every route alone")
	peer.settings.GroupUpdates = true

	// A /32 is five octets on the wire, so a 4096-octet NLRI buffer holds 819.
	const fits = queuedBuildOctets / 5
	peer.opQueue = peer.opQueue[:0]
	for index := range fits + 50 {
		peer.opQueue = append(peer.opQueue, announce(index, 3, false))
	}
	require.Len(t, peer.queuedAnnounceRunLocked(0, false, queuedBuildOctets), fits-1,
		"the run ends before the NLRI that would pass the NLRI build buffer")
}

// queuedBuildOctets is the size of each pooled build buffer the drains take
// (getBuildBuf), and of each the direct write takes for a command.
const queuedBuildOctets = 4096

// queuedRunPeer is an EBGP peer whose opQueue holds one command announcing
// routes, as queueAnnounceBatch leaves it, ready for buildQueuedAnnounceLocked.
// The caller MUST hold peer.mu while it reads the queue.
func queuedRunPeer(routes []*rib.Route) *Peer {
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	for _, route := range routes {
		peer.opQueue = append(peer.opQueue, peerOp{Type: PeerOpAnnounce, Route: route, Batch: 1})
	}
	return peer
}

// queuedOversizeCount is how many queued-rail builds the announce metrics
// counted as too large at the attributes stage (logRIBRouteTooLarge).
func queuedOversizeCount(reg *announceFakeRegistry) int {
	if reg.vec == nil {
		return 0
	}
	counter := reg.vec.counters[announceRailQueued+"|"+announceStageAttributes]
	if counter == nil {
		return 0
	}
	return counter.n
}

// ipv6RunRoutes are count IPv6 unicast /128 routes under 2001:db8::/32, each
// carrying attrs, with a global next hop: IPv6 unicast leaves in MP_REACH_NLRI.
func ipv6RunRoutes(count int, attrs []attribute.Attribute) []*rib.Route {
	routes := make([]*rib.Route, 0, count)
	for index := range count {
		addr := netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 14: byte(index >> 8), 15: byte(index)})
		n := nlri.NewINET(family.IPv6Unicast, netip.PrefixFrom(addr, 128), 0, false)
		routes = append(routes, rib.NewRouteWithASPath(n, netip.MustParseAddr("2001:db8::1"), attrs, nil))
	}
	return routes
}

// TestQueuedCommandNotSplitByDrain drives the announce rail with the session's
// gate closed and runs the final drain at the rail's first context read that
// finds anything queued (drainBetweenContext). Before the command was queued
// under one p.mu hold, that read came between two of its NLRIs: the drain took
// the first alone and the rest left directly in a second UPDATE.
//
// VALIDATES: the drain finds the whole command queued and sends it as ONE
// UPDATE carrying the three prefixes in order, and leaves nothing parked.
// PREVENTS: a drain that observes part of a command and splits its framing.
func TestQueuedCommandNotSplitByDrain(t *testing.T) {
	peer, conn := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
	adapter := groupUpdatesReactor([]*Peer{peer}, false)
	peer.testInitialSync().sendingInitialRoutes.Store(1)
	require.True(t, peer.shouldQueue(), "the rail reads the gate closed while the sync is owed")

	ctx := &drainBetweenContext{Context: t.Context(), peer: peer}
	require.NoError(t, adapter.AnnounceNLRIBatch(ctx, selector.All(), gateRailBatch(), plugin.OperatorSender()))
	require.True(t, ctx.drained, "the drain MUST run once the rail queued the command")

	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1, "the command MUST leave in one UPDATE")
	require.Equal(t, gateRailPrefixes, updatePrefixes(t, bodies[0], false), "the UPDATE carries the command's prefixes in order")
	requireGateSettled(t, peer)
}

// TestQueueAnnounceBatchGateAndCap checks the two reads queueAnnounceBatch
// makes once for a whole command.
//
// VALIDATES: an open gate queues none of the command and answers
// errQueueGateOpen with zero queued, so the rail sends it whole and directly; a
// queue with room for two of three NLRIs takes the first two, in order, under
// one batch number, and answers ErrOpQueueFull with two queued.
// PREVENTS: a command split between the queue and the direct write, and a cap
// refusal that misreports how many NLRIs were queued.
func TestQueueAnnounceBatchGateAndCap(t *testing.T) {
	open := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	open.state.Store(int32(PeerStateEstablished))
	queued, err := open.queueAnnounceBatch(queuedRunCommand(queuedRunPrefixes...))
	require.ErrorIs(t, err, errQueueGateOpen, "an Established peer with no sync owed has its gate open")
	require.Zero(t, queued, "an open gate queues none of the command")
	require.Empty(t, open.opQueue, "nothing is parked behind an open gate")

	full := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	full.opQueueMax = 2
	queued, err = full.queueAnnounceBatch(queuedRunCommand(queuedRunPrefixes...))
	require.ErrorIs(t, err, ErrOpQueueFull)
	require.Equal(t, 2, queued, "the queue takes the NLRIs that fit")
	full.mu.Lock()
	defer full.mu.Unlock()
	require.Len(t, full.opQueue, 2)
	require.NotZero(t, full.opQueue[0].Batch, "a command's routes carry a batch number")
	require.Equal(t, full.opQueue[0].Batch, full.opQueue[1].Batch, "one command, one batch number")
	require.Equal(t, queuedRunPrefixes[0], full.opQueue[0].Route.NLRI().String(), "the first NLRI is queued first")
	require.Equal(t, queuedRunPrefixes[1], full.opQueue[1].Route.NLRI().String(), "then the second")
}

// TestQueuedCommandBatchFinalDrain checks the framing of the drain that closes
// the gate (drainAndCloseQueueGate), as the main drain's is checked above.
//
// VALIDATES: three commands of two, one and two NLRIs, queued through the
// announce rail while the gate is closed, leave the final drain as three
// UPDATEs, each carrying exactly its own command's NLRIs, in order.
// PREVENTS: a final drain that frames one UPDATE per queued route, or joins
// two commands, while the main drain groups them.
func TestQueuedCommandBatchFinalDrain(t *testing.T) {
	peer, conn := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
	adapter := groupUpdatesReactor([]*Peer{peer}, false)
	peer.testInitialSync().sendingInitialRoutes.Store(1)

	commands := [][]netip.Prefix{
		{netip.MustParsePrefix("10.30.0.0/24"), netip.MustParsePrefix("10.30.1.0/24")},
		{netip.MustParsePrefix("10.30.2.0/24")},
		{netip.MustParsePrefix("10.30.3.0/24"), netip.MustParsePrefix("10.30.4.0/24")},
	}
	for _, prefixes := range commands {
		batch := gateRailBatch()
		batch.NLRIs = batch.NLRIs[:0]
		for _, prefix := range prefixes {
			batch.NLRIs = append(batch.NLRIs, nlri.NewINET(family.IPv4Unicast, prefix, 0, false))
		}
		require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
	}
	require.Empty(t, conn.written(), "every command is queued while the gate is closed")

	require.False(t, peer.drainAndCloseQueueGate(peer.testInitialSync(), peer.addrString, message.MaxMsgLen))
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, len(commands), "each command leaves in one UPDATE of its own")
	for i, prefixes := range commands {
		require.Equal(t, prefixes, updatePrefixes(t, bodies[i], false), "UPDATE %d carries command %d whole", i, i)
	}
	requireGateSettled(t, peer)
}

// TestQueuedRunHalvesWhenAttributesOverflow checks the fallback of a run whose
// MP_REACH_NLRI does not fit the attribute buffer beside 2800 octets of
// COMMUNITIES: 100 IPv6 /128 routes carry 1700 octets of NLRI.
//
// VALIDATES: the run is halved until it builds, the drain then reaches every
// remaining route in runs of its own, all 100 routes are built, and no route
// is counted or logged as too large.
// PREVENTS: the rest of a run dropped after a failed grouped build, and an
// oversize WARN and metric for a route that was then sent.
func TestQueuedRunHalvesWhenAttributesOverflow(t *testing.T) {
	resetAnnounceMetrics(t)
	reg := &announceFakeRegistry{}
	setAnnounceMetricsRegistry(reg)

	const total = 100
	peer := queuedRunPeer(ipv6RunRoutes(total, []attribute.Attribute{bigCommunities(700)}))
	peer.mu.Lock()
	defer peer.mu.Unlock()

	attrBuf, nlriBuf := make([]byte, queuedBuildOctets), make([]byte, queuedBuildOctets)
	routes, units := 0, 0
	for start := 0; start < len(peer.opQueue); units++ {
		unit := peer.buildQueuedAnnounceLocked(attrBuf, nlriBuf, start, netip.MustParseAddr("2001:db8::1"), false, "192.0.2.1")
		require.NotNil(t, unit.update, "every run builds once halved (entry %d)", start)
		if start == 0 {
			require.Less(t, unit.entries, total, "the whole run cannot fit, so it was halved")
		}
		routes += unit.routes
		start += unit.entries
	}
	require.Equal(t, total, routes, "no route of the run is dropped")
	require.Greater(t, units, 1, "the run left in several UPDATEs")
	require.Zero(t, queuedOversizeCount(reg), "a grouped build that did not fit is not a route not sent")
}

// TestQueuedRunRefusedWholeWhenAttributesAloneOverflow checks a run whose
// attributes alone do not fit the attribute buffer: 4400 octets of COMMUNITIES
// on every route, IPv4 unicast, so no NLRI shares the attribute buffer.
//
// VALIDATES: the run is refused whole after one grouped build and one build of
// its first route, answers for all its entries and routes, and is logged and
// counted once, naming how many routes it held.
// PREVENTS: a halving down to one route per build under p.mu, which cost about
// log2 of the run's length in failed builds for each route and one warning per
// route, for attributes every route of the run carries.
func TestQueuedRunRefusedWholeWhenAttributesAloneOverflow(t *testing.T) {
	resetAnnounceMetrics(t)
	reg := &announceFakeRegistry{}
	setAnnounceMetricsRegistry(reg)
	routesLog := captureRoutesLog(t)

	const total = 8
	routes := make([]*rib.Route, 0, total)
	for index := range total {
		route := queuedRunRoute(index)
		routes = append(routes, rib.NewRouteWithASPath(route.NLRI(), route.NextHop(), []attribute.Attribute{bigCommunities(1100)}, nil))
	}
	peer := queuedRunPeer(routes)
	peer.mu.Lock()
	defer peer.mu.Unlock()

	unit := peer.buildQueuedAnnounceLocked(make([]byte, queuedBuildOctets), make([]byte, queuedBuildOctets), 0, netip.MustParseAddr("192.0.2.1"), false, "192.0.2.1")
	require.Nil(t, unit.update, "attributes larger than the buffer build nothing")
	require.Equal(t, total, unit.entries, "the refused build answers for the whole run")
	require.Equal(t, total, unit.routes, "every route of the run is refused, so every one is charged")
	require.Equal(t, 1, queuedOversizeCount(reg), "the refused run is counted once, not once per route or per halving")
	require.Equal(t, 1, strings.Count(routesLog.String(), "queued route rejected"), "the refused run is logged once")
	require.Contains(t, routesLog.String(), "nlri-count=8", "the line names how many routes the run held")
}

// TestQueuedFailedSendChargesOnlyUnsentRoutes checks what the final drain
// charges when a run's split send fails part way: the first chunk reaches the
// wire and the second chunk's write fails.
//
// The run is 819 /32 routes, 4095 octets of NLRI, which the split at 4096
// octets per message cuts in two. A one-octet write buffer hands each UPDATE
// straight to the connection, so the second chunk's own write fails and no
// part of it was accepted (splitUpdateFailure.partial stays false). The
// connection error is not route-scoped, so the drain's line for it is logged
// at debug level, and the session teardown reports the connection loss.
//
// VALIDATES: the routes charged (recordOriginRefusal) are exactly those the
// failed chunk carried, and the drain's line names the first of them and
// their count.
// PREVENTS: a failed send charging, or naming, routes that reached the peer:
// queuedUnitUnsentLocked answering the whole unit makes the charge 819.
func TestQueuedFailedSendChargesOnlyUnsentRoutes(t *testing.T) {
	routesLog := &syncBuffer{}
	t.Cleanup(swapRoutesLogger(slog.New(slog.NewTextHandler(routesLog, &slog.HandlerOptions{Level: slog.LevelDebug}))))

	peer, _ := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
	conn := &failAfterConn{writesLeft: 1}
	session := peer.testInitialSync()
	session.mu.Lock()
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, 1)
	session.mu.Unlock()
	session.sendingInitialRoutes.Store(1)

	const total = queuedBuildOctets / 5
	prefixes := make([]string, 0, total)
	for index := range total {
		prefixes = append(prefixes, netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(index >> 16), byte(index >> 8), byte(index)}), 32).String())
	}
	queued, err := peer.queueAnnounceBatch(queuedRunCommand(prefixes...))
	require.NoError(t, err)
	require.Equal(t, total, queued, "the queue takes the whole command")

	require.False(t, peer.drainAndCloseQueueGate(session, peer.addrString, message.MaxMsgLen))
	sent := wirePrefixes(t, conn.written(), false)
	require.NotEmpty(t, sent, "the first chunk reaches the wire")
	require.Less(t, len(sent), total, "the second chunk's write fails")
	unsent := total - len(sent)

	peer.refusals.mu.Lock()
	var charged uint64
	if peer.refusals.data != nil {
		charged = peer.refusals.data.counts[routeWriteFailed]
	}
	peer.refusals.mu.Unlock()
	require.Equal(t, uint64(unsent), charged, "only the routes of the chunk that failed are charged") //nolint:gosec // G115: unsent is below 819.
	require.Contains(t, routesLog.String(), "nlri="+prefixes[len(sent)]+" ", "the line names the first route not sent")
	require.Contains(t, routesLog.String(), "routes="+strconv.Itoa(unsent)+" ", "the line names how many routes were not sent")
}

// TestQueuedRunIPv6MPReach checks a run in a family that carries its NLRIs in
// MP_REACH_NLRI.
//
// VALIDATES: three IPv6 unicast routes of one command build one UPDATE whose
// own NLRI field is empty and whose MP_REACH_NLRI carries the three NLRIs, in
// queue order.
// PREVENTS: grouping that only works for the IPv4 NLRI field.
func TestQueuedRunIPv6MPReach(t *testing.T) {
	routes := ipv6RunRoutes(3, nil)
	peer := queuedRunPeer(routes)
	peer.mu.Lock()
	defer peer.mu.Unlock()

	unit := peer.buildQueuedAnnounceLocked(make([]byte, queuedBuildOctets), make([]byte, queuedBuildOctets), 0, netip.MustParseAddr("2001:db8::1"), false, "192.0.2.1")
	require.NotNil(t, unit.update)
	require.Equal(t, 3, unit.routes, "the run carries the command's three routes")
	require.Empty(t, unit.update.NLRI, "IPv6 unicast carries no NLRI in the UPDATE's own field")
	_, _, reach, found := attribute.AttrFind(unit.update.PathAttributes, attribute.AttrMPReachNLRI)
	require.True(t, found, "the routes leave in MP_REACH_NLRI")
	start, ok := message.MPNLRIStart(uint8(attribute.AttrMPReachNLRI), reach)
	require.True(t, ok)
	// ipv6RunRoutes numbers its routes in the last octet: 2001:db8::, ::1, ::2.
	var want []byte
	for index := range routes {
		want = append(want, 128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, byte(index))
	}
	require.Equal(t, want, reach[start:], "MP_REACH_NLRI carries the three /128 NLRIs in queue order")
}

// TestQueuedRunAddPathIDs checks a run toward a peer with ADD-PATH send.
//
// VALIDATES: each NLRI of the run is written with its own Path Identifier
// before it (RFC 7911 Section 3), in queue order.
// PREVENTS: a run that writes the first route's Path Identifier only, or none.
func TestQueuedRunAddPathIDs(t *testing.T) {
	routes := make([]*rib.Route, 0, 2)
	for index, prefix := range []string{"192.0.2.0/24", "198.51.100.0/24"} {
		n := nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(prefix), uint32(index+7), true) //nolint:gosec // G115: two small ids.
		routes = append(routes, rib.NewRouteWithASPath(n, netip.MustParseAddr("192.0.2.1"), nil, nil))
	}
	peer := queuedRunPeer(routes)
	peer.mu.Lock()
	defer peer.mu.Unlock()

	unit := peer.buildQueuedAnnounceLocked(make([]byte, queuedBuildOctets), make([]byte, queuedBuildOctets), 0, netip.MustParseAddr("192.0.2.1"), true, "192.0.2.1")
	require.NotNil(t, unit.update)
	require.Equal(t, []byte{0, 0, 0, 7, 24, 192, 0, 2, 0, 0, 0, 8, 24, 198, 51, 100}, unit.update.NLRI,
		"each NLRI carries its own Path Identifier, in queue order")
}
