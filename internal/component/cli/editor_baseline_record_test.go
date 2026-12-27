package cli

import (
	"io/fs"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// sessionCommits names the four session commits: plain and forced, direct and
// staged. The baseline refuses all of them.
var sessionCommits = []struct {
	name   string
	commit func(ed *Editor) (*CommitResult, error)
}{
	{"plain", func(ed *Editor) (*CommitResult, error) { return ed.CommitSession() }},
	{"force", func(ed *Editor) (*CommitResult, error) { return ed.CommitSessionForce() }},
	{"staged", func(ed *Editor) (*CommitResult, error) {
		result, _, err := ed.CommitSessionCandidate(time.Now())
		return result, err
	}},
	{"staged force", func(ed *Editor) (*CommitResult, error) {
		result, _, err := ed.CommitSessionCandidateForce(time.Now())
		return result, err
	}},
}

// reopenCreatingEditor opens configPath as alice's editor does after an
// eviction or a restart: a new session, later than every earlier one.
func reopenCreatingEditor(t *testing.T, store storage.Storage, configPath string, after time.Duration) *Editor {
	t.Helper()
	ed, err := NewIsolatedCreatingEditor(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	ed.SetSession(NewEditSessionAt("alice", "web", time.Now().Add(after)))
	require.NoError(t, ed.ResumeSession())
	return ed
}

func createConfig(t *testing.T, store storage.Storage, configPath, content string) {
	t.Helper()
	_, err := storage.RestoreConfig(store, configPath, []byte(content))
	require.NoError(t, err)
}

func setDescription(t *testing.T, ed *Editor, value string) {
	t.Helper()
	require.NoError(t, ed.SetValue([]string{"interface", "dummy", "mine"}, "description", value))
}

// VALIDATES: changes made over no configuration, saved or not, are refused
// after the editor was reopened, once another operator created the file. The
// commit is the first call after the reopen. Accepting the file is kept over
// the next reopen too.
// PREVENTS: AC-12 failing after an eviction or a restart, when the reopened
// changes joined the other operator's file with no refusal.
func TestReopenedEditorRefusesConfigCreatedMeanwhile(t *testing.T) {
	for _, saved := range []bool{false, true} {
		for _, path := range sessionCommits {
			t.Run(map[bool]string{false: "unsaved", true: "saved"}[saved]+"/"+path.name, func(t *testing.T) {
				store, configPath := newAbsentStore(t)
				first := openCreatingEditor(t, store, configPath, "alice")
				setHost(t, first, "edge-one")
				if saved {
					require.NoError(t, first.SaveDraft())
				}
				createConfig(t, store, configPath, "set interface dummy theirs description bob-value\n")
				created := readActive(t, store, configPath)

				ed := reopenCreatingEditor(t, store, configPath, time.Minute)
				_, err := path.commit(ed)
				require.ErrorIs(t, err, ErrConfigCreated)
				assert.Equal(t, created, readActive(t, store, configPath))
				assert.Contains(t, ed.WorkingContent(), "edge-one", "the candidate is kept")

				ed = reopenCreatingEditor(t, store, configPath, 2*time.Minute)
				_, err = path.commit(ed)
				require.ErrorIs(t, err, ErrConfigCreated, "a second reopen does not accept the file")

				require.NoError(t, ed.RefreshCommittedView())
				ed = reopenCreatingEditor(t, store, configPath, 3*time.Minute)
				_, err = ed.CommitSession()
				require.NoError(t, err, "the accepted file stays accepted")
				active := readActive(t, store, configPath)
				assert.Contains(t, active, "edge-one")
				assert.Contains(t, active, "bob-value")
			})
		}
	}
}

// VALIDATES: changes made over a configuration, saved or not, are refused
// after the editor was reopened, once the file was removed, forced or not.
// Accepting the absence is kept over the next reopen too.
// PREVENTS: a commit that creates a file holding a fragment of the removed one.
func TestReopenedEditorRefusesConfigRemovedMeanwhile(t *testing.T) {
	for _, saved := range []bool{false, true} {
		for _, path := range sessionCommits {
			t.Run(map[bool]string{false: "unsaved", true: "saved"}[saved]+"/"+path.name, func(t *testing.T) {
				store, configPath := newAbsentStore(t)
				createConfig(t, store, configPath, "set system host removed-host\n")
				first := openCreatingEditor(t, store, configPath, "alice")
				setDescription(t, first, "alice-value")
				if saved {
					require.NoError(t, first.SaveDraft())
				}
				removeConfig(t, store, configPath)

				ed := reopenCreatingEditor(t, store, configPath, time.Minute)
				_, err := path.commit(ed)
				require.ErrorIs(t, err, ErrConfigRemoved)
				_, err = storage.ReadActiveConfig(store, configPath)
				require.ErrorIs(t, err, fs.ErrNotExist, "the refused commit creates nothing")

				require.NoError(t, ed.RefreshCommittedView())
				ed = reopenCreatingEditor(t, store, configPath, 2*time.Minute)
				_, err = ed.CommitSession()
				require.NoError(t, err, "the accepted absence stays accepted")
				active := readActive(t, store, configPath)
				assert.Contains(t, active, "alice-value")
				assert.NotContains(t, active, "removed-host")
			})
		}
	}
}

// VALIDATES: a reopened editor commits when nothing changed meanwhile, over an
// absent file and over an existing one, and its commit leaves no record.
// PREVENTS: a baseline that refuses the operator's own reopened changes, and a
// new-config line that outlives the commit.
func TestReopenedEditorCommitsOverUnchangedBaseline(t *testing.T) {
	for _, exists := range []bool{false, true} {
		for _, saved := range []bool{false, true} {
			t.Run(map[bool]string{false: "absent", true: "present"}[exists]+"/"+map[bool]string{false: "unsaved", true: "saved"}[saved], func(t *testing.T) {
				store, configPath := newAbsentStore(t)
				if exists {
					createConfig(t, store, configPath, "set system host kept-host\n")
				}
				first := openCreatingEditor(t, store, configPath, "alice")
				setDescription(t, first, "alice-value")
				if saved {
					require.NoError(t, first.SaveDraft())
				}

				ed := reopenCreatingEditor(t, store, configPath, time.Minute)
				assert.Len(t, ed.PendingChanges(ed.SessionID()), 1, "the record is no pending change")
				result, err := ed.CommitSession()
				require.NoError(t, err)
				assert.Equal(t, 1, result.Applied)
				assert.Contains(t, readActive(t, store, configPath), "alice-value")
				_, err = store.ReadFile(ChangePath(configPath, "alice"))
				require.ErrorIs(t, err, fs.ErrNotExist)
			})
		}
	}
}

// VALIDATES: the new-config line is written only by an editor that may create
// over no configuration, stays when a save moves the changes to the draft, and
// goes with a discard of everything.
// PREVENTS: the change file of every other editor changing.
func TestNewConfigLineFollowsTheBaseline(t *testing.T) {
	store, configPath := newAbsentStore(t)
	ed := openCreatingEditor(t, store, configPath, "alice")
	setHost(t, ed, "edge-one")
	require.NoError(t, ed.SaveDraft())
	data, err := store.ReadFile(ChangePath(configPath, "alice"))
	require.NoError(t, err)
	assert.Contains(t, string(data), config.ChangeFileNewConfigToken)
	require.NoError(t, ed.DiscardSessionPath(nil))
	_, err = store.ReadFile(ChangePath(configPath, "alice"))
	require.ErrorIs(t, err, fs.ErrNotExist)

	createConfig(t, store, configPath, "set system host kept-host\n")
	asked := openCreatingEditor(t, store, configPath, "alice")
	setDescription(t, asked, "alice-value")
	other, err := NewIsolatedEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Close() })
	other.SetSession(NewEditSession("bob", "web"))
	setDescription(t, other, "bob-value")
	for _, user := range []string{"alice", "bob"} {
		data, err := store.ReadFile(ChangePath(configPath, user))
		require.NoError(t, err)
		assert.NotContains(t, string(data), config.ChangeFileNewConfigToken, user)
	}
}

// VALIDATES: a session with nothing pending is not refused when the file was
// created: its commit applies nothing, and its next change is made over the
// new file.
// PREVENTS: a refusal that says changes are kept when there are none.
func TestCommitWithNothingPendingTakesTheFileAsItIs(t *testing.T) {
	for _, path := range sessionCommits {
		t.Run(path.name, func(t *testing.T) {
			store, configPath := newAbsentStore(t)
			ed := openCreatingEditor(t, store, configPath, "alice")
			createConfig(t, store, configPath, "set system host theirs\n")
			created := readActive(t, store, configPath)

			result, err := path.commit(ed)
			require.NoError(t, err)
			assert.Zero(t, result.Applied)
			assert.Equal(t, created, readActive(t, store, configPath))
			assert.Equal(t, created, ed.OriginalContent())

			setDescription(t, ed, "alice-value")
			_, err = ed.CommitSession()
			require.NoError(t, err)
			active := readActive(t, store, configPath)
			assert.Contains(t, active, "alice-value")
			assert.Contains(t, active, "theirs")
		})
	}
}

// VALIDATES: a path discard, and the notice of another operator's forced
// commit, rebuild the view and do not accept a file created meanwhile.
// PREVENTS: a rebuild the operator did not ask for deciding what the next
// commit is made over.
func TestRebuildsThatAcceptNothing(t *testing.T) {
	t.Run("path discard", func(t *testing.T) {
		store, configPath := newAbsentStore(t)
		ed := openCreatingEditor(t, store, configPath, "alice")
		setHost(t, ed, "edge-one")
		setDescription(t, ed, "alice-value")
		createConfig(t, store, configPath, "set interface dummy theirs description bob-value\n")

		require.NoError(t, ed.DiscardSessionPath([]string{"interface", "dummy", "mine"}))
		assert.NotContains(t, ed.WorkingContent(), "alice-value")
		_, err := ed.CommitSession()
		require.ErrorIs(t, err, ErrConfigCreated)
	})

	t.Run("discard notice", func(t *testing.T) {
		store, configPath := newAbsentStore(t)
		ed := openCreatingEditor(t, store, configPath, "alice")
		setHost(t, ed, "edge-one")
		setDescription(t, ed, "alice-value")
		other := openCreatingEditor(t, store, configPath, "bob")
		setHost(t, other, "theirs")
		_, err := other.CommitSessionForce()
		require.NoError(t, err)

		require.NotEmpty(t, ed.TakeDiscardNotice())
		assert.Contains(t, ed.WorkingContent(), "alice-value")
		_, err = ed.CommitSession()
		require.ErrorIs(t, err, ErrConfigCreated)
	})
}

// VALIDATES: after the operator accepted a file created meanwhile, a leaf that
// both operators set is a STALE conflict.
// PREVENTS: accepting the file standing in for the conflict check, so the other
// operator's value is replaced with no word.
func TestAcceptedFileStillConflictsOnTheSameLeaf(t *testing.T) {
	store, configPath := newAbsentStore(t)
	ed := openCreatingEditor(t, store, configPath, "alice")
	setHost(t, ed, "edge-one")
	createConfig(t, store, configPath, "set system host theirs\n")
	require.NoError(t, ed.RefreshCommittedView())

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Len(t, result.Conflicts, 1)
	assert.Equal(t, ConflictStale, result.Conflicts[0].Type)
	assert.Equal(t, "system host", result.Conflicts[0].Path)
	assert.Equal(t, "set system host theirs\n", readActive(t, store, configPath))
}

// VALIDATES: a created, renamed and copied list entry commits over an absent
// file, also after a reopen, and the record of the baseline is not one of the
// changes.
// PREVENTS: the structural replay reading the new-config line as an operation,
// or needing a committed file.
// MUTATION: read storage.ReadActiveConfigWithGuard in place of readCommitted in
// structuralPreSaveConflicts, and the rename fails the commit on the read.
func TestStructuralEditsOverAbsentFile(t *testing.T) {
	for _, reopen := range []bool{false, true} {
		t.Run(map[bool]string{false: "same editor", true: "reopened"}[reopen], func(t *testing.T) {
			store, configPath := newAbsentStore(t)
			ed := openCreatingEditor(t, store, configPath, "alice")
			parent := []string{"interface"}
			require.NoError(t, ed.CreateEntry([]string{"interface", "dummy", "first"}))
			require.NoError(t, ed.SetValue([]string{"interface", "dummy", "first"}, "description", "alice-value"))
			require.NoError(t, ed.RenameListEntry(parent, "dummy", "first", []string{"second"}))
			require.NoError(t, ed.CopyListEntry(parent, "dummy", "second", []string{"third"}))
			if reopen {
				ed = reopenCreatingEditor(t, store, configPath, time.Minute)
			}
			requireNoConfig(t, store, configPath)

			result, err := ed.CommitSession()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			active := readActive(t, store, configPath)
			assert.Contains(t, active, "interface dummy second description alice-value")
			assert.Contains(t, active, "interface dummy third description alice-value")
			assert.NotContains(t, active, "dummy first")
			assert.NotContains(t, active, config.ChangeFileNewConfigToken)
		})
	}
}
