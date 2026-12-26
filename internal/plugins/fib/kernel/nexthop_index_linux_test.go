//go:build linux

// Design: docs/architecture/fib/README.md -- the device of a kernel route
// Related: nexthop_linux.go -- buildRichRoute and buildNexthopInfo, under test

package fibkernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/sysrib/events"
)

// outsideIfaceBackend gives its interface an index of its own, as VPP does, and
// knows the Linux device that stands for it.
type outsideIfaceBackend struct {
	zoneIfaceBackend
	linux int
}

func (b *outsideIfaceBackend) LinuxControlDevice(int) (iface.LinuxControlDevice, error) {
	return iface.LinuxControlDevice{Name: "ze-fib-outside-linux", Index: b.linux}, nil
}

// VALIDATES: each next hop of a kernel route names the Linux device of its interface when the
// interface backend is not Linux.
// PREVENTS: "network is unreachable" for each route that "fib kernel" adds beside "fib vpp",
// because the route named the device that has VPP's number, such as the loopback.
//
// MUTATION: call iface.ResolveIndex in buildRichRoute or in buildNexthopInfo.
func TestKernelRouteNamesTheLinuxDevice(t *testing.T) {
	const backendName, port = "fib-outside-test", "ze-fib-outside"
	require.NoError(t, iface.RegisterBackend(backendName, func() (iface.Backend, error) {
		return &outsideIfaceBackend{zoneIfaceBackend: zoneIfaceBackend{name: port, index: 1}, linux: 23}, nil
	}))
	require.NoError(t, iface.LoadBackend(backendName))
	t.Cleanup(func() { require.NoError(t, iface.CloseBackend()) })

	hop := netip.MustParseAddr("192.0.2.9")
	one := RichRoute{Prefix: netip.MustParsePrefix("198.51.100.0/24"), NextHop: hop, Interface: port}
	route, err := buildRichRoute(one)
	require.NoError(t, err)
	require.Equal(t, 23, route.LinkIndex)

	several := one
	several.ECMPPaths = []events.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.10"), Interface: port}}
	route, err = buildRichRoute(several)
	require.NoError(t, err)
	require.Len(t, route.MultiPath, 2)
	for _, member := range route.MultiPath {
		require.Equal(t, 23, member.LinkIndex)
	}
}
