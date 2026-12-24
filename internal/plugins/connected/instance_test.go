// Design: docs/architecture/rib/unified-locrib.md -- connected prefixes of the network instances
// Related: instance.go -- the store of each named network instance

package connected

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// addressEvent answers the envelope the engine delivers for one event of 10.0.0.1/24. Table
// 0 leaves table-id out, as the events of the default instance do.
func addressEvent(t *testing.T, event, device string, table uint32) string {
	t.Helper()
	var payload any
	inner := ifaceevents.AddrPayload{Name: device, Address: "10.0.0.1", PrefixLength: 24, Family: "ipv4"}
	payload = inner
	if table != 0 {
		payload = ifaceevents.InstanceAddrPayload{AddrPayload: inner, TableID: table}
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	text, err := json.Marshal(rpc.EventEnvelope{Namespace: ifaceevents.Namespace, Event: event, Payload: body})
	require.NoError(t, err)
	return string(text)
}

// holds reports whether the store of table has a path for 10.0.0.0/24.
func holds(tables *locrib.TableSet, table uint32) bool {
	rib, open := tables.Lookup(table)
	if !open {
		return false
	}
	_, held := rib.Lookup(family.IPv4Unicast, netip.MustParsePrefix("10.0.0.0/24"))
	return held
}

// redistributed answers the action of each route-change the bus carried.
func redistributed(t *testing.T, bus *recordingBus) []redistevents.RouteAction {
	t.Helper()
	bus.mu.Lock()
	defer bus.mu.Unlock()
	var actions []redistevents.RouteAction
	for _, emitted := range bus.emits {
		batch, ok := emitted.payload.(*redistevents.RouteChangeBatch)
		require.True(t, ok, "payload is %T", emitted.payload)
		for i := range batch.Entries {
			actions = append(actions, batch.Entries[i].Action)
		}
	}
	return actions
}

// VALIDATES: spec-vrf-3-linux-instances AC-11 and AC-20: one prefix in the default
// instance and in two named ones is three routes, each in the Loc-RIB of its table and
// withdrawn from that table alone. Each is offered to redistribution once, and withdrawn
// there when its own table loses the prefix (TestConnectedEmitsInstanceTables has the
// table of each offer).
// PREVENTS: a prefix of a member resolving a next hop of the main table, and the last
// address in one instance withdrawing the prefix of another.
// METHOD: the event entry point of the plugin over a real set of Loc-RIBs.
//
// MUTATION: answer o.prefixes for every table in prefixesOf, or drop one of the two
// announce calls of applyInstanceAddr.
func TestConnectedKeyedByTable(t *testing.T) {
	const red, blue = 1001, 1003
	tables := locrib.NewTableSet()
	bus := &recordingBus{}
	o := newRouteObserver(bus)
	o.setLocRIB(tables.Main(), nil)
	o.setInstanceStores(localInstanceStores(tables))
	deliver := func(event, device string, table uint32) {
		t.Helper()
		require.NoError(t, o.handleEvent(addressEvent(t, event, device, table)))
	}
	where := func() [3]bool {
		return [3]bool{holds(tables, networkinstance.DefaultTableID), holds(tables, red), holds(tables, blue)}
	}

	deliver(ifaceevents.EventInstanceAddrAdded, "eth1", red)
	assert.Equal(t, [3]bool{false, true, false}, where(), "a prefix of red alone")
	assert.Equal(t, []redistevents.RouteAction{redistevents.ActionAdd}, redistributed(t, bus), "the prefix of red is offered")

	deliver(ifaceevents.EventAddrAdded, "eth0", 0)
	deliver(ifaceevents.EventInstanceAddrAdded, "eth2", blue)
	assert.Equal(t, [3]bool{true, true, true}, where())

	routes := connectedRoutes(t, o)
	require.Len(t, routes.Routes, 3)
	for i, want := range []struct {
		device string
		table  uint32
	}{{"eth0", 0}, {"eth1", red}, {"eth2", blue}} {
		assert.Equal(t, ribrows.Text(want.device), routes.Routes[i].Interface, "row %d", i)
		assert.Equal(t, want.table, routes.Routes[i].Attributes.TableID, "row %d", i)
	}
	assert.Equal(t, ribrows.Text("default"), routes.Routes[0].Table)
	narrowed := connectedRoutes(t, o, sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyTableID, "1001"}})
	assert.Equal(t, []string{"10.0.0.0/24 eth1 10.0.0.1"}, connectedRowNames(narrowed.Routes))

	require.NoError(t, o.reemitAll(7))
	add := redistevents.ActionAdd
	assert.Equal(t, []redistevents.RouteAction{add, add, add, add, add, add}, redistributed(t, bus),
		"the first add in each of the three tables and its replay")

	// The member moves from red to blue: the old table holds nothing of it.
	deliver(ifaceevents.EventInstanceAddrRemoved, "eth1", red)
	assert.Equal(t, [3]bool{true, false, true}, where())
	deliver(ifaceevents.EventInstanceAddrAdded, "eth1", blue)
	deliver(ifaceevents.EventInstanceAddrRemoved, "eth2", blue)
	assert.Equal(t, [3]bool{true, false, true}, where(), "eth1 still covers the prefix in blue")

	assert.Equal(t, []redistevents.RouteAction{redistevents.ActionRemove}, redistributed(t, bus)[6:], "red lost its prefix, and blue kept it")
	require.NoError(t, o.retire())
	assert.Equal(t, []redistevents.RouteAction{redistevents.ActionRemove, redistevents.ActionRemove}, redistributed(t, bus)[7:],
		"retiring withdraws the prefix of the default instance and of blue")
	o.withdrawLocalPaths()
	assert.Equal(t, [3]bool{false, false, false}, where(), "a stopped plugin leaves no path in any table")
}

// VALIDATES: the row of a named instance carries the instance's name once the running
// configuration publishes it, and its number alone until then.
// PREVENTS: an instance row written as `default`.
func TestConnectedRowNamesInstance(t *testing.T) {
	previous := networkinstance.GetRegistry()
	t.Cleanup(func() { networkinstance.SetRegistry(previous) })
	networkinstance.SetRegistry(nil)
	o := newRouteObserver(nil)
	o.setInstanceStores(localInstanceStores(locrib.NewTableSet()))
	require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrAdded, "eth1", 1001)))
	assert.Equal(t, ribrows.Text(""), connectedRoutes(t, o).Routes[0].Table)

	registry, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "red", TableID: 1001}})
	require.NoError(t, err)
	networkinstance.SetRegistry(registry)
	assert.Equal(t, ribrows.Text("red"), connectedRoutes(t, o).Routes[0].Table)
	named := connectedRoutes(t, o, sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyTable, "red"}})
	assert.Len(t, named.Routes, 1)
}

// VALIDATES: spec-vrf-4a AC-7: `show network instance <name> rib connected` lists
// the prefixes of the table of that instance alone, named as the line names it, and
// the bare command lists every table.
// PREVENTS: the rows of another instance in the answer for red, and a forked
// process, which holds no names, leaving the name of red out.
//
// MUTATION: answer true from answersFor for every instance, or remove
// `names[instance.TableID] = instance.Name` from ribRows.
func TestConnectedAnswersOneInstance(t *testing.T) {
	previous := networkinstance.GetRegistry()
	t.Cleanup(func() { networkinstance.SetRegistry(previous) })
	networkinstance.SetRegistry(nil)
	o := newRouteObserver(nil)
	o.setInstanceStores(localInstanceStores(locrib.NewTableSet()))
	require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventAddrAdded, "eth0", 0)))
	require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrAdded, "eth1", 1001)))
	require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrAdded, "eth2", 1003)))

	for _, tc := range []struct {
		instance sdk.CommandInstance
		want     []string
	}{
		{sdk.CommandInstance{}, []string{"default eth0", " eth1", " eth2"}},
		{sdk.CommandInstance{Name: "red", TableID: 1001}, []string{"red eth1"}},
		{sdk.CommandInstance{Name: "default", TableID: networkinstance.DefaultTableID}, []string{"default eth0"}},
		{sdk.CommandInstance{Name: "green", TableID: 1004}, []string{}},
	} {
		_, answer, err := o.executeCommand(tc.instance, cmdShowRIBProvider, nil)
		require.NoError(t, err, "instance %q", tc.instance.Name)
		routes, ok := answer.(ribrows.Routes[ribRowAttributes])
		require.True(t, ok, "the provider answered %T", answer)
		got := make([]string, 0, len(routes.Routes))
		for i := range routes.Routes {
			got = append(got, string(routes.Routes[i].Table)+" "+string(routes.Routes[i].Interface))
		}
		assert.Equal(t, tc.want, got, "instance %q", tc.instance.Name)
	}
}

// VALIDATES: an instance event that names the main table, or a table no route can name,
// is refused with a warning that names the address and the table, and changes nothing.
// The refusal is no error of the event, because an error drops the events behind it in
// the same batch (TestConnectedRefusedInstanceEventKeepsItsBatch).
// PREVENTS: a member's prefix entering the main table through a wrong payload.
//
// MUTATION: remove the DefaultTableID check or the ValidateRouteTable call of
// applyInstanceAddr, or the Warn of handleInstanceAddr.
func TestConnectedRefusesInstanceEventOfOtherTable(t *testing.T) {
	tables := locrib.NewTableSet()
	o := newRouteObserver(nil)
	o.setLocRIB(tables.Main(), nil)
	o.setInstanceStores(localInstanceStores(tables))
	for table, refusal := range map[uint32]string{
		0:                              "the address 10.0.0.1 of a network instance: route table 0 ",
		networkinstance.DefaultTableID: "the address 10.0.0.1 of a network instance names table 254",
		999:                            "the address 10.0.0.1 of a network instance: route table 999 ",
		2000:                           "the address 10.0.0.1 of a network instance: route table 2000 ",
	} {
		logs := captureWarnings(t)
		require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrAdded, "eth1", table)), "table %d", table)
		assert.Contains(t, logs.String(), refusal, "table %d", table)
		assert.Contains(t, logs.String(), "fix=", "table %d", table)
	}
	assert.Empty(t, connectedRoutes(t, o).Routes)
	assert.False(t, holds(tables, networkinstance.DefaultTableID))
}

// VALIDATES: an address of a named instance is refused with a warning when the run was
// given no way to open that instance's Loc-RIB, and no row claims its prefix.
// PREVENTS: a prefix that show rib connected lists and no Loc-RIB holds.
//
// MUTATION: answer nil from openStore when o.instances is nil.
func TestConnectedInstanceWithoutStoreIsReported(t *testing.T) {
	o := newRouteObserver(nil)
	o.setLocRIB(locrib.NewRIB(), nil)
	logs := captureWarnings(t)
	require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrAdded, "eth1", 1001)))
	assert.Contains(t, logs.String(), "open the Loc-RIB of table 1001")
	assert.Empty(t, connectedRoutes(t, o).Routes)
}

// captureWarnings answers what the plugin logs at WARN or above from here to the end of
// the test.
func captureWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	logs := &bytes.Buffer{}
	previous := logger()
	setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(previous) })
	return logs
}

// VALIDATES: a forked run sends the prefix of an instance through the sink of its own
// table, opened once.
// PREVENTS: a forked connected plugin installing a member's prefix in the main table.
func TestConnectedForkedSinkForEachTable(t *testing.T) {
	main := &recordingSink{}
	sinks := map[uint32]*recordingSink{}
	o := newRouteObserver(nil)
	o.setLocRIB(nil, main)
	o.setInstanceStores(func(table uint32) (routeStore, error) {
		require.NotContains(t, sinks, table, "a store is opened once")
		sinks[table] = &recordingSink{}
		return routeStore{remote: sinks[table]}, nil
	})
	require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrAdded, "eth1", 1001)))
	require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrRemoved, "eth1", 1001)))
	require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrAdded, "eth1", 1001)))
	assert.Empty(t, main.prefixes)
	require.Contains(t, sinks, uint32(1001))
	assert.Len(t, sinks[1001].prefixes, 2)
	assert.Len(t, sinks[1001].removed, 1)
}
