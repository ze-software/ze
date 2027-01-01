// Design: docs/architecture/mpls/mpls-kernel.md -- tests of the label stack of a push in the drift check
// Related: routepaths.go -- wantedForwarding, joinPathForwarding
// Related: drift.go -- compareRoute
// Related: routepaths_linux_test.go -- what the Linux backend reads back

package fibkernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const pushDistance = 20

// pushChange is a route toward driftNextHop that pushes labels.
func pushChange(labels ...uint32) incomingChange {
	return incomingChange{
		Action: routeaction.Add, Prefix: netip.MustParsePrefix(driftPrefix), NextHop: netip.MustParseAddr(driftNextHop),
		TableID: mainTableID, Distance: pushDistance, Labels: labels,
	}
}

// groupChange is a route with a second path toward otherNextHop, both labeled.
func groupChange() incomingChange {
	change := pushChange(16001)
	change.ECMPPaths = []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr(otherNextHop), Labels: []uint32{16002, 24002}}}
	return change
}

// listedRoute is the kernel's listing of a route at the metric of pushChange.
func listedRoute(nextHop, paths string) installedRoute {
	return installedRoute{prefix: driftPrefix, table: mainTableID, metric: pushDistance, nextHop: nextHop, paths: paths}
}

// VALIDATES: a route whose labels in the kernel differ from the ones Ze wants is one
// mismatch that shows both stacks: another label, no label, a label where none is
// wanted, another order, and one path of several. A missing or extra push shows its
// labels too.
// PREVENTS: `show system drift` saying clean while a push sends its traffic with a
// label the far end drops.
//
// Red when compareRoute compares the next hop alone.
func TestFIBKernelDriftPushLabels(t *testing.T) {
	const wantedGroup = "192.0.2.1 push 16001; 192.0.2.9 push 16002/24002"
	for _, tc := range []struct {
		name     string
		change   incomingChange
		kernel   installedRoute
		expected string
		actual   string
	}{
		{"wrong label", pushChange(16001), listedRoute(driftNextHop, "192.0.2.1 push 16009"),
			"192.0.2.1 push 16001", "192.0.2.1 push 16009"},
		{"labels gone", pushChange(16001, 24001), listedRoute(driftNextHop, ""),
			"192.0.2.1 push 16001/24001", driftNextHop},
		{"unexpected label", pushChange(), listedRoute(driftNextHop, "192.0.2.1 push 16009"),
			driftNextHop, "192.0.2.1 push 16009"},
		{"labels in another order", pushChange(16001, 24001), listedRoute(driftNextHop, "192.0.2.1 push 24001/16001"),
			"192.0.2.1 push 16001/24001", "192.0.2.1 push 24001/16001"},
		{"next hop and label both wrong", pushChange(16001), listedRoute(otherNextHop, "192.0.2.9 push 16009"),
			"192.0.2.1 push 16001", "192.0.2.9 push 16009"},
		{"wrong label on one path", groupChange(), listedRoute("", "192.0.2.1 push 16001; 192.0.2.9 push 16009"),
			wantedGroup, "192.0.2.1 push 16001; 192.0.2.9 push 16009"},
		{"labels gone from one path", groupChange(), listedRoute("", "192.0.2.1; 192.0.2.9 push 16002/24002"),
			wantedGroup, "192.0.2.1; 192.0.2.9 push 16002/24002"},
		{"labels of the paths exchanged", groupChange(), listedRoute("", "192.0.2.1 push 16002/24002; 192.0.2.9 push 16001"),
			wantedGroup, "192.0.2.1 push 16002/24002; 192.0.2.9 push 16001"},
		{"one path gone", groupChange(), listedRoute(driftNextHop, "192.0.2.1 push 16001"),
			wantedGroup, "192.0.2.1 push 16001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFIBKernel(&driftRouteBackend{routes: []installedRoute{tc.kernel}})
			f.processEvent(makeSysribPayload([]incomingChange{tc.change}))

			assert.Equal(t, []rpc.DriftFinding{{
				Subject: driftPrefix, Kind: string(drift.KindMismatch),
				Expected: tc.expected, Actual: tc.actual, Detail: "metric 20",
			}}, f.checkDrift().Findings)
		})
	}

	t.Run("missing and extra", func(t *testing.T) {
		stale := listedRoute(otherNextHop, "192.0.2.9 push 16009")
		stale.metric = 200
		f := newFIBKernel(&driftRouteBackend{routes: []installedRoute{stale}})
		f.processEvent(makeSysribPayload([]incomingChange{pushChange(16001)}))

		assert.Equal(t, []rpc.DriftFinding{
			{
				Subject: driftPrefix, Kind: string(drift.KindMissing),
				Expected: "192.0.2.1 push 16001", Actual: driftStateAbsent, Detail: "metric 20",
			},
			{
				Subject: driftPrefix, Kind: string(drift.KindExtra),
				Expected: driftStateAbsent, Actual: "192.0.2.9 push 16009", Detail: "metric 200",
			},
		}, f.checkDrift().Findings)
	})
}

// VALIDATES: each form of route Ze asks for is clean against what the kernel then
// lists: what Ze leaves out of the request on purpose is not expected back.
// PREVENTS: a permanent drift warning on a healthy router.
func TestFIBKernelDriftPushFormsClean(t *testing.T) {
	gateway, other := netip.MustParseAddr(driftNextHop), netip.MustParseAddr(otherNextHop)
	edit := func(change incomingChange, apply func(*incomingChange)) incomingChange {
		apply(&change)
		return change
	}
	for _, tc := range []struct {
		name   string
		change incomingChange
		kernel installedRoute
	}{
		{"push", pushChange(16001, 24001), listedRoute(driftNextHop, "192.0.2.1 push 16001/24001")},
		{"Implicit NULL, which arrives with no label", pushChange(), listedRoute(driftNextHop, "")},
		{"Explicit NULL is a label", pushChange(0), listedRoute(driftNextHop, "192.0.2.1 push 0")},
		{"several paths", groupChange(), listedRoute("", "192.0.2.1 push 16001; 192.0.2.9 push 16002/24002")},
		{"several paths, one plain", edit(pushChange(), func(c *incomingChange) {
			c.ECMPPaths = []sysribevents.ECMPPath{{NextHop: other, Labels: []uint32{16002}}}
		}), listedRoute("", "192.0.2.1; 192.0.2.9 push 16002")},
		{"one path in the group and no primary", edit(pushChange(), func(c *incomingChange) {
			c.NextHop = netip.Addr{}
			c.ECMPPaths = []sysribevents.ECMPPath{{NextHop: other, Labels: []uint32{16002}}}
		}), listedRoute(otherNextHop, "192.0.2.9 push 16002")},
		{"the same path twice, which Ze merges", edit(pushChange(16001), func(c *incomingChange) {
			c.ECMPPaths = []sysribevents.ECMPPath{{NextHop: gateway, Labels: []uint32{16001}}}
		}), listedRoute(driftNextHop, "192.0.2.1 push 16001")},
		{"several paths, one into another table", edit(pushChange(16001), func(c *incomingChange) {
			c.ECMPPaths = []sysribevents.ECMPPath{{NextHopTableID: 1001}}
		}), listedRoute("", pathWithoutGateway+"; 192.0.2.1 push 16001")},
		{"fast-reroute backup, which the kernel never gets", edit(pushChange(16001), func(c *incomingChange) {
			c.Backup = []sysribevents.ECMPPath{{NextHop: other, Labels: []uint32{16010, 24003}}}
		}), listedRoute(driftNextHop, "192.0.2.1 push 16001")},
		{"labels beside a Service SID", edit(pushChange(16001), func(c *incomingChange) {
			c.SRv6SID = netip.MustParseAddr("2001:db8:1::1")
		}), listedRoute(driftNextHop, "")},
		{"discard with a next hop and labels", edit(pushChange(16001), func(c *incomingChange) {
			c.RouteType = sysribevents.RouteTypeBlackhole
		}), listedRoute("", "")},
		{"zone of a link-local gateway", edit(pushChange(16001), func(c *incomingChange) {
			c.NextHop = netip.MustParseAddr("fe80::1%uplink")
		}), listedRoute("fe80::1", "fe80::1 push 16001")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFIBKernel(&driftRouteBackend{routes: []installedRoute{tc.kernel}})
			f.processEvent(makeSysribPayload([]incomingChange{tc.change}))

			out := f.checkDrift()

			assert.Equal(t, string(drift.StatusClean), out.Status)
			assert.Equal(t, 1, out.Checked)
			assert.Empty(t, out.Findings)
		})
	}
}
