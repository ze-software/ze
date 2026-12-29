// Design: docs/architecture/fib/README.md -- the routes the kernel still holds
// Detail: forwarding_held_linux.go -- the kernel listings
// Related: register.go -- the registration that declares heldForwardingState
// Related: backend_other.go -- the refusal on a system other than Linux
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package fibkernel

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// forwardingReader lists the kernel's routes and changes nothing there. The
// caller MUST close it.
type forwardingReader interface {
	// listZeRoutes lists the routes Ze installed, in every table.
	listZeRoutes() ([]installedRoute, error)
	// listTableRoutes lists the routes of every owner whose table and prefix
	// are in want.
	listTableRoutes(want map[routeKey]struct{}) ([]tableRoute, error)
	close()
}

// newForwardingReader opens the kernel listing. A test replaces it.
var newForwardingReader = openForwardingReader

// tableRoute is one route a table holds, whatever protocol installed it.
type tableRoute struct {
	key      routeKey
	priority uint32
	// discards is set for a route that delivers no packet: blackhole,
	// unreachable, prohibit and every type that is not a forwarding one.
	discards bool
	hops     []tableHop
}

// tableHop is one next hop of a tableRoute.
type tableHop struct {
	dead bool
	// redirects is set for a next hop that makes the kernel look the packet up
	// again in another table.
	redirects bool
}

func (h tableHop) live() bool         { return !h.dead }
func (h tableHop) liveRedirect() bool { return h.redirects && !h.dead }

// usable answers whether the kernel would choose the route: it passes over one
// whose every next hop is dead.
func (r *tableRoute) usable() bool {
	return r.discards || slices.ContainsFunc(r.hops, tableHop.live)
}

// forwards answers whether a packet the route takes leaves the router through
// it. A second redirect does not count: Ze installs none, so what it leads to
// is not known.
func (r *tableRoute) forwards() bool {
	return !r.discards && !slices.ContainsFunc(r.hops, tableHop.liveRedirect)
}

// heldForwardingState answers which of routes the kernel holds, as
// registry.Registration.HoldsForwardingState asks.
//
// RFC 4724 Section 4.1: "Unless allowed via configuration, the "Forwarding
// State" bit for an address family in the capability can be set only if the
// forwarding state has indeed been preserved for that address family during the
// restart."
//
// So the answer is what a listing of the kernel shows, made on a socket of its
// own: no plugin has to run, and a running one is left alone. A route counts by
// table and prefix, when Ze installed it and one of its next hops is live. A
// route with redirects also needs each table it names to forward the prefix,
// by a route of any owner. The kernel is listed once for Ze's routes, and once
// more only when one of the routes it holds has a redirect.
func heldForwardingState(routes []registry.ForwardingRoute) ([]bool, error) {
	reader, err := newForwardingReader()
	if err != nil {
		return nil, fmt.Errorf("open the kernel route listing: %w", err)
	}
	defer reader.close()

	listed, err := reader.listZeRoutes()
	if err != nil {
		return nil, fmt.Errorf("list the routes of ze: %w", err)
	}
	installed := make(map[routeKey]struct{}, len(listed))
	for i := range listed {
		if listed[i].nextHops > 0 {
			installed[routeKey{prefix: listed[i].prefix, table: listed[i].table}] = struct{}{}
		}
	}

	held := make([]bool, len(routes))
	want := make(map[routeKey]struct{})
	for i := range routes {
		_, held[i] = installed[heldKey(&routes[i], routes[i].Table)]
		if !held[i] {
			continue
		}
		for _, next := range routes[i].NextTables {
			want[heldKey(&routes[i], next)] = struct{}{}
		}
	}
	if len(want) == 0 {
		return held, nil
	}

	targets, err := reader.listTableRoutes(want)
	if err != nil {
		return nil, fmt.Errorf("list the tables the redirects name: %w", err)
	}
	forwarding := forwardingTargets(targets)
	for i := range routes {
		held[i] = held[i] && !slices.ContainsFunc(routes[i].NextTables, func(next uint32) bool {
			_, found := forwarding[heldKey(&routes[i], next)]
			return !found
		})
	}
	return held, nil
}

// heldKey names the prefix of an asked route in a table, as a listing does.
func heldKey(route *registry.ForwardingRoute, table uint32) routeKey {
	return routeKey{prefix: route.Prefix.Masked().String(), table: table}
}

// forwardingTargets answers each table and prefix whose route forwards. A table
// can hold several routes for one prefix: the kernel takes the usable one with
// the lowest priority number, so that one alone decides.
func forwardingTargets(routes []tableRoute) map[routeKey]struct{} {
	chosen := make(map[routeKey]*tableRoute)
	for i := range routes {
		route := &routes[i]
		if !route.usable() {
			continue
		}
		best, seen := chosen[route.key]
		if !seen || cmp.Less(route.priority, best.priority) {
			chosen[route.key] = route
		}
	}
	forwarding := make(map[routeKey]struct{}, len(chosen))
	for key, route := range chosen {
		if route.forwards() {
			forwarding[key] = struct{}{}
		}
	}
	return forwarding
}
