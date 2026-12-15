// Design: docs/architecture/behavior/fsm-established.md -- the received route set of every family
// Related: session_prefix_set.go -- applyReceivedRefreshMarker, markStale, purgeStale
// Related: session_read.go -- processValidatedMessage takes the ROUTE-REFRESH answer once
// Related: selected_refresh_eor.go -- normalizeReceivedRouteRefresh, routeRefreshBoRRBeforeEOR
// Related: import_observation.go -- observeBeforeImport
// RFC 7313 Section 4 -- see standards/rfc/short/rfc7313.md

package reactor

import (
	"bufio"
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgpformat "github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refreshSetSession builds an Established session over IPv4 unicast that
// negotiated route refresh; its peer sent Enhanced Route Refresh (code 70)
// when peerERR and Graceful Restart when peerGR. A maximum of 0 keeps the
// family's default `count` with no maximum; any other maximum counts the
// family by mode, with no teardown.
func refreshSetSession(t *testing.T, mode PrefixCountMode, maximum uint32, peerERR, peerGR bool) *Session {
	t.Helper()
	v4 := family.IPv4Unicast
	s := prefixReceiveSession(t, v4, mode, max(maximum, 1), false)
	if maximum == 0 {
		s.settings.PrefixMaximum = nil
		s.settings.PrefixCount = nil
		s.settings.PrefixTeardown = nil
		s.prefixCounts = newPrefixCounts(s.settings)
	}
	local := []capability.Capability{
		&capability.ASN4{ASN: s.settings.LocalAS},
		&capability.Multiprotocol{AFI: v4.AFI, SAFI: v4.SAFI},
		&capability.RouteRefresh{},
		&capability.EnhancedRouteRefresh{},
	}
	remote := []capability.Capability{
		&capability.ASN4{ASN: s.settings.PeerAS},
		&capability.Multiprotocol{AFI: v4.AFI, SAFI: v4.SAFI},
		&capability.RouteRefresh{},
	}
	if peerERR {
		remote = append(remote, &capability.EnhancedRouteRefresh{})
	}
	if peerGR {
		remote = append(remote, &capability.GracefulRestart{RestartTime: 120})
	}
	s.negotiated = capability.Negotiate(local, remote,
		capability.PeerIdentity{LocalASN: s.settings.LocalAS, PeerASN: s.settings.PeerAS})
	require.True(t, s.negotiated.RouteRefresh)
	require.Equal(t, peerERR, s.negotiated.PeerAdvertised(capability.CodeEnhancedRouteRefresh))
	return s
}

// refreshReceive feeds one IPv4 unicast ROUTE-REFRESH whose third octet is
// subtype through processMessage, and answers how many times it was delivered.
func refreshReceive(t *testing.T, s *Session, subtype message.RouteRefreshSubtype) int {
	t.Helper()
	body := refreshMarkerWire(subtype)[message.HeaderLen:]
	delivered := 0
	s.onMessageReceived = func(_ *Session, _ netip.Addr, typ msgtype.MessageType, _ []byte,
		_ *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection,
		_ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		if typ == msgtype.TypeROUTEREFRESH {
			delivered++
		}
		return false
	}
	header := message.Header{Type: msgtype.TypeROUTEREFRESH, Length: uint16(message.HeaderLen + len(body))}
	err, _ := s.processMessage(&header, body, BufHandle{ID: noPoolBufID, Buf: body})
	require.NoError(t, err)
	require.Equal(t, fsm.StateEstablished, s.State())
	return delivered
}

// ipv4Routes returns the IPv4 /24 routes first to last-1, back to back.
func ipv4Routes(first, last int) []byte {
	var out []byte
	for i := first; i < last; i++ {
		out = append(out, ipv4Route(i)...)
	}
	return out
}

// VALIDATES: AC-9 -- a BoRR, a re-announcement of part of the family's routes
// and the EoRR leave routes-received unchanged until the EoRR, which lowers it
// by exactly the routes not re-sent.
// PREVENTS: the session keeping the routes bgp-rib purged at the EoRR.
func TestRefreshSetEoRRPurgesRoutesNotResent(t *testing.T) {
	v4 := family.IPv4Unicast
	fk := familyKey(v4)
	s := refreshSetSession(t, PrefixCountOffered, 0, true, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 10), nil), true)
	requireReceived(t, s, v4, 10)
	require.Equal(t, 1, refreshReceive(t, s, message.RouteRefreshBoRR))
	requireReceived(t, s, v4, 10)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 7), nil), true)
	requireReceived(t, s, v4, 10)
	require.Equal(t, 1, refreshReceive(t, s, message.RouteRefreshEoRR))
	requireReceived(t, s, v4, 7)
	published, ok := publishedRoutes(s, v4)
	require.True(t, ok)
	require.Equal(t, uint64(7), published)
	for i := range 10 {
		require.Equal(t, i < 7, s.prefixCounts.hasKey(fk, ipv4Route(i)), "route %d", i)
	}
}

// VALIDATES: AC-9 -- a withdrawal during the refresh lowers the count at once,
// whether its route is still stale or was re-sent.
// PREVENTS: a withdrawn stale route counted until the EoRR.
func TestRefreshSetWithdrawalDuringRefreshLowersAtOnce(t *testing.T) {
	v4 := family.IPv4Unicast
	s := refreshSetSession(t, PrefixCountOffered, 0, true, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	refreshReceive(t, s, message.RouteRefreshBoRR)
	prefixReceive(t, s, prefixReceiveBody(v4, nil, ipv4Route(0)), true)
	requireReceived(t, s, v4, 2)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(1), nil), true)
	prefixReceive(t, s, prefixReceiveBody(v4, nil, ipv4Route(1)), true)
	requireReceived(t, s, v4, 1)
	refreshReceive(t, s, message.RouteRefreshEoRR)
	requireReceived(t, s, v4, 0)
}

// VALIDATES: AC-9 -- a new route announced during the refresh raises the count
// and survives the EoRR.
// PREVENTS: a route first seen during a refresh purged as stale.
func TestRefreshSetNewRouteDuringRefreshRaisesCount(t *testing.T) {
	v4 := family.IPv4Unicast
	s := refreshSetSession(t, PrefixCountOffered, 0, true, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 2), nil), true)
	refreshReceive(t, s, message.RouteRefreshBoRR)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(5), nil), true)
	requireReceived(t, s, v4, 3)
	refreshReceive(t, s, message.RouteRefreshEoRR)
	requireReceived(t, s, v4, 1)
	require.True(t, s.prefixCounts.hasKey(familyKey(v4), ipv4Route(5)))
}

// VALIDATES: AC-9 -- a second BoRR before the EoRR makes the routes re-sent
// since the first stale again, as bgp-rib marks every route of the family.
// PREVENTS: a route re-sent before the second BoRR surviving an EoRR that
// bgp-rib purges it at.
func TestRefreshSetSecondBoRRMakesResentStaleAgain(t *testing.T) {
	v4 := family.IPv4Unicast
	fk := familyKey(v4)
	s := refreshSetSession(t, PrefixCountOffered, 0, true, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	refreshReceive(t, s, message.RouteRefreshBoRR)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(0), nil), true)
	refreshReceive(t, s, message.RouteRefreshBoRR)
	requireReceived(t, s, v4, 3)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(1), nil), true)
	refreshReceive(t, s, message.RouteRefreshEoRR)
	requireReceived(t, s, v4, 1)
	require.False(t, s.prefixCounts.hasKey(fk, ipv4Route(0)), "re-sent before the second BoRR, then not again")
	require.True(t, s.prefixCounts.hasKey(fk, ipv4Route(1)))
}

// VALIDATES: AC-9 -- an EoRR with no BoRR before it moves nothing (RFC 7313
// Section 4 lets the receiver ignore it, and bgp-rib does).
// PREVENTS: an unpaired EoRR purging the family's routes.
func TestRefreshSetEoRRWithoutBoRRMovesNothing(t *testing.T) {
	v4 := family.IPv4Unicast
	s := refreshSetSession(t, PrefixCountOffered, 0, true, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	require.Equal(t, 1, refreshReceive(t, s, message.RouteRefreshEoRR))
	requireReceived(t, s, v4, 3)
}

// VALIDATES: AC-9 -- a BoRR from a graceful-restart peer before its End-of-RIB
// for the family is ignored before any reader (routeRefreshBoRRBeforeEOR), so
// the set does not move and the EoRR after it finds nothing stale.
// PREVENTS: the set acting on a marker no plugin was handed.
func TestRefreshSetBoRRBeforeEoRFromGRPeerMovesNothing(t *testing.T) {
	v4 := family.IPv4Unicast
	s := refreshSetSession(t, PrefixCountOffered, 0, true, true)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	require.Equal(t, 0, refreshReceive(t, s, message.RouteRefreshBoRR), "the early BoRR is ignored")
	requireReceived(t, s, v4, 3)
	require.Equal(t, 1, refreshReceive(t, s, message.RouteRefreshEoRR))
	requireReceived(t, s, v4, 3)
}

// VALIDATES: AC-9 -- an installed family whose maximum equals its route count
// is not refused for its routes re-sent during the refresh: the count reads
// both sets, and a re-sent identity moves from one to the other.
// PREVENTS: a full refresh tearing down a peer at its maximum.
func TestRefreshSetInstalledAtMaximumAcceptsResentRoutes(t *testing.T) {
	v4 := family.IPv4Unicast
	s := refreshSetSession(t, PrefixCountInstalled, 3, true, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	refreshReceive(t, s, message.RouteRefreshBoRR)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	requireReceived(t, s, v4, 3)
	refreshReceive(t, s, message.RouteRefreshEoRR)
	requireReceived(t, s, v4, 3)
	prefixReceiveCount(t, s, v4, 3)
}

// VALIDATES: AC-9 -- an UPDATE refused at the maximum during the refresh leaves
// both sets as they were: its re-sent identity stays stale and its new one
// stays out.
// PREVENTS: a refused message moving an identity out of the stale set.
func TestRefreshSetRefusedUpdateLeavesBothSets(t *testing.T) {
	v4 := family.IPv4Unicast
	fk := familyKey(v4)
	s := refreshSetSession(t, PrefixCountInstalled, 3, true, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	refreshReceive(t, s, message.RouteRefreshBoRR)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(0), nil), true)
	prefixReceive(t, s, prefixReceiveBody(v4, append(ipv4Route(1), ipv4Route(7)...), nil), false)
	requireReceived(t, s, v4, 3)
	require.Equal(t, 1, s.prefixCounts.shortSets[fk].len(), "the current set holds route 0 alone")
	require.Equal(t, 2, s.prefixCounts.stale[fk].size(), "routes 1 and 2 are still stale")
	require.False(t, s.prefixCounts.hasKey(fk, ipv4Route(7)))
	refreshReceive(t, s, message.RouteRefreshEoRR)
	requireReceived(t, s, v4, 1)
}

// VALIDATES: AC-9 -- a plain route refresh (subtype 0) from a peer that sent
// Enhanced Route Refresh moves nothing and starts no stale set.
// PREVENTS: a refresh request read as a BoRR.
func TestRefreshSetPlainRefreshMovesNothing(t *testing.T) {
	v4 := family.IPv4Unicast
	s := refreshSetSession(t, PrefixCountOffered, 0, true, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	require.Equal(t, 1, refreshReceive(t, s, message.RouteRefreshNormal))
	requireReceived(t, s, v4, 3)
	require.Nil(t, s.prefixCounts.stale[familyKey(v4)])
	refreshReceive(t, s, message.RouteRefreshEoRR)
	requireReceived(t, s, v4, 3)
}

// VALIDATES: AC-9 -- a ROUTE-REFRESH whose third octet is 1, then 2, from a
// peer that did not send Enhanced Route Refresh moves nothing: the octet is
// RFC 2918's Reserved field there.
// PREVENTS: the set purging routes on a Reserved octet.
func TestRefreshSetNonEnhancedPeerSubtypeMovesNothing(t *testing.T) {
	v4 := family.IPv4Unicast
	s := refreshSetSession(t, PrefixCountOffered, 0, false, false)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Routes(0, 3), nil), true)
	require.Equal(t, 1, refreshReceive(t, s, message.RouteRefreshBoRR))
	requireReceived(t, s, v4, 3)
	require.Nil(t, s.prefixCounts.stale[familyKey(v4)])
	require.Equal(t, 1, refreshReceive(t, s, message.RouteRefreshEoRR))
	requireReceived(t, s, v4, 3)
}

// refreshReading is what one reader saw of a delivered ROUTE-REFRESH.
type refreshReading struct {
	subtype byte
	event   string
}

// refreshReaders is what every reader of two received ROUTE-REFRESH frames
// saw: the delivered event, the import observation and the session's set.
type refreshReaders struct {
	delivered  []refreshReading
	observed   []importobserve.Kind
	received   []int
	staleMoved int
}

// readRefreshFrames feeds a ROUTE-REFRESH whose third octet is 1, then one
// whose third octet is 2, through Session.ReadAndProcess and the peer's own
// callback (messageReceiverForPeer), to a session holding two IPv4 unicast
// routes, and records what each reader saw.
func readRefreshFrames(t *testing.T, peerSentCap70 bool) refreshReaders {
	t.Helper()
	var got refreshReaders
	peerAddr := netip.MustParseAddr("192.0.2.89")
	settings := NewPeerSettings(peerAddr, 65000, 65001, 0x01020301)
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	require.NoError(t, r.AddPeer(settings))
	peer, found := r.findPeerByAddr(peerAddr)
	require.True(t, found)
	require.NotZero(t, peer.sourceOwner, "the import observation needs the peer's source owner")
	bus := &preImportTestBus{}
	stop, err := importobserve.Subscribe(bus, func(observation importobserve.Message) {
		// Only the two refresh kinds are recorded; an UPDATE observation is not this test's.
		//exhaustive:ignore
		switch observation.Kind {
		case importobserve.RefreshBegin, importobserve.RefreshEnd:
			got.observed = append(got.observed, observation.Kind)
		}
	})
	require.NoError(t, err)
	// The observations arrive inline during ReadAndProcess, so the owner is
	// released when the helper returns and a second call can subscribe.
	defer stop()
	r.eventBus = bus
	r.setMessageReceiver(&testDeliveryReceiver{
		consumerCount: 1,
		onReceived: func(pi plugin.PeerInfo, msg bgptypes.RawMessage) {
			if msg.Type != msgtype.TypeROUTEREFRESH {
				return
			}
			got.delivered = append(got.delivered, refreshReading{
				subtype: msg.RawBytes[2],
				event:   bgpformat.NewJSONEncoder("test-host").Message(&pi, &msg, plugin.FormatParsed),
			})
		},
	})

	s := NewSession(settings)
	conn := &recordingConn{}
	s.conn = conn
	s.bufWriter = bufio.NewWriter(conn)
	require.NoError(t, s.fsm.Event(fsm.EventManualStart))
	require.NoError(t, s.fsm.Event(fsm.EventTCPConnectionConfirmed))
	require.NoError(t, s.fsm.Event(fsm.EventBGPOpen))
	require.NoError(t, s.fsm.Event(fsm.EventKeepaliveMsg))
	localCaps := []capability.Capability{
		&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		&capability.RouteRefresh{},
		&capability.EnhancedRouteRefresh{},
	}
	peerCaps := []capability.Capability{
		&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		&capability.RouteRefresh{},
	}
	if peerSentCap70 {
		peerCaps = append(peerCaps, &capability.EnhancedRouteRefresh{})
	}
	s.proposal = preparedOpenForTest(s, &message.Open{Version: 4, MyAS: 65000, HoldTime: 90, BGPIdentifier: 1})
	s.peerOpen = &message.Open{Version: 4, MyAS: 65001, HoldTime: 90, BGPIdentifier: 2}
	s.negotiateWith(localCaps, peerCaps)
	require.NotNil(t, s.negotiated)
	s.onMessageReceived = r.messageReceiverForPeer(peer)
	peer.establishedSession.Store(s)

	fk := familyKey(family.IPv4Unicast)
	held := prefixSection{fk: fk, bytes: ipv4Routes(1, 3), announce: true}
	s.applyPrefixSetSection(held, false)
	s.prefixSetJournal = s.prefixSetJournal[:0]
	s.settlePrefixSets([]prefixSection{held})
	require.Equal(t, 2, s.prefixCounts.setLen(fk))

	frames := append(refreshMarkerWire(message.RouteRefreshBoRR), refreshMarkerWire(message.RouteRefreshEoRR)...)
	s.bufReader = bufio.NewReader(bytes.NewReader(frames))
	require.NoError(t, s.ReadAndProcess())
	got.staleMoved = s.prefixCounts.stale[fk].size()
	published, _ := publishedRoutes(s, family.IPv4Unicast)
	got.received = append(got.received, int(published))
	require.NoError(t, s.ReadAndProcess())
	published, _ = publishedRoutes(s, family.IPv4Unicast)
	got.received = append(got.received, int(published))
	return got
}

// TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet proves that the one
// answer processValidatedMessage takes for a received ROUTE-REFRESH is what
// every reader sees: from a peer that did not send Enhanced Route Refresh
// (code 70), octets 1 and 2 are RFC 2918's Reserved field, so the delivered
// event, the import observation and the session's received route set all read
// a plain refresh; from a peer that sent it, the same frames are a BoRR and an
// EoRR to all three.
//
// MUTATION: return body unchanged from Session.normalizeReceivedRouteRefresh
// and every assertion of the peer without code 70 goes red.
//
// RFC requirement: RFC7313-4-4 negative -- from a peer that did not send the Enhanced Route Refresh Capability (code 70), a 4-octet ROUTE-REFRESH whose third octet is 1 is delivered as subtype 0 ("type":"refresh" in JSON, RawBytes[2] 0), raises no RefreshBegin import observation and moves no route of the family into the session's stale set; from a peer that sent code 70 the same frame is delivered as "borr" (RawBytes[2] 1), raises RefreshBegin and moves the family's 2 routes into the stale set.
// RFC requirement: RFC7313-4-5 negative -- from a peer that did not send code 70, a 4-octet ROUTE-REFRESH whose third octet is 2 is delivered as subtype 0 ("type":"refresh", RawBytes[2] 0), raises no RefreshEnd import observation and leaves the family's routes-received at 2; from a peer that sent code 70 the same frame is delivered as "eorr" (RawBytes[2] 2), raises RefreshEnd and drops the 2 routes not re-sent, so routes-received falls to 0.
func TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet(t *testing.T) {
	plain := readRefreshFrames(t, false)
	require.Len(t, plain.delivered, 2)
	for i, seen := range plain.delivered {
		require.Equal(t, byte(0), seen.subtype, "frame %d reaches plugins as subtype 0", i)
		require.Contains(t, seen.event, `"type":"refresh"`, "frame %d", i)
		require.NotContains(t, seen.event, `"type":"borr"`, "frame %d", i)
		require.NotContains(t, seen.event, `"type":"eorr"`, "frame %d", i)
	}
	require.Empty(t, plain.observed, "no RefreshBegin or RefreshEnd from a peer without code 70")
	require.Zero(t, plain.staleMoved, "octet 1 moves no route into the stale set")
	require.Equal(t, []int{2, 2}, plain.received, "routes-received after each frame")

	enhanced := readRefreshFrames(t, true)
	require.Len(t, enhanced.delivered, 2)
	require.Equal(t, byte(1), enhanced.delivered[0].subtype)
	require.Contains(t, enhanced.delivered[0].event, `"type":"borr"`)
	require.Equal(t, byte(2), enhanced.delivered[1].subtype)
	require.Contains(t, enhanced.delivered[1].event, `"type":"eorr"`)
	require.Equal(t, []importobserve.Kind{importobserve.RefreshBegin, importobserve.RefreshEnd}, enhanced.observed)
	require.Equal(t, 2, enhanced.staleMoved, "the BoRR moves both routes into the stale set")
	require.Equal(t, []int{2, 0}, enhanced.received, "routes-received after each frame")
}
