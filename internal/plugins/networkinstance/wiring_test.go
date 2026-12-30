// Design: docs/architecture/cli/command-namespacing.md -- the config doors and the command route of a network instance

package networkinstance

import (
	"encoding/json"
	"errors"
	"net"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"

	// Its import also registers the source the interface leaf-list reads.
	_ "github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/iface"
)

const defaultInstanceRows = `[{"name":"default","table-id":254,"state":"active","interfaces":[]}]`

// VALIDATES: AC-1, AC-2, R-1 and R-2: every config door runs the tree validator
// on a `network` block, and a bad instance is refused for what is wrong with it.
// TestNetworkInstanceAcceptedOnLinuxOnly holds the correct one.
// PREVENTS: a config door that accepts a bad instance.
//
// MUTATION: in register.go remove the RegisterTreeValidator call, and every bad
// instance is accepted.
func TestNetworkInstanceTreeValidatorWiring(t *testing.T) {
	refused := []struct {
		name, text, problem, why, fix string
	}{
		{
			"reserved name", "network { instance all { table 1001; } }",
			`network instance "all": the name is reserved`,
			"all stands for every network instance in a command",
			"delete network instance all",
		},
		{
			"duplicate table", "network { instance blue { table 1001; } instance red { table 1001; } }",
			"network instance red: table 1001 already belongs to network instance blue",
			"two instances in one table would share their routes",
			"set network instance red table <unused ID from 1000 to 1999>",
		},
		{
			"interface of the same name", "interface { dummy red { } } network { instance red { table 1001; } }",
			"network instance red: an interface has the same name",
			"interface dummy red creates device red, and the network instance needs a device of that name",
			"delete network instance red",
		},
	}
	for door, load := range configDoors {
		for _, tc := range refused {
			t.Run(door+"/"+tc.name, func(t *testing.T) {
				_, err := load(tc.text, "test.conf", nil)
				require.ErrorIs(t, err, config.ErrCustomValidation)
				coded, ok := errors.AsType[*config.CodedError](err)
				require.True(t, ok, "want a refusal with a code, got %v", err)
				assert.Equal(t, "config-network-instance", coded.Code)
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "want an operator refusal, got %v", err)
				assert.Equal(t, tc.problem, refusal.Problem())
				assert.Equal(t, tc.why, refusal.Why())
				assert.Equal(t, tc.fix, refusal.Fix())
			})
		}
		t.Run(door+"/no named instance", func(t *testing.T) {
			registerKernelBackend(t)
			_, err := load("network { }", "test.conf", nil)
			assert.NoError(t, err)
		})
	}
}

// VALIDATES: AC-4 and R-3: `show network instance` answers the default instance
// when the plugin does not run, reaches the plugin when it does, and the plugin
// answers the same row.
// PREVENTS: "plugin not running" on a router with no `network` block, and an
// answer that changes when the block appears.
func TestShowNetworkInstanceDispatchWiring(t *testing.T) {
	t.Run("plugin not running", func(t *testing.T) {
		assert.JSONEq(t, defaultInstanceRows, dispatchShow(t, newServer(t)))
	})

	t.Run("plugin running", func(t *testing.T) {
		const answer = `[{"name":"from-the-plugin","table-id":1001,"state":"active"}]`
		server := newServer(t)
		calls := registerRunningPlugin(t, server, answer)
		assert.JSONEq(t, answer, dispatchShow(t, server))
		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("answer of the plugin", func(t *testing.T) {
		engine := pluginengine.Start(t, pluginengine.TransportBridge, runNetworkInstancePlugin)
		document, err := engine.Execute(t.Context(), cmdShowNetworkInstance, nil)
		require.NoError(t, err)
		assert.JSONEq(t, defaultInstanceRows, string(document))
	})
}

// registerKernelBackend registers the interface backend every config selects by
// default. An accepted config is judged against the registered backends, and
// this test binary links none. No test here loads the backend.
func registerKernelBackend(t *testing.T) {
	t.Helper()
	const name = "kernel"
	if slices.Contains(iface.RegisteredBackends(), name) {
		return
	}
	require.NoError(t, iface.RegisterBackend(name, func() (iface.Backend, error) {
		return nil, errors.New("this test binary has no interface backend")
	}))
}

// newServer returns the server of a daemon whose running config is empty.
func newServer(t *testing.T) *pluginserver.Server {
	t.Helper()
	return newServerWithConfig(t, map[string]any{})
}

func newServerWithConfig(t *testing.T, running map[string]any) *pluginserver.Server {
	t.Helper()
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, plugin.NewCoordinator(running))
	require.NoError(t, err)
	return server
}

// dispatchShow runs the command line as an operator types it and returns the
// answer as JSON.
func dispatchShow(t *testing.T, server *pluginserver.Server) string {
	t.Helper()
	ctx := &plugindispatch.CommandContext{Server: server, Sender: plugin.OperatorSender()}
	response, err := server.Dispatcher().Dispatch(ctx, cmdShowNetworkInstance)
	require.NoError(t, err)
	require.NotNil(t, response)
	require.Equal(t, plugin.StatusDone, response.Status, response.Error)
	document, err := json.Marshal(response.Data)
	require.NoError(t, err)
	return string(document)
}

// registerRunningPlugin registers a process that serves the command and gives
// every call the same answer. It returns the count of calls the process got.
func registerRunningPlugin(t *testing.T, server *pluginserver.Server, answer string) *atomic.Int32 {
	t.Helper()
	return registerProcess(t, server, func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(answer), nil
	})
}

// registerProcess registers a process that serves the command and answers each
// call with what reply makes of its parameters. It returns the count of calls.
func registerProcess(t *testing.T, server *pluginserver.Server, reply func(params json.RawMessage) (json.RawMessage, error)) *atomic.Int32 {
	t.Helper()
	engineEnd, pluginEnd := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	proc := process.NewProcess(plugin.PluginConfig{Name: pluginName})
	proc.SetConn(ipc.NewMuxPluginConn(mux))
	proc.SetRunning(true)
	results := server.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdShowNetworkInstance}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	var calls atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn := rpc.NewConn(pluginEnd, pluginEnd)
		for {
			request, err := conn.ReadRequest(t.Context())
			if err != nil {
				return
			}
			calls.Add(1)
			document, err := reply(request.Params)
			if err != nil {
				t.Errorf("answer the command: %v", err)
				return
			}
			writer := conn.AnswerWriter(t.Context())
			if err := rpc.WriteDocumentAnswer(writer, request.ID, rpc.AnswerTail{}, document); err != nil {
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
	return &calls
}
