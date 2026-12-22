//go:build linux

// Design: docs/architecture/iface/logical-name-resolution.md -- a VLAN unit's learned state lives on <entry>.<vlan-id>
// Related: dns_resolver_forward_dhcpv4_lease_linux.go -- dhcpv4LeaseScene.awaitLease
// Related: register_iface_dhcp_vlan_unit_linux.go -- the registration of this driver

package fixture

import (
	"context"
	"fmt"
	"net/netip"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// dhcpVLANParent is the parent of the VLAN unit in
// test/plugin/iface-dhcp-vlan-unit.ci.
const dhcpVLANParent = "zedvl0"

// The VLAN and the subnet of the same test. The server's address is also the
// router its leases name.
var dhcpVLANScene = dhcpv4LeaseScene{
	client:        dhcpVLANParent + ".100",
	serverAddress: netip.MustParsePrefix("198.51.100.1/24"),
}

// ifaceDHCPVLANUnit waits for the daemon's DHCP client to hold a lease on the
// VLAN, then checks that the default route of the lease leaves through the VLAN
// and that the parent carries no IPv4 address.
func ifaceDHCPVLANUnit(ctx context.Context, _ *sdk.Plugin) error {
	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	if err := dhcpVLANScene.awaitLease(runCtx); err != nil {
		return err
	}
	var routeErr error
	if !Poll(runCtx, raRDNSSAttempts, raRDNSSDelay, func() bool {
		if err := dhcpVLANDefaultRoute(); err != nil {
			routeErr = err
			return false
		}
		return true
	}) {
		return routeErr
	}

	parent, err := netlink.LinkByName(dhcpVLANParent)
	if err != nil {
		return fmt.Errorf("find %s: %w", dhcpVLANParent, err)
	}
	addrs, err := netlink.AddrList(parent, unix.AF_INET)
	if err != nil {
		return fmt.Errorf("list the addresses of %s: %w", dhcpVLANParent, err)
	}
	if len(addrs) != 0 {
		return fmt.Errorf("%s, the parent of the VLAN unit, holds %s: the lease belongs on %s alone",
			dhcpVLANParent, addrs[0].IPNet, dhcpVLANScene.client)
	}

	var tb textbuf.Buffer
	return tb.Str("OK: the DHCP lease and its default route are on ").Str(dhcpVLANScene.client).
		Str(", none on ").Str(dhcpVLANParent).Str("\n").StdErr()
}

// dhcpVLANDefaultRoute answers nil when the VLAN carries a default route
// through the router the lease names.
func dhcpVLANDefaultRoute() error {
	link, err := netlink.LinkByName(dhcpVLANScene.client)
	if err != nil {
		return fmt.Errorf("find %s: %w", dhcpVLANScene.client, err)
	}
	routes, err := netlink.RouteList(link, unix.AF_INET)
	if err != nil {
		return fmt.Errorf("list the routes of %s: %w", dhcpVLANScene.client, err)
	}
	router := dhcpVLANScene.serverAddress.Addr()
	for i := range routes {
		if dst := routes[i].Dst; dst != nil {
			if bits, _ := dst.Mask.Size(); bits != 0 {
				continue
			}
		}
		gateway, ok := netip.AddrFromSlice(routes[i].Gw.To4())
		if ok && gateway == router {
			return nil
		}
	}
	return fmt.Errorf("%s carries no default route through %s, the router of its lease",
		dhcpVLANScene.client, router)
}
