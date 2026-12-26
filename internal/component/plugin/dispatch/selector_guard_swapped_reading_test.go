// Design: docs/architecture/api/commands.md -- the tail judgment takes no bare word as a guarded selector by position.
package dispatch

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestGuardedSelectorKeywordOnlyValueEitherOrder proves, through Dispatch,
// the readings of two bare words on a command whose selector is guarded and
// whose family is keyword-only: the family typed before the selector has one
// reading, answered with the keyword in its fix, and two words either of which
// may be the family are the guard's, whose fix guesses no selector.
//
// VALIDATES: `clear demo out ipv4/unicast *` gets the fix `clear demo out *
// family ipv4/unicast`; `clear demo out ipv4/unicast ipv6/unicast` gets the
// guard's why naming the keyword family and the fix `clear demo out
// <selector>`; the handler never runs.
// PREVENTS: the leftover refusal, or the guard's two-value keyword form
// (selectorKeywordReading), answering the second line with the first word as
// the selector (`clear demo out ipv4/unicast family ipv6/unicast`) when the
// words read as well the other way.
func TestGuardedSelectorKeywordOnlyValueEitherOrder(t *testing.T) {
	called := 0
	d := guardTailDispatcher(t, "clear demo out", []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewEnumArg("family", []string{"ipv4/unicast", "ipv6/unicast"}, command.ArgOptions{KeywordOnly: true})),
	}, &called)

	_, err := d.Dispatch(&CommandContext{}, "clear demo out ipv4/unicast *")
	require.Error(t, err)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.Equal(t, `"clear demo out ipv4/unicast *" holds the word ipv4/unicast, which clear demo out does not take`, refusal.Problem())
	assert.Equal(t, "clear demo out * family ipv4/unicast", refusal.Fix())

	_, err = d.Dispatch(&CommandContext{}, "clear demo out ipv4/unicast ipv6/unicast")
	require.Error(t, err)
	refusal, isOperatorError = errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.Equal(t, "clear demo out requires a selector", refusal.Problem())
	assert.Contains(t, refusal.Why(), "ipv4/unicast ipv6/unicast are 2 values typed without a keyword,"+
		" so none is taken as the selector, and each other value is typed after its keyword: family.")
	assert.Equal(t, "clear demo out <selector>", refusal.Fix())
	assert.Zero(t, called)
}

// TestSelectorKeywordReadingTakesOneOrderOnly proves the guard's two-value
// keyword form names a selector only when the words read one way: the first
// as the selector and the second as the other leaf's value, or the reverse,
// never when they read both ways.
//
// VALIDATES: with the family keyword-only and the selector an enum of peers,
// `edge1 ipv4/unicast` and `ipv4/unicast edge1` both answer `edge1` as the
// selector and `ipv4/unicast` as the family; with a selector that takes any
// word, `ipv4/unicast ipv6/unicast` answers no reading, and a family the line
// already typed after its keyword answers none either.
// PREVENTS: the fix `clear demo out ipv4/unicast family ipv6/unicast` for two
// words either of which may be the selector.
// MUTATION: drop the swapped reading; `ipv4/unicast edge1` answers no reading
// and `ipv4/unicast ipv6/unicast` answers ipv4/unicast as the selector.
func TestSelectorKeywordReadingTakesOneOrderOnly(t *testing.T) {
	family := commandtest.Must(command.NewEnumArg("family", []string{"ipv4/unicast", "ipv6/unicast"}, command.ArgOptions{KeywordOnly: true}))
	named := &Command{Name: "clear demo out", ArgDefs: []command.ArgDef{
		commandtest.Must(command.NewEnumArg(SelectorLeaf, []string{"edge1", "edge2"}, command.ArgOptions{Mandatory: true})), family,
	}}
	anyWord := &Command{Name: "clear demo out", ArgDefs: []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})), family,
	}}
	keywords := []string{"family"}

	for _, args := range [][]string{{"edge1", "ipv4/unicast"}, {"ipv4/unicast", "edge1"}} {
		selector, value, found := selectorKeywordReading(named, keywords, args, args)
		require.True(t, found, "%v reads one way", args)
		assert.Equal(t, "edge1", selector, "%v", args)
		assert.Equal(t, "ipv4/unicast", value, "%v", args)
	}

	both := []string{"ipv4/unicast", "ipv6/unicast"}
	_, _, found := selectorKeywordReading(anyWord, keywords, both, both)
	assert.False(t, found, "two words either of which may be the selector have no one reading")

	typed := []string{"*", "family", "ipv4/unicast", "ipv6/unicast"}
	_, _, found = selectorKeywordReading(anyWord, keywords, typed, []string{"*", "ipv6/unicast"})
	assert.False(t, found, "a family typed after its keyword is not typed again")
}
