// Design: docs/architecture/plugin/rib-storage-design.md -- the aggregate in the election of admitted scoped origins
// Related: rib_origins.go -- scopeOffersAggregateLocked, electOriginLocked, originIntake
// Related: aggregate.go -- originIsOwnAggregate
//
// VALIDATES: a peer is sent the aggregate for exactly its prefix whatever `rib
// distance static` says, and the learned route again when the aggregate goes or
// cannot be sent.
// PREVENTS: a peer told of a learned route that this router discards for.

package rib

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// startNamedRIB starts the real RIB under a configured instance name, which the
// engine acknowledges at Stage 1, and answers every selected write with send.
// One reader serves the engine side and is joined at cleanup.
func startNamedRIB(t *testing.T, ctx context.Context, name string, send func(rpc.SelectRoutesInput) *rpc.SelectRoutesOutput) (*ipc.PluginConn, *RIBManager) {
	t.Helper()
	pluginEnd, engineEnd := net.Pipe()
	connection := ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)))
	runtimeCtx, stopRuntime := context.WithCancel(ctx)
	pluginDone := make(chan int, 1)
	go func() { pluginDone <- runRIBPlugin(pluginEnd) }()
	var reader sync.WaitGroup
	t.Cleanup(func() {
		stopRuntime()
		require.NoError(t, connection.Close())
		require.NoError(t, pluginEnd.Close())
		reader.Wait()
		select {
		case <-pluginDone:
		case <-ctx.Done():
			t.Error("the real RIB did not join after its callback connection closed")
		}
	})

	request, err := connection.ReadRequest(ctx)
	require.NoError(t, err)
	require.Equal(t, rpc.MethodDeclareRegistration, request.Method)
	require.NoError(t, connection.SendResult(ctx, request.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion, PluginName: name}))
	require.NoError(t, connection.SendConfigure(ctx, nil, nil, nil, nil))
	request, err = connection.ReadRequest(ctx)
	require.NoError(t, err)
	require.Equal(t, "ze-plugin-engine:declare-capabilities", request.Method)
	require.NoError(t, connection.SendOK(ctx, request.ID))
	require.NoError(t, connection.SendShareRegistry(ctx, nil))
	request, err = connection.ReadRequest(ctx)
	require.NoError(t, err)
	require.Equal(t, "ze-plugin-engine:ready", request.Method)
	require.NoError(t, connection.SendOK(ctx, request.ID))
	require.NoError(t, connection.SendRuntimeReadyServing(ctx, func(request *rpc.Request) (<-chan error, error) {
		return nil, quiesceRIBAnswerRequest(ctx, connection, request)
	}))

	reader.Go(func() {
		for {
			request, err := connection.ReadRequest(runtimeCtx)
			if err != nil {
				return // Cleanup closed the connection.
			}
			if request.Method == rpc.MethodSelectRoutes {
				var input rpc.SelectRoutesInput
				if err = json.Unmarshal(request.Params, &input); err == nil {
					err = connection.SendResult(runtimeCtx, request.ID, send(input))
				}
			} else {
				err = quiesceRIBAnswerRequest(runtimeCtx, connection, request)
			}
			if err != nil {
				if runtimeCtx.Err() == nil {
					t.Errorf("engine side of the RIB: %v", err)
				}
				return
			}
		}
	})
	r := activeManager.Load()
	require.NotNil(t, r)
	return connection, r
}

// preferLearnedRoutes makes every learned BGP route beat an origin of this
// router by configured distance.
func preferLearnedRoutes(t *testing.T, ctx context.Context, d *selectedDispatch) {
	t.Helper()
	table := originDefaultDistances()
	table["static"] = 250
	require.NoError(t, d.installOriginPreferences(ctx, table))
}

// The RIB runs under a configured name that is not its implementation name, as
// an operator can configure it.
// Fails when electOriginLocked starts from the learned route although the
// aggregate is offered, when runRIBPlugin does not set ownAggregate, and when
// originIsOwnAggregate accepts another process or a prefix with no aggregate.
func TestAggregateIsSentOverTheLearnedRouteAtAnyStaticDistance(t *testing.T) {
	const instance = "rib-west"
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.241")
	writes := make(chan rpc.SelectRoutesInput, 8)
	engine, r := startNamedRIB(t, ctx, instance, func(in rpc.SelectRoutesInput) *rpc.SelectRoutesOutput {
		writes <- in
		return selectedDispatchAnswer(in, rpc.SelectedWritten)
	})
	require.Equal(t, instance, r.plugin.InstanceName())
	preferLearnedRoutes(t, ctx, r.selectedDispatch)
	learned := selectedDispatchRoute(241, 841)
	require.NoError(t, r.selectedDispatch.publish(&learned))
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerAddress: peer.String(), PeerOwner: 351, DestinationSession: 451,
		SelectedDestination: true, State: rpc.SessionStateUp, Reason: rpc.ReasonAttached})
	require.Equal(t, uint64(841), selectedDispatchAwait(t, ctx, writes).Routes[0].SourceReceipt)
	require.NoError(t, r.selectedDispatch.barrier(ctx))

	loses := func(input rpc.OriginIntakeInput, why string) {
		t.Helper()
		output, err := engine.SendOriginIntake(ctx, input)
		require.NoError(t, err)
		require.Equal(t, rpc.RouteAdmissionSuppressedSelection, output.Admissions[0].Disposition, why)
		require.Empty(t, writes, why)
	}
	own := originIntakeFixture(peer, 351, 901, 241)
	own.Producer.Name = instance
	loses(own, "no aggregate is active for the prefix, so distance decides")

	r.aggregateMu.Lock()
	r.activeAggregates = map[netip.Prefix]*synthesizedAggregate{
		learned.key.prefix: {Prefix: learned.key.prefix, Family: learned.key.family},
	}
	r.aggregateMu.Unlock()
	loses(originIntakeFixture(peer, 351, 902, 241), "another process does not make the aggregate")

	own.OriginReceipt = 903
	output, err := engine.SendOriginIntake(ctx, own)
	require.NoError(t, err)
	require.Equal(t, rpc.RouteAdmissionSelected, output.Admissions[0].Disposition)
	require.Equal(t, uint32(1), output.Announced)
	require.Equal(t, uint64(903), selectedDispatchAwait(t, ctx, writes).Routes[0].OriginReceipt)

	own.Operation = rpc.OriginIntakeWithdraw
	output, err = engine.SendOriginIntake(ctx, own)
	require.NoError(t, err)
	require.Equal(t, uint32(1), output.Withdrawn)
	route := selectedDispatchAwait(t, ctx, writes).Routes[0]
	require.Equal(t, rpc.SelectedRouteReceived, route.Kind, "the learned route returns when the aggregate goes")
	require.Equal(t, uint64(841), route.SourceReceipt)
}

// The writer refuses the aggregate while another origin of the prefix waits
// behind the learned route.
// Fails when scopeOffersAggregateLocked ignores the refusal: the learned route
// stays out of the election, and the peer is sent the other origin.
func TestRefusedAggregateLeavesTheLearnedRouteInTheElection(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.242")
	writes := make(chan rpc.SelectRoutesInput, 8)
	d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		writes <- in
		output := selectedDispatchAnswer(in, rpc.SelectedWritten)
		for i := range in.Routes {
			if in.Routes[i].OriginReceipt == 912 {
				output.Results[i].Outcome, output.Results[i].Refusal = rpc.SelectedRefused, rpc.SelectedRefusalSize
			}
		}
		return output, nil
	}, nil, nil)
	require.NoError(t, err)
	d.ownAggregate = func(producer rpc.OriginProducer, _ advertiseKey) bool { return producer.Name == pluginName }
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	preferLearnedRoutes(t, ctx, d)
	learned := selectedDispatchRoute(242, 842)
	require.NoError(t, d.publish(&learned))
	require.NoError(t, d.destinationOwnerUp(peer, 352, 452))
	require.Equal(t, uint64(842), selectedDispatchAwait(t, ctx, writes).Routes[0].SourceReceipt)
	other := originIntakeFixture(peer, 352, 911, 242)
	other.Source.Distance, other.Source.HasDistance = 251, true // Behind the aggregate, which has the static distance.
	_, err = d.originIntake(ctx, other)
	require.NoError(t, err)
	require.Empty(t, writes, "the other origin loses to the learned route")

	aggregate := originIntakeFixture(peer, 352, 912, 242)
	aggregate.Producer.Name = pluginName
	_, err = d.originIntake(ctx, aggregate)
	require.ErrorContains(t, err, "any earlier version of it was withdrawn")
	require.Equal(t, uint64(912), selectedDispatchAwait(t, ctx, writes).Routes[0].OriginReceipt)
	route := selectedDispatchAwait(t, ctx, writes).Routes[0]
	require.Equal(t, rpc.SelectedRouteReceived, route.Kind, "the peer was sent the other origin")
	require.Equal(t, uint64(842), route.SourceReceipt)
	require.NoError(t, d.barrier(ctx))
	require.Empty(t, writes)
}
