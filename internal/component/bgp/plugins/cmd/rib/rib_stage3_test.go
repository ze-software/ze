// Design: docs/architecture/api/commands.md -- the bgp provider's forwardRibRoutes
// Related: rib.go, yang/ze-rib-cmd.yang
package rib

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestShowBGPRIBAdjRIBInForwardingWiring verifies that forwardRibRoutes, the
// handler of the bgp provider of show rib, routes | adj-rib-in, | pre-policy,
// and | adj-rib-in | status/summary to the three hidden bgp-adj-rib-in internal
// plumbing commands, returns an actionable opererr naming bgp-adj-rib-in when
// absent, and routes standard views to bgp-rib's request bgp rib query-routes.
func TestShowBGPRIBAdjRIBInForwardingWiring(t *testing.T) {
	newServer := func(t *testing.T, pluginName string, cmds ...string) *pluginserver.Server {
		t.Helper()
		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
		require.NoError(t, err)
		if pluginName != "" && len(cmds) > 0 {
			// The plugin is one the configuration runs, which is what makes
			// its restart the fix.
			config := plugin.PluginConfig{Name: pluginName, Internal: true}
			srv.SetProcessManagerForTest(process.NewProcessManager([]plugin.PluginConfig{config}))
			proc := process.NewProcess(config)
			defs := make([]plugindispatch.CommandDef, len(cmds))
			for i, name := range cmds {
				defs[i] = plugindispatch.CommandDef{Name: name}
			}
			for _, res := range srv.Dispatcher().Registry().Register(proc, defs) {
				require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
			}
		}
		return srv
	}

	dispatch := func(t *testing.T, srv *pluginserver.Server, ops ...command.PipeOperation) (*plugin.Response, error) {
		t.Helper()
		ctx := &plugindispatch.CommandContext{
			Server: srv,
			Sender: plugin.OperatorSender(),
		}
		validated, err := command.ValidateArgs(nil, nil, nil)
		require.NoError(t, err)
		validated = validated.WithPipeOperations(ops)
		return forwardRibRoutes(ctx, validated)
	}

	// Absent bgp-adj-rib-in must return an actionable opererr naming bgp-adj-rib-in.
	absentCases := []struct {
		name string
		ops  []command.PipeOperation
	}{
		{"adj-rib-in", []command.PipeOperation{{Name: pipeOpAdjRIBIn}}},
		{"pre-policy", []command.PipeOperation{{Name: pipeOpPrePolicy}}},
		{"adj-rib-in-status", []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}}},
		{"adj-rib-in-summary", []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpSummary}}},
	}
	// The shipped ze compiles bgp-adj-rib-in in, and the fix names the plugin
	// the registry says serves the command, so this binary registers it too.
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	if !registry.Has("bgp-adj-rib-in") {
		require.NoError(t, registry.Register(registry.Registration{
			Name:        "bgp-adj-rib-in",
			Description: "stand-in for the compiled-in plugin that serves the hidden queries",
			Commands: []rpc.CommandDecl{
				{Name: cmdAdjRIBInQueryRoutes}, {Name: cmdAdjRIBInQueryPrePolicy}, {Name: cmdAdjRIBInQueryStatus},
			},
			RunEngine:  func(net.Conn) int { return 0 },
			CLIHandler: func([]string) int { return 0 },
		}))
	}
	// requireAdjRefusal checks the one refusal every Adj-RIB-In failure gets:
	// it names the plugin, never the hidden command, and prints one fix.
	requireAdjRefusal := func(t *testing.T, resp *plugin.Response, err error) {
		t.Helper()
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		var oe *opererr.Error
		require.True(t, errors.As(err, &oe), "absent bgp-adj-rib-in must return opererr")
		assert.Contains(t, oe.Problem(), "bgp-adj-rib-in")
		assert.NotContains(t, oe.Problem(), "query-", "the operator never typed the hidden command")
		assert.Equal(t, "ze request plugin restart bgp-adj-rib-in", oe.Fix())
		assert.Equal(t, 1, strings.Count(resp.Error, "fix: "), "one fix in:\n%s", resp.Error)
	}
	for _, tc := range absentCases {
		t.Run("absent_"+tc.name, func(t *testing.T) {
			srv := newServer(t, "", nil...)
			resp, err := dispatch(t, srv, tc.ops...)
			require.Error(t, err)
			require.ErrorIs(t, err, plugindispatch.ErrUnknownCommand)
			requireAdjRefusal(t, resp, err)
		})
	}

	// Registering each single target command proves the exact forwarding target:
	// the call reaches routeToProcess and stops at ErrPluginProcessNotRunning
	// instead of ErrUnknownCommand / bgp-adj-rib-in absent error.
	targetCases := []struct {
		name       string
		pluginName string
		targetCmd  string
		ops        []command.PipeOperation
	}{
		{"adj-rib-in", "bgp-adj-rib-in", cmdAdjRIBInQueryRoutes, []command.PipeOperation{{Name: pipeOpAdjRIBIn}}},
		{"pre-policy", "bgp-adj-rib-in", cmdAdjRIBInQueryPrePolicy, []command.PipeOperation{{Name: pipeOpPrePolicy}}},
		{"adj-rib-in-status", "bgp-adj-rib-in", cmdAdjRIBInQueryStatus, []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}}},
		{"adj-rib-in-summary", "bgp-adj-rib-in", cmdAdjRIBInQueryStatus, []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpSummary}}},
		{"rib-default", "bgp-rib", cmdRibQueryRoutes, nil},
		{"rib-best", "bgp-rib", cmdRibQueryRoutes, []command.PipeOperation{{Name: ribrows.ViewBest}}},
		{"rib-status", "bgp-rib", cmdRibQueryRoutes, []command.PipeOperation{{Name: pipeOpStatus}}},
	}
	for _, tc := range targetCases {
		t.Run("target_"+tc.name, func(t *testing.T) {
			srv := newServer(t, tc.pluginName, tc.targetCmd)
			resp, err := dispatch(t, srv, tc.ops...)
			require.ErrorIs(t, err, plugindispatch.ErrPluginProcessNotRunning, "expected forwarding to %s", tc.targetCmd)
			if tc.pluginName == "bgp-adj-rib-in" {
				requireAdjRefusal(t, resp, err)
			}
		})
	}
}
