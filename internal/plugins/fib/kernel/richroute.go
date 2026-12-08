// Design: docs/architecture/core-design.md -- rich route programming
// Related: fibkernel.go -- processEvent uses richRouteBackend when available
// Related: backend_linux.go -- netlinkBackend implements richRouteBackend

package fibkernel

import (
	"net/netip"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
)

// RichRoute carries all attributes needed for full FIB programming.
// Value-typed: no heap escapes in the hot path when stack-allocated.
type RichRoute struct {
	Prefix  netip.Prefix
	NextHop netip.Addr
	// Interface is the outgoing device name for NextHop, empty when the gateway
	// alone names the next-hop. Weight is NextHop's share of the multipath group
	// ECMPPaths completes, zero for an unweighted route. OnLink makes the kernel
	// use this device directly even without a covering gateway subnet.
	Interface string
	OnLink    bool
	Weight    uint8
	RouteType sysribevents.RouteType
	// Distance is the winning route's resolved administrative distance from
	// sysrib (1..255 for Ze-programmed protocols). When non-zero, fib-kernel
	// uses it as Linux's RTA_PRIORITY (matching FRR) instead of raw protocol
	// Metric, so Ze routes never collide with IPv4 metric 0 or IPv6 metric 1024.
	Distance uint8
	Metric   uint32
	TableID  uint32
	Labels   []uint32
	// PathMTU is a labeled path's frame budget, before MPLS encapsulation.
	// Linux's IP MTU calculation subtracts the LWT label headroom.
	PathMTU   uint32
	SRv6SID   netip.Addr
	ECMPPaths []sysribevents.ECMPPath
	// Backup is the fast-reroute backup next-hop set the routing protocol
	// computed, distinct from ECMPPaths (which load-share in steady state). It
	// is part of the route's identity for replay, and it is not programmed: the
	// kernel has no standby member, so buildRichRoute sends the primary path(s)
	// alone and backup_report.go reports the backups the kernel lacks.
	Backup []sysribevents.ECMPPath
}

// richRouteBackend extends routeBackend with rich route programming.
// Backends that implement this interface receive full route attributes.
type richRouteBackend interface {
	addRichRoute(r RichRoute) error
	delRichRoute(prefix netip.Prefix, tableID uint32) (bool, error)
	replaceRichRoute(r RichRoute) error
}

// routePriority returns the RTA_PRIORITY value fib-kernel programs in Linux.
// When a route carries a resolved administrative distance, that distance sets
// RTA_PRIORITY (static 10, eBGP 20, OSPF 110, IS-IS 115, iBGP 200, or any
// `rib distance` override) so Ze routes rank against and coexist with external
// defaults (IPv4 0, IPv6 1024). When no distance is supplied (direct RichRoute
// callers), Metric is preserved.
func routePriority(distance uint8, metric uint32) uint32 {
	if distance != 0 {
		return uint32(distance)
	}
	return metric
}

// mainTableID is Linux's RT_TABLE_MAIN. fib-kernel holds the main table as 0,
// while the kernel lists it as 254 and a producer may name it either way, so
// every table it compares passes through forwardingTable first.
const mainTableID = 254

// forwardingTable answers a table ID in the form fib-kernel compares: the main
// table becomes 0, the table a change carries when it names none. A kernel
// listing and an incoming change both pass through it, so a route Ze installed
// in the main table is one table whichever spelling named it.
func forwardingTable(table uint32) uint32 {
	if table == mainTableID {
		return 0
	}
	return table
}
