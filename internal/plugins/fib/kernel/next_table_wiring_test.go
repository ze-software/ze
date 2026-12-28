// Design: docs/architecture/fib/README.md -- NextHopTableID propagation in fib-kernel

package fibkernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

// VALIDATES: fib-kernel preserves NextHopTableID through hasRichFields,
// changeToRichRoute, sameReplayRoute, and processEvent into RichRoute.
// PREVENTS: regressions dropping NextHopTableID before backend encoding or
// skipping replay detection when NextHopTableID changes.
func TestFIBKernelNextHopTablePropagates(t *testing.T) {
	change := incomingChange{
		Action:         routeaction.Add,
		Prefix:         netip.MustParsePrefix("10.1.0.0/24"),
		TableID:        mainTableID,
		NextHopTableID: 1001,
		RouteType:      sysribevents.RouteTypeUnicast,
	}

	assert.True(t, hasRichFields(&change))
	rich := changeToRichRoute(&change)
	assert.Equal(t, uint32(1001), rich.NextHopTableID)

	changed := rich
	changed.NextHopTableID = 1002
	assert.False(t, sameReplayRoute(rich, changed))

	backend := newRichMockBackend()
	f := newFIBKernel(backend)
	f.processEvent(makeSysribPayload([]incomingChange{change}))
	require.Len(t, backend.richAdded, 1)
	assert.Equal(t, uint32(1001), backend.richAdded[0].NextHopTableID)
}
