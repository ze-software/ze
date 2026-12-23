// Design: docs/architecture/rib/unified-locrib.md -- path group, entry and best selection
// Related: candidate.go -- Path value type stored in each PathGroup

package locrib

// PathGroup holds every Path contributed to one (family, prefix) by every
// source (protocol + instance), plus the index of the currently selected
// best Path. Best is stored as an index, not a pointer, so mutating the
// underlying slice does not leave a dangling reference.
//
// PathGroup is stored by VALUE in store.Store. Remove and Reselect mutate it
// in place through store.Modify; insert reads it with Lookup and writes it
// back with Insert, under the same shard lock. The Paths slice is
// heap-allocated, so an append keeps working across both as long as the
// backing array is retained.
type PathGroup struct {
	// Paths are the per-source route contributions for this prefix.
	// Typical cardinality is 1-3 (one or two protocols per prefix).
	Paths []Path

	// Best is the index into Paths of the currently selected best path,
	// or -1 when no valid Path that is not hidden exists.
	Best int
}

// upsert inserts or replaces the Path at its (Source, Instance) key and
// recomputes Best. p has already passed the import gate (admit), so its Hidden
// flag and set actions are the RIB's own. The caller MUST resolve AdminDistance
// once before comparing the effective path and passing that same value here.
func (g *PathGroup) upsert(p Path) {
	k := p.key()
	for i := range g.Paths {
		if g.Paths[i].key() == k {
			accountStored(&g.Paths[i], &p, false)
			g.Paths[i] = p
			g.Best = selectBest(g.Paths)
			return
		}
	}
	accountStored(nil, &p, false)
	g.Paths = append(g.Paths, p)
	g.Best = selectBest(g.Paths)
}

// remove deletes the Path matching (source, instance). Returns true if a
// removal happened; updates Best afterward.
func (g *PathGroup) remove(k pathKey) bool {
	for i := range g.Paths {
		if g.Paths[i].key() != k {
			continue
		}
		accountRemoved(&g.Paths[i])
		last := len(g.Paths) - 1
		g.Paths[i] = g.Paths[last]
		g.Paths = g.Paths[:last]
		g.Best = selectBest(g.Paths)
		return true
	}
	return false
}

// best returns the currently selected best Path plus a bool indicating
// whether a valid best exists.
func (g *PathGroup) best() (Path, bool) {
	if g.Best < 0 || g.Best >= len(g.Paths) {
		return Path{}, false
	}
	p := g.Paths[g.Best]
	if !p.Valid() {
		return Path{}, false
	}
	return p, true
}

// selectBest returns the index of the best Path in paths, or -1 when the
// slice is empty or every Path is invalid.
//
// Ordering: lower AdminDistance wins; on tie, lower Metric wins; on further
// tie, first seen wins (stable). Invalid Paths (Source == ProtocolUnspecified)
// and hidden Paths (an import chain rejected them) are skipped, so a group
// whose every path is hidden has no best, exactly like an empty one, and its
// subscribers see ChangeRemove.
//
// A path its source's own aggregate supersedes is skipped before the ranking.
// Ranking it instead has no consistent answer: with the default distances an
// external BGP route beats OSPF, OSPF beats the aggregate, and the aggregate
// must beat the external BGP route.
//
// RFC 4632 Section 5.1: "A router that generates an aggregate route for multiple, more-specific routes must discard packets that match the aggregate route, but not any of the more-specific routes."
func selectBest(paths []Path) int {
	aggregate := standingAggregate(paths)
	best := -1
	for i := range paths {
		if !paths[i].Valid() {
			continue
		}
		if paths[i].Hidden {
			continue
		}
		if aggregate >= 0 && supersedes(&paths[aggregate], &paths[i]) {
			continue
		}
		if best < 0 {
			best = i
			continue
		}
		candidate := Preference{Distance: paths[i].AdminDistance, Metric: paths[i].Metric}
		previous := Preference{Distance: paths[best].AdminDistance, Metric: paths[best].Metric}
		if candidate.Before(previous) {
			best = i
		}
	}
	return best
}
