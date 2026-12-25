// Design: docs/architecture/route-selection.md -- ordinary selected-route dissemination beside an aggregate
// RFC: standards/rfc/short/rfc9774.md -- Section 6.2 announcing the more specific routes to a contributing AS
// Related: reactor_api_selected.go -- selectRoute, the writer that skips the peer a route came from
// Related: rfc4271_selected_boundaries_test.go -- the live SDK and socket fixture

package reactor

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// aggregateSpecificsConfigure hands the running bgp-rib one BGP configuration
// through the verify and apply calls a commit makes.
func aggregateSpecificsConfigure(t *testing.T, peer *lowLivePeer, data string) {
	t.Helper()
	// A cleanup calls this too, and t.Context() is canceled by then.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	process := peer.peer.reactor.api.ProcessManager().Get(keytest.Default("bgp-rib"))
	require.NotNil(t, process)
	connection := process.Conn()
	verified, err := connection.SendConfigVerify(ctx, []rpc.ConfigSection{{Root: "bgp", Data: data}})
	require.NoError(t, err)
	require.Equal(t, rpc.StatusOK, verified.Status)
	applied, err := connection.SendConfigApply(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, rpc.StatusOK, applied.Status)
}

// aggregateSpecificsStands waits until this router selects its own aggregate.
func aggregateSpecificsStands(t *testing.T, prefix netip.Prefix) {
	t.Helper()
	lowEventually(t, func() bool {
		best, present := locrib.Default().Best(family.IPv4Unicast, prefix)
		if !present {
			return false
		}
		return best.LocalAggregate
	}, "the aggregate "+prefix.String()+" stands")
}

// aggregateSpecificsHeld waits until the peer was sent prefix on its socket.
func aggregateSpecificsHeld(t *testing.T, peer *lowLivePeer, prefix netip.Prefix) {
	t.Helper()
	lowEventually(t, func() bool {
		_, held := ownershipLiveRead(t, peer).routes[prefix]
		return held
	}, "the contributing AS is sent the more specific "+prefix.String())
}

// Two external peers each contribute one more specific route to one aggregate,
// so each is in a contributing AS and each is owed the route of the other. The
// second route is sent while the aggregate stands.
//
// The last loop is a control and carries no tag: it shows that a route is not
// returned to the peer it came from. The RFC excludes by AS, and this test says
// nothing about a second peer in the same AS.
//
// VALIDATES: an aggregate leaves the more specific routes on offer to the ASes
// it is withheld from.
// PREVENTS: a contributing AS that is sent neither the aggregate nor the routes
// under it.
//
// RFC 9774 Section 6.2: "Instead, more specific prefixes (from the aggregate) SHOULD be announced to each contributing AS, excluding any that were learned from the contributing AS in consideration."
//
// RFC requirement: RFC9774-6.2-2 positive -- with the aggregate standing, each of two contributing external peers holds the more specific route the other one contributed
func TestRFC9774MoreSpecificRoutesReachEachContributingAS(t *testing.T) {
	peers := ordinaryBoundaryPeers(t,
		acceptingLiveSettings(t, "192.0.2.225", 65000, 65002),
		acceptingLiveSettings(t, "192.0.2.226", 65000, 65003),
	)
	first, second := peers[0], peers[1]
	aggregate := netip.MustParsePrefix("198.19.160.0/22")
	fromFirst := netip.MustParsePrefix("198.19.160.0/24")
	fromSecond := netip.MustParsePrefix("198.19.161.0/24")
	// One NEXT_HOP for both routes, so the aggregate needs no local address.
	const hop = "198.18.249.1"

	aggregateSpecificsConfigure(t, first, `{"bgp":{"router-id":"198.51.100.1","session":{"asn":{"local":"65000"}},"aggregate":{"198.19.160.0/22":{"prefix":"198.19.160.0/22"}}}}`)
	t.Cleanup(func() { aggregateSpecificsConfigure(t, first, `{"bgp":{}}`) })

	ownershipLiveSend(t, second, nil, synthesizedNextHopAttrs(netip.MustParseAddr(hop), 65003), fromSecond)
	ordinarySelectedBest(t, fromSecond, hop)
	aggregateSpecificsStands(t, aggregate)
	aggregateSpecificsHeld(t, first, fromSecond)

	ownershipLiveSend(t, first, nil, synthesizedNextHopAttrs(netip.MustParseAddr(hop), 65002), fromFirst)
	ordinarySelectedBest(t, fromFirst, hop)
	aggregateSpecificsHeld(t, second, fromFirst)

	for _, peer := range peers {
		ordinaryBoundaryDrain(t, peer)
	}
	for _, peer := range peers {
		ordinaryBoundaryCapture(t, peer)
	}
	aggregateSpecificsStands(t, aggregate)
	for _, tc := range []struct {
		peer       *lowLivePeer
		owed, sent netip.Prefix
	}{
		{first, fromSecond, fromFirst},
		{second, fromFirst, fromSecond},
	} {
		view := ownershipLiveRead(t, tc.peer)
		require.Contains(t, view.routes, tc.owed, "a contributing AS lost a more specific route")
		require.Empty(t, view.announcements[tc.sent], "a route was sent back to the peer it came from")
	}
	ownershipLiveEstablished(t, peers)
}
