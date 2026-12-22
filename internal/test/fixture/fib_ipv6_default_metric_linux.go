// Design: docs/architecture/core-design.md -- FIB Linux kernel administrative-distance priority
// Related: register_fib_ipv6_default_metric_linux.go -- registers the driver below

//go:build linux

package fixture

import (
	"context"
	"fmt"
	"net"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// fibIPv6DefaultMetricCoexist verifies GitHub issue #50 through the running
// daemon: an eBGP ::/0 with MED 0 installs at Linux RTA_PRIORITY 20 alongside
// an existing foreign ::/0 at metric 1024 (RA / DHCPv6 / container mgmt), wins
// kernel forwarding lookup while present, and falls back to the foreign default
// on withdrawal without raising fib-sync-failure.
func fibIPv6DefaultMetricCoexist(ctx context.Context, plugin *sdk.Plugin) error {
	const (
		device       = "zefibv6def"
		foreignGW    = "fd29:29:29::1"
		ebgpGW       = "2001:db8:253:3::1"
		probeDst     = "2001:db8:ffff::1"
		defaultPfx   = "::/0"
		foreignPrio  = 1024
		ebgpDistance = 20
	)
	link, err := netlink.LinkByName(device)
	if err != nil {
		return err
	}
	for _, cidr := range []string{"fd29:29:29::2/64", "2001:db8:253:3::2/64"} {
		addr, parseErr := netlink.ParseAddr(cidr)
		if parseErr != nil {
			return parseErr
		}
		addr.Flags = unix.IFA_F_NODAD
		if addErr := netlink.AddrAdd(link, addr); addErr != nil {
			return fmt.Errorf("add %s on %s: %w", cidr, device, addErr)
		}
	}

	_, defaultCIDR, err := net.ParseCIDR(defaultPfx)
	if err != nil {
		return err
	}
	foreignRoute := &netlink.Route{
		Dst:       defaultCIDR,
		Gw:        net.ParseIP(foreignGW),
		LinkIndex: link.Attrs().Index,
		Protocol:  unix.RTPROT_RA,
		Priority:  foreignPrio,
		Table:     unix.RT_TABLE_MAIN,
	}
	if err := netlink.RouteAdd(foreignRoute); err != nil {
		return fmt.Errorf("install foreign default route: %w", err)
	}

	ebgpEntry := rpc.RouteInstallEntry{
		TableID:  networkinstance.DefaultTableID,
		Protocol: protocolBGP,
		AFI:      2,
		SAFI:     1,
		Prefix:   defaultPfx,
		NextHop:  ebgpGW,
		IsBGP:    true,
		IsEBGP:   true,
		Metric:   0,
	}
	if err := sysribInstall(ctx, plugin, ebgpEntry); err != nil {
		return err
	}

	checkCoexist := func() error {
		routes, listErr := netlink.RouteListFiltered(netlink.FAMILY_V6,
			&netlink.Route{Dst: defaultCIDR, Table: unix.RT_TABLE_MAIN},
			netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE)
		if listErr != nil {
			return listErr
		}
		haveZe, haveForeign := false, false
		for i := range routes {
			r := &routes[i]
			if r.Protocol == netlink.RouteProtocol(rtproto.FIBKernel) && r.Priority == ebgpDistance && r.Gw.Equal(net.ParseIP(ebgpGW)) {
				haveZe = true
			}
			if r.Protocol == unix.RTPROT_RA && r.Priority == foreignPrio && r.Gw.Equal(net.ParseIP(foreignGW)) {
				haveForeign = true
			}
		}
		if !haveZe {
			return fmt.Errorf("missing Ze eBGP default (proto 250 metric %d via %s); got %+v",
				ebgpDistance, ebgpGW, routes)
		}
		if !haveForeign {
			return fmt.Errorf("missing foreign default (proto ra metric %d via %s); got %+v",
				foreignPrio, foreignGW, routes)
		}
		got, getErr := netlink.RouteGet(net.ParseIP(probeDst))
		if getErr != nil {
			return fmt.Errorf("route get %s: %w", probeDst, getErr)
		}
		if len(got) == 0 {
			return fmt.Errorf("kernel returned no route for %s", probeDst)
		}
		if !got[0].Gw.Equal(net.ParseIP(ebgpGW)) {
			return fmt.Errorf("kernel selected %+v for %s, want eBGP gateway %s", got, probeDst, ebgpGW)
		}
		return nil
	}
	if err := waitFIBLinkRoutes(ctx, 40, checkCoexist); err != nil {
		return fmt.Errorf("eBGP ::/0 coexistence: %w", err)
	}

	if err := sysribRemove(ctx, plugin, ebgpEntry); err != nil {
		return err
	}

	checkFallback := func() error {
		routes, listErr := netlink.RouteListFiltered(netlink.FAMILY_V6,
			&netlink.Route{Dst: defaultCIDR, Table: unix.RT_TABLE_MAIN},
			netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE)
		if listErr != nil {
			return listErr
		}
		for i := range routes {
			if routes[i].Protocol == netlink.RouteProtocol(rtproto.FIBKernel) {
				return fmt.Errorf("ze ::/0 still present after withdraw: %+v", routes[i])
			}
		}
		got, getErr := netlink.RouteGet(net.ParseIP(probeDst))
		if getErr != nil {
			return fmt.Errorf("route get %s after withdraw: %w", probeDst, getErr)
		}
		if len(got) == 0 {
			return fmt.Errorf("kernel returned no route for %s after withdraw", probeDst)
		}
		if !got[0].Gw.Equal(net.ParseIP(foreignGW)) {
			return fmt.Errorf("kernel selected %+v after withdraw, want foreign gateway %s", got, foreignGW)
		}
		return nil
	}
	if err := waitFIBLinkRoutes(ctx, 40, checkFallback); err != nil {
		return fmt.Errorf("eBGP ::/0 withdraw fallback: %w", err)
	}

	return importSay("eBGP ::/0 installed at metric 20 beside foreign metric 1024 default, won forwarding, and fell back on withdraw")
}
