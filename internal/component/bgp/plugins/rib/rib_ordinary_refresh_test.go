// Design: docs/architecture/plugin/rib-storage-design.md -- selected refresh settlement.
package rib

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ordinaryRefresh enters the real RIB router with already authenticated engine
// facts. The producer-capture tests separately prove where those facts originate.
func ordinaryRefresh(t *testing.T, r *RIBManager, native bool, peer netip.Addr, owner, session uint64, eligible bool, fam family.Family) {
	t.Helper()
	if native {
		message := &bgptypes.RawMessage{RawBytes: []byte{byte(fam.AFI >> 8), byte(fam.AFI), 0, byte(fam.SAFI)}}
		r.dispatchStructured(&rpc.StructuredEvent{EventType: rpc.EventKindRefresh, PeerAddress: peer.String(),
			PeerOwner: owner, DestinationSession: session, SelectedDestination: eligible, RawMessage: message})
		return
	}
	payload, err := json.Marshal(Event{Type: "refresh", Peer: json.RawMessage(fmt.Sprintf(`{"remote":{"address":%q}}`, peer.String())),
		PeerOwner: owner, DestinationSession: session, SelectedDestination: eligible, AFI: fam.AFI, SAFI: fam.SAFI})
	require.NoError(t, err)
	r.dispatchText(string(payload))
}

// TestOrdinaryRefreshReplaysCurrentSelection checks both public event rails:
// an unchanged current winner is sent again before EoRR, without SENT history.
// This fixture proves SDK receipts and marker ordering, not a BGP socket write.
func TestOrdinaryRefreshReplaysCurrentSelection(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("native=%t", native), func(t *testing.T) {
			ctx := selectedDispatchContext(t)
			peers := [2]netip.Addr{netip.MustParseAddr("192.0.2.196"), netip.MustParseAddr("192.0.2.197")}
			written := make(chan rpc.SelectRoutesInput, 8)
			order := make(chan string, 8)
			send := func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				written <- input
				order <- "selected final receipt"
				return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
			}
			marker := func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
				if input.PeerOwner != 196 || input.DestinationSession != 196 ||
					input.Destination != peers[0].String() || input.Family != "ipv4/unicast" {
					return nil, fmt.Errorf("refresh lost its original destination scope: %+v", input)
				}
				label := "begin final receipt"
				if input.Action == rpc.SelectedRefreshEnd {
					label = "end final receipt"
				}
				order <- label
				return selectedRefreshReceipt(input), nil
			}
			manager, r := startQuiesceRIB(t, ctx, native, peers, send, marker)
			route := selectedDispatchRoute(96, 0x9696)
			require.NoError(t, r.selectedDispatch.publish(&route))
			selectedRefreshState(t, r, native, peers[0], 196, 196)
			require.NoError(t, manager.DrainEventDelivery(ctx))
			initial := selectedDispatchAwait(t, ctx, written)
			require.False(t, initial.Refresh)
			selectedDispatchAwait(t, ctx, order)
			r.dispatchHook = func(command string) { order <- command }

			ordinaryRefresh(t, r, native, peers[0], 196, 196, true, route.key.family)
			require.NoError(t, manager.DrainEventDelivery(ctx))
			select {
			case refresh := <-written:
				require.True(t, refresh.Refresh)
				require.Equal(t, initial.DestinationSession, refresh.DestinationSession)
				require.Equal(t, initial.Routes[0].Revision, refresh.Routes[0].Revision)
				require.Equal(t, initial.Routes[0].SourceReceipt, refresh.Routes[0].SourceReceipt)
			default:
				t.Fatal("ordinary refresh replayed SENT history instead of the unchanged current selected route")
			}
			require.Equal(t, "begin final receipt", selectedDispatchAwait(t, ctx, order))
			require.Equal(t, "selected final receipt", selectedDispatchAwait(t, ctx, order))
			require.Equal(t, "end final receipt", selectedDispatchAwait(t, ctx, order))
		})
	}
}

// VALIDATES: both SDK transports carry an unchanged ordinary origin receipt
// through election, replay without enhanced markers, and eventual withdrawal.
func TestSelectedOriginUnchangedSettlesAndReplays(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("native=%t", native), func(t *testing.T) {
			ctx := selectedDispatchContext(t)
			peers := [2]netip.Addr{netip.MustParseAddr("192.0.2.196"), netip.MustParseAddr("192.0.2.197")}
			batches := make(chan rpc.SelectRoutesInput, 8)
			markers := make(chan rpc.SelectedRefreshAction, 2)
			send := func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				batches <- input
				outcome := rpc.SelectedWritten
				if !input.Refresh && input.Routes[0].OriginReceipt == 902 {
					outcome = rpc.SelectedUnchanged
				}
				return selectedDispatchAnswer(input, outcome), nil
			}
			marker := func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
				markers <- input.Action
				answer := selectedRefreshReceipt(input)
				answer.Outcome = rpc.SelectedRefreshNotNegotiated
				return answer, nil
			}
			manager, r := startQuiesceRIB(t, ctx, native, peers, send, marker)
			selectedRefreshState(t, r, native, peers[0], 196, 296)
			require.NoError(t, manager.DrainEventDelivery(ctx))
			connection := manager.Get(keytest.Default("bgp-rib")).Conn()
			origin := originIntakeFixture(peers[0], 196, 901, 96)
			_, err := connection.SendOriginIntake(ctx, origin)
			require.NoError(t, err)
			initial := selectedDispatchAwait(t, ctx, batches)
			require.False(t, initial.Refresh)
			origin.OriginReceipt = 902
			result, err := connection.SendOriginIntake(ctx, origin)
			require.NoError(t, err)
			require.Equal(t, rpc.RouteAdmissionSelected, result.Admissions[0].Disposition)
			repeat := selectedDispatchAwait(t, ctx, batches)
			require.False(t, repeat.Refresh)
			revision := repeat.Routes[0].Revision
			require.Greater(t, revision, initial.Routes[0].Revision)

			key, err := selectedDispatchKey(origin.Route.Family, origin.Route.KeyNLRI)
			require.NoError(t, err)
			d := r.selectedDispatch
			d.mu.Lock()
			ack := d.destinations[selectedDestinationID{peer: peers[0], session: 296}].acknowledged[key]
			d.mu.Unlock()
			require.Equal(t, scopedRevision(revision), ack.revision)
			require.True(t, ack.possible)
			require.False(t, ack.uncertain)
			sameReceipt, err := connection.SendOriginIntake(ctx, origin)
			require.NoError(t, err)
			require.Zero(t, sameReceipt.Announced)
			require.Equal(t, rpc.RouteAdmissionSelected, sameReceipt.Admissions[0].Disposition)
			require.Empty(t, batches)

			ordinaryRefresh(t, r, native, peers[0], 196, 296, true, key.family)
			require.NoError(t, manager.DrainEventDelivery(ctx))
			replay := selectedDispatchAwait(t, ctx, batches)
			require.True(t, replay.Refresh)
			require.Equal(t, revision, replay.Routes[0].Revision)
			require.Equal(t, origin.OriginReceipt, replay.Routes[0].OriginReceipt)
			require.Equal(t, rpc.SelectedRefreshBegin, selectedDispatchAwait(t, ctx, markers))
			require.Equal(t, rpc.SelectedRefreshEnd, selectedDispatchAwait(t, ctx, markers))

			origin.Operation = rpc.OriginIntakeWithdraw
			_, err = connection.SendOriginIntake(ctx, origin)
			require.NoError(t, err)
			removal := selectedDispatchAwait(t, ctx, batches)
			require.False(t, removal.Refresh)
			require.Equal(t, rpc.SelectedRouteAbsent, removal.Routes[0].Kind)
			require.Equal(t, origin.Route.KeyNLRI, removal.Routes[0].KeyNLRI)
		})
	}
}
