// Design: docs/architecture/plugin/rib-storage-design.md -- live changes beside a replay.
// Related: forward_queue.go -- rrForwardDispatcher, whose lanes keep the event goroutine free
// Related: host.go -- handleStructuredEvents and beginStop, under test
// Related: original_fixture_test.go -- the sessions and their leases
package rr

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// rrUpdateEvent is the event of one received UPDATE of source that announces
// 10.0.<octet>.0/24.
func rrUpdateEvent(t *testing.T, source peerIdentity, receipt, msgID uint64, octet byte) *rpc.StructuredEvent {
	t.Helper()
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, nil))
	require.NoError(t, err)
	body := []byte{
		0, 0, // no withdrawn route
		0, 4, // length of the path attributes
		0x40, 0x01, 0x01, 0x00, // ORIGIN IGP
		24, 10, 0, octet,
	}
	update := wireu.NewWireUpdate(body, ctxID)
	attributes, err := update.Attrs()
	require.NoError(t, err)
	return &rpc.StructuredEvent{EventType: rpc.EventKindUpdate, PeerAddress: source.address.String(), PeerOwner: source.owner,
		ConnectionID: source.connection, SourceReceipt: receipt,
		RawMessage: &bgptypes.RawMessage{MessageID: msgID, SourceOwner: source.owner, SourceReceipt: receipt,
			RawBytes: body, AttrsWire: attributes, WireUpdate: update}}
}

// rrFixtureFence answers each departure request at once, except one toward session. As the
// engine does for a client behind its replay fence, it holds that one until fence is closed
// or the time of the request is over. answered gets every request that was not refused.
func rrFixtureFence(bridge *rpc.DirectBridge, session uint64, fence <-chan struct{}, answered func(rpc.UpdateRouteInput)) {
	bridge.SetDispatchRPC(func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if result, handled, err := rrFixtureLeaseRPC(method, params); handled {
			return result, err
		}
		if method != rpc.MethodUpdateRoute {
			return nil, errors.New("unexpected fixture engine RPC " + method)
		}
		var input rpc.UpdateRouteInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		if input.DestinationSession == session {
			select {
			case <-fence:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		answered(input)
		return json.Marshal(rpc.UpdateRouteOutput{Withdrawn: 1})
	})
}

// VALIDATES: one source leaves 70 UPDATEs whose forwards wait for the replay fence of a
// client. The handler takes each at once, and an UPDATE of another source after them is
// handled and reflected at once. A third source goes down then, and its routes are taken
// from every client without a fence at once. The handler does not wait either once the first
// replay of the client ended with no report. A settlement meanwhile ends when its own time
// does. When the fence falls, the engine has got every UPDATE once and in its order, and a
// settlement succeeds.
// PREVENTS: a reflector that reflects nothing, and neighbors whose state it does not take,
// for 30 seconds times the UPDATEs of a source that went away. Also clients that keep the
// routes of a dead neighbor for that time.
// METHOD: like the engine, the forward of an ended source and a withdrawal toward the client
// answer when the fence falls or when their time is over. The clock of the bubble moves only
// while every goroutine waits.
func TestEndedSourceHoldsUpNoOtherEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pluginEnd, engineEnd := net.Pipe()
		bridge := rpc.NewDirectBridge()
		plugin := sdk.NewWithConn("rr-ended-source", rpc.NewBridgedConn(pluginEnd, bridge))
		t.Cleanup(func() {
			require.NoError(t, plugin.Close())
			require.NoError(t, engineEnd.Close())
		})
		const ended, live = uint64(100), uint64(1000) // the first message ID of each source
		fence := make(chan struct{})
		var ofEnded, ofLive []uint64
		bridge.SetForwardCached(func(ctx context.Context, input rpc.ForwardCachedInput) (*rpc.CachedWriteOutput, error) {
			if input.IDs[0] >= live {
				ofLive = append(ofLive, input.IDs...)
				return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
			}
			select {
			case <-fence:
			case <-ctx.Done():
				return rpc.CompletedCachedWrite(input.DeadlineMS, ctx.Err()), nil
			}
			ofEnded = append(ofEnded, input.IDs...)
			return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
		})
		const fencedSession = uint64(142)
		var withdrawnAt []uint64 // the sessions that the routes of leaving were taken from
		rrFixtureFence(bridge, fencedSession, fence, func(input rpc.UpdateRouteInput) {
			withdrawnAt = append(withdrawnAt, input.DestinationSession)
		})
		bridge.SetReady()

		host := newRRHost(plugin, t.Context())
		rr := host.forInstance("")
		defer func() {
			host.stopDown()
			rr.forwardDispatch.stop()
			rr.stopDepartures()
		}()
		source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
		client := rrOriginalFixture(t, "192.0.2.2", 702, 42)
		other := rrOriginalFixture(t, "192.0.2.3", 703, 43)
		leaving := rrOriginalFixture(t, "192.0.2.4", 704, 44)
		rrFixtureStart(t, rr, source, 70, 7, 141)
		rrFixtureStart(t, rr, client, 0, 7, fencedSession)
		rrFixtureStart(t, rr, other, 73, 7, 143)
		rrFixtureStart(t, rr, leaving, 74, 7, 144)
		rrOriginalWire(t, rr, leaving, 74, 80, rrAddPathUpdate(t, nil, []byte{0x40, 1, 1, 0}, []byte{0, 0, 0, 11, 8, 10}))
		rr.peers[client].awaitingSessionReady = true // as a peer-up that owes a report leaves it

		begin := time.Now()
		var want []uint64
		receive := func(id uint64) {
			t.Helper()
			require.NoError(t, host.handleStructuredEvents([]any{rrUpdateEvent(t, source, 70, id, byte(id))}))
			want = append(want, id)
		}
		for i := range uint64(70) {
			receive(ended + i)
		}
		require.NoError(t, host.handleStructuredEvents([]any{rrUpdateEvent(t, other, 73, live, 200)}))
		synctest.Wait()
		require.Equal(t, []uint64{live}, ofLive, "the UPDATE of the other source is reflected")
		require.Zero(t, time.Since(begin), "the handler waited for the fence of the client")

		require.NoError(t, host.handleStructuredEvents([]any{&rpc.StructuredEvent{EventType: rpc.EventKindState, State: rpc.SessionStateDown,
			PeerAddress: leaving.address.String(), PeerOwner: leaving.owner, ConnectionID: leaving.connection, SessionGeneration: 7}}))
		synctest.Wait()
		require.ElementsMatch(t, []uint64{141, 143}, withdrawnAt, "the clients without a fence lose the routes of the neighbor that went down")
		require.Zero(t, time.Since(begin), "the departure waited for the fence of the client")

		rr.mu.Lock()
		rr.peers[client].awaitingSessionReady = false // The first replay ended and is not reported.
		rr.mu.Unlock()
		receive(ended + 70)
		require.NoError(t, host.handleStructuredEvents([]any{rrUpdateEvent(t, other, 73, live+1, 201)}))
		synctest.Wait()
		require.Equal(t, []uint64{live, live + 1}, ofLive)
		require.Zero(t, time.Since(begin), "the handler waited for the backlog of the ended source")

		const limit = 20 * time.Second
		settle, cancel := context.WithTimeout(t.Context(), limit)
		defer cancel()
		require.ErrorContains(t, host.settleEvents(settle), "still with the engine")
		require.Equal(t, limit, time.Since(begin), "a settlement ends with its own time")

		close(fence)
		again, stop := context.WithTimeout(t.Context(), limit)
		defer stop()
		require.NoError(t, host.settleEvents(again))
		require.Equal(t, limit, time.Since(begin), "nothing waits once the fence fell")
		require.Equal(t, want, ofEnded)
		require.ElementsMatch(t, []uint64{141, 143, fencedSession}, withdrawnAt, "each client lost the routes once")
	})
}

// VALIDATES: a source went down twice before a worker took it. Its two departures reach every
// client without a fence, with all their parts, while the client that both name first is
// behind its replay fence. That client gets all of them when the fence falls, the older
// departure first. When the fence is up and the readiness report is not owed anymore, the
// client keeps its place: the clients before it still get everything, and those after it
// wait.
// PREVENTS: clients that keep the routes of a dead neighbor because another client loads its
// first table.
func TestFencedClientHoldsBackNoOtherClient(t *testing.T) {
	const beforeSession, fencedSession, afterSession = uint64(142), uint64(143), uint64(144)
	source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
	before := rrOriginalFixture(t, "192.0.2.2", 702, 42)
	fenced := rrOriginalFixture(t, "192.0.2.3", 703, 43)
	after := rrOriginalFixture(t, "192.0.2.4", 704, 44)
	entry := func(route string, fam family.Family, generation uint64) map[withdrawalKey]withdrawalInfo {
		return map[withdrawalKey]withdrawalInfo{{owner: source.owner, connection: source.connection, route: route}: {
			Family: fam, Prefix: route, SourceOwner: source.owner, Generation: generation}}
	}
	older := entry("prefix 10.0.0.0/24", family.IPv4Unicast, 7)
	maps.Copy(older, entry("prefix 2001:db8::/32", family.IPv6Unicast, 7))
	newer := entry("prefix 10.0.1.0/24", family.IPv4Unicast, 8)
	olderCommands := []string{nlriDelCmd("ipv4/unicast", []string{"prefix 10.0.0.0/24"}), nlriDelCmd("ipv6/unicast", []string{"prefix 2001:db8::/32"})}
	newerCommand := nlriDelCmd("ipv4/unicast", []string{"prefix 10.0.1.0/24"})

	for _, test := range []struct {
		name     string
		awaiting bool
	}{
		{name: "the report is owed", awaiting: true},
		{name: "the fence outlives the report"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pluginEnd, engineEnd := net.Pipe()
				bridge := rpc.NewDirectBridge()
				plugin := sdk.NewWithConn("rr-fenced-client", rpc.NewBridgedConn(pluginEnd, bridge))
				t.Cleanup(func() {
					require.NoError(t, plugin.Close())
					require.NoError(t, engineEnd.Close())
				})
				fence := make(chan struct{})
				got := make(map[uint64][]string)
				rrFixtureFence(bridge, fencedSession, fence, func(input rpc.UpdateRouteInput) {
					got[input.DestinationSession] = append(got[input.DestinationSession], input.Command)
				})
				bridge.SetReady()
				rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState)}
				rrFixtureStart(t, rr, before, 0, 7, beforeSession)
				rrFixtureStart(t, rr, fenced, 0, 7, fencedSession)
				rrFixtureStart(t, rr, after, 0, 7, afterSession)
				rr.peers[fenced].awaitingSessionReady = test.awaiting

				// The order is that of a map in production, so it can be any.
				first := []peerTarget{{identity: before, session: beforeSession}, {identity: fenced, session: fencedSession}, {identity: after, session: afterSession}}
				if test.awaiting {
					first[0], first[1] = first[1], first[0]
				}
				work := departureWork{batches: []departureBatch{{entries: older, targets: first},
					{entries: newer, targets: []peerTarget{{identity: fenced, session: fencedSession}, {identity: after, session: afterSession}}}}}
				begin := time.Now()
				sent := make(chan error, 1)
				go func() { sent <- rr.sendPeerDown(t.Context(), source, work) }()
				synctest.Wait()
				require.ElementsMatch(t, olderCommands, got[beforeSession])
				require.Empty(t, got[fencedSession])
				if test.awaiting {
					require.Len(t, got[afterSession], 3)
				} else {
					require.Empty(t, got[afterSession])
				}
				require.Zero(t, time.Since(begin))

				close(fence)
				require.NoError(t, <-sent)
				for _, session := range []uint64{fencedSession, afterSession} {
					require.Len(t, got[session], 3)
					require.ElementsMatch(t, olderCommands, got[session][:2])
					require.Equal(t, newerCommand, got[session][2])
				}
				require.Len(t, got[beforeSession], 2)
				require.Zero(t, time.Since(begin))
			})
		})
	}
}

// VALIDATES: bgp-rr is removed while its event handler waits for a forward. The forward
// ends at once, and so does the plugin. The log names no write of unknown outcome, neither
// for that UPDATE nor for the next one of the same delivery.
// PREVENTS: a removal, and a stop of the daemon, that takes the 30 seconds of a forward to
// a slow client.
// METHOD: the running plugin in process, whose engine answers a forward only when its
// caller gives up, and then with no receipt that the writers ended. At any other time that
// leaves a write of unknown outcome.
func TestStopEndsTheForwardOfAnEvent(t *testing.T) {
	logs := captureRRDoctorLogs(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	returned := make(chan struct{})
	engine := pluginengine.Start(t, pluginengine.TransportBridge, func(conn net.Conn) int {
		defer close(returned)
		return runRouteReflectorCallbacks(conn)
	})
	forwarding := make(chan struct{}, 2)
	engine.SetRPCHandler(func(work context.Context, method string, _ json.RawMessage) (any, error) {
		switch method {
		case rpc.MethodForwardCached:
			forwarding <- struct{}{}
			<-work.Done()
			return nil, work.Err()
		case rpc.MethodReleaseCached, rpc.MethodReportIssue:
			return struct{}{}, nil
		default:
			return nil, pluginengine.ErrUnhandledRPC
		}
	})
	source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
	client := rrOriginalFixture(t, "192.0.2.2", 702, 42)
	receipt := engine.IssueSource(source.address.String(), source.owner)
	events := make([]any, 0, 4)
	for _, peer := range []peerIdentity{source, client} {
		events = append(events, &rpc.StructuredEvent{EventType: rpc.EventKindState, State: rpc.SessionStateUp, Reason: rpc.ReasonAttached,
			PeerAddress: peer.address.String(), PeerOwner: peer.owner, ConnectionID: peer.connection,
			SessionGeneration: 7, DestinationSession: peer.owner, IsIBGP: true, RouteReflectorClient: true})
	}
	events = append(events, rrUpdateEvent(t, source, receipt, 101, 1), rrUpdateEvent(t, source, receipt, 102, 2))
	delivered := make(chan struct{})
	go func() {
		defer close(delivered)
		engine.DeliverStructured(events) //nolint:errcheck // the stop refuses the second UPDATE
	}()
	select {
	case <-forwarding:
	case <-ctx.Done():
		t.Fatal("the UPDATE did not reach the engine")
	}
	require.NoError(t, engine.Bye(ctx, "removed"))
	select {
	case <-returned:
	case <-ctx.Done():
		t.Fatal("bgp-rr waits for a forward although it was removed")
	}
	<-delivered
	require.NotContains(t, logs.String(), "the outcome of a write is unknown")
}
