// Design: docs/architecture/static-routes.md -- routes of the main table and of a network instance reach the FIB through a Loc-RIB
// Related: instance.go -- the Loc-RIB of each network instance
// Related: model.go -- throughLocRIB, which says where a route goes
// Related: inject.go -- routeManager, which calls applyProgrammed and withdrawProgrammed
// Related: unanswered.go -- sendLocked, the one way a named-table route reaches the data plane
// Related: internal/core/rib/locrib/entry.go -- selectBest, the arbitration a static Path enters

package static

import (
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/nexthop"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	staticevents "github.com/ze-software/ze/internal/plugins/static/events"
)

// routeSink receives Loc-RIB install and remove operations when the plugin holds
// no local Loc-RIB, which is a forked subprocess: locrib.Default() answers nil
// there (internal/core/rib/locrib/default.go, gated on ze.plugin.hub.token). The
// forked wiring installs one, and it ships each operation to the engine over the
// route-install RPC. In-process the local RIB is preferred and this stays nil.
// The method set is the one ospfspf.RouteSink declares, so *routeinstall.Sink
// satisfies both.
type routeSink interface {
	InsertForward(fam family.Family, prefix netip.Prefix, p locrib.Path)
	Remove(fam family.Family, prefix netip.Prefix, source redistevents.ProtocolID, instance uint32)
	Flush()
}

// setLocRIB records where main-table routes are installed. loc is the shared
// Loc-RIB when static runs in-process and nil when it runs forked, in which case
// remote carries the operations to the engine. With neither, a main-table route
// has nowhere to go and applyProgrammed says so rather than dropping it.
//
// Called once at plugin start, before any route is applied.
func (rm *routeManager) setLocRIB(loc *locrib.RIB, remote routeSink) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.loc = loc
	rm.remote = remote
}

// applyProgrammed installs one route as the operator declared it, with the
// next-hop set the caller has already narrowed to the active members: those BFD
// reports up, less any that waits for its device (nhState.refresh).
//
// A route of the main table or of a network instance becomes a Path in the Loc-RIB
// of its table, so Ze's declared distance decides between it and a route another
// protocol offers for the same prefix, and the FIB plugin is the single writer that
// programs the winner. A route of a named routing table goes straight to the data
// plane, unchanged.
func (rm *routeManager) applyProgrammed(r staticRoute) error {
	if !r.throughLocRIB() {
		return rm.sendLocked(r, false)
	}
	return rm.insertPathLocked(r)
}

// withdrawProgrammed removes one route from wherever applyProgrammed put it.
func (rm *routeManager) withdrawProgrammed(r staticRoute) error {
	if !r.throughLocRIB() {
		return rm.sendLocked(r, true)
	}
	rm.removePathLocked(r)
	return nil
}

// insertPathLocked builds the route's Loc-RIB Path and inserts it.
//
// Every reason to REFUSE a route is evaluated here, before the insert, so a route
// the operator cannot have is refused at apply: the route is recorded as skipped
// (per-route isolation, applyRoutes), no Path reaches the Loc-RIB, and the commit
// still succeeds. What moved to the FIB plugin is the netlink write itself, whose
// failures the FIB reports as fib-sync-failure.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) insertPathLocked(r staticRoute) error {
	path, err := staticPath(r)
	if err != nil {
		return err
	}
	store, err := rm.openStoreLocked(r)
	if err != nil {
		return err
	}
	fam := familyOf(r.Prefix)
	if store.loc != nil {
		store.loc.InsertForward(fam, r.Prefix, path, nil)
		return nil
	}
	if store.remote != nil {
		store.remote.InsertForward(fam, r.Prefix, path)
		store.remote.Flush()
		return nil
	}
	return fmt.Errorf("no system RIB to install into: static runs with neither a shared Loc-RIB nor a route-install channel")
}

// removePathLocked withdraws the route's Loc-RIB Path. A prefix static never
// installed is not an error: the Loc-RIB drops an unknown (source, instance).
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) removePathLocked(r staticRoute) {
	fam := familyOf(r.Prefix)
	store := rm.storeLocked(r)
	if store.loc != nil {
		store.loc.Remove(fam, r.Prefix, staticevents.ProtocolID, pathInstance)
		return
	}
	if store.remote != nil {
		store.remote.Remove(fam, r.Prefix, staticevents.ProtocolID, pathInstance)
		store.remote.Flush()
	}
}

// pathInstance is the within-protocol identifier every static Path carries.
//
// It is a constant because the route map is keyed by (table, prefix): one
// prefix of a table holds at most one static route, and that route names its
// whole next-hop set on one Path. Static therefore never inserts two Paths for a
// prefix the way IS-IS and OSPF do, and needs nothing to tell them apart.
const pathInstance uint32 = 0

// staticPath renders one configured route as a Loc-RIB Path, or refuses it.
//
// The first next-hop becomes the Path's own, and the rest its equal-cost group;
// the parser sorts a route's next-hops, so which one is first does not change
// between applies. A blackhole or reject route names no next-hop and carries its
// forwarding action instead.
func staticPath(r staticRoute) (locrib.Path, error) {
	if err := validateRouteMetric(r.Metric, maxNetlinkInt); err != nil {
		return locrib.Path{}, err
	}
	path := locrib.Path{
		Source:   staticevents.ProtocolID,
		Instance: pathInstance,
		Metric:   r.Metric,
		// No protocol-wide distance: the Loc-RIB looks up
		// `rib { distance { static } }` itself when it ranks, and re-ranks on a
		// reload that changes it. Only the route's own `distance` leaf rides on
		// the Path, because it is a fact about this route rather than about static.
		DistanceOverride:    r.Distance,
		HasDistanceOverride: r.HasDistance,
		// The route's tag leaf, which a Loc-RIB import filter may read.
		Tag:    r.Tag,
		HasTag: r.HasTag,
	}

	switch r.Action {
	case actionBlackhole:
		path.RouteType = routetype.Blackhole
		return path, nil
	case actionReject:
		path.RouteType = routetype.Unreachable
		return path, nil
	case actionLocal:
		return locrib.Path{}, fmt.Errorf("route %s: local routes are supported only in named routing tables and never enter the Loc-RIB", r.Prefix)
	case actionNextTable:
		if err := ni.ValidateRouteTable(r.NextTableID); err != nil {
			return locrib.Path{}, fmt.Errorf("route %s: next-table %q: %w", r.Prefix, r.NextTable, err)
		}
		if r.NextTableID == r.kernelTable() {
			return locrib.Path{}, fmt.Errorf("route %s: next-table %q forms a self-loop in table %d", r.Prefix, r.NextTable, r.NextTableID)
		}
		path.RouteType = routetype.Unicast
		path.NextHopTableID = r.NextTableID
		return path, nil
	case actionForward:
		// Handled below.
	default:
		panic("BUG: static: invalid route action")
	}

	if len(r.NextHops) == 0 {
		return locrib.Path{}, fmt.Errorf("route %s: no next-hop to install", r.Prefix)
	}
	for i := range r.NextHops {
		if err := checkNextHopResolvable(r.NextHops[i]); err != nil {
			return locrib.Path{}, err
		}
	}
	path.RouteType = routetype.Unicast
	path.NextHop = r.NextHops[0].Address
	path.Interface = r.NextHops[0].Interface
	path.MetricRecursive = path.NextHop.IsValid() && path.Interface == ""
	path.Weight = capNextHopWeight(r.NextHops[0].Weight)
	if len(r.NextHops) > 1 {
		group := make([]nexthop.NextHop, 0, len(r.NextHops)-1)
		for _, nh := range r.NextHops[1:] {
			group = append(group, nexthop.NextHop{
				Addr:      nh.Address,
				Interface: nh.Interface,
				Weight:    capNextHopWeight(nh.Weight),
			})
		}
		path.ECMP = group
	}
	return path, nil
}

// checkNextHopResolvable refuses a next-hop whose interface no backend can name.
//
// It runs at APPLY, from staticPath, not at verify, so its refusal does not fail
// the transaction: applyRoutes records the route as skipped with this reason,
// which `show rib static` and the doctor-static-route-skipped check report, and the
// rest of the section commits. The route is retried on the next apply. It sees
// only the members programRouteLocked kept active, so a next-hop the candidate
// declared dynamic (nextHop.Dynamic) never reaches it while it waits for its
// device. The FIB plugin resolves the name again when it programs the route,
// because an ifindex is not stable across a device replacement. Each resolves
// the name through the same resolver. The kernel one also needs the Linux device
// of the interface, which one of VPP can lack.
func checkNextHopResolvable(nh nextHop) error {
	if nh.Interface == "" {
		if !nh.Address.IsValid() {
			return fmt.Errorf("next-hop names neither an address nor an interface")
		}
		return nil
	}
	if err := iface.CheckResolvable(nh.Interface); err != nil {
		return err
	}
	return nil
}

// capNextHopWeight narrows the configured uint16 weight to what a data plane can
// express. The kernel carries a share in rtnh_hops, one octet, and VPP carries it
// in fib_path.Weight, also one octet, so 255 is the ceiling on both. A larger
// configured value used to wrap inside the netlink message encoder and give the next-hop
// a smaller share than any other member of the group.
func capNextHopWeight(w uint16) uint8 {
	if w > 255 {
		return 255
	}
	return uint8(w)
}

// familyOf returns the Loc-RIB family a prefix belongs to.
func familyOf(p netip.Prefix) family.Family {
	if p.Addr().Is4() {
		return family.IPv4Unicast
	}
	return family.IPv6Unicast
}
