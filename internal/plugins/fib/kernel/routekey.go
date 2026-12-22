// Design: docs/architecture/core-design.md -- FIB kernel plugin
// Overview: fibkernel.go -- the ownership maps a routeKey indexes

package fibkernel

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// mainTableID is Linux's RT_TABLE_MAIN, the number the kernel lists the main
// table under and the table of the default network instance.
const mainTableID = networkinstance.DefaultTableID

// routeKey names one route Ze owns in the kernel. The same prefix in two
// tables is two routes, and nothing done to one touches the other. table is
// the kernel's own number, mainTableID for the main table. Table 0 is
// RT_TABLE_UNSPEC, which no route Ze owns and no kernel listing carries: a key
// has it only in the report of a refused change (refuseTablelessLocked).
type routeKey struct {
	prefix string
	table  uint32
}

// changeKey names the route change is about.
func changeKey(change *incomingChange) routeKey {
	return routeKey{prefix: change.Prefix.String(), table: change.TableID}
}

// String is the name a report gives the route: the prefix alone in the main
// table, and the prefix with its table in any other.
func (key routeKey) String() string {
	if key.table == mainTableID {
		return key.prefix
	}
	var tb textbuf.Buffer
	tb.Str(key.prefix).Str(" table ").Uint(uint64(key.table))
	return tb.String()
}

// compareRouteKeys orders routes by prefix, then by table.
func compareRouteKeys(a, b routeKey) int {
	return cmp.Or(strings.Compare(a.prefix, b.prefix), cmp.Compare(a.table, b.table))
}

// sortedRouteKeys answers the keys of routes in order, so what a report calls
// the first failure does not depend on map order.
func sortedRouteKeys[V any](routes map[routeKey]V) []routeKey {
	return slices.SortedFunc(maps.Keys(routes), compareRouteKeys)
}
