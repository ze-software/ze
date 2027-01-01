// Design: docs/features/interfaces.md -- Kernel routing-table readback
// Overview: ifacenetlink.go -- package hub
// Related: neighbor_linux.go -- sibling OS read (ARP/ND)
// Related: show_linux.go -- sibling OS read (interfaces)
// Detail: route_instance_linux.go -- what the kernel is asked for each network instance

//go:build linux

package ifacenetlink

import (
	"fmt"
	"net/netip"
	"strconv"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// Well-known Linux rtm_protocol values that map to readable names. Any
// other protocol number is rendered as its decimal string so operators
// still see the disambiguating tag.
//
// Every key is a named RTPROT_* constant, never a hand-written number: the
// number belongs to linux/rtnetlink.h, and golang.org/x/sys/unix is the
// vendored copy of it. Two hand-written keys were wrong until 2026-08-11 --
// 42 was named "ra" where it is RTPROT_BABEL, and 193 was named "babel" where
// the header allocates 193 to nothing -- so a kernel accept_ra default route
// printed as "9" and a Babel route printed as "ra". golang.org/x/sys/unix
// names every value this map needs, so no key here has to be typed.
//
// Ze's own producer IDs are not here. protocolName asks rtproto first.
// enumeration: exempt (these are the kernel's RTPROTO names from golang.org/x/sys/unix, not plugin names)
var rtProtoNames = map[int]string{
	unix.RTPROT_UNSPEC:   "unspec",
	unix.RTPROT_REDIRECT: "redirect",
	unix.RTPROT_KERNEL:   "kernel",
	unix.RTPROT_BOOT:     "boot",
	unix.RTPROT_RA:       "ra", // kernel accept_ra default routes
	unix.RTPROT_STATIC:   "static",
	unix.RTPROT_ZEBRA:    "zebra", // legacy Quagga
	unix.RTPROT_BIRD:     "bird",  // a peer Ze runs interop tests against
	unix.RTPROT_DHCP:     "dhcp",
	unix.RTPROT_BABEL:    "babel",
	// Routing daemons: the header puts these five in 186..192, and Ze's own
	// rtproto IDs sit at 250..253 above them.
	unix.RTPROT_BGP:   "bgp",
	unix.RTPROT_ISIS:  "isis",
	unix.RTPROT_OSPF:  "ospf",
	unix.RTPROT_RIP:   "rip",
	unix.RTPROT_EIGRP: "eigrp",
}

// ListKernelRoutes returns up to `limit` routes of a network instance, from the
// main table for the default one (netlink route RTM_GETROUTE across all families). filterPrefix (when
// non-empty) restricts the output to the single CIDR match on the
// Destination field -- use "default" to match the 0.0.0.0/0 / ::/0
// entries. An empty filter returns every route. limit == 0 means
// unbounded; positive values stop populating the Go-side slice once
// reached so a full-DFZ dump does not produce a gigabytes-sized
// allocation downstream.
//
// Connected routes (no Gw, proto=kernel) are returned with an empty
// NextHop and the egress device filled in; the operator distinguishes
// them by protocol=kernel.
func (b *netlinkBackend) ListKernelRoutes(instance networkinstance.Ref, filterPrefix string, limit int) ([]iface.KernelRoute, error) {
	routes, err := listInstanceRoutes(instance)
	if err != nil {
		return nil, fmt.Errorf("iface: route list: %w", err)
	}

	// Build index->name map for device resolution.
	links, lerr := listLinks()
	if lerr != nil {
		return nil, fmt.Errorf("iface: link list: %w", lerr)
	}
	idxName := make(map[int]string, len(links))
	for _, l := range links {
		idxName[l.Attrs().Index] = l.Attrs().Name
	}

	// Cap the allocation capacity against the caller's limit so a
	// full-DFZ dump does not allocate a 1M-entry backing array on the
	// way to returning 100k rows. Zero means "no cap".
	capHint := len(routes)
	if limit > 0 && limit < capHint {
		capHint = limit
	}
	wantDefault := filterPrefix == "default"
	result := make([]iface.KernelRoute, 0, capHint)
	for i := range routes {
		if limit > 0 && len(result) >= limit {
			break
		}
		dst := routes[i].Dst
		destStr := "default"
		if dst != nil {
			destStr = dst.String()
		}

		if filterPrefix != "" {
			if wantDefault {
				if dst != nil {
					continue
				}
			} else if destStr != filterPrefix {
				continue
			}
		}

		fam := "ipv4" //nolint:goconst // AFI label; see ifacenetlink.go for siblings
		if dst != nil && dst.IP.To4() == nil {
			fam = "ipv6" //nolint:goconst // AFI label; see ifacenetlink.go for siblings
		} else if dst == nil && routes[i].Gw != nil && routes[i].Gw.To4() == nil {
			fam = "ipv6" //nolint:goconst // AFI label; see ifacenetlink.go for siblings
		}
		// A route with no destination and no gateway shows its family in the message alone.
		// The unreachable default route of an instance is one.
		if !instance.IsDefault() && dst == nil && routes[i].Gw == nil && routes[i].Family == netlink.FAMILY_V6 {
			fam = "ipv6" //nolint:goconst // AFI label; see ifacenetlink.go for siblings
		}

		entry := iface.KernelRoute{
			Destination: destStr,
			Device:      idxName[routes[i].LinkIndex],
			Protocol:    protocolName(int(routes[i].Protocol)),
			Metric:      routes[i].Priority,
			Family:      fam,
		}
		if routes[i].Gw != nil {
			entry.NextHop = routes[i].Gw.String()
		}
		if routes[i].Src != nil {
			entry.Source = routes[i].Src.String()
		}
		result = append(result, entry)
	}
	return result, nil
}

// RouteLookup performs a longest-prefix-match lookup for the given
// destination IP in a network instance using netlink RouteGet.
//
// The next hop and the interface are those of the path the kernel picked for
// dest. The prefix, the protocol and the metric are those of the route it matched
// (describeMatch), because the answer about a path does not carry them.
func (b *netlinkBackend) RouteLookup(instance networkinstance.Ref, dest netip.Addr) (map[string]any, error) {
	routes, err := routesTo(instance, dest)
	if err != nil {
		return nil, fmt.Errorf("route lookup: %w", err)
	}
	if len(routes) == 0 {
		if !instance.IsDefault() {
			return nil, noRouteInInstance(instance, dest)
		}
		return nil, fmt.Errorf("route lookup: no route to %s", dest)
	}
	r := &routes[0]
	describeMatch(r, instance, dest)

	result := map[string]any{
		"destination": dest.String(),
	}
	if r.Dst != nil {
		prefix, ok := netip.AddrFromSlice(r.Dst.IP)
		if ok {
			// netlink writes the IPv4 default route with a 16-byte address.
			if dest.Is4() {
				prefix = prefix.Unmap()
			}
			ones, _ := r.Dst.Mask.Size()
			result["prefix"] = netip.PrefixFrom(prefix, ones).String()
		}
	} else {
		if dest.Is4() {
			result["prefix"] = "0.0.0.0/0"
		} else {
			result["prefix"] = "::/0"
		}
	}
	if r.Gw != nil {
		gw, ok := netip.AddrFromSlice(r.Gw)
		if ok {
			result["next-hop"] = gw.String()
		}
	}
	if r.LinkIndex > 0 {
		link, linkErr := netlink.LinkByIndex(r.LinkIndex)
		if linkErr == nil {
			result["interface"] = link.Attrs().Name
		}
	}
	result["protocol"] = protocolName(int(r.Protocol))
	result["metric"] = r.Priority
	result["table"] = r.Table

	return result, nil
}

// describeMatch gives path, the path the kernel picked for dest, the prefix, the
// protocol and the metric of the route it belongs to. The kernel answers a plain
// lookup with the path alone: a prefix that covers dest and nothing else, and for
// IPv4 no protocol (RTPROT_UNSPEC, rt_fill_info in net/ipv4/route.c).
//
// A kernel that cannot name the matched route leaves path as it is, and its
// protocol then reads "unspec" for IPv4: a reader is told that the owner is not
// known, never a wrong one.
func describeMatch(path *netlink.Route, instance networkinstance.Ref, dest netip.Addr) {
	matched, err := matchedRoute(instance, dest)
	if err != nil {
		logger().Warn("iface: the kernel did not name the route that matches an address; the lookup answers its path alone",
			"address", dest.String(), "network-instance", instance.Name(), "err", err, "code", iface.CodeDoctorIfaceStateUnread)
		return
	}
	path.Dst = matched.Dst
	path.Protocol = matched.Protocol
	path.Priority = matched.Priority
}

// AddressIsLocal reports whether dest is an address this box terminates. The
// kernel classifies a route to an address the box owns as RTN_LOCAL (it resolves
// in the local routing table); a forwarded destination resolves as RTN_UNICAST via
// a gateway or connected route. Used to route DDoS mitigation (INPUT vs FORWARD).
// A destination with no route is reported not-local (remote is the fail-safe), and so is
// one that an unreachable, prohibit or blackhole route covers: neither is a failed read.
// A named network instance holds the routes to its own addresses in its own table.
func (b *netlinkBackend) AddressIsLocal(instance networkinstance.Ref, dest netip.Addr) (bool, error) {
	routes, err := routesTo(instance, dest)
	if endsWithoutPath(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("address-is-local lookup for %s: %w", dest, err)
	}
	if len(routes) == 0 {
		return false, nil
	}
	return routes[0].Type == unix.RTN_LOCAL, nil
}

func protocolName(p int) string {
	if name, ok := rtproto.Name(p); ok {
		return name
	}
	if name, ok := rtProtoNames[p]; ok {
		return name
	}
	return strconv.Itoa(p)
}
