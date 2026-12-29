// Design: docs/architecture/rib/unified-locrib.md -- one Loc-RIB per route table
// Related: manager.go -- RIB, the store of one route table
// Related: default.go -- DefaultTables, the process-wide set
// Related: policy.go -- PublishPolicy, which re-judges every table
// Related: refused_source.go -- RefuseSource, which binds every table
// Related: stale.go -- RemoveStale over every table

package locrib

import (
	"cmp"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// TableSet holds one Loc-RIB per route table. A table is named by its number:
// networkinstance.DefaultTableID is the main table, whose store always exists,
// and every other store is created when a route first needs it. One prefix in
// two tables is two routes, each selected inside its own store.
//
// A store is never removed: it keeps its place, empty, once its routes are gone,
// so a *RIB taken from the set stays valid for the life of the set.
//
// Safe for concurrent use. mu guards the map and the subscriptions and is never
// held while a shard lock is taken, so an OnChange handler, which runs under a
// shard lock, may call Table, Lookup or Tables.
type TableSet struct {
	main *RIB

	mu     sync.RWMutex
	tables map[uint32]*RIB // holds main too
	subs   []*tableSubscription
}

// tableSubscription is one handler subscribed to every table. cancels holds the
// function that unsubscribes it from each store it reached.
type tableSubscription struct {
	fn      ChangeHandler
	cancels []func()
}

// NewTableSet creates a set that holds the empty store of the main table.
func NewTableSet() *TableSet {
	main := NewRIB()
	return &TableSet{
		main:   main,
		tables: map[uint32]*RIB{main.TableID(): main},
	}
}

// Main returns the store of the main table.
func (s *TableSet) Main() *RIB { return s.main }

// Table returns the store of table id, creating it when the set has none. It
// refuses a table no route can name (networkinstance.ValidateRouteTable), 0
// included. A new store is subscribed to every handler OnChange registered
// before any caller can reach it, so no handler misses its first change.
//
// A caller that only reads calls Lookup, which creates nothing.
func (s *TableSet) Table(id uint32) (*RIB, error) {
	if rib, ok := s.Lookup(id); ok {
		return rib, nil
	}
	if err := networkinstance.ValidateRouteTable(id); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if rib, ok := s.tables[id]; ok {
		return rib, nil
	}
	rib := newRIB(id)
	// A source RefuseSource refused stays refused in a table created later.
	rib.refused = s.main.refused
	for _, sub := range s.subs {
		sub.cancels = append(sub.cancels, rib.OnChange(sub.fn))
	}
	s.tables[id] = rib
	return rib, nil
}

// Lookup returns the store of table id and true, or nil and false when no route
// has needed that table. It never creates a store.
func (s *TableSet) Lookup(id uint32) (*RIB, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rib, ok := s.tables[id]
	return rib, ok
}

// Tables returns the store of every table, in table number order. A table
// created after the call is not in the answer.
func (s *TableSet) Tables() []*RIB {
	s.mu.RLock()
	out := make([]*RIB, 0, len(s.tables))
	for _, rib := range s.tables {
		out = append(out, rib)
	}
	s.mu.RUnlock()
	slices.SortFunc(out, func(a, b *RIB) int { return cmp.Compare(a.tableID, b.tableID) })
	return out
}

// OnChange registers fn on the store of every table, those created later
// included. Change.TableID names the table of each change. The handler contract
// is RIB.OnChange's, with one addition: stores do not share locks, so fn can run
// for two tables at the same time.
//
// The returned function removes fn from every table. Calling it again does
// nothing. As with RIB.OnChange, a change already being dispatched when it is
// called can still reach fn.
func (s *TableSet) OnChange(fn ChangeHandler) func() {
	if fn == nil {
		return func() {}
	}
	sub := &tableSubscription{fn: fn}
	s.mu.Lock()
	for _, rib := range s.tables {
		sub.cancels = append(sub.cancels, rib.OnChange(fn))
	}
	s.subs = append(s.subs, sub)
	s.mu.Unlock()

	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.Index(s.subs, sub)
		if i < 0 {
			return
		}
		s.subs = slices.Delete(s.subs, i, i+1)
		for _, cancel := range sub.cancels {
			cancel()
		}
	}
}

// Reselect re-judges and re-ranks the stored paths of every table
// (RIB.Reselect). The caller publishes the new distance declaration or policy
// snapshot BEFORE it calls Reselect: a table created during the pass is then
// ranked by the new one from its first insert. The caller MUST NOT hold a lock
// an OnChange subscriber takes.
func (s *TableSet) Reselect() {
	for _, rib := range s.Tables() {
		rib.Reselect()
	}
}
