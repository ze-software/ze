// Design: docs/architecture/rib/unified-locrib.md -- stale paths of the previous run
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, retained routes are marked stale, then removed
// Related: candidate.go -- Path.Stale, the mark
// Related: manager.go -- insert, which writes the mark, and removeShardKeys, which sweeps
// Related: table_set.go -- TableSet, one store per route table

package locrib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// InsertStale stores p as a route its source held in the previous run of Ze and
// has not selected again in this one. p competes as any path does: the import
// gate, the distance and the metric apply to it, and selection does not read the
// mark. It returns what Insert returns.
//
// Insert at the same (Source, Instance) replaces the stale path, and dispatches
// a change when that path was the best, even when nothing but the mark differs.
// InsertStale never replaces a path that is not stale: it then stores nothing
// and returns the current best with changed false.
//
// The caller MUST end the wait with RemoveStale or RemoveStaleFamily: a stale
// path nobody re-learns otherwise stays selected.
//
// RFC 4724 Section 4.1: "When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale."
func (r *RIB) InsertStale(fam family.Family, prefix netip.Prefix, p Path) (Path, bool) {
	return r.insert(fam, prefix, p, nil, true)
}

// RemoveStale removes every path of source that is still stale from every table
// of s, and returns how many it removed. The contract is RIB.RemoveStale's.
func (s *TableSet) RemoveStale(source redistevents.ProtocolID) int {
	removed := 0
	for _, rib := range s.Tables() {
		removed += rib.RemoveStale(source)
	}
	return removed
}

// RemoveStale removes every path of source that is still stale, in every family
// of r's table, and returns how many it removed. One table is one network
// instance, so this ends the wait of one instance. Each removal promotes the
// next candidate and dispatches as Remove does. A path of source that is not
// stale, and every path of another source, stays.
//
// It removes nothing once source is refused (TableSet.RefuseSource). A stale path
// inserted while it runs can survive it. The caller MUST NOT hold a lock an
// OnChange subscriber takes. Safe for concurrent use.
//
// RFC 4724 Section 4.1: "After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed."
func (r *RIB) RemoveStale(source redistevents.ProtocolID) int {
	removed := 0
	for fam, fs := range r.familySnapshot() {
		removed += r.removeStaleShards(fam, fs, source, func(uint32) bool { return true })
	}
	return removed
}

// RemoveStaleFamily is RemoveStale for the paths source stores in one family
// under one Path.Instance. A source can store two of its own families under one
// Loc-RIB family and tell them apart by instance, as BGP does with unicast and
// labeled unicast: the end of one wait then leaves the stale paths of the other.
// A source that stores one family under several instances calls it for each.
func (r *RIB) RemoveStaleFamily(fam family.Family, source redistevents.ProtocolID, instance uint32) int {
	r.famMu.RLock()
	fs, ok := r.families[fam]
	r.famMu.RUnlock()
	// refuse-by-default: guards familyShardsFor -- families are allocated lazily on first insert, so an absent family holds no stale path
	if !ok {
		return 0
	}
	return r.removeStaleShards(fam, fs, source, func(have uint32) bool { return have == instance })
}

// removeStaleShards collects the stale paths source holds under the instances
// that match accepts, shard by shard, then removes them in the bounded chunks
// RemoveBatch uses. A path can be replaced by a fresh one between the two steps,
// so the removal looks at the mark again.
func (r *RIB) removeStaleShards(fam family.Family, fs *familyShards, source redistevents.ProtocolID, match func(instance uint32) bool) int {
	removed := 0
	for shardIdx := range fs.shards {
		sh := &fs.shards[shardIdx]
		var keys []RemoveKey
		sh.mu.RLock()
		sh.store.Iterate(func(prefix netip.Prefix, g PathGroup) bool {
			for i := range g.Paths {
				p := &g.Paths[i]
				if p.Stale && p.Source == source && match(p.Instance) {
					keys = append(keys, RemoveKey{Family: fam, Prefix: prefix, Source: source, Instance: p.Instance})
				}
			}
			return true
		})
		sh.mu.RUnlock()
		removed += r.removeShardKeys(fam, sh, shardIdx, keys, true)
	}
	return removed
}

// holdsStale reports whether the path at k is stale.
func (g *PathGroup) holdsStale(k pathKey) bool {
	for i := range g.Paths {
		if g.Paths[i].key() == k {
			return g.Paths[i].Stale
		}
	}
	return false
}
