// Design: docs/architecture/core-design.md -- FIB kernel route monitoring

//go:build linux

package fixture

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func fibLinkFlap(ctx context.Context, plugin *sdk.Plugin) error {
	const (
		device         = "zefibflap"
		oneHop         = "198.18.1.0/26"
		plainHop       = "198.18.2.0/26"
		twoHops        = "203.0.113.80/32"
		first          = "192.0.2.11"
		second         = "192.0.2.12"
		metric         = 7
		staticDistance = 10
	)
	link, err := netlink.LinkByName(device)
	if err != nil {
		return err
	}
	if err := sysribInstall(ctx, plugin,
		rpc.RouteInstallEntry{TableID: networkinstance.DefaultTableID, Protocol: protocolStatic, AFI: 1, SAFI: 1, Prefix: oneHop, NextHop: first, Interface: device, OnLink: true, Metric: metric},
		rpc.RouteInstallEntry{TableID: networkinstance.DefaultTableID, Protocol: protocolStatic, AFI: 1, SAFI: 1, Prefix: plainHop, NextHop: first},
		rpc.RouteInstallEntry{TableID: networkinstance.DefaultTableID, Protocol: protocolStatic, AFI: 1, SAFI: 1, Prefix: twoHops, NextHop: first, Interface: device, OnLink: true, Metric: metric,
			ECMP: []rpc.RouteNextHop{{NextHop: second, Interface: device, OnLink: true}}},
	); err != nil {
		return err
	}
	check := func() error {
		routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4,
			&netlink.Route{Protocol: netlink.RouteProtocol(rtproto.FIBKernel)}, netlink.RT_FILTER_PROTOCOL)
		if err != nil {
			return err
		}
		var single, plain, multipath []string
		for i := range routes {
			route := &routes[i]
			if route.Dst == nil {
				continue
			}
			switch route.Dst.String() {
			case oneHop:
				if route.Priority == staticDistance && route.LinkIndex == link.Attrs().Index {
					single = append(single, route.Gw.String())
				}
			case plainHop:
				if route.Priority == staticDistance && route.LinkIndex == link.Attrs().Index {
					plain = append(plain, route.Gw.String())
				}
			case twoHops:
				if route.Priority != staticDistance {
					continue
				}
				for _, hop := range route.MultiPath {
					if hop.LinkIndex != link.Attrs().Index {
						return fmt.Errorf("ECMP next hop %s uses link index %d, want %d", hop.Gw, hop.LinkIndex, link.Attrs().Index)
					}
					multipath = append(multipath, hop.Gw.String())
				}
			}
		}
		slices.Sort(multipath)
		if !slices.Equal(single, []string{first}) {
			return fmt.Errorf("kernel route %s on %s has next hops %v, want %s", oneHop, device, single, first)
		}
		if !slices.Equal(plain, []string{first}) {
			return fmt.Errorf("kernel route %s on %s has next hops %v, want %s", plainHop, device, plain, first)
		}
		if !slices.Equal(multipath, []string{first, second}) {
			return fmt.Errorf("kernel route %s on %s has next hops %v, want %s and %s", twoHops, device, multipath, first, second)
		}
		return nil
	}
	if err := waitFIBLinkRoutes(ctx, 40, check); err != nil {
		return fmt.Errorf("initial installation: %w", err)
	}
	if err := netlink.LinkSetDown(link); err != nil {
		return err
	}
	for _, prefix := range []string{oneHop, plainHop, twoHops} {
		if err := importKernel(ctx, prefix, 0); err != nil {
			return fmt.Errorf("link-down did not flush %s: %w", prefix, err)
		}
		if err := waitRIBWinner(ctx, plugin, prefix, protocolStatic); err != nil {
			return fmt.Errorf("link-down changed the selection for %s: %w", prefix, err)
		}
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return err
	}
	if err := waitFIBLinkRoutes(ctx, 180, check); err != nil {
		return fmt.Errorf("after link-up without a route announcement: %w", err)
	}
	return importSay("single-path and both ECMP next hops recovered after link-up without a route announcement")
}

func waitFIBLinkRoutes(ctx context.Context, attempts int, check func() error) error {
	var lastErr error
	Poll(ctx, attempts, 250*time.Millisecond, func() bool {
		lastErr = check()
		// refuse-by-default: guards fibLinkFlap -- the last failed check is returned to the caller.
		return lastErr == nil
	})
	return lastErr
}
