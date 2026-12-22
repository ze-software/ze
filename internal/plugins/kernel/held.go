// Design: docs/architecture/core-design.md -- kernel route redistribution
// Overview: kernel.go -- the importer that holds and announces these routes

package kernel

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/routewatch"
)

// kernelRoute is one main-table route of a prefix. Linux tells such routes apart
// by TOS and metric. Beyond that, an IPv4 route is one set of next hops with what
// ipv4 holds, and two share a TOS and metric only when one was appended or
// prepended. In IPv6 the next hop is part of the identity, and the gateway routes
// of one metric form one multipath route, held here as one.
type kernelRoute struct {
	v6       bool
	tos      uint8
	metric   uint32
	protocol int
	// nexthopID is the nexthop object the route uses, 0 for none. The object can
	// change under the route, so neither hops nor the route type, which the kernel
	// then takes from the object, says anything of its identity.
	nexthopID uint32
	ipv4      routewatch.IPv4Identity
	hops      []routewatch.Hop

	// seen says that the read under way listed the route, or that an event added
	// it since that read began.
	seen bool
	// missed says that the last read of its family and protocol did not list it.
	missed bool
}

func kernelRouteOf(ev routewatch.RouteEvent) kernelRoute {
	route := kernelRoute{
		v6:        ev.Prefix.Addr().Is6(),
		tos:       ev.TOS,
		metric:    ev.Metric,
		protocol:  ev.Protocol,
		nexthopID: ev.NexthopID,
		ipv4:      ev.IPv4,
		hops:      ev.Hops(),
	}
	if route.nexthopID != 0 {
		route.ipv4.Type = 0
	}
	return route
}

// nextHop returns the gateway of a route with one next hop. It is invalid for a
// multipath route, which has no single answer, and for a device route.
func (r kernelRoute) nextHop() netip.Addr {
	if len(r.hops) != 1 {
		return netip.Addr{}
	}
	return r.hops[0].NextHop
}

// sameRank reports whether the kernel ranks the two routes alike.
func (r kernelRoute) sameRank(other kernelRoute) bool {
	return r.tos == other.tos && r.metric == other.metric
}

func (r kernelRoute) sameHops(other kernelRoute) bool {
	if len(r.hops) != len(other.hops) {
		return false
	}
	return !slices.ContainsFunc(r.hops, func(hop routewatch.Hop) bool {
		return !slices.Contains(other.hops, hop)
	})
}

// sharesHop reports whether both name a next hop, which in IPv6 makes them the
// same multipath route when they have one rank.
func (r kernelRoute) sharesHop(other kernelRoute) bool {
	return slices.ContainsFunc(r.hops, func(hop routewatch.Hop) bool {
		return slices.Contains(other.hops, hop)
	})
}

// sameRoute reports whether the two are one kernel route. In IPv6 the routes of
// a multipath route can have several protocols, and a message names only one.
func (r kernelRoute) sameRoute(other kernelRoute) bool {
	if !r.sameRank(other) {
		return false
	}
	if r.nexthopID != other.nexthopID {
		return false
	}
	if !r.v6 && r.protocol != other.protocol {
		return false
	}
	if r.ipv4 != other.ipv4 {
		return false
	}
	return r.nexthopID != 0 || r.sameHops(other)
}

// restatedBy reports whether added is r stated again. An IPv6 add names the whole
// multipath route, so it restates the route it shares a next hop with.
func (r kernelRoute) restatedBy(added kernelRoute) bool {
	if r.sameRoute(added) {
		return true
	}
	if !r.v6 {
		return false
	}
	if r.nexthopID != 0 {
		return false
	}
	return added.nexthopID == 0 && r.sameRank(added) && r.sharesHop(added)
}

// before reports whether r is preferred to other: the route that was found by the
// last read, then the lowest metric. A route limited to a TOS carries only the
// packets marked with it, so it comes after every route that is not.
func (r kernelRoute) before(other kernelRoute) bool {
	if r.missed != other.missed {
		return !r.missed
	}
	if r.tos != other.tos {
		return r.tos < other.tos
	}
	return r.metric < other.metric
}

// heldRoutes is the importable routes of one prefix. It can hold a route the
// kernel no longer has, until two reads have missed it, and never lacks one the
// kernel is known to have. Routes of one rank are in kernel order.
type heldRoutes []kernelRoute

// preferred returns the route the kernel forwards by, the first of its rank.
func (h heldRoutes) preferred() (kernelRoute, bool) {
	if len(h) == 0 {
		return kernelRoute{}, false
	}
	best := h[0]
	for _, route := range h[1:] {
		if route.before(best) {
			best = route
		}
	}
	return best, true
}

// put places route at the index at, and drops every held route it restates. None
// of those may come before at.
func (h heldRoutes) put(at int, route kernelRoute) heldRoutes {
	rest := slices.DeleteFunc(h, func(held kernelRoute) bool { return held.restatedBy(route) })
	return slices.Insert(rest, at, route)
}

// add returns the routes held once the kernel added the route of ev. inDoubt says
// that one of them may be gone: a replacement does not name the route it
// replaced, which can also be one the importer skips, so none is dropped for it.
func (h heldRoutes) add(ev routewatch.RouteEvent) (after heldRoutes, inDoubt bool) {
	added := kernelRouteOf(ev)
	added.seen = true

	at := slices.IndexFunc(h, func(held kernelRoute) bool { return held.restatedBy(added) })
	switch ev.Placement {
	case routewatch.PlacementFirst:
		at = slices.IndexFunc(h, added.sameRank)
	case routewatch.PlacementReplaces:
		// The kernel states a route again this way when its nexthop object
		// changed. That route keeps its place.
		if at < 0 {
			at = slices.IndexFunc(h, added.sameRank)
		}
	case routewatch.PlacementLast, routewatch.PlacementUnspecified:
	}
	if at < 0 {
		at = len(h)
	}
	after = h.put(at, added)
	if ev.Placement != routewatch.PlacementReplaces {
		return after, false
	}
	alike := 0
	for _, held := range after {
		if held.sameRank(added) {
			alike++
		}
	}
	return after, alike > 1
}

// list returns the routes held once a read found the route of ev. A read of every
// protocol finds the routes of one rank in kernel order, so inOrder puts each
// after the ones found before it.
func (h heldRoutes) list(ev routewatch.RouteEvent, inOrder bool) heldRoutes {
	found := kernelRouteOf(ev)
	found.seen = true
	if inOrder {
		rest := slices.DeleteFunc(h, func(held kernelRoute) bool { return held.restatedBy(found) })
		return append(rest, found)
	}
	at := slices.IndexFunc(h, func(held kernelRoute) bool { return held.restatedBy(found) })
	if at < 0 {
		at = len(h)
	}
	return h.put(at, found)
}

// remove returns the routes held once the kernel removed the route of ev. inDoubt
// says that a route of the same rank and protocol is held, and ev does not tell
// that it is the one, so none is dropped.
func (h heldRoutes) remove(ev routewatch.RouteEvent) (after heldRoutes, inDoubt bool) {
	removed := kernelRouteOf(ev)
	if at := slices.IndexFunc(h, removed.sameRoute); at >= 0 {
		return slices.Delete(h, at, at+1), false
	}
	if removed.v6 && removed.nexthopID == 0 {
		// One next hop left an IPv6 multipath route, and the rest still forward.
		at := slices.IndexFunc(h, func(held kernelRoute) bool { return held.restatedBy(removed) })
		if at >= 0 {
			return h.withoutHops(at, removed.hops), false
		}
	}
	alike := func(held kernelRoute) bool {
		return held.sameRank(removed) && held.protocol == removed.protocol
	}
	at := slices.IndexFunc(h, alike)
	if at < 0 {
		return h, false
	}
	if removed.nexthopID != 0 {
		return h, true
	}
	if len(removed.hops) > 0 {
		return h, true
	}
	if h[at].ipv4 != removed.ipv4 {
		return h, true
	}
	if slices.ContainsFunc(h[at+1:], alike) {
		return h, true
	}
	// The removal names no next hop, and only one route fits what it says.
	return slices.Delete(h, at, at+1), false
}

// withoutHops takes next hops out of the route at the index at, and drops the
// route when none is left.
func (h heldRoutes) withoutHops(at int, gone []routewatch.Hop) heldRoutes {
	left := slices.DeleteFunc(slices.Clone(h[at].hops), func(hop routewatch.Hop) bool {
		return slices.Contains(gone, hop)
	})
	if len(left) == 0 {
		return slices.Delete(h, at, at+1)
	}
	h[at].hops = left
	return h
}

// settle ends a read that covers the routes for which covered answers true. It
// drops the ones that this read and the one before it both missed, unless sure is
// false: this read may then have passed over them. missedOne says that a route it
// missed is still held, so another read has to decide.
//
// One miss is not enough, even of a read that seems sure. Linux can pass over a
// route when another is removed while it walks the table, and does not say so
// (Linux v6.12, fib6_dump_table and fn_trie_dump_leaf).
func (h heldRoutes) settle(covered func(kernelRoute) bool, sure bool) (after heldRoutes, missedOne bool) {
	after = slices.DeleteFunc(h, func(held kernelRoute) bool {
		return sure && covered(held) && !held.seen && held.missed
	})
	for i := range after {
		if !covered(after[i]) {
			continue
		}
		after[i].missed = !after[i].seen
		missedOne = missedOne || after[i].missed
	}
	return after, missedOne
}
