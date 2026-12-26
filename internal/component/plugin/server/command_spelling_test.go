// Design: docs/architecture/aaa-tacacs.md -- an authorizer reads the command as Ze spells it
// Related: selector_keyword_test.go -- keywordDispatcher and the commands it registers

package server

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The plugin command of this file, and the same command typed with a Kelvin
// sign, which has three bytes and lower-cases to the one-byte k.
const (
	spelledPlugin = "show test kiosk-spelling"
	typedPlugin   = "SHOW Test \u212aiosk-spelling"
)

// spelledDispatcher answers a dispatcher that holds keywordDispatcher's builtins
// and the plugin command spelledPlugin, served by no running process.
func spelledDispatcher(t *testing.T) *dispatch.Dispatcher {
	t.Helper()
	d, _ := keywordDispatcher(t)
	proc := process.NewProcess(plugin.PluginConfig{Name: "spelling-fixture"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{{Name: spelledPlugin}})
	require.Len(t, results, 1)
	require.Empty(t, results[0].Error)
	return d
}

// TestAuthorizerReadsTheCommandAsSpelled asks what an authorizer and an
// accountant receive for a command typed in other letters than Ze's.
//
// Method: each line is dispatched under a typed authorizer, the shape the TACACS+
// client implements, and under a string authorizer. Both refuse, so no handler
// runs.
//
// VALIDATES: the words that name the command arrive as Ze spells them, a value
// and the pipe chain as typed, and accounting records the line authorized.
// PREVENTS: a TACACS+ rule on `clear demo out` passed by `CLEAR demo out`.
// MUTATION: make spellCommandWords answer head unchanged; every row turns red.
func TestAuthorizerReadsTheCommandAsSpelled(t *testing.T) {
	for _, tt := range []struct {
		name, line string
		want       []string
		text       string
	}{
		{"every word", "CLEAR Demo OUT Edge1", []string{"clear", "demo", "out", "Edge1"}, "clear demo out Edge1"},
		{"value inside the command", "Request demo Edge1 TEARDOWN 2", []string{"request", "demo", "Edge1", "teardown", "2"}, "request demo Edge1 teardown 2"},
		{"value moved to its place", "REQUEST Edge1 Demo teardown 2", []string{"request", "demo", "Edge1", "teardown", "2"}, "request demo Edge1 teardown 2"},
		{"pipe chain", "CLEAR demo out Edge1 | match Up", []string{"clear", "demo", "out", "Edge1", "|", "match", "Up"}, "clear demo out Edge1 | match Up"},
		{"plugin command", typedPlugin, []string{"show", "test", "kiosk-spelling"}, spelledPlugin},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := spelledDispatcher(t)
			typed := &captureCommandArgsAuthorizer{allow: false}
			d.SetAuthorizer(typed)
			accountant := &typedAccountingCapture{}
			d.SetAccountingHook(accountant)
			_, err := d.Dispatch(&dispatch.CommandContext{Username: "operator"}, tt.line)
			require.ErrorIs(t, err, dispatch.ErrUnauthorized)
			assert.Equal(t, tt.want, slices.Concat([]string{typed.command}, typed.args))
			assert.Equal(t, [][]string{tt.want}, accountant.startTokens)

			whole := &captureAuthorizer{allow: false}
			d.SetAuthorizer(whole)
			_, err = d.Dispatch(&dispatch.CommandContext{Username: "operator"}, tt.line)
			require.ErrorIs(t, err, dispatch.ErrUnauthorized)
			assert.Equal(t, tt.text, whole.command)
		})
	}
}

// TestSpelledPathEndsAtAQuotedSpace asks whether a word typed in quotes with a
// space inside is read as two words of a command.
//
// Method: one plugin registers a command and a longer one that begins with it. The
// line writes two words of the longer one as a single quoted word. A policy that
// allows everything counts what it is asked, and the plugin has no process, so a
// line that names a command is refused for that and not as unknown.
//
// VALIDATES: such a line is refused as unknown on the one-shot route before the
// policy is asked, the stream reader leaves it as typed, and the resolver names no
// command for its words.
// PREVENTS: `show "test kiosk" detail` run as `show test kiosk`, with `detail`
// lost.
// MUTATION: drop the word check of pathWordCount; the resolver and
// longerCommandPath find the longer command. Drop the check on a short head in
// spellCommandWords too; the line runs as the shorter one, so the policy is asked.
func TestSpelledPathEndsAtAQuotedSpace(t *testing.T) {
	d := dispatch.NewDispatcher()
	proc := process.NewProcess(plugin.PluginConfig{Name: "quoted-fixture"})
	for _, result := range d.Registry().Register(proc, []dispatch.CommandDef{{Name: "show test kiosk"}, {Name: "show test kiosk detail"}}) {
		require.Empty(t, result.Error)
	}
	policy := &captureCommandArgsAuthorizer{allow: true}
	d.SetAuthorizer(policy)

	for _, typed := range []string{`show "test kiosk" detail`, `show "test kiosk"`, `"show test" kiosk detail`, `SHOW test "kiosk detail"`} {
		_, err := d.Dispatch(&dispatch.CommandContext{Username: "operator"}, typed)
		require.ErrorIs(t, err, dispatch.ErrUnknownCommand, typed)
		assert.False(t, policy.structuredCalled, "%s reached the authorizer", typed)

		line, err := d.ReadStreamLine(typed, command.StreamRenderingEngine)
		require.NoError(t, err)
		assert.Equal(t, typed, line.Text())
	}
	resolved, err := d.LineCommand([]string{"show", "test kiosk", "detail"})
	require.NoError(t, err)
	assert.False(t, resolved.Known, "a quoted word was read as two words of %s", resolved.Path)
	assert.False(t, d.LongerCommandPath([]string{"show", "test kiosk", "detail"}, 1))
	assert.True(t, d.LongerCommandPath([]string{"show", "test", "kiosk", "detail"}, 1))
}

// TestStreamLineIsReadAsSpelled asks for the line the three stream routes account
// and authorize: each hands StreamLine.Text to the dispatcher.
//
// VALIDATES: the stream reader answers the command as Ze spells it.
// PREVENTS: a TACACS+ rule on a monitor command passed by its upper-case form.
// MUTATION: make spellCommandWords answer head unchanged.
func TestStreamLineIsReadAsSpelled(t *testing.T) {
	d := spelledDispatcher(t)
	line, err := d.ReadStreamLine(typedPlugin, command.StreamRenderingEngine)
	require.NoError(t, err)
	typed := &captureCommandArgsAuthorizer{allow: true}
	d.SetAuthorizer(typed)
	require.True(t, d.IsAuthorized(&dispatch.CommandContext{Username: "operator"}, line.Text(), true))
	assert.Equal(t, []string{"show", "test", "kiosk-spelling"}, slices.Concat([]string{typed.command}, typed.args))
}

// TestTypedDispatchIsAuthorizedAsSpelled asks what is authorized and accounted
// when a plugin runs another plugin's command with typed arguments, the route
// that does not read a line.
//
// VALIDATES: the command is authorized as it is registered, and the arguments
// keep their letters.
// PREVENTS: a plugin reaching a command under letters no rule names.
// MUTATION: drop the commandSpelling call of dispatchCommandArgsResponse.
func TestTypedDispatchIsAuthorizedAsSpelled(t *testing.T) {
	d := spelledDispatcher(t)
	typed := &captureCommandArgsAuthorizer{allow: false}
	d.SetAuthorizer(typed)
	accountant := &typedAccountingCapture{}
	d.SetAccountingHook(accountant)
	s := &Server{dispatcher: d}
	s.ctx, s.cancel = context.WithCancel(t.Context())
	defer s.cancel()
	// The grant check before this one compares the letters the plugin declared,
	// so the caller declares the command as it types it.
	const called = "Show TEST kiosk-spelling"
	caller := process.NewProcess(plugin.PluginConfig{Name: "caller-plugin"})
	caller.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: "cli:" + called}}})

	_, err := s.dispatchCommandArgs(t.Context(), caller, called, []string{"Edge1"}, "")
	require.ErrorIs(t, err, dispatch.ErrUnauthorized)
	assert.Equal(t, spelledPlugin, typed.command)
	assert.Equal(t, []string{"Edge1"}, typed.args)
	assert.Equal(t, [][]string{{"show", "test", "kiosk-spelling", "Edge1"}}, accountant.startTokens)
}

// TestArgumentCompletionIsAuthorizedAsSpelled asks what is authorized when a
// client completes the arguments of a command it names in other letters.
//
// VALIDATES: a builtin and a plugin command are authorized as they are
// registered, and a name nothing registered as it was typed.
// PREVENTS: a TACACS+ rule on a command not covering the values its completion
// reads.
// MUTATION: drop the commandSpelling call of handleArgComplete.
func TestArgumentCompletionIsAuthorizedAsSpelled(t *testing.T) {
	for _, tt := range []struct{ name, typed, want string }{
		{"builtin", "CLEAR Demo out", keywordTrailing},
		{"plugin", typedPlugin, spelledPlugin},
		{"not registered", "Show Nothing", "Show Nothing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := spelledDispatcher(t)
			policy := &captureCommandArgsAuthorizer{allow: false}
			ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "operator", Authorizer: policy}
			_, err := handleArgComplete(ctx, tt.typed, []string{"Edge1"}, "")
			require.ErrorIs(t, err, dispatch.ErrUnauthorized)
			assert.Equal(t, tt.want, policy.command)
			assert.Equal(t, []string{"Edge1"}, policy.args)
		})
	}
}

// TestWordsAfterCommandAreCutByWord asks for the words handed to a plugin or a
// subsystem after the ones that name the command.
//
// VALIDATES: the words are the ones typed after the command, whatever the byte
// length of the letters that named it.
// PREVENTS: a command typed with a Kelvin sign handing the plugin the end of its
// own name as an argument.
// MUTATION: cut input at len(name); the two Kelvin rows turn red.
func TestWordsAfterCommandAreCutByWord(t *testing.T) {
	for _, tt := range []struct {
		name, input, command string
		want                 []string
	}{
		{"one letter for one letter", "SHOW test kiosk Edge1 two", "show test kiosk", []string{"Edge1", "two"}},
		{"Kelvin sign", "show test \u212aiosk Edge1 two", "show test kiosk", []string{"Edge1", "two"}},
		{"Kelvin sign, quoted word", "show test \u212aiosk \"edge one\"", "show test kiosk", []string{"edge one"}},
		{"no word after", "show test kiosk", "show test kiosk", nil},
		{"no command", "Edge1 two", "", []string{"Edge1", "two"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := dispatch.WordsAfterCommand(tt.input, tt.command)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
	_, err := dispatch.WordsAfterCommand("show test", "show test kiosk")
	require.Error(t, err, "a name longer than the line was cut to no argument")
}
