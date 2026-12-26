// Design: docs/architecture/cli/command-verbs.md -- a clear that acts on a set takes an explicit selector.
// Related: rib.go -- the clear bgp rib in and out forwarders under test.

package rib

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ribClearDispatcher answers a dispatcher loaded the way the daemon loads its
// builtins, and the argument definitions the same schema declares per path.
func ribClearDispatcher(t *testing.T) (*plugindispatch.Dispatcher, map[string][]command.ArgDef) {
	t.Helper()
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	defs := yang.PathToArgDefs(loader)
	d := plugindispatch.NewDispatcher()
	require.NoError(t, plugindispatch.LoadBuiltins(d, yang.WireMethodToPath(loader),
		yang.PathToDescription(loader), yang.PathToHelp(loader), defs, yang.BuildCommandTree(loader)))
	return d, defs
}

// TestClearBgpRibBareIsRefused proves `clear bgp rib in` and `clear bgp rib
// out` alone reach no handler. Method: load every builtin RPC at its YANG path
// and dispatch each bare prefix; the selector guard refuses it before the
// forwarder runs, and its refusal names the explicit every-peer form.
//
// VALIDATES: both RIB clears declare their selector mandatory, in the YANG
// leaf and in RequiresSelector (the explicit-all CLI rule, 2026-10-17), and
// the refusal is an operator error whose why is the leaf's own model text,
// which names `*`, and whose fix is the line with `<selector>`.
// PREVENTS: a typo or an early Enter clearing or replaying a RIB, and a
// refusal that leaves the operator guessing how every peer is said.
func TestClearBgpRibBareIsRefused(t *testing.T) {
	d, _ := ribClearDispatcher(t)
	for _, line := range []string{cmdRibClearIn, cmdRibClearOut} {
		t.Run(line, func(t *testing.T) {
			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, line)
			require.Error(t, err)
			// A lone missing selector is the validator's held refusal, answered
			// as an error response carrying the same text, as
			// TestLoneMissingArgumentSelectorReachesSharedRefusal
			// (plugin/server) pins for the dispatcher.
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Equal(t, err.Error(), resp.Error)
			assertSelectorRefusal(t, err, line, "This command needs selector: ", line+" <selector>")
		})
	}
}

// TestClearBgpRibUnkeyedValuesAreRefused proves a line whose values carry no
// keyword is refused with the selector form named, for each shape the
// keyword-form example does not cover. Method: dispatch three or more unkeyed
// values to clear bgp rib out, and two to clear bgp rib in, which declares no
// other leaf.
//
// VALIDATES: every multi-token refusal says why no selector was taken and
// names `<selector>` with `*`, then any other keyword the command declares.
// PREVENTS: a refusal with no fix in it (ai/rules/user-facing-errors.md).
func TestClearBgpRibUnkeyedValuesAreRefused(t *testing.T) {
	d, _ := ribClearDispatcher(t)
	tests := []struct {
		line string
		path string
		why  string
	}{
		{cmdRibClearIn + " * extra", cmdRibClearIn, "* extra are 2 values typed without a keyword," +
			" so none is taken as the selector. This command needs selector: "},
		{cmdRibClearOut + " * ipv4/unicast extra", cmdRibClearOut, "* ipv4/unicast extra are 3 values" +
			" typed without a keyword, so none is taken as the selector, and each other value is typed after" +
			" its keyword: family. This command needs selector: "},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, tt.line)
			require.Error(t, err)
			assert.Nil(t, resp)
			assertSelectorRefusal(t, err, tt.path, tt.why, tt.path+" <selector>")
		})
	}
}

// assertLeftoverRefusal dispatches line and requires the dispatcher's leftover
// refusal of path: an error response carrying the same text, an operator
// error whose problem quotes line as typed and names refused as the word path
// does not take, whose why says path takes no such word (followed by whyTail,
// empty when the refusal carries no keyword hint), and whose fix is exactly
// fix, alone on the last line.
func assertLeftoverRefusal(t *testing.T, d *plugindispatch.Dispatcher, line, path, refused, whyTail, fix string) {
	t.Helper()
	resp, err := d.Dispatch(&plugindispatch.CommandContext{}, line)
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, err.Error(), resp.Error)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.Equal(t, `"`+line+`" holds the word `+refused+", which "+path+" does not take", refusal.Problem())
	assert.Equal(t, path+" declares no argument or view that takes them"+whyTail, refusal.Why())
	assert.Equal(t, fix, refusal.Fix())
	assert.True(t, strings.HasSuffix(err.Error(), "\nfix: "+fix), "the fix must be the last line: %q", err.Error())
}

// assertSelectorRefusal requires err to be the operator error that refuses
// path for its missing selector: the problem names path, the why starts with
// whyStart and names `*` for every peer from the selector leaf's model text,
// and the fix is exactly fix, alone on the last line.
func assertSelectorRefusal(t *testing.T, err error, path, whyStart, fix string) {
	t.Helper()
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.Equal(t, path+" requires a selector", refusal.Problem())
	assert.True(t, strings.HasPrefix(refusal.Why(), whyStart), "why %q must start with %q", refusal.Why(), whyStart)
	assert.Contains(t, refusal.Why(), "* for every peer")
	assert.Equal(t, fix, refusal.Fix())
	assert.True(t, strings.HasSuffix(err.Error(), "\nfix: "+fix), "the fix must be the last line: %q", err.Error())
}

// TestClearBgpRibOutPositionalFamilyIsRefused proves the family typed with no
// keyword reaches no handler. The model declares `family` ze:keyword-only on
// clear bgp rib out, as its handler reads it only after the keyword, so `*`
// is the selector and the bare family is a word the command does not take.
// Method: dispatch `clear bgp rib out * ipv4/unicast` through the builtin
// dispatcher, the path a daemon takes; the dispatcher's leftover refusal
// answers before the selector guard and the forwarder.
//
// VALIDATES: the problem quotes the line as typed, `*` included; the why names
// the family as the value of its keyword; the fix keeps the selector the
// grammar took, types the family after its keyword so the pasted fix clears
// the one family the operator named, and is the last line.
// PREVENTS: a model that binds the bare family its handler refuses, which
// turned one typo into a selector-guard refusal telling an operator who typed
// `*` that none was taken as the selector.
func TestClearBgpRibOutPositionalFamilyIsRefused(t *testing.T) {
	d, _ := ribClearDispatcher(t)
	assertLeftoverRefusal(t, d, cmdRibClearOut+" * ipv4/unicast", cmdRibClearOut, "ipv4/unicast",
		"; ipv4/unicast is a value of family, typed after its keyword",
		cmdRibClearOut+" * family ipv4/unicast")
}

// TestClearBgpRibWholeFormsReachThePlugin proves every whole form passes the
// dispatcher's typed validation, its selector guard and the plugin hand-off's
// judgement (route R9, routeToProcess), the path the daemon takes. Method:
// build the server the daemon builds, register the bgp-rib plugin's two clear
// commands for a process that is not running, and dispatch each line; a call
// that passes every judgement fails only because no process answers.
//
// VALIDATES: `*` is a valid selector, and a family after its keyword binds,
// at the builtin and again at the plugin's path.
// PREVENTS: `clear bgp rib out *` refused in the daemon as an invalid family,
// because the hand-off judged the forwarded selector against the family leaf.
func TestClearBgpRibWholeFormsReachThePlugin(t *testing.T) {
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	d := srv.Dispatcher()
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	for _, result := range d.Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdRibClearIn}, {Name: cmdRibClearOut}}) {
		require.True(t, result.OK, "register %s: %s", result.Name, result.Error)
	}
	for _, line := range []string{
		cmdRibClearIn + " *",
		cmdRibClearIn + " 10.0.0.1",
		cmdRibClearOut + " *",
		cmdRibClearOut + " 10.0.0.1",
		cmdRibClearOut + " * family ipv4/unicast",
	} {
		t.Run(line, func(t *testing.T) {
			resp, err := d.Dispatch(&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}, line)
			if resp != nil {
				assert.Empty(t, resp.Error)
			}
			require.ErrorIs(t, err, plugindispatch.ErrPluginProcessNotRunning)
		})
	}
}

// TestClearBgpRibArgs proves each whole form hands the plugin the selector and
// family it was typed with. Method: bind the line's tail the way the
// dispatcher does (command.ValidateArgs over the schema's own definitions),
// put the selector where the dispatcher puts it, and read ribClearArgs.
//
// VALIDATES: the forwarders read the bound leaves, never the first raw token.
// PREVENTS: a family typed after its keyword arriving as the selector.
func TestClearBgpRibArgs(t *testing.T) {
	_, defs := ribClearDispatcher(t)
	tests := []struct {
		name string
		path string
		tail []string
		want []string
	}{
		{"in every peer", cmdRibClearIn, []string{"*"}, []string{"*"}},
		{"in one peer", cmdRibClearIn, []string{"10.0.0.1"}, []string{"10.0.0.1"}},
		{"out every peer", cmdRibClearOut, []string{"*"}, []string{"*"}},
		// The family goes after its keyword: the hand-off judges the
		// forwarded words against the plugin's path, whose family leaf is
		// keyword-only.
		{"out one family", cmdRibClearOut, []string{"*", "family", "ipv4/unicast"}, []string{"*", "family", "ipv4/unicast"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validated, err := command.ValidateArgs(tt.tail, defs[tt.path], nil)
			require.NoError(t, err)
			ctx := &plugindispatch.CommandContext{Selectors: map[string]string{"selector": tt.tail[0]}, Peer: tt.tail[0]}
			args, refusal := ribClearArgs(ctx, validated, tt.path)
			require.Nil(t, refusal)
			assert.Equal(t, tt.want, args)
		})
	}
}

// TestClearBgpRibArgsExtraToken proves a token no leaf took is refused rather
// than dropped. Method: bind `* ipv4/unicast`, where the family arrives with no
// keyword, so the keyword-only family leaf takes nothing and the word stays a
// token no leaf took, and read ribClearArgs. The dispatcher refuses that line
// before the forwarder (TestClearBgpRibOutPositionalFamilyIsRefused); this
// pins the forwarder's own refusal for a route that skipped the judgment.
//
// VALIDATES: the refusal names the keyword form of the family.
// PREVENTS: a replay of every family for an operator who named one.
func TestClearBgpRibArgsExtraToken(t *testing.T) {
	_, defs := ribClearDispatcher(t)
	validated, err := command.ValidateArgs([]string{"*", "ipv4/unicast"}, defs[cmdRibClearOut], nil)
	require.NoError(t, err)
	ctx := &plugindispatch.CommandContext{Peer: "*"}
	args, refusal := ribClearArgs(ctx, validated, cmdRibClearOut)
	assert.Nil(t, args)
	require.NotNil(t, refusal)
	assert.Contains(t, refusal.Error, cmdRibClearOut+" * family ipv4/unicast")
}

// TestClearBgpRibArgsNoSelector proves a route that skipped the dispatcher's
// guard is refused by the forwarder, and the refusal names *, rather than the
// forwarder reading the "*" CommandContext.PeerSelector answers for no peer.
//
// VALIDATES: the forwarder never turns a missing selector into every peer.
// PREVENTS: the silent everything default the explicit-all rule removed.
func TestClearBgpRibArgsNoSelector(t *testing.T) {
	for _, path := range []string{cmdRibClearIn, cmdRibClearOut} {
		args, refusal := ribClearArgs(&plugindispatch.CommandContext{}, command.ValidatedArgs{}, path)
		assert.Nil(t, args)
		require.NotNil(t, refusal)
		assert.Equal(t, plugin.StatusError, refusal.Status)
		assert.Contains(t, refusal.Error, path+" * for every peer")
	}
}
