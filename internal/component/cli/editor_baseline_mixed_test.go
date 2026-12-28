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

const bobConfig = "set interface dummy theirs description bob-value\n"

// secondAliceSession answers alice's editor of a later session that has not
// resumed the earlier ones, as a second browser tab or a crash leaves them.
func secondAliceSession(t *testing.T, store storage.Storage, configPath string) *Editor {
	t.Helper()
	ed, err := NewIsolatedCreatingEditor(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	ed.SetSession(NewEditSessionAt("alice", "web", time.Now().Add(time.Minute)))
	return ed
}

// leaveMixedSessions leaves two sessions of alice, neither resumed: one set the
// host over no configuration, the other a description over the one created
// since.
func leaveMixedSessions(t *testing.T, store storage.Storage, configPath string, saved bool) {
	t.Helper()
	first := openCreatingEditor(t, store, configPath, "alice")
	setHost(t, first, "edge-one")
	if saved {
		require.NoError(t, first.SaveDraft())
	}
	createConfig(t, store, configPath, bobConfig)
	second := secondAliceSession(t, store, configPath)
	setDescription(t, second, "alice-value")
	if saved {
		require.NoError(t, second.SaveDraft())
	}
}

func readAliceChanges(t *testing.T, store storage.Storage, configPath string) string {
	t.Helper()
	data, err := store.ReadFile(ChangePath(configPath, "alice"))
	require.NoError(t, err)
	return string(data)
}

func requireNoAliceChanges(t *testing.T, store storage.Storage, configPath string) {
	t.Helper()
	_, err := store.ReadFile(ChangePath(configPath, "alice"))
	require.ErrorIs(t, err, fs.ErrNotExist)
}

// VALIDATES: changes joined from a session over no configuration and one over
// an existing configuration are refused by every commit, whether the
// configuration exists or not, also after a second reopen and after the file
// changed state again. The candidate is kept. Accepting the file ends it, and
// the next reopen keeps that.
// PREVENTS: a commit that creates a file with a fragment of another one, or
// joins a file the operator never saw, because one baseline won.
// MUTATION: return joined in place of config.ChangeBaselineMixed in
// joinedBaseline, and one of the two states commits.
func TestMixedBaselineIsRefused(t *testing.T) {
	for _, saved := range []bool{false, true} {
		for _, exists := range []bool{true, false} {
			for _, path := range sessionCommits {
				name := map[bool]string{false: "unsaved", true: "saved"}[saved] + "/" +
					map[bool]string{false: "absent", true: "present"}[exists] + "/" + path.name
				t.Run(name, func(t *testing.T) {
					store, configPath := newAbsentStore(t)
					leaveMixedSessions(t, store, configPath, saved)
					if !exists {
						removeConfig(t, store, configPath)
					}

					refused := func(ed *Editor, present bool) {
						t.Helper()
						_, err := path.commit(ed)
						require.ErrorIs(t, err, ErrConfigMixed)
						if present {
							assert.Equal(t, bobConfig, readActive(t, store, configPath), "the file is untouched")
						} else {
							_, err = storage.ReadActiveConfig(store, configPath)
							require.ErrorIs(t, err, fs.ErrNotExist, "the refused commit creates nothing")
						}
						assert.Contains(t, ed.WorkingContent(), "edge-one", "the candidate is kept")
						assert.Contains(t, ed.WorkingContent(), "alice-value", "the candidate is kept")
						assert.Contains(t, readAliceChanges(t, store, configPath), config.ChangeFileMixedConfigToken)
					}
					ed := reopenCreatingEditor(t, store, configPath, 2*time.Minute)
					refused(ed, exists)
					refused(ed, exists)
					refused(reopenCreatingEditor(t, store, configPath, 3*time.Minute), exists)

					if exists {
						removeConfig(t, store, configPath)
					} else {
						createConfig(t, store, configPath, bobConfig)
					}
					ed = reopenCreatingEditor(t, store, configPath, 4*time.Minute)
					refused(ed, !exists)

					require.NoError(t, ed.RefreshCommittedView())
					ed = reopenCreatingEditor(t, store, configPath, 5*time.Minute)
					_, err := ed.CommitSession()
					require.NoError(t, err, "the accepted file stays accepted")
					active := readActive(t, store, configPath)
					assert.Contains(t, active, "edge-one")
					assert.Contains(t, active, "alice-value")
					requireNoAliceChanges(t, store, configPath)
				})
			}
		}
	}
}

// VALIDATES: a discard of everything, at once or path by path, ends the mix,
// and the changes made next commit. A path discard that leaves a change does
// not end it.
// PREVENTS: new changes refused for a mix that nothing pending belongs to.
// MUTATION: remove startsOver = true from DiscardSessionPath, and the path case
// refuses the last commit.
func TestDiscardEndsTheMixedBaseline(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsaved", true: "saved"}[saved], func(t *testing.T) {
			for _, byPath := range []bool{false, true} {
				t.Run(map[bool]string{false: "all", true: "path by path"}[byPath], func(t *testing.T) {
					store, configPath := newAbsentStore(t)
					leaveMixedSessions(t, store, configPath, saved)
					ed := reopenCreatingEditor(t, store, configPath, 2*time.Minute)

					if byPath {
						require.NoError(t, ed.DiscardSessionPath([]string{"system"}))
						_, err := ed.CommitSession()
						require.ErrorIs(t, err, ErrConfigMixed, "a change is left")
						require.NoError(t, ed.DiscardSessionPath([]string{"interface", "dummy", "mine"}))
					} else {
						require.NoError(t, ed.DiscardSessionPath(nil))
					}
					requireNoAliceChanges(t, store, configPath)

					setHost(t, ed, "edge-two")
					_, err := ed.CommitSession()
					require.NoError(t, err)
					active := readActive(t, store, configPath)
					assert.Contains(t, active, "edge-two")
					assert.Contains(t, active, "bob-value")
				})
			}
		})
	}
}

// VALIDATES: a session with nothing pending takes no part in the join, even
// with a new-config line that outlived its changes, as another operator's
// forced commit leaves one.
// PREVENTS: changes made over one configuration refused as a mix.
// MUTATION: remove the !pending check of joinedBaseline.
func TestSessionWithNothingPendingTakesNoPart(t *testing.T) {
	store, configPath := newAbsentStore(t)
	createConfig(t, store, configPath, bobConfig)
	line := "#alice @web %2026-01-01T00:00:00Z " + config.ChangeFileNewConfigToken + "\n"
	require.NoError(t, store.WriteFile(ChangePath(configPath, "alice"), []byte(line), 0o600))
	setDescription(t, secondAliceSession(t, store, configPath), "alice-value")
	require.Contains(t, readAliceChanges(t, store, configPath), config.ChangeFileNewConfigToken)

	ed := reopenCreatingEditor(t, store, configPath, 2*time.Minute)
	changes := readAliceChanges(t, store, configPath)
	assert.NotContains(t, changes, config.ChangeFileNewConfigToken)
	assert.NotContains(t, changes, config.ChangeFileMixedConfigToken)
	_, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Contains(t, readActive(t, store, configPath), "alice-value")
}

// VALIDATES: the resume of one named session joins the same way: with changes
// of its own over the created file the result is a mix, also after a reopen,
// and with none it takes the baseline of the resumed changes.
// PREVENTS: the second resume picking one of two baselines.
// MUTATION: pass earlier in place of sessions to recordJoinedBaseline in
// resume, and the case with own changes is refused as created.
func TestResumeSessionChangesJoinsTheBaseline(t *testing.T) {
	for _, saved := range []bool{false, true} {
		for _, own := range []bool{false, true} {
			name := map[bool]string{false: "unsaved", true: "saved"}[saved] + "/" +
				map[bool]string{false: "nothing pending", true: "own changes"}[own]
			t.Run(name, func(t *testing.T) {
				store, configPath := newAbsentStore(t)
				first := openCreatingEditor(t, store, configPath, "alice")
				setHost(t, first, "edge-one")
				if saved {
					require.NoError(t, first.SaveDraft())
				}
				createConfig(t, store, configPath, bobConfig)
				want := ErrConfigCreated
				ed := secondAliceSession(t, store, configPath)
				if own {
					setDescription(t, ed, "alice-value")
					want = ErrConfigMixed
				}
				require.NoError(t, ed.ResumeSessionChanges(first.SessionID()))

				_, err := ed.CommitSessionForce()
				require.ErrorIs(t, err, want)
				ed = reopenCreatingEditor(t, store, configPath, 2*time.Minute)
				_, err = ed.CommitSession()
				require.ErrorIs(t, err, want)
				assert.Contains(t, ed.WorkingContent(), "edge-one")
				assert.Equal(t, bobConfig, readActive(t, store, configPath))
			})
		}
	}
}

// VALIDATES: an editor that did not ask to create keeps the new-config line of
// the changes it resumes, over a save too, and its own edit beside them makes
// the mix. Its commit works as it always did, and leaves no line.
// PREVENTS: the fact being lost, or half told, when such an editor opens the
// changes between two that ask.
// MUTATION: make changeFileEmpty return true without its BaselineSessions check
// (the save removes the line with the file), or remove the baselineRequired
// case of markBaseline (the line stays new-config).
func TestEditorThatDidNotAskKeepsTheBaselineLine(t *testing.T) {
	store, configPath := newAbsentStore(t)
	first := openCreatingEditor(t, store, configPath, "alice")
	setHost(t, first, "edge-one")
	createConfig(t, store, configPath, bobConfig)

	ed, err := NewIsolatedEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	ed.SetSession(NewEditSessionAt("alice", "web", time.Now().Add(time.Minute)))
	require.NoError(t, ed.ResumeSession())
	assert.Contains(t, readAliceChanges(t, store, configPath), config.ChangeFileNewConfigToken)
	require.NoError(t, ed.SaveDraft())
	assert.Contains(t, readAliceChanges(t, store, configPath), config.ChangeFileNewConfigToken)

	setDescription(t, ed, "alice-value")
	changes := readAliceChanges(t, store, configPath)
	assert.Contains(t, changes, config.ChangeFileMixedConfigToken)
	assert.NotContains(t, changes, config.ChangeFileNewConfigToken)

	_, err = ed.CommitSession()
	require.NoError(t, err)
	active := readActive(t, store, configPath)
	assert.Contains(t, active, "edge-one")
	assert.Contains(t, active, "alice-value")
	requireNoAliceChanges(t, store, configPath)
}

// VALIDATES: after another operator's forced commit discarded every change of a
// session, and the notice showed it, the session's next change is made over the
// file as it is now, for changes made over no configuration and for a mix. The
// line of the old baseline is gone.
// PREVENTS: a commit refused as prepared when the configuration did not exist,
// for a change the operator made after seeing it.
// MUTATION: answer reloadSessionView in place of acceptCommittedView at the end
// of AckDiscardNotice.
func TestNoticeThatLeavesNothingPendingAcceptsTheFile(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(map[bool]string{false: "new-config", true: "mixed-config"}[mixed], func(t *testing.T) {
			store, configPath := newAbsentStore(t)
			var ed *Editor
			if mixed {
				leaveMixedSessions(t, store, configPath, false)
				ed = reopenCreatingEditor(t, store, configPath, 2*time.Minute)
				require.Contains(t, readAliceChanges(t, store, configPath), config.ChangeFileMixedConfigToken)
			} else {
				ed = openCreatingEditor(t, store, configPath, "alice")
				setHost(t, ed, "edge-one")
				require.Contains(t, readAliceChanges(t, store, configPath), config.ChangeFileNewConfigToken)
			}

			other := openCreatingEditor(t, store, configPath, "bob")
			setHost(t, other, "theirs")
			if mixed {
				setDescription(t, other, "bob-choice")
			}
			_, err := other.CommitSessionForce()
			require.NoError(t, err)

			require.NotEmpty(t, ed.TakeDiscardNotice())
			require.Empty(t, ed.PendingChanges(ed.SessionID()), "nothing of the session is left")
			requireNoAliceChanges(t, store, configPath)
			assert.Contains(t, ed.WorkingContent(), "theirs", "the view shows the new file")

			setDescription(t, ed, "alice-again")
			result, err := ed.CommitSession()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			active := readActive(t, store, configPath)
			assert.Contains(t, active, "alice-again")
			assert.Contains(t, active, "theirs")
		})
	}
}

var errChangeFileWrite = errors.New("change file write refused by the test store")

// failAfterDraftStore refuses to write a change file under a guard that has
// written the draft: the failure between the two writes of a resume.
type failAfterDraftStore struct {
	storage.Storage
	configPath string
}

func (s failAfterDraftStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return &failAfterDraftGuard{WriteGuard: guard, configPath: s.configPath}, nil
}

type failAfterDraftGuard struct {
	storage.WriteGuard
	configPath string
	draft      bool
}

func (g *failAfterDraftGuard) WriteFile(path string, data []byte, mode fs.FileMode) error {
	if path == DraftPath(g.configPath) {
		g.draft = true
	}
	if g.draft && path == ChangePath(g.configPath, "alice") {
		return errChangeFileWrite
	}
	return g.WriteGuard.WriteFile(path, data, mode)
}

// VALIDATES: when the resume of one session fails before the change-file write,
// the resumed changes stay with that session. A commit in the same editor is
// refused as a mix when it has changes of its own. Else it shows, applies and
// takes nothing, and once the resume completes the commit is refused by what
// the resumed changes were made over.
// PREVENTS: the open editor merging the resumed changes into a file created
// meanwhile, or losing them to a commit that had nothing to apply.
// MUTATION: set e.baseline at the end of resume, after the change-file write,
// in place of before the writes, and the case with own changes commits.
func TestCommitAfterAFailedResumeInTheSameEditor(t *testing.T) {
	for _, own := range []bool{false, true} {
		t.Run(map[bool]string{false: "nothing pending", true: "own changes"}[own], func(t *testing.T) {
			store, configPath := newAbsentStore(t)
			first := openCreatingEditor(t, store, configPath, "alice")
			setHost(t, first, "edge-one")
			require.NoError(t, first.SaveDraft())
			createConfig(t, store, configPath, bobConfig)

			ed := secondAliceSession(t, failAfterDraftStore{Storage: store, configPath: configPath}, configPath)
			if own {
				setDescription(t, ed, "alice-value")
				require.ErrorIs(t, ed.ResumeSessionChanges(first.SessionID()), errChangeFileWrite)

				_, err := ed.CommitSession()
				require.ErrorIs(t, err, ErrConfigMixed)
				assert.Equal(t, bobConfig, readActive(t, store, configPath))
				return
			}

			savedOf := func(session string) []config.SessionEntry {
				t.Helper()
				draft, err := ed.readSavedDraft(store)
				require.NoError(t, err)
				return draft.meta.SessionEntries(ed.schema, session)
			}
			before := savedOf(first.SessionID())
			require.Len(t, before, 1)
			require.Equal(t, "edge-one", before[0].Entry.Value)

			require.ErrorIs(t, ed.ResumeSessionChanges(first.SessionID()), errChangeFileWrite)
			assert.NotContains(t, ed.WorkingContent(), "edge-one", "the screen does not show what did not move")
			result, err := ed.CommitSession()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			require.Zero(t, result.Applied, "the commit has nothing to apply")
			assert.Equal(t, bobConfig, readActive(t, store, configPath))
			assert.Equal(t, before, savedOf(first.SessionID()), "the change stays pending under its session")
			assert.Empty(t, savedOf(ed.SessionID()))

			ed.store = store
			require.NoError(t, ed.ResumeSessionChanges(first.SessionID()))
			assert.Contains(t, ed.WorkingContent(), "edge-one")
			_, err = ed.CommitSession()
			require.ErrorIs(t, err, ErrConfigCreated)
			assert.Equal(t, bobConfig, readActive(t, store, configPath))
		})
	}
}

// VALIDATES: a resume that fails after it moved the saved changes to the new
// session, and before it wrote the change file, does not lose what they were
// made over. Both resumes.
// PREVENTS: the next resume reading them as made over an existing file.
// MUTATION: remove the write from recordJoinedBaseline.
func TestFailedResumeKeepsTheBaseline(t *testing.T) {
	resumes := []struct {
		name   string
		resume func(ed *Editor, old string) error
	}{
		{"every session", func(ed *Editor, _ string) error { return ed.ResumeSession() }},
		{"one session", func(ed *Editor, old string) error { return ed.ResumeSessionChanges(old) }},
	}
	for _, resume := range resumes {
		t.Run(resume.name, func(t *testing.T) {
			store, configPath := newAbsentStore(t)
			first := openCreatingEditor(t, store, configPath, "alice")
			setHost(t, first, "edge-one")
			require.NoError(t, first.SaveDraft())
			createConfig(t, store, configPath, bobConfig)

			failing := failAfterDraftStore{Storage: store, configPath: configPath}
			ed := secondAliceSession(t, failing, configPath)
			require.ErrorIs(t, resume.resume(ed, first.SessionID()), errChangeFileWrite)

			ed = reopenCreatingEditor(t, store, configPath, 2*time.Minute)
			assert.Contains(t, ed.WorkingContent(), "edge-one")
			_, err := ed.CommitSession()
			require.ErrorIs(t, err, ErrConfigCreated)
		})
	}
}
