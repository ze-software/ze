// Design: docs/architecture/route-selection.md -- received next hops a session cannot use
// RFC: standards/rfc/short/draft-ietf-idr-linklocal-capability.md
// Related: session_next_hop.go -- refuseOffLinkRoutes, readSenderDistance, rereadNextHopScope
// Related: reactor_readvertise.go -- senderRecheck, which paces the route lookups
// Related: reactor_notify.go -- notifyOneMessage runs the check on what the import policy accepted
// Related: rfc7947_session_first_as_test.go -- firstASSession, the live session harness

package reactor

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	offLinkTable = "172.30.0.2/16" // Holds no address of the sender 10.255.0.3.
	onLinkTable  = "10.255.0.2/24" // Holds it.
	offLinkNH    = "fe80::9"
	offLinkGlob  = "2001:db8:9::9"

	unnumberedTable = "10.255.0.2/32" // A /32 address: only the route shows the distance.
	offLinkDevice   = "eth0"          // The device of every Link-Local gateway.
	otherRouter     = "fe80::1"       // A Link-Local gateway that is not offLinkNH.
)

// offLinkPrefix is 2001:db8:5701::/48 as one NLRI.
var offLinkPrefix = []byte{0x30, 0x20, 0x01, 0x0d, 0xb8, 0x57, 0x01}

// offLinkReach is an MP_REACH_NLRI value announcing offLinkPrefix behind hops.
//
//	AFI 2 (IPv6), SAFI 1, next-hop length, next-hop addresses, Reserved, NLRI
func offLinkReach(hops ...string) []byte {
	value := []byte{0, 2, 1, byte(16 * len(hops))}
	for _, hop := range hops {
		value = append(value, netip.MustParseAddr(hop).AsSlice()...)
	}
	value = append(value, 0)
	return append(value, offLinkPrefix...)
}

// offLinkWithdrawn is the MP_UNREACH_NLRI value withdrawing offLinkPrefix.
func offLinkWithdrawn() []byte {
	return append([]byte{0, 2, 1}, offLinkPrefix...)
}

// attachmentAnswer is one answer of the stubbed route lookup.
type attachmentAnswer struct {
	route network.RemoteRoute
	err   error
}

// attachmentStub answers every route lookup of the test, counts them and keeps the
// source address of the last one. Safe for concurrent use: the readvertise worker
// makes lookups on its own goroutine.
type attachmentStub struct {
	answer atomic.Pointer[attachmentAnswer]
	source atomic.Pointer[netip.Addr]
	calls  atomic.Int32
}

func (s *attachmentStub) set(attachment network.Attachment, err error) {
	s.answer.Store(&attachmentAnswer{route: network.RemoteRoute{Attachment: attachment}, err: err})
}

// setVia answers a route whose next routers are these Link-Local addresses on
// offLinkDevice.
func (s *attachmentStub) setVia(gateways ...string) {
	route := network.RemoteRoute{Attachment: network.AttachmentLinkLocalGateway}
	for _, gateway := range gateways {
		route.Gateways = append(route.Gateways, network.LinkLocalGateway{Address: netip.MustParseAddr(gateway), Device: offLinkDevice})
	}
	s.answer.Store(&attachmentAnswer{route: route})
}

// stubPeerAttachment answers every route lookup of the test with attachment,
// until the test sets another answer.
func stubPeerAttachment(t *testing.T, attachment network.Attachment, err error) *attachmentStub {
	t.Helper()
	stub := &attachmentStub{}
	stub.set(attachment, err)
	saved := readPeerAttachment
	readPeerAttachment = func(local, _ netip.Addr) (network.RemoteRoute, error) {
		stub.source.Store(&local)
		stub.calls.Add(1)
		answer := stub.answer.Load()
		return answer.route, answer.err
	}
	t.Cleanup(func() { readPeerAttachment = saved })
	return stub
}

// offLinkAddressTable is the interface table the watch fan-out and a connecting
// session read in a test.
type offLinkAddressTable struct {
	prefixes []netip.Prefix
	err      error
}

// stubAddressTable answers every read of the interface table with connected, until
// the test sets another answer. Only the test's own goroutine may read the table.
func stubAddressTable(t *testing.T, connected ...string) *offLinkAddressTable {
	t.Helper()
	table := &offLinkAddressTable{}
	table.set(connected...)
	saved := readAddressTable
	readAddressTable = func() ([]netip.Prefix, error) { return table.prefixes, table.err }
	t.Cleanup(func() { readAddressTable = saved })
	return table
}

func (a *offLinkAddressTable) set(connected ...string) {
	a.prefixes, a.err = nil, nil
	for _, prefix := range connected {
		a.prefixes = append(a.prefixes, netip.MustParsePrefix(prefix))
	}
}

func (a *offLinkAddressTable) fail(err error) { a.prefixes, a.err = nil, err }

// stubNeighborTable answers every read of the neighbor table with entries. Only
// the test's own goroutine may read the table.
func stubNeighborTable(t *testing.T, entries ...network.Neighbor) {
	t.Helper()
	saved := readNeighborTable
	readNeighborTable = func() ([]network.Neighbor, error) { return entries, nil }
	t.Cleanup(func() { readNeighborTable = saved })
}

// offLinkNeighbor is a resolved entry that binds address on device and pairs with
// no global address.
func offLinkNeighbor(address, device string) network.Neighbor {
	return network.Neighbor{Address: netip.MustParseAddr(address), LinkAddress: "02:00:00:00:00:09", Device: device, Binding: network.NeighborBindingValid}
}

// offLinkRig is one live session of the sender 10.255.0.3 whose UPDATEs travel
// the production path: the socket, the session, the reactor's ingress pass, and
// the delivery to plugins.
type offLinkRig struct {
	session    *Session
	client     net.Conn
	peer       *Peer
	reactor    *Reactor
	attachment *attachmentStub
	// updates and filtered hold what one receive delivered on each rail, in order.
	updates  []*wireu.WireUpdate
	filtered []*wireu.WireUpdate
}

// newOffLinkRig establishes the session on a speaker attached to connected, with
// a route to the sender through a gateway.
func newOffLinkRig(t *testing.T, peerAS uint32, connected string) *offLinkRig {
	t.Helper()
	return newOffLinkRigVia(t, peerAS, connected, network.AttachmentGateway, nil)
}

// newOffLinkRigVia is newOffLinkRig with another answer of the route lookup, in
// place from the first lookup of the session on.
func newOffLinkRigVia(t *testing.T, peerAS uint32, connected string, attachment network.Attachment, lookupErr error) *offLinkRig {
	t.Helper()
	stub := stubPeerAttachment(t, attachment, lookupErr)
	stubNeighborTable(t) // The neighbors of the host that runs the test decide nothing.
	settings := NewPeerSettings(netip.MustParseAddr("10.255.0.3"), 65001, peerAS, 0x01020301)
	settings.Capabilities = []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.Multiprotocol{AFI: capability.AFIIPv6, SAFI: capability.SAFIUnicast},
	}
	s, client := firstASSession(t, settings, settings.Capabilities, nil)
	peer := NewPeer(settings)
	peer.session = s
	peer.state.Store(int32(PeerStateEstablished))
	s.readLinkTables, s.wakeSenderRecheck = peer.readLinkTables, peer.wakeSenderRecheck
	rig := &offLinkRig{session: s, client: client, peer: peer, attachment: stub}
	rig.reactor = &Reactor{
		clock:           peer.clock,
		config:          &Config{LocalAS: 65001},
		peers:           map[netip.AddrPort]*Peer{settings.PeerKey(): peer},
		recentUpdates:   newRecentUpdateCache(100),
		attrModHandlers: attrModHandlersWithDefaults(),
		messageReceiver: &testDeliveryReceiver{consumerCount: 1, onReceived: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
			if msg.Filtered {
				rig.filtered = append(rig.filtered, msg.WireUpdate.Snapshot())
				return
			}
			rig.updates = append(rig.updates, msg.WireUpdate.Snapshot())
		}},
	}
	s.SetMessageCallback(func(_ *Session, addr netip.Addr, kind msgtype.MessageType, body []byte,
		wu *wireu.WireUpdate, ctxID bgpctx.ContextID, direction rpc.MessageDirection,
		buf BufHandle, meta map[string]any, source string, id uint64,
	) bool {
		if kind != msgtype.TypeUPDATE || direction != rpc.DirectionReceived {
			return false
		}
		return rig.reactor.notifyMessageReceiverFrom(peer, s, addr, kind, body, wu, ctxID, direction, buf, meta, source, id)
	})
	rig.attach(connected)
	return rig
}

// attach gives the session the interface view of a speaker attached to connected.
func (rig *offLinkRig) attach(connected string) {
	rig.session.refreshNextHopScope(linkTableRead{addresses: []netip.Prefix{netip.MustParsePrefix(connected)}}, rig.client)
	rig.session.readSenderDistance()
}

// negotiateRouteRefresh gives the peer what the session negotiated, with Route
// Refresh, so that the worker can ask for routes again.
func (rig *offLinkRig) negotiateRouteRefresh() {
	negotiated := NewNegotiatedCapabilities(rig.session.Negotiated())
	negotiated.RouteRefresh = true
	rig.peer.negotiated.Store(negotiated)
}

// startWorker runs the peer's readvertise worker until the test ends, on a clock
// only the test advances, so no cooldown ends by itself.
func (rig *offLinkRig) startWorker(t *testing.T) *readvertiseTestClock {
	t.Helper()
	clk := newReadvertiseTestClock()
	rig.peer.SetClock(clk)
	ctx, cancel := context.WithCancel(context.Background())
	rig.peer.wg.Add(1)
	go rig.peer.readvertiseWorker(ctx)
	t.Cleanup(func() {
		cancel()
		_ = rig.client.Close() // Frees a worker blocked in a write nobody reads.
		rig.peer.wg.Wait()
	})
	return clk
}

// advanceToLookup ends cooldowns until the route has been looked up calls times.
func (rig *offLinkRig) advanceToLookup(t *testing.T, clk *readvertiseTestClock, calls int32) {
	t.Helper()
	require.Eventually(t, func() bool {
		if rig.attachment.calls.Load() >= calls {
			return true
		}
		clk.Add(defaultReadvertiseCooldown)
		return false
	}, 5*time.Second, time.Millisecond)
}

// requireRouteRefresh reads one ROUTE-REFRESH for IPv6 unicast from the socket.
func (rig *offLinkRig) requireRouteRefresh(t *testing.T) {
	t.Helper()
	require.NoError(t, rig.client.SetDeadline(time.Now().Add(5*time.Second)))
	request := make([]byte, message.HeaderLen+4)
	_, err := io.ReadFull(rig.client, request)
	require.NoError(t, err)
	require.Equal(t, byte(msgtype.TypeROUTEREFRESH), request[message.HeaderLen-1])
	// RFC 2918 Section 3: AFI (2 octets), Reserved, SAFI.
	require.Equal(t, []byte{0, 2, 0, 1}, request[message.HeaderLen:])
}

// receive writes one UPDATE to the session and answers every UPDATE delivered for
// it on the update rail. None of them may read as an End-of-RIB marker: the
// sender never sends one here.
func (rig *offLinkRig) receive(t *testing.T, body []byte) []*wireu.WireUpdate {
	t.Helper()
	rig.updates, rig.filtered = nil, nil
	require.NoError(t, rig.client.SetDeadline(time.Now().Add(5*time.Second)))
	written := make(chan error, 1)
	go func() {
		_, err := rig.client.Write(buildUpdateMsg(body))
		written <- err
	}()
	require.NoError(t, rig.session.ReadAndProcess())
	require.NoError(t, <-written)
	for _, wu := range rig.updates {
		fam, marker := wu.IsEOR()
		require.False(t, marker, "delivered an End-of-RIB marker of %s the peer did not send", fam)
	}
	return rig.updates
}

// offLinkAttr answers one attribute's value, or nil when the UPDATE lacks it.
func offLinkAttr(t *testing.T, wu *wireu.WireUpdate, code attribute.AttributeCode) []byte {
	t.Helper()
	attrs, err := wu.Attrs()
	require.NoError(t, err)
	if attrs == nil {
		return nil
	}
	value, err := attrs.GetRaw(code)
	require.NoError(t, err)
	return value
}

// offLinkAttrs is ORIGIN and AS_PATH (plus LOCAL_PREF for an internal sender)
// followed by extra.
func offLinkAttrs(peerAS uint32, extra ...[]byte) []byte {
	attrs := firstASAttrs(2, peerAS)
	attrs = append([]byte{}, attrs[:len(attrs)-7]...) // without the trailing NEXT_HOP
	if peerAS == 65001 {
		attrs = append([]byte{}, collapseAttr(0x40, byte(attribute.AttrOrigin), []byte{0})...)
		attrs = append(attrs, collapseAttr(0x40, byte(attribute.AttrASPath), nil)...)
		attrs = append(attrs, collapseAttr(0x40, byte(attribute.AttrLocalPref), []byte{0, 0, 0, 100})...)
	}
	for _, attr := range extra {
		attrs = append(attrs, attr...)
	}
	return attrs
}

// offLinkUpdate is an UPDATE whose one attribute of note is an MP_REACH_NLRI
// announcing offLinkPrefix behind hops.
func offLinkUpdate(peerAS uint32, hops ...string) []byte {
	return makeUpdateBody(nil, offLinkAttrs(peerAS, collapseAttr(0x80, byte(attribute.AttrMPReachNLRI), offLinkReach(hops...))), nil)
}

// requireOffLinkWithdrawal fails unless wu withdraws offLinkPrefix and announces
// nothing.
func requireOffLinkWithdrawal(t *testing.T, wu *wireu.WireUpdate) {
	t.Helper()
	require.Empty(t, offLinkAttr(t, wu, attribute.AttrMPReachNLRI), "the route is not announced")
	require.Equal(t, offLinkWithdrawn(), offLinkAttr(t, wu, attribute.AttrMPUnreachNLRI))
}

// requireOffLinkAnnouncement fails unless wu announces offLinkPrefix behind hops.
func requireOffLinkAnnouncement(t *testing.T, wu *wireu.WireUpdate, hops ...string) {
	t.Helper()
	require.Equal(t, offLinkReach(hops...), offLinkAttr(t, wu, attribute.AttrMPReachNLRI))
	require.Empty(t, offLinkAttr(t, wu, attribute.AttrMPUnreachNLRI))
}

// TestLinkLocalOnlyNextHopFromMultihopPeerIsUnusable sends one route to a live
// session whose sender is, or is not, on a connected subnet.
//
// VALIDATES: a route whose only address is Link-Local reaches the plugins as a
// withdrawal of its prefix and never as an announcement when the sender is more
// than one IP hop away, external or internal, and one Warn record names it.
// PREVENTS: every reader of received routes using, or a route server relaying, a
// Link-Local address that names no host on any link of this speaker.
//
// RFC requirement: DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-13 positive -- a route received with the 16-octet next hop fe80::9, or with a 32-octet field that holds no Global, from an external peer in no connected subnet and behind a gateway is delivered to the plugins as a withdrawal of its prefix and logged.
// RFC requirement: DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-13 negative -- the same fe80::9 route from an external peer on a connected subnet, and a route from the multihop peer whose field holds a Global, alone or before the Link-Local, are delivered as received.
func TestLinkLocalOnlyNextHopFromMultihopPeerIsUnusable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		peerAS    uint32
		connected string
		hops      []string
		unusable  bool
	}{
		{"external multihop, link-local alone", 65002, offLinkTable, []string{offLinkNH}, true},
		{"external multihop, unspecified then link-local", 65002, offLinkTable, []string{"::", offLinkNH}, true},
		{"external multihop, two link-locals", 65002, offLinkTable, []string{"fe80::8", offLinkNH}, true},
		{"internal multihop, link-local alone", 65001, offLinkTable, []string{offLinkNH}, true},
		{"external one hop, link-local alone", 65002, onLinkTable, []string{offLinkNH}, false},
		{"external multihop, global", 65002, offLinkTable, []string{offLinkGlob}, false},
		{"external multihop, global then link-local", 65002, offLinkTable, []string{offLinkGlob, offLinkNH}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureSessionLog(t, slog.LevelWarn)
			rig := newOffLinkRig(t, tc.peerAS, tc.connected)

			received := rig.receive(t, offLinkUpdate(tc.peerAS, tc.hops...))

			require.Len(t, received, 1)
			if !tc.unusable {
				requireOffLinkAnnouncement(t, received[0], tc.hops...)
				require.NotContains(t, logs.String(), "its only next hop is link-local")
				return
			}
			requireOffLinkWithdrawal(t, received[0])
			require.Contains(t, logs.String(), "its only next hop is link-local")
			require.Contains(t, logs.String(), "next-hop=fe80::9")
		})
	}
}

// TestLinkLocalOnlyNextHopFromADirectlyAttachedPeerIsKept gives the speaker the
// address 10.255.0.2/32, as a point-to-point or unnumbered link has, so the
// sender is in no connected subnet and only the route to it shows the distance.
//
// VALIDATES: the route is refused only when the route to the sender goes through
// another router; an on-link route, an ambiguous one and a failed lookup keep it.
// PREVENTS: losing the routes of a directly attached peer because its address is
// in no subnet, with a Warn that calls it more than one hop away.
func TestLinkLocalOnlyNextHopFromADirectlyAttachedPeerIsKept(t *testing.T) {
	for _, tc := range []struct {
		name       string
		attachment network.Attachment
		err        error
		refused    bool
	}{
		{"on-link route", network.AttachmentOnLink, nil, false},
		{"gateway of the other family", network.AttachmentAmbiguous, nil, false},
		{"no route lookup on this platform", network.AttachmentUnspecified, network.ErrAttachmentNotRegistered, false},
		{"route lookup failed", network.AttachmentUnspecified, errors.New("netlink receive: no buffer space available"), false},
		{"route through a gateway", network.AttachmentGateway, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newOffLinkRigVia(t, 65002, "10.255.0.2/32", tc.attachment, tc.err)

			received := rig.receive(t, offLinkUpdate(65002, offLinkNH))

			require.Len(t, received, 1)
			if tc.refused {
				requireOffLinkWithdrawal(t, received[0])
				return
			}
			requireOffLinkAnnouncement(t, received[0], offLinkNH)
		})
	}
}

// TestLinkLocalOnlyNextHopIsJudgedAfterImportPolicy runs the peer's import chain
// over the route before the check does.
//
// VALIDATES: a route whose next hop an import filter sets to a Global address is
// delivered with that address, and one a filter leaves alone is withdrawn. A
// route-server client's refused route is also retained on the update-filtered
// rail, as the peer sent it (RFC 7947 Section 2.1).
// PREVENTS: withdrawing a route before the policy that makes it usable ran.
func TestLinkLocalOnlyNextHopIsJudgedAfterImportPolicy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer rpc.FilterUpdateOutput
		usable bool
	}{
		{"filter sets a global next hop", answerSet("next-hop", `"`+offLinkGlob+`"`), true},
		{"filter accepts the route as it is", rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newOffLinkRig(t, 65002, offLinkTable)
			rig.session.settings.RSClient = true
			rig.session.settings.ImportPolicy = answerPolicyAt(t, "bgp import", routepolicy.FinalAccept, "next-hop-filter")
			rig.reactor.orderedIngressSteps = []orderedIngressStep{{name: policyChainStepName, policyChain: true}}
			rig.reactor.filterTransportSeam = &answerTransport{reads: []string{"next-hop"}, sets: []string{"next-hop"},
				answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput { return tc.answer }}

			received := rig.receive(t, offLinkUpdate(65002, offLinkNH))

			require.Len(t, received, 1)
			if tc.usable {
				requireOffLinkAnnouncement(t, received[0], offLinkGlob)
				require.Empty(t, rig.filtered)
				return
			}
			requireOffLinkWithdrawal(t, received[0])
			require.Len(t, rig.filtered, 1)
			requireOffLinkAnnouncement(t, rig.filtered[0], offLinkNH)
		})
	}
}

// TestLinkLocalOnlyNextHopKeepsTheOtherRoutesOfTheUpdate mixes the unusable
// announcement with IPv4 routes, with explicit withdrawals, and with an
// MP_UNREACH_NLRI that withdraws nothing.
//
// VALIDATES: the other routes are delivered as received, the unusable one is
// withdrawn in an UPDATE of its own, and no delivered UPDATE holds two
// MP_UNREACH_NLRI (RFC 7606 Section 3(g)). When no other route is left, the
// withdrawal is the only UPDATE delivered.
// PREVENTS: an unusable IPv6 next hop withdrawing IPv4 routes that carry their
// own, a withdrawal lost because the UPDATE already held one, and an End-of-RIB
// marker the peer never sent (receive refuses one in every case).
func TestLinkLocalOnlyNextHopKeepsTheOtherRoutesOfTheUpdate(t *testing.T) {
	ipv4 := []byte{24, 203, 0, 113}
	nextHop := collapseAttr(0x40, byte(attribute.AttrNextHop), []byte{198, 51, 100, 7})
	reach := collapseAttr(0x80, byte(attribute.AttrMPReachNLRI), offLinkReach(offLinkNH))
	explicit := []byte{0, 2, 1, 0x30, 0x20, 0x01, 0x0d, 0xb8, 0x57, 0x02}

	t.Run("ipv4 route", func(t *testing.T) {
		rig := newOffLinkRig(t, 65002, offLinkTable)
		received := rig.receive(t, makeUpdateBody(nil, offLinkAttrs(65002, nextHop, reach), ipv4))
		require.Len(t, received, 2)
		nlri, err := received[0].NLRI()
		require.NoError(t, err)
		require.Equal(t, ipv4, nlri)
		require.Equal(t, []byte{198, 51, 100, 7}, offLinkAttr(t, received[0], attribute.AttrNextHop))
		require.Empty(t, offLinkAttr(t, received[0], attribute.AttrMPReachNLRI))
		requireOffLinkWithdrawal(t, received[1])
	})
	t.Run("explicit withdrawal", func(t *testing.T) {
		rig := newOffLinkRig(t, 65002, offLinkTable)
		unreach := collapseAttr(0x80, byte(attribute.AttrMPUnreachNLRI), explicit)
		received := rig.receive(t, makeUpdateBody(nil, offLinkAttrs(65002, reach, unreach), nil))
		require.Len(t, received, 2)
		require.Empty(t, offLinkAttr(t, received[0], attribute.AttrMPReachNLRI))
		require.Equal(t, explicit, offLinkAttr(t, received[0], attribute.AttrMPUnreachNLRI))
		requireOffLinkWithdrawal(t, received[1])
	})
	t.Run("legacy withdrawal", func(t *testing.T) {
		rig := newOffLinkRig(t, 65002, offLinkTable)
		received := rig.receive(t, makeUpdateBody(ipv4, offLinkAttrs(65002, reach), nil))
		require.Len(t, received, 2)
		payload := received[0].Payload()
		length := int(binary.BigEndian.Uint16(payload[:2]))
		require.Equal(t, ipv4, payload[2:2+length])
		requireOffLinkWithdrawal(t, received[1])
	})
	t.Run("withdrawal attribute with no prefix", func(t *testing.T) {
		rig := newOffLinkRig(t, 65002, offLinkTable)
		empty := collapseAttr(0x80, byte(attribute.AttrMPUnreachNLRI), []byte{0, 1, 1})
		received := rig.receive(t, makeUpdateBody(nil, offLinkAttrs(65002, reach, empty), nil))
		require.Len(t, received, 1)
		requireOffLinkWithdrawal(t, received[0])
	})
}

// TestLinkLocalOnlyNextHopFollowsTheInterfaceTable replaces the interface view
// under one session and sends the same route again.
//
// VALIDATES: the hop count is read from the current view: the sender's subnet
// appearing makes the next announcement usable, and its removal makes the
// re-announcement a withdrawal.
// PREVENTS: the answer settled once at session setup.
func TestLinkLocalOnlyNextHopFollowsTheInterfaceTable(t *testing.T) {
	rig := newOffLinkRig(t, 65002, offLinkTable)
	for _, step := range []struct {
		connected string
		usable    bool
	}{
		{offLinkTable, false},
		{onLinkTable, true},
		{offLinkTable, false},
	} {
		rig.attach(step.connected)
		received := rig.receive(t, offLinkUpdate(65002, offLinkNH))
		require.Len(t, received, 1)
		if step.usable {
			requireOffLinkAnnouncement(t, received[0], offLinkNH)
			continue
		}
		requireOffLinkWithdrawal(t, received[0])
	}
}

// TestRefusedOffLinkRoutesAreCountedOnThePeer refuses one UPDATE of two routes.
//
// VALIDATES: the peer's refusal record counts both routes under a code and a
// reason of their own, the log record carries the same code, and an accepted
// route adds nothing.
// PREVENTS: a refusal doctor cannot show, or one shown as a malformed UPDATE.
func TestRefusedOffLinkRoutesAreCountedOnThePeer(t *testing.T) {
	const code = "doctor-bgp-received-route-refused"
	logs := captureSessionLog(t, slog.LevelWarn)
	rig := newOffLinkRig(t, 65002, offLinkTable)
	rig.receive(t, offLinkUpdate(65002, offLinkGlob))
	_, found := refusalFinding(rig.peer, code)
	require.False(t, found, "an accepted route is no refusal")

	second := []byte{0x30, 0x20, 0x01, 0x0d, 0xb8, 0x57, 0x02}
	value := append(offLinkReach(offLinkNH), second...)
	rig.receive(t, makeUpdateBody(nil, offLinkAttrs(65002, collapseAttr(0x80, byte(attribute.AttrMPReachNLRI), value)), nil))

	row, found := refusalFinding(rig.peer, code)
	require.True(t, found)
	require.Contains(t, row.Message, "recorded 2 refusals")
	require.Contains(t, row.Message, "link-local next hop alone, not found on a link Ze shares with the peer: 2")
	_, malformed := refusalFinding(rig.peer, codeDoctorBGPMalformedFromPeer)
	require.False(t, malformed, "the UPDATE is well formed")
	require.Contains(t, logs.String(), "code="+code)
	require.NotContains(t, logs.String(), codeDoctorBGPMalformedFromPeer)
}

// TestUnreadableRouteKeepsTheSenderDistance takes the route to a multihop sender
// away while its session stays up, then the interface table.
//
// VALIDATES: neither failed read ends the multihop answer, so the routes stay
// refused and no ROUTE-REFRESH is owed yet, and the failed lookup is logged once.
// A lookup that answers again decides.
// PREVENTS: a route flap that accepts the Link-Local-only routes of a multihop
// peer.
func TestUnreadableRouteKeepsTheSenderDistance(t *testing.T) {
	logs := captureSessionLog(t, slog.LevelWarn)
	rig := newOffLinkRig(t, 65002, offLinkTable)
	rig.peer.negotiated.Store(&NegotiatedCapabilities{RouteRefresh: true})
	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])

	rig.attachment.set(network.AttachmentUnspecified, errors.New("network is unreachable"))
	table := stubAddressTable(t, offLinkTable, "172.31.0.2/16")
	rig.reactor.refreshPeerLinkScopes()
	calls := rig.attachment.calls.Load()
	clk := rig.startWorker(t)
	rig.advanceToLookup(t, clk, calls+1)
	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
	rig.advanceToLookup(t, clk, calls+2)
	require.True(t, rig.session.owesOffLinkRefresh())
	require.Equal(t, 1, strings.Count(logs.String(), "the route to this BGP peer could not be read"))

	table.fail(errors.New("netlink receive: no buffer space available"))
	rig.reactor.refreshPeerLinkScopes()
	require.Nil(t, rig.session.nextHopScope.Load())
	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])

	rig.attachment.set(network.AttachmentOnLink, nil)
	table.set(offLinkTable)
	// Read before the event that can start the next lookup.
	calls = rig.attachment.calls.Load()
	rig.reactor.refreshPeerLinkScopes()
	rig.advanceToLookup(t, clk, calls+1)
	rig.requireRouteRefresh(t)
	requireOffLinkAnnouncement(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0], offLinkNH)
}

// TestRefusalRepeatsTheRouteLookup refuses the route of a directly attached
// unnumbered peer whose on-link route was missing at the last lookup. No address
// or neighbor event follows.
//
// VALIDATES: the refusal itself makes the worker look the route up, once per
// cooldown however many routes are refused, and the peer is asked for its routes
// when the on-link route is back.
// PREVENTS: such a peer counted as behind a gateway for the rest of the session,
// and one kernel lookup for each refused UPDATE.
func TestRefusalRepeatsTheRouteLookup(t *testing.T) {
	rig := newOffLinkRig(t, 65002, "10.255.0.2/32")
	rig.peer.negotiated.Store(&NegotiatedCapabilities{RouteRefresh: true})
	calls := rig.attachment.calls.Load()
	clk := rig.startWorker(t)

	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
	require.Eventually(t, func() bool { return rig.attachment.calls.Load() == calls+1 }, 5*time.Second, time.Millisecond)
	for range 3 {
		requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
	}
	// The clock stands still, so the cooldown runs and the wake waits for its end.
	require.Len(t, rig.peer.refreshWake, 1)
	require.Equal(t, calls+1, rig.attachment.calls.Load())

	rig.attachment.set(network.AttachmentOnLink, nil)
	rig.advanceToLookup(t, clk, calls+2)
	rig.requireRouteRefresh(t)
	requireOffLinkAnnouncement(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0], offLinkNH)
}

// TestWatchEventsLookUpTheRouteOnlyWhenOwed runs the watch fan-out, which an
// address event and a neighbor event share.
//
// VALIDATES: the fan-out never looks a route up itself. It asks the worker when
// the addresses changed and do not settle the distance, or when routes are
// refused, and not for an unchanged table.
// PREVENTS: one kernel lookup per multihop peer for every neighbor change.
func TestWatchEventsLookUpTheRouteOnlyWhenOwed(t *testing.T) {
	rig := newOffLinkRig(t, 65002, offLinkTable)
	table := stubAddressTable(t, offLinkTable)
	calls := rig.attachment.calls.Load()

	rig.reactor.refreshPeerLinkScopes()
	require.Empty(t, rig.peer.refreshWake, "nothing changed and nothing is refused")
	table.set(offLinkTable, "172.31.0.2/16")
	rig.reactor.refreshPeerLinkScopes()
	require.Len(t, rig.peer.refreshWake, 1, "the new table does not settle the distance")
	<-rig.peer.refreshWake
	table.set(onLinkTable)
	rig.reactor.refreshPeerLinkScopes()
	require.Empty(t, rig.peer.refreshWake, "the table puts the sender one hop away")
	require.False(t, rig.session.judgesLinkLocalNextHops())

	rig.attach(offLinkTable)
	calls++ // attach makes a lookup of its own.
	table.set(offLinkTable)
	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
	<-rig.peer.refreshWake
	rig.reactor.refreshPeerLinkScopes()
	require.Len(t, rig.peer.refreshWake, 1, "a refused route is worth another lookup")
	require.Equal(t, calls, rig.attachment.calls.Load())
}

// TestRefusedOffLinkRoutesAreAskedForAgain refuses a route, then lets an address
// event put the sender on a connected subnet, while the worker is idle and while
// it waits out the cooldown of a re-advertisement pass.
//
// VALIDATES: the event wakes the peer's worker, which sends one ROUTE-REFRESH for
// the family of the refused route and no other, once.
// PREVENTS: a route missing for the rest of a healthy session because an address
// was removed and added again while the peer announced it.
func TestRefusedOffLinkRoutesAreAskedForAgain(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cooling bool
	}{{"idle worker", false}, {"worker in a re-advertisement cooldown", true}} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newOffLinkRig(t, 65002, offLinkTable)
			rig.peer.negotiated.Store(&NegotiatedCapabilities{RouteRefresh: true})
			requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
			<-rig.peer.refreshWake // The refusal's own wake: the event is the subject.
			passes := make(chan struct{}, 1)
			hook := func(context.Context) {
				select {
				case passes <- struct{}{}:
				default: // One pass is enough.
				}
			}
			rig.peer.readvertisePassHook.Store(&hook)
			rig.startWorker(t)
			if tc.cooling {
				rig.peer.readvertiseWake <- struct{}{}
				select {
				case <-passes:
				case <-time.After(5 * time.Second):
					t.Fatal("the re-advertisement pass did not run")
				}
			}

			stubAddressTable(t, onLinkTable)
			rig.reactor.refreshPeerLinkScopes()

			rig.requireRouteRefresh(t)
			require.False(t, rig.session.owesOffLinkRefresh(), "the request is owed once")
		})
	}
}

// TestEndedSessionOwesNoRouteRefresh replaces the session between the refusal and
// the request.
//
// VALIDATES: nothing is logged when the session that owed the request is gone.
// PREVENTS: a warning that tells the operator to restart a session the peer has
// just replaced, with its whole table on the way.
func TestEndedSessionOwesNoRouteRefresh(t *testing.T) {
	logs := captureReactorLog(t)
	rig := newOffLinkRig(t, 65002, offLinkTable)
	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
	rig.attach(onLinkTable)
	rig.peer.mu.Lock()
	rig.peer.session = NewSession(rig.session.settings)
	rig.peer.mu.Unlock()

	rig.peer.sendOwedRouteRefresh(rig.session, false)

	require.False(t, rig.session.owesOffLinkRefresh(), "the request was attempted")
	require.NotContains(t, logs.String(), "could not ask the peer")
}

// TestUnsentRouteRefreshIsReportedOnALiveSessionAlone owes a request to a peer
// that cannot be asked, and to one whose connection fails the write.
//
// VALIDATES: the operator is told when the session stays up with its routes as they
// were. A failed write ends the session and is not reported here.
// PREVENTS: a warning that tells the operator to restart a session the failed write
// has just ended, and a peer without Route Refresh left behind in silence.
func TestUnsentRouteRefreshIsReportedOnALiveSessionAlone(t *testing.T) {
	for _, tc := range []struct {
		name         string
		routeRefresh bool
		reported     bool
	}{{"peer without Route Refresh", false, true}, {"failed write", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureReactorLog(t)
			rig := newOffLinkRig(t, 65002, offLinkTable)
			rig.peer.negotiated.Store(&NegotiatedCapabilities{RouteRefresh: tc.routeRefresh})
			requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
			rig.attach(onLinkTable)
			if tc.routeRefresh {
				require.NoError(t, rig.client.Close())
			}

			rig.peer.sendOwedRouteRefresh(rig.session, false)

			require.False(t, rig.session.owesOffLinkRefresh(), "the request was attempted")
			require.Equal(t, tc.reported, strings.Contains(logs.String(), "could not ask the peer"))
			require.Equal(t, !tc.reported, rig.session.tearingDown.Load(), "a failed write ends its session")
		})
	}
}

// TestUnreadableInterfaceTableEndsTheConnection fails the read that follows the
// publication of a connection.
//
// VALIDATES: the connection is refused with the cause and closed, so the peer
// retries.
// PREVENTS: an Established session with no interface view, which withdraws every
// IPv4 route until an address changes.
func TestUnreadableInterfaceTableEndsTheConnection(t *testing.T) {
	readErr := errors.New("netlink receive: no buffer space available")
	stubAddressTable(t).fail(readErr)
	settings := NewPeerSettings(netip.MustParseAddr("10.255.0.3"), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionPassive
	s := NewSession(settings)
	client, server := net.Pipe()
	t.Cleanup(func() {
		s.stopSessionTimers()
		_ = client.Close()
		_ = server.Close()
	})
	startSession(t, s)
	// A net.Pipe end takes no deadline once its peer is closed, and Accept closes
	// the server end before it returns.
	require.NoError(t, client.SetDeadline(time.Now().Add(5*time.Second)))

	require.ErrorIs(t, s.Accept(server), readErr)

	require.Nil(t, s.Conn())
	_, err := client.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF, "no OPEN is sent and the socket is closed")
}

// TestAdoptedCandidateRereadsTheInterfaceTable changes the interface table while
// an incoming connection is a private candidate, when an address event refreshes
// only the session it is about to replace.
//
// VALIDATES: adoption judges next hops against the table as it is then, and a
// failed read ends the connection.
// PREVENTS: the winner of a collision keeping the view of before the change.
func TestAdoptedCandidateRereadsTheInterfaceTable(t *testing.T) {
	readErr := errors.New("netlink receive: no buffer space available")
	for _, tc := range []struct {
		name string
		err  error
	}{{"table changed", nil}, {"table unreadable", readErr}} {
		t.Run(tc.name, func(t *testing.T) {
			table := stubAddressTable(t, offLinkTable)
			peer := NewPeer(NewPeerSettings(netip.MustParseAddr("127.0.0.1"), 65000, 65001, 0x01010101))
			session := peer.newIncomingSession()
			incomingCorrectionStart(t, session, false)
			require.Equal(t, table.prefixes, session.nextHopScope.Load().addresses)
			table.set(onLinkTable)
			if tc.err != nil {
				table.fail(tc.err)
			}

			err := session.adoptIncoming(func(_, _ fsm.State, _ fsm.Event) {}, &sessionLeave{}, false)

			if tc.err != nil {
				require.ErrorIs(t, err, readErr)
				require.Nil(t, session.Conn())
				return
			}
			require.NoError(t, err)
			require.Equal(t, table.prefixes, session.nextHopScope.Load().addresses)
		})
	}
}

// TestSessionRereadsTheInterfaceTableOnceConnected connects a session and looks at
// it each time it reads the interface table.
//
// VALIDATES: the session judges next hops against one read, made after its
// connection was published and when it had no view.
// PREVENTS: a session keeping a view read before an address event that found no
// connection to refresh, and a second dump of the table for each connection.
func TestSessionRereadsTheInterfaceTableOnceConnected(t *testing.T) {
	stubPeerAttachment(t, network.AttachmentGateway, nil)
	settings := NewPeerSettings(netip.MustParseAddr("10.255.0.3"), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionPassive
	s := NewSession(settings)
	client, server := net.Pipe()
	drained := make(chan struct{})
	t.Cleanup(func() {
		s.stopSessionTimers()
		_ = client.Close()
		_ = server.Close()
		<-drained
	})
	go func() {
		defer close(drained)
		_, _ = io.Copy(io.Discard, client) // The session writes its OPEN.
	}()
	changed := netip.MustParsePrefix(onLinkTable)
	reads := 0
	saved := readAddressTable
	readAddressTable = func() ([]netip.Prefix, error) {
		reads++
		require.NotNil(t, s.Conn(), "the table is read once the connection is published")
		require.Nil(t, s.nextHopScope.Load(), "no view is published before that read")
		return []netip.Prefix{changed}, nil
	}
	t.Cleanup(func() { readAddressTable = saved })
	startSession(t, s)

	require.NoError(t, s.Accept(server))

	require.Equal(t, 1, reads)
	require.Equal(t, []netip.Prefix{changed}, s.nextHopScope.Load().addresses)
}

// TestLinkLocalGatewayIsComparedWithTheNextHop gives the sender a route through
// Link-Local gateways on eth0: the sender itself, or a router in front of it.
//
// VALIDATES: the route is kept when its Link-Local next hop is one of the gateways
// or a resolved neighbor on their device, and refused otherwise, with no route
// lookup for the UPDATE.
// PREVENTS: the routes of an attached unnumbered peer refused, and those of a
// sender behind another router used with an address that names no host on the link.
func TestLinkLocalGatewayIsComparedWithTheNextHop(t *testing.T) {
	unresolved := offLinkNeighbor(offLinkNH, offLinkDevice)
	unresolved.Binding = network.NeighborBindingInvalid
	for _, tc := range []struct {
		name      string
		gateways  []string
		neighbors []network.Neighbor
		kept      bool
	}{
		{"the next hop is the gateway", []string{offLinkNH}, nil, true},
		{"the next hop is the second gateway", []string{otherRouter, offLinkNH}, nil, true},
		{"another router is the gateway", []string{otherRouter}, nil, false},
		{"third router on the link", []string{otherRouter}, []network.Neighbor{offLinkNeighbor(offLinkNH, offLinkDevice)}, true},
		{"the address is bound on another link", []string{otherRouter}, []network.Neighbor{offLinkNeighbor(offLinkNH, "eth1")}, false},
		{"the neighbor entry is not resolved", []string{otherRouter}, []network.Neighbor{unresolved}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newOffLinkRig(t, 65002, unnumberedTable)
			rig.attachment.setVia(tc.gateways...)
			rig.session.refreshNextHopScope(linkTableRead{
				addresses: []netip.Prefix{netip.MustParsePrefix(unnumberedTable)},
				neighbors: neighborView{links: network.NewNeighborLinkLocals(tc.neighbors)},
			}, rig.client)
			rig.session.readSenderDistance()
			calls := rig.attachment.calls.Load()

			received := rig.receive(t, offLinkUpdate(65002, offLinkNH))

			require.Len(t, received, 1)
			require.Equal(t, calls, rig.attachment.calls.Load())
			if tc.kept {
				requireOffLinkAnnouncement(t, received[0], offLinkNH)
				return
			}
			requireOffLinkWithdrawal(t, received[0])
		})
	}
}

// TestResolvedNeighborBringsRefusedRoutesBack refuses a route whose next hop is a
// third router Ze has no neighbor entry for yet. The entry then appears.
//
// VALIDATES: the neighbor event makes Ze ask the peer for the family again, and
// the route is kept when it arrives.
// PREVENTS: such a route missing for the rest of the session because Ze had not
// resolved its next hop when it arrived.
func TestResolvedNeighborBringsRefusedRoutesBack(t *testing.T) {
	rig := newOffLinkRig(t, 65002, unnumberedTable)
	rig.attachment.setVia(otherRouter)
	rig.session.readSenderDistance()
	rig.negotiateRouteRefresh()
	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
	<-rig.peer.refreshWake // The refusal's own wake: the event is the subject.
	require.Empty(t, rig.session.takeOffLinkRefresh(nil), "the next hop is still unusable")
	rig.startWorker(t)

	stubAddressTable(t, unnumberedTable)
	stubNeighborTable(t, offLinkNeighbor(offLinkNH, offLinkDevice))
	rig.reactor.refreshPeerLinkScopes()

	rig.requireRouteRefresh(t)
	requireOffLinkAnnouncement(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0], offLinkNH)
}

// TestStricterRouteJudgesAcceptedRoutesAgain accepts a route, then changes the link
// to the sender so that the next hop names no host Ze can reach.
//
// VALIDATES: Ze asks the peer for its IPv6 routes again, once, and refuses the
// route when it arrives.
// PREVENTS: a route that became unresolvable staying in use until the peer happens
// to announce it again (RFC 4271 Section 9.1.2).
func TestStricterRouteJudgesAcceptedRoutesAgain(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after string
		gateway       string
		change        func(*attachmentStub)
	}{
		{"the sender leaves the connected subnet", onLinkTable, offLinkTable, otherRouter,
			func(stub *attachmentStub) { stub.set(network.AttachmentGateway, nil) }},
		{"another router comes in front of the sender", unnumberedTable, "10.255.1.2/32", offLinkNH,
			func(stub *attachmentStub) { stub.setVia(otherRouter) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newOffLinkRigVia(t, 65002, tc.before, network.AttachmentOnLink, nil)
			rig.attachment.setVia(tc.gateway)
			rig.session.readSenderDistance()
			rig.negotiateRouteRefresh()
			requireOffLinkAnnouncement(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0], offLinkNH)
			tc.change(rig.attachment)
			rig.startWorker(t)

			stubAddressTable(t, tc.after)
			rig.reactor.refreshPeerLinkScopes()

			rig.requireRouteRefresh(t)
			requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
			require.False(t, rig.session.readSenderDistance(), "the same route is no stricter than itself")
		})
	}
}

// TestChangedGatewayAsksForKeptLinkLocalRoutesAlone changes the Link-Local gateway
// of the route to a sender, as an IGP does when it converges.
//
// VALIDATES: Ze asks for nothing when every route of the peer has a Global next
// hop, and for the family, once, when Ze kept a route with a Link-Local alone.
// PREVENTS: each change of gateway making every IPv6 multihop peer send its whole
// table again for routes the check never judges.
func TestChangedGatewayAsksForKeptLinkLocalRoutesAlone(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hop   string
		asked []family.Family
	}{
		{"Global next hop", offLinkGlob, nil},
		{"Link-Local next hop alone", offLinkNH, []family.Family{family.IPv6Unicast}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newOffLinkRigVia(t, 65002, unnumberedTable, network.AttachmentOnLink, nil)
			rig.attachment.setVia(offLinkNH)
			require.True(t, rig.session.readSenderDistance(), "nothing judged the sender before")
			requireOffLinkAnnouncement(t, rig.receive(t, offLinkUpdate(65002, tc.hop))[0], tc.hop)

			rig.attachment.setVia(otherRouter)
			require.False(t, rig.session.readSenderDistance(), "the last route judged every next hop")

			require.ElementsMatch(t, tc.asked, rig.session.takeOffLinkRefresh(nil))
			require.Empty(t, rig.session.takeOffLinkRefresh(nil), "the families are owed once")
		})
	}
}

// TestKeptRouteIsJudgedAgainOnceRecorded records a route judged usable after the
// route to its sender was replaced, as the worker can between the two.
//
// VALIDATES: the second judgement refuses the next hop.
// PREVENTS: a route kept on a replaced answer and recorded too late to be asked
// for, which would stay in use for the rest of the session.
func TestKeptRouteIsJudgedAgainOnceRecorded(t *testing.T) {
	rig := newOffLinkRigVia(t, 65002, unnumberedTable, network.AttachmentOnLink, nil)
	hop := netip.MustParseAddr(offLinkNH)
	rig.attachment.setVia(offLinkNH)
	rig.session.readSenderDistance()
	require.True(t, rig.session.keepLinkLocalRoute(family.IPv6Unicast, hop))

	rig.attachment.setVia(otherRouter)
	rig.session.readSenderDistance()

	require.False(t, rig.session.keepLinkLocalRoute(family.IPv6Unicast, hop))
}

// TestFailedLookupIsRepeatedWithNoEvent fails the route lookup of a connecting
// session. No address event, neighbor event or refusal follows.
//
// VALIDATES: the worker repeats the lookup until it answers. The answer then
// judges the route Ze accepted meanwhile.
// PREVENTS: one failed netlink read that turns the check off for the session.
func TestFailedLookupIsRepeatedWithNoEvent(t *testing.T) {
	rig := newOffLinkRigVia(t, 65002, unnumberedTable, network.AttachmentUnspecified, errors.New("netlink receive: no buffer space available"))
	rig.negotiateRouteRefresh()
	stubAddressTable(t, unnumberedTable)
	require.Empty(t, rig.peer.refreshWake)
	require.NoError(t, rig.session.rereadNextHopScope(rig.client))
	require.Len(t, rig.peer.refreshWake, 1, "the failed lookup wakes the worker")
	requireOffLinkAnnouncement(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0], offLinkNH)

	calls := rig.attachment.calls.Load()
	clk := rig.startWorker(t)
	rig.advanceToLookup(t, clk, calls+3)
	rig.attachment.set(network.AttachmentGateway, nil)
	// A lookup in flight can take either answer, so the count says nothing here.
	require.Eventually(t, func() bool {
		if !rig.session.routeLookupOwed.Load() {
			return true
		}
		clk.Add(defaultReadvertiseCooldown)
		return false
	}, 5*time.Second, time.Millisecond)

	rig.requireRouteRefresh(t)
	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
}

// TestOlderTableReadDoesNotReplaceANewerOne publishes table reads in another order
// than they were made, as the watch fan-out and a connecting session can.
//
// VALIDATES: the later read stays, and a later failed read still removes the view.
// PREVENTS: a failed read replacing a good one made after it, which withholds
// every IPv4 route of the session until an address changes.
func TestOlderTableReadDoesNotReplaceANewerOne(t *testing.T) {
	rig := newOffLinkRig(t, 65002, offLinkTable)
	readErr := errors.New("netlink receive: no buffer space available")
	newer := []netip.Prefix{netip.MustParsePrefix(onLinkTable)}

	rig.session.refreshNextHopScope(linkTableRead{addresses: newer, seq: 7}, rig.client)
	rig.session.refreshNextHopScope(linkTableRead{addrErr: readErr, seq: 6}, rig.client)
	require.NotNil(t, rig.session.nextHopScope.Load())
	rig.session.refreshNextHopScope(linkTableRead{addresses: []netip.Prefix{netip.MustParsePrefix(offLinkTable)}, seq: 5}, rig.client)
	require.Equal(t, newer, rig.session.nextHopScope.Load().addresses)

	rig.session.refreshNextHopScope(linkTableRead{addrErr: readErr, seq: 8}, rig.client)
	require.Nil(t, rig.session.nextHopScope.Load())
}

// TestNextHopRecordsAreBoundedPerPeer logs the refusals of a peer that keeps
// sending routes Ze ignores.
//
// VALIDATES: each kind of refusal writes one record per minute, and the next one
// carries the number the window swallowed.
// PREVENTS: a remote peer that writes one WARN line per UPDATE.
func TestNextHopRecordsAreBoundedPerPeer(t *testing.T) {
	s := NewSession(NewPeerSettings(netip.MustParseAddr("10.255.0.3"), 65001, 65002, 0x01020301))
	clk := newReadvertiseTestClock()
	s.clock = clk
	nextHop := collapseAttr(0x40, byte(attribute.AttrNextHop), []byte{198, 51, 100, 7})
	ignored := wireu.NewWireUpdate(makeUpdateBody(nil, offLinkAttrs(65002, nextHop), []byte{24, 203, 0, 113}), 0)
	for _, tc := range []struct {
		name, message string
		log           func()
	}{
		{"semantically incorrect NEXT_HOP", "semantically incorrect NEXT_HOP", func() { s.logIgnoredNextHopRoute(ignored) }},
		{"off-link Link-Local next hop", "its only next hop is link-local", func() {
			s.logOffLinkNextHopRoute(family.IPv6Unicast, netip.MustParseAddr(offLinkNH))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureSessionLog(t, slog.LevelWarn)
			for range 3 {
				tc.log()
			}
			require.Equal(t, 1, strings.Count(logs.String(), tc.message))
			clk.Add(nextHopLogInterval)
			tc.log()
			require.Equal(t, 2, strings.Count(logs.String(), tc.message))
			require.Contains(t, logs.String(), "suppressed=2")
		})
	}
}

// TestRefusedNextHopsAreBounded refuses routes with more distinct next hops than
// Ze remembers.
//
// VALIDATES: Ze holds offLinkNextHopsMax of them for a family, and still asks for
// the family once the sender is attached.
// PREVENTS: a peer deciding how much memory Ze holds for it.
func TestRefusedNextHopsAreBounded(t *testing.T) {
	rig := newOffLinkRig(t, 65002, offLinkTable)
	address := netip.MustParseAddr(otherRouter)
	for range 2 * offLinkNextHopsMax {
		rig.session.oweOffLinkRefresh(family.IPv6Unicast, address)
		address = address.Next()
	}
	require.Len(t, rig.session.offLinkFamilies[family.IPv6Unicast], offLinkNextHopsMax)
	require.Empty(t, rig.session.takeOffLinkRefresh(nil))

	rig.attach(onLinkTable)
	require.Equal(t, []family.Family{family.IPv6Unicast}, rig.session.takeOffLinkRefresh(nil))
	require.False(t, rig.session.owesOffLinkRefresh())
}

// TestRouteLookupNamesTheSessionSource looks the route up for one session.
//
// VALIDATES: the lookup carries the session's own address as its source.
// PREVENTS: the distance read from another routing table than the one a policy rule
// gives the session.
func TestRouteLookupNamesTheSessionSource(t *testing.T) {
	stub := stubPeerAttachment(t, network.AttachmentGateway, nil)
	local := netip.MustParseAddr("172.30.0.2")
	s := NewSession(NewPeerSettings(netip.MustParseAddr("10.255.0.3"), 65001, 65002, 0x01020301))

	_, known := s.lookupAttachment(&receiveNextHopScope{local: local, remote: s.settings.Address})

	require.True(t, known)
	require.Equal(t, local, *stub.source.Load())
}
