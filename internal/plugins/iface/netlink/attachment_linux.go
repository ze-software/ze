// Design: docs/architecture/bgp/interface-event-reactions.md -- how a session learns whether its peer is behind a gateway
// Overview: ifacenetlink.go -- package hub
// Related: register_attachment_linux.go -- installs readKernelAttachment

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"
	"net"
	"net/netip"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/network"
)

// errPathNoInterface is the answer for a route with a path the kernel does not
// describe (routeAttachment).
var errPathNoInterface = errors.New("the kernel named no interface for one of its paths")

// routeGetter is netlink.RouteGetWithOptions, or a test's stand-in for it.
type routeGetter func(remote net.IP, options *netlink.RouteGetOptions) ([]netlink.Route, error)

// readKernelAttachment is the network.AttachmentReader this package registers.
// It asks the kernel which route a connection from local to remote takes,
// whichever interface backend is active, because BGP's connections go through
// the kernel.
func readKernelAttachment(local, remote netip.Addr) (network.RemoteRoute, error) {
	remote = remote.Unmap().WithZone("")
	return askAttachment(remote, attachmentOptions(local, remote), netlink.RouteGetWithOptions, linkName)
}

// askAttachment asks for the whole matched route. When the kernel leaves a path of
// it without an interface, it asks once more, for the one path the kernel picks for
// this remote, and judges the remote on that path alone. A kernel that leaves the
// interface out does so for every lookup of the matched route (routeAttachment), so
// without the second question the caller would repeat the first one for ever.
func askAttachment(remote netip.Addr, options *netlink.RouteGetOptions, get routeGetter, deviceName func(int) (string, error)) (network.RemoteRoute, error) {
	routes, err := get(remote.AsSlice(), options)
	if err != nil {
		return network.RemoteRoute{}, fmt.Errorf("route to %s: %w", remote, err)
	}
	matched, err := routeAttachment(remote, routes, deviceName)
	if !errors.Is(err, errPathNoInterface) {
		return matched, err
	}
	picked := *options
	picked.FIBMatch = false
	routes, err = get(remote.AsSlice(), &picked)
	if err != nil {
		return network.RemoteRoute{}, fmt.Errorf("route to %s: %w", remote, err)
	}
	return routeAttachment(remote, routes, deviceName)
}

// attachmentOptions asks for the whole matched route (RTM_F_FIB_MATCH): without
// it the kernel answers the one path it picked, and a remote reached over several
// is judged on that path alone. The source address is the session's own, because
// a policy rule can send that source through another table.
func attachmentOptions(local, remote netip.Addr) *netlink.RouteGetOptions {
	options := &netlink.RouteGetOptions{FIBMatch: true}
	local = local.Unmap().WithZone("")
	if !local.IsValid() {
		return options
	}
	if local.IsUnspecified() {
		return options
	}
	if local.Is4() == remote.Is4() {
		options.SrcAddr = local.AsSlice()
	}
	return options
}

// linkName answers the name of the interface with this index.
func linkName(index int) (string, error) {
	link, err := netlink.LinkByIndex(index)
	if err != nil {
		return "", fmt.Errorf("interface %d: %w", index, err)
	}
	return link.Attrs().Name, nil
}

// routeAttachment reads the kernel's answer for remote. One path that reaches
// remote without another router is enough to put it on a link of this host.
// deviceName names the interface of a path by its index.
func routeAttachment(remote netip.Addr, routes []netlink.Route, deviceName func(int) (string, error)) (network.RemoteRoute, error) {
	if len(routes) == 0 {
		return network.RemoteRoute{}, fmt.Errorf("route to %s: the kernel answered no route", remote)
	}
	var gateways []network.LinkLocalGateway
	ambiguous := false
	for i := range routes {
		route := &routes[i]
		paths := route.MultiPath
		if len(paths) == 0 {
			paths = []*netlink.NexthopInfo{{LinkIndex: route.LinkIndex, Gw: route.Gw, Via: route.Via}}
		}
		for _, path := range paths {
			if path.LinkIndex == 0 {
				// The kernel leaves out the interface and the gateway of a route that
				// uses a nexthop object when net.ipv4.nexthop_compat_mode is 0. Read
				// as a path with no gateway, it would put the remote on a link.
				return network.RemoteRoute{}, fmt.Errorf("route to %s: %w", remote, errPathNoInterface)
			}
			gateway, err := pathGateway(path)
			if err != nil {
				return network.RemoteRoute{}, fmt.Errorf("route to %s: %w", remote, err)
			}
			if onLinkGateway(remote, gateway) {
				return network.RemoteRoute{Attachment: network.AttachmentOnLink}, nil
			}
			if isIPv6LinkLocal(gateway) {
				device, err := deviceName(path.LinkIndex)
				if err != nil {
					return network.RemoteRoute{}, fmt.Errorf("route to %s: %w", remote, err)
				}
				gateways = append(gateways, network.LinkLocalGateway{Address: gateway, Device: device})
				continue
			}
			if gateway.Is4() != remote.Is4() {
				ambiguous = true
			}
		}
	}
	if ambiguous {
		return network.RemoteRoute{Attachment: network.AttachmentAmbiguous}, nil
	}
	if len(gateways) > 0 {
		return network.RemoteRoute{Attachment: network.AttachmentLinkLocalGateway, Gateways: gateways}, nil
	}
	return network.RemoteRoute{Attachment: network.AttachmentGateway}, nil
}

// pathGateway answers the next router of path, or the invalid address when the
// path names none. An IPv4 route names an IPv6 gateway in Via, any other in Gw.
func pathGateway(path *netlink.NexthopInfo) (netip.Addr, error) {
	gw := path.Gw
	if via, ok := path.Via.(*netlink.Via); ok {
		gw = via.Addr
	}
	if len(gw) == 0 {
		return netip.Addr{}, nil
	}
	gateway, ok := netip.AddrFromSlice(gw)
	if !ok {
		return netip.Addr{}, fmt.Errorf("a gateway of %d octets", len(gw))
	}
	return gateway.Unmap(), nil
}

// isIPv6LinkLocal reports whether gateway is in fe80::/10. An IPv4 gateway in
// 169.254.0.0/16 is a router like any other: no next hop is compared with it.
func isIPv6LinkLocal(gateway netip.Addr) bool {
	return gateway.Is6() && gateway.IsLinkLocalUnicast()
}

// onLinkGateway reports whether a path with this gateway needs no other router to
// reach remote: it names none, or it names remote itself, the form an on-link
// route to an unnumbered peer takes.
func onLinkGateway(remote, gateway netip.Addr) bool {
	if !gateway.IsValid() {
		return true
	}
	if gateway.IsUnspecified() {
		return true
	}
	return gateway == remote
}
