// Design: docs/architecture/rib/unified-locrib.md -- `| limit table` names a route table, and a row can have its number alone
// Related: table_name.go -- TableNumber, NumberedTable

package ribrows

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routingtable"
)

// publishTables publishes the network instances red (1001) and shared (1002),
// and the routing tables customers (100) and shared (200), for one test.
func publishTables(t *testing.T) {
	t.Helper()
	instances, tables := networkinstance.GetRegistry(), routingtable.GetRegistry()
	t.Cleanup(func() { networkinstance.SetRegistry(instances) })
	t.Cleanup(func() { routingtable.SetRegistry(tables) })
	published, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "red", TableID: 1001}, {Name: "shared", TableID: 1002}})
	if err != nil {
		t.Fatal(err)
	}
	networkinstance.SetRegistry(published)
	routingtable.SetRegistry(routingtable.New(map[string]uint32{"customers": 100, "shared": 200}))
}

// VALIDATES: a name of `| limit table` answers the number of its table: default
// the main one, a network instance its own, a routing table its own, and a name
// both have the one of the instance, whose routes the Loc-RIB holds. A process
// with no registry, as a forked plugin, knows default alone.
// PREVENTS: default answered as table 0, which no row has.
//
// MUTATION: read routingtable before the instances in TableNumber, and shared
// answers 200 and default 0. Remove the test for an empty name, and "" answers 0.
func TestTableNumber(t *testing.T) {
	publishTables(t)
	for name, want := range map[string]uint32{"default": 254, "red": 1001, "customers": 100, "shared": 1002} {
		if number, known := TableNumber(name); !known || number != want {
			t.Errorf("TableNumber(%q) = %d, %t, want %d", name, number, known, want)
		}
	}
	for _, name := range []string{"", "nosuch", "1001"} {
		if number, known := TableNumber(name); known {
			t.Errorf("TableNumber(%q) = %d, want an unknown name", name, number)
		}
	}

	networkinstance.SetRegistry(nil)
	routingtable.SetRegistry(nil)
	if number, known := TableNumber("default"); !known || number != 254 {
		t.Errorf("with no registry default = %d, %t, want 254", number, known)
	}
	if number, known := TableNumber("red"); known {
		t.Errorf("with no registry red = %d, want an unknown name", number)
	}
}

// VALIDATES: NumberedTable turns `| limit table <name>` into the number of the
// table, hands every other operation on as it is, and refuses a name that
// nothing has.
// PREVENTS: a name whose table left the configuration after the dispatcher
// judged it, answered with no rows.
//
// MUTATION: answer args for an unknown name, and the refusal goes. Answer args
// before the lookup, and red stays a name.
func TestNumberedTable(t *testing.T) {
	publishTables(t)
	for _, tc := range []struct {
		operation  string
		args, want []string
	}{
		{OperationLimit, []string{KeyTable, "red"}, []string{KeyTableID, "1001"}},
		{OperationLimit, []string{KeyTable, "default"}, []string{KeyTableID, "254"}},
		{OperationLimit, []string{KeyTableID, "1002"}, []string{KeyTableID, "1002"}},
		{OperationLimit, []string{KeyPrefix, "red"}, []string{KeyPrefix, "red"}},
		{ViewBest, nil, nil},
	} {
		args, err := NumberedTable(tc.operation, tc.args)
		if err != nil {
			t.Fatalf("| %s %v: %v", tc.operation, tc.args, err)
		}
		if !slices.Equal(args, tc.want) {
			t.Errorf("| %s %v became %v, want %v", tc.operation, tc.args, args, tc.want)
		}
	}
	args, err := NumberedTable(OperationLimit, []string{KeyTable, "nosuch"})
	if err == nil {
		t.Fatalf("| limit table nosuch became %v, want a refusal", args)
	}
	if !strings.Contains(err.Error(), "nosuch") {
		t.Errorf("the refusal does not name the value: %v", err)
	}
}
