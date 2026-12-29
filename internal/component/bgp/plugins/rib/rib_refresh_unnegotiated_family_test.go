// Design: docs/architecture/plugin/rib-storage-design.md -- a refresh of a family the neighbor did not negotiate.
// Related: rib_selected_refresh_worker_test.go -- the refresh worker's other answers.
package rib

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	unnegotiatedOwner    = 702
	unnegotiatedSession  = 42
	dualStackOwner       = 703
	dualStackSession     = 43
	unnegotiatedV6Family = "ipv6/unicast"
	markerV6Begin        = "ipv6/unicast begin"
	markerV4Begin        = "ipv4/unicast begin"
	markerV4End          = "ipv4/unicast end"
)

// unnegotiatedFamilyEngine stands for the engine beside two ordinary
// neighbors, one with IPv4 only and one with IPv4 and IPv6. It answers each
// request as the reactor does and records it. Safe for concurrent use.
type unnegotiatedFamilyEngine struct {
	mu      sync.Mutex
	v4Only  netip.Addr
	dual    netip.Addr
	markers map[string][]string
	written map[string][]string
}

func (engine *unnegotiatedFamilyEngine) selectRoutes(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	output := selectedDispatchAnswer(input, rpc.SelectedWritten)
	for i := range input.Routes {
		route := &input.Routes[i]
		if input.Destination == engine.v4Only.String() && route.Family == unnegotiatedV6Family {
			output.Results[i].Outcome = rpc.SelectedSuppressed
			continue
		}
		engine.written[input.Destination] = append(engine.written[input.Destination], string(route.KeyNLRI))
	}
	return output, nil
}

func (engine *unnegotiatedFamilyEngine) selectRefresh(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	action := " begin"
	if input.Action == rpc.SelectedRefreshEnd {
		action = " end"
	}
	engine.markers[input.Destination] = append(engine.markers[input.Destination], input.Family+action)
	output := selectedRefreshReceipt(input)
	if input.Destination == engine.v4Only.String() && input.Family == unnegotiatedV6Family {
		output.Outcome = rpc.SelectedRefreshFamilyNotNegotiated
	}
	return output, nil
}

func (engine *unnegotiatedFamilyEngine) markersTo(peer netip.Addr) []string {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return slices.Clone(engine.markers[peer.String()])
}

func (engine *unnegotiatedFamilyEngine) writtenTo(peer netip.Addr) []string {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return slices.Clone(engine.written[peer.String()])
}

func unnegotiatedFamilyFixture(ctx context.Context, t *testing.T) (*RIBManager, *unnegotiatedFamilyEngine) {
	t.Helper()
	family.RegisterTestFamilies()
	engine := &unnegotiatedFamilyEngine{v4Only: netip.MustParseAddr("192.0.2.70"), dual: netip.MustParseAddr("192.0.2.71"),
		markers: make(map[string][]string), written: make(map[string][]string)}
	r := newTestRIBManager(t)
	d, err := newSelectedDispatch(ctx, engine.selectRoutes, nil, nil)
	require.NoError(t, err)
	r.selectedDispatch = d
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	require.NoError(t, d.setRefreshSender(engine.selectRefresh))
	for _, entry := range []struct {
		peer           netip.Addr
		owner, session uint64
	}{
		{engine.v4Only, unnegotiatedOwner, unnegotiatedSession},
		{engine.dual, dualStackOwner, dualStackSession},
	} {
		r.peerUp[entry.owner] = true
		r.peerMeta[entry.owner] = &peerMetadata{Address: entry.peer, refreshOwner: entry.owner,
			refreshSession: entry.session, refreshOrdinary: true}
		require.NoError(t, d.destinationOwnerUp(entry.peer, entry.owner, entry.session))
	}
	require.NoError(t, d.barrier(ctx))
	return r, engine
}

// VALIDATES: `clear bgp rib out-excluding-owner` for a family that one ordinary
// neighbor did not negotiate returns, counts that neighbor neither as refreshed
// nor as refused, and leaves its worker running: a later refresh and a later
// route of its own family are both sent.
// PREVENTS: the refresh being tried again every second in front of the route
// batches, so that the command waits for its deadline and the neighbor gets no
// more routes for the rest of its session.
// MUTATION: drop SelectedRefreshFamilyNotNegotiated from the outcomes that
// SelectRefreshOutput.Validate accepts; the worker then retries the answer.
func TestOwnerExcludedResendDropsFamilyNeighborDidNotNegotiate(t *testing.T) {
	ctx := selectedDispatchContext(t)
	r, engine := unnegotiatedFamilyFixture(ctx, t)
	request, err := parseOwnerExcludedResend([]string{"owner", "701", "family", unnegotiatedV6Family})
	require.NoError(t, err)

	result, err := request.resend(ctx, r)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, result)
	require.Equal(t, []string{markerV6Begin}, engine.markersTo(engine.v4Only), "nothing follows the definite answer")
	require.Equal(t, []string{markerV6Begin, "ipv6/unicast end"}, engine.markersTo(engine.dual))

	d := r.selectedDispatch
	require.NoError(t, d.requestRefresh(engine.v4Only, unnegotiatedOwner, unnegotiatedSession, family.IPv4Unicast))
	route := selectedDispatchRoute(91, 0x910)
	require.NoError(t, d.publish(&route))
	require.NoError(t, d.barrier(ctx, engine.v4Only))
	require.Contains(t, engine.writtenTo(engine.v4Only), string(route.keyNLRI), "a new IPv4 route reaches the neighbor")
	require.Equal(t, []string{markerV6Begin, markerV4Begin, markerV4End}, engine.markersTo(engine.v4Only))
}

// VALIDATES: `clear bgp rib out`, whose families come from the routes that
// bgp-rib holds for anybody, goes on past the one the neighbor did not
// negotiate.
// PREVENTS: an IPv6 route of another neighbor ending the IPv4 output of an
// IPv4-only neighbor on that command.
func TestLocalRefreshGoesOnPastFamilyNeighborDidNotNegotiate(t *testing.T) {
	ctx := selectedDispatchContext(t)
	r, engine := unnegotiatedFamilyFixture(ctx, t)
	d := r.selectedDispatch
	held := selectedDispatchRoute(92, 0x920)
	require.NoError(t, d.publish(&held))
	v6 := selectedDispatchRoute(93, 0x930)
	v6.key = advertiseKey{family: family.IPv6Unicast, prefix: netip.MustParsePrefix("2001:db8:9::/64")}
	v6.keyNLRI = []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0, 9, 0, 0}
	v6.route.NLRI = v6.keyNLRI
	require.NoError(t, d.publish(&v6))
	require.NoError(t, d.barrier(ctx))

	target := localOrdinaryRefreshTarget{peer: engine.v4Only, owner: unnegotiatedOwner, session: unnegotiatedSession}
	require.Equal(t, 1, d.requestLocalRefresh([]localOrdinaryRefreshTarget{target}, family.Family{}))
	require.NoError(t, d.barrier(ctx, engine.v4Only))
	require.ElementsMatch(t, []string{markerV6Begin, markerV4Begin, markerV4End}, engine.markersTo(engine.v4Only))

	route := selectedDispatchRoute(94, 0x940)
	require.NoError(t, d.publish(&route))
	require.NoError(t, d.barrier(ctx, engine.v4Only))
	require.Contains(t, engine.writtenTo(engine.v4Only), string(route.keyNLRI))
}
