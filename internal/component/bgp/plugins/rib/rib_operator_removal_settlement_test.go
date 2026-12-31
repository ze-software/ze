// Design: docs/architecture/plugin/rib-storage-design.md -- an operator's removal answers after its withdrawals.
// Related: rib_source_output_physical_test.go -- the same join for the commands of bgp-gr.
package rib

import (
	"context"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestOperatorRemovalAnswersAfterItsWithdrawal holds the withdrawal of a removed
// route in the selected writer, while the operator command that removed the route
// waits.
//
// VALIDATES: delete-with-community, release-routes and retain-routes with a
// family list keep the source lease until the withdrawal left, and answer an
// error, not done, when it could not be confirmed.
// PREVENTS: an operator told that the routes are gone while a neighbor holds
// them, and a source right released under a writer that still uses it.
// MUTATION: the command does not call settlePurgedSource; it answers done.
func TestOperatorRemovalAnswersAfterItsWithdrawal(t *testing.T) {
	const source, receipt, destination = uint64(1240), uint64(8240), uint64(2240)
	address, neighbor := netip.MustParseAddr("192.0.2.246"), netip.MustParseAddr("192.0.2.247")
	for _, tc := range []struct {
		name, command string
		args          []string
		prepare       func(t *testing.T, r *RIBManager)
	}{
		{"delete-with-community", "request bgp rib delete-with-community", []string{address.String(), "ipv4/unicast", "ffff0007"},
			func(t *testing.T, r *RIBManager) {
				t.Helper()
				status, _, err := r.handleCommand("request bgp rib mark-stale", "*", []string{address.String(), "0"})
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
			}},
		{"release-routes", "request bgp rib release-routes", []string{address.String()},
			func(t *testing.T, r *RIBManager) {
				t.Helper()
				status, _, err := r.handleCommand("request bgp rib retain-routes", "*", []string{address.String()})
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
			}},
		{"retain-routes", "request bgp rib retain-routes", []string{address.String(), "ipv6/unicast"},
			func(*testing.T, *RIBManager) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := selectedDispatchContext(t)
			r, calls := sourceLeaseTestRIB(t, true)
			// The next hop of grSourceCommandRoute is on a connected network.
			r.locRIB.Load().Insert(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.1/32"), locrib.Path{
				Source: redistevents.RegisterProtocol("connected"), Interface: "operator-removal0",
			})
			grSourceCommandRoute(t, r, address, source, 41, receipt, 10, []byte{0xff, 0xff, 0, 7})
			r.peerUp[source] = true
			_, changed := r.checkBestPathChange(family.IPv4Unicast, []byte{8, 10}, false, nil)
			require.True(t, changed, "control: the route is selected")
			tc.prepare(t, r)
			routes, err := r.advertiseSnapshot()
			require.NoError(t, err)
			require.Len(t, routes, 1)

			entered, release := make(chan struct{}), make(chan struct{})
			var enterOnce, releaseOnce sync.Once
			free := func() { releaseOnce.Do(func() { close(release) }) }
			dispatcher, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				for i := range input.Routes {
					if input.Routes[i].Kind == rpc.SelectedRouteAbsent {
						enterOnce.Do(func() { close(entered) })
						<-release
					}
				}
				return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
			}, nil, nil)
			require.NoError(t, err)
			r.selectedDispatch = dispatcher
			answered := make(chan struct{})
			started := false
			t.Cleanup(func() {
				dispatcher.cancel()
				free()
				if started {
					<-answered
				}
				require.NoError(t, dispatcher.stop(context.WithoutCancel(ctx)))
			})
			require.NoError(t, dispatcher.publish(&routes[0]))
			require.NoError(t, dispatcher.destinationUp(neighbor, destination))
			require.NoError(t, dispatcher.barrier(ctx, neighbor))

			var status string
			var refused error
			started = true
			go func() {
				defer close(answered)
				status, _, refused = r.handleCommand(tc.command, "*", tc.args)
			}()
			selectedDispatchAwait(t, ctx, entered)
			dispatcher.cancel()
			selectedDispatchAwait(t, ctx, answered)
			require.ErrorIs(t, refused, context.Canceled, "the command confirmed a withdrawal that has not left")
			require.Equal(t, statusError, status)
			require.Zero(t, calls.count(rpc.SourceLeaseRelease, receipt), "the held writer still uses the source right")

			free()
			require.NoError(t, dispatcher.stop(ctx))
			require.NoError(t, r.sourceLeases.settle(ctx))
			require.Equal(t, 1, calls.count(rpc.SourceLeaseRelease, receipt))
		})
	}
}

// TestImportedWinnerDoesNotHideLearnedRemoval lets a connected route that a route
// target brought into the instance win a prefix that a neighbor also sent, then
// takes the neighbor's route away.
//
// VALIDATES: the learned selection, which is what other neighbors are sent, loses
// the route of the neighbor, and the imported route keeps the forwarding.
// PREVENTS: a neighbor of a VRF that keeps a released route, because the purge
// looks for it in best records that name only the imported winner.
// MUTATION: forwardingCanHideLearnedLocked reads ribInPool alone; the learned
// selection keeps the route.
func TestImportedWinnerDoesNotHideLearnedRemoval(t *testing.T) {
	const source, session = uint64(1241), uint64(12)
	address := netip.MustParseAddr("192.0.2.245")
	prefix := netip.MustParsePrefix("10.0.0.0/8")
	command := func(t *testing.T, r *RIBManager, name string, args ...string) {
		t.Helper()
		status, _, err := r.handleCommand(name, "*", args)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
	}
	for _, tc := range []struct {
		name   string
		remove func(t *testing.T, r *RIBManager)
	}{
		{"release-routes", func(t *testing.T, r *RIBManager) {
			t.Helper()
			command(t, r, "request bgp rib retain-routes", address.String())
			command(t, r, "request bgp rib release-routes", address.String())
		}},
		{"retain-routes of another family", func(t *testing.T, r *RIBManager) {
			t.Helper()
			command(t, r, "request bgp rib retain-routes", address.String(), "ipv6/unicast")
		}},
		{"session down", func(t *testing.T, r *RIBManager) {
			t.Helper()
			r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: source, DestinationSession: session,
				PeerAddress: address.String(), State: rpc.SessionStateDown})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := sourceLeaseTestRIB(t, true)
			sourceLeaseReceive(t, r, address, source, 8241, false, false)
			r.peerUp[source] = true
			r.peerMeta[source].Session = session

			hop := netip.MustParseAddr("10.0.0.2")
			entry, err := storage.ParseAttributes(unicastAttrs(hop.As4(), 0, 200))
			require.NoError(t, err)
			state := attachManagerToL3VPN(r, nil, "blue", 100)
			t.Cleanup(func() { detachManagerFromL3VPN(r) })
			state.mu.Lock()
			_, stale := state.imported.upsertLocked(vpnImportEntry{
				key:   vpnImportKey{fam: family.IPv4Unicast, pfx: prefix},
				entry: entry, nextHop: hop, nextHopTableID: 200, samePE: true,
			})
			state.mu.Unlock()
			require.False(t, stale)
			r.checkBestPathChange(family.IPv4Unicast, []byte{8, 10}, false, nil)

			importWins := func() {
				t.Helper()
				loc := r.locRIB.Load()
				require.NotNil(t, loc)
				best, found := loc.Best(family.IPv4Unicast, prefix)
				require.True(t, found)
				require.Equal(t, vpnLocRIBInstance, best.Instance, "the imported route must have the forwarding")
				require.Equal(t, hop, best.NextHop)
			}
			importWins()
			learned, err := r.advertiseSnapshot()
			require.NoError(t, err)
			require.Len(t, learned, 1, "control: the route of the neighbor is what other neighbors are sent")
			require.Equal(t, source, learned[0].route.SourceOwner)

			tc.remove(t, r)

			learned, err = r.advertiseSnapshot()
			require.NoError(t, err)
			require.Empty(t, learned, "other neighbors keep a route that its source no longer has here")
			importWins()
		})
	}
}

// TestSourceKeyReconciliationNamesItsInstance removes the last path of a prefix in
// a named instance and reads the published change.
//
// VALIDATES: the best-change event of a source removal names the instance whose
// route went.
// PREVENTS: a removal in a VRF that withdraws the prefix of the default instance.
// MUTATION: publishBestChanges leaves NetworkInstance out of its batch.
func TestSourceKeyReconciliationNamesItsInstance(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	r.networkInstance = "blue"
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.0.2.1"))
	address := netip.MustParseAddr("192.0.2.244")
	purgeTestPeer(r, 1, 11, address, 65001)
	routes := r.bgpPeers[1]
	t.Cleanup(routes.Release)
	wire := []byte{8, 10}
	routes.Insert(family.IPv4Unicast, makeAttrBytes([4]byte{192, 0, 2, 1}), wire)
	_, changed := r.checkBestPathChange(family.IPv4Unicast, wire, false, nil)
	require.True(t, changed, "control: the route is selected")
	routes.Remove(family.IPv4Unicast, wire)

	r.reconcileSourceKeys([]affectedPrefix{{fam: family.IPv4Unicast, nlriBytes: wire}})

	event := bus.lastBestChangeEvent()
	require.NotNil(t, event)
	batch, ok := event.Payload.(*bestChangeBatch)
	require.True(t, ok, "best-change payload is %T", event.Payload)
	require.Equal(t, "blue", batch.NetworkInstance)
	require.Len(t, batch.Changes, 1)
}
