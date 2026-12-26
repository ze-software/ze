// Design: docs/architecture/rib/unified-locrib.md -- `show rib connected | limit table <name>` lists the table of that name in both placements
// Related: register_rpc.go -- forwardShowRIBProvider, which names the table by its number

package connected

import (
	"encoding/json"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	_ "github.com/ze-software/ze/internal/component/sysrib" // registers show rib, its | limit keys and their value kinds
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// serveConnected puts o behind the dispatcher of a daemon as a plugin process,
// and answers the function that runs a line as an operator types it. A forked
// connected answers with no name of an instance published, as its own process
// has none.
func serveConnected(t *testing.T, o *routeObserver, forked bool) func(line string) (string, error) {
	t.Helper()
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, plugin.NewCoordinator(map[string]any{}))
	require.NoError(t, err)

	engineEnd, pluginEnd := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	proc := process.NewProcess(plugin.PluginConfig{Name: pluginName})
	proc.SetConn(ipc.NewMuxPluginConn(mux))
	proc.SetRunning(true)
	results := server.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdShowRIBProvider}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	// The dispatcher waits for the answer of a line, so the names are away only
	// while connected answers it.
	answer := func(input *rpc.ExecuteCommandInput) (any, error) {
		if forked {
			published := networkinstance.GetRegistry()
			networkinstance.SetRegistry(nil)
			defer networkinstance.SetRegistry(published)
		}
		_, routes, err := o.executeCommand(input.NamedInstance(), input.Command, input.Pipe)
		return routes, err
	}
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
			routes, err := answer(&input)
			if err != nil {
				t.Errorf("connected refused the line: %v", err)
				return
			}
			document, err := json.Marshal(routes)
			if err != nil {
				t.Errorf("write the answer: %v", err)
				return
			}
			if err := rpc.WriteDocumentAnswer(conn.AnswerWriter(t.Context()), request.ID, rpc.AnswerTail{}, document); err != nil {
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

// VALIDATES: `show rib connected | limit table red`, on a line as an operator
// types it, lists the prefixes of the network instance red alone, and default
// those of the main table, also with a forked connected, whose rows of an
// instance have a null table. A name nothing has is refused.
// PREVENTS: the filter the network instance guide gives refused, and an empty
// answer for red from a forked connected.
//
// MUTATION: call d.ForwardToPlugin(ctx, cmdShowRIBProvider, nil,
// ctx.PeerSelector()) in forwardShowRIBProvider, and the forked connected lists
// nothing for red.
func TestShowRIBConnectedLimitTable(t *testing.T) {
	previous := networkinstance.GetRegistry()
	t.Cleanup(func() { networkinstance.SetRegistry(previous) })
	published, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "red", TableID: 1001}})
	require.NoError(t, err)
	networkinstance.SetRegistry(published)

	for placement, forked := range map[string]bool{"internal": false, "forked": true} {
		t.Run(placement, func(t *testing.T) {
			tables := locrib.NewTableSet()
			o := newRouteObserver(nil)
			o.setLocRIB(tables.Main(), nil)
			o.setInstanceStores(localInstanceStores(tables))
			require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventAddrAdded, "eth0", 0)))
			require.NoError(t, o.handleEvent(addressEvent(t, ifaceevents.EventInstanceAddrAdded, "eth1", 1001)))
			run := serveConnected(t, o, forked)

			for line, device := range map[string]string{
				"show rib connected | limit table red":                  "eth1",
				"show rib | limit protocol connected | limit table red": "eth1",
				"show rib connected | limit table default":              "eth0",
			} {
				text, err := run(line)
				require.NoError(t, err, line)
				assert.Contains(t, text, `"routes-total":1`, line)
				assert.Contains(t, text, `"interface":"`+device+`"`, line)
			}
			_, err := run("show rib connected | limit table nosuch")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "unknown routing table nosuch")
		})
	}
}
