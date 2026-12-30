// Design: docs/architecture/rib/unified-locrib.md -- IGP next-hop cost seam
// RFC: standards/rfc/short/rfc7311.md -- Sections 3.4.3 and 4.2
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.2.1 mutual recursion

// Package igpcost carries resolved next-hop distances from the unified RIB to
// route selection and advertisement without importing either component.
package igpcost

import (
	"net/netip"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// Distance distinguishes an unknown route from a directly connected zero-cost
// route. Cost includes each recursive BGP route's received AIGP metric and the
// terminal IGP/static distance, never a BGP MED. Recursive identifies the
// recursive procedure, whose computed increment may legitimately be zero.
// It is also set on an unresolved answer whose lookup followed a next hop. An
// unresolved answer with neither it nor RecursionLoop means that no route forwards
// to the address itself.
// MissingAIGP means a recursive BGP route omitted AIGP, so RFC 7311 Section 3.4.3
// forbids carrying the attribute when changing next hop to self.
// RecursionLoop means the lookup returned to a next hop it had already followed,
// so the routes resolve each other or themselves. It is set only when Resolved
// is false. A chain that is too long without a repeat leaves it false.
type Distance struct {
	Cost          uint64
	Resolved      bool
	Recursive     bool
	MissingAIGP   bool
	RecursionLoop bool
}

// Func resolves the interior distance to addr.
type Func func(addr netip.Addr) Distance

// Reader supplies already-selected paths for recursive resolution. LPM results
// and their slices are read-only. Implementations MUST safely answer a miss for
// an unavailable view; callers distinguish synchronization before publication.
// A nil Reader or typed-nil *locrib.RIB supplies no reachability.
type Reader interface {
	LPM(family.Family, netip.Addr) (locrib.Path, netip.Prefix, bool)
}

var fnPtr atomic.Pointer[Func]

// Set registers the lookup. A nil function clears it.
func Set(fn Func) {
	if fn == nil {
		fnPtr.Store(nil)
		return
	}
	fnPtr.Store(&fn)
}

// Lookup uses the registered resolver, or the engine Loc-RIB when none is set.
func Lookup(addr netip.Addr) Distance {
	p := fnPtr.Load()
	if p == nil {
		return Resolve(locrib.Default(), addr)
	}
	return (*p)(addr)
}

// Add saturates rather than wrapping an accumulated distance.
func Add(a, b uint64) uint64 {
	if ^uint64(0)-a < b {
		return ^uint64(0)
	}
	return a + b
}

// Resolve follows received BGP AIGP and recursive static hops, then counts the
// terminal interior metric once. Missing reachability never yields a partial cost.
func Resolve(rib Reader, addr netip.Addr) Distance {
	if rib == nil {
		return Distance{}
	}
	// Resolve accepted a concrete RIB before the reader seam. Preserve its
	// typed-nil contract when Default returns nil in a forked process.
	if local, ok := rib.(*locrib.RIB); ok {
		if local == nil {
			return Distance{}
		}
	}
	return resolve(rib, nil, addr)
}

// resolve keeps one recursive algorithm for ordinary and prospective reads.
// The concrete overlay pointer never enters an interface, so a per-candidate
// preview stays on the caller's stack instead of allocating its selected path.
// The next hops already followed stay in a fixed array for the same reason.
func resolve(rib Reader, prospective *prospectiveReader, addr netip.Addr) Distance {
	if !addr.IsValid() {
		return Distance{}
	}
	const maxHops = 8
	var visited [maxHops]netip.Addr
	var distance Distance
	current := addr.Unmap()
	for hop := range maxHops {
		visited[hop] = current
		fam := family.IPv6Unicast
		if current.Is4() {
			fam = family.IPv4Unicast
		}
		var path locrib.Path
		var found bool
		if prospective != nil {
			path, _, found = prospective.LPM(fam, current)
		} else {
			path, _, found = rib.LPM(fam, current)
		}
		if !found || path.RouteType.Discards() {
			return Distance{Recursive: distance.Recursive, MissingAIGP: distance.MissingAIGP}
		}
		if !path.IsBGP && !path.MetricRecursive {
			distance.Cost = Add(distance.Cost, uint64(path.Metric))
			distance.Resolved = true
			return distance
		}
		distance.Recursive = true
		if path.IsBGP {
			if path.AIGPPresent {
				distance.Cost = Add(distance.Cost, path.AIGP)
			} else {
				distance.MissingAIGP = true
			}
		}
		if !path.NextHop.IsValid() {
			return Distance{Recursive: distance.Recursive, MissingAIGP: distance.MissingAIGP}
		}
		next := path.NextHop.Unmap()
		// RFC 4271 Section 9.1.2.1: "Mutually recursive routes (routes resolving each
		// other or themselves) also fail the resolvability check."
		if slices.Contains(visited[:hop+1], next) {
			return Distance{MissingAIGP: distance.MissingAIGP, RecursionLoop: true}
		}
		current = next
	}
	return Distance{Recursive: distance.Recursive, MissingAIGP: distance.MissingAIGP}
}
