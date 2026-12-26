// Design: docs/architecture/api/commands.md -- the lines the dispatcher refuses rather than move a selector
// Related: selector_keyword_test.go -- keywordDispatcher
// Related: selector_spellings_test.go -- dispatchScoped, and the spellings that run

package dispatch

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// dispatchRefused dispatches line with no authorizer and answers the operator
// error that refuses it. It requires that no handler ran, that the response
// carries the same text, and that the line was accounted as typed.
func dispatchRefused(t *testing.T, line string) *opererr.Error {
	t.Helper()
	d, calls := keywordDispatcher(t)
	accountant := &fakeAccountant{}
	d.SetAccountingHook(accountant)
	resp, err := d.Dispatch(&CommandContext{}, line)
	require.Error(t, err)
	assert.Empty(t, *calls, "no handler may run")
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, refusal.Error(), resp.Error)
	assert.Equal(t, []string{line}, accountant.starts)
	return refusal
}

// dispatchUnknown dispatches line with no authorizer and requires the refusal of a
// line that names no command: an operator error that wraps ErrUnknownCommand,
// with no response beside it (TestDispatcherUnknownCommand), no handler run, and
// the line accounted as typed.
func dispatchUnknown(t *testing.T, line string) {
	t.Helper()
	d, calls := keywordDispatcher(t)
	accountant := &fakeAccountant{}
	d.SetAccountingHook(accountant)
	resp, err := d.Dispatch(&CommandContext{}, line)
	require.ErrorIs(t, err, ErrUnknownCommand)
	_, isOperatorError := errors.AsType[*opererr.Error](err)
	assert.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.Nil(t, resp)
	assert.Empty(t, *calls, "no handler may run")
	assert.Equal(t, []string{line}, accountant.starts)
}

// TestPathValueOfAnotherLeafIsRefused asks whether a line that types a second
// value between the words of a command, for a leaf no path word names, is refused
// instead of run.
//
// Method: one command whose other mandatory leaf has a pattern, as `request peer
// refresh` has, and one whose other mandatory leaf has none, as `send bgp
// withdraw tag` has. Each line is dispatched alone, then under a deny entry on
// the peer. The same value typed after the command, behind its leaf's name, is
// dispatched with and without that entry.
//
// VALIDATES: the line runs nothing and is refused as one that names no command;
// with the value after the command it runs on the same peer, and the deny entry
// covers it.
// PREVENTS: `request 192.0.2.9 peer ipv4/unicast refresh` running under a text
// that `deny request peer 192.0.2.9 refresh` does not match.
// MUTATION: drop the SelectorLeaf check of command.ImplicitInvocationArg; every
// row runs its handler.
func TestPathValueOfAnotherLeafIsRefused(t *testing.T) {
	for _, test := range []struct {
		name  string
		line  string
		path  string
		entry string
		after string
	}{
		{"leaf with a pattern", "request 192.0.2.9 demo ipv4/unicast refresh",
			keywordPatterned, "request demo 192.0.2.9",
			"request demo 192.0.2.9 refresh family ipv4/unicast"},
		{"leaf with a pattern, quoted, with a chain", `request "192.0.2.9" DEMO "ipv4/unicast" refresh | json`,
			keywordPatterned, "request demo 192.0.2.9",
			"request DEMO 192.0.2.9 refresh family ipv4/unicast"},
		{"leaf with no pattern", "send demo 192.0.2.9 withdraw junk tag *",
			keywordLoose, "send demo 192.0.2.9 withdraw tag",
			"send demo 192.0.2.9 withdraw tag key junk *"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dispatchUnknown(t, test.line)

			calls, err := dispatchScoped(t, denyEntry(test.entry), test.line)
			require.ErrorIs(t, err, ErrUnknownCommand)
			assert.Empty(t, calls, "the deny entry must not be passed")

			calls, err = dispatchScoped(t, denyEntry(test.entry), test.after)
			require.ErrorIs(t, err, ErrUnauthorized)
			assert.Empty(t, calls)

			d, ran := keywordDispatcher(t)
			_, err = d.Dispatch(&CommandContext{}, test.after)
			require.NoError(t, err, "the value typed after the command must run")
			require.Len(t, *ran, 1)
			assert.Equal(t, test.path, (*ran)[0].path)
			assert.Equal(t, spellingDenied, (*ran)[0].value)
		})
	}
}

// TestSelectorGivenTwiceIsRefused asks whether a line that gives the selector two
// values after the command is refused, also when the command ends with a free text
// that would take the second one.
//
// VALIDATES: nothing runs, the line is accounted as typed, and the fix writes
// `<selector>` in its place and keeps the other words.
// PREVENTS: `request peer disable selector edge1 selector edge2` disabling edge1
// with the message "selector edge2", and Ze choosing between two peers.
// MUTATION: drop the Repeated check of placeSelector, or the free text case of
// command.TakeLeafValue; the rows with a free text then run their handler.
func TestSelectorGivenTwiceIsRefused(t *testing.T) {
	for _, test := range []struct{ name, line, path, fix string }{
		{"two pairs", keywordTrailing + " selector edge1 selector edge2", keywordTrailing, "clear demo out <selector>"},
		{"two pairs around another", keywordTrailing + " selector edge1 family ipv4/unicast selector edge2", keywordTrailing, "clear demo out <selector> family ipv4/unicast"},
		{"two pairs before a free text", keywordText + " selector edge1 selector edge2", keywordText, "request demo <selector> disable"},
		{"two pairs and a free text", keywordText + " selector edge1 SELECTOR edge2 for maintenance", keywordText, "request demo <selector> disable for maintenance"},
		{"a second keyword with no value", keywordText + " selector edge1 selector", keywordText, "request demo <selector> disable"},
		{"bare, then a pair before a free text", keywordText + " edge1 selector edge2", keywordText, "request demo <selector> disable"},
		{"no selector guard, two pairs", keywordTextUnguarded + " selector edge1 selector edge2", keywordTextUnguarded, "request demo retain <selector>"},
		{"no selector guard, bare then a pair", keywordTextUnguarded + " edge1 selector edge2", keywordTextUnguarded, "request demo retain <selector>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			refusal := dispatchRefused(t, test.line)
			assert.Equal(t, `duplicate keyword "selector": `+test.path+" is given its selector twice", refusal.Problem())
			assert.Equal(t, test.fix, refusal.Fix())
		})
	}
}

// TestFreeTextKeepsTheWordSelector asks whether a free text may still hold the
// word selector where the line gives the selector once.
//
// VALIDATES: the command runs on the one selector, and its text is whole.
// PREVENTS: a message refused for a word its leaf says is never a keyword (the
// message leaf of `request peer disable`, ze-peer-cmd.yang).
// MUTATION: refuse every line whose text holds the keyword; each row goes red.
func TestFreeTextKeepsTheWordSelector(t *testing.T) {
	for _, test := range []struct {
		line string
		text []string
	}{
		{"request demo edge1 disable selector edge2", []string{"selector", "edge2"}},
		{"request demo disable selector edge1 message selector edge2", []string{"message", "selector", "edge2"}},
		{"request demo disable selector edge1 the selector change", []string{"the", "selector", "change"}},
	} {
		t.Run(test.line, func(t *testing.T) {
			d, calls := keywordDispatcher(t)
			_, err := d.Dispatch(&CommandContext{}, test.line)
			require.NoError(t, err)
			require.Len(t, *calls, 1)
			assert.Equal(t, "edge1", (*calls)[0].peer)
			assert.Equal(t, test.text, (*calls)[0].tokens)
		})
	}
}
