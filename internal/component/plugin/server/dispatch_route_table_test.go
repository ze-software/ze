// Design: docs/architecture/forked-route-install.md -- each route entry names its table
//
// VALIDATES: the route RPCs apply, track and withdraw a route in the table its
// entry names, and refuse a batch that names none or a bad one, whole.
// PREVENTS: a network instance's route landing in the main table, a refused batch
// applied in part, and a plugin withdrawing a route another plugin installed.

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	tableProto    = "test-route-table"
	tableInstance = uint32(1001)
)

func init() {
	redistevents.RegisterProtocol(tableProto)
}

// tableEntry is a route for prefix in table.
func tableEntry(table uint32, prefix string) rpc.RouteInstallEntry {
	return rpc.RouteInstallEntry{
		Protocol: tableProto, AFI: 1, SAFI: 1, Prefix: prefix, TableID: table,
		NextHop: "192.0.2.1", DistanceOverride: distanceOf(110),
	}
}

// tableRemoval names the route tableEntry installs.
func tableRemoval(table uint32, prefix string) rpc.RouteRemoveEntry {
	return rpc.RouteRemoveEntry{Protocol: tableProto, AFI: 1, SAFI: 1, Prefix: prefix, TableID: table}
}

// storedPaths returns the paths table holds for prefix, and creates no store.
func storedPaths(t *testing.T, tables *locrib.TableSet, table uint32, prefix string) []locrib.Path {
	t.Helper()
	rib, ok := tables.Lookup(table)
	if !ok {
		return nil
	}
	group, ok := rib.Lookup(v4u(), mustPfx(t, prefix))
	if !ok {
		return nil
	}
	return group.Paths
}

// installAs sends entries as the plugin named name, over the registered handler.
func installAs(t *testing.T, s *Server, name string, entries ...rpc.RouteInstallEntry) {
	t.Helper()
	params, err := json.Marshal(rpc.RouteInstallInput{Routes: entries})
	require.NoError(t, err)
	_, err = s.opRouteInstall(t.Context(), process.NewProcess(plugin.PluginConfig{Name: name}), params)
	require.NoError(t, err)
	t.Cleanup(func() { s.withdrawPluginRoutes(name) })
}

// removeAs withdraws entries as the plugin named name and returns the count the
// engine answers.
func removeAs(t *testing.T, s *Server, name string, entries ...rpc.RouteRemoveEntry) (uint32, error) {
	t.Helper()
	params, err := json.Marshal(rpc.RouteRemoveInput{Routes: entries})
	require.NoError(t, err)
	answer, err := s.opRouteRemove(t.Context(), process.NewProcess(plugin.PluginConfig{Name: name}), params)
	if err != nil {
		return 0, err
	}
	out, ok := answer.(*rpc.RouteRemoveOutput)
	require.True(t, ok, "route-remove answered %T", answer)
	return out.Removed, nil
}

// TestRouteInstallAppliesToNamedTable: one prefix in two tables is two routes, and
// the next-hop table reaches the stored path.
func TestRouteInstallAppliesToNamedTable(t *testing.T) {
	const prefix = "10.96.0.0/24"
	tables := locrib.NewTableSet()
	inInstance := tableEntry(tableInstance, prefix)
	inInstance.NextHopTableID = networkinstance.DefaultTableID
	inInstance.Metric = 9

	keys, err := applyRouteInstall(tables, rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{
		tableEntry(networkinstance.DefaultTableID, prefix), inInstance,
		tableEntry(1000, prefix), tableEntry(1999, prefix),
	}})
	require.NoError(t, err)
	require.Len(t, keys, 4)

	mainPaths := storedPaths(t, tables, networkinstance.DefaultTableID, prefix)
	require.Len(t, mainPaths, 1)
	require.Zero(t, mainPaths[0].Metric)
	require.Zero(t, mainPaths[0].NextHopTableID)
	instancePaths := storedPaths(t, tables, tableInstance, prefix)
	require.Len(t, instancePaths, 1)
	require.Equal(t, uint32(9), instancePaths[0].Metric)
	require.Equal(t, networkinstance.DefaultTableID, instancePaths[0].NextHopTableID)
	require.Len(t, storedPaths(t, tables, 1000, prefix), 1, "the first instance table is valid")
	require.Len(t, storedPaths(t, tables, 1999, prefix), 1, "the last instance table is valid")
}

// TestRouteInstallRefusesMissingTable is AC-6: an entry that carries no table-id
// refuses its whole batch, on install and on remove, and the refusal says which
// route it is and what to add.
func TestRouteInstallRefusesMissingTable(t *testing.T) {
	const (
		good = "198.18.60.0/24"
		bad  = "198.18.61.0/24"
		who  = "table-missing"
	)
	s := &Server{}
	tables := locrib.DefaultTables()
	requireRefusal := func(err error, op string) {
		t.Helper()
		require.ErrorContains(t, err, op+": route "+bad+" names no route table")
		require.ErrorContains(t, err, "a route belongs to exactly one table")
		require.ErrorContains(t, err, `add "table-id": 254 to the entry`)
	}

	// The key is absent here, not zero: this is what a plugin that predates
	// tables sends.
	batch := json.RawMessage(`{"routes":[` +
		`{"protocol":"` + tableProto + `","afi":1,"safi":1,"prefix":"` + good + `","instance":0,"table-id":254},` +
		`{"protocol":"` + tableProto + `","afi":1,"safi":1,"prefix":"` + bad + `","instance":0}]}`)
	_, err := s.opRouteInstall(t.Context(), process.NewProcess(plugin.PluginConfig{Name: who}), batch)
	t.Cleanup(func() { s.withdrawPluginRoutes(who) })
	requireRefusal(err, "route-install")
	require.Empty(t, storedPaths(t, tables, networkinstance.DefaultTableID, good), "a refused batch applied its good entry")

	installAs(t, s, who, tableEntry(networkinstance.DefaultTableID, good))
	_, err = removeAs(t, s, who, tableRemoval(networkinstance.DefaultTableID, good), tableRemoval(0, bad))
	requireRefusal(err, "route-remove")
	require.Len(t, storedPaths(t, tables, networkinstance.DefaultTableID, good), 1, "a refused batch withdrew its good entry")
}

// TestRouteInstallRefusesInvalidTable is AC-7: a table no route can name refuses
// the whole batch, as the route's table and as its next hop's, and creates no store.
func TestRouteInstallRefusesInvalidTable(t *testing.T) {
	const (
		good = "10.97.0.0/24"
		bad  = "10.97.1.0/24"
	)
	for _, table := range []uint32{253, 255, 999, 2000, 3000} {
		crossed := tableEntry(networkinstance.DefaultTableID, bad)
		crossed.NextHopTableID = table
		for _, tc := range []struct {
			entry rpc.RouteInstallEntry
			where string
		}{
			{entry: tableEntry(table, bad), where: "route-install: route " + bad + ": route table "},
			{entry: crossed, where: "route-install: route " + bad + ": next hop: route table "},
		} {
			tables := locrib.NewTableSet()
			// The good entry names an unused valid table: a store made for it
			// before the refusal would show too.
			keys, err := applyRouteInstall(tables, rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{
				tableEntry(tableInstance, good), tc.entry,
			}})
			require.ErrorContains(t, err, tc.where)
			require.ErrorContains(t, err, networkinstance.ValidateRouteTable(table).Error())
			require.Empty(t, keys)
			require.Len(t, tables.Tables(), 1, "a refused batch created a store")
		}
		_, err := parseRouteRemove(rpc.RouteRemoveInput{Routes: []rpc.RouteRemoveEntry{tableRemoval(table, bad)}})
		require.ErrorContains(t, err, "route-remove: route "+bad+": route table ")
	}
}

// TestRouteRemoveOnlyInNamedTable: a withdrawal reaches the table it names alone,
// and creates no store for a table that holds nothing.
func TestRouteRemoveOnlyInNamedTable(t *testing.T) {
	const prefix = "10.98.0.0/24"
	tables := locrib.NewTableSet()
	_, err := applyRouteInstall(tables, rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{
		tableEntry(networkinstance.DefaultTableID, prefix), tableEntry(tableInstance, prefix),
	}})
	require.NoError(t, err)

	keys, err := parseRouteRemove(rpc.RouteRemoveInput{Routes: []rpc.RouteRemoveEntry{
		tableRemoval(tableInstance, prefix), tableRemoval(1002, prefix),
	}})
	require.NoError(t, err)
	removeRoutes(tables, keys)

	require.Empty(t, storedPaths(t, tables, tableInstance, prefix))
	require.Len(t, storedPaths(t, tables, networkinstance.DefaultTableID, prefix), 1)
	_, created := tables.Lookup(1002)
	require.False(t, created, "a withdrawal created a store")
}

// TestDisconnectWithdrawsPerTable is AC-5: a plugin's routes go from every table
// when it disconnects, and another plugin's route for the prefix stays.
func TestDisconnectWithdrawsPerTable(t *testing.T) {
	const prefix = "198.18.62.0/24"
	s := &Server{}
	tables := locrib.DefaultTables()
	other := tableEntry(tableInstance, prefix)
	other.Instance = 2
	installAs(t, s, "table-leaves", tableEntry(networkinstance.DefaultTableID, prefix), tableEntry(tableInstance, prefix))
	installAs(t, s, "table-stays", other)
	require.Len(t, storedPaths(t, tables, networkinstance.DefaultTableID, prefix), 1)
	require.Len(t, storedPaths(t, tables, tableInstance, prefix), 2)

	s.withdrawPluginRoutes("table-leaves")

	require.Empty(t, storedPaths(t, tables, networkinstance.DefaultTableID, prefix))
	left := storedPaths(t, tables, tableInstance, prefix)
	require.Len(t, left, 1)
	require.Equal(t, uint32(2), left[0].Instance)
}

// TestRouteRemoveLeavesAnotherPluginsRoute: a plugin withdraws only what it
// installed. The owner's own withdrawal then works, and counts a repeated key once.
func TestRouteRemoveLeavesAnotherPluginsRoute(t *testing.T) {
	const prefix = "198.18.63.0/24"
	s := &Server{}
	tables := locrib.DefaultTables()
	installAs(t, s, "table-owner", tableEntry(tableInstance, prefix))
	removal := tableRemoval(tableInstance, prefix)

	removed, err := removeAs(t, s, "table-stranger", removal)
	require.NoError(t, err)
	require.Zero(t, removed)
	require.Len(t, storedPaths(t, tables, tableInstance, prefix), 1)

	removed, err = removeAs(t, s, "table-owner", removal, removal)
	require.NoError(t, err)
	require.Equal(t, uint32(1), removed)
	require.Empty(t, storedPaths(t, tables, tableInstance, prefix))
}

// TestDisconnectLeavesTheLastInstallersRoute: two plugins install one key, so the
// second one's path replaced the first one's, and only its disconnect withdraws it.
func TestDisconnectLeavesTheLastInstallersRoute(t *testing.T) {
	const prefix = "198.18.64.0/24"
	s := &Server{}
	tables := locrib.DefaultTables()
	installAs(t, s, "table-first", tableEntry(tableInstance, prefix))
	installAs(t, s, "table-last", tableEntry(tableInstance, prefix))

	s.withdrawPluginRoutes("table-first")
	require.Len(t, storedPaths(t, tables, tableInstance, prefix), 1)
	s.withdrawPluginRoutes("table-last")
	require.Empty(t, storedPaths(t, tables, tableInstance, prefix))
}

// TestRouteMetricsRefusesOtherTable is AC-16: next-hop metrics answer for the main
// table alone, over both transports.
func TestRouteMetricsRefusesOtherTable(t *testing.T) {
	const prefix = "198.18.65.0/24"
	crossed := tableEntry(networkinstance.DefaultTableID, prefix)
	crossed.NextHopTableID = tableInstance
	mainHop := tableEntry(networkinstance.DefaultTableID, prefix)
	mainHop.NextHopTableID = networkinstance.DefaultTableID
	for _, direct := range []bool{false, true} {
		name := "socket"
		if direct {
			name = "direct"
		}
		t.Run(name, func(t *testing.T) {
			client := stateRPCClient(t, direct)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			ask := func(entry rpc.RouteInstallEntry) (*rpc.RouteMetricsOutput, error) {
				return client.RouteMetricsProspective(ctx, networkinstance.DefaultTableID, []string{"198.18.66.1"}, []rpc.RouteInstallEntry{entry})
			}
			for _, refused := range []struct {
				entry rpc.RouteInstallEntry
				words []string
			}{
				{tableEntry(tableInstance, prefix), []string{
					"route-metrics: route " + prefix + " names route table 1001",
					"next-hop metrics answer for the main table, 254, alone", "ask only for routes of the main table",
				}},
				{tableEntry(tableInstance, "198.18.65.7/24"), []string{
					"route-metrics: route 198.18.65.7/24 names route table 1001",
				}},
				{crossed, []string{
					"route-metrics: route " + prefix + " looks its next hop up in route table 1001",
					`leave "next-hop-table-id" out of the entry, or set it to 254`,
				}},
				{tableEntry(0, prefix), []string{"route-metrics: route " + prefix + " names no route table"}},
			} {
				_, err := ask(refused.entry)
				for _, words := range refused.words {
					require.ErrorContains(t, err, words)
				}
			}
			for _, entry := range []rpc.RouteInstallEntry{tableEntry(networkinstance.DefaultTableID, prefix), mainHop} {
				answer, err := ask(entry)
				require.NoError(t, err)
				require.Len(t, answer.Distances, 1)
			}
		})
	}
}

// TestRoutePrefixSpellingsAreOneRoute: a prefix written with host bits names the
// same route as the one without, for the store and for its owner.
func TestRoutePrefixSpellingsAreOneRoute(t *testing.T) {
	const (
		plain    = "10.97.8.0/24"
		hostBits = "10.97.8.1/24"
		first    = "prefix-first"
		second   = "prefix-second"
	)
	s := &Server{}
	installAs(t, s, first, tableEntry(networkinstance.DefaultTableID, plain))
	installAs(t, s, second, tableEntry(networkinstance.DefaultTableID, hostBits))

	require.Len(t, storedPaths(t, locrib.DefaultTables(), networkinstance.DefaultTableID, plain), 1)
	removed, err := removeAs(t, s, first, tableRemoval(networkinstance.DefaultTableID, plain))
	require.NoError(t, err)
	require.Zero(t, removed, "the last installer owns the route, however it spelled the prefix")
	removed, err = removeAs(t, s, second, tableRemoval(networkinstance.DefaultTableID, hostBits))
	require.NoError(t, err)
	require.Equal(t, uint32(1), removed)
	require.Empty(t, storedPaths(t, locrib.DefaultTables(), networkinstance.DefaultTableID, plain))
}
