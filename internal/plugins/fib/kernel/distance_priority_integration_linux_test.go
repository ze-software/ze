//go:build integration && linux

// Design: docs/architecture/core-design.md -- FIB Linux kernel administrative-distance priority
// Related: nexthop_linux.go -- buildRichRoute
// Related: richroute.go -- routePriority

package fibkernel

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	_ "github.com/ze-software/ze/internal/plugins/iface/netlink"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: An eBGP IPv6 default route with MED 0 installed through locrib,
// sysrib, and fib-kernel lands at RTA_PRIORITY 20, coexists with an existing
// foreign IPv6 default at metric 1024 (RA / DHCPv6 / container mgmt), wins
// forwarding while present, and falls back to the foreign default on withdraw.
// PREVENTS: GitHub issue #50 -- IPv6 BGP default route rejected with EEXIST
// ("file exists") when Linux already holds ::/0 at metric 1024.
func TestNetlinkIntegration_IPv6BGPDefaultCoexistsWithMetric1024Default(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		addLoopback(t, h)

		link := &netlink.Dummy{Name: "ze-v6def0"}
		require.NoError(t, h.LinkAdd(link))
		require.NoError(t, h.LinkSetUp(link))
		for _, cidr := range []string{"fd29:29:29::2/64", "2001:db8:253:3::2/64"} {
			addr, parseErr := netlink.ParseAddr(cidr)
			require.NoError(t, parseErr)
			addr.Flags = unix.IFA_F_NODAD
			err = h.AddrAdd(link, addr)
			if errors.Is(err, unix.EAFNOSUPPORT) || errors.Is(err, unix.EACCES) {
				t.Skipf("requires enabled IPv6 on %s: %v", link.Name, err)
			}
			require.NoError(t, err)
		}
		require.NoError(t, iface.LoadBackend("kernel"))
		t.Cleanup(func() { require.NoError(t, iface.CloseBackend()) })

		// Foreign system default route at metric 1024 (RA / DHCPv6 / container mgmt).
		_, defaultCIDR, err := net.ParseCIDR("::/0")
		require.NoError(t, err)
		foreignDefault := &netlink.Route{
			Dst:      defaultCIDR,
			Gw:       net.ParseIP("fd29:29:29::1"),
			Protocol: unix.RTPROT_RA,
			Priority: 1024,
			Table:    unix.RT_TABLE_MAIN,
		}
		require.NoError(t, h.RouteAdd(foreignDefault))

		ctx, cancel := context.WithTimeout(context.Background(), withholdWait)
		defer cancel()
		bus := newWithholdBus()
		setEventBus(bus)
		writer := newFIBKernel(newTestBackend(h))
		pending := make(chan *sysribevents.BestChangeBatch, 16)
		unsubscribe := sysribevents.BestChange.Subscribe(bus, func(batch *sysribevents.BestChangeBatch) {
			select {
			case pending <- batch:
			case <-ctx.Done():
			}
		})
		defer unsubscribe()
		startSysRIB(ctx, t, bus, rpc.ConfigSection{Root: sysribRoot, Data: "{}"})

		apply := func(prefix netip.Prefix, action routeaction.Action) {
			t.Helper()
			for {
				select {
				case batch := <-pending:
					wire, marshalErr := json.Marshal(batch)
					require.NoError(t, marshalErr)
					var received sysribevents.BestChangeBatch
					require.NoError(t, json.Unmarshal(wire, &received))
					writer.processEvent(&received)
					for _, change := range received.Changes {
						if change.Prefix == prefix && change.Action == action {
							return
						}
					}
				case <-ctx.Done():
					t.Fatalf("no %s for %s reached fib-kernel: %v", action, prefix, ctx.Err())
				}
			}
		}

		routes := locrib.Default()
		require.NotNil(t, routes)
		bgpProto := redistevents.RegisterProtocol("bgp")
		v6Default := netip.MustParsePrefix("::/0")
		t.Cleanup(func() {
			routes.Remove(family.IPv6Unicast, v6Default, bgpProto, 0)
		})

		routes.Insert(family.IPv6Unicast, v6Default, locrib.Path{
			Source:  bgpProto,
			NextHop: netip.MustParseAddr("2001:db8:253:3::1"),
			IsBGP:   true,
			IsEBGP:  true,
			Metric:  0,
		})
		apply(v6Default, routeaction.Add)

		assert.Equal(t, 0, syncFailuresFor("::/0"), "eBGP ::/0 must install without EEXIST fib-sync-failure")

		listed, err := h.RouteListFiltered(netlink.FAMILY_V6,
			&netlink.Route{Dst: defaultCIDR, Table: unix.RT_TABLE_MAIN},
			netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE)
		require.NoError(t, err)
		require.Len(t, listed, 2, "both Ze eBGP (metric 20) and foreign (metric 1024) defaults must coexist: %+v", listed)

		// Both gateways sit in ze-v6def0's connected subnets, so the kernel
		// resolves either default over that dummy, never over lo.
		selected := requireForwardsVia(t, h, "2001:db8:ffff::1", "::/0", "2001:db8:253:3::1", link.Name, rtprotZE)
		assert.Equal(t, 20, selected.Priority, "eBGP default must install at administrative distance 20")

		routes.Remove(family.IPv6Unicast, v6Default, bgpProto, 0)
		apply(v6Default, routeaction.Withdraw)

		fallback := requireForwardsVia(t, h, "2001:db8:ffff::1", "::/0", "fd29:29:29::1", link.Name, unix.RTPROT_RA)
		assert.Equal(t, 1024, fallback.Priority, "withdrawing eBGP default must leave foreign metric-1024 default intact")
	})
}

// VALIDATES: An eBGP IPv4 default route with MED 0 installs at RTA_PRIORITY 20
// alongside a pre-existing foreign IPv4 default at metric 0 without EEXIST.
// PREVENTS: IPv4 BGP default routes colliding with a container or host default
// route sitting at metric 0.
func TestNetlinkIntegration_IPv4BGPDefaultCoexistsWithMetric0Default(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		addLoopback(t, h)

		_, defaultCIDR, err := net.ParseCIDR("0.0.0.0/0")
		require.NoError(t, err)
		foreignDefault := &netlink.Route{
			Dst:      defaultCIDR,
			Gw:       net.ParseIP("127.0.0.2"),
			Protocol: unix.RTPROT_BOOT,
			Priority: 0,
			Table:    unix.RT_TABLE_MAIN,
		}
		require.NoError(t, h.RouteAdd(foreignDefault))

		writer := newFIBKernel(newTestBackend(h))
		writer.processEvent(makeSysribPayload([]incomingChange{{
			Action:   routeaction.Add,
			TableID:  mainTableID,
			Prefix:   netip.MustParsePrefix("0.0.0.0/0"),
			NextHop:  netip.MustParseAddr("127.0.0.1"),
			Protocol: "bgp",
			Distance: 20,
			Metric:   0,
		}}))

		assert.Equal(t, 0, syncFailuresFor("0.0.0.0/0"), "eBGP 0.0.0.0/0 must install without EEXIST fib-sync-failure")

		listed, err := h.RouteListFiltered(netlink.FAMILY_V4,
			&netlink.Route{Dst: defaultCIDR, Table: unix.RT_TABLE_MAIN},
			netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE)
		require.NoError(t, err)
		require.Len(t, listed, 2, "both foreign (metric 0) and Ze eBGP (metric 20) defaults must coexist: %+v", listed)

		zeInstalled := zeRoutes(t, h)
		require.Len(t, zeInstalled, 1)
		assert.Equal(t, 20, zeInstalled[0].Priority)
	})
}
