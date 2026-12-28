// Design: docs/architecture/config/change-file-structural-ops.md -- a commit asks about an unfinished one before it validates
// Related: editor_commit_candidate.go -- CommitCandidate
// Related: editor_commit_note_test.go -- resumeAt, noteReleaseStore
// Related: editor_commit_note_states_test.go -- noteStopBeforeAnswer

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bfd/yang" // Register the BFD YANG: a session names a profile.
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

const unfinishedCheckSeed = validBGPConfig + `
bfd {
	profile fast { detect-multiplier 3; }
	single-hop-session 192.0.2.9 { profile fast; }
}
`

const unfinishedCheckQuestion = "an earlier commit of yours did not finish, so nothing was committed"

// unfinishedCheckCase is a commit whose operation and setting need each other.
type unfinishedCheckCase struct {
	name     string
	edit     func(t *testing.T, ed *Editor)
	listed   string // What the question lists.
	applied  func(tree *config.Tree) bool
	dangling bool // Without the copy the setting names an entry that is not there.
}

func unfinishedCheckCases() []unfinishedCheckCase {
	return []unfinishedCheckCase{{
		name: "copied BFD profile and a session on it",
		edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.CopyListEntry([]string{"bfd"}, "profile", "fast", []string{"faster"}))
			require.NoError(t, ed.SetValue([]string{"bfd", "single-hop-session", "192.0.2.9"}, "profile", "faster"))
		},
		listed: "+ copy bfd profile fast to bfd profile faster",
		applied: func(tree *config.Tree) bool {
			return tree.GetContainer("bfd").GetList("profile")["faster"] != nil
		},
		dangling: true,
	}, {
		name: "copied peer and its address",
		edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.CopyListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"}))
			require.NoError(t, ed.SetValue([]string{"bgp", "peer", "peer2", "connection", "remote"}, "ip", "1.1.1.2"))
		},
		listed: "+ copy bgp peer peer1 to bgp peer peer2",
		applied: func(tree *config.Tree) bool {
			peer := tree.GetContainer("bgp").GetList("peer")["peer2"]
			return peer != nil && peer.GetContainer("session") != nil
		},
	}}
}

// unfinishedCheckModel stops the daemon before it answers the commit of what
// edit changes, and answers a later login of the account.
func unfinishedCheckModel(t *testing.T, edit func(t *testing.T, ed *Editor)) (Model, *Editor) {
	t.Helper()
	configPath := writeTestConfig(t, unfinishedCheckSeed)
	store := newTestTreeStore(t, configPath)
	createConfig(t, store, configPath, unfinishedCheckSeed)
	stopped := resumeAt(t, store, configPath, 1)
	edit(t, stopped)
	noteStopBeforeAnswer(t, stopped)

	ed := resumeAt(t, store, configPath, 2)
	require.NoError(t, ed.ResumeSession())
	ed.SetReloadNotifier(func() error { return storage.PromoteCandidate(store, configPath) })
	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	return model, ed
}

// TestCommitAsksBeforeItValidates types the commit commands after a commit whose
// end nobody knows. The view leaves the copy of that commit out, so what the
// view shows does not validate.
//
// VALIDATES: `commit now`, `commit verify` and `commit confirmed` ask what became
// of the earlier commit, list its copy, and publish nothing. `commit now force`
// validates the text with the copy and publishes it.
// PREVENTS: a forced commit, which Ze itself advises, refused over a reference
// that it would have satisfied, and an operator who is shown warnings alone and
// forces without being told that the changes may already be applied.
func TestCommitAsksBeforeItValidates(t *testing.T) {
	for _, test := range unfinishedCheckCases() {
		t.Run(test.name, func(t *testing.T) {
			model, ed := unfinishedCheckModel(t, test.edit)
			require.False(t, test.applied(ed.tree), "the view leaves the copy out")
			shown := model.validator.ValidateTransition(ed.OriginalContent(), ed.WorkingContent())
			require.NotZero(t, len(shown.Errors)+len(shown.Warnings), "the view has to be one that validation refuses")
			if test.dangling {
				require.NotEmpty(t, shown.Errors)
			}

			for _, line := range []string{"commit now", "commit verify", "commit confirmed 60"} {
				result, err := model.dispatchCommand(line)
				require.ErrorContains(t, err, unfinishedCheckQuestion, "%s: %s", line, result.statusMessage)
				assert.ErrorContains(t, err, test.listed, line)
				assert.ErrorContains(t, err, "fix: commit now force, or discard all", line)
			}
			require.False(t, test.applied(committedLoadTree(t, ed, ed.originalPath)))

			result, err := model.dispatchCommand("commit now force")
			require.NoError(t, err)
			require.Contains(t, result.statusMessage, "Session committed: ", result.output)
			assert.True(t, test.applied(committedLoadTree(t, ed, ed.originalPath)))
			noteRequireClean(t, ed)
		})
	}
}

// TestCommitCandidateLeavesOtherUnfinishedCommitOut forces the commit of thomas
// while a commit of bob did not finish either.
//
// VALIDATES: the text that the forced commit is judged by has the copy of thomas
// and not that of bob, which the commit does not publish.
// PREVENTS: a commit judged by operations that are not part of it.
func TestCommitCandidateLeavesOtherUnfinishedCommitOut(t *testing.T) {
	seed := strings.Replace(unfinishedCheckSeed, "bfd {\n", "bfd {\n\tprofile slow { detect-multiplier 5; }\n", 1)
	configPath := writeTestConfig(t, seed)
	store := newTestTreeStore(t, configPath)
	createConfig(t, store, configPath, seed)
	bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart.Add(time.Hour))
	require.NoError(t, bob.CopyListEntry([]string{"bfd"}, "profile", "fast", []string{"ofbob"}))
	noteStopBeforeAnswer(t, bob)
	ed := resumeAt(t, store, configPath, 2)
	require.NoError(t, ed.CopyListEntry([]string{"bfd"}, "profile", "slow", []string{"ofthomas"}))
	noteStopBeforeAnswer(t, ed)

	text, err := ed.CommitCandidate(true)
	require.NoError(t, err)
	assert.Contains(t, text, "ofthomas")
	assert.NotContains(t, text, "ofbob")
}

// TestDirectCommitReportsFailedRelease fails the release of the lock after a
// commit with no daemon wrote the configuration.
//
// VALIDATES: the commit judges what is stored. Here the text is stored, so it
// answers a success with the failure as a warning. The status keeps one row, and
// the viewport has the whole warning.
// PREVENTS: a commit that answers a plain success although the store could not
// write everything, and a warning that breaks the status row.
func TestDirectCommitReportsFailedRelease(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	// The guard whose release fails is the one that wrote the configuration.
	store := &noteReleaseStore{Storage: newTestTreeStore(t, configPath), candidate: configPath}
	ed := resumeAt(t, store, configPath, 1)
	require.NoError(t, noteSetRouter(ed, noteFirstRouter))
	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	result, err := model.dispatchCommand("commit now")
	require.NoError(t, err)
	require.Equal(t, 1, store.refused)
	require.Contains(t, result.statusMessage, "Session committed: 1 change(s) applied", result.output)
	assert.Contains(t, result.statusMessage, "the commit is stored as the configuration, but an error followed")
	assert.False(t, strings.Contains(result.statusMessage, "\n"), result.statusMessage)
	assert.Contains(t, result.output, errNoteRelease.Error())
	assert.Contains(t, result.output, "\nfix: run show doctor")
	assert.False(t, result.refreshConfig, "the configuration would take the place of the warning")
	noteRequireClean(t, ed)
}

// TestSessionCommandsInMessages reads the messages that name one command, in the
// configuration editor and in a session that other commands edit.
//
// VALIDATES: a change that does not fit names the discard of its path, and the
// discard of the session where no command takes a path. A failed cleanup names
// the save of that session.
// PREVENTS: advice to type a command that does not exist there.
func TestSessionCommandsInMessages(t *testing.T) {
	configPath := writeTestConfig(t, unfinishedCheckSeed)
	ed := resumeAt(t, newTestTreeStore(t, configPath), configPath, 1)
	unfit := &unfitOperation{cause: errNoteRelease, op: config.StructuralOp{
		Type: config.StructuralOpRename, ParentPath: config.EditTokens{"bfd"}, ListName: "profile", OldKey: "fast", NewKey: "slow",
	}}
	fixes := func() (unfitFix, cleanupFix string) {
		_, unfitFix, _ = strings.Cut(ed.unfitAfter(noteNeither, unfit).Error(), "\nfix: ")
		_, cleanupFix, _ = strings.Cut(ed.sessionCleanupWarning(errNoteRelease).Error(), "\nfix: ")
		return unfitFix, cleanupFix
	}
	unfitFix, cleanupFix := fixes()
	assert.Equal(t, "discard bfd profile fast", unfitFix)
	assert.Equal(t, "save", cleanupFix)

	ed.SetSessionCommands(SessionCommands{CommitForce: "their commit", DiscardAll: "their discard", Save: "their save"})
	unfitFix, cleanupFix = fixes()
	assert.Equal(t, "their discard", unfitFix)
	assert.Equal(t, "their save", cleanupFix)
}
