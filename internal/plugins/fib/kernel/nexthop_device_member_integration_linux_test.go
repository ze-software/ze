//go:build integration && linux

// Design: docs/architecture/core-design.md -- Linux nexthop objects and ECMP groups
// Related: nexthop_object_linux.go -- buildOneMemberSpec, toMemberKey
// Related: nexthop_device_member_linux_test.go -- the family of each member, without a kernel

package fibkernel

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: Linux accepts a shared route when one or more of its members have
// no gateway: two interfaces, an interface beside a gateway, and two other
// tables, for IPv4 and for IPv6. A writer that starts again recognizes the
// members it reads back: a second route over them uses the same group, and no
// nexthop object is left when both routes go.
// PREVENTS: the whole route refused with "Invalid address family", and members
// created twice after a restart because the key read back is not the key sent.
func TestKernelECMPWithoutGatewaySurvivesARestart(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	gateway4 := netip.MustParseAddr("198.18.83.1")
	gateway6 := netip.MustParseAddr("fe80::2")
	devices := incomingChange{
		Interface: "ze-scope0", Weight: 3,
		ECMPPaths: []events.ECMPPath{{Interface: "ze-scope1", Weight: 7}},
	}
	tables := incomingChange{NextHopTableID: 1001, ECMPPaths: []events.ECMPPath{{NextHopTableID: 1002}}}
	beside := func(gateway netip.Addr) incomingChange {
		return incomingChange{
			NextHop: gateway, Interface: "ze-scope0",
			ECMPPaths: []events.ECMPPath{{Interface: "ze-scope1"}},
		}
	}
	const first4, second4 = "198.18.250.0/24", "198.18.251.0/24"
	const first6, second6 = "2001:db8:250::/48", "2001:db8:251::/48"
	for _, tc := range []struct {
		name          string
		first, second string
		family        uint8
		shape         incomingChange
	}{
		{"IPv4 interfaces", first4, second4, unix.AF_INET, devices},
		{"IPv6 interfaces", first6, second6, unix.AF_INET6, devices},
		{"IPv4 gateway and interface", first4, second4, unix.AF_INET, beside(gateway4)},
		{"IPv6 gateway and interface", first6, second6, unix.AF_INET6, beside(gateway6)},
		{"IPv4 tables", first4, second4, unix.AF_INET, tables},
		{"IPv6 tables", first6, second6, unix.AF_INET6, tables},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withScopeBackend(t, func(backend *netlinkBackend, h *netlink.Handle, _ [2]int) {
				if tc.shape.NextHopTableID != 0 {
					requireNextTableKernel(t, backend, tc.first)
				}
				report.ResetForTest()
				defer report.ResetForTest()
				ops := &rawNexthopNetlinkOps{}
				change := func(action routeaction.Action, prefix string) []incomingChange {
					out := tc.shape
					out.Action, out.TableID, out.Distance = action, mainTableID, 20
					out.Prefix, out.RouteType = netip.MustParsePrefix(prefix), events.RouteTypeUnicast
					return []incomingChange{out}
				}
				groupOf := func(prefix string) uint32 {
					ids, err := ops.DumpRouteNexthopIDs()
					require.NoError(t, err)
					return ids[routeNHSlot{prefix: prefix, table: mainTableID, priority: 20}]
				}

				newFIBKernel(backend).processEvent(makeSysribPayload(change(routeaction.Add, tc.first)))
				require.Empty(t, report.Errors(0), "Linux must accept the shared route")
				group := groupOf(tc.first)
				require.NotZero(t, group)
				dumped, err := ops.DumpNexthops()
				require.NoError(t, err)
				require.Len(t, zeNexthopsFromDump(dumped), 3, "two members and their group")
				for _, nh := range zeNexthopsFromDump(dumped) {
					if len(nh.group) > 0 {
						continue
					}
					assert.Equal(t, tc.family, nh.family)
				}

				again := newFIBKernel(&netlinkBackend{handle: h})
				stale := again.startupSweep()
				again.processEvent(makeSysribPayload(change(routeaction.Add, tc.second)))
				assert.Equal(t, group, groupOf(tc.second), "the members read back must be recognized")
				again.processEvent(makeSysribPayload(change(routeaction.Add, tc.first)))
				again.sweepStale(stale)
				require.Empty(t, report.Errors(0))
				assert.Equal(t, group, groupOf(tc.first))

				again.processEvent(makeSysribPayload(change(routeaction.Withdraw, tc.first)))
				again.processEvent(makeSysribPayload(change(routeaction.Withdraw, tc.second)))
				dumped, err = ops.DumpNexthops()
				require.NoError(t, err)
				assert.Empty(t, zeNexthopsFromDump(dumped), "no member may outlive its routes")
			})
		})
	}
}

// requireNextTableKernel skips the test on a kernel without
// CONFIG_LWTUNNEL_NEXT_TABLE. A route to one table uses no nexthop object, so
// its refusal is the kernel's and not the one of a member. Linux answers EINVAL
// for an encapsulation it does not know, and EOPNOTSUPP for one built without.
func requireNextTableKernel(t *testing.T, backend *netlinkBackend, prefix string) {
	t.Helper()
	single := RichRoute{
		Prefix: netip.MustParsePrefix(prefix), TableID: mainTableID, Distance: 20,
		RouteType: events.RouteTypeUnicast, NextHopTableID: 1001,
	}
	err := backend.addRichRoute(single)
	if errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EINVAL) {
		t.Skipf("requires CONFIG_LWTUNNEL_NEXT_TABLE, which Ze's own kernel has: %v", err)
	}
	require.NoError(t, err)
	_, err = backend.delRichRoute(single.Prefix, single.TableID)
	require.NoError(t, err)
}
