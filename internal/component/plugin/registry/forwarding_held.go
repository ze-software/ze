// Design: docs/architecture/fib/README.md -- the routes the kernel still holds
// Related: registry.go -- Registration.HoldsForwardingState, ForwardingStatePreserved

package registry

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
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

// ForwardingStateHeld answers which of routes the forwarding planes still hold,
// under the given configuration tree. The answer at an index is about the route
// at that index, and there is always one for each route.
//
// A route is held only when every plugin whose PreservesForwardingState says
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
func ForwardingStateHeld(tree map[string]any, routes []ForwardingRoute) ([]bool, error) {
	held := make([]bool, len(routes))
	if len(routes) == 0 {
		return held, nil
	}
	planes := preservingPlanes(tree)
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
// with its answer about them, nil when it declares none.
type preservingPlane struct {
	name  string
	holds func(routes []ForwardingRoute) ([]bool, error)
}

// preservingPlanes answers the plugins that preserve their routes under tree,
// by name. The registry lock is held for the configuration question alone:
// holds reads a forwarding plane, and nothing may wait on the registry for that.
func preservingPlanes(tree map[string]any) []preservingPlane {
	mu.RLock()
	defer mu.RUnlock()

	var planes []preservingPlane
	for name, reg := range plugins {
		if reg.PreservesForwardingState == nil {
			continue
		}
		if !reg.PreservesForwardingState(tree) {
			continue
		}
		planes = append(planes, preservingPlane{name: name, holds: reg.HoldsForwardingState})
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
