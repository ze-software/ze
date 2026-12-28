// Design: docs/architecture/config/change-file-structural-ops.md -- a change file that nobody can read loses only what was not saved
// Related: editor_change_recovery.go -- savedChanges, and the recovery of the browser
// Related: editor_commit.go -- DiscardSessionPath, the discard of everything
// Related: editor_overridden_test.go -- overriddenStop
// Related: editor_resume_unfinished_test.go -- resumeStopStore

package cli

import (
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

const (
	unreadSavedUser = "marie"
	unreadSavedLine = "set bgp { private-unparseable-secret\n"
)

// unreadSavedCase is a store in which two sessions of marie saved a rename and a
// setting each. The later one has a setting that it did not save.
type unreadSavedCase struct {
	store          storage.Storage
	stopping       *resumeStopStore
	configPath     string
	earlier, later *Editor
}

func unreadSavedStart(t *testing.T) *unreadSavedCase {
	t.Helper()
	c := &unreadSavedCase{}
	c.store, c.stopping, c.configPath = noteStopStore(t, overriddenStored)
	c.earlier = c.login(t, 1)
	savedReuseMove(t, c.earlier, "rename", "sibling", "spare")
	draftRebuildSet(t, c.earlier, "fresh", "mtu", "1500")
	require.NoError(t, c.earlier.SaveDraft())
	c.later = c.login(t, 2)
	savedReuseMove(t, c.later, "rename", "target", "mine")
	draftRebuildSet(t, c.later, "other", "mtu", "1600")
	require.NoError(t, c.later.SaveDraft())
	draftRebuildSet(t, c.later, "other", "description", "never-saved")
	return c
}

func (c *unreadSavedCase) login(t *testing.T, hour int) *Editor {
	t.Helper()
	return resumeSessionEditor(t, c.store, c.configPath, unreadSavedUser, resumeEarlierStart.Add(time.Duration(hour)*time.Hour))
}

func (c *unreadSavedCase) changeFile(t *testing.T) string {
	t.Helper()
	return noteStored(t, c.store, ChangePath(c.configPath, unreadSavedUser))
}

func (c *unreadSavedCase) draft(t *testing.T) string {
	t.Helper()
	return noteStored(t, c.store, DraftPath(c.configPath))
}

// held answers the lines of the saved operations of sessions, in their order.
func (c *unreadSavedCase) held(t *testing.T, sessions ...string) []string {
	t.Helper()
	saved, err := c.later.readSavedDraft(c.store)
	require.NoError(t, err)
	return unreadSavedLines(c.later, saved.record.Held, sessions...)
}

func unreadSavedLines(ed *Editor, ops []config.StructuralOp, sessions ...string) []string {
	var lines []string
	for i := range ops {
		for _, session := range sessions {
			if ops[i].SessionKey() == session {
				lines = append(lines, ed.operationLine(&ops[i]))
			}
		}
	}
	return lines
}

// unreadSavedDamage adds a line that does not parse to the change file of user,
// and answers the whole file.
func unreadSavedDamage(t *testing.T, store storage.Storage, configPath, user string) string {
	t.Helper()
	path := ChangePath(configPath, user)
	damaged := noteStored(t, store, path) + unreadSavedLine
	require.NoError(t, store.WriteFile(path, []byte(damaged), 0o600))
	return damaged
}

func unreadSavedRecover(t *testing.T, store storage.Storage, ed *Editor, user string) (*CorruptChangeFile, ChangeRecoveryOutcome, error) {
	t.Helper()
	recovery, err := InspectCorruptChangeFile(store, ed.originalPath, ed.schema, user)
	require.NoError(t, err)
	outcome, err := recovery.Discard()
	return recovery, outcome, err
}

// requireFile checks that the change file reads again, and holds the operations
// lines and no setting.
func (c *unreadSavedCase) requireFile(t *testing.T, lines []string) {
	t.Helper()
	require.NotEmpty(t, lines)
	_, meta, ops, err := config.ParseCandidateChangeFile(c.changeFile(t), c.later.schema)
	require.NoError(t, err)
	assert.Empty(t, meta.AllSessions(), "a setting that is saved is in the draft alone")
	var got []string
	for i := range ops {
		got = append(got, c.later.operationLine(&ops[i]))
	}
	assert.Equal(t, lines, got)
}

// requireEarlierCommits commits the earlier session after a reopen: its rename
// and its setting, and nothing of the later one.
func (c *unreadSavedCase) requireEarlierCommits(t *testing.T) {
	t.Helper()
	again := c.login(t, 1)
	result, err := noteCommit(t, again, true)
	require.NoError(t, err)
	require.Empty(t, result.Warnings)
	assert.Equal(t, draftMarkerWant{
		"spare": draftRebuildSibling(), "target": draftRebuildTarget(), "fresh": {"mtu": "1500"},
	}, draftRebuildLeaves(t, again, committedLoadTree(t, again, again.originalPath)))
}

// TestUnreadableChangeFileKeepsSaved damages the change file of an account that
// has saved changes in two sessions, and clears it both ways.
//
// VALIDATES: AC-19: an edit, a save, a commit and a path discard are refused with
// the number of the line and `discard all`. The recovery keeps what every session
// of the account saved, and `discard all` what its other sessions saved, renames
// included. What was not saved goes.
// PREVENTS: a saved rename that is lost with a file nobody can read, and that is
// then missing from the commit.
func TestUnreadableChangeFileKeepsSaved(t *testing.T) {
	t.Run("refused until it is cleared", func(t *testing.T) {
		c := unreadSavedStart(t)
		damaged, draft := unreadSavedDamage(t, c.store, c.configPath, unreadSavedUser), c.draft(t)
		_, commitErr := c.later.CommitSession()
		for name, err := range map[string]error{
			"edit":         c.later.SetValue(savedReuseDummy("other"), "mtu", "1700"),
			"save":         c.later.SaveDraft(),
			"commit":       commitErr,
			"path discard": c.later.DiscardSessionPath(savedReuseDummy("other")),
		} {
			require.Error(t, err, name)
			assert.Contains(t, err.Error(), "discard all", name)
			assert.Contains(t, err.Error(), "line ", name)
			assert.NotContains(t, err.Error(), "private-unparseable-secret", name)
		}
		assert.Equal(t, damaged, c.changeFile(t))
		assert.Equal(t, draft, c.draft(t))
	})
	t.Run("recovery", func(t *testing.T) {
		c := unreadSavedStart(t)
		want, draft := c.held(t, c.earlier.SessionID(), c.later.SessionID()), c.draft(t)
		require.Len(t, want, 2)
		unreadSavedDamage(t, c.store, c.configPath, unreadSavedUser)
		recovery, outcome, err := unreadSavedRecover(t, c.store, c.later, unreadSavedUser)
		require.NoError(t, err)
		assert.Equal(t, ChangeRecoveryRewritten, outcome)
		assert.False(t, recovery.DraftUnread())
		c.requireFile(t, want)
		assert.Equal(t, draft, c.draft(t), "the recovery does not write the draft")

		c.requireEarlierCommits(t)
		assert.Equal(t, []string{want[1]}, c.held(t, c.later.SessionID()), "the later session keeps its saved rename")
	})
	t.Run("discard all", func(t *testing.T) {
		c := unreadSavedStart(t)
		want := c.held(t, c.earlier.SessionID())
		require.Len(t, want, 1)
		unreadSavedDamage(t, c.store, c.configPath, unreadSavedUser)
		require.NoError(t, c.later.DiscardSessionPath(nil))
		c.requireFile(t, want)
		assert.Empty(t, c.held(t, c.later.SessionID()), "its own saved changes go")
		assert.NotContains(t, c.draft(t), "mtu 1600")
		assert.Contains(t, c.draft(t), "mtu 1500", "the saved setting of the other session")
		draftRebuildSet(t, c.later, "other", "mtu", "1700")
		require.NoError(t, c.later.DiscardSessionPath(nil))

		c.requireEarlierCommits(t)
	})
	t.Run("nothing else is saved", func(t *testing.T) {
		c := unreadSavedStart(t)
		require.NoError(t, c.earlier.DiscardSessionPath(nil))
		unreadSavedDamage(t, c.store, c.configPath, unreadSavedUser)
		require.NoError(t, c.later.DiscardSessionPath(nil))
		assert.Empty(t, c.changeFile(t))
		assert.Empty(t, c.draft(t))
	})
}

// TestUnreadableChangeFileKeepsBaseline clears the file of an account that saved
// its changes over no configuration.
//
// VALIDATES: AC-19: the new-config line comes back from the draft's record, so the
// commit is refused once somebody created the configuration.
// PREVENTS: a fragment that is committed over a file its operator never saw.
func TestUnreadableChangeFileKeepsBaseline(t *testing.T) {
	for _, way := range []string{"recovery", "discard all of another session"} {
		t.Run(way, func(t *testing.T) {
			store, configPath := newAbsentStore(t)
			alice := openCreatingEditor(t, store, configPath, "alice")
			setHost(t, alice, "edge-one")
			require.NoError(t, alice.SaveDraft())
			unreadSavedDamage(t, store, configPath, "alice")
			if way == "recovery" {
				_, outcome, err := unreadSavedRecover(t, store, alice, "alice")
				require.NoError(t, err)
				assert.Equal(t, ChangeRecoveryRewritten, outcome)
			} else {
				other, err := NewIsolatedCreatingEditor(store, configPath)
				require.NoError(t, err)
				t.Cleanup(func() { _ = other.Close() })
				other.SetSession(NewEditSession("alice", "ssh"))
				require.NoError(t, other.DiscardSessionPath(nil))
			}
			_, meta, ops, err := config.ParseCandidateChangeFile(readAliceChanges(t, store, configPath), alice.schema)
			require.NoError(t, err)
			assert.Empty(t, ops)
			assert.Equal(t, config.ChangeBaselineNew, meta.Baseline(alice.SessionID()))

			createConfig(t, store, configPath, savedReplaySeed)
			_, err = reopenCreatingEditor(t, store, configPath, time.Hour).CommitSession()
			require.ErrorIs(t, err, ErrConfigCreated)
		})
	}
}

// TestUnreadableChangeFileLeavesTakenChanges clears the file while the draft lists
// a rename that is pending for nobody: its commit was published and nobody
// cleaned up, or a forced commit of a colleague took it.
//
// VALIDATES: that rename is not written back, another saved one is, and the draft
// keeps its line for the cleanup and the notice.
// PREVENTS: a published or taken rename that is pending again.
func TestUnreadableChangeFileLeavesTakenChanges(t *testing.T) {
	for _, taken := range []string{"published", "overridden"} {
		for _, way := range []string{"recovery", "discard all"} {
			t.Run(taken+", "+way, func(t *testing.T) {
				c := unreadSavedStart(t)
				if taken == "published" {
					overriddenStop(t, c.earlier)
				} else {
					c.overrideRename(t)
				}
				require.Len(t, c.held(t, c.earlier.SessionID()), 1, "the draft still lists it")
				want, draft := c.held(t, c.later.SessionID()), c.draft(t)
				unreadSavedDamage(t, c.store, c.configPath, unreadSavedUser)
				if way == "recovery" {
					_, outcome, err := unreadSavedRecover(t, c.store, c.later, unreadSavedUser)
					require.NoError(t, err)
					assert.Equal(t, ChangeRecoveryRewritten, outcome)
					assert.Equal(t, draft, c.draft(t))
				} else {
					third := c.login(t, 3)
					require.NoError(t, third.DiscardSessionPath(nil))
				}
				c.requireFile(t, want)
			})
		}
	}
}

// overrideRename records the saved rename of the earlier session as taken by a
// forced commit that happened.
func (c *unreadSavedCase) overrideRename(t *testing.T) {
	t.Helper()
	line, err := config.NewSettledOverriddenChange(c.held(t, c.earlier.SessionID())[0])
	require.NoError(t, err)
	guard, err := c.store.AcquireLock(c.configPath)
	require.NoError(t, err)
	saved, err := c.later.readSavedDraft(guard)
	require.NoError(t, err)
	saved.record.Overridden = append(saved.record.Overridden, line)
	require.NoError(t, c.later.writeSavedDraft(guard, saved))
	require.NoError(t, guard.Release())
}

// TestUnreadableChangeFileAndDraft damages both files.
//
// VALIDATES: `discard all` is refused with the command that clears the draft, and
// changes neither file. The recovery removes the change file, and says that it
// could not read the draft. Once the draft is cleared, `discard all` works.
// PREVENTS: an answer that saved changes were kept when nobody could read them.
func TestUnreadableChangeFileAndDraft(t *testing.T) {
	damage := func(t *testing.T) (c *unreadSavedCase, file, draft string) {
		t.Helper()
		c = unreadSavedStart(t)
		file, draft = unreadSavedDamage(t, c.store, c.configPath, unreadSavedUser), c.draft(t)+unreadSavedLine
		require.NoError(t, c.store.WriteFile(DraftPath(c.configPath), []byte(draft), 0o600))
		return c, file, draft
	}
	t.Run("discard all", func(t *testing.T) {
		c, file, draft := damage(t)
		err := c.later.DiscardSessionPath(nil)
		require.ErrorIs(t, err, errDraftUnreadable)
		assert.Contains(t, err.Error(), "ze data rm ")
		assert.Equal(t, file, c.changeFile(t))
		assert.Equal(t, draft, c.draft(t))

		guard, err := c.store.AcquireLock(c.configPath)
		require.NoError(t, err)
		require.NoError(t, guard.Remove(DraftPath(c.configPath)))
		require.NoError(t, guard.Release())
		require.NoError(t, c.later.DiscardSessionPath(nil))
		assert.Empty(t, c.changeFile(t))
	})
	t.Run("recovery", func(t *testing.T) {
		c, _, draft := damage(t)
		recovery, outcome, err := unreadSavedRecover(t, c.store, c.later, unreadSavedUser)
		require.NoError(t, err)
		assert.Equal(t, ChangeRecoveryRemoved, outcome)
		assert.True(t, recovery.DraftUnread())
		assert.Empty(t, c.changeFile(t))
		assert.Equal(t, draft, c.draft(t))
	})
	t.Run("the draft changed after the inspection", func(t *testing.T) {
		c, file, draft := damage(t)
		require.NoError(t, c.store.WriteFile(DraftPath(c.configPath), []byte(draft[:len(draft)-len(unreadSavedLine)]), 0o600))
		recovery, err := InspectCorruptChangeFile(c.store, c.configPath, c.later.schema, unreadSavedUser)
		require.NoError(t, err)
		require.NoError(t, c.store.WriteFile(DraftPath(c.configPath), []byte(draft), 0o600))
		outcome, err := recovery.Discard()
		require.Error(t, err)
		assert.Equal(t, ChangeRecoveryKept, outcome)
		assert.Equal(t, file, c.changeFile(t))
	})
}

// TestUnreadableChangeFileWriteFails refuses the write of the change file, which
// a discard makes after the one of the draft.
//
// VALIDATES: the operator gets the error, the file stays as it was, an edit is
// still refused, and the same action finishes when the store answers again.
// PREVENTS: a clearing that reports success, or that cannot be repeated.
func TestUnreadableChangeFileWriteFails(t *testing.T) {
	for _, way := range []string{"recovery", "discard all"} {
		t.Run(way, func(t *testing.T) {
			c := unreadSavedStart(t)
			want := c.held(t, c.earlier.SessionID())
			if way == "recovery" {
				want = c.held(t, c.earlier.SessionID(), c.later.SessionID())
			}
			clearFile := func() error {
				if way == "discard all" {
					return c.later.DiscardSessionPath(nil)
				}
				_, outcome, err := unreadSavedRecover(t, c.store, c.later, unreadSavedUser)
				if err != nil {
					assert.Equal(t, ChangeRecoveryKept, outcome)
				}
				return err
			}
			damaged := unreadSavedDamage(t, c.store, c.configPath, unreadSavedUser)
			c.stopping.counts = func(path string) bool { return path == ChangePath(c.configPath, unreadSavedUser) }
			c.stopping.writes, c.stopping.stop = 0, 1
			require.ErrorIs(t, clearFile(), errResumeStopped)
			assert.Equal(t, damaged, c.changeFile(t))
			require.ErrorIs(t, c.later.SetValue(savedReuseDummy("other"), "mtu", "1700"), errChangeFileUnparsable)

			c.stopping.stop = 0
			require.NoError(t, clearFile())
			c.requireFile(t, want)
		})
	}
}

// unreadLateStore writes a file and then answers an error, as a tree store does
// when its durability barrier fails.
type unreadLateStore struct{ storage.Storage }

func (s unreadLateStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return unreadLateGuard{guard}, nil
}

type unreadLateGuard struct{ storage.WriteGuard }

var errUnreadLate = errors.New("injected failure after the write")

func (g unreadLateGuard) WriteFile(path string, data []byte, mode fs.FileMode) error {
	return errors.Join(g.WriteGuard.WriteFile(path, data, mode), errUnreadLate)
}

// VALIDATES: a rewrite that was stored and then reported an error is answered as
// one, with that error.
// PREVENTS: a recovery that says it kept a file which it replaced.
func TestUnreadableChangeFileWrittenThenFails(t *testing.T) {
	c := unreadSavedStart(t)
	want := c.held(t, c.earlier.SessionID(), c.later.SessionID())
	unreadSavedDamage(t, c.store, c.configPath, unreadSavedUser)
	_, outcome, err := unreadSavedRecover(t, unreadLateStore{c.store}, c.later, unreadSavedUser)
	require.ErrorIs(t, err, errUnreadLate)
	assert.Contains(t, err.Error(), "written again from your saved changes")
	assert.Equal(t, ChangeRecoveryRewritten, outcome)
	c.requireFile(t, want)
}
