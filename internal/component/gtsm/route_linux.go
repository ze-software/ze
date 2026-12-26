//go:build linux

// Design: docs/architecture/gtsm.md -- per-peer RTAX_HOPLIMIT host routes
// Design: standards/rfc/short/rfc5082.md -- the transmit half of the related-message rule
// Overview: gtsm.go -- SetPeers, which calls into this file first
// Detail: link_local_linux.go -- the interface of a link-local peer, which its route is on
//
// RFC 5082 Section 3: "The TTL field in all IP packets used for transmission
// of messages associated with GTSM-enabled protocol sessions MUST be set to
// 255. This also applies to the related ICMP error handling messages."
//
// A protocol socket's IP_TTL does not reach an ICMP error the kernel generates
// on its own: that error is built by the per-namespace ICMP socket, whose
// unicast TTL is unset, so the kernel falls through to the route. Linux
// 7.2 ip_select_ttl (net/ipv4/ip_output.c) reads ip4_dst_hoplimit, which
// answers with the RTAX_HOPLIMIT metric of the route when the route carries
// one and with net.ipv4.ip_default_ttl when it does not. ip6_dst_hoplimit is
// the same answer for IPv6.
//
// So the metric is what ze installs, on a host route to the peer, and only to
// the peer. A sysctl would raise the TTL of every locally generated packet on
// the box, including those of sessions that asked for no GTSM.

package gtsm

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The netlink calls this file makes, with routesAt below. They are vars so a
// test can drive the reconcile without a kernel; the tagged proofs use the real
// ones.
var (
	routeAdd     = addRoute
	routeDel     = netlink.RouteDel
	routeResolve = netlink.RouteGet
	// routeList answers with Ze's GTSM routes in the main table. The filter
	// keeps every other route out of memory: a router can hold a full table. The
	// table can change during the read, and the read is then done again.
	routeList = func(family int) ([]netlink.Route, error) {
		return routeListInTable(family, unix.RT_TABLE_MAIN)
	}
	// routeListInTable answers with Ze's GTSM routes in one kernel routing table.
	routeListInTable = func(family int, tableID uint32) ([]netlink.Route, error) {
		return nldump.Complete(func() ([]netlink.Route, error) {
			return netlink.RouteListFiltered(family,
				&netlink.Route{Table: int(tableID), Protocol: netlink.RouteProtocol(rtproto.GTSM)},
				netlink.RT_FILTER_TABLE|netlink.RT_FILTER_PROTOCOL)
		})
	}
)

// listRoutesForTable reads Ze's GTSM routes in tableID, preserving the
// routeList test seam for RT_TABLE_MAIN.
func listRoutesForTable(family int, tableID uint32) ([]netlink.Route, error) {
	if tableID == unix.RT_TABLE_MAIN {
		return routeList(family)
	}
	return routeListInTable(family, tableID)
}

// interfaceAddrs answers every address of every interface, in both families. It is
// a var for the reason routeList is.
var interfaceAddrs = func() ([]netlink.Addr, error) {
	return nldump.Complete(func() ([]netlink.Addr, error) {
		return netlink.AddrList(nil, netlink.FAMILY_ALL)
	})
}

// routesAt answers every route of the main table to one destination, whoever
// owns it. It is a var for the reason routeList is.
var routesAt = func(dst *net.IPNet) ([]netlink.Route, error) {
	return routesAtInTable(dst, unix.RT_TABLE_MAIN)
}

// routesAtInTable answers every route of tableID to one destination, whoever
// owns it.
var routesAtInTable = func(dst *net.IPNet, tableID uint32) ([]netlink.Route, error) {
	family := unix.AF_INET6
	if dst.IP.To4() != nil {
		family = unix.AF_INET
	}
	return nldump.Complete(func() ([]netlink.Route, error) {
		return netlink.RouteListFiltered(family, &netlink.Route{Dst: dst, Table: int(tableID)},
			netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE)
	})
}

func routesAtForTable(dst *net.IPNet, tableID uint32) ([]netlink.Route, error) {
	if tableID == unix.RT_TABLE_MAIN {
		return routesAt(dst)
	}
	return routesAtInTable(dst, tableID)
}

// ownRoutes is what the kernel held of Ze's GTSM host routes in one routing
// table when a route step first asked. Each family is read once, because the
// kernel answers with its whole table. A new value belongs to one step, or to
// one question of the doctor. Not safe for concurrent use.
type ownRoutes struct {
	tableID   uint32
	vrfDevice string
	v4, v6    familyRoutes
	// addrs is every interface address, read once, and only when an unchanged
	// peer has its route (followsItsSubnet).
	addrs     []netlink.Addr
	addrsErr  error
	addrsRead bool
}

func (o *ownRoutes) effectiveTableID() uint32 {
	if o.tableID == 0 {
		return unix.RT_TABLE_MAIN
	}
	return o.tableID
}

type familyRoutes struct {
	read  bool
	byKey map[routeKey][]netlink.Route
	err   error
}

// of answers every GTSM route to addr, the one the kernel prefers first. It is
// the one place that finds them, for the install, the withdrawal and the
// doctor. It reads the table and does not ask how the kernel reaches the peer: a
// policy rule can send that question to another table, whose answer says
// nothing about these routes.
//
// The routes of a link-local peer are those of its own interface. A route to the
// same address on another interface belongs to another peer.
func (o *ownRoutes) of(addr netip.Addr) ([]netlink.Route, error) {
	held, err := o.family(addr)
	if err != nil {
		return nil, fmt.Errorf("list routes for %s: %w", addr, err)
	}
	key, err := peerKey(addr)
	if isNoLink(err) {
		// The kernel removed the routes of the interface with it. An interface that got
		// another name keeps them, and the withdrawal finds them (leaving).
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list routes for %s: %w", addr, err)
	}
	return held.byKey[key], nil
}

// forget drops the routes to addr, once they were withdrawn.
func (o *ownRoutes) forget(addr netip.Addr) {
	held, err := o.family(addr)
	if err != nil {
		return
	}
	if key, err := peerKey(addr); err == nil {
		delete(held.byKey, key)
	}
}

func (o *ownRoutes) family(addr netip.Addr) (*familyRoutes, error) {
	number, held := unix.AF_INET, &o.v4
	if addr.Is6() {
		number, held = unix.AF_INET6, &o.v6
	}
	if held.read {
		return held, held.err
	}
	held.read = true
	tableID := o.effectiveTableID()
	routes, err := listRoutesForTable(number, tableID)
	if err != nil {
		held.err = err
		return held, err
	}
	held.byKey = make(map[routeKey][]netlink.Route, len(routes))
	for i := range routes {
		if dst, ok := ownRouteAddrInTable(&routes[i], tableID); ok {
			key := heldKey(dst, &routes[i])
			held.byKey[key] = append(held.byKey[key], routes[i])
		}
	}
	return held, nil
}

// install puts one GTSM route to the peer in the kernel, in place of every one it
// holds. When that fails after a route was withdrawn, that route goes back: it
// carried the hop limit until now, and the peer would have none until the next
// publication. The error is answered all the same, so that one tries again.
func (o *ownRoutes) install(p Peer) error {
	own, err := o.of(p.Addr)
	if err != nil {
		return err
	}
	tableID := o.effectiveTableID()
	var used *netlink.Route
	for i := range own {
		deleted, err := deleteRoute(p.Addr, &own[i])
		if err != nil {
			return putRouteBackInTable(p.Addr, used, err, tableID)
		}
		if deleted && used == nil {
			used = &own[i]
		}
	}
	if err := installHopLimitRouteInTable(p, tableID, o.vrfDevice); err != nil {
		return putRouteBackInTable(p.Addr, used, err, tableID)
	}
	return nil
}

// putRouteBack writes a withdrawn GTSM route again in the main table and
// answers cause, with the error of the write when the kernel refused that too.
// A nil route is a peer that had none.
func putRouteBack(addr netip.Addr, withdrawn *netlink.Route, cause error) error {
	return putRouteBackInTable(addr, withdrawn, cause, unix.RT_TABLE_MAIN)
}

func putRouteBackInTable(addr netip.Addr, withdrawn *netlink.Route, cause error, tableID uint32) error {
	if withdrawn == nil {
		return cause
	}
	// Built again from what Ze sets on a route: the kernel also answers its own
	// state in one it lists, such as the flags of a link that is down.
	route := hostRouteInTable(addr, tableID)
	route.LinkIndex = withdrawn.LinkIndex
	route.Gw = withdrawn.Gw
	route.Hoplimit = withdrawn.Hoplimit
	route.Scope = withdrawn.Scope
	if err := routeAdd(&route); err != nil {
		return errors.Join(cause, fmt.Errorf("put the earlier host route to %s back: %w", addr, err))
	}
	return cause
}

// withdraw removes every GTSM route to the address.
//
// It deletes the routes the kernel HOLDS rather than one rebuilt from the
// peer: an IPv4 delete is matched on the scope as well as the destination, and
// a rebuilt route knows the scope only by re-deriving how the peer is reached.
// A route ze installed link-scoped then survived a delete that named the
// default scope, and the peer kept a metric its configuration no longer asked
// for.
//
// Only a route carrying ze's GTSM protocol is a candidate, so a host route for
// the same address that another producer installed is never removed. A missing
// route is not an error: the reconcile is reached after a restart that never
// installed one, and after an operator removed it by hand.
func (o *ownRoutes) withdraw(addr netip.Addr) error {
	own, err := o.of(addr)
	if err != nil {
		return err
	}
	for i := range own {
		if _, err := deleteRoute(addr, &own[i]); err != nil {
			return err
		}
	}
	o.forget(addr)
	return nil
}

// carries reports whether the kernel holds exactly one GTSM route to the peer,
// with the hop limit the peer asks for. A second one can only be a leftover, and
// a route without the metric gives a related ICMP error the default TTL.
func (o *ownRoutes) carries(p Peer) (bool, error) {
	own, err := o.of(p.Addr)
	if err != nil {
		return false, err
	}
	return len(own) == 1 && own[0].Hoplimit == int(p.HopLimit), nil
}

// settle leaves the kernel with the peer's route. unchanged says that an earlier
// step wrote it and nothing changed for the peer: it then keeps the route it has,
// unless the kernel lost it or it does not go to the interface of the peer's
// subnet. A kernel that does not answer is no reason to withdraw it.
func (o *ownRoutes) settle(p Peer, unchanged bool) error {
	if !unchanged {
		return o.install(p)
	}
	carried, err := o.carries(p)
	// refuse-by-default: guards applyHopLimitRoutes -- an unread table is no reason to write the route again
	if err != nil {
		return nil //nolint:nilerr // The route was written, and an unread table says nothing against it.
	}
	if carried && o.followsItsSubnet(p.Addr) {
		return nil
	}
	return o.install(p)
}

// followsItsSubnet answers false for a peer in the subnet of an interface when its
// GTSM route does not go straight to such an interface. Either the subnet moved to
// another interface, or the route has a gateway: the interface was down when the
// peer was resolved, and the kernel answered with a less specific route, such as
// the default one. It answers true whenever it cannot tell, so no route goes
// without a reason: a peer that no address covers is behind a gateway or on a link
// without addresses, and every link has the subnet of an IPv6 link-local peer. An
// IPv4 link-local address (169.254.0.0/16) is in the subnet of the interfaces that
// have an address there, and has one route, as any other IPv4 address.
//
// A route that is right all the same, such as a host route of the operator that
// overrides the subnet, is resolved to the same next hop again.
func (o *ownRoutes) followsItsSubnet(addr netip.Addr) bool {
	if linkScoped(addr) {
		return true
	}
	own, err := o.of(addr)
	// refuse-by-default: guards applyHopLimitRoutes -- the route stays while the table cannot be read
	if err != nil {
		return true
	}
	if len(own) != 1 {
		return true
	}
	if !o.addrsRead {
		o.addrsRead = true
		o.addrs, o.addrsErr = interfaceAddrs()
	}
	if o.addrsErr != nil {
		return true
	}
	direct := own[0].Gw == nil
	covered := false
	for i := range o.addrs {
		if !coversAddr(&o.addrs[i], addr) {
			continue
		}
		covered = true
		if direct && o.addrs[i].LinkIndex == own[0].LinkIndex {
			return true
		}
	}
	return !covered
}

// coversAddr reports whether addr is in the subnet of an interface address. The
// far end of a point-to-point address counts.
func coversAddr(held *netlink.Addr, addr netip.Addr) bool {
	ip := net.IP(addr.AsSlice())
	if held.IPNet != nil && held.IPNet.Contains(ip) {
		return true
	}
	return held.Peer != nil && held.Peer.Contains(ip)
}

// ownRouteAddr answers the address of a GTSM host route in the main table, and
// false for any other route.
func ownRouteAddr(route *netlink.Route) (netip.Addr, bool) {
	return ownRouteAddrInTable(route, unix.RT_TABLE_MAIN)
}

// ownRouteAddrInTable answers the address of a GTSM host route in tableID, and
// false for any other route.
func ownRouteAddrInTable(route *netlink.Route, tableID uint32) (netip.Addr, bool) {
	if route.Protocol != netlink.RouteProtocol(rtproto.GTSM) {
		return netip.Addr{}, false
	}
	if route.Table != int(tableID) {
		return netip.Addr{}, false
	}
	if route.Dst == nil {
		return netip.Addr{}, false
	}
	if ones, bits := route.Dst.Mask.Size(); ones != bits {
		return netip.Addr{}, false
	}
	addr, ok := netip.AddrFromSlice(route.Dst.IP)
	return addr.Unmap(), ok
}

// applyHopLimitRoutes installs a host route for every peer in wanted that asks
// for an outgoing hop limit, and removes the route of every peer in previous
// for which wanted asks for none: the peer is gone, or it has no hop limit now.
// The route to a link-local peer goes also when its interface got another name since
// (leaving).
// A route the kernel does not give up is named in a routesLeftError, so the
// caller can withdraw it again. A peer that got no route is named in a
// routesMissingError.
//
// A peer that previous holds unchanged keeps the route it has. It is resolved
// again only when the kernel does not hold that route, or when the route does not
// go to the interface of the peer's subnet (settle), so the caller MUST leave a
// peer whose install failed out of previous.
// Two peers with one address, on two ports, are settled once: a second install
// would take away the route the first one wrote.
//
// A peer whose route cannot be installed does not stop the reconcile: every
// other peer still gets its route, and the error returned names each one that
// did not. The peer's address is often unreachable at the moment the config
// is applied, because the interface carrying it has not come up yet, so the
// caller (SetPeers) reports the error rather than refusing the configuration,
// and retries the route on the next reconcile. The error text names the peer
// so an operator can see which half of GTSM is missing meanwhile.
func applyHopLimitRoutes(wanted, previous []Peer) error {
	return applyHopLimitRoutesInTable(unix.RT_TABLE_MAIN, "", wanted, previous)
}

// applyHopLimitRoutesInTable reconciles GTSM host routes in tableID (resolving
// non-link-local next hops through vrfDevice when non-empty).
func applyHopLimitRoutesInTable(tableID uint32, vrfDevice string, wanted, previous []Peer) error {
	kernel := ownRoutes{tableID: tableID, vrfDevice: vrfDevice}
	var leftErrs, missingErrs []error
	var left, missing []Peer
	for _, p := range previous {
		if p.HopLimit == 0 {
			continue // no route was installed for it
		}
		if wantsRoute(wanted, p.Addr) {
			continue
		}
		addrs, err := kernel.leaving(p.Addr, wanted)
		if err != nil {
			leftErrs = append(leftErrs, err)
			left = append(left, p)
			continue
		}
		for _, addr := range addrs {
			err := kernel.withdraw(addr)
			if err == nil {
				continue
			}
			leftErrs = append(leftErrs, err)
			gone := p
			gone.Addr = addr
			// Two peers of previous can name the same route.
			if !slices.Contains(left, gone) {
				left = append(left, gone)
			}
		}
	}

	settled := make(map[netip.Addr]error, len(wanted))
	byAddr := make(map[netip.Addr]error)
	for _, p := range wanted {
		if p.HopLimit == 0 {
			continue
		}
		// Two sessions with one address share its route.
		addr := routeTarget(p.Addr)
		err, done := settled[addr]
		if !done {
			err = kernel.settle(p, slices.Contains(previous, p))
			settled[addr] = err
			if err != nil {
				missingErrs = append(missingErrs, err)
			}
		}
		if err != nil {
			missing = append(missing, p)
			byAddr[p.Addr] = err
		}
	}

	var errs []error
	if len(left) != 0 {
		errs = append(errs, &routesLeftError{peers: left, cause: errors.Join(leftErrs...)})
	}
	if len(missing) != 0 {
		errs = append(errs, &routesMissingError{peers: missing, byAddr: byAddr, cause: errors.Join(missingErrs...)})
	}
	return errors.Join(errs...)
}

// installHopLimitRoute writes the peer's host route, carrying the hop limit as
// its RTAX_HOPLIMIT metric.
//
// The next hop is the one the kernel resolves for the peer address without this
// route. The caller MUST therefore have withdrawn the peer's present GTSM route:
// the kernel would answer with that route, and its old next hop would be written
// again after the path changed. Until the new route is there, an ICMP error to
// the peer takes the default TTL, and packets reach the peer over the route
// below. A list of the other routes would leave no such instant, but it cannot
// answer what the kernel does: it knows no policy rule and no hash of a
// multipath route.
//
// The next hop is a copy. A path that changes later is seen when the peer is
// resolved again (SetPeers), and a multipath route gives one of its paths.
func installHopLimitRoute(p Peer) error {
	return installHopLimitRouteInTable(p, unix.RT_TABLE_MAIN, "")
}

func installHopLimitRouteInTable(p Peer, tableID uint32, vrfDevice string) error {
	resolved, err := resolveNextHopInInstance(p.Addr, vrfDevice)
	if err != nil {
		return err
	}

	route := hostRouteInTable(p.Addr, tableID)
	route.LinkIndex = resolved.LinkIndex
	route.Gw = resolved.Gw
	route.Hoplimit = int(p.HopLimit)
	// A route with no gateway is reachable over the link alone. Saying so
	// keeps this route's scope the same as the one the kernel resolved, so it
	// replaces nothing about reachability.
	route.Scope = netlink.SCOPE_UNIVERSE
	if resolved.Gw == nil {
		route.Scope = netlink.SCOPE_LINK
	}

	if err := routeAdd(&route); err != nil {
		return fmt.Errorf("install host route to %s with hop limit %d: %w", p.Addr, p.HopLimit, err)
	}
	return nil
}

// deleteRoute deletes a route the kernel answered for addr, and reports whether
// it was there. One that is gone already is no error.
func deleteRoute(addr netip.Addr, route *netlink.Route) (bool, error) {
	if err := routeDel(route); err != nil {
		if errors.Is(err, unix.ESRCH) || errors.Is(err, unix.ENOENT) {
			return false, nil
		}
		return false, fmt.Errorf("delete host route to %s: %w", addr, err)
	}
	return true, nil
}

// addRoute writes a GTSM route. Its caller has withdrawn the one before.
//
// It never replaces the host route of another owner, such as the one the kernel
// makes for the peer of a point-to-point link: the next hop comes from there,
// and the peer needs it when the GTSM route goes. An IPv4 route with neither
// NLM_F_REPLACE nor NLM_F_EXCL goes ahead of the routes with the same prefix and
// metric (`ip route prepend`). The same flags can make an IPv6 route one path of
// a multipath route, so an IPv6 route has a metric of its own instead. The
// kernel compares only the prefix and the metric of an IPv6 route, so it is
// added with NLM_F_EXCL: another owner with the same metric keeps its route, and
// the error names it.
//
// That flag would also refuse the route of a link-local peer when a peer on
// another interface has the same address. Without it the kernel refuses only a
// second route on the same interface (link_local_linux.go).
func addRoute(route *netlink.Route) error {
	if route.Dst.IP.To4() != nil {
		return netlink.RouteAddEcmp(route)
	}
	add := netlink.RouteAdd
	if besideOtherLinks(route) {
		add = netlink.RouteAddEcmp
	}
	err := add(route)
	if errors.Is(err, unix.EEXIST) {
		return occupiedRouteError(route, err)
	}
	return err
}

// occupiedRouteError says which route has the prefix and the metric a GTSM route
// needs, and what the operator does about it.
func occupiedRouteError(wanted *netlink.Route, exists error) error {
	owner := "another owner"
	tableID := uint32(wanted.Table)
	if tableID == 0 {
		tableID = unix.RT_TABLE_MAIN
	}
	routes, err := routesAtForTable(wanted.Dst, tableID)
	for i := range routes {
		if routes[i].Priority != wanted.Priority {
			continue
		}
		// A route on another interface did not refuse this one.
		if besideOtherLinks(wanted) && routes[i].LinkIndex != wanted.LinkIndex {
			continue
		}
		name, named := rtproto.Name(int(routes[i].Protocol))
		if !named {
			name = routes[i].Protocol.String()
		}
		owner = "protocol " + name
		break
	}
	var tableSuffix textbuf.Buffer
	if tableID != unix.RT_TABLE_MAIN {
		tableSuffix.Str(" table ").Uint32(tableID)
	}
	return errors.Join(fmt.Errorf("a route to %s of %s has metric %d, which the GTSM route needs, and Ze does not replace it; "+
		"give that route a higher metric or distance (ip -6 route show exact %s%s): %w",
		wanted.Dst, owner, wanted.Priority, wanted.Dst, tableSuffix.String(), exists), err)
}

// listHopLimitRoutes answers with the address of every GTSM host route the
// kernel holds in the main table, in both families. SetPeers calls it once, at
// its first run, to find the routes an earlier Ze process left. Only a route
// with Ze's GTSM protocol is one of them. The hop limit it answers is the one
// Ze installs, not the one the kernel holds: the route is Ze's to withdraw
// whatever metric it carries. The address of a link-local route has its
// interface as the zone, because the withdrawal takes the route of that
// interface alone.
//
// RFC 5082 Section 3: "The TTL field in all IP packets used for transmission of messages associated with GTSM-enabled protocol sessions MUST be set to 255."
func listHopLimitRoutes() ([]Peer, error) {
	return listHopLimitRoutesInTable(unix.RT_TABLE_MAIN)
}

// listHopLimitRoutesInTable answers with every GTSM host route the kernel holds
// in tableID, in both families.
func listHopLimitRoutesInTable(tableID uint32) ([]Peer, error) {
	var held []Peer
	for _, family := range [...]int{unix.AF_INET, unix.AF_INET6} {
		routes, err := listRoutesForTable(family, tableID)
		if err != nil {
			return nil, fmt.Errorf("list the GTSM host routes of an earlier run: %w", err)
		}
		for i := range routes {
			addr, ok := ownRouteAddrInTable(&routes[i], tableID)
			if !ok {
				continue
			}
			if linkScoped(addr) {
				addr, err = onLink(addr, routes[i].LinkIndex)
				if isNoLink(err) {
					continue // The interface went away since the read, and its routes with it.
				}
				if err != nil {
					return nil, fmt.Errorf("name the interface of a GTSM host route of an earlier run: %w", err)
				}
			}
			held = append(held, Peer{Addr: addr, HopLimit: 255})
		}
	}
	return held, nil
}

// ipv6RoutePriority is the metric of an IPv6 GTSM route. The kernel gives an
// IPv6 route without one the metric 1024, and then prefers any other host route
// to the peer: the one of a point-to-point link has 256, and the one of
// fib-kernel has its administrative distance. An IPv4 route without one has the
// metric 0, which no other route is preferred to.
const ipv6RoutePriority = 1

// hostRoute is the route both directions agree on: this address, the whole
// address, in the main table, under ze's GTSM protocol.
func hostRoute(addr netip.Addr) netlink.Route {
	return hostRouteInTable(addr, unix.RT_TABLE_MAIN)
}

// hostRouteInTable builds a GTSM host route template in tableID.
func hostRouteInTable(addr netip.Addr, tableID uint32) netlink.Route {
	ip := net.IP(addr.AsSlice())
	bits := addr.BitLen()
	route := netlink.Route{
		Dst:      &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)},
		Table:    int(tableID),
		Protocol: netlink.RouteProtocol(rtproto.GTSM),
	}
	if addr.Is6() {
		route.Priority = ipv6RoutePriority
	}
	return route
}

// hopLimitRouteInstalledInTable reports whether tableID holds Ze's GTSM host
// route to p carrying p.HopLimit. A route ze installed without the metric, or
// a route another producer installed, answers false: neither gives a related
// ICMP error the hop limit RFC 5082 requires.
func hopLimitRouteInstalledInTable(tableID uint32, p Peer) (bool, error) {
	kernel := ownRoutes{tableID: tableID}
	return kernel.carries(p)
}

// peerRouteResolvableInInstance reports whether the kernel resolves a route to
// addr today inside vrfDevice (empty for the default instance), which is what
// installHopLimitRoute needs before it can install one.
func peerRouteResolvableInInstance(vrfDevice string, addr netip.Addr) error {
	_, err := resolveNextHopInInstance(addr, vrfDevice)
	return err
}

// resolveNextHopInInstance asks the kernel which route it would use for addr
// inside vrfDevice (empty for the default instance).
func resolveNextHopInInstance(addr netip.Addr, vrfDevice string) (netlink.Route, error) {
	routes, err := resolvePeerInInstance(addr, vrfDevice)
	if err != nil {
		return netlink.Route{}, &unresolvedRouteError{addr: addr, cause: err}
	}
	if len(routes) == 0 {
		return netlink.Route{}, &unresolvedRouteError{addr: addr, cause: errNoRouteToPeer}
	}
	if routes[0].LinkIndex == 0 {
		return netlink.Route{}, &unresolvedRouteError{addr: addr, cause: errRouteNamesNoInterface}
	}
	return routes[0], nil
}

var (
	errNoRouteToPeer         = errors.New("the kernel answered with no route")
	errRouteNamesNoInterface = errors.New("the kernel's route names no interface")
)
