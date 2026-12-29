// Design: docs/architecture/config/change-file-structural-ops.md -- the committed configuration can be replaced under saved changes.
// Related: editor_draft_rebuild_test.go -- what a save computes the draft from.
// Related: editor_take_out_test.go -- TestCommitRebuildsDraftOfOthers, a commit from an API session.

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// committedReplacedWay is one way to put another configuration in place of the
// committed one, beside an open session.
type committedReplacedWay struct {
	name      string
	versioned bool // The store holds an active version, as that of a daemon does.
	replace   func(t *testing.T, store storage.Storage, configPath, content string)
}

func committedReplacedWays() []committedReplacedWay {
	return []committedReplacedWay{
		{"rollback of a stored configuration", true, func(t *testing.T, store storage.Storage, configPath, _ string) {
			t.Helper()
			versions, err := store.ListVersions(configPath)
			require.NoError(t, err)
			_, _, err = storage.RollbackConfig(store, configPath, len(versions))
			require.NoError(t, err)
		}},
		{"rollback of a file", false, func(t *testing.T, store storage.Storage, configPath, _ string) {
			t.Helper()
			plain, err := NewEditorWithStorage(store, configPath)
			require.NoError(t, err)
			t.Cleanup(func() { plain.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
			backups, err := plain.ListBackups()
			require.NoError(t, err)
			require.NotEmpty(t, backups)
			require.NoError(t, plain.Rollback(backups[len(backups)-1].Path))
		}},
		{"restore", true, func(t *testing.T, store storage.Storage, configPath, content string) {
			t.Helper()
			_, err := storage.RestoreConfig(store, configPath, []byte(content))
			require.NoError(t, err)
		}},
		{"revert of a confirmed commit", true, func(t *testing.T, store storage.Storage, configPath, content string) {
			t.Helper()
			reload := func() error { return storage.PromoteCandidate(store, configPath) }
			unwind := func(refusal, _ error) error { return refusal }
			require.NoError(t, confirm.StagedReloadRevert(store, configPath, reload, unwind)([]byte(content)))
		}},
	}
}

// committedReplacedOpen opens a session of thomas over the seed. content is the
// oldest version in the history, which a rollback goes back to.
func committedReplacedOpen(t *testing.T, way *committedReplacedWay, content string) *Editor {
	t.Helper()
	configPath := writeTestConfig(t, savedReplaySeed)
	store := newTestTreeStore(t, configPath)
	require.NoError(t, store.WriteVersion(configPath, []byte(content), time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)))
	if way.versioned {
		createConfig(t, store, configPath, savedReplaySeed)
	}
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
	ed.SetSession(NewEditSession("thomas", "ssh"))
	return ed
}

// committedReplacedPending answers the stored draft and change file of ed.
func committedReplacedPending(t *testing.T, ed *Editor) [2]string {
	t.Helper()
	pending := [2]string{
		noteStored(t, ed.store, DraftPath(ed.originalPath)),
		noteStored(t, ed.store, ChangePath(ed.originalPath, ed.session.User)),
	}
	require.NotEmpty(t, pending[0])
	require.NotEmpty(t, pending[1])
	return pending
}

// TestDraftMarkerCommittedReplaced replaces the committed configuration while a
// saved rename is pending: by a rollback, by a restore, and by the revert of a
// confirmed commit.
//
// VALIDATES: A-5: neither the draft nor the change file changes with it. The next
// save applies the rename and the setting once to the new configuration, and the
// commit publishes that. When the renamed entry is gone, the save leaves the rename
// out and tells, and the commit is refused. `Discard` leaves both files alone too.
// PREVENTS: a draft that keeps values nobody has configured any more, a rename
// taken for one that was applied, and a rename that is lost without a word.
func TestDraftMarkerCommittedReplaced(t *testing.T) {
	changed := strings.Replace(savedReplaySeed, "mtu 1300", "mtu 1350", 1)
	require.NotEqual(t, savedReplaySeed, changed)
	gone := strings.Replace(changed, "\tdummy target { description original; mtu 1400; unit gone {} }\n", "", 1)
	require.NotEqual(t, changed, gone)
	sibling := map[string]string{"description": "untouched", "mtu": "1350"}

	for _, way := range committedReplacedWays() {
		t.Run(way.name+"/the rename fits", func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := committedReplacedOpen(t, &way, changed)
				savedReuseMove(t, ed, "rename", "target", "moved")
				draftRebuildSet(t, ed, "moved", "mtu", "1500")
				draftMarkerSave(t, ed, 1)
				moved := map[string]string{"description": "original", "mtu": "1500"}
				draftRebuildRequire(t, ed, draftMarkerWant{"sibling": draftRebuildSibling(), "moved": moved})
				before := committedReplacedPending(t, ed)

				way.replace(t, ed.store, ed.originalPath, changed)
				require.Equal(t, draftMarkerWant{"sibling": sibling, "target": draftRebuildTarget()},
					draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)), "the replacement is committed")
				assert.Equal(t, before, committedReplacedPending(t, ed))

				want := draftMarkerWant{"sibling": sibling, "moved": moved}
				for range 2 {
					draftMarkerSave(t, ed, 1)
					draftRebuildRequire(t, ed, want)
				}
				assert.Empty(t, ed.SaveNotice())
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, want, draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
			})
		})
		t.Run(way.name+"/the renamed entry is gone", func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := committedReplacedOpen(t, &way, gone)
				savedReuseMove(t, ed, "rename", "target", "moved")
				draftMarkerSave(t, ed, 1)
				before := committedReplacedPending(t, ed)

				way.replace(t, ed.store, ed.originalPath, gone)
				assert.Equal(t, before, committedReplacedPending(t, ed))

				draftMarkerSave(t, ed, 1)
				want := draftMarkerWant{"sibling": sibling}
				draftRebuildRequire(t, ed, want)
				const cause = "you=rename interface dummy target to interface dummy moved, committed=rename source missing\n"
				assert.Contains(t, ed.SaveNotice(), cause)
				assert.Contains(t, questionRefused(t, ed, staged), cause)
				assert.Equal(t, want, draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
				assert.Equal(t, []string{"rename interface dummy moved"}, pendingKinds(ed, ed.session.ID))
			})
		})
	}

	t.Run("Discard of an editor without a session", func(t *testing.T) {
		ed := savedReplayEditor(t)
		savedReuseMove(t, ed, "rename", "target", "moved")
		draftMarkerSave(t, ed, 1)
		before, committed := committedReplacedPending(t, ed), noteStored(t, ed.store, ed.originalPath)
		plain, err := NewEditorWithStorage(ed.store, ed.originalPath)
		require.NoError(t, err)
		t.Cleanup(func() { plain.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
		draftRebuildSet(t, plain, "sibling", "mtu", "1390")
		require.NoError(t, plain.Discard())
		assert.Equal(t, draftRebuildSibling(), draftRebuildLeaves(t, plain, plain.tree)["sibling"])
		assert.Equal(t, before, committedReplacedPending(t, ed))
		assert.Equal(t, committed, noteStored(t, ed.store, ed.originalPath))
	})
}
