// Design: docs/architecture/core-design.md -- recursive next-hop resolution
// Related: sysrib.go -- sysRIB calls nhResolver after best-path selection

package sysrib

import (
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

const maxRecursionDepth = 8

// ResolvedNH is the result of resolving a possibly-recursive next-hop.
type ResolvedNH struct {
	DirectNH        netip.Addr
	Interface       string
	OnLink          bool
	Metric          uint32
	Resolved        bool
	TransportLabels []uint32
}

// Equal reports whether two resolved next-hops carry identical forwarding
// outcomes, including transport labels.
func (r ResolvedNH) Equal(other ResolvedNH) bool {
	return r.DirectNH == other.DirectNH &&
		r.Interface == other.Interface &&
		r.OnLink == other.OnLink &&
		r.Metric == other.Metric &&
		r.Resolved == other.Resolved &&
		slices.Equal(r.TransportLabels, other.TransportLabels)
}

// nhResolver resolves recursive next-hops of one route table, using a
// selected-path LPM reader of that table. nhResolvers holds one per table.
// A next-hop is "recursive" when it is not directly connected: its covering
// selected path has a next-hop that must be resolved, forming a chain.
// Resolution terminates when a connected route (zero next-hop) is found or
// maxRecursionDepth is reached.
type nhResolver struct {
	rib igpcost.Reader
	mu  sync.RWMutex

	// tracking maps next-hop addresses to the set of prefixes, of any table,
	// that depend on them. When a next-hop's reachability or cost changes, all
	// dependent prefixes must be re-evaluated.
	tracking map[netip.Addr]map[nhDependent]struct{}
}

// newNHResolver returns nil when no usable reader exists. Resolve and IGPMetric
// treat that unavailable receiver as unresolved, never as reachability proof.
// A projection MUST complete its snapshot before a resolver is constructed.
func newNHResolver(rib igpcost.Reader) *nhResolver {
	if local, ok := rib.(*locrib.RIB); ok {
		if local == nil {
			return nil
		}
	}
	if projection, ok := rib.(*selectedProjection); ok {
		if !projection.Synchronized() {
			return nil
		}
	}
	if rib == nil {
		return nil
	}
	return &nhResolver{
		rib:      rib,
		tracking: make(map[netip.Addr]map[nhDependent]struct{}),
	}
}

// Resolve performs recursive next-hop resolution for addr. Returns the
// directly-connected next-hop and the accumulated IGP metric, or
// Resolved=false if the next-hop is unreachable.
func (r *nhResolver) Resolve(addr netip.Addr) ResolvedNH {
	return r.ResolveWithTransport(addr, nil)
}

// unmapNextHop converts an RFC 4659 Section 3.2.1.2 IPv4-mapped IPv6 next hop
// (::ffff:a.b.c.d) to its embedded IPv4 address for IPv4 transport lookup,
// leaving native IPv6 and IPv4 addresses unaltered.
//
// RFC 4659 Section 3.2.1.2: "When the IPv6 VPN traffic is to be transported to the BGP speaker using IPv4 tunneling (e.g., IPv4 MPLS LSPs, IPsec-protected IPv4 tunnels), the BGP speaker SHALL advertise to its peer a Next Hop Network Address field containing a VPN-IPv6 address: - whose 8-octet RD is set to zero, and - whose 16-octet IPv6 address is encoded as an IPv4-mapped IPv6 address [V6ADDR] containing the IPv4 address of the advertising BGP speaker."
// RFC 4659 Section 4: "When the 16-octet IPv6 address contained in the BGP Next Hop field is encoded as an IPv4-mapped IPv6 address (see Section 3.2.1.2), the ingress PE MUST use IPv4 tunneling unless explicitly configured to do otherwise."
// RFC 4659 Section 4: "When the 16-octet IPv6 address contained in the BGP Next Hop field is not encoded as an IPv4-mapped address (see Section 3.2.1.1), the ingress PE MUST use IPv6 tunneling."
func unmapNextHop(addr netip.Addr) netip.Addr {
	if addr.Is4In6() {
		return addr.Unmap()
	}
	return addr
}

// ResolveWithTransport performs recursive next-hop resolution for addr while
// collecting any underlay MPLS transport labels encountered along the resolved
// chain in outermost-first order. When a hop carries no explicit labels and
// ldpLookup is non-nil, eligible ordinary unicast hops from LDP-decoratable
// protocols consult ldpLookup(coveringPrefix, path.NextHop).
//
// RFC 4659 Section 3.2.1.2, Section 4: IPv4-mapped IPv6 next hops
// (::ffff:a.b.c.d) are unmapped to IPv4 so table-254 lookup matches IPv4
// transport routes and LDP label bindings while native IPv6 hops stay IPv6.
func (r *nhResolver) ResolveWithTransport(addr netip.Addr, ldpLookup func(netip.Prefix, netip.Addr) (uint32, bool)) ResolvedNH {
	if r == nil {
		return ResolvedNH{}
	}
	if !addr.IsValid() {
		return ResolvedNH{}
	}

	var totalMetric uint32
	var perHopLabels [][]uint32

	current := unmapNextHop(addr)
	for range maxRecursionDepth {
		path, coveringPrefix, found := r.rib.LPM(familyForAddr(current), current)
		if !found {
			return ResolvedNH{}
		}
		if path.RouteType.Discards() {
			return ResolvedNH{}
		}
		totalMetric += path.Metric

		path.NextHop = unmapNextHop(path.NextHop)
		if hopLabels, ok := hopTransportLabels(path, coveringPrefix, ldpLookup); ok && len(hopLabels) > 0 {
			perHopLabels = append(perHopLabels, hopLabels)
		}

		if !path.NextHop.IsValid() {
			// Connected route: current is the directly-reachable NH.
			return ResolvedNH{
				DirectNH: current, Interface: path.Interface,
				Metric: totalMetric, Resolved: true,
				TransportLabels: flattenOutermostFirst(perHopLabels),
			}
		}
		if path.OnLink {
			return ResolvedNH{
				DirectNH: path.NextHop, Interface: path.Interface, OnLink: true,
				Metric: totalMetric, Resolved: true,
				TransportLabels: flattenOutermostFirst(perHopLabels),
			}
		}

		if path.NextHop == current {
			// Self-referencing route prevents infinite loop.
			return ResolvedNH{}
		}

		current = path.NextHop
	}

	return ResolvedNH{}
}

func hopTransportLabels(path locrib.Path, coveringPrefix netip.Prefix, ldpLookup func(netip.Prefix, netip.Addr) (uint32, bool)) ([]uint32, bool) {
	if len(path.Labels) > 0 {
		imposed := imposedLabels(path.Labels)
		return imposed, len(imposed) > 0
	}
	if ldpLookup == nil {
		return nil, false
	}
	if path.SRv6SID.IsValid() {
		return nil, false
	}
	if !path.NextHop.IsValid() {
		return nil, false
	}
	if !isOrdinaryUnicastRouteType(path.RouteType) {
		return nil, false
	}
	decoratable, known := redistevents.LDPDecoratable(path.Source)
	if !known {
		return nil, false
	}
	if !decoratable {
		return nil, false
	}
	lbl, ok := ldpLookup(coveringPrefix, path.NextHop)
	if !ok {
		return nil, false
	}
	return []uint32{lbl}, true
}

func flattenOutermostFirst(perHop [][]uint32) []uint32 {
	if len(perHop) == 0 {
		return nil
	}
	total := 0
	for _, labels := range perHop {
		total += len(labels)
	}
	out := make([]uint32, 0, total)
	for _, labels := range slices.Backward(perHop) {
		out = append(out, labels...)
	}
	return out
}

// Track registers that dependent needs nextHop for resolution. When nextHop
// changes (reachability or metric), the caller should re-evaluate dependent.
func (r *nhResolver) Track(nextHop netip.Addr, dependent nhDependent) {
	nextHop = unmapNextHop(nextHop)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tracking[nextHop] == nil {
		r.tracking[nextHop] = make(map[nhDependent]struct{})
	}
	r.tracking[nextHop][dependent] = struct{}{}
}

// Untrack removes the dependency of dependent on nextHop.
func (r *nhResolver) Untrack(nextHop netip.Addr, dependent nhDependent) {
	nextHop = unmapNextHop(nextHop)
	r.mu.Lock()
	defer r.mu.Unlock()
	if deps, ok := r.tracking[nextHop]; ok {
		delete(deps, dependent)
		if len(deps) == 0 {
			delete(r.tracking, nextHop)
		}
	}
}

// hasTracking reports whether any dependent route currently references this resolver.
func (r *nhResolver) hasTracking() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.tracking) > 0
}

// Dependents returns all prefixes, of any table, that depend on the given
// next-hop.
func (r *nhResolver) Dependents(nextHop netip.Addr) []nhDependent {
	nextHop = unmapNextHop(nextHop)
	r.mu.RLock()
	defer r.mu.RUnlock()
	deps := r.tracking[nextHop]
	if len(deps) == 0 {
		return nil
	}
	result := make([]nhDependent, 0, len(deps))
	for dependent := range deps {
		result = append(result, dependent)
	}
	return result
}

// IGPMetric follows RFC 7311 Section 3.4.3's recursive BGP resolution. An IGP
// route's metric already spans its whole path; following its forwarding gateway
// and adding another metric would count links twice.
func (r *nhResolver) IGPMetric(addr netip.Addr) igpcost.Distance {
	if r == nil {
		return igpcost.Distance{}
	}
	return igpcost.Resolve(r.rib, unmapNextHop(addr))
}

// CoveredNHs returns tracked roots whose recursive chain intersects prefix.
// Tracking only the root address would miss a terminal covering-route change.
func (r *nhResolver) CoveredNHs(prefix netip.Prefix) []netip.Addr {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []netip.Addr
	for nh := range r.tracking {
		if r.chainCovered(nh, prefix) {
			result = append(result, nh)
		}
	}
	return result
}

func (r *nhResolver) chainCovered(current netip.Addr, prefix netip.Prefix) bool {
	current = unmapNextHop(current)
	for range maxRecursionDepth {
		if prefix.Contains(current) {
			return true
		}
		path, _, found := r.rib.LPM(familyForAddr(current), current)
		if !found {
			return false
		}
		if path.RouteType.Discards() {
			return false
		}
		if path.OnLink {
			return false
		}
		nextHop := unmapNextHop(path.NextHop)
		if !nextHop.IsValid() {
			return false
		}
		if nextHop == current {
			return false
		}
		current = nextHop
	}
	return false
}

func familyForAddr(addr netip.Addr) family.Family {
	if addr.Is4() {
		return family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}
	}
	return family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast}
}

func familyForPrefix(p netip.Prefix) family.Family {
	return familyForAddr(p.Addr())
}
