// Design: docs/architecture/rib/unified-locrib.md -- one Loc-RIB, one resolver and one projection per route table.
// Related: nhresolver.go -- nhResolver, the resolver of one table

package sysrib

import (
	"cmp"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// routeTables is what the system RIB reads of the daemon's Loc-RIBs, one store
// per route table. The daemon's *locrib.TableSet is the product's one
// implementation. No method here creates a store, so reading a table no route
// needed leaves the set as it was.
type routeTables interface {
	Lookup(table uint32) (*locrib.RIB, bool)
	Tables() []*locrib.RIB
	OnChange(handler locrib.ChangeHandler) func()
	Reselect()
}

var _ routeTables = (*locrib.TableSet)(nil)

// daemonRouteTables answers the process-wide table set, or a nil interface in a
// forked plugin, where locrib.DefaultTables answers a nil pointer.
func daemonRouteTables() routeTables {
	tables := locrib.DefaultTables()
	if tables == nil {
		return nil
	}
	return tables
}

// gatewayTable answers the table a next hop is looked up in: the one it names,
// or its route's own when it names none. Zero is the documented absence of a
// NextHopTableID. It says nothing about the table the route is in.
func gatewayTable(route, named uint32) uint32 {
	if named == 0 {
		return route
	}
	return named
}

// tableHoldsRoute reports whether a store holds a path for any prefix, a path
// an import chain hid included.
func tableHoldsRoute(store *locrib.RIB) bool {
	holds := false
	for _, fam := range store.Families() {
		store.Iterate(fam, func(netip.Prefix, locrib.PathGroup) bool {
			holds = true
			return false
		})
		if holds {
			return true
		}
	}
	return false
}

// routeTableReader reads one table of the daemon's set. The table can have no
// store when the reader is made, so the store is looked up until it exists. A
// store is never removed (locrib.TableSet), so it is then kept.
type routeTableReader struct {
	tables routeTables
	table  uint32
	store  atomic.Pointer[locrib.RIB]
}

// LPM answers a miss for a table that has no store yet.
func (reader *routeTableReader) LPM(fam family.Family, addr netip.Addr) (locrib.Path, netip.Prefix, bool) {
	store := reader.store.Load()
	if store == nil {
		created, held := reader.tables.Lookup(reader.table)
		// refuse-by-default: guards nhResolver.Resolve -- a table no route needed yet covers nothing.
		if !held {
			return locrib.Path{}, netip.Prefix{}, false
		}
		reader.store.Store(created)
		store = created
	}
	return store.LPM(fam, addr)
}

// trackedHop is a next hop and the table it is looked up in. One address in two
// tables is two next hops.
type trackedHop struct {
	table uint32
	addr  netip.Addr
}

// nhDependent is a prefix that needs a next hop, and the table that holds the
// prefix. It is not always the table the next hop is looked up in: a route can
// name another table for its next hop, and every Service SID is looked up in
// the main table.
type nhDependent struct {
	table  uint32
	prefix netip.Prefix
}

// compareDependents orders dependents by prefix, then by table number.
func compareDependents(a, b nhDependent) int {
	if order := comparePrefixes(a.prefix, b.prefix); order != 0 {
		return order
	}
	return cmp.Compare(a.table, b.table)
}

// nhResolvers holds the next-hop resolver of each table for one consumer
// generation. The main table's always exists. Another table's is made when a
// route first needs it, so a router with no other table reads none. Safe for
// concurrent use; mu is a leaf lock. A nil set resolves nothing.
type nhResolvers struct {
	main *nhResolver
	// reader answers the reader of a table other than main. Nil when the
	// consumer has the main table alone.
	reader func(table uint32) igpcost.Reader

	mu     sync.RWMutex
	others map[uint32]*nhResolver
}

// newNHResolvers returns nil when main is no usable reader (newNHResolver).
func newNHResolvers(main igpcost.Reader, reader func(table uint32) igpcost.Reader) *nhResolvers {
	resolver := newNHResolver(main)
	if resolver == nil {
		return nil
	}
	return &nhResolvers{main: resolver, reader: reader, others: make(map[uint32]*nhResolver)}
}

// localNHResolvers resolves over the daemon's own tables. It panics when the set
// holds no main table, because every table set is built around one.
func localNHResolvers(tables routeTables) *nhResolvers {
	main, held := tables.Lookup(networkinstance.DefaultTableID)
	if !held {
		panic("BUG: the daemon's route tables hold no main table")
	}
	return newNHResolvers(main, func(table uint32) igpcost.Reader {
		return &routeTableReader{tables: tables, table: table}
	})
}

// held answers the resolver of table, or nil when no route needed one yet.
func (set *nhResolvers) held(table uint32) *nhResolver {
	if set == nil {
		return nil
	}
	if table == networkinstance.DefaultTableID {
		return set.main
	}
	set.mu.RLock()
	defer set.mu.RUnlock()
	return set.others[table]
}

// of answers the resolver of table, making it when no route needed it yet. It
// answers nil, which resolves nothing, when the consumer has no reader for it.
func (set *nhResolvers) of(table uint32) *nhResolver {
	if resolver := set.held(table); resolver != nil {
		return resolver
	}
	if set == nil {
		return nil
	}
	if set.reader == nil {
		return nil
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	if resolver := set.others[table]; resolver != nil {
		return resolver
	}
	resolver := newNHResolver(set.reader(table))
	// refuse-by-default: guards nhResolvers.track -- a table with no usable reader resolves nothing, and is asked again next time
	if resolver == nil {
		return nil
	}
	set.others[table] = resolver
	return resolver
}

// track records that dependent needs hop.
func (set *nhResolvers) track(hop trackedHop, dependent nhDependent) {
	if resolver := set.of(hop.table); resolver != nil {
		resolver.Track(hop.addr, dependent)
	}
}

// untrack releases what track recorded.
func (set *nhResolvers) untrack(hop trackedHop, dependent nhDependent) {
	if resolver := set.held(hop.table); resolver != nil {
		resolver.Untrack(hop.addr, dependent)
	}
}

// evictIfUnused removes table's non-default resolver when it holds no tracked
// dependents, preventing stale resolver entries after network-instance deletion.
func (set *nhResolvers) evictIfUnused(table uint32) bool {
	if set == nil {
		return false
	}
	if table == networkinstance.DefaultTableID {
		return false
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	resolver := set.others[table]
	if resolver == nil {
		return false
	}
	if resolver.hasTracking() {
		return false
	}
	delete(set.others, table)
	return true
}

// dependents answers the prefixes, of any table, that need hop.
func (set *nhResolvers) dependents(hop trackedHop) []nhDependent {
	resolver := set.held(hop.table)
	if resolver == nil {
		return nil
	}
	return resolver.Dependents(hop.addr)
}

// covered appends to hops the tracked next hops that prefix of table covers. A
// recursive chain stays in the table it started in, so the other tables'
// resolvers hold none.
func (set *nhResolvers) covered(table uint32, prefix netip.Prefix, hops []trackedHop) []trackedHop {
	resolver := set.held(table)
	if resolver == nil {
		return hops
	}
	for _, addr := range resolver.CoveredNHs(prefix) {
		hops = append(hops, trackedHop{table: table, addr: addr})
	}
	return hops
}

// tableResolver is one resolver of a set and the table it reads.
type tableResolver struct {
	table    uint32
	resolver *nhResolver
}

// all answers every resolver of the set, in table number order.
func (set *nhResolvers) all() []tableResolver {
	set.mu.RLock()
	resolvers := make([]tableResolver, 0, len(set.others)+1)
	resolvers = append(resolvers, tableResolver{table: networkinstance.DefaultTableID, resolver: set.main})
	for table, resolver := range set.others {
		resolvers = append(resolvers, tableResolver{table: table, resolver: resolver})
	}
	set.mu.RUnlock()
	slices.SortFunc(resolvers, func(a, b tableResolver) int { return cmp.Compare(a.table, b.table) })
	return resolvers
}
