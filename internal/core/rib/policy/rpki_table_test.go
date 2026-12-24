// Design: docs/architecture/rib/unified-locrib.md -- the local AS of each routing table

package policy

import (
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// TestLocalOriginASPerTable publishes the local AS of two BGP speakers, one in
// each of two routing tables, and clears one.
//
// VALIDATES: K-9 (3) -- each table answers its own AS, a table with no BGP has
// none, and clearing one table leaves the other.
// PREVENTS: a route of an instance validated against the AS of the main table.
//
// MUTATION: store the AS under one fixed table in PublishLocalOriginAS, and it is
// red.
func TestLocalOriginASPerTable(t *testing.T) {
	const redTable, blueTable = uint32(1001), uint32(1002)
	t.Cleanup(func() {
		PublishLocalOriginAS(networkinstance.DefaultTableID, 0)
		PublishLocalOriginAS(redTable, 0)
	})
	check := func(table, want uint32) {
		t.Helper()
		got, ok := LocalOriginAS(table)
		if got != want || ok != (want != 0) {
			t.Fatalf("LocalOriginAS(%d) = %d, %v, want %d", table, got, ok, want)
		}
	}
	PublishLocalOriginAS(networkinstance.DefaultTableID, 65000)
	check(networkinstance.DefaultTableID, 65000)
	check(redTable, 0)
	PublishLocalOriginAS(redTable, 65001)
	check(networkinstance.DefaultTableID, 65000)
	check(redTable, 65001)
	check(blueTable, 0)
	PublishLocalOriginAS(networkinstance.DefaultTableID, 0)
	check(networkinstance.DefaultTableID, 0)
	check(redTable, 65001)

	defer func() {
		if recover() == nil {
			t.Fatal("an AS published for table 0 must panic: table 0 names no table")
		}
	}()
	PublishLocalOriginAS(0, 65000)
}
