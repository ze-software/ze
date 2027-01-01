//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- what the drift check reads of the labels of a push
// Related: backend_linux.go -- listedForwarding
// Related: nexthop_object_linux.go -- nexthopForwarding
// Related: mplsdrift_integration_linux_test.go -- the same readings from a live kernel

package fibkernel

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/kernelcap"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the gateway and labels of a listed route are read from each attribute
// the kernel can name them in: RTA_GATEWAY or RTA_VIA, on the route or on each path
// of RTA_MULTIPATH. An encapsulation that is not MPLS has no label.
// PREVENTS: a push over another address family, or with several paths, read as a
// route with no next hop.
func TestListedForwarding(t *testing.T) {
	viaIPv6 := &netlink.Via{AddrFamily: unix.AF_INET6, Addr: net.ParseIP("fe80::1")}
	viaIPv4 := &netlink.Via{AddrFamily: unix.AF_INET, Addr: net.IPv4(192, 0, 2, 1).To4()}
	gateway := net.IPv4(192, 0, 2, 1).To4()
	push := buildMPLSEncap([]uint32{16001, 24001})
	for _, tc := range []struct {
		name    string
		route   netlink.Route
		nextHop string
		paths   string
	}{
		{"plain", netlink.Route{Gw: gateway}, "192.0.2.1", ""},
		{"no gateway", netlink.Route{LinkIndex: 1}, "", ""},
		{"push", netlink.Route{Gw: gateway, Encap: push}, "192.0.2.1", "192.0.2.1 push 16001/24001"},
		{"push out of a device", netlink.Route{LinkIndex: 2, Encap: push}, "", "push 16001/24001"},
		{"push of IPv4 over IPv6", netlink.Route{Via: viaIPv6, Encap: push}, "fe80::1", "fe80::1 push 16001/24001"},
		{"push of IPv6 over IPv4", netlink.Route{Via: viaIPv4, Encap: push}, "192.0.2.1", "192.0.2.1 push 16001/24001"},
		{"plain over IPv6", netlink.Route{Via: viaIPv6}, "fe80::1", ""},
		{"SRv6", netlink.Route{Gw: gateway, Encap: buildSEG6Encap(netip.MustParseAddr("2001:db8:1::1"))}, "192.0.2.1", ""},
		{"several paths", netlink.Route{MultiPath: []*netlink.NexthopInfo{
			{Via: viaIPv6, Encap: push}, {Gw: gateway}, {LinkIndex: 1},
		}}, "", "no gateway; 192.0.2.1; fe80::1 push 16001/24001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nextHop, paths := listedForwarding(&tc.route)
			assert.Equal(t, tc.nextHop, nextHop)
			assert.Equal(t, tc.paths, paths)
		})
	}
}

// VALIDATES: every form of route the Linux backend writes reads back as what Ze
// wants, the request built by the backend itself: direct routes, and groups of
// nexthop objects, whose route names no gateway and no label of its own here, as
// with net.ipv4.nexthop_compat_mode 0. A label changed in a member object, and a
// member the kernel no longer lists, is one mismatch.
// PREVENTS: wantedForwarding and the route builder drifting apart, and a label lost
// inside a nexthop object passing for a right one.
func TestDriftReadsBackWhatTheBackendWrites(t *testing.T) {
	setMPLSTable(t, kernelcap.Result{State: kernelcap.StatePresent})
	withStubbedLoopbackIndex(t, 1)
	kernel := newFakeNexthopKernel()
	backend, _ := newFakeNHBackend(kernel)
	f := newFIBKernel(backend)

	first, second := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	linkLocal, sid := netip.MustParseAddr("fe80::1"), netip.MustParseAddr("2001:db8:1::1")
	labeled := []sysribevents.ECMPPath{{NextHop: second, Labels: []uint32{16002, 24002}}}
	changes := []incomingChange{
		{NextHop: first, Labels: []uint32{16001, 24001}},
		{NextHop: first},
		{NextHop: linkLocal, OnLink: true, Labels: []uint32{16001}},
		{NextHop: first, RouteType: sysribevents.RouteTypeBlackhole, Labels: []uint32{16001}},
		{NextHop: first, Labels: []uint32{16001}, Backup: labeled},
		{NextHop: linkLocal, SRv6SID: sid, Labels: []uint32{16001}},
		{NextHopTableID: 1001},
		{ECMPPaths: labeled},
		{NextHop: second, Labels: []uint32{16002, 24002}, ECMPPaths: labeled},
		{NextHop: first, ECMPPaths: labeled},
		{NextHop: first, Labels: []uint32{16001}, ECMPPaths: []sysribevents.ECMPPath{{NextHop: linkLocal}, {NextHopTableID: 1001}}},
		{NextHop: linkLocal, SRv6SID: sid, ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("fe80::2"), Labels: []uint32{16002}}}},
	}
	for i := range changes {
		changes[i].Action, changes[i].TableID, changes[i].Distance = routeaction.Add, mainTableID, pushDistance
		changes[i].Prefix = netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 20, byte(i), 0}), 24)
	}
	overIPv4 := changes[0]
	overIPv4.Prefix = netip.MustParsePrefix("2001:db8:20::/64")
	changes = append(changes, overIPv4)
	f.processEvent(makeSysribPayload(changes))
	require.Empty(t, f.pendingChanges, "the backend refused a route")

	clean := f.checkDrift()
	assert.Equal(t, string(drift.StatusClean), clean.Status, "findings %+v, error %q", clean.Findings, clean.Error)
	assert.Equal(t, len(changes), clean.Checked)

	// The route of changes[9] is the only one whose group holds this member beside
	// the plain first path.
	var member uint32
	for id, object := range kernel.nexthops {
		if object.gateway == second {
			member = id
		}
	}
	require.NotZero(t, member)
	changed := kernel.nexthops[member]
	encoded, err := buildMPLSEncap([]uint32{16009}).Encode()
	require.NoError(t, err)
	original := changed
	changed.encapBytes = string(encoded)
	kernel.nexthops[member] = changed
	mismatch := rpc.DriftFinding{
		Subject: changes[9].Prefix.String(), Kind: string(drift.KindMismatch),
		Expected: "192.0.2.1; 192.0.2.2 push 16002/24002", Actual: "192.0.2.1; 192.0.2.2 push 16009", Detail: "metric 20",
	}
	assert.Equal(t, []rpc.DriftFinding{mismatch}, f.checkDrift().Findings)

	original.encapType, original.encapBytes = 0, ""
	kernel.nexthops[member] = original
	mismatch.Actual = "192.0.2.1; 192.0.2.2"
	assert.Equal(t, []rpc.DriftFinding{mismatch}, f.checkDrift().Findings)

	delete(kernel.nexthops, member)
	mismatch.Actual = "192.0.2.1; " + pathUnreadable
	assert.Equal(t, []rpc.DriftFinding{mismatch}, f.checkDrift().Findings)
}
