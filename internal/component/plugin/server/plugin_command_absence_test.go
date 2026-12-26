// Design: docs/architecture/api/commands.md -- a plugin command whose plugin does not run
// Related: plugin_command_absence.go -- forwardRefusal
// Related: unknown_command.go -- unknownCommandRefusal, the refusal of a line no registered command takes

package server

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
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
// there to ask, and the list of running plugins when no compiled-in plugin serves the
// command. Every answer still wraps ErrUnknownCommand, and only the one of a
// configured plugin wraps ErrConfiguredPluginNotRunning.
// PREVENTS: a caller that does less without the plugin answering as complete
// while a configured plugin is down; the admin console, or any surface, answering a command it offers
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
		Commands:    []rpc.CommandDecl{{Name: command}},
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))

	serverWith := func(configs []plugin.PluginConfig) *dispatch.CommandContext {
		s := &Server{}
		s.procManager.Store(process.NewProcessManager(configs))
		return &dispatch.CommandContext{Server: s}
	}
	cases := []struct {
		name    string
		ctx     *dispatch.CommandContext
		command string
		problem string
		fix     string
		// configured is true where ze knows that the configuration runs the
		// plugin.
		configured bool
	}{
		{
			name:       "configured-under-another-endpoint",
			ctx:        serverWith([]plugin.PluginConfig{{Name: "edge-state", Internal: true, Run: implementation}}),
			command:    command,
			problem:    `plugin "edge-state" serves it and is not running`,
			fix:        "ze request plugin restart edge-state",
			configured: true,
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
			ctx:     &dispatch.CommandContext{},
			command: command,
			problem: `plugin "zz-absence-fixture" serves it and is not running`,
			fix:     "ze request plugin restart zz-absence-fixture",
		},
		{
			name:    "no-compiled-in-provider",
			ctx:     serverWith(nil),
			command: "show zz-absence-fixture unknown",
			problem: "no running plugin serves it",
			fix:     "ze show system subsystem list",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := dispatch.NewDispatcher()
			_, err := d.ForwardToPlugin(tc.ctx, tc.command, nil, "")
			require.ErrorIs(t, err, dispatch.ErrUnknownCommand)
			assert.Equal(t, tc.configured, errors.Is(err, dispatch.ErrConfiguredPluginNotRunning), "the cause of %v", err)
			refusal, isOperator := errors.AsType[*opererr.Error](err)
			require.True(t, isOperator, "want an operator error, got %v", err)
			assert.Contains(t, refusal.Problem(), `"`+tc.command+`"`)
			assert.Contains(t, refusal.Problem(), tc.problem)
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
}

// TestPluginRouteAnswersTheRefusalTheCLIRouteGives drives the plugin-to-engine
// command route (wrapHandler) for a compiled-in plugin command whose plugin
// does not run: the builtin that forwards to it meets forwardRefusal, and a
// handler may answer a bare ErrUnknownCommand.
//
// VALIDATES: AC-101. The route keeps the command-not-available code, and its
// message is word for word the refusal the CLI route gives the same command
// (ForwardToPlugin, forwardRefusal), naming the plugin endpoint that serves it
// and the restart that runs it, whether the handler answered that operator
// error or a bare ErrUnknownCommand.
// PREVENTS: a plugin reading `command "..." not available (plugin may not be
// running)`, which names no plugin and no fix.
func TestPluginRouteAnswersTheRefusalTheCLIRouteGives(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		implementation = "zz-route-fixture"
		path           = "show zz-route-fixture state"
	)
	require.NoError(t, registry.Register(registry.Registration{
		Name:        implementation,
		Description: "test plugin serving one command it has not registered",
		Commands:    []rpc.CommandDecl{{Name: path}},
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))

	s := &Server{dispatcher: dispatch.NewDispatcher()}
	s.procManager.Store(process.NewProcessManager([]plugin.PluginConfig{{Name: "edge-route", Internal: true, Run: implementation}}))
	_, cliErr := s.dispatcher.ForwardToPlugin(&dispatch.CommandContext{Server: s}, path, nil, "")
	require.ErrorIs(t, cliErr, dispatch.ErrUnknownCommand)
	want := cliErr.Error()
	require.Contains(t, want, `plugin "edge-route" serves it and is not running`)
	require.Contains(t, want, "ze request plugin restart edge-route")

	handlers := map[string]dispatch.Handler{
		"forwarding builtin": func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			return s.dispatcher.ForwardToPlugin(ctx, path, nil, "")
		},
		"bare unknown command": func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			return nil, dispatch.ErrUnknownCommand
		},
	}
	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			_, err := s.wrapHandler(handler, path, true)("m", nil)
			coded, isCoded := errors.AsType[*rpc.CodedError](err)
			require.True(t, isCoded, "the route answered no coded error: %v", err)
			assert.Equal(t, "command-not-available", coded.Code)
			assert.Equal(t, want, coded.Error())
		})
	}
}

// realBuiltinDispatcher answers a dispatcher loaded from the real YANG tree
// and the registered builtin handlers, and a context that reaches it.
func realBuiltinDispatcher(t *testing.T) (*dispatch.Dispatcher, *dispatch.CommandContext) {
	t.Helper()
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")
	d := dispatch.NewDispatcher()
	if err := dispatch.LoadBuiltinsWithAliases(d, dispatch.AllBuiltinRPCs(), yang.WireMethodToPaths(loader), yang.PathToDescription(loader),
		yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)); err != nil {
		t.Fatal(err)
	}
	return d, &dispatch.CommandContext{Server: &Server{dispatcher: d}}
}

// unknownRefusal dispatches line on d and answers its refusal as an operator
// error, after checking that it still wraps ErrUnknownCommand and renders as
// problem, why and fix, one per line, the fix alone on the last.
func unknownRefusal(t *testing.T, d *dispatch.Dispatcher, ctx *dispatch.CommandContext, line string) *opererr.Error {
	t.Helper()
	_, err := d.Dispatch(ctx, line)
	require.Error(t, err, line)
	assert.True(t, errors.Is(err, dispatch.ErrUnknownCommand), "%q: the refusal must still wrap ErrUnknownCommand, got %v", line, err)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "%q: the refusal is an operator error, got %T: %v", line, err, err)
	lines := strings.Split(err.Error(), "\n")
	require.Len(t, lines, 3, "%q: problem, why and fix, one per line: %q", line, err.Error())
	assert.Equal(t, refusal.Problem(), lines[0], "the problem is the first line")
	assert.Equal(t, "fix: "+refusal.Fix(), lines[2], "the fix is the last line, alone")
	return refusal
}

// TestUnknownCommandRefusalNamesTheNearestPrefixHelp drives the real
// dispatcher with a line whose first word starts registered commands and whose
// second word nothing below it takes.
//
// VALIDATES: AC-5: the refusal of a line no registered command takes is an
// operator error that still wraps ErrUnknownCommand; its problem holds
// `unknown command` and the words typed, its why names the nearest registered
// prefix and the first word nothing below it takes, and its fix, alone on the
// last line, is the help of that prefix, which answers when run.
// PREVENTS: the bare "unknown command", with no why and no fix, on every
// daemon surface; a fix that names a help which refuses.
func TestUnknownCommandRefusalNamesTheNearestPrefixHelp(t *testing.T) {
	d, ctx := realBuiltinDispatcher(t)

	refusal := unknownRefusal(t, d, ctx, "show nosuch thing")
	assert.Equal(t, `unknown command "show nosuch thing"`, refusal.Problem())
	assert.Equal(t, `no registered command takes these words: "show" takes no word "nosuch"`, refusal.Why())
	assert.Equal(t, `show command help "show"`, refusal.Fix())

	// The fix is only a fix when the help it names answers. `show command help`
	// and `system command help` answer from one producer
	// (CommandHelpResponse); the second is a builtin of this package.
	answer, err := d.Dispatch(ctx, `system command help name "show"`)
	require.NoError(t, err, "the help of the nearest prefix must answer")
	require.NotNil(t, answer)
	assert.Equal(t, plugin.StatusDone, answer.Status, "answer: %s", answer.Error)
	data, isMap := answer.Data.(plugin.Map)
	require.True(t, isMap, "the prefix help is one record, got %T", answer.Data)
	assert.Equal(t, "show", data[fieldCommand])
	forms, isList := data[fieldCommands].([]string)
	require.True(t, isList, "the prefix help lists the commands below it, got %T", data[fieldCommands])
	require.NotEmpty(t, forms)
	for _, form := range forms {
		assert.True(t, strings.HasPrefix(form, "show "), "%q is not below the prefix show", form)
	}
}

// TestUnknownCommandRefusalOfAFirstWordNamesTheCatalog drives the real
// dispatcher with a line whose first word starts no command.
//
// VALIDATES: AC-5: with no leading word that prefixes a registered command,
// the why names the first word and the fix is `show command catalog`.
// PREVENTS: a fix that names the help of a prefix the operator never typed, or
// a near-miss spelling that respells a former command.
func TestUnknownCommandRefusalOfAFirstWordNamesTheCatalog(t *testing.T) {
	d, ctx := realBuiltinDispatcher(t)

	refusal := unknownRefusal(t, d, ctx, "zzqqnosuch thing")
	assert.Equal(t, `unknown command "zzqqnosuch thing"`, refusal.Problem())
	assert.Equal(t, `no registered command takes these words: no command starts with the word "zzqqnosuch"`, refusal.Why())
	assert.Equal(t, "show command catalog", refusal.Fix())
}

// TestUnknownCommandRefusalMasksASecret proves the words the refusal echoes
// pass through config.DisplayCommand.
//
// VALIDATES: AC-5: a value typed after a credential keyword is masked in the
// problem, and in the why when it is the word nothing below the prefix takes.
// PREVENTS: a mistyped password reaching the operator's screen, a transcript
// or an API answer in clear, which the Debug log line already prevents.
func TestUnknownCommandRefusalMasksASecret(t *testing.T) {
	d := dispatch.NewDispatcher()
	handler := func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	require.NoError(t, d.Register("zzvault password reveal", handler, "test"))

	refusal := unknownRefusal(t, d, nil, "zzvault password hunter2")
	assert.NotContains(t, refusal.Error(), "hunter2", "the secret reached the refusal")
	assert.Equal(t, `unknown command "zzvault password `+redact.Placeholder+`"`, refusal.Problem())
	assert.Equal(t, `no registered command takes these words: "zzvault password" takes no word "`+redact.Placeholder+`"`, refusal.Why())
	assert.Equal(t, `show command help "zzvault password"`, refusal.Fix())

	refusal = unknownRefusal(t, d, nil, "zzvault nosuch password hunter2")
	assert.NotContains(t, refusal.Error(), "hunter2", "the secret reached the refusal")
	assert.Equal(t, `no registered command takes these words: "zzvault" takes no word "nosuch"`, refusal.Why())
}

// TestUnknownCommandRefusalNamesNoHiddenCommand proves the prefix the refusal
// and its fix name is read from the commands completion and help offer.
//
// VALIDATES: AC-5: a prefix whose only commands are hidden is no registered
// prefix, so the refusal names the catalog and no hidden word; the help of a
// visible prefix lists only the visible commands below it.
// PREVENTS: the refusal or its help revealing a command ze:hidden keeps out
// of completion and help.
func TestUnknownCommandRefusalNamesNoHiddenCommand(t *testing.T) {
	d := dispatch.NewDispatcher()
	handler := func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	require.NoError(t, d.Register("show widget builtin", handler, "test"))
	bindCommandNodes(d.Registry(),
		commandNodeFixture{path: "show widget plugin", summary: "visible plugin form"},
		commandNodeFixture{path: "show widget secret", summary: "hidden plugin form", hidden: true},
		commandNodeFixture{path: "debug vault dump", summary: "hidden only", hidden: true},
	)
	proc := process.NewProcess(plugin.PluginConfig{Name: "widget-proc"})
	for _, result := range d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "show widget plugin"},
		{Name: "show widget secret"},
		{Name: "debug vault dump"},
	}) {
		require.True(t, result.OK, "%s: %s", result.Name, result.Error)
	}

	refusal := unknownRefusal(t, d, nil, "debug vault nosuch")
	assert.Equal(t, `no registered command takes these words: no command starts with the word "debug"`, refusal.Why())
	assert.Equal(t, "show command catalog", refusal.Fix())
	assert.NotContains(t, refusal.Error(), "dump", "the refusal named a hidden command")

	refusal = unknownRefusal(t, d, nil, "show widget nosuch")
	assert.Equal(t, `show command help "show widget"`, refusal.Fix())

	ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}}
	answer, err := lookupCommandHelp(ctx, "show widget")
	require.NoError(t, err, "the help of a visible prefix answers")
	data, isMap := answer.Data.(plugin.Map)
	require.True(t, isMap, "got %T", answer.Data)
	assert.Equal(t, []string{"show widget builtin", "show widget plugin"}, data[fieldCommands],
		"the help lists the visible commands below the prefix, and no hidden one")

	_, err = lookupCommandHelp(ctx, "debug vault")
	require.Error(t, err, "a prefix of hidden commands only has no help")
}
