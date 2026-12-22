// Design: docs/architecture/rib/unified-locrib.md -- one Loc-RIB per route table.
// Related: route_tables.go -- routeTables, the daemon's set these fixtures stand in for.

package sysrib

import (
	"context"
	"encoding/json"
	"net/netip"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// mainTable is the table of every route a test places in no other.
const mainTable = networkinstance.DefaultTableID

// singleTable is a daemon whose only table is main, over a Loc-RIB the test
// holds. A test of more than one table uses locrib.TableSet itself.
type singleTable struct{ *locrib.RIB }

func (single singleTable) Lookup(table uint32) (*locrib.RIB, bool) {
	return single.RIB, table == mainTable
}

func (single singleTable) Tables() []*locrib.RIB { return []*locrib.RIB{single.RIB} }

// mainOnly answers the tables of a daemon that holds rib alone, and no tables
// for a nil rib, as a forked plugin has none.
func mainOnly(rib *locrib.RIB) routeTables {
	if rib == nil {
		return nil
	}
	return singleTable{rib}
}

// mainResolvers wraps a resolver of the main table as the set a consumer holds.
func mainResolvers(resolver *nhResolver) *nhResolvers {
	return &nhResolvers{main: resolver, others: make(map[uint32]*nhResolver)}
}

// inMain is a dependent route of the main table.
func inMain(prefix netip.Prefix) nhDependent {
	return nhDependent{table: mainTable, prefix: prefix}
}

// candidateRows answers the rows of a main-table candidate scan.
func candidateRows(ctx context.Context, client *routeViewClient, exact netip.Prefix) ([]json.RawMessage, error) {
	scan, err := client.Candidates(ctx, candidateQuery{table: mainTable, exact: exact})
	return scan.rows, err
}
