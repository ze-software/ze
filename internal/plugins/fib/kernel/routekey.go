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
// the kernel's own number, mainTableID for the main table. The zero value
// names no route: its table is RT_TABLE_UNSPEC, which no change and no kernel
// listing carries.
type routeKey struct {
	prefix string
	table  uint32
}

// changeKey names the route change is about. The table of change MUST already
// have passed through namedTable.
func changeKey(change *incomingChange) routeKey {
	return routeKey{prefix: change.Prefix.String(), table: change.TableID}
}

// namedTable answers the table a change is for. A change that names no table
// is for the main table. processEvent calls it once where a change enters, so
// every table fib-kernel holds or compares is the kernel's own number.
func namedTable(table uint32) uint32 {
	if table == 0 {
		return mainTableID
	}
	return table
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
