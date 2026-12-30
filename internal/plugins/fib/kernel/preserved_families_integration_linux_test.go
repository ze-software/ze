//go:build linux

// Related: register.go -- preservedFamilies
// Related: aggregate_discard_integration_linux_test.go -- the same way to a kernel route

package fibkernel

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Goal: fib-kernel declares a family only when its routes really outlive a run.
// Method: one writer runs with its default configuration, programs a route of each
// declared family through the system RIB and stops. The start of a second writer
// then looks for each route in the kernel.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-12, R-13.
// PREVENTS: a Forwarding State bit for a family whose routes are gone. A family
// that is added to the declaration fails here until it has a route to prove it.
func TestKernelPlaneDeclaresOnlyFamiliesItKeeps(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	prefixes := map[family.Family]string{
		family.IPv4Unicast: "10.97.0.0/16",
		family.IPv6Unicast: "2001:db8:97::/48",
	}
	withNetNS(t, func() {
		handle, err := netlink.NewHandle()
		require.NoError(t, err)
		defer handle.Close()
		addLoopback(t, handle)
		ctx, cancel := context.WithTimeout(context.Background(), withholdWait)
		defer cancel()

		bus := newWithholdBus()
		setEventBus(bus)
		first := newFIBKernel(newTestBackend(handle))
		defaults, err := parseFIBConfig(nil)
		require.NoError(t, err)
		runCtx, stopFirst := context.WithCancel(context.Background())
		ready, stopped := make(chan error, 1), make(chan struct{})
		go func() {
			defer close(stopped)
			first.run(runCtx, defaults.FlushOnStop, ready)
		}()
		defer func() {
			stopFirst()
			<-stopped
		}()
		require.NoError(t, <-ready)
		startSysRIB(ctx, t, bus, rpc.ConfigSection{Root: sysribRoot, Data: `{"rib":{}}`})

		bgp := redistevents.RegisterProtocol("bgp")
		routes := locrib.Default()
		for _, fam := range preservedFamilies {
			require.Contains(t, prefixes, fam, "a declared family needs a route in this test")
			prefix := netip.MustParsePrefix(prefixes[fam])
			routes.Insert(fam, prefix, locrib.Path{Source: bgp, AdminDistance: 20, IsBGP: true, RouteType: routetype.Blackhole})
			t.Cleanup(func() { routes.Remove(fam, prefix, bgp, 0) })
		}
		inKernel := func() bool {
			found := newFIBKernel(newTestBackend(handle)).startupSweep()
			for _, fam := range preservedFamilies {
				if _, ok := found[routeKey{prefix: prefixes[fam], table: networkinstance.DefaultTableID}]; !ok {
					return false
				}
			}
			return true
		}
		require.Eventually(t, inKernel, 10*time.Second, 100*time.Millisecond, "the first run programs every family")

		stopFirst()
		<-stopped
		require.True(t, inKernel(), "the next run finds the routes of every declared family")
	})
}
