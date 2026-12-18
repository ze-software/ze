// Design: docs/architecture/api/commands.md -- the bgp provider's forwardRibRoutes
// Related: rib.go, yang/ze-rib-cmd.yang
package rib

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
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
			proc := process.NewProcess(plugin.PluginConfig{Name: pluginName})
			defs := make([]pluginserver.CommandDef, len(cmds))
			for i, name := range cmds {
				defs[i] = pluginserver.CommandDef{Name: name}
			}
			for _, res := range srv.Dispatcher().Registry().Register(proc, defs) {
				require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
			}
		}
		return srv
	}

	dispatch := func(t *testing.T, srv *pluginserver.Server, ops ...command.PipeOperation) (*plugin.Response, error) {
		t.Helper()
		ctx := &pluginserver.CommandContext{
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
	for _, tc := range absentCases {
		t.Run("absent_"+tc.name, func(t *testing.T) {
			srv := newServer(t, "", nil...)
			resp, err := dispatch(t, srv, tc.ops...)
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			var oe *opererr.Error
			require.True(t, errors.As(err, &oe), "absent bgp-adj-rib-in must return opererr")
			assert.Contains(t, oe.Problem(), "bgp-adj-rib-in")
			assert.Contains(t, oe.Fix(), "bgp-adj-rib-in")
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
			_, err := dispatch(t, srv, tc.ops...)
			require.ErrorIs(t, err, pluginserver.ErrPluginProcessNotRunning, "expected forwarding to %s", tc.targetCmd)
		})
	}
}
