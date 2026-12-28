// Design: docs/architecture/config/change-file-structural-ops.md -- a resume that stopped at one of its writes
// Related: editor_resume.go -- resume, and the order of its writes
// Related: editor_resume_merge_test.go -- what a resume that finishes gives

package cli

import (
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

var errResumeStopped = errors.New("write refused by the test store")

// resumeStopStore refuses write number stop, and every one after it. It counts
// the writes and the removals that counts accepts, or all of them. Zero refuses
// none.
type resumeStopStore struct {
	storage.Storage
	stop   int
	counts func(path string) bool
	writes int
}

func (s *resumeStopStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return &resumeStopGuard{WriteGuard: guard, store: s}, nil
}

func (s *resumeStopStore) next(path string) error {
	if s.counts != nil && !s.counts(path) {
		return nil
	}
	s.writes++
	if s.stop != 0 && s.writes >= s.stop {
		return errResumeStopped
	}
	return nil
}

type resumeStopGuard struct {
	storage.WriteGuard
	store *resumeStopStore
}

func (g *resumeStopGuard) WriteFile(path string, data []byte, mode fs.FileMode) error {
	if err := g.store.next(path); err != nil {
		return err
	}
	return g.WriteGuard.WriteFile(path, data, mode)
}

func (g *resumeStopGuard) Remove(path string) error {
	if err := g.store.next(path); err != nil {
		return err
	}
	return g.WriteGuard.Remove(path)
}

// resumeTestStore answers a store with the seed of the replay tests.
func resumeTestStore(t *testing.T) (storage.Storage, string) {
	t.Helper()
	configPath := writeTestConfig(t, savedReplaySeed)
	return newTestTreeStore(t, configPath), configPath
}

// resumeAt opens the session of thomas that started at hour.
func resumeAt(t *testing.T, store storage.Storage, configPath string, hour int) *Editor {
	t.Helper()
	return resumeSessionEditor(t, store, configPath, "thomas", resumeEarlierStart.Add(time.Duration(hour)*time.Hour))
}

// resumeOffered takes over what the editor offers, as `resume session all` does.
func resumeOffered(ed *Editor) error {
	return ed.ResumeSessionChanges(ed.ResumableSessions()...)
}

var resumeSessionStart = regexp.MustCompile(`%\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z`)

// resumeLines answers the lines of a stored file, sorted and without the start
// of any session. joined holds the `# ze-joined` lines, and lines the rest.
func resumeLines(t *testing.T, ed *Editor, path string) (lines, joined []string) {
	t.Helper()
	data, err := ed.store.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	require.NoError(t, err)
	for line := range strings.SplitSeq(resumeSessionStart.ReplaceAllString(string(data), "%start"), "\n") {
		if strings.HasPrefix(line, "# ze-joined ") {
			joined = append(joined, line)
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	slices.Sort(lines)
	slices.Sort(joined)
	return lines, joined
}

// resumeNotices answers every text about a replaced value in the notice log.
func resumeNotices(t *testing.T, ed *Editor) []string {
	t.Helper()
	data, err := ed.store.ReadFile(DiscardNoticePath(ed.originalPath, ed.session.User))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	require.NoError(t, err)
	var texts []string
	lines := parseDiscardNotice(data)
	for i := range lines {
		replaced, resumed := lines[i].replaced()
		require.True(t, resumed, "only a resume wrote here")
		texts = append(texts, replaced...)
	}
	return texts
}

// resumeOutcome is what an account has pending after a resume, and after the
// save that follows it.
type resumeOutcome struct {
	unsaved []string // The change file before the save.
	draft   []string
	file    []string
	joined  []string
	notices []string
	leaves  draftMarkerWant
}

func resumeOutcomeOf(t *testing.T, ed *Editor) *resumeOutcome {
	t.Helper()
	got := &resumeOutcome{}
	got.unsaved, _ = resumeLines(t, ed, ChangePath(ed.originalPath, ed.session.User))
	_, got.joined = resumeLines(t, ed, DraftPath(ed.originalPath))
	got.notices = resumeNotices(t, ed)
	assert.Empty(t, ed.ResumableSessions(), "one session has everything")
	require.NoError(t, ed.SaveDraft())
	got.draft, _ = resumeLines(t, ed, DraftPath(ed.originalPath))
	got.file, _ = resumeLines(t, ed, ChangePath(ed.originalPath, ed.session.User))
	got.leaves = draftRebuildLeaves(t, ed, draftMarkerSaved(t, ed))
	return got
}

// resumeCase is what the sessions of thomas have pending before a resume.
type resumeCase struct {
	name string
	// edit makes the changes. open opens the session that started at an hour. It
	// answers the session that resumes the others.
	edit func(t *testing.T, open func(hour int) *Editor) *Editor
	want draftMarkerWant
	// joined are the settings under a name that another session removes.
	joined []string
	// replaced is how many values the notice names.
	replaced int
	// writes is how many writes an undisturbed resume makes.
	writes int
}

func resumeCases() []resumeCase {
	sibling, target := savedReuseDummy("sibling"), savedReuseDummy("target")
	return []resumeCase{
		{
			name: "settings, and a session that started later",
			edit: func(t *testing.T, open func(int) *Editor) *Editor {
				t.Helper()
				older := open(1)
				draftRebuildSet(t, older, "sibling", "mtu", "1400")
				draftMarkerSave(t, older, 1)
				draftRebuildSet(t, older, "sibling", "mtu", "1401")
				draftRebuildSet(t, older, "target", "mtu", "1450")
				current := open(2)
				draftRebuildSet(t, current, "sibling", "description", "second")
				draftMarkerSave(t, current, 1)
				draftRebuildSet(t, current, "sibling", "mtu", "1500")
				later := open(3)
				draftRebuildSet(t, later, "sibling", "description", "third")
				require.NoError(t, later.DeleteValue(target, "mtu"))
				return current
			},
			want:     draftMarkerWant{"sibling": {"description": "third", "mtu": "1500"}, "target": {"description": "original"}},
			replaced: 3,
			writes:   5,
		},
		{
			name: "rename, and a delete typed in a later session",
			edit: func(t *testing.T, open func(int) *Editor) *Editor {
				t.Helper()
				older := open(1)
				draftRebuildSet(t, older, "target", "mtu", "1450")
				draftMarkerSave(t, older, 1)
				savedReuseMove(t, older, "rename", "target", "moved")
				current := open(2)
				draftRebuildSet(t, current, "target", "mtu", "1460")
				draftMarkerSave(t, current, 1)
				later := open(3)
				require.NoError(t, later.DeleteByPath(sibling))
				draftRebuildSet(t, later, "sibling", "mtu", "1310")
				return current
			},
			want: draftMarkerWant{
				"moved": {"description": "original", "mtu": "1450"}, "target": {"mtu": "1460"}, "sibling": {"mtu": "1310"},
			},
			joined: []string{"interface dummy target mtu"},
			writes: 4,
		},
		{
			name: "equal operations",
			edit: func(t *testing.T, open func(int) *Editor) *Editor {
				t.Helper()
				older := open(1)
				require.NoError(t, older.DeleteByPath(target))
				draftRebuildSet(t, older, "target", "mtu", "1500")
				draftMarkerSave(t, older, 1)
				require.NoError(t, older.DeleteByPath(target))
				draftRebuildSet(t, older, "target", "description", "again")
				current := open(2)
				require.NoError(t, current.DeleteByPath(target))
				draftRebuildSet(t, current, "target", "mtu", "1600")
				return current
			},
			want:   draftMarkerWant{"sibling": draftRebuildSibling(), "target": {"description": "again", "mtu": "1600"}},
			joined: []string{"interface dummy target description", "interface dummy target mtu"},
			writes: 3,
		},
		{
			name: "saved delete and set of one entry",
			edit: func(t *testing.T, open func(int) *Editor) *Editor {
				t.Helper()
				older := open(1)
				require.NoError(t, older.DeleteByPath(sibling))
				draftRebuildSet(t, older, "sibling", "mtu", "1310")
				draftMarkerSave(t, older, 1)
				current := open(2)
				draftRebuildSet(t, current, "sibling", "description", "mine")
				return current
			},
			want:   draftMarkerWant{"sibling": {"description": "mine", "mtu": "1310"}, "target": draftRebuildTarget()},
			joined: []string{"interface dummy sibling description"},
			writes: 3,
		},
		{
			name: "resumed by a session with no change",
			edit: func(t *testing.T, open func(int) *Editor) *Editor {
				t.Helper()
				savedReuseMove(t, open(1), "rename", "target", "moved")
				draftRebuildSet(t, open(2), "target", "mtu", "1500")
				return open(3)
			},
			want: draftMarkerWant{
				"sibling": draftRebuildSibling(), "moved": draftRebuildTarget(), "target": {"mtu": "1500"},
			},
			joined: []string{"interface dummy target mtu"},
			writes: 3,
		},
	}
}

// resumeJoinedLines answers the lines of the record for settings, as
// resumeLines answers them.
func resumeJoinedLines(settings []string) []string {
	var lines []string
	for _, setting := range settings {
		lines = append(lines, "# ze-joined thomas@ssh%start "+setting)
	}
	return lines
}

// TestResumeUnfinished stops a resume at each of its writes in turn, and then
// resumes again: in the same login or in a later one, at once or after a save.
//
// VALIDATES: AC-42, A-11: the changes that are then pending are those of a
// resume that nothing stopped. Each delete and rename acts once, each setting
// keeps its value, and what was not saved is still not saved. AC-17: each value
// that was replaced is named, and is in the notice log once. The `# ze-joined`
// line of each setting is there once.
// PREVENTS: an operation that a repeat takes for a new one, a value lost
// between two files, and a value replaced without a word.
//
// A joined line can be there for one setting more than after a clean resume: a
// save in between, or the last write, hides which session typed the delete, so
// the commit asks once more. It is never there for one less.
func TestResumeUnfinished(t *testing.T) {
	cases := resumeCases()
	for i := range cases {
		tc := &cases[i]
		t.Run(tc.name, func(t *testing.T) {
			run := func(t *testing.T, stop int, saves, sameLogin bool) (got *resumeOutcome, stopped bool, writes int) {
				t.Helper()
				store, configPath := resumeTestStore(t)
				open := func(hour int) *Editor { return resumeAt(t, store, configPath, hour) }
				ed := tc.edit(t, open)
				stopping := &resumeStopStore{Storage: store, stop: stop}
				ed.store = stopping
				err := resumeOffered(ed)
				ed.store = store
				if err == nil {
					return resumeOutcomeOf(t, ed), false, stopping.writes
				}
				require.ErrorIs(t, err, errResumeStopped)
				if saves {
					require.NoError(t, ed.SaveDraft())
				}
				if sameLogin {
					require.NoError(t, resumeOffered(ed))
				} else {
					ed = open(4)
					require.NoError(t, ed.ResumeSession())
				}
				return resumeOutcomeOf(t, ed), true, stopping.writes
			}

			clean, stopped, writes := run(t, 0, false, false)
			require.False(t, stopped)
			require.Equal(t, tc.writes, writes)
			require.Equal(t, tc.want, clean.leaves)
			require.Equal(t, resumeJoinedLines(tc.joined), clean.joined)
			require.Len(t, clean.notices, tc.replaced)

			for _, again := range []struct {
				name             string
				saves, sameLogin bool
			}{
				{"same login", false, true},
				{"later login", false, false},
				{"save, then same login", true, true},
				{"save, then later login", true, false},
			} {
				t.Run(again.name, func(t *testing.T) {
					for stop := 1; stop <= writes; stop++ {
						got, stopped, _ := run(t, stop, again.saves, again.sameLogin)
						require.True(t, stopped, "write %d", stop)
						assert.Equal(t, clean.leaves, got.leaves, "stopped at write %d", stop)
						assert.Equal(t, clean.draft, got.draft, "stopped at write %d", stop)
						assert.Equal(t, clean.file, got.file, "stopped at write %d", stop)
						if !again.saves {
							assert.Equal(t, clean.unsaved, got.unsaved, "stopped at write %d: what is not saved", stop)
						}
						for _, line := range clean.joined {
							assert.Contains(t, got.joined, line, "stopped at write %d", stop)
						}
						assert.Len(t, slices.Compact(slices.Clone(got.joined)), len(got.joined), "stopped at write %d: a line twice", stop)
						for _, text := range clean.notices {
							assert.Contains(t, got.notices, text, "stopped at write %d", stop)
						}
						named := slices.Sorted(slices.Values(got.notices))
						assert.Len(t, slices.Compact(named), len(got.notices), "stopped at write %d: a value named twice", stop)
					}
				})
			}
		})
	}
}

// TestResumeAfterStoppedResumeAsksNothingOfOneSession has one session delete an
// entry and set a leaf in it, stops the resume of a second login between the
// change file and the draft, and resumes in a third.
//
// VALIDATES: the two files name different sessions for the deletion then, and
// the leaf still gets no `# ze-joined` line: one session typed both.
// PREVENTS: a deletion that counts as typed by the login whose resume stopped,
// so the commit asks about a setting nobody else touched.
func TestResumeAfterStoppedResumeAsksNothingOfOneSession(t *testing.T) {
	store, configPath := resumeTestStore(t)
	first := resumeAt(t, store, configPath, 1)
	require.NoError(t, first.DeleteByPath(savedReuseDummy("sibling")))
	draftRebuildSet(t, first, "sibling", "mtu", "1310")
	draftMarkerSave(t, first, 1)

	second := resumeAt(t, store, configPath, 2)
	second.store = &resumeStopStore{Storage: store, stop: 2, counts: func(path string) bool { return path == DraftPath(configPath) }}
	require.ErrorIs(t, second.ResumeSession(), errResumeStopped)
	second.store = store

	guard, err := store.AcquireLock(configPath)
	require.NoError(t, err)
	_, _, filed, err := second.readChangeFile(guard, ChangePath(configPath, "thomas"))
	require.NoError(t, err)
	saved, err := second.readSavedDraft(guard)
	require.NoError(t, err)
	require.NoError(t, guard.Release())
	require.Len(t, filed, 1)
	require.Len(t, saved.record.Held, 1)
	require.Equal(t, second.session.ID, filed[0].SessionKey())
	require.Equal(t, first.session.ID, saved.record.Held[0].SessionKey())

	third := resumeAt(t, store, configPath, 3)
	require.NoError(t, third.ResumeSession())
	_, joined := resumeLines(t, third, DraftPath(configPath))
	assert.Empty(t, joined)
	draftRebuildRequire(t, third, draftMarkerWant{"sibling": {"mtu": "1310"}, "target": draftRebuildTarget()})
}

// resumeChangeFileBaseline answers what the change file of alice says of
// session.
func resumeChangeFileBaseline(t *testing.T, ed *Editor, session string) config.ChangeBaseline {
	t.Helper()
	guard, err := ed.store.AcquireLock(ed.originalPath)
	require.NoError(t, err)
	_, meta, _, err := ed.readChangeFile(guard, ChangePath(ed.originalPath, "alice"))
	require.NoError(t, err)
	require.NoError(t, guard.Release())
	return meta.Baseline(session)
}

// TestResumeUnfinishedKeepsTheBaseline stops the resume of a change made over
// no configuration at its last write, after another account created one. The
// change file no longer has the line of the first session then, and a commit
// with nothing to apply takes out the line of the second.
//
// VALIDATES: the commit after the stop publishes nothing. Once the resume is
// repeated, in the same login or a later one, the commit is refused, because the
// configuration was created meanwhile. The file is untouched each time.
// PREVENTS: a saved change that forgets it was made over no configuration, and
// joins the file of somebody else.
func TestResumeUnfinishedKeepsTheBaseline(t *testing.T) {
	setting := func(t *testing.T, ed *Editor) {
		t.Helper()
		setHost(t, ed, "edge-one")
	}
	create := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.CreateEntry(savedReuseDummy("edge-one")))
	}
	for _, tc := range []struct {
		name  string
		edit  func(*testing.T, *Editor)
		saved bool
		// moved says that the change file has the change under the new session
		// before the stop, so the first commit is refused already.
		moved bool
	}{
		{"saved setting", setting, true, false},
		{"saved operation", create, true, true},
		{"unsaved operation", create, false, true},
	} {
		for _, sameLogin := range []bool{true, false} {
			t.Run(tc.name+map[bool]string{true: "/same login", false: "/later login"}[sameLogin], func(t *testing.T) {
				store, configPath := newAbsentStore(t)
				first := openCreatingEditor(t, store, configPath, "alice")
				tc.edit(t, first)
				if tc.saved {
					require.NoError(t, first.SaveDraft())
				}
				createConfig(t, store, configPath, bobConfig)

				ed := secondAliceSession(t, store, configPath)
				ed.store = &resumeStopStore{Storage: store, stop: 2, counts: func(path string) bool { return path == DraftPath(configPath) }}
				require.ErrorIs(t, ed.ResumeSession(), errResumeStopped)
				ed.store = store
				require.Equal(t, config.ChangeBaselineExisting, resumeChangeFileBaseline(t, ed, first.SessionID()),
					"the line of the first session is gone")

				result, err := ed.CommitSession()
				if tc.moved {
					require.ErrorIs(t, err, ErrConfigCreated)
				} else {
					require.NoError(t, err)
					require.Zero(t, result.Applied)
				}
				require.Equal(t, bobConfig, readActive(t, store, configPath))

				if sameLogin {
					require.NoError(t, ed.ResumeSession())
				} else {
					ed = reopenCreatingEditor(t, store, configPath, 2*time.Minute)
				}
				assert.Contains(t, ed.WorkingContent(), "edge-one")
				_, err = ed.CommitSession()
				require.ErrorIs(t, err, ErrConfigCreated)
				assert.Equal(t, bobConfig, readActive(t, store, configPath))
			})
		}
	}
}

// resumeOrder answers the names of the dummy interfaces in the order of tree.
func resumeOrder(tree *config.Tree) []string {
	var names []string
	for _, entry := range tree.GetContainer("interface").GetListOrdered("dummy") {
		names = append(names, entry.Key)
	}
	return names
}

// TestReopenedSessionKeepsTypedOrder adds entries that the alphabet orders
// otherwise, and reopens the session with none, one or all of them saved.
//
// VALIDATES: the entries stand in the order they were typed, on the screen, in
// the saved draft and in what is committed.
// PREVENTS: a reconnection that sorts the entries of a list, where the order of
// firewall rules decides which one applies.
func TestReopenedSessionKeepsTypedOrder(t *testing.T) {
	typed := []string{"zulu", "mike", "alpha"}
	for saved := range len(typed) + 1 {
		t.Run(strconv.Itoa(saved)+" saved", func(t *testing.T) {
			store, configPath := resumeTestStore(t)
			first := resumeAt(t, store, configPath, 1)
			for i, name := range typed {
				draftRebuildSet(t, first, name, "mtu", "1310")
				if i+1 == saved {
					draftMarkerSave(t, first, 1)
				}
			}
			want := resumeOrder(first.Tree())
			require.Equal(t, typed, want[len(want)-len(typed):])

			second := resumeAt(t, store, configPath, 2)
			require.NoError(t, second.ResumeSession())
			assert.Equal(t, want, resumeOrder(second.Tree()), "screen")
			draftMarkerSave(t, second, 1)
			assert.Equal(t, want, resumeOrder(draftMarkerSaved(t, second)), "draft")
			result, err := second.CommitSession()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			assert.Equal(t, want, resumeOrder(committedLoadTree(t, second, configPath)), "committed")
		})
	}
}
