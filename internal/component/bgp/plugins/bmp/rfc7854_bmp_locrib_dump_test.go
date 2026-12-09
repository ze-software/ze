// Design: docs/guide/bmp.md -- Loc-RIB dump scope table, completion order, and idle deadline
// RFC: standards/rfc/short/rfc7854.md
// RFC: standards/rfc/short/rfc4724.md
// RFC: standards/rfc/short/rfc9069.md

package bmp

import (
	"bytes"
	"encoding/binary"
	"log/slog"
	"math"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/replay"
)

func testDumpBatch(fam family.Family, token uint64, prefix, nextHop string) *ribevents.BestChangeBatch {
	return &ribevents.BestChangeBatch{
		Protocol: "bgp",
		Family:   fam,
		ReplayID: token,
		Changes: []ribevents.BestChangeEntry{{
			Action:     ribevents.BestChangeAdd,
			Attributes: locRIBPathAttrs(65001),
			Prefix:     netip.MustParsePrefix(prefix),
			NextHop:    netip.MustParseAddr(nextHop),
			ASPath:     []uint32{65001},
		}},
	}
}

func endOfRIBFamily(rm *RouteMonitoring) (family.Family, bool) {
	if !isEndOfRIB(rm) {
		return family.Family{}, false
	}
	body := rm.BGPUpdate[message.HeaderLen:]
	if len(body) == 4 && bytes.Equal(body, []byte{0, 0, 0, 0}) {
		return family.IPv4Unicast, true
	}
	if len(body) == 10 {
		afi := family.AFI(binary.BigEndian.Uint16(body[7:9]))
		safi := family.SAFI(body[9])
		return family.Family{AFI: afi, SAFI: safi}, true
	}
	return family.Family{}, false
}

func recordingConnClosed(c *recordingConn) bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

// RFC requirement: RFC7854-3.3-1 positive -- "Once it has sent all the routes
// for a given peer, it MUST send an End-of-RIB message for that peer."
// With a queued RIB whose delivery runs after ReplayRequest.Emit returns, every
// dumped Route Monitoring precedes the IPv4 and IPv6 End-of-RIB markers.
func TestDumpMarkersFollowRoutesWithQueuedRIB(t *testing.T) {
	// VALIDATES: AC-1 -- against a queued RIB that answers after
	// ReplayRequest.Emit returns, Peer Up precedes all dumped IPv4 and IPv6
	// Route Monitoring messages, and both End-of-RIB markers follow the last
	// dumped route.
	// PREVENTS: emitReplayRequest closing dumpFamilies synchronously on Emit
	// return, which sent End-of-RIB markers before the queued RIB delivered
	// any routes.
	bus := newLocRIBTestBus()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	release := make(chan struct{})
	reqSeen := make(chan uint64, 1)
	rib := startQueuedTestRIB(t, bus, func(req *replay.Request) {
		reqSeen <- req.ReplayID
		<-release
		if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, req.ReplayID, "10.20.30.0/24", "192.0.2.1")); err != nil {
			t.Errorf("ipv4 batch emit: %v", err)
		}
		if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv6Unicast, req.ReplayID, "2001:db8::/32", "2001:db8::1")); err != nil {
			t.Errorf("ipv6 batch emit: %v", err)
		}
		if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: req.ReplayID}); err != nil {
			t.Errorf("replay-complete emit: %v", err)
		}
	})

	conn := newRecordingConn()
	ss := newTestSession(t, "queued-order", conn)
	bp := &BMPPlugin{
		senders:  []*senderSession{ss},
		identity: &localIdentity{asn: 65000, routerID: 0x01020305},
		stopCh:   make(chan struct{}),
	}

	bp.startLocRIB()
	t.Cleanup(bp.stopLocRIB)

	select {
	case <-reqSeen:
	case <-time.After(5 * time.Second):
		t.Fatal("queued RIB never received ReplayRequest")
	}

	// Emit has returned while the RIB has not delivered a single batch yet:
	// no End-of-RIB may have been written.
	waitQueueDrained(t, ss)
	require.Empty(t, conn.written(), "no End-of-RIB or Peer Up may be sent before the queued RIB delivers")

	close(release)
	rib.waitCompleted(t, 1)
	waitQueueDrained(t, ss)

	msgs := decodeBMPStream(t, conn.written())
	require.Len(t, msgs, 5, "want Peer Up + 2 routes + 2 End-of-RIB markers")

	up, ok := msgs[0].(*PeerUp)
	require.True(t, ok, "message 0 = %T, want *PeerUp", msgs[0])
	assert.Equal(t, PeerTypeLocRIB, up.Peer.PeerType)

	for i := 1; i <= 2; i++ {
		rm, ok := msgs[i].(*RouteMonitoring)
		require.True(t, ok, "message %d = %T, want *RouteMonitoring", i, msgs[i])
		assert.False(t, isEndOfRIB(rm), "message %d is an End-of-RIB before all dumped routes arrived", i)
		assert.Equal(t, PeerTypeLocRIB, rm.Peer.PeerType)
	}

	seenEOR := map[family.Family]bool{}
	for i := 3; i <= 4; i++ {
		rm, ok := msgs[i].(*RouteMonitoring)
		require.True(t, ok, "message %d = %T, want *RouteMonitoring (End-of-RIB)", i, msgs[i])
		fam, isEOR := endOfRIBFamily(rm)
		require.True(t, isEOR, "message %d is not an End-of-RIB marker", i)
		seenEOR[fam] = true
	}
	assert.True(t, seenEOR[family.IPv4Unicast], "missing IPv4 unicast End-of-RIB")
	assert.True(t, seenEOR[family.IPv6Unicast], "missing IPv6 unicast End-of-RIB")
}

func TestDumpEmptyFamilyClosedOnCompletion(t *testing.T) {
	// VALIDATES: AC-2 and AC-3 -- RFC 4724 Section 4 requires an End-of-RIB
	// marker per family even when a family has zero routes; both markers arrive
	// only after ReplayComplete, after any populated family's routes.
	// PREVENTS: an empty family waiting forever or closing before a populated
	// family finishes.
	t.Run("ipv6-only-closes-both-after-route", func(t *testing.T) {
		bus := newLocRIBTestBus()
		setEventBus(bus)
		t.Cleanup(func() { eventBusPtr.Store(nil) })

		rib := startQueuedTestRIB(t, bus, func(req *replay.Request) {
			if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv6Unicast, req.ReplayID, "2001:db8::/32", "2001:db8::1")); err != nil {
				t.Errorf("ipv6 batch emit: %v", err)
			}
			if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: req.ReplayID}); err != nil {
				t.Errorf("replay-complete emit: %v", err)
			}
		})

		conn := newRecordingConn()
		ss := newTestSession(t, "v6-only", conn)
		bp := &BMPPlugin{
			senders:  []*senderSession{ss},
			identity: &localIdentity{asn: 65000, routerID: 0x01020305},
			stopCh:   make(chan struct{}),
		}
		bp.startLocRIB()
		t.Cleanup(bp.stopLocRIB)

		rib.waitCompleted(t, 1)
		waitQueueDrained(t, ss)

		msgs := decodeBMPStream(t, conn.written())
		require.Len(t, msgs, 4, "want Peer Up + 1 IPv6 route + 2 End-of-RIB markers")
		_, ok := msgs[0].(*PeerUp)
		require.True(t, ok, "message 0 must be Peer Up")

		route, ok := msgs[1].(*RouteMonitoring)
		require.True(t, ok, "message 1 must be Route Monitoring")
		require.False(t, isEndOfRIB(route), "message 1 must be the IPv6 route, before both End-of-RIB markers")

		seenEOR := map[family.Family]bool{}
		for i := 2; i <= 3; i++ {
			rm, ok := msgs[i].(*RouteMonitoring)
			require.True(t, ok)
			fam, isEOR := endOfRIBFamily(rm)
			require.True(t, isEOR, "message %d must be an End-of-RIB marker", i)
			seenEOR[fam] = true
		}
		assert.True(t, seenEOR[family.IPv4Unicast], "empty IPv4 family must still receive End-of-RIB")
		assert.True(t, seenEOR[family.IPv6Unicast], "populated IPv6 family must receive End-of-RIB")
	})

	t.Run("empty-table-closes-both-after-peer-up", func(t *testing.T) {
		bus := newLocRIBTestBus()
		setEventBus(bus)
		t.Cleanup(func() { eventBusPtr.Store(nil) })

		rib := startQueuedTestRIB(t, bus, func(req *replay.Request) {
			if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: req.ReplayID}); err != nil {
				t.Errorf("replay-complete emit: %v", err)
			}
		})

		conn := newRecordingConn()
		ss := newTestSession(t, "empty", conn)
		bp := &BMPPlugin{
			senders:  []*senderSession{ss},
			identity: &localIdentity{asn: 65000, routerID: 0x01020305},
			stopCh:   make(chan struct{}),
		}
		bp.startLocRIB()
		t.Cleanup(bp.stopLocRIB)

		rib.waitCompleted(t, 1)
		waitQueueDrained(t, ss)

		msgs := decodeBMPStream(t, conn.written())
		require.Len(t, msgs, 3, "want Peer Up + 2 End-of-RIB markers")
		_, ok := msgs[0].(*PeerUp)
		require.True(t, ok, "Peer Up must precede End-of-RIB on an empty table")

		seenEOR := map[family.Family]bool{}
		for i := 1; i <= 2; i++ {
			rm, ok := msgs[i].(*RouteMonitoring)
			require.True(t, ok)
			fam, isEOR := endOfRIBFamily(rm)
			require.True(t, isEOR, "message %d must be an End-of-RIB marker", i)
			seenEOR[fam] = true
		}
		assert.True(t, seenEOR[family.IPv4Unicast])
		assert.True(t, seenEOR[family.IPv6Unicast])
	})
}

func TestDumpScopeNarrowsToItsCollector(t *testing.T) {
	// VALIDATES: AC-4 -- two collectors requesting dumps concurrently each
	// receive only their own dump and markers, while incremental changes still
	// fan out to both.
	// PREVENTS: dump batches leaking across collectors or closing another
	// collector's families.
	bus := newLocRIBTestBus()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	var callNum atomic.Int32
	rib := startQueuedTestRIB(t, bus, func(req *replay.Request) {
		n := callNum.Add(1)
		prefix := "10.0.0.0/24"
		switch n {
		case 2:
			prefix = "10.11.0.0/24"
		case 3:
			prefix = "10.22.0.0/24"
		}
		if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, req.ReplayID, prefix, "192.0.2.1")); err != nil {
			t.Errorf("batch emit: %v", err)
		}
		if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: req.ReplayID}); err != nil {
			t.Errorf("replay-complete emit: %v", err)
		}
	})

	connA, connB := newRecordingConn(), newRecordingConn()
	ssA := newTestSession(t, "collector-a", connA)
	ssB := newTestSession(t, "collector-b", connB)
	bp := &BMPPlugin{
		senders:  []*senderSession{ssA, ssB},
		identity: &localIdentity{asn: 65000, routerID: 0x01020305},
		stopCh:   make(chan struct{}),
	}

	bp.startLocRIB()
	t.Cleanup(bp.stopLocRIB)
	rib.waitCompleted(t, 1)
	waitQueueDrained(t, ssA)
	waitQueueDrained(t, ssB)
	connA.reset()
	connB.reset()

	bp.requestLocRIBDump(ssA) // call 2 -> 10.11.0.0/24
	bp.requestLocRIBDump(ssB) // call 3 -> 10.22.0.0/24
	rib.waitCompleted(t, 3)

	// Incremental update must still reach both collectors.
	if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, 0, "10.33.0.0/24", "192.0.2.1")); err != nil {
		t.Fatalf("incremental emit: %v", err)
	}
	waitQueueDrained(t, ssA)
	waitQueueDrained(t, ssB)

	checkCollector := func(name string, raw []byte, wantPrefix, forbidPrefix []byte) {
		t.Helper()
		var sawWant, sawIncr bool
		var eors int
		for _, m := range decodeBMPStream(t, raw) {
			rm, ok := m.(*RouteMonitoring)
			if !ok {
				continue
			}
			if isEndOfRIB(rm) {
				eors++
				continue
			}
			if bytes.Contains(rm.BGPUpdate, forbidPrefix) {
				t.Errorf("%s received another collector's dump route %x", name, forbidPrefix)
			}
			if bytes.Contains(rm.BGPUpdate, wantPrefix) {
				sawWant = true
			}
			if bytes.Contains(rm.BGPUpdate, []byte{24, 10, 33, 0}) {
				sawIncr = true
			}
		}
		assert.True(t, sawWant, "%s missed its own dump route", name)
		assert.True(t, sawIncr, "%s missed incremental route", name)
		assert.Equal(t, len(dumpFamilies), eors, "%s End-of-RIB count", name)
	}

	checkCollector("collector-a", connA.written(), []byte{24, 10, 11, 0}, []byte{24, 10, 22, 0})
	checkCollector("collector-b", connB.written(), []byte{24, 10, 22, 0}, []byte{24, 10, 11, 0})
}

func TestForeignReplayClosesNoFamilyDuringDump(t *testing.T) {
	// VALIDATES: AC-5 -- a replay.Broadcast replay arriving while a targeted
	// BMP dump is in flight fans out Route Monitoring to every collector and
	// closes no family; the BMP dump still closes on its own ReplayComplete.
	// PREVENTS: a foreign subsystem's replay or its ReplayComplete closing a
	// BMP dump prematurely or narrowing foreign routes to one collector.
	bus := newLocRIBTestBus()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	var dumpNum atomic.Int32
	releaseDump := make(chan struct{})
	dumpRequested := make(chan struct{}, 1)
	rib := startQueuedTestRIB(t, bus, func(req *replay.Request) {
		if dumpNum.Add(1) == 2 {
			dumpRequested <- struct{}{}
			<-releaseDump
		}
		if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv6Unicast, req.ReplayID, "2001:db8::/32", "2001:db8::1")); err != nil {
			t.Errorf("dump batch emit: %v", err)
		}
		if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: req.ReplayID}); err != nil {
			t.Errorf("dump complete emit: %v", err)
		}
	})

	connA, connB := newRecordingConn(), newRecordingConn()
	ssA := newTestSession(t, "dumping", connA)
	ssB := newTestSession(t, "observer", connB)
	bp := &BMPPlugin{
		senders:  []*senderSession{ssA, ssB},
		identity: &localIdentity{asn: 65000, routerID: 0x01020305},
		stopCh:   make(chan struct{}),
	}
	bp.startLocRIB()
	t.Cleanup(bp.stopLocRIB)
	rib.waitCompleted(t, 1)
	waitQueueDrained(t, ssA)
	waitQueueDrained(t, ssB)
	connA.reset()
	connB.reset()

	// Start a targeted dump for ssA and pause the RIB mid-dump.
	bp.requestLocRIBDump(ssA)
	select {
	case <-dumpRequested:
	case <-time.After(5 * time.Second):
		t.Fatal("targeted dump request never reached stand-in RIB")
	}

	// Foreign subsystem broadcasts its own replay and completion while ssA's dump
	// is still open.
	if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, replay.Broadcast, "10.99.0.0/24", "192.0.2.9")); err != nil {
		t.Fatalf("foreign broadcast emit: %v", err)
	}
	if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: replay.Broadcast}); err != nil {
		t.Fatalf("foreign broadcast complete emit: %v", err)
	}
	waitQueueDrained(t, ssA)
	waitQueueDrained(t, ssB)

	countStream := func(raw []byte) (routes, eors int) {
		for _, m := range decodeBMPStream(t, raw) {
			rm, ok := m.(*RouteMonitoring)
			if !ok {
				continue
			}
			if isEndOfRIB(rm) {
				eors++
			} else {
				routes++
			}
		}
		return routes, eors
	}

	routesA, eorsA := countStream(connA.written())
	routesB, eorsB := countStream(connB.written())
	assert.Equal(t, 1, routesA, "dumping collector must still receive foreign broadcast route")
	assert.Equal(t, 0, eorsA, "foreign broadcast replay must close no family")
	assert.Equal(t, 1, routesB, "other collector must receive foreign broadcast route")
	assert.Equal(t, 0, eorsB, "other collector must receive no End-of-RIB")

	// Finish ssA's dump: ssA gets its route + both markers, ssB gets nothing more.
	close(releaseDump)
	rib.waitCompleted(t, 2)
	waitQueueDrained(t, ssA)
	waitQueueDrained(t, ssB)

	routesA, eorsA = countStream(connA.written())
	routesB, eorsB = countStream(connB.written())
	assert.Equal(t, 2, routesA, "dumping collector should have foreign + own dump route")
	assert.Equal(t, len(dumpFamilies), eorsA, "dumping collector should now have both End-of-RIB markers")
	assert.Equal(t, 1, routesB, "other collector must receive none of ssA's dump routes")
	assert.Equal(t, 0, eorsB, "other collector must receive no End-of-RIB from ssA's dump")
}

func TestDumpDeadlineResetsSessionWithoutMarker(t *testing.T) {
	// VALIDATES: AC-7 and R-3 -- when the RIB never answers a dump, the idle
	// deadline logs a WARN naming the collector and idle timeout, resets the
	// collector session with no End-of-RIB and no Termination, and drops any
	// late batch arriving for that expired token without leaking it.
	// PREVENTS: a collector hanging forever or receiving a false End-of-RIB
	// after bgp-rib dies mid-dump.
	logs := &bmpSyncWriter{}
	prevLogger := logger()
	setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(prevLogger) })

	bus := newLocRIBTestBus()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	var expiredToken atomic.Uint64
	unsub := ribevents.ReplayRequest.Subscribe(bus, func(req *replay.Request) {
		expiredToken.Store(req.ReplayID)
	})
	t.Cleanup(unsub)

	conn := newRecordingConn()
	ss := newTestSession(t, "silent-rib", conn)
	otherConn := newRecordingConn()
	otherSS := newTestSession(t, "other-healthy", otherConn)
	bp := &BMPPlugin{
		senders:         []*senderSession{ss, otherSS},
		identity:        &localIdentity{asn: 65000, routerID: 0x01020305},
		dumpIdleTimeout: 40 * time.Millisecond,
		stopCh:          make(chan struct{}),
	}

	bp.startLocRIB()
	t.Cleanup(bp.stopLocRIB)

	// Wait for both sessions in the initial dump to be reset at the idle deadline.
	waitFor(t, 5*time.Second, func() bool {
		return recordingConnClosed(conn) && ss.currentConn() == nil
	})

	for _, m := range decodeBMPStream(t, conn.written()) {
		switch v := m.(type) {
		case *RouteMonitoring:
			if isEndOfRIB(v) {
				t.Error("timed-out dump sent an End-of-RIB marker")
			}
		case *Termination:
			t.Error("timed-out dump sent a Termination message")
		}
	}

	// resetExpiredDumpTargets writes its WARN after resetSession has closed the
	// connection, so the closed connection seen above does not mean the line is
	// written yet: wait for silent-rib's reset line before reading the log.
	waitFor(t, 5*time.Second, func() bool {
		for line := range strings.Lines(logs.String()) {
			if strings.Contains(line, "collector=silent-rib") && strings.Contains(line, "idle-timeout=") {
				return true
			}
		}
		return false
	})
	logOut := logs.String()
	assert.Contains(t, logOut, "collector=silent-rib")
	assert.Contains(t, logOut, "idle-timeout=40ms")
	assert.Contains(t, logOut, "code="+codeDoctorBMPLocRIBInert)

	// Re-attach another collector and emit a late batch with the expired token:
	// it must be dropped with a warning rather than fanning out.
	healthyConn := newRecordingConn()
	ss.writeMu.Lock()
	ss.connMu.Lock()
	ss.conn = healthyConn
	ss.connMu.Unlock()
	ss.writeMu.Unlock()

	if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, expiredToken.Load(), "10.77.0.0/24", "192.0.2.7")); err != nil {
		t.Fatalf("late batch emit: %v", err)
	}
	waitQueueDrained(t, ss)
	assert.Empty(t, healthyConn.written(), "late batch for expired token must not leak to any collector")
	assert.Contains(t, logs.String(), "unknown or expired dump token")
}

func TestDumpDeadlineRestartsOnBatch(t *testing.T) {
	// VALIDATES: AC-8 -- a slow dump that keeps producing batches past one idle
	// deadline restarts its deadline on each claimed batch and finishes with
	// End-of-RIB markers on ReplayComplete without resetting the session.
	// PREVENTS: a wall-clock timeout aborting a healthy large-table dump.
	bus := newLocRIBTestBus()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	const idleTimeout = 90 * time.Millisecond
	const stepGap = 40 * time.Millisecond
	const batches = 4 // total > idleTimeout, each gap < idleTimeout

	rib := startQueuedTestRIB(t, bus, func(req *replay.Request) {
		for i := range batches {
			time.Sleep(stepGap)
			prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 40, byte(i), 0}), 24).String()
			if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, req.ReplayID, prefix, "192.0.2.1")); err != nil {
				t.Errorf("batch %d emit: %v", i, err)
			}
		}
		if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: req.ReplayID}); err != nil {
			t.Errorf("replay-complete emit: %v", err)
		}
	})

	conn := newRecordingConn()
	ss := newTestSession(t, "slow-healthy", conn)
	bp := &BMPPlugin{
		senders:         []*senderSession{ss},
		identity:        &localIdentity{asn: 65000, routerID: 0x01020305},
		dumpIdleTimeout: idleTimeout,
		stopCh:          make(chan struct{}),
	}

	bp.startLocRIB()
	t.Cleanup(bp.stopLocRIB)

	rib.waitCompleted(t, 1)
	waitQueueDrained(t, ss)

	assert.False(t, recordingConnClosed(conn), "progressing dump must not reset its collector connection")
	assert.Equal(t, conn, ss.currentConn(), "active connection must remain intact")

	var routes, eors int
	for _, m := range decodeBMPStream(t, conn.written()) {
		rm, ok := m.(*RouteMonitoring)
		if !ok {
			continue
		}
		if isEndOfRIB(rm) {
			eors++
		} else {
			routes++
		}
	}
	assert.Equal(t, batches, routes, "all batches of the slow dump must arrive")
	assert.Equal(t, len(dumpFamilies), eors, "both families must close on ReplayComplete")
}

func TestDumpWithNoRIBClosesAtOnce(t *testing.T) {
	// VALIDATES: A-3 -- when ReplayRequest.Emit returns 0 plugin-process
	// subscribers, BMP removes the scope and emits End-of-RIB markers for every
	// dump family immediately without waiting for ReplayComplete or the idle
	// deadline.
	// PREVENTS: a collector hanging for 30s and resetting when bgp-rib is not
	// subscribed yet.
	bus := newLocRIBTestBus() // zero ReplayRequest subscribers
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	conn := newRecordingConn()
	ss := newTestSession(t, "no-rib", conn)
	bp := &BMPPlugin{
		senders:         []*senderSession{ss},
		identity:        &localIdentity{asn: 65000, routerID: 0x01020305},
		dumpIdleTimeout: 5 * time.Second,
		stopCh:          make(chan struct{}),
	}

	bp.startLocRIB()
	t.Cleanup(bp.stopLocRIB)
	waitQueueDrained(t, ss)

	msgs := decodeBMPStream(t, conn.written())
	require.Len(t, msgs, 3, "want Peer Up + 2 End-of-RIB markers immediately")
	_, ok := msgs[0].(*PeerUp)
	require.True(t, ok, "Peer Up must precede End-of-RIB")

	seenEOR := map[family.Family]bool{}
	for i := 1; i <= 2; i++ {
		rm, ok := msgs[i].(*RouteMonitoring)
		require.True(t, ok)
		fam, isEOR := endOfRIBFamily(rm)
		require.True(t, isEOR)
		seenEOR[fam] = true
	}
	assert.True(t, seenEOR[family.IPv4Unicast])
	assert.True(t, seenEOR[family.IPv6Unicast])

	bp.dumpMu.Lock()
	remaining := len(bp.dumpScopes)
	bp.dumpMu.Unlock()
	assert.Equal(t, 0, remaining, "scope must be removed after immediate close")
}

func TestDumpScopeBoundToItsConnection(t *testing.T) {
	// VALIDATES: AC-10 -- when a collector reconnects while its previous
	// connection's dump is still unanswered, the new connection receives none
	// of the old dump's Route Monitoring or End-of-RIB markers (old dump drops
	// are counted silently under reason disconnected), and receives only its
	// own Peer Up, dump, and markers; an expired old dump also leaves the new
	// connection untouched.
	// PREVENTS: a queued replay requested on connection 1 delivering routes or
	// End-of-RIB markers onto connection 2 ahead of connection 2's own dump.
	reg := &bmpTestMetrics{}
	SetMetricsRegistry(reg)
	t.Cleanup(func() { SetMetricsRegistry(nil) })

	logs := &bmpSyncWriter{}
	prevLogger := logger()
	setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(prevLogger) })

	bus := newLocRIBTestBus()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	var mu sync.Mutex
	reqs := make([]*replay.Request, 0, 2)
	reqNotify := make(chan struct{}, 4)
	unsub := ribevents.ReplayRequest.Subscribe(bus, func(req *replay.Request) {
		mu.Lock()
		reqs = append(reqs, req)
		mu.Unlock()
		reqNotify <- struct{}{}
	})
	t.Cleanup(unsub)

	conn1 := newRecordingConn()
	ss := newTestSession(t, "reconnect-bound", conn1)
	bp := &BMPPlugin{
		senders:  []*senderSession{ss},
		identity: &localIdentity{asn: 65000, routerID: 0x01020305},
		stopCh:   make(chan struct{}),
	}

	bp.startLocRIB() // dump 1 bound to conn1
	t.Cleanup(bp.stopLocRIB)
	<-reqNotify

	// Collector drops conn1 and opens conn2 before the RIB answers dump 1.
	conn2 := newRecordingConn()
	ss.writeMu.Lock()
	ss.connMu.Lock()
	ss.conn = conn2
	ss.connMu.Unlock()
	ss.locRIBUpSent.Store(false)
	ss.writeMu.Unlock()

	bp.requestLocRIBDump(ss) // dump 2 bound to conn2
	<-reqNotify

	mu.Lock()
	token1 := reqs[0].ReplayID
	token2 := reqs[1].ReplayID
	mu.Unlock()

	// RIB answers dump 1 (stale conn1) first.
	if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, token1, "10.11.0.0/24", "192.0.2.1")); err != nil {
		t.Fatalf("dump 1 batch emit: %v", err)
	}
	if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: token1}); err != nil {
		t.Fatalf("dump 1 complete emit: %v", err)
	}
	waitQueueDrained(t, ss)

	assert.Empty(t, conn2.written(), "conn2 must receive nothing from conn1's dump")
	assert.Empty(t, logs.String(), "drops for replaced connection must log no warning")
	drops := reg.vecs[metricBMPMessageDrops]
	require.NotNil(t, drops)
	assert.Positive(t, drops.value(ss.name, bmpMsgKindLocRIBRoute, dropReasonDisconnected),
		"old dump's Route Monitoring must be counted under disconnected")
	assert.Equal(t, float64(len(dumpFamilies)), drops.value(ss.name, bmpMsgKindLocRIBEOR, dropReasonDisconnected),
		"old dump's End-of-RIB markers must be counted under disconnected")

	// Now RIB answers dump 2 (conn2).
	if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, token2, "10.22.0.0/24", "192.0.2.2")); err != nil {
		t.Fatalf("dump 2 batch emit: %v", err)
	}
	if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: token2}); err != nil {
		t.Fatalf("dump 2 complete emit: %v", err)
	}
	waitQueueDrained(t, ss)

	msgs := decodeBMPStream(t, conn2.written())
	require.Len(t, msgs, 4, "conn2 wants Peer Up + its 1 route + 2 End-of-RIB markers")
	_, ok := msgs[0].(*PeerUp)
	require.True(t, ok, "conn2 must open with Peer Up")
	rm, ok := msgs[1].(*RouteMonitoring)
	require.True(t, ok)
	assert.False(t, isEndOfRIB(rm))
	assert.True(t, bytes.Contains(rm.BGPUpdate, []byte{24, 10, 22, 0}), "conn2 must carry dump 2's prefix")
	assert.False(t, bytes.Contains(rm.BGPUpdate, []byte{24, 10, 11, 0}), "conn2 must never carry dump 1's prefix")
	for i := 2; i <= 3; i++ {
		eor, ok := msgs[i].(*RouteMonitoring)
		require.True(t, ok)
		assert.True(t, isEndOfRIB(eor), "message %d must be an End-of-RIB marker", i)
	}

	// An idle-deadline reset targeting conn1 must also leave conn2 untouched.
	assert.False(t, ss.resetSession(conn1, "loc-rib-dump-timeout"), "resetSession for stale conn1 must be a no-op")
	assert.Equal(t, conn2, ss.currentConn(), "conn2 must remain active after stale conn1 reset")
	assert.False(t, recordingConnClosed(conn2), "conn2 must not be closed by stale conn1 reset")
}

func TestStartDumpSkipsUnconnectedCollector(t *testing.T) {
	// VALIDATES: AC-11 -- startLocRIB requests a dump only for sessions already
	// connected; an unconnected session receives nothing of that dump and gets
	// its own complete dump (routes before markers) when it later connects.
	// PREVENTS: an unconnected session being bound to a nil connection or
	// receiving markers from an earlier startLocRIB dump after it connects.
	bus := newLocRIBTestBus()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })

	rib := startQueuedTestRIB(t, bus, func(req *replay.Request) {
		if _, err := ribevents.BestChange.Emit(bus, testDumpBatch(family.IPv4Unicast, req.ReplayID, "10.50.0.0/24", "192.0.2.5")); err != nil {
			t.Errorf("batch emit: %v", err)
		}
		if _, err := ribevents.ReplayComplete.Emit(bus, &replay.Request{ReplayID: req.ReplayID}); err != nil {
			t.Errorf("replay-complete emit: %v", err)
		}
	})

	connA := newRecordingConn()
	ssA := newTestSession(t, "already-connected", connA)
	ssB := newTestSession(t, "connects-later", nil)

	bp := &BMPPlugin{
		senders:  []*senderSession{ssA, ssB},
		identity: &localIdentity{asn: 65000, routerID: 0x01020305},
		stopCh:   make(chan struct{}),
	}

	bp.startLocRIB()
	t.Cleanup(bp.stopLocRIB)
	rib.waitCompleted(t, 1)
	waitQueueDrained(t, ssA)

	msgsA := decodeBMPStream(t, connA.written())
	require.Len(t, msgsA, 4, "already-connected collector wants Peer Up + route + 2 EORs")
	assert.False(t, ssB.locRIBUpSent.Load(), "unconnected collector must not be touched by startLocRIB's dump")

	// Clear connA to prove ssB's later connect dump does not leak back to ssA.
	connA.reset()

	// ssB now connects and triggers its onConnected dump.
	connB := newRecordingConn()
	ssB.writeMu.Lock()
	ssB.connMu.Lock()
	ssB.conn = connB
	ssB.connMu.Unlock()
	ssB.writeMu.Unlock()

	bp.requestLocRIBDump(ssB)
	rib.waitCompleted(t, 2)
	waitQueueDrained(t, ssB)
	waitQueueDrained(t, ssA)

	assert.Empty(t, connA.written(), "ssB's connect dump must not reach ssA")

	msgsB := decodeBMPStream(t, connB.written())
	require.Len(t, msgsB, 4, "late-connecting collector wants Peer Up + route + 2 EORs")
	_, ok := msgsB[0].(*PeerUp)
	require.True(t, ok, "Peer Up must come first")
	rm, ok := msgsB[1].(*RouteMonitoring)
	require.True(t, ok)
	assert.False(t, isEndOfRIB(rm), "route must precede End-of-RIB")
	for i := 2; i <= 3; i++ {
		eor, ok := msgsB[i].(*RouteMonitoring)
		require.True(t, ok)
		assert.True(t, isEndOfRIB(eor), "message %d must be End-of-RIB", i)
	}
}

func TestDumpDeadlineResetReportedOnce(t *testing.T) {
	// VALIDATES: AC-12 -- when the dump idle deadline resets a collector whose
	// drain goroutine is blocked in a socket write, the reset is logged once
	// under the Loc-RIB timeout warning and drainLoop skips reporting the write
	// failed by that deliberate close.
	// PREVENTS: a single dump timeout raising a duplicate drain write-error
	// warning, metric drop, and doctor event.
	h := newOverflowReportHarness(t)
	wedged := newWedgedConn()
	ss := newTestSession(t, "timeout-once", wedged)
	h.wire(ss)

	blockDrain(t, ss, wedged)

	bus := newLocRIBTestBus()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })
	unsub := ribevents.ReplayRequest.Subscribe(bus, func(*replay.Request) {})
	t.Cleanup(unsub)

	h.bp.senders = []*senderSession{ss}
	h.bp.identity = &localIdentity{asn: 65000, routerID: 0x01020305}
	h.bp.dumpIdleTimeout = 40 * time.Millisecond

	h.bp.startLocRIB()
	t.Cleanup(h.bp.stopLocRIB)

	waitFor(t, 5*time.Second, func() bool { return wedged.isClosed() && ss.currentConn() == nil })

	// Barrier: install a successor connection and enqueue a frame so the single
	// drain goroutine has finished handling the failed write on wedged before
	// we inspect the counters and logs.
	next := newRecordingConn()
	frame := []byte{Version, 0, 0, 0, 6, MsgInitiation}
	ss.writeMu.Lock()
	ss.connMu.Lock()
	ss.conn = next
	ss.connMu.Unlock()
	err := ss.enqueueLocked(frame)
	ss.writeMu.Unlock()
	require.NoError(t, err)
	waitFor(t, 5*time.Second, func() bool { return bytes.Equal(next.written(), frame) })
	h.issues.Flush()

	assert.Equal(t, int32(0), h.drainReports.Load(), "drainLoop must not report the write failed by resetSession")
	assert.Equal(t, float64(0), h.drops(ss.name, bmpMsgKindDrain, dropReasonWriteError))
	assert.Equal(t, 1, strings.Count(h.logs.String(), "code="+codeDoctorBMPLocRIBInert),
		"one dump timeout must log one WARN:\n%s", h.logs.String())
	assert.Equal(t, 0, strings.Count(h.logs.String(), "code="+codeDoctorBMPSenderDeliveryFailed),
		"drainLoop must not log a second delivery-failed WARN:\n%s", h.logs.String())
}

func TestDumpTokenAllocationSkipsSentinels(t *testing.T) {
	// VALIDATES: Boundary test -- dump token allocation stays in
	// [1, math.MaxUint64-1], skipping both 0 (incremental) and
	// replay.Broadcast (math.MaxUint64) on wraparound.
	// PREVENTS: a wrapped counter producing an incremental or broadcast token.
	var counter atomic.Uint64
	assert.Equal(t, uint64(1), nextDumpTokenFrom(&counter), "first valid token must be 1")

	counter.Store(math.MaxUint64 - 2)
	assert.Equal(t, uint64(math.MaxUint64-1), nextDumpTokenFrom(&counter), "last valid token must be MaxUint64-1")
	wrapped := nextDumpTokenFrom(&counter)
	assert.NotEqual(t, uint64(0), wrapped, "must never emit 0 (incremental)")
	assert.NotEqual(t, replay.Broadcast, wrapped, "must never emit replay.Broadcast")
	assert.Equal(t, uint64(1), wrapped, "wraparound after MaxUint64-1 must land on 1")
}

func TestDumpIdleTimeoutFallback(t *testing.T) {
	// VALIDATES: Boundary test -- dumpIdleTimeout <= 0 falls back to
	// locRIBDumpIdleTimeout (30s), while any positive duration is honored.
	// PREVENTS: a zero or negative test override expiring dumps immediately.
	bp := &BMPPlugin{}
	bp.dumpMu.Lock()
	assert.Equal(t, locRIBDumpIdleTimeout, bp.dumpTimeoutLocked(), "zero must fall back to 30s")
	bp.dumpIdleTimeout = -5 * time.Second
	assert.Equal(t, locRIBDumpIdleTimeout, bp.dumpTimeoutLocked(), "negative must fall back to 30s")
	bp.dumpIdleTimeout = 250 * time.Millisecond
	assert.Equal(t, 250*time.Millisecond, bp.dumpTimeoutLocked(), "positive override must be honored")
	bp.dumpMu.Unlock()
}
