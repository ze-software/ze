// Design: docs/architecture/api/commands.md -- a selector typed by its keyword is bound as one typed in its place
// Related: clear_dispatch_test.go -- ribClearDispatcher, and the same route for the bare selector

package rib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TestClearBgpRibTypedParametersReachThePlugin asks whether the line an
// interface builds from a clear's named parameters passes the dispatcher, the
// forwarder and the plugin hand-off.
//
// Method: command.WriteInvocation writes the line from the leaves the schema
// declares, as MCP, the web form, REST and gRPC do, and the dispatcher of the
// server the daemon builds runs it with bgp-rib registered for a process that is
// not running, so a line that passes every judgment fails only for that.
//
// VALIDATES: both clears accept a selector given by name, alone and beside a
// family.
// PREVENTS: the forwarder counting the keyword as a word no leaf took
// (ribClearArgs), which refuses the line after the dispatcher accepted it.
// MUTATION: return nil at the top of placeSelector (plugin/server).
func TestClearBgpRibTypedParametersReachThePlugin(t *testing.T) {
	_, defs := ribClearDispatcher(t)
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	d := srv.Dispatcher()
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	for _, result := range d.Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdRibClearIn}, {Name: cmdRibClearOut}}) {
		require.True(t, result.OK, "register %s: %s", result.Name, result.Error)
	}
	for _, test := range []struct {
		name   string
		path   string
		values map[string]string
	}{
		{"in every peer", cmdRibClearIn, map[string]string{ribClearSelectorLeaf: "*"}},
		{"in one peer", cmdRibClearIn, map[string]string{ribClearSelectorLeaf: "10.0.0.1"}},
		{"out every peer", cmdRibClearOut, map[string]string{ribClearSelectorLeaf: "*"}},
		{"out one family", cmdRibClearOut, map[string]string{ribClearSelectorLeaf: "*", ribClearFamilyLeaf: "ipv4/unicast"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var line textbuf.Buffer
			command.WriteInvocation(&line, strings.Fields(test.path), command.InvocationArgs(defs[test.path]), test.values)
			resp, err := d.Dispatch(&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}, line.String())
			if resp != nil {
				assert.Empty(t, resp.Error)
			}
			require.ErrorIs(t, err, plugindispatch.ErrPluginProcessNotRunning, line.String())
		})
	}
}

// TestRibCommandsRefuseAnEmptySelector asks whether each RIB command that takes a
// peer selector refuses an empty one, on the dispatcher and on the plugin
// hand-off, which judges by the model alone.
//
// Method: as above, a line that passes every judgment fails only because bgp-rib
// is not running; the same command with `*` shows that it gets that far.
//
// VALIDATES: the refusal is the length fault of the selector type
// (zt:peer-selector), so the plugin is never asked.
// PREVENTS: `request bgp rib release-routes ""` releasing the retained routes of
// every peer, because the plugin reads an empty selector as every peer and the
// command is registered with no selector guard.
// MUTATION: drop the length of zt:peer-selector and regenerate the compiled YANG;
// the rows of release-routes and retain-routes reach the plugin.
func TestRibCommandsRefuseAnEmptySelector(t *testing.T) {
	const refused = "is outside the accepted length"
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	d := srv.Dispatcher()
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	paths := []string{pathReleaseRoutes, pathRetainRoutes, cmdRibClearIn, cmdRibClearOut}
	for _, path := range paths {
		for _, result := range d.Registry().Register(proc, []plugindispatch.CommandDef{{Name: path}}) {
			require.True(t, result.OK, "register %s: %s", result.Name, result.Error)
		}
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			_, err := d.Dispatch(&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}, path+" *")
			require.ErrorIs(t, err, plugindispatch.ErrPluginProcessNotRunning)
			for _, line := range []string{path + ` ""`, path + ` selector ""`} {
				_, err := d.Dispatch(&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}, line)
				require.ErrorContains(t, err, refused, line)
			}
			_, err = command.ValidateModelArgs(path, []string{""}, nil)
			require.ErrorContains(t, err, refused)
		})
	}
}
