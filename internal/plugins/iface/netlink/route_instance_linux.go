// Design: docs/features/interfaces.md -- the routes and local addresses of a network instance
// Overview: route_linux.go -- the reads that ask here
// Related: instance_linux.go -- the VRF device, its table and its unreachable default route

//go:build linux

package ifacenetlink

import (
	"errors"
	"net"
	"net/netip"
	"slices"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// listInstanceRoutes dumps the routes of the table of instance.
//
// The kernel holds the routes to the addresses of the router itself in the local
// table for the default instance, and in the table of the instance for a named one.
// They are left out here, so both answers list the same kinds of route.
func listInstanceRoutes(instance networkinstance.Ref) ([]netlink.Route, error) {
	if instance.IsDefault() {
		return netlink.RouteList(nil, netlink.FAMILY_ALL)
	}
	table, err := instanceTable(instance.TableID())
	if err != nil {
		return nil, err
	}
	routes, err := nldump.Complete(func() ([]netlink.Route, error) {
		return netlink.RouteListFiltered(netlink.FAMILY_ALL, &netlink.Route{Table: table}, netlink.RT_FILTER_TABLE)
	})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(routes, func(route netlink.Route) bool { return isLocalTableType(route.Type) }), nil
}

// isLocalTableType reports whether the default instance has routes of this type in
// its local table and not in the main one.
func isLocalTableType(routeType int) bool {
	return slices.Contains([]int{unix.RTN_LOCAL, unix.RTN_BROADCAST, unix.RTN_ANYCAST, unix.RTN_MULTICAST}, routeType)
}

// routesTo asks the kernel for the route a packet of instance to dest takes. For a
// named instance the packet leaves by the VRF device, and no route in its table is an
// empty answer rather than an error.
func routesTo(instance networkinstance.Ref, dest netip.Addr) ([]netlink.Route, error) {
	if instance.IsDefault() {
		return netlink.RouteGet(net.IP(dest.AsSlice()))
	}
	table, err := instanceTable(instance.TableID())
	if err != nil {
		return nil, err
	}
	routes, err := netlink.RouteGetWithOptions(net.IP(dest.AsSlice()), &netlink.RouteGetOptions{Oif: instance.Device()})
	if isUnreachable(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Without its unreachable default route the table of an instance does not end the
	// lookup: the kernel goes on to the next rule and answers from the main table.
	return slices.DeleteFunc(routes, func(route netlink.Route) bool { return route.Table != table }), nil
}

// matchedRoute asks the kernel for the route that the longest-prefix match of dest
// selects in instance (RTM_F_FIB_MATCH), where routesTo asks for the path a packet
// takes. It does not answer the path: a route can have several, and the kernel can
// leave their interfaces out (askAttachment).
func matchedRoute(instance networkinstance.Ref, dest netip.Addr) (netlink.Route, error) {
	options := &netlink.RouteGetOptions{FIBMatch: true}
	if !instance.IsDefault() {
		options.Oif = instance.Device()
	}
	routes, err := netlink.RouteGetWithOptions(net.IP(dest.AsSlice()), options)
	if err != nil {
		return netlink.Route{}, err
	}
	if !instance.IsDefault() {
		table, err := instanceTable(instance.TableID())
		if err != nil {
			return netlink.Route{}, err
		}
		routes = slices.DeleteFunc(routes, func(route netlink.Route) bool { return route.Table != table })
	}
	if len(routes) == 0 {
		return netlink.Route{}, errNoMatchedRoute
	}
	return routes[0], nil
}

// errNoMatchedRoute is the answer for an address whose matched route the kernel did
// not give.
var errNoMatchedRoute = errors.New("the kernel named no matched route")

// isUnreachable reports whether the kernel said that no route leads to the address:
// EHOSTUNREACH from an unreachable route, ENETUNREACH from no route at all.
func isUnreachable(err error) bool {
	return errors.Is(err, unix.EHOSTUNREACH) || errors.Is(err, unix.ENETUNREACH)
}

// endsWithoutPath reports whether err is the answer of a lookup that worked and found no
// path: no route, or an unreachable, prohibit (EACCES) or blackhole (EINVAL) route.
func endsWithoutPath(err error) bool {
	return isUnreachable(err) || errors.Is(err, unix.EACCES) || errors.Is(err, unix.EINVAL)
}

// noRouteInInstance refuses a lookup that found no route in a named instance. Its cause
// is iface.ErrNoRouteInInstance.
func noRouteInInstance(instance networkinstance.Ref, dest netip.Addr) error {
	var problem, fix textbuf.Buffer
	problem.Str("no route to ").Str(dest.String()).Str(" in network instance ").Quoted(instance.Name())
	fix.Str("show network instance ").Str(instance.Name()).Str(" route")
	return opererr.Wrap(iface.ErrNoRouteInInstance, problem.String(),
		"a network instance uses the routes of its own table only", fix.String())
}
