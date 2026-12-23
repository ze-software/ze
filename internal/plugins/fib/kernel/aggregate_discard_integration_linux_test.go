//go:build linux

// Design: docs/architecture/plugin/rib-storage-design.md -- the aggregate is a discard route on this router
// Related: fibwithhold_integration_linux_test.go -- startSysRIB, newWithholdBus and the wait for a kernel route
// Related: ../../../component/bgp/plugins/rib/aggregate.go -- publishAggregateRoute inserts the path this test inserts
//
// VALIDATES: the Loc-RIB path of a BGP aggregate, a discard that names the
// NEXT_HOP it advertises, becomes RTN_BLACKHOLE in the kernel beside a
// contributor that still forwards, and leaves when the path is removed.
// PREVENTS: the kernel forwarding an address no contributor covers to the
// aggregate's next hop (RFC 9774 Section 6.3).

package fibkernel

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestNetlinkIntegration_AggregateDiscardsBesideItsContributor(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		handle, err := netlink.NewHandle()
		require.NoError(t, err)
		defer handle.Close()
		addLoopback(t, handle)

		ctx, cancel := context.WithTimeout(context.Background(), withholdWait)
		defer cancel()
		bgp := redistevents.RegisterProtocol("bgp")

		bus := newWithholdBus()
		setEventBus(bus)
		writer := newFIBKernel(newTestBackend(handle))
		unsubscribe := sysribevents.BestChange.Subscribe(bus, writer.processEvent)
		defer unsubscribe()

		// An empty section withholds no protocol from the FIB.
		startSysRIB(ctx, t, bus, rpc.ConfigSection{Root: sysribRoot, Data: `{"rib":{}}`})

		const aggregate, contributor = "10.96.0.0/16", "10.96.1.0/24"
		nextHop := netip.MustParseAddr(withholdNextHop)
		routes := locrib.Default()
		routes.Insert(family.IPv4Unicast, netip.MustParsePrefix(contributor), locrib.Path{
			Source: bgp, NextHop: nextHop, AdminDistance: 20, IsBGP: true, IsEBGP: true,
		})
		routes.Insert(family.IPv4Unicast, netip.MustParsePrefix(aggregate), locrib.Path{
			Source: bgp, Instance: 1, NextHop: nextHop, AdminDistance: 200, IsBGP: true,
			RouteType: routetype.Blackhole,
		})
		t.Cleanup(func() {
			routes.Remove(family.IPv4Unicast, netip.MustParsePrefix(contributor), bgp, 0)
		})

		require.True(t, withholdProgrammed(t, handle, contributor), "the contributor never reached the kernel")
		require.True(t, withholdProgrammed(t, handle, aggregate), "the aggregate never reached the kernel")
		require.Equal(t, unix.RTN_UNICAST, kernelRouteType(t, handle, contributor), "the contributor must forward")
		require.Equal(t, unix.RTN_BLACKHOLE, kernelRouteType(t, handle, aggregate), "the aggregate must discard")

		// The kernel's own lookup is the packet's answer.
		_, err = handle.RouteGet(net.ParseIP("10.96.1.1"))
		require.NoError(t, err, "an address the contributor covers must be routed")
		_, err = handle.RouteGet(net.ParseIP("10.96.2.1"))
		require.Error(t, err, "an address no contributor covers must be discarded")

		routes.Remove(family.IPv4Unicast, netip.MustParsePrefix(aggregate), bgp, 1)
		require.Eventually(t, func() bool {
			return !withholdKernelPrefixes(t, handle)[aggregate]
		}, 10*time.Second, 100*time.Millisecond, "the discard outlived the aggregate")
	})
}

// kernelRouteType answers the RTN_ type of the ze route for prefix.
func kernelRouteType(t *testing.T, handle *netlink.Handle, prefix string) int {
	t.Helper()
	routes := zeRoutes(t, handle)
	for i := range routes {
		if routes[i].Dst == nil {
			continue
		}
		if routes[i].Dst.String() == prefix {
			return routes[i].Type
		}
	}
	t.Fatalf("the kernel holds no ze route for %s: %+v", prefix, routes)
	return 0
}
