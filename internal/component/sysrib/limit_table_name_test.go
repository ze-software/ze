// Design: docs/architecture/rib/unified-locrib.md -- `show rib | limit table <name>` lists the table of that name in both placements
// Related: cmd_show.go -- forwardShowRIB, which names the table by its number
// Related: register_route_value_kinds.go -- checkRoutingTable, which judges the name

package sysrib

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// publishNamedTables publishes the network instances zebra (1001) and yak
// (1002) and the routing table customers (100), as a daemon does, for one test.
func publishNamedTables(t *testing.T) {
	t.Helper()
	instances, tables := networkinstance.GetRegistry(), routingtable.GetRegistry()
	t.Cleanup(func() { networkinstance.SetRegistry(instances) })
	t.Cleanup(func() { routingtable.SetRegistry(tables) })
	published, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "zebra", TableID: redTable}, {Name: "yak", TableID: blueTable}})
	require.NoError(t, err)
	networkinstance.SetRegistry(published)
	routingtable.SetRegistry(routingtable.New(map[string]uint32{"customers": 100}))
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{
			{Name: networkinstance.DefaultName, TableID: mainTable},
			{Name: "zebra", TableID: redTable},
			{Name: "yak", TableID: blueTable},
		}
	}))
}

// VALIDATES: `| limit table` takes the name of a network instance beside
// default and the name of a routing table.
// PREVENTS: the filter the pages tell an operator to type refused as an unknown
// routing table.
//
// MUTATION: ask routingtable.GetRegistry().Resolve alone in checkRoutingTable,
// and zebra is unknown.
func TestRoutingTableKindTakesAnInstance(t *testing.T) {
	publishNamedTables(t)
	judgeKindCases(t, valueKindRoutingTable, []kindCase{
		{"zebra", "zebra", command.ValueAccepted},
		{"customers", "customers", command.ValueAccepted},
		{"default", "default", command.ValueAccepted},
		{"nosuch", "", command.ValueUnknown},
		{"1001", "", command.ValueUnknown},
	})
}

// serveSysRIB puts a system RIB behind the dispatcher of a daemon as a plugin
// process, and answers the function that runs a line as an operator types it.
func serveSysRIB(t *testing.T, handler sdk.ExecuteInstanceCommandHandler) func(line string) (string, error) {
	t.Helper()
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, plugin.NewCoordinator(map[string]any{}))
	require.NoError(t, err)

	engineEnd, pluginEnd := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	proc := process.NewProcess(plugin.PluginConfig{Name: "rib"})
	proc.SetConn(ipc.NewMuxPluginConn(mux))
	proc.SetRunning(true)
	results := server.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdShowRIB}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn := rpc.NewConn(pluginEnd, pluginEnd)
		for {
			request, err := conn.ReadRequest(t.Context())
			if err != nil {
				return
			}
			var input rpc.ExecuteCommandInput
			if err := json.Unmarshal(request.Params, &input); err != nil {
				t.Errorf("read the request: %v", err)
				return
			}
			var tail rpc.AnswerTail
			var document json.RawMessage
			_, answer, refusal := handler(input.NamedInstance(), input.Serial, input.Command, input.Args, input.Peer, input.Pipe)
			if refusal != nil {
				tail.Message = refusal.Error()
			} else if document, err = json.Marshal(answer); err != nil {
				t.Errorf("write the answer: %v", err)
				return
			}
			if err := rpc.WriteDocumentAnswer(conn.AnswerWriter(t.Context()), request.ID, tail, document); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		proc.SetRunning(false)
		_ = mux.Close()       //nolint:errcheck // test teardown
		_ = engineEnd.Close() //nolint:errcheck // test teardown
		_ = pluginEnd.Close() //nolint:errcheck // test teardown
		<-done
	})

	return func(line string) (string, error) {
		ctx := &plugindispatch.CommandContext{Server: server, Sender: plugin.OperatorSender()}
		response, err := server.Dispatcher().Dispatch(ctx, line)
		return plugin.ResponseJSON(response, err)
	}
}

// VALIDATES: `show rib | limit table <instance>` lists the table of that network
// instance, as `| limit table-id` does, though its rows have a number and no
// name, and default lists the main table. In `show network instance <name> rib`
// the name of its own table lists it and the name of another table is refused
// with the line to type. The name of a routing table, whose routes the Loc-RIB
// never holds, lists no route. The same with a system RIB in the daemon and
// forked.
// PREVENTS: an empty answer for an instance that has routes.
//
// MUTATION: register forwardShow(cmdShowRIB) in place of forwardShowRIB in
// showCommandRPCs: "zebra" and "zebra in zebra" list nothing, and "default in
// zebra" is answered with no rows instead of refused.
func TestShowRIBLimitTableNamesAnInstance(t *testing.T) {
	const mainRoute, redRoute = "10.1.0.0/24", "10.2.0.0/24"
	publishNamedTables(t)
	for placement, forked := range map[string]bool{"internal": false, "forked": true} {
		t.Run(placement, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			t.Cleanup(cancel)
			f := &tablesFixture{set: locrib.NewTableSet(), bus: newTestEventBus(), source: redistevents.RegisterProtocol("static")}
			s := newSysRIB()
			f.client = openTablesSysRIB(t, ctx, f.set, forked, s, f.bus)
			require.NoError(t, f.client.Start(ctx))
			waitForCurrentSysRIB(t, f.client)
			f.insert(t, mainTable, mainRoute, locrib.Path{Interface: "main0"})
			f.insert(t, redTable, redRoute, locrib.Path{Interface: "red0"})
			f.await(t, mainTable, mainRoute, overDevice("main0"))
			f.await(t, redTable, redRoute, overDevice("red0"))
			run := serveSysRIB(t, routeViewCommandHandler(ctx, s, f.client))

			for _, tc := range []struct{ name, line, route string }{
				{"bare", "show rib", mainRoute},
				{"default", "show rib | limit table default", mainRoute},
				{"zebra", "show rib | limit table zebra", redRoute},
				{"zebra with a view", "show rib | limit table zebra | best", redRoute},
				{"zebra in zebra", "show network instance zebra rib | limit table zebra", redRoute},
				{"an instance with no route", "show rib | limit table yak", ""},
				{"a routing table", "show rib | limit table customers", ""},
			} {
				text, err := run(tc.line)
				require.NoError(t, err, tc.name)
				if tc.route == "" {
					assert.Contains(t, text, `"routes-total":0`, tc.name)
					continue
				}
				assert.Contains(t, text, `"routes-total":1`, tc.name)
				assert.Contains(t, text, `"prefix":"`+tc.route+`"`, tc.name)
			}

			for line, fix := range map[string]string{
				"show network instance zebra rib | limit table default":   "ze show rib | limit table-id 254",
				"show network instance zebra rib | limit table yak":       "ze show rib | limit table-id 1002",
				"show network instance zebra rib | limit table customers": "ze show rib | limit table-id 100",
			} {
				text, err := run(line)
				require.Error(t, err, "%s answered %s", line, text)
				assert.Contains(t, err.Error(), "in network instance zebra", line)
				assert.Contains(t, err.Error(), fix, line)
			}
		})
	}
}

// VALIDATES: a name no table has is refused before the system RIB is asked, the
// refusal says what a table name is, and it shows no name of an instance or of a
// routing table.
// PREVENTS: the names of the instances shown to a user with no right to list
// them.
//
// MUTATION: give the routing-table kind an Enumerate that answers the names of
// networkinstance.GetRegistry().Named(), and the refusal holds zebra.
func TestLimitTableRefusalNamesNoTable(t *testing.T) {
	publishNamedTables(t)
	asked := false
	run := serveSysRIB(t, func(sdk.CommandInstance, string, string, []string, string, []sdk.PipeOperation) (string, any, error) {
		asked = true
		return "done", map[string]any{}, nil
	})
	_, err := run("show rib | limit table nosuch")
	require.Error(t, err)
	assert.False(t, asked, "the system RIB was asked about a name nothing has")
	assert.Contains(t, err.Error(), "unknown routing table nosuch")
	assert.Contains(t, err.Error(), "A routing table is default, the kernel main table, or the name of a routing table or a network instance")
	for _, name := range []string{"zebra", "yak", "customers"} {
		assert.NotContains(t, err.Error(), name)
	}
}
