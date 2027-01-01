// Design: docs/architecture/ldp/mpls-ldp.md -- what a neighbor that is not trusted can send
// Related: session.go -- processMessages, which reads each message of a PDU
// Related: register.go -- startSessionForAdj, which dials what a Hello names

package ldp

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: RFC 5036 Section 3.5.1.2.1: a Message Length that is too small, or
// that goes past the PDU, "is a fatal error signaled by the Bad Message Length
// Status Code".
// PREVENTS: a length below the Message ID ending the session in a contained
// panic, and a length past the PDU dropping the rest of it in silence.
func TestBadMessageLengthEndsTheSession(t *testing.T) {
	for _, length := range []uint16{0, 1, 2, 3, 5, 0xffff} {
		local, remote := net.Pipe()
		rx := rfcTestSession(local)
		rx.state = StateOperational
		body := make([]byte, ldpMsgHdrLen)
		binary.BigEndian.PutUint16(body[0:2], MsgTypeKeepAlive)
		binary.BigEndian.PutUint16(body[2:4], length)
		binary.BigEndian.PutUint32(body[4:8], 7)

		done := make(chan error, 1)
		go func() {
			defer func() {
				if got := recover(); got != nil {
					t.Errorf("length %d: panic: %v", length, got)
					_ = local.Close()
				}
			}()
			done <- rx.processMessages(body, [4]byte{10, 0, 0, 2}, 0, nil, nil, nil)
		}()
		_ = remote.SetReadDeadline(time.Now().Add(ldpReadTimeout))
		status, _, referType := readNotificationStatus(t, remote)
		if status != statusBadMessageLength {
			t.Errorf("length %d: status %#08x, want %#08x (Bad Message Length)", length, status, statusBadMessageLength)
		}
		if referType != MsgTypeKeepAlive {
			t.Errorf("length %d: the status refers to type %#x, want %#x", length, referType, MsgTypeKeepAlive)
		}
		if err := <-done; err == nil {
			t.Errorf("length %d: the session goes on after a fatal error", length)
		}
		_ = local.Close()
		_ = remote.Close()
	}
}

// VALIDATES: a Hello whose transport address does not answer delays no other
// neighbor and no show command.
// PREVENTS: one Hello in five seconds stopping every LDP session of the router.
func TestADialThatHangsBlocksNobody(t *testing.T) {
	h := newSessionEndHarness(t)
	release := make(chan struct{})
	answering := dialSession
	dialSession = func(ctx context.Context, local netip.Addr, address string) (net.Conn, error) {
		if address == "10.0.0.66:646" {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil, net.ErrClosed
		}
		return answering(ctx, local, address)
	}

	silent := &Adjacency{PeerLSRID: [4]byte{10, 0, 0, 66}, TransportAddr: netip.MustParseAddr("10.0.0.66")}
	valid := &Adjacency{PeerLSRID: [4]byte{10, 0, 0, 2}, TransportAddr: netip.MustParseAddr("10.0.0.2")}
	finished := make(chan net.Conn, 1)
	go func() {
		h.hello(silent)
		h.hello(silent)
		showNeighbors(newAdjacencyTable(), h.sessions, &h.mu)
		finished <- h.start(valid)
	}()
	select {
	case remote := <-finished:
		if remote == nil {
			t.Error("the valid neighbor got no session while the silent one was dialed")
		}
	case <-time.After(ldpReadTimeout):
		t.Error("the dial of a silent neighbor blocks discovery and show")
	}
	close(release)
}

// VALIDATES: a neighbor is dialed once at a time, and the neighbors dialed at
// once are bounded.
// PREVENTS: Hellos with invented LSR-IDs opening a socket each.
func TestDialsAreBounded(t *testing.T) {
	h := newSessionEndHarness(t)
	var calls = make(chan struct{}, 10*setupDialsMax)
	dialSession = func(ctx context.Context, _ netip.Addr, _ string) (net.Conn, error) {
		calls <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	for i := range 2 * setupDialsMax {
		adj := &Adjacency{PeerLSRID: [4]byte{10, 1, byte(i >> 8), byte(i)}, TransportAddr: netip.MustParseAddr("10.0.0.66")}
		h.hello(adj)
		h.hello(adj)
	}
	time.Sleep(50 * time.Millisecond) // sleep(no-signal): nothing reports a dial that the limit keeps from starting
	if got := len(calls); got != setupDialsMax {
		t.Errorf("%d dials run at once, want %d", got, setupDialsMax)
	}
}

// VALIDATES: an interface holds a bounded number of neighbors, a known one is still
// refreshed, and another interface still learns its own.
// PREVENTS: a host that invents LSR-IDs filling the memory of the router.
func TestInventedNeighborsAreBounded(t *testing.T) {
	table := newAdjacencyTable()
	hello := func(ifName string, lsrID [4]byte) {
		body := make([]byte, 64)
		n := EncodeHello(body[ldpHeaderLen:], HelloMessage{MessageID: 1, HoldTime: 65535, TransportAddr: netip.MustParseAddr("10.0.0.66")})
		encodePDUHeader(body, PDUHeader{Version: ldpVersion, PDULength: uint16(n + 6), LSRID: lsrID})
		processDiscoveryPacket(body[:ldpHeaderLen+n], [4]byte{10, 0, 0, 1}, ifName, table, nil, slogutil.DiscardLogger())
	}
	known := [4]byte{10, 9, 0, 0}
	for i := range 2 * adjacenciesPerInterfaceMax {
		hello("eth0", [4]byte{10, 9, byte(i >> 8), byte(i)})
	}
	if got := table.Len(); got != adjacenciesPerInterfaceMax {
		t.Fatalf("one interface holds %d neighbors, want %d", got, adjacenciesPerInterfaceMax)
	}
	before, ok := table.Get(AdjacencyKey(known, 0))
	if !ok {
		t.Fatal("the first neighbor was pushed out")
	}
	for !time.Now().After(before.LastSeen) { // The next Hello needs a later time.
		runtime.Gosched()
	}
	hello("eth0", known)
	if after, _ := table.Get(AdjacencyKey(known, 0)); !after.LastSeen.After(before.LastSeen) {
		t.Error("a neighbor of a full interface is not refreshed")
	}
	hello("eth1", [4]byte{10, 8, 0, 1})
	if got := table.Len(); got != adjacenciesPerInterfaceMax+1 {
		t.Error("a full interface keeps another one from learning a neighbor")
	}
	// A neighbor moved to eth1 leaves one place on eth0, and eth1 has its own bound.
	for i := range 2 * adjacenciesPerInterfaceMax {
		hello("eth1", [4]byte{10, 9, byte(i >> 8), byte(i)})
		hello("eth0", [4]byte{10, 7, byte(i >> 8), byte(i)})
	}
	if got := table.Len(); got > 2*adjacenciesPerInterfaceMax {
		t.Errorf("two interfaces hold %d neighbors, want at most %d", got, 2*adjacenciesPerInterfaceMax)
	}
}

// VALIDATES: RFC 5036 Section 3.5.2: "The hold time used is the minimum of the hold
// times proposed in their Hellos."
// PREVENTS: one Hello keeping an adjacency for 18 hours.
func TestTheShorterHoldTimeIsUsed(t *testing.T) {
	table := newAdjacencyTable()
	table.setHoldTime(time.Minute)
	for _, tc := range []struct {
		proposed uint16
		targeted bool
		want     time.Duration
	}{
		{65535, false, time.Minute},
		{5, false, 5 * time.Second},
		{0, false, DefaultHelloHoldTime},
		{65535, true, DefaultTargetedHelloHoldTime},
		{5, true, 5 * time.Second},
		{0, true, DefaultTargetedHelloHoldTime},
	} {
		adj, _ := table.Update(PDUHeader{LSRID: [4]byte{10, 0, 0, 2}},
			HelloMessage{HoldTime: tc.proposed, Targeted: tc.targeted, TransportAddr: netip.MustParseAddr("10.0.0.2")}, "eth0")
		if adj.HoldTime != tc.want {
			t.Errorf("a neighbor that proposed %d (targeted %v) is held %s, want %s", tc.proposed, tc.targeted, adj.HoldTime, tc.want)
		}
	}
}

// VALIDATES: a peer's addresses are bounded, and its labels share one list of next
// hops, built again when the addresses change.
// PREVENTS: 64 KB of addresses making each label of the peer cost 400 KB.
func TestAPeersAddressesAreBounded(t *testing.T) {
	local, remote := net.Pipe()
	t.Cleanup(func() { _ = local.Close(); _ = remote.Close() })
	session := rfcTestSession(local)
	addresses := make([]netip.Addr, 2*peerAddressesMax)
	for i := range addresses {
		addresses[i] = netip.AddrFrom4([4]byte{10, 1, byte(i >> 8), byte(i)})
	}
	if session.addPeerAddresses(addresses) {
		t.Error("the session does not say that it dropped addresses")
	}
	if got := len(session.peerAddresses()); got != peerAddressesMax {
		t.Errorf("the session keeps %d addresses, want %d", got, peerAddressesMax)
	}
	first, second := session.candidateNextHops(nil), session.candidateNextHops(nil)
	if &first[0] != &second[0] {
		t.Error("two labels of one peer do not share their next hops")
	}
	session.removePeerAddresses(addresses[:1])
	if !session.addPeerAddresses([]netip.Addr{netip.MustParseAddr("10.200.0.1")}) {
		t.Error("an address is refused after another one left")
	}
	if got := session.candidateNextHops(nil); !slices.Contains(got, netip.MustParseAddr("10.200.0.1")) || slices.Contains(got, addresses[0]) {
		t.Error("the next hops do not follow the addresses")
	}
}

// VALIDATES: the labels of all peers are bounded, a held one can change, and the
// count follows each way that a label leaves.
func TestLabelsAreBounded(t *testing.T) {
	lib := newLIB()
	peer := netip.MustParseAddr("10.0.0.2")
	fec := netip.MustParsePrefix("192.0.2.0/24")
	other := netip.MustParsePrefix("198.51.100.0/24")
	lib.AddRemote(fec, 100, "a", peer, peer)
	lib.AddRemote(fec, 101, "b", peer, peer)
	lib.AddRemote(fec, 102, "a", peer, peer)
	if got := lib.Len(); got != 2 {
		t.Fatalf("the LIB counts %d labels, want 2", got)
	}
	lib.remote = remoteBindingsMax
	if lib.AddRemoteWithNextHops(other, 103, "a", peer, nil) {
		t.Error("a label past the limit was stored")
	}
	if !lib.AddRemoteWithNextHops(fec, 104, "a", peer, nil) {
		t.Error("a held label cannot change at the limit")
	}
	lib.remote = 2
	lib.removeRemote(fec, "a")
	lib.removeRemote(fec, "a")
	lib.removeAllForPeer("b")
	if got := lib.Len(); got != 0 {
		t.Errorf("an empty LIB counts %d labels", got)
	}
}

// VALIDATES: discovery on an interface bounds its adjacencies by the hold time that
// its own Hellos propose.
func TestDiscoveryUsesItsOwnHoldTime(t *testing.T) {
	received, address := newLoopbackUDP(t)
	listen := listenDiscovery
	listenDiscovery = func(*net.Interface, *net.UDPAddr) (*net.UDPConn, error) { return received, nil }
	t.Cleanup(func() { listenDiscovery = listen })

	table := newAdjacencyTable()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		discoverOnInterface(ctx, slogutil.DiscardLogger(), ldpConfig{
			HelloInterval: time.Hour, HelloHoldTime: 7 * time.Second, TransportAddr: netip.MustParseAddr("1.1.1.1"),
		}, [4]byte{1, 1, 1, 1}, "", table, nil)
	}()
	t.Cleanup(func() { cancel(); <-done })

	sender, _ := newLoopbackUDP(t)
	t.Cleanup(func() { _ = sender.Close() })
	peer := [4]byte{10, 0, 0, 2}
	if _, err := sender.WriteToUDP(buildHelloDatagram(peer, netip.AddrFrom4(peer)), address); err != nil {
		t.Fatal(err)
	}
	if !waitFor(5*time.Second, func() bool { return table.Len() == 1 }) {
		t.Fatal("no adjacency")
	}
	if adj, _ := table.Get(AdjacencyKey(peer, 0)); adj.HoldTime != 7*time.Second {
		t.Errorf("the adjacency lasts %s, want the 7 s that Ze proposes", adj.HoldTime)
	}
}
