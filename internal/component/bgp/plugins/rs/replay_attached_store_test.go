// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: replay_sources_test.go -- the wait for a store that is behind.
// Related: server_handlers.go -- replayForPeer, whose second wait is for the store's whole stream.
package rs

import (
	"context"
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a client's whole peer-up replay completes when an internal receive
// store was attached after the source's only UPDATE and the source stays quiet.
// The store is told where its feed starts and is sent nothing else. Both
// registered plugins run, with typed events.
// PREVENTS: a replay that waits for the store's position over the whole stream,
// which no UPDATE moves, then fails: the client gets no End-of-RIB and its live
// forwards stay fenced.
func TestPeerUpReplayCompletesFromAnAttachedStore(t *testing.T) {
	const last = uint64(100)
	ctx, cancel := context.WithTimeout(t.Context(), replayCatchUpBudget+3*time.Second)
	defer cancel()
	inventory := registry.Lookup("bgp-adj-rib-in")
	require.NotNil(t, inventory)
	store := pluginengine.Start(t, pluginengine.TransportBridge, inventory.RunEngine)
	server := pluginengine.Start(t, pluginengine.TransportBridge, RunRouteServer)

	source := plugin.PeerInfo{Address: netip.MustParseAddr("192.0.2.1"), PeerOwner: 701, ConnectionID: 41}
	const clientSession = uint64(142)
	ready := make(chan struct{}, 1)
	server.SetRPCHandler(func(call context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case rpc.MethodReleaseCached:
			return struct{}{}, nil
		case rpc.MethodDispatchCommandArgs:
			var input rpc.DispatchCommandArgsInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			if input.Command != ribevents.ReplayRoutesCommand {
				return nil, pluginengine.ErrUnhandledRPC
			}
			data, err := store.Execute(call, input.Command, input.Args)
			if err != nil {
				return nil, err
			}
			return &rpc.DispatchCommandOutput{Status: rpc.StatusDone, Data: data}, nil
		case rpc.MethodDispatchCommand:
			var input rpc.DispatchCommandInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			if input.DestinationSession == clientSession {
				select {
				case ready <- struct{}{}:
				default:
				}
			}
			return rsFixtureBoundCommand(input), nil
		}
		return nil, pluginengine.ErrUnhandledRPC
	})

	// The source is up and its only UPDATE leaves no route behind.
	receipt := server.IssueSource(source.Address.String(), source.PeerOwner)
	require.NoError(t, server.DeliverStructured([]any{&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerAddress: source.Address.String(),
		PeerOwner: source.PeerOwner, ConnectionID: source.ConnectionID, SessionGeneration: 1041, DestinationSession: 141,
		RSClient: true, UpdateSendDenied: true, State: rpc.SessionStateUp, Reason: rpc.ReasonAttached}}))
	require.NoError(t, server.DeliverStructured([]any{&rpc.StructuredEvent{EventType: rpc.EventKindUpdate, PeerAddress: source.Address.String(),
		PeerOwner: source.PeerOwner, ConnectionID: source.ConnectionID, SourceReceipt: receipt,
		RawMessage: replayWaitUpdate(t, &source, receipt, last, true, 0)}}))
	require.NoError(t, store.DeliverStructured([]any{&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerAddress: source.Address.String(),
		PeerOwner: source.PeerOwner, ConnectionID: source.ConnectionID, State: rpc.SessionStateUp, Reason: rpc.ReasonAttached, AttachedAfter: last}}))

	require.NoError(t, server.DeliverStructured([]any{&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerAddress: "192.0.2.2",
		PeerOwner: 702, ConnectionID: 42, SessionGeneration: 1042, DestinationSession: clientSession, InitialReplay: clientSession,
		RSClient: true, State: rpc.SessionStateUp}}))
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("the replay never completed: the client has no End-of-RIB and its live forwards stay fenced")
	}
}
