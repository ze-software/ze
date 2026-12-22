// Design: docs/architecture/api/commands.md -- the commit grammar is the leaves ze-cli-commit-cmd declares
// Related: commit.go -- handleCommit reads those leaves

package commit

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// cmdRequestCommit is the command whose leaves handleCommit reads.
const cmdRequestCommit = "request commit"

// commitArgs binds words to the leaves of request commit, as every route does
// before it calls the handler. The test fails when the model refuses them.
func commitArgs(t *testing.T, words ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs(cmdRequestCommit, words, nil)
	require.NoError(t, err, "the model refused %s %q", cmdRequestCommit, words)
	return validated
}

// TestCommitReadsTheDeclaredLeaves proves every line shape the grammar
// accepts reaches its action through the action, name and route leaves.
//
// VALIDATES: the action-first order, with route after withdraw before or
// after the action and name, runs its action.
// PREVENTS: the handler reading words the model did not bind, so a shape the
// declared grammar accepts is refused or a shape it refuses runs.
func TestCommitReadsTheDeclaredLeaves(t *testing.T) {
	ctx := newTestContext(&mockReactor{})

	for _, words := range [][]string{
		{"start", "shape"},
		{"withdraw", "shape", "route", "10.0.0.0/24"},
		{"route", "10.0.2.0/24", "withdraw", "shape"},
		{"announce", "shape", "peer", "*", "text", "nhop", "192.0.2.1", "nlri", "add", "10.0.3.0/24"},
		{"show", "shape"},
		{"list"},
		{"rollback", "shape"},
	} {
		resp, err := handleCommit(ctx, commitArgs(t, words...))
		require.NoError(t, err, "%q", words)
		require.Equal(t, plugin.StatusDone, resp.Status, "%q: %s", words, resp.Error)
		_, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "%q answered %T", words, resp.Data)
	}
}

// TestCommitRefusesWordsItDoesNotDeclare proves a word the grammar does not
// declare is refused rather than dropped, and nothing is queued.
//
// VALIDATES: a third bare word, a name after list, a route after an action
// other than withdraw, and a first word that is no action (the name typed
// before the action) are each refused with a problem naming the word, a why
// and the grammar as the fix.
// PREVENTS: `request commit start a b` opening commit a and dropping b, or
// `request commit end a route 10.0.0.0/24` sending the commit while the route
// the operator typed is ignored.
func TestCommitRefusesWordsItDoesNotDeclare(t *testing.T) {
	ctx := newTestContext(&mockReactor{})
	resp, err := handleCommit(ctx, commitArgs(t, "start", "held"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	for _, tc := range []struct {
		words   []string
		problem string
		fix     string
	}{
		{[]string{"show", "held", "extra"}, `unexpected word "extra" after commit show`, "request commit show <name>"},
		{[]string{"held", "show", "extra"}, `unknown commit action "held"`, `show command help "request commit"`},
		{[]string{"held", "show"}, `unknown commit action "held"`, `show command help "request commit"`},
		{[]string{"list", "held"}, `unexpected word "held" after commit list`, "request commit list"},
		{[]string{"end", "held", "route", "10.0.0.0/24"}, `unexpected word "route" after commit end`, "request commit end <name>"},
		{[]string{"end", "held", "peer", "192.0.2.9"}, `unexpected word "peer" after commit end`, "request commit end <name>"},
		{[]string{"start", "other", "text", "nlri"}, `unexpected word "text" after commit start`, "request commit start <name>"},
	} {
		validated, err := command.ValidateModelArgs(cmdRequestCommit, tc.words, nil)
		if err != nil {
			// The dispatcher's leftover judgment met the word first.
			assert.Contains(t, err.Error(), tc.words[len(tc.words)-1], "%q", tc.words)
			continue
		}
		resp, err := handleCommit(ctx, validated)
		require.Error(t, err, "%q", tc.words)
		assert.Equal(t, plugin.StatusError, resp.Status, "%q", tc.words)
		refusal, isOperatorError := errors.AsType[*opererr.Error](err)
		require.True(t, isOperatorError, "%q refused with %T: %v", tc.words, err, err)
		assert.Equal(t, tc.problem, refusal.Problem())
		assert.NotEmpty(t, refusal.Why())
		assert.Equal(t, tc.fix, refusal.Fix())
	}

	resp, err = handleCommit(ctx, commitArgs(t, "show", "held"))
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 0, data["withdrawals"], "a refused line queued nothing")
}

// TestCommitRefusesAnActionWithNoName proves every action but list, typed
// with no name, is refused with an operator error naming the action's own
// grammar as its fix.
//
// VALIDATES: the model accepts the action alone (name is optional, as list
// takes none), and the handler then refuses it with the problem "missing name
// after commit <action>", a why, and the fix `request commit <action> <name>`
// (`route <prefix>` added for withdraw), rendered on the response as the
// error returned.
// PREVENTS: a bare usage line or a Go error with no fix reaching the
// operator, or an action running against an empty commit name.
func TestCommitRefusesAnActionWithNoName(t *testing.T) {
	ctx := newTestContext(&mockReactor{})

	for _, tc := range []struct {
		action string
		fix    string
	}{
		{"start", "request commit start <name>"},
		{"end", "request commit end <name>"},
		{"eor", "request commit eor <name>"},
		{"rollback", "request commit rollback <name>"},
		{"show", "request commit show <name>"},
		{"withdraw", "request commit withdraw <name> route <prefix>"},
		{"announce", "request commit announce <name> peer <selector> text <update text>"},
	} {
		resp, err := handleCommit(ctx, commitArgs(t, tc.action))
		require.Error(t, err, "%s", tc.action)
		require.NotNil(t, resp, "%s", tc.action)
		assert.Equal(t, plugin.StatusError, resp.Status, "%s", tc.action)
		refusal, isOperatorError := errors.AsType[*opererr.Error](err)
		require.True(t, isOperatorError, "%s refused with %T: %v", tc.action, err, err)
		assert.Equal(t, "missing name after commit "+tc.action, refusal.Problem())
		assert.NotEmpty(t, refusal.Why())
		assert.Equal(t, tc.fix, refusal.Fix())
		assert.Equal(t, refusal.Error(), resp.Error, "%s: the response carries the operator error", tc.action)
	}

	resp, err := handleCommit(ctx, commitArgs(t, "list"))
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "list answered %T", resp.Data)
	assert.Equal(t, 0, data["count"], "a refused start opened no commit")
}
