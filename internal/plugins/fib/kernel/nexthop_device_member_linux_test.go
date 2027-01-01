//go:build linux

// Design: docs/architecture/core-design.md -- Linux nexthop objects and ECMP groups
// Related: nexthop_object_linux.go -- buildOneMemberSpec, under test
// Related: nexthop_device_member_integration_linux_test.go -- the same routes on a real kernel

package fibkernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/sysrib/events"
)

// VALIDATES: an ECMP member with no gateway names the address family of its
// route, and a member with a gateway keeps the family of that gateway. Each
// route goes through addRichRoute to a kernel that refuses a member with no
// family, as Linux does.
// PREVENTS: "invalid argument" for every route shared by interfaces or tables
// that have no gateway, which left the route out of the kernel.
//
// MUTATION: leave family at AF_UNSPEC in buildOneMemberSpec.
func TestECMPMemberWithoutGatewayNamesItsFamily(t *testing.T) {
	withStubbedLoopbackIndex(t)
	const backendName, port = "fib-device-member-test", "uplink"
	require.NoError(t, iface.RegisterBackend(backendName, func() (iface.Backend, error) {
		return &outsideIfaceBackend{name: port, index: 1, linux: 23}, nil
	}))
	require.NoError(t, iface.LoadBackend(backendName))
	t.Cleanup(func() { require.NoError(t, iface.CloseBackend()) })

	gateway4 := netip.MustParseAddr("192.0.2.1")
	gateway6 := netip.MustParseAddr("2001:db8::1")
	for _, tc := range []struct {
		name   string
		route  RichRoute
		device uint8 // the family of each member with no gateway
		via    uint8 // the family of the member with a gateway, 0 for none
	}{
		{
			name:   "IPv4 route, device and gateway",
			route:  RichRoute{Prefix: netip.MustParsePrefix("198.51.100.0/24"), Interface: port, ECMPPaths: []events.ECMPPath{{NextHop: gateway4}}},
			device: unix.AF_INET, via: unix.AF_INET,
		},
		{
			name:   "IPv4 route, device and IPv6 gateway",
			route:  RichRoute{Prefix: netip.MustParsePrefix("198.51.100.0/24"), Interface: port, ECMPPaths: []events.ECMPPath{{NextHop: gateway6}}},
			device: unix.AF_INET, via: unix.AF_INET6,
		},
		{
			name:   "IPv6 route, device and gateway",
			route:  RichRoute{Prefix: netip.MustParsePrefix("2001:db8:100::/48"), Interface: port, ECMPPaths: []events.ECMPPath{{NextHop: gateway6}}},
			device: unix.AF_INET6, via: unix.AF_INET6,
		},
		{
			name:   "IPv4 route, two tables",
			route:  RichRoute{Prefix: netip.MustParsePrefix("198.51.100.0/24"), NextHopTableID: 1001, ECMPPaths: []events.ECMPPath{{NextHopTableID: 1002}}},
			device: unix.AF_INET,
		},
		{
			name:   "IPv6 route, two tables",
			route:  RichRoute{Prefix: netip.MustParsePrefix("2001:db8:100::/48"), NextHopTableID: 1001, ECMPPaths: []events.ECMPPath{{NextHopTableID: 1002}}},
			device: unix.AF_INET6,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newFakeNexthopKernel()
			backend, _ := newFakeNHBackend(k)
			tc.route.TableID = mainTableID
			require.NoError(t, backend.addRichRoute(tc.route))

			dumped, err := k.DumpNexthops()
			require.NoError(t, err)
			require.Len(t, dumped, 3, "two members and their group")
			for _, nh := range dumped {
				if len(nh.group) > 0 {
					continue
				}
				if nh.gateway.IsValid() {
					assert.Equal(t, tc.via, nh.family, "member through %s", nh.gateway)
					continue
				}
				assert.Equal(t, tc.device, nh.family, "member with no gateway")
			}
			assert.Len(t, k.routes, 1, "the route must reach the kernel")
		})
	}
}
