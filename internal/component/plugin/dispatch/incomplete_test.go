package dispatch

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestDispatcherRefusesACommandPrefix proves a prefix of registered commands
// never runs and is answered with every whole form below it.
//
// VALIDATES: ai/rules/cli.md, acting on everything needs an explicit all:
// "clear dns cache" stops before its selector, so it is refused and the
// refusal names "clear dns cache all" and the narrower forms. A handler
// registered on the whole form is not called.
// PREVENTS: a typo, an early Enter or a tab completion that stops at the
// prefix reaching the all-effect, or the operator being told only "unknown
// command" with no way to find the explicit form.
func TestDispatcherRefusesACommandPrefix(t *testing.T) {
	d := NewDispatcher()
	called := false
	handler := func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	for _, name := range []string{"clear dns cache all", "clear dns cache stats", "clear dns cache record"} {
		require.NoError(t, d.Register(name, handler, "test"))
	}

	resp, err := d.Dispatch(nil, "clear dns cache")
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.False(t, called, "a bare prefix ran a handler")

	var incomplete *IncompleteCommandError
	require.True(t, errors.As(err, &incomplete), "want IncompleteCommandError, got %T: %v", err, err)
	assert.Equal(t, "clear dns cache", incomplete.Prefix)
	assert.Equal(t, []string{"clear dns cache all", "clear dns cache record", "clear dns cache stats"}, incomplete.Forms)
	assert.True(t, strings.Contains(err.Error(), "\n  clear dns cache all"), "the refusal must name the explicit all form: %q", err.Error())

	_, err = d.Dispatch(nil, "clear dns cache all")
	require.NoError(t, err)
	assert.True(t, called, "the explicit all form must run")
}

// TestDispatcherUnknownInputIsNotAPrefix proves input that prefixes no
// registered command stays an unknown command.
//
// VALIDATES: the prefix refusal answers only for a strict prefix of a
// registered command, including a prefix that runs past a token boundary.
// PREVENTS: a typo being reported as an incomplete command with an empty list.
func TestDispatcherUnknownInputIsNotAPrefix(t *testing.T) {
	d := NewDispatcher()
	handler := func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	require.NoError(t, d.Register("clear dns cache all", handler, "test"))

	for _, input := range []string{"clear dns cach", "clear dns cache everything", "show nothing"} {
		_, err := d.Dispatch(nil, input)
		require.Error(t, err, input)
		assert.True(t, errors.Is(err, ErrUnknownCommand), "%q: want ErrUnknownCommand, got %v", input, err)
	}
}

// TestDispatcherRefusesAPluginCommandPrefix proves the refusal reads the
// plugin registry as well as the builtins, and leaves hidden commands out.
//
// VALIDATES: a prefix of plugin commands is refused with the visible plugin
// forms, merged and sorted with the builtin forms below the same prefix; a
// hidden plugin command is never listed, and a prefix whose only completions
// are hidden stays an unknown command.
// PREVENTS: the refusal naming a command that completion and help keep hidden,
// or a plugin-only prefix falling through to "unknown command".
func TestDispatcherRefusesAPluginCommandPrefix(t *testing.T) {
	d := NewDispatcher()
	handler := func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	require.NoError(t, d.Register("show widget builtin", handler, "test"))
	// A plugin command is hidden by ze:hidden on its node (AC-100).
	bindCommandNodes(d.Registry(),
		commandNodeFixture{path: "show widget plugin", summary: "visible plugin form"},
		commandNodeFixture{path: "show widget secret", summary: "hidden plugin form", hidden: true},
		commandNodeFixture{path: "debug vault dump", summary: "hidden only", hidden: true},
	)
	proc := process.NewProcess(plugin.PluginConfig{Name: "widget-proc"})
	results := d.Registry().Register(proc, []CommandDef{
		{Name: "show widget plugin"},
		{Name: "show widget secret"},
		{Name: "debug vault dump"},
	})
	for _, result := range results {
		require.True(t, result.OK, "%s: %s", result.Name, result.Error)
	}

	_, err := d.Dispatch(nil, "show widget")
	var incomplete *IncompleteCommandError
	require.True(t, errors.As(err, &incomplete), "want IncompleteCommandError, got %T: %v", err, err)
	assert.Equal(t, []string{"show widget builtin", "show widget plugin"}, incomplete.Forms)
	assert.NotContains(t, err.Error(), "secret", "the refusal named a hidden command")

	for _, input := range []string{"debug vault", "debug"} {
		_, err = d.Dispatch(nil, input)
		require.Error(t, err, input)
		assert.True(t, errors.Is(err, ErrUnknownCommand), "%q: a prefix of hidden commands only must stay unknown, got %v", input, err)
		assert.False(t, errors.As(err, &incomplete), "%q: the refusal revealed a hidden command: %v", input, err)
	}
}

// TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown proves a prefix whose
// only builtin commands below it are hidden is an unknown command, and that a
// prefix with a visible builtin below it lists that form alone.
//
// VALIDATES: the hidden builtin a protocol provider registers, below a
// grouping that holds nothing else, leaves that grouping the ordinary unknown
// command, as a prefix of hidden plugin commands is
// (spec-show-rib-9-static-connected AC-5), and the incomplete refusal of a
// mixed prefix never names the hidden builtin.
// PREVENTS: a provider's grouping answered "is not a whole command ... Type
// one of:" with the provider's hidden command, which the operator is refused
// when typing, instead of the unknown-command refusal.
func TestDispatcherRefusesAPrefixOfHiddenBuiltinsAsUnknown(t *testing.T) {
	d := NewDispatcher()
	handler := func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	require.NoError(t, d.RegisterWithOptions("show gizmo rib", handler, "hidden provider command", RegisterOptions{Hidden: true}))
	require.NoError(t, d.RegisterWithOptions("show gadget rib", handler, "hidden provider command", RegisterOptions{Hidden: true}))
	require.NoError(t, d.Register("show gadget status", handler, "visible command"))

	for _, input := range []string{"show gizmo", "SHOW GIZMO"} {
		_, err := d.Dispatch(nil, input)
		require.Error(t, err, input)
		assert.True(t, errors.Is(err, ErrUnknownCommand), "%q: a prefix of hidden builtins only must stay unknown, got %v", input, err)
		var incomplete *IncompleteCommandError
		assert.False(t, errors.As(err, &incomplete), "%q: the refusal revealed a hidden builtin: %v", input, err)
		assert.Contains(t, err.Error(), "unknown command", input)
		assert.NotContains(t, err.Error(), "gizmo rib", "%q: the refusal named the hidden builtin", input)
	}

	_, err := d.Dispatch(nil, "show gadget")
	var incomplete *IncompleteCommandError
	require.True(t, errors.As(err, &incomplete), "want IncompleteCommandError, got %T: %v", err, err)
	assert.Equal(t, []string{"show gadget status"}, incomplete.Forms, "the refusal lists the visible builtin alone")
	assert.NotContains(t, err.Error(), "gadget rib", "the refusal named the hidden builtin")
}

// TestDispatcherRunsAWholeCommandThatIsAlsoAPrefix proves a registered
// command still runs when longer commands extend it.
//
// VALIDATES: "show peer" runs its own handler although "show peer detail" is
// registered too; only input that is no whole command is refused.
// PREVENTS: the prefix refusal shadowing a whole command because longer forms
// exist below it.
func TestDispatcherRunsAWholeCommandThatIsAlsoAPrefix(t *testing.T) {
	d := NewDispatcher()
	var ran []string
	register := func(name string) {
		handler := func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			ran = append(ran, name)
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}
		require.NoError(t, d.Register(name, handler, "test"))
	}
	register("show peer")
	register("show peer detail")

	resp, err := d.Dispatch(nil, "show peer")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, []string{"show peer"}, ran)
}

// TestSelectorRefusalPlacesTheSelectorWhereDispatchReadsIt proves the guard's
// refusal of a command whose selector is anchored to an interior key token
// names the line with `<selector>` after that token, not after the whole path.
// Method: register `request peer teardown` with its selector anchored to
// `peer`, the shape ze-peer-cmd.yang declares, and dispatch it bare and with
// two unkeyed values; then dispatch the documented form the refusal names and
// see the handler run with that selector.
//
// VALIDATES: the refusal is an operator error that names the command, says
// what a selector is, and ends with the fix `request peer <selector>
// teardown` on the bare form; on two values either of which may be the
// selector (a free-text reason) the fix is that same line and the why names
// the keyword reason; on two values that read one way only (a reason the
// model limits to `maintenance`) the fix is the keyword form with the
// selector inside the path; and the line it names is one Dispatch accepts.
// PREVENTS: a refusal whose fix, `request peer teardown <selector>`, is a
// line the dispatcher does not read the selector from, and a keyword form
// that guesses which of two valid readings the operator meant.
func TestSelectorRefusalPlacesTheSelectorWhereDispatchReadsIt(t *testing.T) {
	const help = "* for every peer, or an address, a peer name or an AS pattern"
	var gotPeer string
	teardown := func(reason command.ArgDef) *Dispatcher {
		defs := []command.ArgDef{
			commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil,
				command.ArgOptions{Mandatory: true, Anchor: "peer", ShortHelp: help})),
			reason,
		}
		d := NewDispatcher()
		handler := func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			gotPeer = ctx.Peer
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}
		require.NoError(t, d.RegisterWithOptions("request peer teardown", handler, "Tear a session down",
			RegisterOptions{RequiresSelector: true, ArgDefs: defs}))
		return d
	}
	d := teardown(commandtest.Must(command.NewStringArg("reason", nil, nil, command.ArgOptions{})))

	_, err := d.Dispatch(&CommandContext{}, "request peer teardown")
	require.Error(t, err)
	assert.Equal(t, "request peer teardown requires a selector\n"+
		"This command needs selector: "+help+"\n"+
		"fix: request peer <selector> teardown", err.Error())
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error")
	assert.Equal(t, "request peer <selector> teardown", refusal.Fix())

	// The selector and the free-text reason are both plain strings, so
	// `192.0.2.1 maintenance` reads as well with `maintenance` as the
	// selector and `192.0.2.1` as the reason. The keyword form this case once
	// expected (`request peer 192.0.2.1 teardown reason maintenance`) took the
	// first value as the selector by position alone: it guessed one of two
	// valid readings, so the guard writes `<selector>` and names the keyword.
	// The model declares no narrower kind for either leaf that could pick one
	// reading, and telling an address from a peer name here would judge the
	// words outside the model.
	_, err = d.Dispatch(&CommandContext{}, "request peer teardown 192.0.2.1 maintenance")
	require.Error(t, err)
	assert.Equal(t, "request peer teardown requires a selector\n"+
		"192.0.2.1 maintenance are 2 values typed without a keyword, so none is taken as the selector,"+
		" and each other value is typed after its keyword: reason."+
		" This command needs selector: "+help+"\n"+
		"fix: request peer <selector> teardown", err.Error())
	refusal, isOperatorError = errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error")
	assert.Equal(t, "request peer <selector> teardown", refusal.Fix())

	// A reason the model limits to `maintenance` cannot take `192.0.2.1`, so
	// the two values read one way only, and the keyword form names both, the
	// selector where Dispatch reads it.
	d = teardown(commandtest.Must(command.NewEnumArg("reason", []string{"maintenance"}, command.ArgOptions{})))
	_, err = d.Dispatch(&CommandContext{}, "request peer teardown 192.0.2.1 maintenance")
	require.Error(t, err)
	assert.Equal(t, "request peer teardown requires a selector\n"+
		"192.0.2.1 maintenance are 2 values typed without a keyword, so none is taken as the selector."+
		" This command needs selector: "+help+"\n"+
		"fix: request peer 192.0.2.1 teardown reason maintenance", err.Error())
	refusal, isOperatorError = errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error")
	assert.Equal(t, "request peer 192.0.2.1 teardown reason maintenance", refusal.Fix())

	resp, err := d.Dispatch(&CommandContext{}, "request peer 192.0.2.1 teardown reason maintenance")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "192.0.2.1", gotPeer, "the line the refusal names must bind the selector")
}

// TestImplicitSelectorRefusalNamesALineDispatchAccepts proves the refusal of a
// command whose selector has no anchor names a fix the dispatcher reads.
// Method: register `show demo entry detail` with an unanchored mandatory
// selector, the implicit shape, dispatch it bare, put a value in the fix line
// where it says `<selector>`, and dispatch that line.
//
// VALIDATES: the fix writes `<selector>` after the whole path, as
// docs/architecture/cli/command-verbs.md states for a leaf with no anchor, and
// the line it names binds the selector and runs the handler.
// PREVENTS: a fix line that the dispatcher refuses again.
func TestImplicitSelectorRefusalNamesALineDispatchAccepts(t *testing.T) {
	d := NewDispatcher()
	var gotSelector string
	handler := func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		gotSelector = ctx.Selector(SelectorLeaf)
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	require.NoError(t, d.RegisterWithOptions("show demo entry detail", handler, "Show entry detail", RegisterOptions{
		RequiresSelector: true,
		ArgDefs:          []command.ArgDef{commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true}))},
	}))

	_, err := d.Dispatch(&CommandContext{}, "show demo entry detail")
	require.Error(t, err)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error")
	require.Equal(t, "show demo entry detail <selector>", refusal.Fix())

	resp, err := d.Dispatch(&CommandContext{}, strings.Replace(refusal.Fix(), "<selector>", "node-1", 1))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, "node-1", gotSelector, "the line the refusal names must bind the selector")
}
