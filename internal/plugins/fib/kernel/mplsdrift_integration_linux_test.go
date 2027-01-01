//go:build integration && linux

// Design: docs/architecture/mpls/mpls-kernel.md -- the drift check of label entries and pushes against a live kernel
// Related: mplsdrift.go -- checkLabelDrift
// Related: routepaths.go -- wantedForwarding, the gateway and labels of a push
// Related: mplsentry_linux.go -- addMPLSSwap, listZeMPLSSwaps, listMPLSDevices

package fibkernel

import (
	"errors"
	"net/netip"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/drift"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: AC-4 on Linux -- each form of label entry Ze installs (swap, pop to a
// next hop, pop into the main table, pop into a VRF) reads back from the kernel as
// what Ze asked, so the drift check is clean, and a label changed, removed or added
// behind Ze is reported. The same holds for the pushes: each form of labeled route
// Ze installs is clean, and a push whose labels were changed or removed is one
// mismatch that shows both stacks.
// PREVENTS: a netlink field that reads back in another form and makes every label
// of that form drift on a healthy router.
//
// Red on the changed push when compareRoute compares the next hop alone.
func TestMPLSIntegration_DriftCheck(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		newMPLSTestbed(t, h)

		const driftVRFTable = uint32(1000)
		attrs := netlink.NewLinkAttrs()
		attrs.Name = "vrf1000"
		if addErr := h.LinkAdd(&netlink.Vrf{LinkAttrs: attrs, Table: driftVRFTable}); addErr != nil {
			if errors.Is(addErr, unix.EOPNOTSUPP) {
				t.Skip("this kernel has no VRF driver (CONFIG_NET_VRF)")
			}
			require.NoError(t, addErr)
		}
		vrf, err := h.LinkByName("vrf1000")
		require.NoError(t, err)
		require.NoError(t, h.LinkSetUp(vrf))

		f := newFIBKernel(newTestBackend(h))
		pop := mplsfibevents.Entry{Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpPop, Source: 2}
		popNextHop, popMain, popVRF := pop, pop, pop
		popNextHop.InLabel, popNextHop.NextHop = 101, mplsNextHop
		popMain.InLabel = 102
		popVRF.InLabel, popVRF.TableID = 103, driftVRFTable
		var refused error
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpSwap, InLabel: 100,
				OutLabels: []uint32{200, 300}, NextHop: mplsNextHop, Source: 2,
			}, popNextHop, popMain, popVRF},
			Acknowledge: func(err error) { refused = err },
		})
		require.NoError(t, refused)

		clean := f.checkDrift()
		assert.Equal(t, string(drift.StatusClean), clean.Status, "findings %+v, error %q", clean.Findings, clean.Error)
		assert.Equal(t, 4, clean.Checked)

		installed := mplsRoutes(t, h)
		changed := installed[100]
		changed.NewDst = &netlink.MPLSDestination{Labels: []int{201, 300}}
		require.NoError(t, h.RouteReplace(&changed))
		removed := installed[101]
		require.NoError(t, h.RouteDel(&removed))
		added := installed[102]
		label := 104
		added.MPLSDst = &label
		require.NoError(t, h.RouteAdd(&added))

		out := f.checkDrift()
		assert.Equal(t, string(drift.StatusDrifted), out.Status)
		require.Len(t, out.Findings, 3, "%+v", out.Findings)
		assert.Equal(t, "mpls label 100", out.Findings[0].Subject)
		assert.Equal(t, string(drift.KindMismatch), out.Findings[0].Kind)
		assert.Equal(t, "out-labels", out.Findings[0].Detail)
		assert.Equal(t, "mpls label 101", out.Findings[1].Subject)
		assert.Equal(t, string(drift.KindMissing), out.Findings[1].Kind)
		assert.Equal(t, "mpls label 104", out.Findings[2].Subject)
		assert.Equal(t, string(drift.KindExtra), out.Findings[2].Kind)

		// The pushes. Their findings come before the three of the labels above.
		labelFindings := out.Findings
		second := []sysribevents.ECMPPath{{NextHop: mplsBypassHop, Labels: []uint32{16002, 24002}}}
		installPushes(t, f,
			incomingChange{Prefix: netip.MustParsePrefix("10.21.0.0/24"), NextHop: mplsNextHop, Labels: []uint32{16001, 24001}},
			incomingChange{Prefix: netip.MustParsePrefix("10.22.0.0/24"), NextHop: mplsNextHop, Labels: []uint32{16001}, ECMPPaths: second},
			incomingChange{Prefix: netip.MustParsePrefix("10.23.0.0/24"), NextHop: mplsNextHop, ECMPPaths: second},
			incomingChange{Prefix: netip.MustParsePrefix("10.24.0.0/24"), NextHop: mplsNextHop, Labels: []uint32{16001}, Backup: second},
			incomingChange{Prefix: netip.MustParsePrefix("10.25.0.0/24"), NextHop: mplsNextHop},
			incomingChange{Prefix: netip.MustParsePrefix("10.26.0.0/24"), NextHop: mplsNextHop, RouteType: sysribevents.RouteTypeBlackhole},
		)
		forEachNexthopCompatMode(t, func(mode string) {
			healthy := f.checkDrift()
			assert.Equal(t, labelFindings, healthy.Findings, "nexthop_compat_mode %s", mode)
			assert.Equal(t, 4+6, healthy.Checked)
		})

		push := kernelPushRoute(t, h, "10.21.0.0/24")
		push.Encap = buildMPLSEncap([]uint32{16009, 24001})
		require.NoError(t, h.RouteReplace(&push))
		mismatch := rpc.DriftFinding{
			Subject: "10.21.0.0/24", Kind: string(drift.KindMismatch),
			Expected: "10.0.0.2 push 16001/24001", Actual: "10.0.0.2 push 16009/24001", Detail: "metric 20",
		}
		assert.Equal(t, append([]rpc.DriftFinding{mismatch}, labelFindings...), f.checkDrift().Findings)

		push.Encap = nil
		require.NoError(t, h.RouteReplace(&push))
		mismatch.Actual = "10.0.0.2"
		assert.Equal(t, append([]rpc.DriftFinding{mismatch}, labelFindings...), f.checkDrift().Findings)

		group := kernelPushRoute(t, h, "10.22.0.0/24")
		require.NoError(t, h.RouteReplace(&netlink.Route{
			Dst: group.Dst, Table: group.Table, Priority: group.Priority, Protocol: rtprotZE,
			MultiPath: []*netlink.NexthopInfo{
				{Gw: mplsNextHop.AsSlice(), Encap: buildMPLSEncap([]uint32{16001})},
				{Gw: mplsBypassHop.AsSlice(), Encap: buildMPLSEncap([]uint32{16002, 24009})},
			},
		}))
		groupMismatch := rpc.DriftFinding{
			Subject: "10.22.0.0/24", Kind: string(drift.KindMismatch),
			Expected: "10.0.0.2 push 16001; 10.0.0.5 push 16002/24002",
			Actual:   "10.0.0.2 push 16001; 10.0.0.5 push 16002/24009", Detail: "metric 20",
		}
		assert.Equal(t, append([]rpc.DriftFinding{mismatch, groupMismatch}, labelFindings...), f.checkDrift().Findings)
	})
}

// VALIDATES: on Linux, a push in IPv6, a push of IPv4 over an IPv6 next hop, and a
// group of each, read back as what Ze asked.
// PREVENTS: a permanent drift warning on a healthy router that pushes labels in IPv6
// or toward a next hop of the other family, which the kernel names in RTA_VIA.
func TestMPLSIntegration_PushDriftOverIPv6(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		addLoopback(t, h)
		createNHTestLink(t, h, "zedrift0", "192.0.2.1/24", "2001:db8:10::1/64")
		createNHTestLink(t, h, "zedrift1", "198.51.100.1/24", "2001:db8:11::1/64")

		f := newFIBKernel(newTestBackend(h))
		first := netip.MustParseAddr("2001:db8:10::2")
		second := []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("2001:db8:11::2"), Labels: []uint32{16002, 24002}}}
		installPushes(t, f,
			incomingChange{Prefix: netip.MustParsePrefix("2001:db8:20::/64"), NextHop: first, Labels: []uint32{16001}},
			incomingChange{Prefix: netip.MustParsePrefix("2001:db8:21::/64"), NextHop: first, Labels: []uint32{16001}, ECMPPaths: second},
			incomingChange{Prefix: netip.MustParsePrefix("10.21.0.0/24"), NextHop: first, Labels: []uint32{16001}},
			incomingChange{Prefix: netip.MustParsePrefix("10.22.0.0/24"), NextHop: netip.MustParseAddr("192.0.2.2"), Labels: []uint32{16001}, ECMPPaths: second},
		)
		forEachNexthopCompatMode(t, func(mode string) {
			out := f.checkDrift()
			assert.Equal(t, string(drift.StatusClean), out.Status, "nexthop_compat_mode %s: findings %+v, error %q", mode, out.Findings, out.Error)
			assert.Equal(t, 4, out.Checked)
		})
	})
}

// installPushes installs changes in the main table and fails when the kernel refuses
// one.
func installPushes(t *testing.T, f *fibKernel, changes ...incomingChange) {
	t.Helper()
	for i := range changes {
		changes[i].Action, changes[i].TableID, changes[i].Distance = routeaction.Add, mainTableID, pushDistance
	}
	f.processEvent(makeSysribPayload(changes))
	require.Empty(t, f.pendingChanges, "the kernel refused a route")
}

// forEachNexthopCompatMode runs check in both modes of the namespace: with 1, the
// default, the kernel repeats the paths of a nexthop object in the route, and with 0
// it names the object alone.
func forEachNexthopCompatMode(t *testing.T, check func(mode string)) {
	t.Helper()
	const knob = "/proc/sys/net/ipv4/nexthop_compat_mode"
	for _, mode := range []string{"0", "1"} {
		require.NoError(t, os.WriteFile(knob, []byte(mode), 0o644), "write %s", knob)
		check(mode)
	}
}

// kernelPushRoute returns Ze's route for dst as the kernel lists it.
func kernelPushRoute(t *testing.T, h *netlink.Handle, dst string) netlink.Route {
	t.Helper()
	routes, err := h.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{Protocol: rtprotZE}, netlink.RT_FILTER_PROTOCOL)
	require.NoError(t, err)
	for i := range routes {
		if routes[i].Dst != nil && routes[i].Dst.String() == dst {
			return routes[i]
		}
	}
	t.Fatalf("no route of Ze for %s in the kernel", dst)
	return netlink.Route{}
}
