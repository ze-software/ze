// Design: docs/architecture/config/yang-config-design.md -- commit, rollback, and discard lifecycle
// Related: conflicts_text.go -- ConflictsText, conflictFix

package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
)

// TestQuestionListsChanges prints hand-built conflicts, as the terminal shows
// them.
//
// VALIDATES: a conflict with a sentence prints it, then each line of what the
// other side changed, then the fix; one without prints the value of each side.
// A secret in the list is masked.
// PREVENTS: a question that does not show the changes it asks about.
func TestQuestionListsChanges(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	const secret = "md5-question-41c7"
	masked, err := RenderPendingChanges(schema, []contract.PendingChange{{
		Kind: contract.PendingChangeSet, Path: "bgp peer peer1 connection md5 password", Value: secret,
	}})
	require.NoError(t, err)
	require.Contains(t, masked, "bgp peer peer1 connection md5 password")

	for _, tc := range []struct {
		name     string
		conflict Conflict
		want     string
	}{
		{"changes of a colleague", Conflict{
			Type: ConflictStale, Path: "interface dummy target",
			Problem: "interface dummy target was changed by marie since you deleted it",
			Changes: "- interface dummy target mtu 1400\n+ interface dummy target mtu 1500\n",
			Fix:     "commit now force deletes it anyway, discard interface dummy target keeps it",
		}, "commit refused: interface dummy target was changed by marie since you deleted it\n" +
			"    - interface dummy target mtu 1400\n    + interface dummy target mtu 1500\n" +
			"    fix: commit now force deletes it anyway, discard interface dummy target keeps it\n"},
		{"order, with nothing to list and no type", Conflict{
			Problem: "the order of interface dummy was changed since you deleted it",
			Fix:     "discard interface dummy keeps it", Unforceable: true,
		}, "commit refused: the order of interface dummy was changed since you deleted it\n" +
			"    fix: discard interface dummy keeps it\n"},
		{"values with a list", Conflict{
			Type: ConflictLive, Path: "bgp router-id", MyValue: "1.1.1.1", OtherUser: "marie", OtherValue: "2.2.2.2",
			Changes: "+ bgp router-id 2.2.2.2",
		}, "  LIVE bgp router-id: you=1.1.1.1, marie=2.2.2.2\n    + bgp router-id 2.2.2.2\n"},
		{"secret", Conflict{Problem: "marie changed a password", Changes: masked},
			"commit refused: marie changed a password\n    " + strings.TrimRight(masked, "\n") + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := commitConflictsText([]Conflict{tc.conflict})
			assert.Equal(t, "Commit blocked by conflicts:\n"+tc.want, text)
			assert.NotContains(t, text, secret)
		})
	}
}

// TestConflictErrorIsTheQuestion turns the error of a refused commit into the
// terminal's answer.
//
// VALIDATES: an error that carries conflicts, wrapped too, gives the text and the
// status of a refused commit. Another error stays an error.
// PREVENTS: a question shown as an error line that names only paths.
func TestConflictErrorIsTheQuestion(t *testing.T) {
	conflicts := []Conflict{{Problem: "marie has pending changes", Changes: "+ bgp router-id 2.2.2.2"}}
	result, err := conflictErrorRefusal(fmt.Errorf("commit: %w", &contract.ConflictError{Conflicts: conflicts}))
	require.NoError(t, err)
	assert.Equal(t, commitConflictsText(conflicts), result.output)
	assert.Equal(t, "commit blocked: 1 conflict(s)", result.statusMessage)

	other := errors.New("commit lock: busy")
	_, err = conflictErrorRefusal(other)
	assert.ErrorIs(t, err, other)
}

// TestConflictFixNamesSessionCommands gives each kind of conflict its fix.
//
// VALIDATES: force is named for a contested value alone, and never while a change
// of the same commit does not fit. An artifact names its own commands.
// PREVENTS: advice to force what force cannot pass, or to type a command that
// the session does not have.
func TestConflictFixNamesSessionCommands(t *testing.T) {
	ed := &Editor{}
	stale := Conflict{Type: ConflictStale, Path: "bgp router-id"}
	rename := Conflict{Type: ConflictStale, Path: "interface dummy a"}
	member := Conflict{Type: ConflictStale, Path: "x", Fix: "discard x y drops the toggle"}

	alone := ed.refusedStale(nil, []Conflict{stale}).Conflicts
	assert.Equal(t, "commit now force applies your change, or discard bgp router-id drops your changes there", alone[0].Fix)
	assert.False(t, alone[0].Unforceable)

	mixed := ed.refusedStale([]Conflict{rename, member}, []Conflict{stale}).Conflicts
	require.Len(t, mixed, 3)
	assert.Equal(t, "discard interface dummy a drops your changes there", mixed[0].Fix)
	assert.Equal(t, member.Fix, mixed[1].Fix)
	assert.Equal(t, "discard bgp router-id drops your changes there", mixed[2].Fix)
	assert.Equal(t, []bool{true, true, false}, []bool{mixed[0].Unforceable, mixed[1].Unforceable, mixed[2].Unforceable})

	unforceable := stale
	unforceable.Unforceable = true
	assert.NotContains(t, ed.sessionCommands().conflictFix(&unforceable, unforceable.Path, true), commitNowForce)

	artifact := SessionCommands{CommitForce: "ze commit force", DiscardAll: "ze discard", Save: "ze save"}
	ed.SetSessionCommands(artifact)
	mixed = ed.refusedStale([]Conflict{member}, nil).Conflicts
	assert.Equal(t, "ze discard drops every change of the session", mixed[0].Fix)
	assert.Equal(t, "ze discard", artifact.ConflictAnswers(mixed))
	alone = ed.refusedStale(nil, []Conflict{stale}).Conflicts
	assert.Equal(t, "ze commit force applies your change, or ze discard drops every change of the session", alone[0].Fix)
	assert.Equal(t, "ze commit force, or ze discard", artifact.ConflictAnswers(alone))
}

// TestConflictFixEndsTheConflict follows the discard that a refused commit names.
//
// VALIDATES: a LIVE conflict names the change of this session, also where the
// contested path is the colleague's; a rename that no longer fits does not name
// force; after the discard, the commit is not refused.
// PREVENTS: a fix that drops nothing.
func TestConflictFixEndsTheConflict(t *testing.T) {
	for _, staged := range []bool{false, true} {
		t.Run(fmt.Sprintf("live staged=%v", staged), func(t *testing.T) {
			ed, _, configPath := newLoadSessionEditor(t, savedReplaySeed)
			require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "target", []string{"moved"}))
			draftRebuildSet(t, creationReviewOther(t, ed), "target", "mtu", "1500")

			result, _ := commitRound6(t, ed, configPath, staged)
			require.Len(t, result.Conflicts, 1)
			assert.Equal(t, "interface dummy target mtu", result.Conflicts[0].Path)
			assert.Equal(t, "commit now force applies your change and discards theirs, or "+
				"discard interface dummy moved drops your changes there", result.Conflicts[0].Fix)

			require.NoError(t, ed.DiscardSessionPath([]string{"interface", "dummy", "moved"}))
			result, _ = commitRound6(t, ed, configPath, staged)
			assert.Empty(t, result.Conflicts)
		})
		t.Run(fmt.Sprintf("rename staged=%v", staged), func(t *testing.T) {
			ed, _, configPath := newLoadSessionEditor(t, savedReplaySeed)
			require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "target", []string{"moved"}))
			without := strings.Replace(savedReplaySeed, "\tdummy target { description original; mtu 1400; unit gone {} }\n", "", 1)
			require.NotEqual(t, savedReplaySeed, without)
			require.NoError(t, ed.store.WriteFile(configPath, []byte(without), 0o600))

			result, _ := commitRound6(t, ed, configPath, staged)
			require.Len(t, result.Conflicts, 1)
			assert.True(t, result.Conflicts[0].Unforceable)
			assert.Equal(t, "discard interface dummy target drops your changes there", result.Conflicts[0].Fix)

			require.NoError(t, ed.DiscardSessionPath([]string{"interface", "dummy", "target"}))
			result, _ = commitRound6(t, ed, configPath, staged)
			assert.Empty(t, result.Conflicts)
		})
	}
}

// TestCommitCommandsPrintOneText refuses `commit now` and the file mode's
// `commit confirmed` over one contested leaf.
//
// VALIDATES: both print the text of the one printer, with the same status.
// PREVENTS: a commit command with a text of its own, which leaves out the value
// that is committed.
func TestCommitCommandsPrintOneText(t *testing.T) {
	const want = "Commit blocked by conflicts:\n" +
		"  STALE bgp router-id: you=5.6.7.8, committed=9.9.9.9 (was 1.2.3.4)\n" +
		"    fix: commit now force applies your change, or discard bgp router-id drops your changes there\n"
	for name, commit := range map[string]func(m *Model) (commandResult, error){
		"commit now":       func(m *Model) (commandResult, error) { return m.cmdCommitSession(false) },
		"commit confirmed": func(m *Model) (commandResult, error) { return m.cmdCommitConfirmed(60, true) },
	} {
		t.Run(name, func(t *testing.T) {
			ed, _, configPath := newLoadSessionEditor(t, testValidBGPConfigSimplePeer)
			require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8"))
			theirs := strings.Replace(testValidBGPConfigSimplePeer, "1.2.3.4", "9.9.9.9", 1)
			require.NoError(t, ed.store.WriteFile(configPath, []byte(theirs), 0o600))
			m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
			require.NoError(t, err)

			result, err := commit(&m)
			require.NoError(t, err)
			assert.Equal(t, want, result.output)
			assert.Equal(t, "commit blocked: 1 conflict(s)", result.statusMessage)
		})
	}
}
