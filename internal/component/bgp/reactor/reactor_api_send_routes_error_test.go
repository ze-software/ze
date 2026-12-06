// Design: docs/architecture/bgp/on-demand-origination.md -- named commit reporting
// Related: reactor_api_batch.go -- SendRoutes, commitToPeer

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// TestSendRoutesReportsCommitBuildRefusalAndTrueCount proves AC-17 (fixed in
// 2175296427 and refined in fb3251e5b5): SendRoutes never presets
// RoutesAnnounced = len(routes) before CommitService.Commit or discards a
// Commit error silently. Build refusals record CommitReasonAnnounceRefused on
// the peer row alongside the exact count of routes transmitted, while clean
// commits report every route with no refusal reasons.
func TestSendRoutesReportsCommitBuildRefusalAndTrueCount(t *testing.T) {
	t.Run("whole commit refused at build reports zero announced and announce-refused", func(t *testing.T) {
		adapter, conns := newCommitFixture(t,
			commitPeerOption{address: "10.0.0.2", name: "peer-a", established: true, writesLeft: 8},
		)

		// Zero next hop has no MP_REACH_NLRI wire form; buildMPReachNLRI refuses it.
		routes := []*rib.Route{
			rib.NewRouteWithASPath(
				nlri.NewINET(family.IPv6Unicast, netip.MustParsePrefix("2001:db8::/32"), 0, false),
				netip.Addr{}, nil, nil),
		}

		result, err := adapter.SendRoutes(selector.All(), routes, nil, false, plugin.OperatorSender())
		require.NoError(t, err, "per-peer commit refusals are reported on the peer row for commit end")

		row := rowFor(t, result, "10.0.0.2")
		assert.Equal(t, 0, row.RoutesAnnounced, "refused route must not be counted as announced")
		assert.Equal(t, 0, row.UpdatesSent)
		assert.Equal(t, []string{bgptypes.CommitReasonAnnounceRefused}, row.Reasons)

		assert.Equal(t, 1, result.RoutesQueued)
		assert.Equal(t, 0, result.RoutesAnnounced)
		assert.Equal(t, 0, result.UpdatesSent)
		assert.Empty(t, conns[0].written(), "no wire bytes may be emitted for a refused build")
	})

	t.Run("partial commit reports exact transmitted count beside announce-refused", func(t *testing.T) {
		adapter, conns := newCommitFixture(t,
			commitPeerOption{address: "10.0.0.2", name: "peer-a", established: true, writesLeft: 8},
		)

		// Multicast next hop ff02::1 trips ErrUnicastNextHopUnusable on the IPv6
		// group while the valid IPv4 group still transmits cleanly.
		routes := []*rib.Route{
			rib.NewRouteWithASPath(
				nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.1.0.0/24"), 0, false),
				netip.MustParseAddr("192.0.2.1"), nil, nil),
			rib.NewRouteWithASPath(
				nlri.NewINET(family.IPv6Unicast, netip.MustParsePrefix("2001:db8::/32"), 0, false),
				netip.MustParseAddr("ff02::1"), nil, nil),
		}

		result, err := adapter.SendRoutes(selector.All(), routes, nil, false, plugin.OperatorSender())
		require.NoError(t, err)

		row := rowFor(t, result, "10.0.0.2")
		assert.Equal(t, 1, row.RoutesAnnounced, "only the valid IPv4 route was transmitted")
		assert.Equal(t, 1, row.UpdatesSent)
		assert.Equal(t, []string{bgptypes.CommitReasonAnnounceRefused}, row.Reasons)

		assert.Equal(t, 2, result.RoutesQueued)
		assert.Equal(t, 1, result.RoutesAnnounced)
		assert.Equal(t, 1, result.UpdatesSent)
		assert.NotEmpty(t, conns[0].written(), "the valid route UPDATE must still reach the wire")
	})

	t.Run("successful commit reports exact count with no refusal reasons", func(t *testing.T) {
		adapter, conns := newCommitFixture(t,
			commitPeerOption{address: "10.0.0.2", name: "peer-a", established: true, writesLeft: 8},
		)

		routes := []*rib.Route{
			rib.NewRouteWithASPath(
				nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.1.0.0/24"), 0, false),
				netip.MustParseAddr("192.0.2.1"), nil, nil),
			rib.NewRouteWithASPath(
				nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.2.0.0/24"), 0, false),
				netip.MustParseAddr("192.0.2.1"), nil, nil),
		}

		result, err := adapter.SendRoutes(selector.All(), routes, nil, false, plugin.OperatorSender())
		require.NoError(t, err)

		row := rowFor(t, result, "10.0.0.2")
		assert.Equal(t, 2, row.RoutesAnnounced)
		assert.Equal(t, 1, row.UpdatesSent)
		assert.Empty(t, row.Reasons)

		assert.Equal(t, 2, result.RoutesQueued)
		assert.Equal(t, 2, result.RoutesAnnounced)
		assert.NotEmpty(t, conns[0].written())
	})
}
