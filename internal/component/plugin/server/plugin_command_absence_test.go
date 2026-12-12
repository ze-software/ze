// Design: docs/architecture/api/commands.md -- a plugin command whose plugin does not run
// Related: plugin_command_absence.go -- forwardRefusal

package server

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestForwardToUnregisteredPluginNamesThePluginAndTheFix drives the forward a
// compiled-in plugin command's builtin makes when no running plugin has
// registered the command: the state every surface can reach, since the
// command's node is in every command tree whether or not its plugin runs.
//
// VALIDATES: the answer is an operator error that names the command and the
// compiled-in plugin serving it, and ends with the fix that runs it: the
// restart of the endpoint the configuration runs it under, the endpoint to
// configure when none does, the plugin's own name when no process manager is
// there to ask, and the plugin list when no compiled-in plugin serves the
// command. Every answer still wraps ErrUnknownCommand.
// PREVENTS: the admin console, or any surface, answering a command it offers
// with "plugin command not registered (plugin may not be running)", which
// names no plugin and no fix.
func TestForwardToUnregisteredPluginNamesThePluginAndTheFix(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		implementation = "zz-absence-fixture"
		command        = "show zz-absence-fixture state"
	)
	require.NoError(t, registry.Register(registry.Registration{
		Name:        implementation,
		Description: "test plugin serving one command it has not registered",
		Commands:    []rpc.CommandDecl{{Name: command, ShortHelp: "Show the fixture state."}},
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))

	serverWith := func(configs []plugin.PluginConfig) *CommandContext {
		s := &Server{}
		s.procManager.Store(process.NewProcessManager(configs))
		return &CommandContext{Server: s}
	}
	cases := []struct {
		name    string
		ctx     *CommandContext
		command string
		problem string
		fix     string
	}{
		{
			name:    "configured-under-another-endpoint",
			ctx:     serverWith([]plugin.PluginConfig{{Name: "edge-state", Internal: true, Run: implementation}}),
			command: command,
			problem: `plugin "edge-state" serves it and is not running`,
			fix:     "ze request plugin restart edge-state",
		},
		{
			name:    "not-configured",
			ctx:     serverWith(nil),
			command: command,
			problem: `plugin "zz-absence-fixture" serves it, and no bus endpoint of the configuration runs that plugin`,
			fix:     "set bus endpoint zz-absence-fixture internal zz-absence-fixture",
		},
		{
			name:    "no-process-manager",
			ctx:     &CommandContext{},
			command: command,
			problem: `plugin "zz-absence-fixture" serves it and is not running`,
			fix:     "ze request plugin restart zz-absence-fixture",
		},
		{
			name:    "no-compiled-in-provider",
			ctx:     serverWith(nil),
			command: "show zz-absence-fixture unknown",
			problem: "no running plugin serves it",
			fix:     "ze show plugin list",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := NewDispatcher()
			_, err := d.ForwardToPlugin(tc.ctx, tc.command, nil, "")
			require.ErrorIs(t, err, ErrUnknownCommand)
			refusal, isOperator := errors.AsType[*opererr.Error](err)
			require.True(t, isOperator, "want an operator error, got %v", err)
			assert.Contains(t, refusal.Problem(), `"`+tc.command+`"`)
			assert.Contains(t, refusal.Problem(), tc.problem)
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
}
