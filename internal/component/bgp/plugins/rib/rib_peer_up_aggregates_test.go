// Design: docs/architecture/plugin/rib-storage-design.md -- the aggregates of a session go before its report.
// Related: rib_source_shutdown.go -- runPeerUpReplay
// Related: rib_selected_first.go -- aggregatesSettled, queueAggregateAheadLocked
package rib

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	aggregateSessionOwner uint64 = 1201
	aggregateSessionAS    uint32 = 65050
	sessionReadyText             = "plugin session ready"
)

var aggregateSessionPeer = netip.MustParseAddr("192.0.2.121")

// aggregateSessionRIB is a RIB with the active aggregate aggTestPrefix, whose peer-up
// replay runs in its own goroutine and reaches engine through the real SDK calls.
// engine answers update-route and dispatch-command.
func aggregateSessionRIB(t *testing.T, ctx context.Context, engine func(work context.Context, method string, params json.RawMessage) (any, error)) *RIBManager {
	t.Helper()
	r, _, _, _ := newAggregatePeerTestRIB(t)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	require.Contains(t, r.activeAggregates, aggTestPrefix)

	pluginEnd, engineEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(work context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		answer, err := engine(work, method, params)
		if err != nil {
			return nil, err
		}
		return json.Marshal(answer)
	})
	bridge.SetReady()
	p := sdk.NewWithConn(pluginName, rpc.NewBridgedConn(pluginEnd, bridge))
	r.plugin = p
	r.updateHook, r.updateRefuseHook, r.dispatchHook = nil, nil, nil
	runtime, stop := context.WithCancel(ctx)
	r.peerMu.Lock()
	r.backgroundCtx = runtime
	r.peerMu.Unlock()
	t.Cleanup(func() {
		stop()
		r.backgroundWG.Wait()
		require.NoError(t, p.Close())
		require.NoError(t, engineEnd.Close())
	})
	return r
}

func aggregateSessionState(r *RIBManager, session uint64, state rpc.SessionState, ordinary bool) {
	r.handleStructuredState(&rpc.StructuredEvent{EventType: rpc.EventKindState, State: state,
		PeerAddress: aggregateSessionPeer.String(), PeerOwner: aggregateSessionOwner, SelectedDestination: ordinary,
		ConnectionID: session, DestinationSession: session, InitialReplay: session,
		PeerAS: rpc.RemoteASOf(aggregateSessionAS), LocalAS: aggTestLocalAS})
}

// admitAggregate gives the aggregate command of input to the origin intake of d, as
// the engine does, and answers what the intake answered.
func admitAggregate(work context.Context, d *selectedDispatch, receipt uint64) (*rpc.UpdateRouteOutput, error) {
	aggregate := originIntakeFixture(aggregateSessionPeer, aggregateSessionOwner, receipt, 0)
	aggregate.Producer.Name = pluginName
	aggregate.Route.KeyNLRI = []byte{8, 10}
	return d.originIntake(work, aggregate)
}

// TestReadyFollowsAggregates brings a session up while an aggregate is active.
//
// VALIDATES: child 2 AC-7 (a), (b), invariant 7. With a selected-output worker, the
// command of the aggregate comes back as an admitted origin that waits for that same
// worker: the worker writes a later route and the aggregate while it holds its report.
// The aggregate counts as part of the initial update. Without a worker, the report
// follows the replayed routes and the aggregate. An aggregate that the engine refuses
// does not keep back the report.
// PREVENTS: an End-of-RIB that tells a neighbor to drop the aggregate it kept, and a
// worker that waits for itself.
func TestReadyFollowsAggregates(t *testing.T) {
	for _, refused := range []bool{false, true} {
		name := "selected output"
		if refused {
			name = "selected output, refused aggregate"
		}
		t.Run(name, func(t *testing.T) {
			ctx := selectedDispatchContext(t)
			first, later := selectedDispatchRoute(1, 0x3010), selectedDispatchRoute(2, 0x3020)
			order := make(chan string, 16)
			firstWritten, laterWritten := make(chan struct{}), make(chan struct{})
			var d *selectedDispatch
			r := aggregateSessionRIB(t, ctx, func(work context.Context, method string, _ json.RawMessage) (any, error) {
				if method != rpc.MethodUpdateRoute {
					return quiesceRIBEngineAnswer(method)
				}
				// The worker answered every first key and has only a later one to
				// write. It MUST go on with it and MUST NOT report yet.
				select {
				case <-firstWritten:
				case <-work.Done():
					return nil, work.Err()
				}
				if err := d.publish(&later); err != nil {
					return nil, err
				}
				select {
				case <-laterWritten:
				case <-work.Done():
					return nil, work.Err()
				}
				if refused {
					order <- "aggregate refused"
					return nil, errors.New("the engine refused the aggregate")
				}
				return admitAggregate(work, d, 3001)
			})
			d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				for i := range input.Routes {
					route := &input.Routes[i]
					switch {
					case route.Kind == rpc.SelectedRouteOrigin:
						if !route.Route.InitialUpdate {
							return nil, errors.New("the aggregate is not marked as part of the initial update")
						}
						order <- "aggregate"
					case route.SourceReceipt == first.route.SourceReceipt:
						order <- "first"
						close(firstWritten)
					case route.SourceReceipt == later.route.SourceReceipt:
						order <- "later"
						close(laterWritten)
					}
				}
				return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
			}, func(context.Context, string, uint64) error {
				order <- "ready"
				return nil
			}, nil)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
			d.ownAggregate = func(producer rpc.OriginProducer, _ advertiseKey) bool { return producer.Name == pluginName }
			r.selectedDispatch = d
			require.NoError(t, d.publish(&first))

			aggregateSessionState(r, 31, rpc.SessionStateUp, true)
			aggregate := "aggregate"
			if refused {
				aggregate = "aggregate refused"
			}
			for _, want := range []string{"first", "later", aggregate, "ready"} {
				require.Equal(t, want, selectedDispatchAwait(t, ctx, order))
			}
		})
	}

	t.Run("replayed Adj-RIB-Out", func(t *testing.T) {
		ctx := selectedDispatchContext(t)
		order := make(chan string, 16)
		r := aggregateSessionRIB(t, ctx, func(_ context.Context, method string, params json.RawMessage) (any, error) {
			if method != rpc.MethodUpdateRoute {
				if strings.Contains(string(params), sessionReadyText) {
					order <- "ready"
				}
				return quiesceRIBEngineAnswer(method)
			}
			var input rpc.UpdateRouteInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			switch {
			case strings.Contains(input.Command, aggTestPrefix.String()):
				order <- "aggregate"
			case strings.Contains(input.Command, "10.9.0.0/24"):
				order <- "replayed"
			}
			return &rpc.UpdateRouteOutput{Announced: 1}, nil
		})
		origin := attribute.OriginIGP
		r.launchPeerUpReplay(&peerUpReplay{owner: aggObserverOwner, peer: aggObserverAddr, address: aggObserverAddr.String(),
			session: 32, cameUp: true, initialReplay: 32, aggregates: true, groups: []replayGroup{{
				Route:    &Route{Origin: &origin, NextHop: "10.0.0.1", ASPath: []uint32{65001}, Family: ipv4Unicast},
				Prefixes: []string{"10.9.0.0/24"}, Family: ipv4Unicast, LocalOrigin: true}}})
		for _, want := range []string{"replayed", "aggregate", "ready"} {
			require.Equal(t, want, selectedDispatchAwait(t, ctx, order))
		}
	})
}

// TestAggregatesEndWithTheirSession ends a session while the engine still holds the
// command of its aggregate, then brings up the next one.
//
// VALIDATES: child 2 AC-7 (c): the end of the session cancels the command, and does not
// leave it to its limit of 10 seconds. The ended session is not reported, and leaves no
// retry behind. The next session is sent the aggregate and is reported.
// PREVENTS: a command of an ended session that runs beside the next one.
func TestAggregatesEndWithTheirSession(t *testing.T) {
	// Longer than the limit of a command, which is what ends it without the fix.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
	t.Cleanup(cancel)
	order := make(chan string, 16)
	ended := make(chan error, 1)
	commands := 0 // one replay goroutine at a time: the test joins the first
	r := aggregateSessionRIB(t, ctx, func(work context.Context, method string, params json.RawMessage) (any, error) {
		if method != rpc.MethodUpdateRoute {
			if strings.Contains(string(params), sessionReadyText) {
				order <- "ready"
			}
			return quiesceRIBEngineAnswer(method)
		}
		commands++
		order <- "aggregate"
		if commands == 1 {
			<-work.Done()
			ended <- work.Err()
			return nil, work.Err()
		}
		return &rpc.UpdateRouteOutput{Announced: 1}, nil
	})
	aggregateSessionState(r, 41, rpc.SessionStateUp, false)
	require.Equal(t, "aggregate", selectedDispatchAwait(t, ctx, order))
	aggregateSessionState(r, 41, rpc.SessionStateDown, false)
	require.ErrorIs(t, selectedDispatchAwait(t, ctx, ended), context.Canceled)
	r.backgroundWG.Wait()
	require.Empty(t, order, "an ended session was reported")
	r.aggregateMu.Lock()
	delivery := r.aggregateHolders[aggTestPrefix][aggregateSessionOwner]
	r.aggregateMu.Unlock()
	require.Equal(t, aggregateDeliverySent, delivery.state, "the ended session left a retry for the next one")

	aggregateSessionState(r, 42, rpc.SessionStateUp, false)
	require.Equal(t, "aggregate", selectedDispatchAwait(t, ctx, order))
	require.Equal(t, "ready", selectedDispatchAwait(t, ctx, order))
}
