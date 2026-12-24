// Design: docs/architecture/rib/unified-locrib.md -- connected prefixes offered to redistribution
// Related: connected.go -- announceID, which offers one route

package connected

import (
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// tableRoute is one connected prefix in one route table.
type tableRoute struct {
	table  uint32
	prefix netip.Prefix
}

// String answers the prefix, with its table when that is not the main one.
func (r tableRoute) String() string {
	if r.table == networkinstance.DefaultTableID {
		return r.prefix.String()
	}
	var text textbuf.Buffer
	text.Str(r.prefix.String()).Str(" of table ").Uint32(r.table)
	return text.String()
}

// currentRoutes answers every connected prefix an address covers now: those of the
// default instance, then those of each named instance in the order of the tables.
func (o *routeObserver) currentRoutes() []tableRoute {
	o.mu.Lock()
	defer o.mu.Unlock()
	routes := appendTableRoutes(nil, networkinstance.DefaultTableID, o.prefixes)
	for _, table := range slices.Sorted(maps.Keys(o.members)) {
		routes = appendTableRoutes(routes, table, o.members[table])
	}
	return routes
}

// appendTableRoutes appends each prefix of one table that an address covers.
func appendTableRoutes(routes []tableRoute, table uint32, prefixes prefixSet) []tableRoute {
	for prefix, covering := range prefixes {
		if len(covering) > 0 {
			routes = append(routes, tableRoute{table: table, prefix: prefix})
		}
	}
	return routes
}
