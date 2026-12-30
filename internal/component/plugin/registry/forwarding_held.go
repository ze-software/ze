// Design: docs/architecture/fib/README.md -- the routes the kernel still holds
// Related: registry.go -- Registration.PreservesForwardingState, ForwardingStateFamilies, HoldsForwardingState

package registry

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/family"
)

// ForwardingRoute names one route a routing protocol asks the forwarding planes
// about.
type ForwardingRoute struct {
	// Prefix is the destination.
	Prefix netip.Prefix
	// Table is the kernel number of the route table that holds the route,
	// networkinstance.DefaultTableID for the main table. The caller MUST set
	// it: no plane holds a route in table 0.
	Table uint32
	// NextTables lists the table each redirect of the route names, and is
	// empty for a route whose every next hop is an address or a device. A
	// redirect is a next hop that makes the plane look the packet up again in
	// another table. The caller MUST list every one of them: a plane reads
	// here, and not in its own route, that it has to look at that table.
	NextTables []uint32
}

// ForwardingStatePreserved reports whether one of writers keeps the routes it
// installed in the forwarding plane after ze stops, under the given
// configuration tree. writers names the FIB writers that run for tree. The
// registry cannot read a configuration, so the caller hands them over: a start
// asks config.FIBWritersThatWillRun, and a running daemon LoadedPlugins. A plugin
// that does not run is not asked.
//
// tree is the whole lowered configuration, and each plugin reads its own
// config root out of it. One forwarding plane that retains the routes is enough
// for them to be there when ze comes back. It is not enough to tell a neighbor so
// (PreservedFamilies).
//
// With no writer the answer is false: nothing installs a route into a plane that
// outlives ze.
func ForwardingStatePreserved(tree map[string]any, writers []string) bool {
	return len(preservingPlanes(tree, writers)) > 0
}

// PreservedFamilies answers the address families whose routes stay in every
// forwarding plane that has them after ze stops, under tree: at least one of
// writers declares the family, and each one that declares it keeps its routes. A
// family is listed once.
//
// It is stricter than ForwardingStatePreserved and ForwardingStateHeld. Those say
// which routes are still there, so that ze can put them back. This one is what a
// protocol may tell its neighbors, and their traffic can enter any of the planes.
func PreservedFamilies(tree map[string]any, writers []string) []family.Family {
	var families []family.Family
	for _, plane := range preservingPlanes(tree, writers) {
		for _, fam := range plane.families {
			if slices.Contains(families, fam) {
				continue
			}
			if len(WritersLosingFamily(tree, writers, fam)) > 0 {
				continue
			}
			families = append(families, fam)
		}
	}
	return families
}

// WritersLosingFamily answers those of writers that declare fam and do not claim to
// keep their routes after ze stops, under tree, by name. The plane of such a writer
// can still hold them: nobody checked.
func WritersLosingFamily(tree map[string]any, writers []string, fam family.Family) []string {
	planes := preservingPlanes(tree, writers)
	return slices.DeleteFunc(WritersDeclaringFamily(writers, fam), func(name string) bool {
		return slices.ContainsFunc(planes, func(plane preservingPlane) bool { return plane.name == name })
	})
}

// WritersDeclaringFamily answers those of writers that declare fam in their
// ForwardingStateFamilies, by name. Such a writer puts routes of the family in a
// forwarding plane. Whether they stay there after a stop is another question
// (PreservedFamilies). writers names the FIB writers that run
// (ForwardingStatePreserved).
func WritersDeclaringFamily(writers []string, fam family.Family) []string {
	mu.RLock()
	defer mu.RUnlock()

	var declaring []string
	for _, name := range writers {
		reg, registered := plugins[name]
		if !registered {
			continue
		}
		if slices.Contains(reg.ForwardingStateFamilies, fam) {
			declaring = append(declaring, name)
		}
	}
	slices.Sort(declaring)
	return declaring
}

// ForwardingStateHeld answers which of routes the forwarding planes still hold,
// under the given configuration tree and the FIB writers that run for it
// (ForwardingStatePreserved). The answer at an index is about the route
// at that index, and there is always one for each route.
//
// A route is held only when every writer whose PreservesForwardingState says
// yes holds it, because the route forwards only where it is installed. A plugin
// that flushes its routes is not asked. With no preserving plugin, nobody is
// asked and nothing is held.
//
// On an error every answer is false: a preserving plugin that declares no
// HoldsForwardingState, or that could not look, holds nothing. The caller MUST
// report that error, because the answer alone reads the same as routes that are
// gone.
//
// Each plugin reads its forwarding plane, so this MUST NOT run for each route
// or on a hot path. Safe for concurrent use.
func ForwardingStateHeld(tree map[string]any, writers []string, routes []ForwardingRoute) ([]bool, error) {
	held := make([]bool, len(routes))
	if len(routes) == 0 {
		return held, nil
	}
	planes := preservingPlanes(tree, writers)
	if len(planes) == 0 {
		return held, nil
	}

	answers := make([][]bool, 0, len(planes))
	var errs error
	for _, plane := range planes {
		answer, err := plane.ask(routes)
		if err != nil {
			errs = errors.Join(errs, err)
			continue
		}
		answers = append(answers, answer)
	}
	if errs != nil {
		return held, errs
	}
	for i := range held {
		held[i] = !slices.ContainsFunc(answers, func(answer []bool) bool { return !answer[i] })
	}
	return held, nil
}

// preservingPlane is one plugin that keeps its routes in the forwarding plane,
// with the families it declares and its answer about the routes, nil when it
// declares none.
type preservingPlane struct {
	name     string
	families []family.Family
	holds    func(routes []ForwardingRoute) ([]bool, error)
}

// preservingPlanes answers those of writers that preserve their routes under tree,
// by name. The registry lock is held for the configuration question alone:
// holds reads a forwarding plane, and nothing may wait on the registry for that.
func preservingPlanes(tree map[string]any, writers []string) []preservingPlane {
	mu.RLock()
	defer mu.RUnlock()

	var planes []preservingPlane
	for _, name := range writers {
		reg, registered := plugins[name]
		if !registered {
			continue
		}
		if reg.PreservesForwardingState == nil {
			continue
		}
		if !reg.PreservesForwardingState(tree) {
			continue
		}
		planes = append(planes, preservingPlane{name: name, families: reg.ForwardingStateFamilies, holds: reg.HoldsForwardingState})
	}
	slices.SortFunc(planes, func(a, b preservingPlane) int { return cmp.Compare(a.name, b.name) })
	return planes
}

// ask answers what the plane holds of routes, one answer for each route.
func (p preservingPlane) ask(routes []ForwardingRoute) ([]bool, error) {
	if p.holds == nil {
		return nil, fmt.Errorf("plugin %q keeps its routes when ze stops and cannot say which it still holds", p.name)
	}
	answer, err := p.holds(routes)
	if err != nil {
		return nil, fmt.Errorf("plugin %q could not read which routes it still holds: %w", p.name, err)
	}
	if len(answer) != len(routes) {
		return nil, fmt.Errorf("plugin %q gave %d answers for %d routes", p.name, len(answer), len(routes))
	}
	return answer, nil
}
