//go:build linux

// Design: docs/architecture/gtsm.md -- a link-local peer and the link it is on
// Overview: route_linux.go -- the route step, which finds, resolves and writes the route of a peer
//
// A link-local address is another neighbor on each link, so two peers can have
// one address on two interfaces, and each needs a host route on its own. The zone
// of the peer's address names that interface.
//
// The kernel holds such routes side by side. Linux v6.12 fib6_add_rt2node
// (net/ipv6/ip6_fib.c) takes two routes with one prefix and one metric when the
// request has no NLM_F_EXCL and the devices differ, and it makes a multipath route
// only of routes with a gateway. rt6_score_route (net/ipv6/route.c) then refuses
// a route of another interface to a link-local address, so each packet takes the
// route of its own link.

package gtsm

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The kernel questions this file asks. They are vars so a test can stand in the
// links of a machine.
var (
	kernelLinks    = net.Interfaces
	routeResolveOn = func(dst net.IP, link int) ([]netlink.Route, error) {
		return netlink.RouteGetWithOptions(dst, &netlink.RouteGetOptions{OifIndex: link})
	}
)

// noLinkError says that a link-local peer is on no interface of this kernel, so
// the kernel holds no route to it: it removes the routes of an interface together
// with the interface.
type noLinkError struct{ reason string }

func (e *noLinkError) Error() string { return e.reason }

// routeKey tells one GTSM host route from another. link is the interface of a
// link-local destination. Any other destination has one route, and link is then 0.
type routeKey struct {
	addr netip.Addr
	link int
}

// linkScoped reports whether addr is another neighbor on each link.
func linkScoped(addr netip.Addr) bool { return addr.Is6() && addr.IsLinkLocalUnicast() }

// peerKey answers the key of the route to a peer, or a noLinkError.
func peerKey(addr netip.Addr) (routeKey, error) {
	key := routeKey{addr: addr.WithZone("")}
	if !linkScoped(addr) {
		return key, nil
	}
	link, err := peerLink(addr)
	key.link = link
	return key, err
}

// heldKey answers the key of a route the kernel holds to addr.
func heldKey(addr netip.Addr, route *netlink.Route) routeKey {
	key := routeKey{addr: addr}
	if linkScoped(addr) {
		key.link = route.LinkIndex
	}
	return key
}

// peerLink answers the index of the interface that the zone of a link-local
// address names, or a noLinkError. The zone is the kernel's name of the interface,
// not a name of Ze's configuration, because the socket of the session takes it
// so. As there, a name is preferred to a number.
func peerLink(addr netip.Addr) (int, error) {
	zone := addr.Zone()
	var tb textbuf.Buffer
	if zone == "" {
		tb.Addr(addr).Str(" names no interface, and a link-local address is another neighbor on each one; write the interface after it, as in ").
			Addr(addr).Str("%eth0")
		return 0, &noLinkError{reason: tb.String()}
	}
	links, err := kernelLinks()
	if err != nil {
		return 0, fmt.Errorf("list the interfaces: %w", err)
	}
	for i := range links {
		if links[i].Name == zone {
			return links[i].Index, nil
		}
	}
	if number, err := strconv.Atoi(zone); err == nil {
		for i := range links {
			if links[i].Index == number {
				return number, nil
			}
		}
	}
	tb.Str("the kernel has no interface ").Str(zone)
	return 0, &noLinkError{reason: tb.String()}
}

// onLink answers a link-local address with the name of the interface as its zone,
// or a noLinkError.
func onLink(addr netip.Addr, link int) (netip.Addr, error) {
	links, err := kernelLinks()
	if err != nil {
		return netip.Addr{}, fmt.Errorf("list the interfaces: %w", err)
	}
	for i := range links {
		if links[i].Index == link {
			return addr.WithZone(links[i].Name), nil
		}
	}
	var tb textbuf.Buffer
	tb.Str("the kernel has no interface with the index ").Int(int64(link))
	return netip.Addr{}, &noLinkError{reason: tb.String()}
}

// peerOnLink answers a link-local address with the name of its interface as the
// zone. A firewall rule matches that name, and a zone can also be an index. Any
// other address comes back as it is, and so does a zone that is no number: a rule
// can name an interface that does not exist yet. The address comes back unchanged
// with an error when it has no zone, or when no interface has the index.
func peerOnLink(addr netip.Addr) (netip.Addr, error) {
	if !linkScoped(addr) {
		return addr, nil
	}
	if zone := addr.Zone(); zone != "" {
		// refuse-by-default: guards publishFilter -- the zone is a name already, and a rule matches a name
		if _, err := strconv.Atoi(zone); err != nil {
			return addr, nil //nolint:nilerr // the zone is a name, which is the answer
		}
	}
	link, err := peerLink(addr)
	if err != nil {
		return addr, err
	}
	named, err := onLink(addr, link)
	if err != nil {
		return addr, err
	}
	return named, nil
}

// leaving answers the addresses whose GTSM routes go when the peer at addr leaves
// wanted: addr itself, and for a link-local address each route to it, on another
// interface, that no peer of wanted has. An interface that got another name keeps its
// routes, and addr has the old name, which now finds no route or that of another
// interface. The zone of each address added is the name the interface has now.
//
// A peer of wanted whose interface is not there can itself have such a route, under
// the old name. No route is added then: its session can still run over it. The route
// goes when that peer leaves.
func (o *ownRoutes) leaving(addr netip.Addr, wanted []Peer) ([]netip.Addr, error) {
	leaving := []netip.Addr{addr}
	if !linkScoped(addr) {
		return leaving, nil
	}
	held, err := o.family(addr)
	if err != nil {
		return leaving, fmt.Errorf("list routes for %s: %w", addr, err)
	}
	bare := addr.WithZone("")
	kept := make(map[int]bool)
	for _, p := range wanted {
		if p.HopLimit == 0 {
			continue
		}
		if p.Addr.WithZone("") != bare {
			continue
		}
		if p.Addr.Zone() == "" {
			continue // A peer that names no interface never has a route.
		}
		key, err := peerKey(p.Addr)
		if isNoLink(err) {
			return leaving, nil
		}
		if err != nil {
			return leaving, err
		}
		kept[key.link] = true
	}
	for key := range held.byKey {
		if key.addr != bare {
			continue
		}
		if kept[key.link] {
			continue
		}
		renamed, err := onLink(bare, key.link)
		if isNoLink(err) {
			continue // The interface went away since the read, and its routes with it.
		}
		if err != nil {
			return leaving, err
		}
		if renamed != addr {
			leaving = append(leaving, renamed)
		}
	}
	return leaving, nil
}

// resolvePeer asks the kernel for the route to a peer in the default instance.
// The question for a link-local peer names its interface: without it the kernel
// answers with any interface that has link-local addresses.
func resolvePeer(addr netip.Addr) ([]netlink.Route, error) {
	return resolvePeerInInstance(addr, "")
}

// resolvePeerInInstance asks the kernel for the route to addr inside vrfDevice
// (empty for the default instance). For a link-local peer the lookup names the
// peer's enslaved port; for a non-link-local peer inside a named VRF it passes
// the VRF device's ifindex as OifIndex so Linux evaluates the l3mdev rule and
// resolves in that VRF's routing table.
func resolvePeerInInstance(addr netip.Addr, vrfDevice string) ([]netlink.Route, error) {
	dst := net.IP(addr.AsSlice())
	if linkScoped(addr) {
		link, err := peerLink(addr)
		if err != nil {
			return nil, err
		}
		return routeResolveOn(dst, link)
	}
	if vrfDevice == "" {
		return routeResolve(dst)
	}
	vrfIdx, err := deviceIndex(vrfDevice)
	if err != nil {
		return nil, err
	}
	return routeResolveOn(dst, vrfIdx)
}

// deviceIndex answers the kernel link index of the named device (such as a VRF
// device), or a noLinkError when no interface of that name exists.
func deviceIndex(name string) (int, error) {
	links, err := kernelLinks()
	if err != nil {
		return 0, fmt.Errorf("list the interfaces: %w", err)
	}
	for i := range links {
		if links[i].Name == name {
			return links[i].Index, nil
		}
	}
	var tb textbuf.Buffer
	tb.Str("the kernel has no interface ").Str(name)
	return 0, &noLinkError{reason: tb.String()}
}

// besideOtherLinks reports whether the kernel holds a route beside one with the
// same prefix and metric on another interface. A gateway excludes it: the two
// would become one multipath route.
func besideOtherLinks(route *netlink.Route) bool {
	return route.Gw == nil && route.Dst.IP.IsLinkLocalUnicast()
}

// isNoLink reports whether err says that the peer is on no interface.
func isNoLink(err error) bool {
	_, ok := errors.AsType[*noLinkError](err)
	return ok
}
