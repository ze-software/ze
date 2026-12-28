package fibvpp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/fib_types"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
)

// VALIDATES: Phase 2 fib-vpp wiring: addRichRoute accepts a unicast
// vppRichRoute carrying NextHopTableID = 254 without NextHop or Interface,
// mapping 254 to b.tableID (0) with SwIfIndex = ~0, while rejecting targetless
// routes with NextHopTableID = 0.
// PREVENTS: regressions rejecting valid next-table targets in addRichRoute.
func TestFIBVPPNextHopTablePhase1Wiring(t *testing.T) {
	ch := &testChannel{}
	backend := newGovppBackend(ch, 0, testRouteSource(ch))

	err := backend.addRichRoute(vppRichRoute{
		Prefix:         netip.MustParsePrefix("10.1.0.0/24"),
		TableID:        1001,
		NextHopTableID: 254,
		RouteType:      sysribevents.RouteTypeUnicast,
	})
	require.NoError(t, err)

	reqs := ipRouteRequests(ch, 0)
	require.Len(t, reqs, 1)
	require.Len(t, reqs[0].Route.Paths, 1)
	assert.Equal(t, noInterface, reqs[0].Route.Paths[0].SwIfIndex)
	assert.Equal(t, uint32(0), reqs[0].Route.Paths[0].TableID)
	assert.Equal(t, fib_types.FIB_API_PATH_TYPE_NORMAL, reqs[0].Route.Paths[0].Type)

	err = backend.addRichRoute(vppRichRoute{
		Prefix:    netip.MustParsePrefix("10.1.0.0/24"),
		TableID:   0,
		RouteType: sysribevents.RouteTypeUnicast,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no paths for prefix")
}
