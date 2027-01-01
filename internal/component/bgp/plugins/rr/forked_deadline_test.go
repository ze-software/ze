// Design: docs/architecture/plugin/rib-storage-design.md -- what a source can owe, and what ends it
// Related: output_obligation.go -- noteSourceOutputFailure, whose debt is under test
// Related: actor.go -- relayToPeer
package rr

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// forkedEngine is the engine's side of the socket of a bgp-rr in another process. It holds
// the first relay until its caller cancels it, and answers every other request at once.
type forkedEngine struct {
	mux *rpc.MuxConn
	// receipt says that the canceled relay is answered before its cancellation is
	// acknowledged, which is what the engine does.
	receipt bool
	// held is closed when the first relay arrived.
	held    chan struct{}
	relayed int
}

// serve runs until the socket closes.
func (engine *forkedEngine) serve(ctx context.Context) error {
	var held uint64
	var deadline int64
	for request := range engine.mux.Requests() {
		var answer any = json.RawMessage(`{}`)
		switch request.Method {
		case rpc.MethodSourceLease:
			lease, _, err := rrFixtureLeaseRPC(request.Method, request.Params)
			if err != nil {
				return err
			}
			answer = lease
		case rpc.MethodRelayStoredRoute:
			var input rpc.RelayStoredRouteInput
			if err := json.Unmarshal(request.Params, &input); err != nil {
				return err
			}
			engine.relayed++
			if engine.relayed == 1 {
				held, deadline = request.ID, input.DeadlineMS
				close(engine.held)
				continue
			}
			answer = rpc.CompletedCachedWrite(input.DeadlineMS, nil)
		case rpc.MethodCancelRequest:
			if engine.receipt {
				if err := engine.mux.SendResult(ctx, held, rpc.CompletedCachedWrite(deadline, context.Canceled)); err != nil {
					return err
				}
			}
			answer = rpc.CancelRequestOutput{RequestID: held, Outcome: rpc.CancelRequestSettled}
		}
		if err := engine.mux.SendResult(ctx, request.ID, answer); err != nil {
			return err
		}
	}
	return nil
}

// VALIDATES: a bgp-rr in another process that gives up on a slow relay owes nothing once
// the engine answered that the writers of the relay ended. Its source is still up, a
// settlement succeeds, and the next change is relayed. Without that answer the write is
// still owed, and the settlement is refused.
// PREVENTS: one slow relay that stops the purge of stale routes, the withdrawal of routes
// that RPKI rejected and every repeat of a replay, for each client, until the source of
// the relay ends its session.
func TestForkedReflectorOwesNothingAfterASlowRelay(t *testing.T) {
	for _, test := range []struct {
		name    string
		receipt bool
	}{
		{name: "the writers ended", receipt: true},
		{name: "no word of the writers"},
	} {
		t.Run(test.name, func(t *testing.T) {
			pluginEnd, engineEnd := net.Pipe()
			engine := &forkedEngine{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)), receipt: test.receipt, held: make(chan struct{})}
			served := make(chan error, 1)
			go func() { served <- engine.serve(t.Context()) }()
			plugin := sdk.NewWithConn("rr-forked-deadline", pluginEnd)
			closed := false
			closeSocket := func() {
				if closed {
					return
				}
				closed = true
				require.NoError(t, plugin.Close())
				require.NoError(t, engine.mux.Close())
				require.NoError(t, <-served)
			}
			defer closeSocket()

			source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
			client := rrOriginalFixture(t, "192.0.2.2", 702, 42)
			rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
			rrFixtureStart(t, rr, source, 70, 7, 141)
			rrFixtureStart(t, rr, client, 0, 7, 142)
			target := peerTarget{identity: client, session: 142, generation: rr.peers[client].ReplayGen}
			change := rpc.StoredRoute{SourcePeer: source.address.String(), SourceOwner: source.owner, SourceConnectionID: source.connection,
				SourceReceipt: 70, SourcePolicyEpoch: 5, MsgID: 80, Family: "ipv4/unicast", NLRI: []byte{0x18, 0x0a, 0x00, 0x00},
				NLRIFraming: rpc.NLRIFramingPrefixOnly, ValidationChange: true}
			rrFixtureInventory(t, rr, source, change)

			work, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			slow, giveUp := context.WithCancel(work)
			defer giveUp()
			failed := make(chan error, 1)
			go func() {
				_, err := rr.relayToPeer(slow, target, client.address.String(), []rpc.StoredRoute{change})
				failed <- err
			}()
			select {
			case <-engine.held:
			case <-work.Done():
				t.Fatal("the relay did not reach the engine")
			}
			giveUp()
			require.ErrorIs(t, <-failed, context.Canceled, "the change is still owed to the client")
			require.True(t, rr.peers[source].Up)

			if !test.receipt {
				require.ErrorContains(t, rr.unsettledWork(), "stored relay remains owed")
				require.ErrorContains(t, rr.settleEvents(work), "stored relay remains owed")
				return
			}
			require.NoError(t, rr.unsettledWork())
			require.NoError(t, rr.settleEvents(work))
			written, err := rr.relayToPeer(work, target, client.address.String(), []rpc.StoredRoute{change})
			require.NoError(t, err)
			require.True(t, written)
			closeSocket()
			require.Equal(t, 2, engine.relayed)
		})
	}
}
