// RFC: standards/rfc/short/rfc9069.md
//
// The RFC 9069 obligations a walk of the source text found and the summary did
// not declare: the per-peer Timestamp, the VRF/Table Name Information TLV, the
// peer type locally sourced routes are conveyed with, and the receiver's duty
// to read the Peer Up capabilities.

package bmp

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// locRIBTestPlugin returns a plugin with one piped collector session and the
// configured identity every Loc-RIB producer stamps on its per-peer header.
// The returned conn is the collector end.
func locRIBTestPlugin(t *testing.T) (*bmpPlugin, net.Conn) {
	t.Helper()
	server, client := net.Pipe()
	t.Cleanup(func() {
		closeLog(server, "server-pipe")
		closeLog(client, "client-pipe")
	})
	ss := &senderSession{name: "test", conn: client, stopCh: make(chan struct{})}
	bp := &bmpPlugin{
		senders:   []*senderSession{ss},
		openCache: map[string]*openPair{"10.0.0.1": {sent: makeBGPOpen(65000, 0x01020305)}},
		identity:  &localIdentity{asn: 65000, routerID: 0x01020305},
	}
	return bp, server
}

// oneBestChange is one best-change batch carrying a single IPv4 best path.
// replayID 0 is an incremental change and any other value is a full-table
// replay (replay.IsReplay).
func oneBestChange(replayID uint64) *ribevents.BestChangeBatch {
	return &ribevents.BestChangeBatch{
		Protocol: "bgp",
		Family:   family.IPv4Unicast,
		ReplayID: replayID,
		Changes: []ribevents.BestChangeEntry{{
			Action:     ribevents.BestChangeAdd,
			Attributes: locRIBPathAttrs(65001),
			Prefix:     netip.MustParsePrefix("10.20.30.0/24"),
			NextHop:    netip.MustParseAddr("192.0.2.1"),
			ASPath:     []uint32{65001},
		}},
	}
}

// readLocRIBPeerUpThenRM reads the Peer Up and the Route Monitoring one
// best-change batch produces, in that order.
//
// The producer runs on the TEST goroutine and this reads afterwards, which the
// session's transmit queue makes possible: a producer enqueues and returns, and
// the session's own drain goroutine does the socket write (sender_drain.go
// enqueueLocked). Driving the producer on a goroutine of its own would put a
// panic inside it out of `go test`'s reach, and a break that reddens nothing it
// can attribute proves nothing (rfc/discrimination/README.md).
func readLocRIBPeerUpThenRM(t *testing.T, conn net.Conn) (*PeerUp, *RouteMonitoring) {
	t.Helper()
	first, err := readBMPFromPipe(conn)
	if err != nil {
		t.Fatalf("read peer up: %v", err)
	}
	up, ok := first.(*PeerUp)
	if !ok {
		t.Fatalf("first message = %T, want *PeerUp", first)
	}
	second, err := readBMPFromPipe(conn)
	if err != nil {
		t.Fatalf("read route monitoring: %v", err)
	}
	mon, ok := second.(*RouteMonitoring)
	if !ok {
		t.Fatalf("second message = %T, want *RouteMonitoring", second)
	}
	return up, mon
}

// RFC requirement: RFC9069-5.1-1 positive -- RFC 9069 Section 5.1: "Timestamp: The time
// when the encapsulated routes were installed in the Loc-RIB, expressed in seconds and
// microseconds since midnight (zero hour), January 1, 1970 (UTC)." An incremental best
// change is delivered on the goroutine that installed it, so the Route Monitoring carrying
// it reports that install: a timestamp inside the window this test brackets.
func TestLocRIBIncrementalRouteMonitoringCarriesTheInstallTime(t *testing.T) {
	// VALIDATES: RFC 9069 Section 5.1 -- an incremental Loc-RIB Route Monitoring
	// reports the time its routes entered the Loc-RIB.
	bp, conn := locRIBTestPlugin(t)

	before := time.Now().Add(-2 * time.Second).Unix()
	bp.handleBestChange(oneBestChange(0))
	_, mon := readLocRIBPeerUpThenRM(t, conn)
	after := time.Now().Add(2 * time.Second).Unix()

	got := int64(mon.Peer.TimestampSec)
	if got == 0 {
		t.Fatal("RFC 9069 Section 5.1: an incremental Loc-RIB Route Monitoring reports the install time, and zero says the time is unavailable")
	}
	if got < before || got > after {
		t.Errorf("TimestampSec = %d, want the install time within [%d, %d]", got, before, after)
	}
}

// RFC requirement: RFC9069-5.1-1 negative -- the same sentence's own answer for the case
// ze cannot report: "If zero, the time is unavailable." A full-table replay re-reads a
// table installed at times nobody recorded, and the Peer Up that precedes it encapsulates
// no route at all, so both carry zero. An implementation reading a wall clock into the
// field -- which is what ze did until 2026-09-01 -- passes the positive above and fails
// here, because it dates every replayed route to the moment the collector connected.
func TestLocRIBReplayAndPeerUpCarryNoTimestamp(t *testing.T) {
	// PREVENTS: a wall-clock read standing in for an install time nobody
	// recorded, which dates every replayed route to the collector's connect.
	bp, conn := locRIBTestPlugin(t)

	bp.handleBestChange(oneBestChange(replay.Broadcast))
	up, mon := readLocRIBPeerUpThenRM(t, conn)

	if up.Peer.TimestampSec != 0 || up.Peer.TimestampUsec != 0 {
		t.Errorf("Peer Up Timestamp = (%d, %d), want (0, 0): a Peer Up encapsulates no route",
			up.Peer.TimestampSec, up.Peer.TimestampUsec)
	}
	if mon.Peer.TimestampSec != 0 || mon.Peer.TimestampUsec != 0 {
		t.Errorf("replay Route Monitoring Timestamp = (%d, %d), want (0, 0): the install time of a replayed route is unavailable",
			mon.Peer.TimestampSec, mon.Peer.TimestampUsec)
	}
}

// RFC requirement: RFC9069-4.2-1 positive -- RFC 9069 Section 4.2: "If locally sourced
// routes are communicated using BMP, they MUST be conveyed using the Loc-RIB Instance Peer
// Type." The Loc-RIB feed is the path that communicates them, and both messages it emits
// -- the Peer Up announcing the emulated peer and the Route Monitoring carrying the route
// -- carry Peer Type 3.
func TestLocRIBFeedConveysRoutesWithTheLocRIBPeerType(t *testing.T) {
	// VALIDATES: RFC 9069 Section 4.2 -- locally sourced routes reach a collector
	// under Peer Type 3.
	bp, conn := locRIBTestPlugin(t)

	bp.handleBestChange(oneBestChange(0))
	up, mon := readLocRIBPeerUpThenRM(t, conn)

	if up.Peer.PeerType != PeerTypeLocRIB {
		t.Errorf("Peer Up PeerType = %d, want %d (Loc-RIB Instance Peer)", up.Peer.PeerType, PeerTypeLocRIB)
	}
	if mon.Peer.PeerType != PeerTypeLocRIB {
		t.Errorf("Route Monitoring PeerType = %d, want %d (Loc-RIB Instance Peer)", mon.Peer.PeerType, PeerTypeLocRIB)
	}
}

// A monitored BGP peer's routes are not locally sourced, so the Route Monitoring carrying
// them reaches the collector under Peer Type 0. An implementation stamping Peer Type 3 on
// every message passes the Loc-RIB positives and fails here, having told the collector
// that every peer's Adj-RIB-In is the router's Loc-RIB. No ledger row states this
// property: RFC9069-4.2-1 constrains locally sourced routes only, and its negative is
// TestLocallySourcedRouteIsNotConveyedUnderTheMonitoredPeer.
func TestMonitoredPeerRouteMonitoringIsNotTheLocRIBPeerType(t *testing.T) {
	// VALIDATES: the Loc-RIB Instance Peer Type discriminates the Loc-RIB feed.
	server, client := net.Pipe()
	defer closeLog(server, "server-pipe")
	defer closeLog(client, "client-pipe")

	bp := newPipeSender(client, false)
	bp.handleStructuredEvent(updateEvent(rpc.DirectionReceived, []byte{0x00, 0x00, 0x00, 0x00, 0x00}))

	msg, err := readBMPFromPipe(server)
	if err != nil {
		t.Fatalf("read route monitoring: %v", err)
	}
	mon, ok := msg.(*RouteMonitoring)
	if !ok {
		t.Fatalf("message = %T, want *RouteMonitoring", msg)
	}
	if mon.Peer.PeerType != PeerTypeGlobal {
		t.Errorf("a monitored peer's Route Monitoring carries PeerType %d, want %d: Peer Type 3 names the Loc-RIB instance peer",
			mon.Peer.PeerType, PeerTypeGlobal)
	}
}

// RFC requirement: RFC9069-5.2.1-1 positive -- RFC 9069 Section 5.2.1 registers "Type = 3:
// VRF/Table Name. The Information field contains a UTF-8 string whose value MUST be equal
// to the value of the VRF or table name (e.g., RD instance name) being conveyed. The
// string size MUST be within the range of 1 to 255 bytes", and fixes the name of the one
// instance ze runs: "The default value of "global" MUST be used for the default Loc-RIB
// instance with a zero-filled distinguisher." Section 5.3 carries the same TLV onto the
// Peer Down: "The VRF/Table Name informational TLV MUST be included if it was in the Peer
// Up." This drives the pair over one session and reads both off the wire.
func TestLocRIBPeerUpAndPeerDownCarryTheGlobalTableName(t *testing.T) {
	// VALIDATES: RFC 9069 Sections 5.2.1 and 5.3 -- the VRF/Table Name TLV, its
	// value for the default instance, and its repeat on the Peer Down.
	bp, conn := locRIBTestPlugin(t)

	bp.handleBestChange(oneBestChange(0))
	up, _ := readLocRIBPeerUpThenRM(t, conn)

	if up.Peer.Distinguisher != 0 {
		t.Errorf("Peer Distinguisher = %d, want 0: %q names the DEFAULT instance, the one with a zero-filled distinguisher",
			up.Peer.Distinguisher, locRIBTableName)
	}
	if len(up.InfoTLVs) != 1 {
		t.Fatalf("Peer Up carries %d Information TLV(s), want exactly the VRF/Table Name one", len(up.InfoTLVs))
	}
	assertTableNameTLV(t, "peer up", up.InfoTLVs[0])

	bp.sendLocRIBPeerDown()
	msg, err := readBMPFromPipe(conn)
	if err != nil {
		t.Fatalf("read peer down: %v", err)
	}
	down, ok := msg.(*PeerDown)
	if !ok {
		t.Fatalf("message = %T, want *PeerDown", msg)
	}
	if down.Reason != PeerDownTLVData {
		t.Fatalf("Peer Down reason = %d, want %d (local system closed, TLV data follows)", down.Reason, PeerDownTLVData)
	}
	tlvs, err := DecodeTLVs(down.Data, 0, len(down.Data))
	if err != nil {
		t.Fatalf("the Peer Down data does not decode as TLVs: %v", err)
	}
	if len(tlvs) != 1 {
		t.Fatalf("Peer Down carries %d TLV(s) after the reason, want the VRF/Table Name one that was in the Peer Up", len(tlvs))
	}
	assertTableNameTLV(t, "peer down", tlvs[0])
}

// assertTableNameTLV checks one TLV against every property RFC 9069 Section
// 5.2.1 states of the VRF/Table Name: the registered type, the UTF-8 value of
// the default instance, and the 1-to-255-byte size bound.
func assertTableNameTLV(t *testing.T, where string, tlv TLV) {
	t.Helper()
	if tlv.Type != PeerTLVVRFTableName {
		t.Errorf("%s TLV type = %d, want %d (VRF/Table Name)", where, tlv.Type, PeerTLVVRFTableName)
	}
	if string(tlv.Value) != locRIBTableName {
		t.Errorf("%s TLV value = %q, want %q (the default Loc-RIB instance name)", where, tlv.Value, locRIBTableName)
	}
	if len(tlv.Value) < 1 || len(tlv.Value) > 255 {
		t.Errorf("%s TLV value is %d bytes, want within 1 to 255", where, len(tlv.Value))
	}
	if int(tlv.Length) != len(tlv.Value) {
		t.Errorf("%s TLV length field = %d, value is %d bytes", where, tlv.Length, len(tlv.Value))
	}
}

// RFC requirement: RFC9069-5.2.1-1 negative -- the TLV names the LOC-RIB instance, so a
// monitored BGP peer's Peer Up carries none of it. RFC 9069 Section 5.2.1 sits under
// Section 5, "Loc-RIB Monitoring", and the name it fixes is "for the default Loc-RIB
// instance with a zero-filled distinguisher" -- an implementation appending the TLV to
// every Peer Up would tell a collector that a peer's Adj-RIB-In is the router's Loc-RIB.
// It passes the positive above and fails here.
func TestMonitoredPeerUpCarriesNoTableNameTLV(t *testing.T) {
	// VALIDATES: the VRF/Table Name TLV is scoped to the Loc-RIB instance peer.
	server, client := net.Pipe()
	defer closeLog(server, "server-pipe")
	defer closeLog(client, "client-pipe")
	peerSS := &senderSession{name: "test", conn: client, stopCh: make(chan struct{})}
	peer := PeerHeader{PeerType: PeerTypeGlobal, PeerAS: 65001}

	if err := peerSS.writePeerUp(peer, [16]byte{}, 179, 54321, makeBGPOpen(65000, 1), makeBGPOpen(65001, 2)); err != nil {
		t.Fatalf("write peer up: %v", err)
	}
	msg, err := readBMPFromPipe(server)
	if err != nil {
		t.Fatalf("read peer up: %v", err)
	}
	up, ok := msg.(*PeerUp)
	if !ok {
		t.Fatalf("message = %T, want *PeerUp", msg)
	}
	for _, tlv := range up.InfoTLVs {
		if tlv.Type == PeerTLVVRFTableName {
			t.Errorf("a monitored peer's Peer Up carries a VRF/Table Name TLV %q: the name belongs to the Loc-RIB instance peer", tlv.Value)
		}
	}
}

// RFC requirement: RFC9069-6.1.1-1 positive -- RFC 9069 Section 6.1.1: "Each emulated peer
// instance MUST send a Peer Up with the OPEN message indicating the address family
// capabilities. A BMP receiver MUST process these capabilities to know which peer belongs
// to which address family." The receiver reads them off the Peer Up's OPEN and records the
// association against that peer, where `show bmp | peers` reports it.
func TestReceiverRecordsThePeerUpAddressFamilies(t *testing.T) {
	// VALIDATES: RFC 9069 Section 6.1.1 -- the receiver reads the Peer Up OPEN
	// capabilities and records which families the peer carries.
	bp := &bmpPlugin{state: newBMPState()}
	bp.state.addRouter("10.0.0.1")

	open := mustFabricateLocRIBOpen(t, localIdentity{asn: 65000, routerID: 0x01020305})
	bp.processPeerUp("10.0.0.1", &PeerUp{
		Peer:            PeerHeader{PeerType: PeerTypeLocRIB, PeerAS: 65000, PeerBGPID: 0x01020305},
		SentOpenMsg:     open,
		ReceivedOpenMsg: open,
	})

	want := make([]string, 0, len(dumpFamilies))
	for _, fam := range dumpFamilies {
		want = append(want, fam.String())
	}
	got := recordedFamilies(t, bp, "10.0.0.1")
	if len(got) != len(want) {
		t.Fatalf("recorded families = %v, want %v (one per Multiprotocol capability the OPEN advertises)", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("recorded family %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// RFC requirement: RFC9069-6.1.1-1 negative -- the association is READ, never assumed. A
// Peer Up whose OPEN advertises no Multiprotocol capability records no family, because a
// guessed family is indistinguishable from an advertised one at every reader
// (ai/rules/principles.md) and would answer "which peer belongs to which address family"
// with an invention. An implementation defaulting to IPv4 unicast passes the positive
// above and fails here.
func TestReceiverRecordsNoFamiliesWhenThePeerUpAdvertisesNone(t *testing.T) {
	// PREVENTS: a defaulted family set, which answers the association with an
	// invention rather than with what the peer advertised.
	bp := &bmpPlugin{state: newBMPState()}
	bp.state.addRouter("10.0.0.2")

	open := makeBGPOpen(65001, 0x0a141e01) // no optional parameters, so no capabilities
	bp.processPeerUp("10.0.0.2", &PeerUp{
		Peer:            PeerHeader{PeerType: PeerTypeGlobal, PeerAS: 65001, PeerBGPID: 0x0a141e01},
		SentOpenMsg:     open,
		ReceivedOpenMsg: open,
	})

	if got := recordedFamilies(t, bp, "10.0.0.2"); len(got) != 0 {
		t.Errorf("recorded families = %v, want none: the OPEN advertised no address family capability", got)
	}
}

// recordedFamilies answers the families the receiver state holds for the one
// peer of a router, read through the same command `show bmp | peers` renders.
func recordedFamilies(t *testing.T, bp *bmpPlugin, router string) []string {
	t.Helper()
	_, payload, err := bp.state.peersCommand()
	if err != nil {
		t.Fatalf("peers command: %v", err)
	}
	fields, ok := payload.(map[string]any)
	if !ok {
		t.Fatalf("peers payload = %T, want map[string]any", payload)
	}
	peers, ok := fields["peers"].([]monitoredPeer)
	if !ok {
		t.Fatalf("peers field = %T, want []monitoredPeer", fields["peers"])
	}
	for _, peer := range peers {
		if peer.Router == router {
			return peer.Families
		}
	}
	t.Fatalf("no peer recorded for router %s", router)
	return nil
}

// TestLocRIBPeerKeyDistinguishesTheInstancesOfOneRouter covers the defect the
// requirement above exposed rather than a requirement of its own, so it carries
// no tag.
//
// RFC 9069 Section 5.1 zero-fills the peer address of every Loc-RIB Instance
// Peer, so the "<router>:<peer-address>" identity every BMP peer used to be
// keyed by was "<router>:0.0.0.0" for all of them: two Loc-RIB instances of one
// router shared one RIB-In pool, and a Peer Down for either withdrew both.
// Section 6.1.1 names the fields that identify one: "The BMP receiver
// identifies the Loc-RIB by the peer header distinguisher and BGP ID." Those
// two are what the key carries now.
func TestLocRIBPeerKeyDistinguishesTheInstancesOfOneRouter(t *testing.T) {
	// PREVENTS: two Loc-RIB instances of one router sharing a RIB-In pool.
	first := bmpCompositeKey("10.0.0.1", PeerHeader{PeerType: PeerTypeLocRIB, Distinguisher: 0, PeerBGPID: 0x01020304})
	second := bmpCompositeKey("10.0.0.1", PeerHeader{PeerType: PeerTypeLocRIB, Distinguisher: 42, PeerBGPID: 0x01020304})
	third := bmpCompositeKey("10.0.0.1", PeerHeader{PeerType: PeerTypeLocRIB, Distinguisher: 42, PeerBGPID: 0x01020305})

	if first == second {
		t.Errorf("two Loc-RIB instances of one router share the key %q: their distinguishers differ", first)
	}
	if second == third {
		t.Errorf("two Loc-RIB instances of one router share the key %q: their BGP IDs differ", second)
	}

	// A monitored BGP peer is still keyed by its address, which is the identity
	// RFC 7854 gives it.
	var addr [16]byte
	copy(addr[:], net.ParseIP("::ffff:10.20.30.40").To16())
	monitored := bmpCompositeKey("10.0.0.1", PeerHeader{PeerType: PeerTypeGlobal, Address: addr})
	if monitored != "10.0.0.1:10.20.30.40" {
		t.Errorf("monitored peer key = %q, want %q", monitored, "10.0.0.1:10.20.30.40")
	}
}

// TestOpenMultiprotocolFamiliesRefusesAMalformedOPEN covers the producer's
// failure path rather than a requirement, so it carries no tag: a PDU that is
// not an OPEN answers no families instead of a default.
func TestOpenMultiprotocolFamiliesRefusesAMalformedOPEN(t *testing.T) {
	// PREVENTS: a PDU that is not an OPEN answering with a default family.
	for name, open := range map[string][]byte{
		"empty":     nil,
		"truncated": make([]byte, message.HeaderLen-1),
		"not-open":  append(make([]byte, message.HeaderLen), 0xff),
	} {
		if got := openMultiprotocolFamilies(open); got != nil {
			t.Errorf("%s: families = %v, want none", name, got)
		}
	}

	// The fabricated Loc-RIB OPEN is the shape that DOES answer, so the refusals
	// above are about the input rather than about the parser never working.
	open := mustFabricateLocRIBOpen(t, localIdentity{asn: 65000, routerID: 1})
	if got := openMultiprotocolFamilies(open); len(got) != len(dumpFamilies) {
		t.Errorf("families = %v, want %d", got, len(dumpFamilies))
	}
}

// locRIBReloadPlugin returns a plugin with one live collector session, one
// established monitored peer, and the collector configuration that session runs
// under. applySenderConfig is driven directly, on the TEST goroutine: the
// reload engine of rfc8671_test.go runs the plugin's event loop on a goroutine
// of its own, which puts every producer on that rail out of reach of a break
// `go test` can attribute (rfc/discrimination/README.md).
func locRIBReloadPlugin(t *testing.T) (*bmpPlugin, net.Conn, *senderConfig) {
	t.Helper()
	server, client := net.Pipe()
	t.Cleanup(func() {
		closeLog(server, "server-pipe")
		closeLog(client, "client-pipe")
	})
	collector := collectorConfig{Address: testCollectorAddr, Port: testCollectorPort}
	ss := newSenderSession(testCollectorName, collector)
	ss.conn = client
	bp := &bmpPlugin{
		stopCh:  make(chan struct{}),
		senders: []*senderSession{ss},
		peerUps: map[string]*peerUpState{"10.0.0.1": establishedPeer("10.0.0.1", 65001)},
	}
	t.Cleanup(func() {
		bp.stopSenders()
		bp.sessions.Wait()
	})
	inForce := &senderConfig{
		Collectors:            map[string]collectorConfig{testCollectorName: collector},
		RouteMonitoringPolicy: policyAll,
		LocRIB:                yangTrue,
	}
	return bp, server, inForce
}

// RFC requirement: RFC9069-6.1.3-1 positive -- RFC 9069 Section 6.1.3: "In case of any
// change that results in the alteration of behavior of an existing BMP session, i.e.,
// changes to filtering and table names, the session MUST be bounced with a Peer Down /
// Peer Up sequence." Ze bounces the peers reported on the session and leaves the session
// itself up, which is the answer RFC8671-7.2-1 records for the identical sentence in RFC
// 8671 Section 7.2. Moving one behavior leaf puts a Peer Down and then a Peer Up on the
// wire for the established peer.
func TestBehaviorChangeBouncesThePeersOfALocRIBSession(t *testing.T) {
	// VALIDATES: RFC 9069 Section 6.1.3 -- a change to what the session carries
	// bounces its peers.
	bp, conn, inForce := locRIBReloadPlugin(t)

	changed := *inForce
	changed.RouteMonitoringPolicy = policyPostPolicy
	bp.applySenderConfig(inForce, &changed)

	first, err := readBMPFromPipe(conn)
	if err != nil {
		t.Fatalf("read the peer down: %v", err)
	}
	down, ok := first.(*PeerDown)
	if !ok {
		t.Fatalf("first message = %T, want *PeerDown: the bounce leads with it", first)
	}
	if down.Reason != PeerDownDeconfigured {
		t.Errorf("Peer Down reason = %d, want %d (configuration reasons)", down.Reason, PeerDownDeconfigured)
	}
	second, err := readBMPFromPipe(conn)
	if err != nil {
		t.Fatalf("read the peer up: %v", err)
	}
	if _, ok := second.(*PeerUp); !ok {
		t.Fatalf("second message = %T, want *PeerUp: the sequence is Peer Down then Peer Up", second)
	}
}

// RFC requirement: RFC9069-6.1.3-1 negative -- the bounce is owed to "any change that
// results in the alteration of behavior", so a configuration that alters none owes the
// collector nothing. Ze is handed the whole `bgp` root and hears about every edit an
// operator makes, so an implementation bouncing on arrival rather than on comparison
// passes the positive above and costs every collector a bounce for a change no collector
// can see.
func TestAConfigurationThatAltersNoBehaviorBouncesNothing(t *testing.T) {
	// PREVENTS: a bounce on every commit rather than on a change.
	bp, conn, inForce := locRIBReloadPlugin(t)

	same := *inForce
	bp.applySenderConfig(inForce, &same)

	requireCollectorSilent(t, asyncRead(conn), "after a configuration that moved no leaf")
}

// bgpSectionJSON is the shape the config tree hands the plugin: the whole `bgp`
// container, every scalar a string, with the router-id and the local ASN beside
// the BMP sender subtree.
func bgpSectionJSON(routerID, asn string) string {
	return `{"bgp":{"router-id":"` + routerID + `","session":{"asn":{"local":"` + asn +
		`"}},"bmp":{"sender":{"loc-rib":"true","collector":{"c1":{"address":"127.0.0.1","port":"11019"}}}}}}`
}

// TestLocRIBHeaderReadsRouterIDAndASNFromConfig covers AC-1 and AC-2.
//
// RFC 9069 Section 5.1: "Peer Autonomous System (AS): Set to the primary router
// BGP autonomous system number (ASN)", and "Peer BGP ID: Set the ID to the
// router-id of the VRF instance if VRF is used; otherwise, set to the global
// instance router-id."
//
// The OPEN cache is EMPTY here, which is the case RFC 9069 Section 1.1 exists to
// serve: a Loc-RIB monitored on a router that has no BGP peer up. Reading the
// identity off a cached sent OPEN answered zero for it, and the collector could
// not tell that zero from the router's real AS and BGP ID.
func TestLocRIBHeaderReadsRouterIDAndASNFromConfig(t *testing.T) {
	// VALIDATES: AC-1, AC-2 -- the ASN and the router-id come from the `bgp`
	// config section, with no peer ever having come up.
	server, client := net.Pipe()
	t.Cleanup(func() {
		closeLog(server, "server-pipe")
		closeLog(client, "client-pipe")
	})
	ss := &senderSession{name: "test", conn: client, stopCh: make(chan struct{})}
	bp := &bmpPlugin{
		senders:   []*senderSession{ss},
		openCache: map[string]*openPair{}, // no peer has come up
	}

	cfg, err := parseSenderConfig(bgpSectionJSON("172.30.0.2", "65044"))
	if err != nil {
		t.Fatalf("parseSenderConfig: %v", err)
	}
	if cfg.identity == nil {
		t.Fatal("the `bgp` section carried a router-id and a local ASN and parsed to no identity")
	}
	bp.setLocalIdentity(cfg.identity)

	bp.handleBestChange(oneBestChange(0))
	up, mon := readLocRIBPeerUpThenRM(t, server)

	const wantASN = 65044
	const wantID = 0xac1e0002 // 172.30.0.2
	for _, c := range []struct {
		what string
		peer PeerHeader
	}{{"peer up", up.Peer}, {"route monitoring", mon.Peer}} {
		if c.peer.PeerAS != wantASN {
			t.Errorf("%s PeerAS = %d, want the configured %d", c.what, c.peer.PeerAS, wantASN)
		}
		if c.peer.PeerBGPID != wantID {
			t.Errorf("%s PeerBGPID = %#x, want the configured router-id %#x", c.what, c.peer.PeerBGPID, wantID)
		}
	}

	// The Peer Up's fabricated OPEN describes the same router (RFC 9069 Section
	// 5.2), so a header built from config beside an OPEN built from something
	// else would be caught here.
	parsed, err := message.UnpackOpen(up.SentOpenMsg[message.HeaderLen:])
	if err != nil {
		t.Fatalf("the Peer Up's sent OPEN does not decode: %v", err)
	}
	if parsed.BGPIdentifier != wantID {
		t.Errorf("fabricated OPEN BGP Identifier = %#x, want the configured router-id %#x", parsed.BGPIdentifier, wantID)
	}
}

// TestLocRIBHeaderNeverCarriesZeroBGPID covers AC-2's negative half.
//
// RFC 6286 Section 2.1 defines the BGP Identifier as "a 4-octet, unsigned,
// non-zero integer", and RFC 9069 Section 5.1 puts the router's own into every
// Loc-RIB per-peer header. A plugin that has been handed no `bgp` section knows
// neither the ASN nor the router-id, so it emits NOTHING rather than a header a
// collector would read as AS 0 on router 0.0.0.0 (ai/rules/principles.md).
func TestLocRIBHeaderNeverCarriesZeroBGPID(t *testing.T) {
	// VALIDATES: AC-2 negative -- no identity means no message, never a zero one.
	server, client := net.Pipe()
	t.Cleanup(func() {
		closeLog(server, "server-pipe")
		closeLog(client, "client-pipe")
	})
	ss := &senderSession{name: "test", conn: client, stopCh: make(chan struct{})}
	bp := &bmpPlugin{senders: []*senderSession{ss}, openCache: map[string]*openPair{}}

	if id, ok := bp.localIdentity(); ok {
		t.Fatalf("an unconfigured plugin answered an identity %+v", id)
	}

	silent := asyncRead(server)
	bp.handleBestChange(oneBestChange(0))

	// Nothing was enqueued, so the collector end has nothing to read. That is
	// what a suppressed message has to mean: no bytes, rather than bytes whose
	// AS and BGP ID read zero.
	requireCollectorSilent(t, silent, "a best change on a plugin with no configured identity")
}

// TestLocRIBIdentityChangeBouncesTheEmulatedPeer covers RFC 9069 Section 6.1.3
// for the emulated peer.
//
// RFC 9069 Section 6.1.3: "In case of any change that results in the alteration
// of behavior of an existing BMP session, i.e., changes to filtering and table
// names, the session MUST be bounced with a Peer Down / Peer Up sequence."
// Section 6.1.1 is why a router-id change is such an alteration: "The BMP
// receiver identifies the Loc-RIB by the peer header distinguisher and BGP ID",
// so a new BGP ID is a new peer at the collector, and the old one would stay up
// for ever without the Peer Down.
//
// The Peer Down carries the OLD identity and the Peer Up the NEW one. A bounce
// whose Peer Down named the incoming router-id would take down a peer the
// collector never had.
func TestLocRIBIdentityChangeBouncesTheEmulatedPeer(t *testing.T) {
	// VALIDATES: RFC 9069 Section 6.1.3 -- an identity change bounces the
	// Loc-RIB emulated peer, in the right order and under the right identities.
	server, client := net.Pipe()
	t.Cleanup(func() {
		closeLog(server, "server-pipe")
		closeLog(client, "client-pipe")
	})
	collector := collectorConfig{Address: testCollectorAddr, Port: testCollectorPort}
	ss := newSenderSession(testCollectorName, collector)
	ss.conn = client
	bp := &bmpPlugin{stopCh: make(chan struct{}), senders: []*senderSession{ss}}
	t.Cleanup(func() {
		bp.stopSenders()
		bp.sessions.Wait()
	})

	// The Loc-RIB peer is announced under the first identity, which is the state
	// the bounce acts on: bp.locRIBUp is what sendLocRIBPeerDown keys off, and
	// the per-session guard is what the Peer Down gives back.
	old := &localIdentity{asn: 65000, routerID: 0x01020305}
	inForce := &senderConfig{
		Collectors:            map[string]collectorConfig{testCollectorName: collector},
		RouteMonitoringPolicy: policyAll,
		LocRIB:                yangTrue,
		identity:              old,
	}
	bp.setLocalIdentity(old)
	bp.ensureLocRIBPeerUp(bp.senders)
	up, err := readBMPFromPipe(server)
	if err != nil {
		t.Fatalf("read the first peer up: %v", err)
	}
	first, ok := up.(*PeerUp)
	if !ok {
		t.Fatalf("first message = %T, want *PeerUp", up)
	}
	if first.Peer.PeerBGPID != 0x01020305 {
		t.Fatalf("first Peer Up BGP ID = %#x, want 0x01020305", first.Peer.PeerBGPID)
	}

	changed := *inForce
	changed.identity = &localIdentity{asn: 65044, routerID: 0xac1e0002}
	if !identityChanged(inForce, &changed) {
		t.Fatal("two identities compared as one: a router-id change would bounce nothing")
	}
	if behaviorOf(inForce) != behaviorOf(&changed) {
		t.Fatal("the two configurations differ in a sender behavior leaf, so the bounce would not be the identity's")
	}
	bp.applySenderConfig(inForce, &changed)

	down, err := readBMPFromPipe(server)
	if err != nil {
		t.Fatalf("read peer down: %v", err)
	}
	pd, ok := down.(*PeerDown)
	if !ok {
		t.Fatalf("message after the identity change = %T, want *PeerDown", down)
	}
	if pd.Peer.PeerBGPID != 0x01020305 {
		t.Errorf("Peer Down BGP ID = %#x, want the OLD router-id 0x01020305", pd.Peer.PeerBGPID)
	}
	if pd.Reason != PeerDownTLVData {
		t.Errorf("Peer Down reason = %d, want %d (RFC 9069 Section 5.3)", pd.Reason, PeerDownTLVData)
	}

	next, err := readBMPFromPipe(server)
	if err != nil {
		t.Fatalf("read peer up: %v", err)
	}
	pu, ok := next.(*PeerUp)
	if !ok {
		t.Fatalf("message after the Peer Down = %T, want *PeerUp", next)
	}
	if pu.Peer.PeerBGPID != 0xac1e0002 {
		t.Errorf("Peer Up BGP ID = %#x, want the NEW router-id 0xac1e0002", pu.Peer.PeerBGPID)
	}
	if pu.Peer.PeerAS != 65044 {
		t.Errorf("Peer Up PeerAS = %d, want the NEW ASN 65044", pu.Peer.PeerAS)
	}
}

// VALIDATES: once stopLocRIB runs, a racing handleBestChange callback sends no
// Loc-RIB Peer Up or Route Monitoring messages to collector sessions.
// PREVENTS: an EventBus callback already in flight when stopLocRIB unsubscribed
// from emitting Loc-RIB updates after sendLocRIBPeerDown closed the peer.
func TestHandleBestChangeAfterStopLocRIBSendsNothing(t *testing.T) {
	bp, server := locRIBTestPlugin(t)
	bp.stopLocRIB()

	bp.handleBestChange(oneBestChange(0))

	if err := server.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	var buf [1]byte
	n, err := server.Read(buf[:])
	if n > 0 {
		t.Fatalf("handleBestChange wrote %d byte(s) after stopLocRIB, want 0", n)
	}
	if err == nil {
		t.Fatal("expected read timeout with no bytes written after stopLocRIB")
	}
}
