// Design: docs/architecture/config/change-file-structural-ops.md -- a commit that stopped at one of its writes
// Related: editor_settle.go -- settle, which finishes it
// Related: editor_commit_note_states_test.go -- a commit that runs, was refused, or has no known end
// Related: editor_resume_unfinished_test.go -- resumeStopStore

package cli

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/zefs"
)

// The router ids of the seed, and those that the commits of these tests set.
const (
	noteSeedRouter   = "1.2.3.4"
	noteFirstRouter  = "8.8.8.8"
	noteSecondRouter = "9.9.9.9"
)

// noteSwap gives sibling the name of target, and target that of sibling. A
// second run of it undoes the first, so it shows how often it was applied.
func noteSwap(t *testing.T, ed *Editor) {
	t.Helper()
	savedReuseMove(t, ed, "rename", "sibling", "middle")
	savedReuseMove(t, ed, "rename", "target", "sibling")
	savedReuseMove(t, ed, "rename", "middle", "target")
}

func noteSwapped() draftMarkerWant {
	return draftMarkerWant{"sibling": draftRebuildTarget(), "target": draftRebuildSibling()}
}

func noteUnswapped() draftMarkerWant {
	return draftMarkerWant{"sibling": draftRebuildSibling(), "target": draftRebuildTarget()}
}

func noteSetRouter(ed *Editor, id string) error {
	return ed.SetValue([]string{"bgp"}, "router-id", id)
}

// noteRequireCommitted compares the names and the router id of the committed
// configuration.
func noteRequireCommitted(t *testing.T, ed *Editor, want draftMarkerWant, routerID string) {
	t.Helper()
	tree := committedLoadTree(t, ed, ed.originalPath)
	assert.Equal(t, want, draftRebuildLeaves(t, ed, tree))
	got, _ := tree.GetContainer("bgp").Get("router-id")
	assert.Equal(t, routerID, got)
}

// noteStateNow judges the noted commit of session from what is stored.
func noteStateNow(ed *Editor, session string) noteState {
	saved, noted := ed.readNoted(ed.store)
	if !noted {
		return noteNone
	}
	return saved.stateOf(session)
}

// noteStored answers a stored file, and nothing when there is none.
func noteStored(t *testing.T, store storage.Storage, path string) string {
	t.Helper()
	data, err := store.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	require.NoError(t, err)
	return string(data)
}

// noteRequireClean checks that no change of the session of ed is left anywhere.
func noteRequireClean(t *testing.T, ed *Editor) {
	t.Helper()
	assert.Empty(t, noteStored(t, ed.store, ChangePath(ed.originalPath, ed.session.User)), "change file")
	assert.Equal(t, noteNone, noteStateNow(ed, ed.session.ID))
	assert.Empty(t, ed.PendingChanges(ed.session.ID))
}

// noteCommit commits ed as an editor with no daemon does, or as one whose
// daemon publishes the candidate. The warnings of the cleanup are in the result.
func noteCommit(t *testing.T, ed *Editor, staged bool) (*CommitResult, error) {
	t.Helper()
	if !staged {
		result, err := ed.CommitSession()
		if err == nil {
			require.Empty(t, result.Conflicts)
		}
		return result, err
	}
	result, content, err := ed.CommitSessionCandidate(time.Now())
	if err != nil {
		return nil, err
	}
	require.Empty(t, result.Conflicts)
	if err := storage.PromoteCandidate(ed.store, ed.originalPath); err != nil {
		warning, err := ed.SettleFailedCommit(err)
		if err != nil {
			return nil, err
		}
		result.Warnings = append(result.Warnings, warning)
	}
	if err := ed.MarkCommittedContent(content); err != nil {
		result.Warnings = append(result.Warnings, err.Error())
	}
	return result, nil
}

// noteFinish makes another change in ed after a commit that stopped in state,
// and commits it. Where Ze has to ask, it first answers with force.
func noteFinish(t *testing.T, ed *Editor, state noteState, staged bool) {
	t.Helper()
	switch state {
	case noteNone, noteHappened:
	case noteNeither:
		require.ErrorContains(t, noteSetRouter(ed, noteSecondRouter), "so this edit was not recorded")
		_, err := ed.CommitSession()
		require.ErrorContains(t, err, "an earlier commit of yours did not finish, so nothing was committed")
		assert.ErrorContains(t, err, "sibling")
		result, err := ed.CommitSessionForce()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts)
	case noteRunning:
		t.Fatal("a commit that still runs has to end first")
	}
	require.NoError(t, noteSetRouter(ed, noteSecondRouter))
	result, err := noteCommit(t, ed, staged)
	require.NoError(t, err)
	assert.Empty(t, result.Warnings)
	if state != noteNone {
		assert.Equal(t, 1, result.Applied, "the second commit has the other change alone")
	}
	noteRequireCommitted(t, ed, noteSwapped(), noteSecondRouter)
	noteRequireClean(t, ed)
}

// noteStopStore answers the store of one kind over the seed, and the store in it
// that can refuse writes.
func noteStopStore(t *testing.T, kind string) (store storage.Storage, stopping *resumeStopStore, configPath string) {
	t.Helper()
	configPath = writeTestConfig(t, savedReplaySeed)
	base := newTestTreeStore(t, configPath)
	if kind != "file" {
		createConfig(t, base, configPath, savedReplaySeed)
	}
	// The removal of the snapshot of an editor without a session is no write of
	// a commit.
	stopping = &resumeStopStore{Storage: base, counts: func(path string) bool { return path != configPath+".edit" }}
	if kind == "explicit file" {
		return storage.BindConfigSource(stopping, configPath, storage.ConfigSourceFile), stopping, configPath
	}
	return stopping, stopping, configPath
}

// TestCommitUnfinishedCleanup stops the commit of a swap of two names at each of
// its writes in turn, and then goes on in the same session, in a later one, or
// after a save of a colleague.
//
// VALIDATES: AC-38, AC-40, A-9: whatever write failed, the swap is applied once,
// and the next commit publishes the other change alone. A commit answers
// success exactly when its text is stored. The draft shows the swap once, and
// the save of a colleague changes neither the change file nor the note of the
// committer. Where nobody can tell what happened, Ze asks before it goes on.
// PREVENTS: a swap undone by the next commit or by a colleague's save, and a
// commit reported as failed that is in use.
//
// A stop between the candidate and the active version leaves a candidate that
// nobody applies, as a daemon that stopped does. The next start of ze clears it.
func TestCommitUnfinishedCleanup(t *testing.T) {
	const same, later, colleague = "same session", "later session", "after a colleague"
	for _, kind := range []string{"file", "versioned", "explicit file"} {
		for _, staged := range []bool{false, true} {
			t.Run(kind+map[bool]string{false: "/direct", true: "/staged"}[staged], func(t *testing.T) {
				run := func(t *testing.T, stop int, next string) (state noteState, writes int) {
					t.Helper()
					store, stopping, configPath := noteStopStore(t, kind)
					ed := resumeAt(t, store, configPath, 1)
					noteSwap(t, ed)

					stopping.writes, stopping.stop = 0, stop
					result, err := noteCommit(t, ed, staged)
					writes, stopping.stop = stopping.writes, 0
					state = noteStateNow(ed, ed.session.ID)
					if stop == 0 {
						require.NoError(t, err)
						require.Empty(t, result.Warnings)
						noteRequireCommitted(t, ed, noteSwapped(), noteSeedRouter)
						noteRequireClean(t, ed)
						return state, writes
					}
					if state == noteHappened {
						require.NoError(t, err, "the configuration is stored")
						require.NotEmpty(t, result.Warnings)
						noteRequireCommitted(t, ed, noteSwapped(), noteSeedRouter)
					} else {
						require.ErrorIs(t, err, errResumeStopped)
						noteRequireCommitted(t, ed, noteUnswapped(), noteSeedRouter)
					}

					var bob *Editor
					if next == colleague {
						bob = noteColleagueSaves(t, ed, state)
					}
					if state == noteRunning {
						require.ErrorIs(t, noteSetRouter(ed, noteSecondRouter), errCommitRunning)
					}
					require.NoError(t, storage.ClearCandidate(store, configPath), "ze starts again")
					state = noteStateNow(ed, ed.session.ID)
					require.NotEqual(t, noteRunning, state)
					if next == later {
						ed = resumeAt(t, store, configPath, 2)
						require.NoError(t, ed.ResumeSession())
					}
					noteFinish(t, ed, state, staged)
					if bob != nil {
						result, err := bob.CommitSession()
						require.NoError(t, err)
						require.Empty(t, result.Conflicts)
						noteRequireCommitted(t, ed, noteSwapped(), noteSecondRouter)
					}
					assert.False(t, store.Exists(DraftPath(configPath)), "nobody has anything saved")
					return state, writes
				}

				_, writes := run(t, 0, same)
				for _, next := range []string{same, later, colleague} {
					if kind == "explicit file" && next != same {
						continue // Its store is the versioned one, bound to a source.
					}
					t.Run(next, func(t *testing.T) {
						seen := map[noteState]int{}
						for stop := 1; stop <= writes; stop++ {
							t.Run("write "+strconv.Itoa(stop), func(t *testing.T) {
								state, _ := run(t, stop, next)
								seen[state]++
							})
						}
						assert.Positive(t, seen[noteNone], "a stop before the note")
						assert.Positive(t, seen[noteNeither], "a stop between the note and the publication")
						assert.GreaterOrEqual(t, seen[noteHappened], 2, "a stop at each write of the cleanup")
					})
				}
			})
		}
	}
}

// noteColleagueSaves has bob save a setting beside a commit of ed that stopped
// in state, and answers his editor.
func noteColleagueSaves(t *testing.T, ed *Editor, state noteState) *Editor {
	t.Helper()
	store, configPath := ed.store, ed.originalPath
	filed := noteStored(t, store, ChangePath(configPath, "thomas"))
	before, err := ed.readSavedDraft(store)
	require.NoError(t, err)

	bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart.Add(3*time.Hour))
	setHost(t, bob, "bob-edge")
	require.NoError(t, bob.SaveDraft())

	assert.Equal(t, filed, noteStored(t, store, ChangePath(configPath, "thomas")), "bob wrote the change file of thomas")
	after, err := ed.readSavedDraft(store)
	require.NoError(t, err)
	assert.ElementsMatch(t, before.record.Publishing, after.record.Publishing, "bob changed the note of thomas")
	assert.ElementsMatch(t, before.record.Held, after.record.Held, "bob changed the saved operations of thomas")

	want := noteUnswapped()
	switch state {
	case noteHappened, noteRunning:
		want = noteSwapped()
	case noteNone:
		if before.holdsOperation(ed.session.ID) {
			want = noteSwapped()
		}
	case noteNeither: // The operations wait for the answer of thomas.
	}
	draftRebuildRequire(t, ed, want)
	return bob
}

// TestCommitUnfinishedColleagueCommits has a colleague commit while the
// published changes of another account wait for their cleanup.
//
// VALIDATES: AC-40: the commit is not refused over changes that are published
// already, and applies the colleague's change alone.
// PREVENTS: a conflict with a change that is pending for nobody, and a
// colleague's commit that undoes the swap.
func TestCommitUnfinishedColleagueCommits(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	noteSwap(t, ed)
	require.NoError(t, noteSetRouter(ed, noteFirstRouter))
	_, _, err := ed.CommitSessionCandidate(time.Now())
	require.NoError(t, err)
	require.NoError(t, storage.PromoteCandidate(store, configPath))

	bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart.Add(3*time.Hour))
	require.NoError(t, noteSetRouter(bob, noteSecondRouter))
	result, err := noteCommit(t, bob, false)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)
	noteRequireCommitted(t, ed, noteSwapped(), noteSecondRouter)
}

// TestCommitUnfinishedInARescue fails the cleanup of a commit while the daemon
// runs an earlier configuration than the stored one.
//
// VALIDATES: A-9: the note is compared with the stored configuration, not with
// the one that runs, so the commit counts as published and is cleaned up.
// PREVENTS: a commit on a rescued router that Ze asks about although it knows
// the answer.
func TestCommitUnfinishedInARescue(t *testing.T) {
	configPath := writeTestConfig(t, savedReplaySeed)
	base := newTestTreeStore(t, configPath)
	createConfig(t, base, configPath, savedReplaySeed)
	stopping := &resumeStopStore{Storage: base, counts: func(path string) bool { return path == ChangePath(configPath, "thomas") }}
	store := storage.BindConfigSource(stopping, configPath, storage.ConfigSourceStored)
	require.NoError(t, storage.SetRescueRunning(store, configPath, []byte(savedReplaySeed), time.Now()))

	ed := resumeAt(t, store, configPath, 1)
	noteSwap(t, ed)
	require.NoError(t, ed.SaveDraft())
	stopping.writes, stopping.stop = 0, 2 // After the save of the commit comes its cleanup.
	result, err := noteCommit(t, ed, false)
	require.NoError(t, err)
	require.Len(t, result.Warnings, 1)
	stopping.stop = 0
	require.Equal(t, savedReplaySeed, readActive(t, store, configPath), "the rescue still runs the earlier text")

	require.Equal(t, noteHappened, noteStateNow(ed, ed.session.ID))
	require.NoError(t, ed.SaveDraft())
	noteRequireClean(t, ed)
}

// TestCommitUnfinishedFirstCommit stops the commit that creates a configuration
// at each of its writes, and opens the editor again.
//
// VALIDATES: AC-38 for the editor that may create its configuration: after a
// commit that was published the reopened editor commits again, and after one
// that was not the first change is still there to commit.
// PREVENTS: an editor that refuses every commit, because its own first commit
// created the configuration that its changes were made without.
func TestCommitUnfinishedFirstCommit(t *testing.T) {
	for _, staged := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "staged"}[staged], func(t *testing.T) {
			run := func(t *testing.T, stop int) (state noteState, writes int) {
				t.Helper()
				base, configPath := newAbsentStore(t)
				store := &resumeStopStore{Storage: base, counts: func(path string) bool { return path != configPath+".edit" }}
				ed := openCreatingEditor(t, store, configPath, "alice")
				setHost(t, ed, "edge-one")

				store.writes, store.stop = 0, stop
				_, err := noteCommit(t, ed, staged)
				writes, store.stop = store.writes, 0
				if stop == 0 {
					require.NoError(t, err)
					return noteNone, writes
				}
				require.NoError(t, storage.ClearCandidate(store, configPath), "ze starts again")
				state = noteStateNow(ed, ed.session.ID)
				if state == noteHappened {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, errResumeStopped)
				}

				ed = reopenCreatingEditor(t, store, configPath, 2*time.Minute)
				if state == noteNeither {
					_, err := ed.CommitSession()
					require.ErrorContains(t, err, "an earlier commit of yours did not finish")
					_, err = ed.CommitSessionForce()
					require.NoError(t, err)
				}
				if state == noteNone {
					_, err := noteCommit(t, ed, staged)
					require.NoError(t, err)
				}
				assert.Contains(t, readActive(t, store, configPath), "edge-one")
				setHost(t, ed, "edge-two")
				result, err := noteCommit(t, ed, staged)
				require.NoError(t, err)
				assert.Equal(t, 1, result.Applied)
				assert.Contains(t, readActive(t, store, configPath), "edge-two")
				noteRequireClean(t, ed)
				return state, writes
			}

			_, writes := run(t, 0)
			seen := map[noteState]int{}
			for stop := 1; stop <= writes; stop++ {
				t.Run("write "+strconv.Itoa(stop), func(t *testing.T) {
					state, _ := run(t, stop)
					seen[state]++
				})
			}
			assert.Positive(t, seen[noteNone])
			assert.Positive(t, seen[noteNeither])
			assert.Positive(t, seen[noteHappened])
		})
	}
}

// TestCommitDaemonErrorAfterPublication types `commit now` to a daemon that
// publishes the candidate and then answers an error.
//
// VALIDATES: AC-38, A-13: the answer says that the commit was applied and gives
// the error as a warning, nothing is pending any more, and the next commit
// publishes its own change alone.
// PREVENTS: a commit reported as failed while its configuration is in use, so
// that the operator makes the change again.
func TestCommitDaemonErrorAfterPublication(t *testing.T) {
	t.Cleanup(config.SetSchemaOSForTest("linux"))
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	failing := true
	ed.SetReloadNotifier(func() error {
		if err := storage.PromoteCandidate(store, configPath); err != nil {
			return err
		}
		if failing {
			return errDaemonRefused
		}
		return nil
	})
	// Only Linux has a default backend.
	require.NoError(t, ed.SetValue([]string{"interface"}, "backend", "kernel"))
	noteSwap(t, ed)
	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	result, err := model.dispatchCommand("commit now")
	require.NoError(t, err)
	require.Contains(t, result.statusMessage, "Session committed: ", result.output)
	assert.Contains(t, result.statusMessage, "the commit is stored as the configuration, but an error followed")
	assert.Contains(t, result.statusMessage, errDaemonRefused.Error())
	noteRequireClean(t, ed)
	assert.False(t, store.Exists(DraftPath(configPath)))
	noteRequireCommitted(t, ed, noteSwapped(), noteSeedRouter)

	failing = false
	require.NoError(t, noteSetRouter(ed, noteSecondRouter))
	result, err = model.dispatchCommand("commit now")
	require.NoError(t, err)
	assert.Contains(t, result.statusMessage, "Session committed: 1 change(s) applied")
	noteRequireCommitted(t, ed, noteSwapped(), noteSecondRouter)
}

var errNoteRelease = errors.New("the lock was released, but not everything was written")

// noteReleaseStore answers an error for the release of the first guard that
// staged a candidate. The real guard is released before.
type noteReleaseStore struct {
	storage.Storage
	candidate string
	refused   int
}

func (s *noteReleaseStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return &noteReleaseGuard{WriteGuard: guard, store: s}, nil
}

type noteReleaseGuard struct {
	storage.WriteGuard
	store  *noteReleaseStore
	staged bool
}

func (g *noteReleaseGuard) WriteFile(path string, data []byte, mode fs.FileMode) error {
	if path == g.store.candidate {
		g.staged = true
	}
	return g.WriteGuard.WriteFile(path, data, mode)
}

func (g *noteReleaseGuard) Release() error {
	err := g.WriteGuard.Release()
	if g.staged && g.store.refused == 0 {
		g.store.refused++
		return errors.Join(err, errNoteRelease)
	}
	return err
}

// TestCommitReleaseFailsAfterStaging fails the release of the lock after the
// candidate was staged.
//
// VALIDATES: the commit answers the failure, and leaves neither its candidate
// nor its note, so the next commit publishes the changes without a question.
// PREVENTS: a candidate that nobody applies, which refuses every commit of
// every account until ze starts again.
func TestCommitReleaseFailsAfterStaging(t *testing.T) {
	base, _, configPath := noteStopStore(t, "versioned")
	store := &noteReleaseStore{Storage: base, candidate: zefs.KeyConfigCandidate.Key(filepath.Base(configPath))}
	ed := resumeAt(t, store, configPath, 1)
	noteSwap(t, ed)

	_, _, err := ed.CommitSessionCandidate(time.Now())
	require.ErrorIs(t, err, errNoteRelease)
	require.Equal(t, 1, store.refused)
	_, _, staged, err := storage.ReadCandidateConfig(store, configPath)
	require.NoError(t, err)
	assert.False(t, staged)
	assert.False(t, config.MayHoldPublishingNote([]byte(savedDraftText(t, ed))))
	assert.NotEmpty(t, ed.PendingChanges(ed.session.ID))

	_, err = noteCommit(t, ed, true)
	require.NoError(t, err)
	noteRequireCommitted(t, ed, noteSwapped(), noteSeedRouter)
	noteRequireClean(t, ed)
}
