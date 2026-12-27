package cli

import (
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/zefs"
)

// newAbsentStore answers a store that holds no configuration, and the name of
// the one a test creates in it.
func newAbsentStore(t *testing.T) (storage.Storage, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := storage.Create(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store, filepath.Join(dir, "client-edge.conf")
}

// openCreatingEditor opens configPath for user as a caller that may create it.
func openCreatingEditor(t *testing.T, store storage.Storage, configPath, user string) *Editor {
	t.Helper()
	ed, err := NewIsolatedCreatingEditor(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	ed.SetSession(NewEditSession(user, "web"))
	require.NoError(t, ed.ResumeSession())
	return ed
}

func requireNoConfig(t *testing.T, store storage.Storage, configPath string) {
	t.Helper()
	_, err := storage.ReadActiveConfig(store, configPath)
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, err = store.ReadFile(configPath)
	require.ErrorIs(t, err, fs.ErrNotExist)
	versions, err := store.ListVersions(configPath)
	require.NoError(t, err)
	require.Empty(t, versions, "a configuration that does not exist has no history")
}

// removeConfig takes the configuration away, its active pointer included. Its
// history stays.
func removeConfig(t *testing.T, store storage.Storage, configPath string) {
	t.Helper()
	guard, err := store.AcquireLock(configPath)
	require.NoError(t, err)
	require.NoError(t, guard.RemoveKey(zefs.KeyConfigActive.Key(filepath.Base(configPath))))
	require.NoError(t, guard.Remove(configPath))
	require.NoError(t, guard.Release())
}

func readActive(t *testing.T, store storage.Storage, configPath string) string {
	t.Helper()
	data, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	return string(data)
}

func setHost(t *testing.T, ed *Editor, host string) {
	t.Helper()
	require.NoError(t, ed.SetValue([]string{"system"}, "host", host))
}

// VALIDATES: an editor that may create opens a configuration that does not
// exist, writes nothing to it before the commit, and its first commit creates
// the file, its version and its one history entry.
// PREVENTS: a file, or a history entry for the empty baseline, that no
// operator committed.
func TestEditorOpensAbsentFile(t *testing.T) {
	t.Run("nothing is written before the commit", func(t *testing.T) {
		store, configPath := newAbsentStore(t)
		ed := openCreatingEditor(t, store, configPath, "alice")
		assert.Empty(t, ed.OriginalContent())
		requireNoConfig(t, store, configPath)

		setHost(t, ed, "edge-one")
		_, err := store.ReadFile(ChangePath(configPath, "alice"))
		require.NoError(t, err, "the pending change is stored beside the absent configuration")
		requireNoConfig(t, store, configPath)

		require.NoError(t, ed.SaveDraft())
		_, err = store.ReadFile(DraftPath(configPath))
		require.NoError(t, err, "the draft is stored beside the absent configuration")
		requireNoConfig(t, store, configPath)

		reopened := openCreatingEditor(t, store, configPath, "alice")
		assert.Contains(t, reopened.WorkingContent(), "edge-one", "the pending change survives a reopen")
		requireNoConfig(t, store, configPath)
	})

	t.Run("the first commit creates the file and its version", func(t *testing.T) {
		store, configPath := newAbsentStore(t)
		ed := openCreatingEditor(t, store, configPath, "alice")
		setHost(t, ed, "edge-one")

		result, err := ed.CommitSession()
		require.NoError(t, err)
		assert.Empty(t, result.Conflicts)
		assert.Equal(t, 1, result.Applied)

		active := readActive(t, store, configPath)
		assert.Contains(t, active, "set system host edge-one")
		mirror, err := store.ReadFile(configPath)
		require.NoError(t, err)
		assert.Equal(t, active, string(mirror), "the plain file holds the active version")
		versioned, err := storage.HasActivePointer(store, configPath)
		require.NoError(t, err)
		assert.True(t, versioned, "the first commit records an active version")

		backups, err := ed.ListBackups()
		require.NoError(t, err)
		require.Len(t, backups, 1, "the history starts with the first commit")
		content, err := storage.ReadVersionEntry(store, configPath, backups[0].Path)
		require.NoError(t, err)
		assert.Equal(t, active, string(content))

		setHost(t, ed, "edge-two")
		_, err = ed.CommitSession()
		require.NoError(t, err, "the editor commits again over the file it created")
		assert.Contains(t, readActive(t, store, configPath), "set system host edge-two")
	})

	t.Run("a staged first commit creates the file when it is promoted", func(t *testing.T) {
		store, configPath := newAbsentStore(t)
		ed := openCreatingEditor(t, store, configPath, "alice")
		setHost(t, ed, "edge-one")

		_, content, err := ed.CommitSessionCandidate(time.Now())
		require.NoError(t, err)
		_, err = storage.ReadActiveConfig(store, configPath)
		require.ErrorIs(t, err, fs.ErrNotExist, "staging does not create the configuration")

		require.NoError(t, storage.PromoteCandidate(store, configPath))
		require.NoError(t, ed.MarkCommittedContent(content))
		assert.Contains(t, readActive(t, store, configPath), "set system host edge-one")
		backups, err := ed.ListBackups()
		require.NoError(t, err)
		assert.Len(t, backups, 1)

		setHost(t, ed, "edge-two")
		_, err = ed.CommitSession()
		require.NoError(t, err, "the promoted commit is this editor's own, not another operator's")
	})

	t.Run("a commit with nothing pending creates nothing", func(t *testing.T) {
		for _, path := range commitPaths {
			t.Run(path.name, func(t *testing.T) {
				store, configPath := newAbsentStore(t)
				ed := openCreatingEditor(t, store, configPath, "alice")
				result, err := path.commit(ed)
				require.NoError(t, err)
				assert.Zero(t, result.Applied)
				requireNoConfig(t, store, configPath)
			})
		}
	})

	t.Run("changes that leave nothing create nothing", func(t *testing.T) {
		for _, path := range commitPaths {
			t.Run(path.name, func(t *testing.T) {
				store, configPath := newAbsentStore(t)
				ed := openCreatingEditor(t, store, configPath, "alice")
				setHost(t, ed, "edge-one")
				require.NoError(t, ed.DeleteValue([]string{"system"}, "host"))
				_, err := path.commit(ed)
				require.ErrorContains(t, err, "was not created")
				requireNoConfig(t, store, configPath)
			})
		}
	})

	t.Run("discard all returns to the empty baseline", func(t *testing.T) {
		store, configPath := newAbsentStore(t)
		ed := openCreatingEditor(t, store, configPath, "alice")
		setHost(t, ed, "edge-one")
		require.NoError(t, ed.SaveDraft())
		require.NoError(t, ed.DiscardSessionPath(nil))
		assert.Empty(t, ed.OriginalContent())
		assert.NotContains(t, ed.WorkingContent(), "edge-one")
		assert.Empty(t, ed.PendingChanges(ed.SessionID()))
		requireNoConfig(t, store, configPath)

		setHost(t, ed, "edge-two")
		_, err := ed.CommitSession()
		require.NoError(t, err)
		assert.Contains(t, readActive(t, store, configPath), "set system host edge-two")
	})

	t.Run("the review and the history of an absent file", func(t *testing.T) {
		store, configPath := newAbsentStore(t)
		ed := openCreatingEditor(t, store, configPath, "alice")
		backups, err := ed.ListBackups()
		require.NoError(t, err)
		assert.Empty(t, backups)
		setHost(t, ed, "edge-one")
		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Contains(t, review, "edge-one")
	})
}

// VALIDATES: a commit prepared while the configuration did not exist is
// refused once another operator created it, forced or not. The candidate is
// kept as it was, it can be reviewed against the new file, and the commit
// after that review keeps the values of both operators.
// PREVENTS: a first commit that replaces, or joins, a configuration its
// operator never saw.
func TestEditorRefusesConfigCreatedMeanwhile(t *testing.T) {
	writers := []struct {
		name   string
		create func(t *testing.T, store storage.Storage, configPath string)
	}{
		{"another editor", func(t *testing.T, store storage.Storage, configPath string) {
			other := openCreatingEditor(t, store, configPath, "bob")
			require.NoError(t, other.SetValue([]string{"interface", "dummy", "theirs"}, "description", "bob-value"))
			_, err := other.CommitSession()
			require.NoError(t, err)
		}},
		{"a writer that is no editor", func(t *testing.T, store storage.Storage, configPath string) {
			_, err := storage.RestoreConfig(store, configPath, []byte("set interface dummy theirs description bob-value\n"))
			require.NoError(t, err)
		}},
	}
	commits := slices.Clip(commitPaths)
	commits = append(commits, struct {
		name   string
		commit func(ed *Editor) (*CommitResult, error)
	}{"CommitSessionForce", func(ed *Editor) (*CommitResult, error) { return ed.CommitSessionForce() }})

	for _, writer := range writers {
		for _, path := range commits {
			t.Run(writer.name+"/"+path.name, func(t *testing.T) {
				store, configPath := newAbsentStore(t)
				ed := openCreatingEditor(t, store, configPath, "alice")
				setHost(t, ed, "edge-one")
				pending, err := store.ReadFile(ChangePath(configPath, "alice"))
				require.NoError(t, err)

				writer.create(t, store, configPath)
				created := readActive(t, store, configPath)

				_, err = path.commit(ed)
				require.ErrorIs(t, err, ErrConfigCreated)
				assert.Equal(t, created, readActive(t, store, configPath), "the new file is untouched")
				kept, err := store.ReadFile(ChangePath(configPath, "alice"))
				require.NoError(t, err)
				assert.Equal(t, string(pending), string(kept), "the candidate is kept as it was")
				_, err = path.commit(ed)
				require.ErrorIs(t, err, ErrConfigCreated, "a second attempt with no review is refused too")

				review, err := ed.PendingReview(nil)
				require.NoError(t, err)
				assert.Contains(t, review, "edge-one")
				assert.NotContains(t, review, "bob-value", "the review compares with the new file")

				require.NoError(t, ed.RefreshCommittedView())
				assert.Contains(t, ed.WorkingContent(), "edge-one")
				assert.Contains(t, ed.WorkingContent(), "bob-value")
				_, err = ed.CommitSession()
				require.NoError(t, err)
				active := readActive(t, store, configPath)
				assert.Contains(t, active, "edge-one")
				assert.Contains(t, active, "bob-value")
			})
		}
	}
}

// createOnLastLock creates the configuration once the commit has saved its
// draft, just before it takes the lock it writes under.
type createOnLastLock struct {
	storage.Storage
	configPath string
	created    bool
}

func (s *createOnLastLock) AcquireLock(path string) (storage.WriteGuard, error) {
	if !s.created {
		if _, err := s.Storage.ReadFile(DraftPath(s.configPath)); err == nil {
			s.created = true
			if _, err := storage.RestoreConfig(s.Storage, s.configPath, []byte("set system host theirs\n")); err != nil {
				return nil, err
			}
		}
	}
	return s.Storage.AcquireLock(path)
}

// VALIDATES: the check that the configuration is still absent is made under
// the lock the commit writes with.
// PREVENTS: a file created between the first check and the write being
// replaced by the commit.
func TestEditorChecksAbsenceUnderTheCommitLock(t *testing.T) {
	for _, path := range commitPaths {
		t.Run(path.name, func(t *testing.T) {
			base, configPath := newAbsentStore(t)
			store := &createOnLastLock{Storage: base, configPath: configPath}
			ed := openCreatingEditor(t, store, configPath, "alice")
			setHost(t, ed, "edge-one")

			_, err := path.commit(ed)
			require.True(t, store.created, "the file was created after the first check")
			require.ErrorIs(t, err, ErrConfigCreated)
			assert.Equal(t, "set system host theirs\n", readActive(t, base, configPath))
			require.NoError(t, ed.RefreshCommittedView())
			assert.Contains(t, ed.WorkingContent(), "edge-one", "the saved candidate is kept")
		})
	}
}

// VALIDATES: a configuration removed while an editor that may create was open
// on it refuses the commit and keeps the candidate. After the operator takes
// the empty baseline, the commit creates it again with the candidate alone.
// PREVENTS: a commit that silently brings a removed configuration back.
func TestEditorRefusesConfigRemovedMeanwhile(t *testing.T) {
	for _, path := range commitPaths {
		t.Run(path.name, func(t *testing.T) {
			store, configPath := newAbsentStore(t)
			_, err := storage.RestoreConfig(store, configPath, []byte("set system host removed-host\n"))
			require.NoError(t, err)
			ed := openCreatingEditor(t, store, configPath, "alice")
			require.NoError(t, ed.SetValue([]string{"interface", "dummy", "mine"}, "description", "alice-value"))
			removeConfig(t, store, configPath)

			_, err = path.commit(ed)
			require.ErrorIs(t, err, ErrConfigRemoved)
			_, err = storage.ReadActiveConfig(store, configPath)
			require.ErrorIs(t, err, fs.ErrNotExist, "the refused commit creates nothing")
			_, err = store.ReadFile(ChangePath(configPath, "alice"))
			require.NoError(t, err, "the candidate is kept")

			require.NoError(t, ed.RefreshCommittedView())
			_, err = ed.CommitSession()
			require.NoError(t, err)
			active := readActive(t, store, configPath)
			assert.Contains(t, active, "alice-value")
			assert.NotContains(t, active, "removed-host")
		})
	}
}

// VALIDATES: a caller that did not ask to create gets the read error it always
// got, at opening and when the file goes away under an open editor.
// PREVENTS: every other editor silently opening an empty configuration for a
// name typed wrong.
func TestEditorThatDidNotAskStillFailsOnAbsentFile(t *testing.T) {
	store, configPath := newAbsentStore(t)
	_, err := NewEditorWithStorage(store, configPath)
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, err = NewIsolatedEditorWithStorage(store, configPath)
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, err = NewOfflineSessionEditor(store, configPath, "alice")
	require.ErrorIs(t, err, fs.ErrNotExist)
	requireNoConfig(t, store, configPath)

	_, err = storage.RestoreConfig(store, configPath, []byte("set system host edge-one\n"))
	require.NoError(t, err)
	ed, err := NewIsolatedEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	ed.SetSession(NewEditSession("alice", "web"))
	setHost(t, ed, "edge-two")
	removeConfig(t, store, configPath)
	_, err = ed.CommitSession()
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.NotErrorIs(t, err, ErrConfigRemoved)
}

// VALIDATES: an active pointer whose version is missing refuses to open, for
// an editor that may create too.
// PREVENTS: a damaged configuration opening as an empty one, and the first
// commit then replacing it.
func TestCreatingEditorRefusesUnresolvedActiveVersion(t *testing.T) {
	store, configPath := newAbsentStore(t)
	pointer := zefs.KeyConfigActive.Key(filepath.Base(configPath))
	require.NoError(t, store.WriteKey(pointer, []byte("20000101-000000.000\n")))
	_, err := NewIsolatedCreatingEditor(store, configPath)
	require.ErrorIs(t, err, storage.ErrActiveUnresolved)
}

// VALIDATES: an editor that may create refuses the API delta commits and the
// direct rollback, which take no session and do not check the baseline.
// PREVENTS: one of them writing over a file created or removed meanwhile.
func TestCreatingEditorRefusesDeltaAndDirectRollback(t *testing.T) {
	store, configPath := newAbsentStore(t)
	_, err := storage.RestoreConfig(store, configPath, []byte("set system host edge-one\n"))
	require.NoError(t, err)
	before := readActive(t, store, configPath)
	ed, err := NewIsolatedCreatingEditor(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })

	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.NotEmpty(t, backups)
	require.ErrorIs(t, ed.Rollback(backups[0].Path), errCreationNeedsSession)

	ed.EnableDeltaTracking()
	setHost(t, ed, "edge-two")
	_, err = ed.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
	require.ErrorIs(t, err, errCreationNeedsSession)
	_, _, _, err = ed.StageDeltaCandidate(time.Now(), sourceaccess.LocalCommitOrigin(), nil)
	require.ErrorIs(t, err, errCreationNeedsSession)
	assert.Equal(t, before, readActive(t, store, configPath))
}

// VALIDATES: an editor that may create refuses the writes that take no
// session, which do not check the baseline.
// PREVENTS: Save or StageCandidate creating a file over another operator's.
func TestCreatingEditorNeedsASessionToWrite(t *testing.T) {
	store, configPath := newAbsentStore(t)
	ed, err := NewIsolatedCreatingEditor(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	_, err = ed.Save()
	require.ErrorIs(t, err, errCreationNeedsSession)
	_, _, _, err = ed.StageCandidate(time.Now())
	require.ErrorIs(t, err, errCreationNeedsSession)
	requireNoConfig(t, store, configPath)
}

// VALIDATES: a secret set over an absent configuration is masked in the
// review, and a refused commit does not name it.
// PREVENTS: the empty baseline printing a secret that a stored one masks.
func TestEditorOverAbsentFileMasksSecrets(t *testing.T) {
	const secret = "FirstCommitStrong!2026"
	store, configPath := newAbsentStore(t)
	ed := openCreatingEditor(t, store, configPath, "alice")
	require.NoError(t, ed.SetValue([]string{"system", "authentication", "user", "lab"}, "plaintext-password", secret))
	diff := ed.Diff()
	assert.NotEmpty(t, diff)
	assert.NotContains(t, diff, secret)

	_, err := storage.RestoreConfig(store, configPath, []byte("set system host theirs\n"))
	require.NoError(t, err)
	_, err = ed.CommitSession()
	require.ErrorIs(t, err, ErrConfigCreated)
	assert.NotContains(t, err.Error(), secret)
}
