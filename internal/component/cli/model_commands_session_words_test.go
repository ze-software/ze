package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRetiredSessionVerbsAreUnknown covers the verbs the session words
// replaced: `who` by `show sessions`, `adopt` by `resume session` and
// `disconnect` by `discard session`.
//
// VALIDATES: each retired verb is refused as an unknown command and changes
// nothing: the earlier session keeps its changes.
// PREVENTS: a retired spelling surviving as an alias beside its replacement.
func TestRetiredSessionVerbsAreUnknown(t *testing.T) {
	model, lostID := resumeModels(t)
	for _, line := range []string{"who", "adopt all", "adopt " + lostID, "disconnect " + lostID} {
		_, err := model.dispatchCommand(line)
		require.Error(t, err, "line %q", line)
		assert.Contains(t, err.Error(), "unknown command", "line %q", line)
	}
	assert.Equal(t, []string{lostID}, model.editor.ResumableSessions(), "a retired verb moved or dropped the changes")
}

// TestShowSessionsListsAndTakesNoPath covers `show sessions`.
//
// VALIDATES: `show sessions` lists the earlier session with its change count;
// a word after it is refused with its usage and the fix `show sessions`.
// PREVENTS: `sessions` read as a config path, and extra words ignored.
func TestShowSessionsListsAndTakesNoPath(t *testing.T) {
	model, lostID := resumeModels(t)
	result, err := model.dispatchCommand("show sessions")
	require.NoError(t, err)
	assert.Contains(t, result.output, lostID+" - 2 pending changes")

	_, err = model.dispatchCommand("show sessions bgp")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "usage: show sessions")
	assert.Contains(t, err.Error(), "fix: show sessions")
}

// TestDiscardSessionDropsOneOtherSession covers `discard session <id>` typed
// in the editor.
//
// VALIDATES: `discard session` with no id is refused naming `show sessions`;
// with the earlier session's id it drops that session's changes and says so;
// this session's own changes are untouched.
// PREVENTS: `session` read as a config path after `discard`, and a bare
// `discard session` reaching any session.
func TestDiscardSessionDropsOneOtherSession(t *testing.T) {
	model, lostID := resumeModels(t)

	_, err := model.dispatchCommand("discard session")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "usage: discard session <session-id>")
	assert.Contains(t, err.Error(), "fix: show sessions")
	assert.Equal(t, []string{lostID}, model.editor.ResumableSessions(), "a refused discard session dropped the changes")

	_, err = model.dispatchCommand("set bgp peer peer1 timer receive-hold-time 120")
	require.NoError(t, err)
	result, err := model.dispatchCommand("discard session " + lostID)
	require.NoError(t, err)
	assert.Equal(t, "Discarded the pending changes of session "+lostID, result.statusMessage)
	assert.Empty(t, model.editor.ResumableSessions(), "the earlier session kept its changes")
	assert.Len(t, model.editor.PendingChanges(model.editor.SessionID()), 1, "this session's own change was touched")
}

// TestResumeNeedsTheSessionKeyword covers the grammar of `resume`.
//
// VALIDATES: `resume`, `resume all`, `resume <id>` and `resume session` are
// refused with the usage and the fix `show sessions`, and move nothing;
// `resume session <id>` takes the earlier session over.
// PREVENTS: a verb-last spelling (`resume <id>`) accepted beside the
// verb-first one.
func TestResumeNeedsTheSessionKeyword(t *testing.T) {
	model, lostID := resumeModels(t)
	for _, line := range []string{"resume", "resume all", "resume " + lostID, "resume session"} {
		_, err := model.dispatchCommand(line)
		require.Error(t, err, "line %q", line)
		assert.Contains(t, err.Error(), "usage: resume session all | resume session <session-id>", "line %q", line)
		assert.Contains(t, err.Error(), "fix: show sessions", "line %q", line)
	}
	assert.Equal(t, []string{lostID}, model.editor.ResumableSessions(), "a refused resume moved the changes")

	result, err := model.dispatchCommand("resume session " + lostID)
	require.NoError(t, err)
	assert.Equal(t, "Resumed 2 pending changes from 1 earlier session", result.statusMessage)
	assert.Empty(t, model.editor.ResumableSessions())
}

// TestSessionWordsComplete covers completion of the session words.
//
// VALIDATES: `resume ` offers `session`, `resume session ` offers `all`,
// `discard ` offers `session` beside `all`, and `show ` offers `sessions`.
// PREVENTS: a session command an operator cannot reach by tab.
func TestSessionWordsComplete(t *testing.T) {
	completer := newTestCompleter(t)
	texts := func(input string) []string {
		var out []string
		for _, c := range completer.Complete(nil, input, nil) {
			out = append(out, c.Text)
		}
		return out
	}
	assert.Equal(t, []string{"session"}, texts("resume "))
	assert.Equal(t, []string{"all"}, texts("resume session "))
	assert.Empty(t, texts("resume all "))
	assert.Contains(t, texts("discard "), "all")
	assert.Contains(t, texts("discard "), "session")
	assert.Contains(t, texts("show "), "sessions")
	assert.Contains(t, texts("show sess"), "sessions")
	assert.NotContains(t, texts(""), "who")
	assert.NotContains(t, texts(""), "adopt")
	assert.NotContains(t, texts(""), "disconnect")
	assert.Contains(t, texts(""), "resume")
}
