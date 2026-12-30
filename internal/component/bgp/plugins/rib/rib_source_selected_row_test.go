// Design: docs/architecture/plugin/rib-storage-design.md -- which writer withdraws a sent route whose source path was removed.
// Related: rib_source_auxiliary_test.go -- the same removals at a destination without a selected worker.
package rib

import (
	"context"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSourceRemovalLeavesSelectedRowToItsWorker removes a retained route that one
// destination was sent, and counts who withdraws it there.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-31 (c): the removal of a
// retained route leaves an ordinary destination to its selected worker, which
// withdraws the route once. Any other sent copy keeps its own withdrawal.
// PREVENTS: a second withdrawal that starts an election at an ordinary destination.
// MUTATION: selectedWorkerOwnsSentLocked answers false; the served cases then send
// an auxiliary withdrawal.
func TestSourceRemovalLeavesSelectedRowToItsWorker(t *testing.T) {
	const source, connection, destination, session = uint64(1230), uint64(41), uint64(2270), uint64(91)
	sourceAddress, destinationAddress := netip.MustParseAddr("192.0.2.248"), netip.MustParseAddr("192.0.2.249")
	original := []string{"owner", "1230", "connection", "41"}
	for _, operation := range []struct {
		name, command string
		args          []string
	}{
		{"purge of one connection", cmdRIBSourcePurgeStale, original},
		{"release of one connection", cmdRIBSourceReleaseRoutes, original},
		{"operator purge", "request bgp rib purge-stale", []string{sourceAddress.String()}},
	} {
		for _, tc := range []struct {
			name     string
			selected bool
			session  uint64
			writes   int
		}{
			{"served", true, session, 0},
			{"sent on a session without a worker", true, session + 1, 1},
			{"not selected", false, session, 1},
		} {
			t.Run(operation.name+"/"+tc.name, func(t *testing.T) {
				ctx := selectedDispatchContext(t)
				var mu sync.Mutex
				auxiliary, absent := 0, 0
				r, _ := sourceLeaseTestRIBWithOutput(t, true, true, func(rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					mu.Lock()
					defer mu.Unlock()
					auxiliary++
					return &rpc.UpdateRouteOutput{Withdrawn: 1}, nil
				})
				sourceLeaseReceive(t, r, sourceAddress, source, 8230, false, false)
				r.peerUp[source] = true
				grSourceCommandRun(t, r, "retain-routes", source, connection, "on-down", "families", "ipv4/unicast")
				grSourceCommandRun(t, r, "mark-stale", source, connection, "restart-time", "120")
				routes, err := r.advertiseSnapshot()
				require.NoError(t, err)
				require.Len(t, routes, 1)
				dispatcher, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
					mu.Lock()
					defer mu.Unlock()
					for i := range input.Routes {
						if input.Routes[i].Kind == rpc.SelectedRouteAbsent {
							absent++
						}
					}
					return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
				}, nil, nil)
				require.NoError(t, err)
				r.selectedDispatch = dispatcher
				t.Cleanup(func() {
					require.NoError(t, dispatcher.stop(ctx))
					r.ribOut.ReleaseAll()
				})
				require.NoError(t, dispatcher.publish(&routes[0]))
				require.NoError(t, dispatcher.destinationOwnerUp(destinationAddress, destination, session))
				require.NoError(t, dispatcher.barrier(ctx, destinationAddress))
				selectedRowSent(t, r, destinationAddress, destination, tc.session, source, connection, tc.selected)

				status, _, err := r.handleCommand(operation.command, "*", operation.args)
				require.NoError(t, err)
				require.Equal(t, statusDone, status)

				mu.Lock()
				defer mu.Unlock()
				require.Equal(t, 1, absent, "the selected worker withdraws the route once")
				require.Equal(t, tc.writes, auxiliary, "withdrawals beside the selected worker")
				rows := testRibOutFamilySnapshot(&r.ribOut, destination, family.IPv4Unicast)
				require.Len(t, rows, 1-tc.writes, "the row of a served destination goes with the sent event of the worker's write")
			})
		}
	}
}

// selectedRowSent publishes the sent event of the route that sourceLeaseReceive
// stored, written on one session of the destination.
func selectedRowSent(t *testing.T, r *RIBManager, address netip.Addr, destination, session, source, connection uint64, selected bool) {
	t.Helper()
	attrs := unicastAttrs([4]byte{10, 0, 0, 1}, 30, 100)
	body := append([]byte{0, 0, byte(len(attrs) >> 8), byte(len(attrs))}, attrs...)
	body = append(body, 8, 10)
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	update := wireu.NewWireUpdate(body, encoding)
	aw, err := update.Attrs()
	require.NoError(t, err)
	r.peerMeta[destination] = &peerMetadata{Address: address, Session: session}
	r.handleSentStructured(&rpc.StructuredEvent{PeerOwner: destination, DestinationSession: session, PeerAddress: address.String(), MessageID: 170,
		RawMessage: &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, Direction: rpc.DirectionSent, MessageID: 170, Selected: selected,
			SourceOwner: source, SourceConnectionID: connection, SourceReceipt: 8230, SourceMessageID: 9,
			RawBytes: body, WireUpdate: update, AttrsWire: aw}})
	require.Len(t, testRibOutFamilySnapshot(&r.ribOut, destination, family.IPv4Unicast), 1, "control: the sent row is stored")
}
