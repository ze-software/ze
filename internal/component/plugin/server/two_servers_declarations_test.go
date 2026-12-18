// Design: docs/architecture/api/commands.md -- two servers in one process declare under two scopes
// Related: startup.go -- onRegistration, declarationOwner, the write and the owner it is recorded under

package server

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestTwoServersHoldTheSamePluginDeclarations runs one plugin's Stage 1 in two
// servers of this process, as an in-process chaos sweep with two workers does,
// and reads the command registries while both hold it, after the first server
// releases it, and after the second does.
//
// VALIDATES: each server of a process holds its own plugins' pipe operations,
// aliases and answer shapes; one server's release leaves the other's; a second
// plugin declaring the same path inside ONE server is still refused, naming the
// plugin that holds it; and a server whose plugin declares something else on a
// path another server holds is refused.
// PREVENTS: `le chaos fuzz --workers 2` refusing the second daemon's plugins as
// "already holds", and the first daemon to stop taking the operations away from
// the one still running.
func TestTwoServersHoldTheSamePluginDeclarations(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	const (
		name = "two-servers"
		path = "show two servers"
	)
	newServer := func() *Server {
		s, err := NewServer(&ServerConfig{ConfigNeedHolds: holdsForEmptyConfig}, &mockReactor{})
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(context.Background())
		s.ctx, s.cancel = ctx, cancel
		t.Cleanup(cancel)
		return s
	}
	declare := func(s *Server, argument string) (*process.Process, error) {
		proc := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true})
		t.Cleanup(func() { s.withdrawPluginCommands(name) })
		return proc, (&engineStartupSink{s: s, proc: proc}).onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Commands:        []rpc.CommandDecl{{Name: path, Shape: rpc.AnswerTypeTable}},
			Pipes: []rpc.PipeDecl{
				{Command: path, Name: "top", Argument: argument},
				{Command: path, Name: "brief", Expansion: "select name"},
			},
		})
	}
	requireHeld := func(when string) {
		t.Helper()
		require.Len(t, command.PipeFiltersForCommand(path), 1, "%s: the pipe operation", when)
		aliases := command.AliasesForCommand(path)
		require.Condition(t, func() bool {
			for i := range aliases {
				if aliases[i].Name == "brief" {
					return true
				}
			}
			return false
		}, "%s: the pipe alias", when)
		shape, declared := command.ShapeForCommand(path)
		require.True(t, declared, "%s: the answer shape", when)
		require.Equal(t, command.ShapeTab, shape, when)
	}

	first, second, third := newServer(), newServer(), newServer()
	firstProc, err := declare(first, "count")
	require.NoError(t, err)
	secondProc, err := declare(second, "count")
	require.NoError(t, err, "the second server's plugin is refused what the first server's declared")
	requireHeld("both servers run the plugin")

	// The server's own registry refuses a second plugin the command name, so
	// the command registries are asked directly.
	err = registerPluginPipes(second.declarationOwner("two-servers-rival"),
		[]rpc.PipeDecl{{Command: path, Name: "top", Argument: "count"}}, []rpc.CommandDecl{{Name: path}})
	require.Error(t, err, "a second owner inside one server is accepted")
	assert.Contains(t, err.Error(), `already holds the pipe operations top of plugin "two-servers"`)
	assert.Contains(t, err.Error(), "pipe operation refused: two-servers-rival: ")

	_, err = declare(third, "none")
	require.Error(t, err, "two servers hold two different operation sets on one path")
	assert.Contains(t, err.Error(), "already holds the pipe operations")

	first.releasePluginRegistrations(firstProc)
	requireHeld("the first server released the plugin")

	second.releasePluginRegistrations(secondProc)
	assert.Nil(t, command.PipeFiltersForCommand(path), "the operation outlived both servers' plugins")
	_, declared := command.ShapeForCommand(path)
	assert.False(t, declared, "the shape outlived both servers' plugins")
}

// TestScopedServerTakesBackEveryDeclaration runs a Stage 1 that declares every
// kind of command declaration on a server as NewServer builds it, with the
// scope it hands out. newLifecycleStartupServer replaces that scope, so a
// withdrawal there that named the plain plugin name would pass.
//
// VALIDATES: a pipe operation, a pipe alias, a protocol provider, an answer
// shape, a command declaration (the default selector and the leftover
// redirect), a failure and an example are all held while the plugin runs, and
// none is after a Stage 1 refused at its protocol provider (when only the pipe
// operation and the pipe alias are registered yet), after a Stage 1 that failed
// on a family conflict, after releasePluginRegistrations, or after the server's
// stop.
// PREVENTS: a write or a withdrawal in startup.go or restart.go that names the
// plugin where it owes declarationOwner, which leaks the declaration in the
// daemon and nowhere else.
func TestScopedServerTakesBackEveryDeclaration(t *testing.T) {
	openProviderCommand(t)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	const (
		name = "scoped-declarations"
		path = "show widget" // commandRedirectDeclaration's command
	)
	declaration := func() *rpc.DeclareRegistrationInput {
		input := internalProviderDeclaration()
		commands, pipes := commandRedirectDeclaration()
		commands[0].Shape = rpc.AnswerTypeTable
		commands[0].Failures = []rpc.CommandFailureDecl{{Message: "the widget is not known", Fix: "show widget"}}
		commands[0].Examples = []rpc.CommandExampleDecl{{Command: "show widget", Summary: "List the widgets."}}
		input.Commands = append(input.Commands, commands...)
		input.Pipes = slices.Concat(pipes, []rpc.PipeDecl{{Command: path, Name: "brief", Expansion: "select id"}})
		return input
	}
	kinds := []struct {
		name string
		held func() bool
	}{
		{"pipe operation", func() bool { return len(command.PipeFiltersForCommand(path)) > 0 }},
		{"pipe alias", func() bool {
			for _, alias := range command.AliasesForCommand(path) {
				if alias.Name == "brief" {
					return true
				}
			}
			return false
		}},
		{"protocol provider", func() bool {
			_, found := command.ProtocolProviderFor(providerCommand, providerProtocol)
			return found
		}},
		{"answer shape", func() bool { _, found := command.ShapeForCommand(path); return found }},
		{"default selector", func() bool { _, found := command.DefaultSelectorForCommand(path); return found }},
		{"leftover redirect", func() bool { _, found := command.LeftoverRedirectForCommand(path); return found }},
		{"failure", func() bool { return len(command.FailuresForCommand(path)) > 0 }},
		{"example", func() bool { return len(command.ExamplesForCommand(path)) > 0 }},
	}
	requireEvery := func(t *testing.T, want bool, when string) {
		t.Helper()
		for _, kind := range kinds {
			assert.Equal(t, want, kind.held(), "%s: is the %s held", when, kind.name)
		}
	}
	start := func(t *testing.T, input *rpc.DeclareRegistrationInput) (*Server, *process.Process, error) {
		t.Helper()
		s, err := NewServer(&ServerConfig{ConfigNeedHolds: holdsForEmptyConfig}, &mockReactor{})
		require.NoError(t, err)
		require.NotEqual(t, name, s.declarationOwner(name), "the server has no scope of its own, so this test proves nothing")
		s.ctx, s.cancel = context.WithCancel(context.Background())
		t.Cleanup(func() {
			s.withdrawPluginCommands(name)
			s.cancel()
		})
		proc := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true})
		return s, proc, (&engineStartupSink{s: s, proc: proc}).onRegistration(input)
	}

	t.Run("a Stage 1 refused at its protocol provider", func(t *testing.T) {
		requireEvery(t, false, "before this Stage 1")
		input := declaration()
		// The clash: the provider's command already holds a view of this name.
		// Only the live registry knows it, so every check before the pipes are
		// registered accepts the declaration.
		provider := &input.ProtocolProviders[0]
		provider.Views = append(provider.Views, rpc.ProviderViewDecl{Name: baseView, Argument: "none"})
		_, _, err := start(t, input)
		require.Error(t, err)
		require.Contains(t, err.Error(), "which the command declares as its own")
		requireEvery(t, false, "after the refused Stage 1")
	})

	t.Run("a Stage 1 that fails on a family conflict", func(t *testing.T) {
		requireEvery(t, false, "before this Stage 1")
		input := declaration()
		// The conflict: the AFI number is IPv4's and the name is not.
		input.Families = []rpc.FamilyDecl{
			{Name: "not-ipv4/scoped", Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 206},
		}
		_, _, err := start(t, input)
		require.Error(t, err)
		require.Contains(t, err.Error(), "family registration conflict")
		requireEvery(t, false, "after the failed Stage 1")
	})

	t.Run("a release of the plugin", func(t *testing.T) {
		s, proc, err := start(t, declaration())
		require.NoError(t, err)
		requireEvery(t, true, "while the plugin runs")
		s.releasePluginRegistrations(proc)
		requireEvery(t, false, "after the release")
	})

	t.Run("the server's stop", func(t *testing.T) {
		s, _, err := start(t, declaration())
		require.NoError(t, err)
		requireEvery(t, true, "while the plugin runs")
		s.Stop()
		requireEvery(t, false, "after the stop")
	})
}
