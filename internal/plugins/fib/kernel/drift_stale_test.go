// Design: docs/architecture/mpls/mpls-kernel.md -- the leftovers the drift check leaves to the startup sweep
// Related: drift.go -- checkRouteDrift, unmovedRoutes
// Related: mplsdrift_test.go -- labelDriftBackend, and the same rule for labels

package fibkernel

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: an IP route a previous run left is not extra while the startup sweep
// holds it, and is extra once the sweep let go of it. A prefix that is announced
// again is compared in full: a wrong next hop and a second route at another metric
// are both reported.
// PREVENTS: a drift warning after each restart for as long as BGP defers the sweep,
// and a leftover rule so wide that it hides drift of a live route.
//
// Red when checkRouteDrift and unmovedRoutes do not look at staleRoutes: the first
// check then reports both routes.
func TestFIBKernelDriftLeavesStaleRoutes(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	const leftoverPrefix = "10.8.0.0/24"
	leftover := kernelRoute(leftoverPrefix, driftNextHop)
	backend := newLabelDriftBackend()
	backend.setKernel([]installedRoute{kernelRoute(driftPrefix, driftNextHop), leftover}, nil)
	f := newFIBKernel(backend)
	stale := f.startupSweep()
	require.Len(t, stale, 2)

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusClean), out.Status, "the sweep owns both routes")
	assert.Empty(t, out.Findings)

	applyRoute(f, routeaction.Add, driftPrefix, driftNextHop)
	second := kernelRoute(driftPrefix, driftNextHop)
	second.metric = 20
	backend.setKernel([]installedRoute{kernelRoute(driftPrefix, otherNextHop), second, leftover}, nil)
	live := []rpc.DriftFinding{
		{
			Subject: driftPrefix, Kind: string(drift.KindMismatch),
			Expected: driftNextHop, Actual: otherNextHop, Detail: "metric 0",
		},
		{
			Subject: driftPrefix, Kind: string(drift.KindExtra),
			Expected: driftStateAbsent, Actual: driftNextHop, Detail: "metric 20",
		},
	}
	assert.Equal(t, live, f.checkDrift().Findings, "the announced prefix is compared, the leftover is not")

	// This kernel keeps what the sweep deletes, so the leftover is now a route that
	// nothing owns.
	f.sweepInstance(networkinstance.DefaultName, stale)
	live = append(live, rpc.DriftFinding{
		Subject: leftoverPrefix, Kind: string(drift.KindExtra),
		Expected: driftStateAbsent, Actual: driftNextHop, Detail: "metric 0",
	})
	assert.Equal(t, live, f.checkDrift().Findings)
}
