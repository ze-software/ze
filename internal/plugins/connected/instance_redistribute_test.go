// Design: docs/architecture/rib/unified-locrib.md -- connected prefixes offered to redistribution
// Related: instance.go -- applyInstanceAddr
// Related: table_route.go -- currentRoutes, the set a replay and a stop offer

package connected

import (
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// batchLines answers one line for each entry of batch: the action, the table and the
// replay it answers.
func batchLines(batch *redistevents.RouteChangeBatch) []string {
	lines := make([]string, 0, len(batch.Entries))
	for i := range batch.Entries {
		action := "remove "
		if batch.Entries[i].Action == redistevents.ActionAdd {
			action = "add "
		}
		line := action + strconv.FormatUint(uint64(batch.Entries[i].Table), 10)
		if batch.ReplayID != 0 {
			line += " replay " + strconv.FormatUint(batch.ReplayID, 10)
		}
		lines = append(lines, line)
	}
	return lines
}

// offered keeps the lines (batchLines) of each batch o publishes from here on. fail
// makes the publication of a line fail.
func offered(o *routeObserver, fail func(line string) bool) *[]string {
	lines := &[]string{}
	o.publish = func(batch *redistevents.RouteChangeBatch) (int, error) {
		for _, line := range batchLines(batch) {
			*lines = append(*lines, line)
			if fail != nil && fail(line) {
				return 0, errors.New("the engine refused it")
			}
		}
		return 1, nil
	}
	return lines
}

// VALIDATES: spec-vrf-4a step 6 -- connected offers the prefix of an instance with the table
// of the instance, when its first address comes, in a replay, and when its last address goes.
// The same prefix in the main table is offered as before, with 254. A stop withdraws both,
// and a stop that fails offers both again.
// PREVENTS: a rule `import connected` in red that moves nothing, a prefix of red offered as
// one of the main table, and a prefix that stays with a neighbor after its member left.
//
// MUTATION: drop one of the two announce calls of applyInstanceAddr. Write DefaultTableID in
// place of route.table in announceID. Leave o.members out of currentRoutes. Restore
// o.prefixes alone in retire.
func TestConnectedEmitsInstanceTables(t *testing.T) {
	tables := locrib.NewTableSet()
	o := newRouteObserver(nil)
	o.setLocRIB(tables.Main(), nil)
	o.setInstanceStores(localInstanceStores(tables))
	refused := "remove 1001"
	failing := false
	lines := offered(o, func(line string) bool { return failing && line == refused })
	step := func(name string, run func(), want ...string) {
		t.Helper()
		*lines = nil
		run()
		require.Equal(t, want, *lines, name)
	}
	deliver := func(event, device string, table uint32) func() {
		return func() {
			t.Helper()
			require.NoError(t, o.handleEvent(addressEvent(t, event, device, table)))
		}
	}

	step("first address of red", deliver(ifaceevents.EventInstanceAddrAdded, "eth1", 1001), "add 1001")
	step("second device of red", deliver(ifaceevents.EventInstanceAddrAdded, "eth3", 1001))
	step("same prefix in the main table", deliver(ifaceevents.EventAddrAdded, "eth0", 0), "add 254")
	step("same prefix in blue", deliver(ifaceevents.EventInstanceAddrAdded, "eth2", 1002), "add 1002")
	step("replay", func() { require.NoError(t, o.reemitAll(7)) }, "add 254 replay 7", "add 1001 replay 7", "add 1002 replay 7")
	step("blue loses its member", deliver(ifaceevents.EventInstanceAddrRemoved, "eth2", 1002), "remove 1002")
	step("red keeps one device", deliver(ifaceevents.EventInstanceAddrRemoved, "eth1", 1001))
	step("replay without blue", func() { require.NoError(t, o.reemitAll(8)) }, "add 254 replay 8", "add 1001 replay 8")

	failing = true
	step("a stop that fails", func() { require.ErrorContains(t, o.retire(), "10.0.0.0/24 of table 1001") },
		"remove 254", "remove 1001", "add 254", "add 1001")
	failing = false
	step("a stop", func() { require.NoError(t, o.retire()) }, "remove 254", "remove 1001")
}
