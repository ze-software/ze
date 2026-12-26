// Design: docs/architecture/api/commands.md -- the tail judgment takes no bare word as a guarded selector by position.
package dispatch

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// guardTailDispatcher registers path as a command that requires a selector,
// with defs as its leaves and a handler that counts its calls in called.
func guardTailDispatcher(t *testing.T, path string, defs []command.ArgDef, called *int) *Dispatcher {
	t.Helper()
	d := NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(path, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		*called++
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Act on one peer", RegisterOptions{RequiresSelector: true, ArgDefs: defs}))
	return d
}

// TestGuardedSelectorTakesNoBareWordByPosition proves that a line holding
// more bare words than its command's open leaves take is answered by the
// dispatcher's selector guard, through Dispatch, and that no word of it is
// taken as the selector by its position.
//
// VALIDATES: `announce unicast 10.0.0.0/24`, one word more than the selector
// takes, is refused with the guard's problem, its why that none of the two
// values is taken as the selector, and the fix `announce <selector>`; the
// handler never runs.
// PREVENTS: the leftover refusal answering with the fix `announce unicast`,
// which would announce to a peer named "unicast", a command the operator did
// not type.
// MUTATION: drop the GuardedLeaf the Dispatch resolver sets; the tail
// judgment's open selector leaf takes `unicast` and the fix names it.
func TestGuardedSelectorTakesNoBareWordByPosition(t *testing.T) {
	called := 0
	d := guardTailDispatcher(t, "announce", []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
	}, &called)

	_, err := d.Dispatch(&CommandContext{}, "announce unicast 10.0.0.0/24")
	require.Error(t, err)
	assert.Zero(t, called)
	assert.Equal(t, "announce requires a selector\n"+
		"unicast 10.0.0.0/24 are 2 values typed without a keyword, so none is taken as the selector."+
		" The command definition makes selector mandatory and supplies no further explanation\n"+
		"fix: announce <selector>", err.Error())
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.NotContains(t, refusal.Fix(), "unicast", "the fix must guess no selector")
}

// TestGuardedSelectorOutOfBandKeepsTheLeftoverRefusal proves the guard takes
// the line only when it answers for it: with the selector given out of band,
// the one bare word is the selector leaf's, and a second word is the leftover
// refusal's.
//
// VALIDATES: `peer raw deadbeef extra` with CommandContext.Peer set is refused
// as holding a word the command does not take, and its fix keeps `deadbeef`;
// the handler never runs.
// PREVENTS: a line the guard never sees (it speaks only with no selector
// bound) kept unjudged by the tail judgment, so a stray word reaches the
// handler.
func TestGuardedSelectorOutOfBandKeepsTheLeftoverRefusal(t *testing.T) {
	called := 0
	d := guardTailDispatcher(t, "peer raw", []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
	}, &called)

	_, err := d.Dispatch(&CommandContext{Peer: "10.0.0.9"}, "peer raw deadbeef extra")
	require.Error(t, err)
	assert.Zero(t, called)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.Equal(t, `"peer raw deadbeef extra" holds the word extra, which peer raw does not take`, refusal.Problem())
	assert.Equal(t, "peer raw deadbeef", refusal.Fix())
}

// TestGuardedSelectorKeywordOnlyValue proves the two readings of a line whose
// command has a keyword-only leaf beside its selector: a lone bare value that
// leaf takes leaves the line one reading, answered by the leftover refusal
// with the keyword, and a stray word beside a family already typed after its
// keyword is the guard's, whose fix guesses neither the selector nor a value
// for the typed family.
//
// VALIDATES: `clear demo out * ipv4/unicast` gets the fix `clear demo out *
// family ipv4/unicast`; `clear demo out * family ipv4/unicast extra` gets the
// guard's why naming `* extra` and the fix `clear demo out <selector>`.
// PREVENTS: the guard's two-value keyword form writing `family extra` after a
// family the line already typed, a fix that runs nothing the operator asked
// for.
func TestGuardedSelectorKeywordOnlyValue(t *testing.T) {
	called := 0
	d := guardTailDispatcher(t, "clear demo out", []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewEnumArg("family", []string{"ipv4/unicast", "ipv6/unicast"}, command.ArgOptions{KeywordOnly: true})),
	}, &called)

	_, err := d.Dispatch(&CommandContext{}, "clear demo out * ipv4/unicast")
	require.Error(t, err)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.Equal(t, `"clear demo out * ipv4/unicast" holds the word ipv4/unicast, which clear demo out does not take`, refusal.Problem())
	assert.Equal(t, "clear demo out * family ipv4/unicast", refusal.Fix())

	_, err = d.Dispatch(&CommandContext{}, "clear demo out * family ipv4/unicast extra")
	require.Error(t, err)
	assert.Equal(t, "clear demo out requires a selector\n"+
		"* extra are 2 values typed without a keyword, so none is taken as the selector,"+
		" and each other value is typed after its keyword: family."+
		" The command definition makes selector mandatory and supplies no further explanation\n"+
		"fix: clear demo out <selector>", err.Error())
	assert.Zero(t, called)
}
