// Design: docs/architecture/route-selection.md -- prospective next-hop resolution
// Related: entry.go, policy.go, distance.go -- the same rules used by insertion
package locrib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// PreviewSelected returns the selected path if offered replaced its contribution
// at prefix. It applies the normal import and distance rules without storing a
// path, accounting an offer or emitting an event. The returned path and its slices
// are read-only. Nil, an invalid prefix or an invalid offer answers no selection.
// Safe for concurrent use; a caller needing a stable view MUST check the RIB revision.
func (r *RIB) PreviewSelected(fam family.Family, prefix netip.Prefix, offered Path) (Path, bool) {
	if r == nil {
		return Path{}, false
	}
	if !prefix.IsValid() {
		return Path{}, false
	}
	if !offered.Valid() {
		return Path{}, false
	}
	offered.Stale = false // Insert owns the mark and clears it.
	offered = admit(ribpolicy.Current(), fam, prefix, offered)
	offered.AdminDistance = resolvedDistance(offered)
	var best Path
	found := false
	// The fold below ranks two paths at a time, so the aggregate that stands in
	// the whole group is found first and its rule applied to every path.
	var aggregate Path
	standing := isStandingAggregate(&offered)
	if standing {
		aggregate = offered
	}
	consider := func(path Path) {
		if standing && supersedes(&aggregate, &path) {
			return
		}
		pair := [2]Path{best, path}
		index := selectBest(pair[:])
		if index >= 0 {
			best, found = pair[index], true
		}
	}
	replaced := false
	r.Inspect(fam, prefix, func(group PathGroup) {
		for i := range group.Paths {
			if standing {
				break
			}
			path := &group.Paths[i]
			if path.key() == offered.key() {
				continue // offered takes its place.
			}
			if isStandingAggregate(path) {
				aggregate, standing = *path, true
			}
		}
		for i := range group.Paths {
			path := &group.Paths[i]
			if path.key() == offered.key() {
				consider(offered)
				replaced = true
				continue
			}
			consider(*path)
		}
	})
	if !replaced {
		consider(offered)
	}
	return best, found
}

// standingAggregate returns the index of the aggregate this router made that
// stands in paths, or -1. BGP alone makes one, under one instance, so there is
// never a second.
func standingAggregate(paths []Path) int {
	for i := range paths {
		if isStandingAggregate(&paths[i]) {
			return i
		}
	}
	return -1
}

// isStandingAggregate reports whether path is an aggregate that can be selected.
// One an import chain hides supersedes nothing.
func isStandingAggregate(path *Path) bool {
	return path.LocalAggregate && path.Valid() && !path.Hidden
}

// supersedes reports whether the standing aggregate takes path out of the
// selection: path is another route of the same source.
func supersedes(aggregate, path *Path) bool {
	return path.Source == aggregate.Source && !path.LocalAggregate
}
