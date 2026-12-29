// Design: docs/architecture/rib/unified-locrib.md -- refusing one source's changes
// Related: manager.go -- insert, Remove and removeShardChunk, which ask has under the shard lock
// Related: table_set.go -- TableSet, whose stores share one refusedSources

package locrib

import (
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/redistevents"
)

// refusedSources holds the sources whose changes a Loc-RIB no longer takes. The
// stores of one TableSet share one value, so a store created after a refusal is
// bound by it. The list is replaced whole and never edited in place: while no
// source is refused, a lookup costs one atomic load and a nil check.
//
// Safe for concurrent use.
type refusedSources struct {
	list atomic.Pointer[[]redistevents.ProtocolID]
}

// has reports whether source is refused. A writer MUST ask under the shard lock
// it changes the shard under: RefuseSource relies on that to wait for it.
func (s *refusedSources) has(source redistevents.ProtocolID) bool {
	refused := s.list.Load()
	if refused == nil {
		return false
	}
	return slices.Contains(*refused, source)
}

// add refuses source. Adding it again does nothing.
func (s *refusedSources) add(source redistevents.ProtocolID) {
	for {
		current := s.list.Load()
		var next []redistevents.ProtocolID
		if current != nil {
			if slices.Contains(*current, source) {
				return
			}
			next = slices.Clone(*current)
		}
		next = append(next, source)
		if s.list.CompareAndSwap(current, &next) {
			return
		}
	}
}

// RefuseSource makes every table of s, those created later included, refuse
// each later change of source: its inserts, stale ones included, its removals
// and the sweeps of its stale paths change nothing and dispatch nothing. The
// paths it holds stay as they are and still compete, and Reselect still ranks
// them. When RefuseSource returns, every change of source that was being applied
// has been dispatched, so none follows.
//
// Nothing lifts a refusal. The caller is a planned restart whose process ends
// next: the sessions it closes then withdraw nothing from the forwarding plane.
//
// The caller MUST pass a registered source. It MUST NOT hold a lock an OnChange
// subscriber takes, and MUST NOT call from an OnChange handler: RefuseSource
// takes each shard lock in turn. Safe for concurrent use.
func (s *TableSet) RefuseSource(source redistevents.ProtocolID) {
	if source == redistevents.ProtocolUnspecified {
		panic("BUG: locrib: RefuseSource names no source")
	}
	s.main.refused.add(source)
	// A store or a family created from here on is absent from these walks, and
	// its first writer sees the refusal.
	for _, rib := range s.Tables() {
		rib.joinWriters()
	}
}

// joinWriters returns once every writer that held a shard of r when it was
// called has let go of it.
func (r *RIB) joinWriters() {
	for _, fs := range r.familySnapshot() {
		for i := range fs.shards {
			fs.shards[i].mu.Lock()
			fs.shards[i].mu.Unlock() //nolint:gocritic,staticcheck // badLock, SA2001: the empty critical section joins the writer that passed the check before the refusal
		}
	}
}
