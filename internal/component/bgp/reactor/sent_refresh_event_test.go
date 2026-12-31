// Design: docs/architecture/api/process-protocol.md -- sent ROUTE-REFRESH observations
// Related: session_write.go -- writeRawPacketHeld and writeMessageHeld, the two writers of a ROUTE-REFRESH
// Related: refresh_targets_test.go -- sendBoundRefresh, sendUnboundRefresh
// Related: rfc7313_refresh_order_test.go -- answerRefresh, refreshMarkerWire, refreshWireLabels
package reactor

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// sentEvent is one sent message as the reactor published it, with what the
// socket held at that moment.
type sentEvent struct {
	peer plugin.PeerInfo
	msg  bgptypes.RawMessage
	wire []byte
}

// recordSentEvents connects session to the reactor the way every session a Peer
// makes is connected, and returns the list its sent messages are published to.
func recordSentEvents(r *Reactor, peer *Peer, session *Session, conn *recordingConn) *[]sentEvent {
	sent := &[]sentEvent{}
	r.clock = clock.RealClock{}
	r.setMessageReceiver(&testDeliveryReceiver{onSent: func(info plugin.PeerInfo, msg bgptypes.RawMessage) {
		*sent = append(*sent, sentEvent{peer: info, msg: msg, wire: conn.written()})
	}})
	session.onMessageReceived = session.sourceMessageCallback(r.messageReceiverForPeer(peer))
	session.onWrite = peer.touchLastWrite
	return sent
}

// requireSentRefresh fails unless event describes the ROUTE-REFRESH of subtype
// for IPv4 unicast that had just reached conn.
func requireSentRefresh(t *testing.T, event *sentEvent, peer *Peer, subtype message.RouteRefreshSubtype) {
	t.Helper()
	require.Equal(t, msgtype.TypeROUTEREFRESH, event.msg.Type)
	require.Equal(t, rpc.DirectionSent, event.msg.Direction)
	require.NotZero(t, event.msg.MessageID)
	require.Equal(t, peer.sourceOwner, event.peer.PeerOwner)
	decoded := format.DecodeRouteRefresh(event.msg.RawBytes)
	require.Equal(t, family.IPv4Unicast, decoded.Family)
	require.Equal(t, uint8(subtype), decoded.Subtype)
	require.Equal(t, map[message.RouteRefreshSubtype]string{
		message.RouteRefreshNormal: "refresh",
		message.RouteRefreshBoRR:   "borr",
		message.RouteRefreshEoRR:   "eorr",
	}[subtype], decoded.SubtypeName)
	require.Equal(t, refreshMarkerWire(subtype), event.wire, "the message was published before it was on the socket")
}

// refreshSender is one way Ze writes a ROUTE-REFRESH for IPv4 unicast.
type refreshSender struct {
	subtype message.RouteRefreshSubtype
	send    func(*testing.T, *reactorAPIAdapter, *Peer, *selector.Selector) error
}

// unboundRefreshSenders are the senders that name no destination session: the
// commands, the requests Ze makes itself, and the raw command in both forms.
func unboundRefreshSenders() map[string]refreshSender {
	command := func(subtype message.RouteRefreshSubtype) refreshSender {
		return refreshSender{subtype, func(_ *testing.T, api *reactorAPIAdapter, _ *Peer, sel *selector.Selector) error {
			return sendUnboundRefresh(api, sel, subtype)
		}}
	}
	return map[string]refreshSender{
		"refresh": command(message.RouteRefreshNormal),
		"borr":    command(message.RouteRefreshBoRR),
		"eorr":    command(message.RouteRefreshEoRR),
		"soft clear": {message.RouteRefreshNormal, func(_ *testing.T, api *reactorAPIAdapter, _ *Peer, sel *selector.Selector) error {
			_, err := api.SoftClearPeer(sel, plugin.OperatorSender())
			return err
		}},
		"request for the peer's routes": {message.RouteRefreshNormal, func(_ *testing.T, _ *reactorAPIAdapter, peer *Peer, _ *selector.Selector) error {
			return peer.requestRouteRefreshAll(peer.currentSession())
		}},
		"raw packet": {message.RouteRefreshEoRR, func(_ *testing.T, api *reactorAPIAdapter, peer *Peer, _ *selector.Selector) error {
			return api.SendRawMessage(peer.settings.Address, 0, refreshMarkerWire(message.RouteRefreshEoRR), plugin.OperatorSender())
		}},
		"raw body": {message.RouteRefreshBoRR, func(_ *testing.T, api *reactorAPIAdapter, peer *Peer, _ *selector.Selector) error {
			body := refreshMarkerWire(message.RouteRefreshBoRR)[message.HeaderLen:]
			return api.SendRawMessage(peer.settings.Address, uint8(msgtype.TypeROUTEREFRESH), body, plugin.OperatorSender())
		}},
	}
}

// VALIDATES: each sender of an unbound ROUTE-REFRESH, and the bound refresh,
// publishes one sent event with the type, family and subtype it wrote, once the
// message is on the socket. The write counts in the bytes sent and as the
// session's last write.
// PREVENTS: a ROUTE-REFRESH the peer received and no subscriber was told about,
// which is what every sender that writes a whole packet did.
func TestEveryRouteRefreshWrittenIsPublishedOnce(t *testing.T) {
	senders := unboundRefreshSenders()
	senders["bound refresh"] = refreshSender{message.RouteRefreshNormal, sendBoundRefresh}
	for name, tc := range senders {
		t.Run(name, func(t *testing.T) {
			api, peer, conn, sel := newSendRefreshBoundFixture(t)
			peer.negotiated.Load().EnhancedRouteRefresh = true
			session := peer.currentSession()
			sent := recordSentEvents(api.r, peer, session, conn)
			registry := metrics.NewPrometheusRegistry()
			session.prefixMetrics = initReactorMetrics(registry, "test", "192.0.2.254", "65000")

			require.NoError(t, tc.send(t, api, peer, sel))

			require.Equal(t, refreshMarkerWire(tc.subtype), conn.written())
			require.Len(t, *sent, 1)
			requireSentRefresh(t, &(*sent)[0], peer, tc.subtype)
			require.Contains(t, scrapePromMetrics(t, registry), `ze_wire_bytes_sent_total{network_instance="default",peer="192.0.2.2"} 23`)
			require.False(t, peer.Stats().LastWriteTime.IsZero())
		})
	}
}

// VALIDATES: the soft clear counts each ROUTE-REFRESH it wrote in the peer's
// sent counter, one for each negotiated family, and counts none whose write
// failed.
// PREVENTS: `show bgp peer` and ze_peer_messages_sent_total reading zero after a
// soft clear that the peer received.
func TestSoftClearCountsTheRefreshesItSent(t *testing.T) {
	api, peer, conn, sel := newSendRefreshBoundFixture(t)
	peer.negotiated.Load().families[family.IPv6Unicast] = true

	_, err := api.SoftClearPeer(sel, plugin.OperatorSender())
	require.NoError(t, err)
	require.Len(t, splitWireMessages(t, conn.written()), 2)
	require.Equal(t, uint32(2), peer.Stats().RefreshSent)

	session := peer.currentSession()
	refusing := &refusingConn{}
	session.mu.Lock()
	session.conn = refusing
	session.bufWriter.Reset(refusing)
	session.mu.Unlock()
	_, err = api.SoftClearPeer(sel, plugin.OperatorSender())
	require.ErrorIs(t, err, errRefusingConn)
	require.Equal(t, uint32(2), peer.Stats().RefreshSent)
}

// VALIDATES: a BoRR and an EoRR bound to their destination session each publish
// one sent event, and none when the write fails.
// PREVENTS: the bound markers, published by the message writer, being lost or
// published twice by a change to the raw writer.
func TestBoundRefreshMarkersArePublishedOnce(t *testing.T) {
	for name, subtype := range map[string]message.RouteRefreshSubtype{
		"borr": message.RouteRefreshBoRR, "eorr": message.RouteRefreshEoRR,
	} {
		t.Run(name, func(t *testing.T) {
			fixture, input := selectedRefreshFixture(t)
			peer := fixture.peer
			peer.establishedSession.Store(peer.session)
			peer.session.initialSyncEOROwed.Store(false)
			sent := recordSentEvents(fixture.api.r, peer, peer.session, fixture.conn)
			marker := &message.RouteRefresh{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast, Subtype: subtype}

			_, err := peer.session.sendBoundMarker(t.Context(), marker, input.DestinationSession, fixture.owner, peer)
			require.NoError(t, err)

			require.Len(t, *sent, 1)
			requireSentRefresh(t, &(*sent)[0], peer, subtype)

			refusing := &refusingConn{}
			peer.session.mu.Lock()
			peer.session.conn = refusing
			peer.session.bufWriter.Reset(refusing)
			peer.session.mu.Unlock()
			_, err = peer.session.sendBoundMarker(t.Context(), marker, input.DestinationSession, fixture.owner, peer)
			require.ErrorIs(t, err, errRefusingConn)
			require.Len(t, *sent, 1, "a marker whose write failed was published")
		})
	}
}

// VALIDATES: a BoRR and an EoRR that wait behind the initial sync publish
// nothing while they are queued. Each is published when the drain writes it, in
// its place on the wire, beside one event for each UPDATE.
// PREVENTS: an event for a marker that is still queued, which a subscriber
// would read before the routes the marker brackets.
func TestQueuedRefreshMarkersArePublishedWhenWritten(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiated := peer.negotiated.Load()
	negotiated.RouteRefresh = true
	negotiated.EnhancedRouteRefresh = true
	api := newSendPermissionReactor(t, peer)
	sent := recordSentEvents(api.r, peer, peer.currentSession(), conn)
	require.True(t, peer.shouldQueue(), "the sync holds the queueing gate")

	answerRefresh(t, api)
	require.Empty(t, *sent)

	peer.runInitialSyncNow()

	want := []string{"borr", "route", "eorr", "eor"}
	require.Equal(t, want, refreshWireLabels(t, conn.written()))
	require.Len(t, *sent, len(want))
	for i, event := range *sent {
		if want[i] != "borr" && want[i] != "eorr" {
			require.Equal(t, msgtype.TypeUPDATE, event.msg.Type)
			continue
		}
		require.Equal(t, msgtype.TypeROUTEREFRESH, event.msg.Type)
		require.Equal(t, want[i], format.DecodeRouteRefresh(event.msg.RawBytes).SubtypeName)
		require.Equal(t, want[:i+1], refreshWireLabels(t, event.wire), "the marker was published before its place on the wire")
	}
}

// refusingConn is a socket that takes no octet.
type refusingConn struct {
	recordingConn
}

var errRefusingConn = errors.New("the test socket refuses every write")

func (*refusingConn) Write([]byte) (int, error) { return 0, errRefusingConn }

var _ net.Conn = (*refusingConn)(nil)

// VALIDATES: a ROUTE-REFRESH whose write failed answers the error and publishes
// nothing, for each sender.
// PREVENTS: a subscriber told of a message the peer never received.
func TestRouteRefreshWhoseWriteFailedIsNotPublished(t *testing.T) {
	senders := unboundRefreshSenders()
	senders["bound refresh"] = refreshSender{message.RouteRefreshNormal, sendBoundRefresh}
	for name, tc := range senders {
		t.Run(name, func(t *testing.T) {
			api, peer, recorded, sel := newSendRefreshBoundFixture(t)
			peer.negotiated.Load().EnhancedRouteRefresh = true
			session := peer.currentSession()
			sent := recordSentEvents(api.r, peer, session, recorded)
			conn := &refusingConn{}
			session.mu.Lock()
			session.conn = conn
			session.bufWriter.Reset(conn)
			session.mu.Unlock()

			require.ErrorIs(t, tc.send(t, api, peer, sel), errRefusingConn)

			require.Empty(t, *sent)
			require.True(t, peer.Stats().LastWriteTime.IsZero())
		})
	}
}

// VALIDATES: a raw UPDATE publishes one sent event in both forms of the raw
// command, and a raw OPEN, KEEPALIVE or NOTIFICATION publishes none.
// PREVENTS: the UPDATE writer's own event being doubled by the raw writer's, and
// an OPEN the raw command injected replacing the session's own OPEN in
// Graceful Restart and BMP.
func TestRawWriterPublishesNoOtherMessage(t *testing.T) {
	eor := eorWire(family.IPv4Unicast)
	for name, tc := range map[string]struct {
		kind    uint8
		payload []byte
		events  int
	}{
		"update packet":    {0, eor, 1},
		"update body":      {uint8(msgtype.TypeUPDATE), eor[message.HeaderLen:], 1},
		"keepalive packet": {0, message.PackTo(message.NewKeepalive(), nil), 0},
		"keepalive body":   {uint8(msgtype.TypeKEEPALIVE), nil, 0},
		"open packet": {0, message.PackTo(&message.Open{Version: 4, MyAS: 65000, HoldTime: 90,
			BGPIdentifier: 1}, nil), 0},
		"notification packet": {0, message.PackTo(&message.Notification{ErrorCode: message.NotifyCease}, nil), 0},
	} {
		t.Run(name, func(t *testing.T) {
			api, peer, conn, _ := newSendRefreshBoundFixture(t)
			sent := recordSentEvents(api.r, peer, peer.currentSession(), conn)

			require.NoError(t, api.SendRawMessage(peer.settings.Address, tc.kind, tc.payload, plugin.OperatorSender()))

			require.NotEmpty(t, conn.written())
			require.Len(t, *sent, tc.events)
			for _, event := range *sent {
				require.Equal(t, msgtype.TypeUPDATE, event.msg.Type)
			}
		})
	}
}

// VALIDATES: a ROUTE-REFRESH, sent or received, leaves bgp:update-notification
// silent, where a sent UPDATE emits it once. It holds when a receiver takes the
// sent message and when no process subscribes to it (skipSentDelivery).
// PREVENTS: a subscriber that counts UPDATEs counting every refresh.
func TestSentRefreshIsNoUpdateNotification(t *testing.T) {
	for name, subscribed := range map[string]bool{"receiver": true, "no subscriber": false} {
		t.Run(name, func(t *testing.T) {
			api, peer, conn, sel := newSendRefreshBoundFixture(t)
			session := peer.currentSession()
			recordSentEvents(api.r, peer, session, conn)
			if !subscribed {
				server := newHotpathTestServer(t)
				dispatcher := bgpserver.NewEventDispatcher(server)
				api.r.api = server
				api.r.eventDispatcher = dispatcher
				api.r.setMessageReceiver(dispatcher)
				require.True(t, api.r.skipSentDelivery(dispatcher, msgtype.TypeROUTEREFRESH, false, "", "192.0.2.2", ""))
			}
			bus := &stubPlainEventBus{}
			api.r.eventBus = bus

			require.NoError(t, sendUnboundRefresh(api, sel, message.RouteRefreshNormal))
			require.NoError(t, sendBoundRefresh(t, api, peer, sel))
			body := refreshMarkerWire(message.RouteRefreshNormal)[message.HeaderLen:]
			session.onMessageReceived(session, peer.settings.Address, msgtype.TypeROUTEREFRESH, body, nil, 0,
				rpc.DirectionReceived, BufHandle{ID: noPoolBufID, Buf: body}, nil, "", 0)
			require.Zero(t, bus.emitted)

			require.NoError(t, api.SendRawMessage(peer.settings.Address, 0, eorWire(family.IPv4Unicast), plugin.OperatorSender()))
			require.Equal(t, 1, bus.emitted)
		})
	}
}

// VALIDATES: skipSentDelivery checks PeerScopedProcsInInstance for the peer's
// own network instance rather than defaulting to "".
// PREVENTS: Sent UPDATEs for named-VRF peers being dropped before reaching
// bgp-rib when the peer IP does not exist in the default instance.
func TestSkipSentDeliveryNamedInstance(t *testing.T) {
	srv := newHotpathTestServer(t)
	setupDeliveryGraphTestServer(t, srv, "bgp-rib")
	dispatcher := bgpserver.NewEventDispatcher(srv)
	r := newTestReactor(t)
	r.api = srv
	r.eventDispatcher = dispatcher
	r.setMessageReceiver(dispatcher)

	redPeerPath := "/network/instance/red/" + bgpevents.Namespace + "/peer/red-peer"
	peers := []busgraph.DeliveryPeer{{
		Addr: "198.51.100.2",
		Name: "red-peer",
		Path: redPeerPath,
		Bus: plugin.BusBlock{
			Send: plugin.BusDirectionBlock{
				TargetsPresent: true,
				Targets:        []string{plugin.EndpointPath("bgp-rib")},
			},
		},
	}}
	endpoints := []busgraph.BusParticipantInput{{
		Path:         plugin.EndpointPath("bgp-rib"),
		EndpointName: "bgp-rib",
		Receives: []rpc.MessageReceiveDecl{
			{
				Message: bgpevents.Namespace + ":" + bgpevents.EventUpdate,
				Tags:    []rpc.MessageTagDecl{{Name: events.TagDirection, Values: []string{events.DirectionSent}}},
			},
		},
	}}
	require.NoError(t, srv.UpdateDeliveryGraphWithEndpoints(bgpevents.Namespace, peers, endpoints))

	ribProc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	nsID := events.LookupNamespaceID(bgpevents.Namespace)
	etID := events.LookupEventTypeID(bgpevents.EventUpdate)
	srv.Subscriptions().Add(ribProc, &pluginserver.Subscription{
		Namespace: nsID,
		EventType: etID,
		Direction: events.DirSent,
		Runtime:   true,
	})

	require.False(t, r.skipSentDelivery(dispatcher, msgtype.TypeUPDATE, false, "red", "198.51.100.2", "red-peer"))
	require.True(t, r.skipSentDelivery(dispatcher, msgtype.TypeUPDATE, false, "", "198.51.100.2", "red-peer"))
}
