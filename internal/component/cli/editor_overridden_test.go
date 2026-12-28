// Design: docs/architecture/config/change-file-structural-ops.md -- what a forced commit took, until its owner was told
// Related: editor_overridden.go -- writes the lines, and finishes what they say
// Related: editor_overridden_readers_test.go -- who still sees a taken change, and which change a line is
// Related: editor_commit_note_test.go -- noteStopStore, and the commits that stop

package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	overriddenOwner  = "marie"
	overriddenOther  = "bob"
	overriddenLeaf   = "router-id"
	overriddenPath   = "bgp router-id"
	overriddenThird  = "7.7.7.7"
	overriddenUntold = "was not discarded yet, of "
	// overriddenStored is the kind of store that the daemon commits in.
	overriddenStored = "versioned"
)

// overriddenCase is a store in which marie has a pending router id of
// noteSecondRouter and an unsaved change of another entry, and thomas a router
// id of noteFirstRouter that he has not saved.
type overriddenCase struct {
	store         storage.Storage
	stopping      *resumeStopStore
	configPath    string
	marie, thomas *Editor
}

func overriddenStart(t *testing.T, kind string, saved bool) *overriddenCase {
	t.Helper()
	c := &overriddenCase{}
	c.store, c.stopping, c.configPath = noteStopStore(t, kind)
	c.marie = c.login(t, overriddenOwner, 1)
	require.NoError(t, noteSetRouter(c.marie, noteSecondRouter))
	if saved {
		require.NoError(t, c.marie.SaveDraft())
	}
	draftRebuildSet(t, c.marie, "target", "mtu", "1500")
	c.thomas = c.login(t, "thomas", 2) // It opens on what marie saved.
	require.NoError(t, noteSetRouter(c.thomas, noteFirstRouter))
	return c
}

// login opens the session of user that started at hour.
func (c *overriddenCase) login(t *testing.T, user string, hour int) *Editor {
	t.Helper()
	return resumeSessionEditor(t, c.store, c.configPath, user, resumeEarlierStart.Add(time.Duration(hour)*time.Hour))
}

// stopAt refuses write number write of path, and every later one of it.
func (c *overriddenCase) stopAt(path string, write int) {
	c.stopping.counts = func(written string) bool { return written == path }
	c.stopping.writes, c.stopping.stop = 0, write
}

func (c *overriddenCase) goOn() { c.stopping.stop = 0 }

// record answers what the draft says about itself.
func (c *overriddenCase) record(t *testing.T) *config.DraftRecord {
	t.Helper()
	saved, err := c.marie.readSavedDraft(c.store)
	require.NoError(t, err)
	return saved.record
}

func (c *overriddenCase) draft(t *testing.T) string {
	t.Helper()
	return noteStored(t, c.store, DraftPath(c.configPath))
}

func (c *overriddenCase) changeFile(t *testing.T) string {
	t.Helper()
	return noteStored(t, c.store, ChangePath(c.configPath, overriddenOwner))
}

// notices answers the paths that user was told of, one for each notice.
func (c *overriddenCase) notices(t *testing.T, user string) []string {
	t.Helper()
	var paths []string
	for _, line := range parseDiscardNotice([]byte(noteStored(t, c.store, DiscardNoticePath(c.configPath, user)))) {
		paths = append(paths, line.path)
	}
	return paths
}

// overriddenRouters answers the router ids that the session of ed has pending.
func overriddenRouters(ed *Editor) []string {
	var values []string
	for _, change := range ed.PendingChanges(ed.session.ID) {
		if change.Path == overriddenPath {
			values = append(values, change.Value)
		}
	}
	return values
}

// overriddenForce commits ed with force, and answers what it warned of. A staged
// commit is published by the daemon, which then answers.
func overriddenForce(t *testing.T, ed *Editor, staged bool) string {
	t.Helper()
	if !staged {
		result, err := ed.CommitSessionForce()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts)
		return strings.Join(result.Warnings, "\n")
	}
	content := overriddenStage(t, ed)
	notePublish(t, ed)
	if err := ed.MarkCommittedContent(content); err != nil {
		return err.Error()
	}
	return ""
}

// overriddenStage stages a forced commit of ed, and answers the staged text.
func overriddenStage(t *testing.T, ed *Editor) string {
	t.Helper()
	result, content, err := ed.CommitSessionCandidateForce(time.Now())
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	require.Empty(t, result.Warnings)
	return content
}

// overriddenStop publishes a forced commit of ed, and ze stops before the
// session hears of it.
func overriddenStop(t *testing.T, ed *Editor) {
	t.Helper()
	overriddenStage(t, ed)
	notePublish(t, ed)
	require.Equal(t, noteHappened, noteStateNow(ed, ed.session.ID))
}

// requireGone checks that no file holds the router id of marie any more, that
// nothing is left to finish, and that ed, a session of hers, is told once.
func (c *overriddenCase) requireGone(t *testing.T, ed *Editor) {
	t.Helper()
	assert.Empty(t, overriddenRouters(ed))
	assert.NotContains(t, c.changeFile(t), noteSecondRouter)
	assert.NotContains(t, c.draft(t), noteSecondRouter)
	assert.False(t, config.MayHoldOverriddenChange([]byte(c.draft(t))), "marie is told, so the line goes")
	assert.Equal(t, []string{overriddenPath}, c.notices(t, overriddenOwner))
	notice := ed.TakeDiscardNotice()
	assert.Contains(t, notice, "Your change at "+overriddenPath+" was discarded by ")
	assert.NotContains(t, notice, "could not reload")
	assert.Empty(t, ed.TakeDiscardNotice(), "once")
}

// TestOverriddenFinishedLater fails one write of a forced commit, or stops ze
// after the publication, and then lets the colleague act.
//
// VALIDATES: AC-51, AC-32: the commit applies, and warns by the name of the
// colleague. Whatever marie then does first, her change goes before it, she is
// told once, her other change is kept, and her commit leaves the router id of
// thomas.
// PREVENTS: a discarded change that comes back with the next commit of its
// owner, and undoes the forced one without anybody being told.
func TestOverriddenFinishedLater(t *testing.T) {
	const stopped = "ze stopped"
	failures := []struct {
		name string
		path func(configPath string) string
		at   int
	}{
		{"change file", func(configPath string) string { return ChangePath(configPath, overriddenOwner) }, 1},
		{"notice", func(configPath string) string { return DiscardNoticePath(configPath, overriddenOwner) }, 1},
		// After the save of thomas, and the note of his commit.
		{"draft", DraftPath, 3},
		{stopped, nil, 0},
	}
	actions := []struct {
		name string
		act  func(*testing.T, *overriddenCase) *Editor
	}{
		{"edit", func(t *testing.T, c *overriddenCase) *Editor {
			t.Helper()
			draftRebuildSet(t, c.marie, "sibling", "mtu", "1600")
			return c.marie
		}},
		{"save", func(t *testing.T, c *overriddenCase) *Editor {
			t.Helper()
			require.NoError(t, c.marie.SaveDraft())
			return c.marie
		}},
		{"commit", func(t *testing.T, c *overriddenCase) *Editor {
			t.Helper()
			result, err := c.marie.CommitSession()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			assert.Equal(t, 1, result.Applied, "her other change alone")
			return c.marie
		}},
		{"discard of the path", func(t *testing.T, c *overriddenCase) *Editor {
			t.Helper()
			require.NoError(t, c.marie.DiscardSessionPath([]string{"bgp", overriddenLeaf}))
			return c.marie
		}},
		{"resume", func(t *testing.T, c *overriddenCase) *Editor {
			t.Helper()
			later := c.login(t, overriddenOwner, 5)
			require.NoError(t, later.ResumeSession())
			return later
		}},
	}
	for _, failure := range failures {
		for _, staged := range []bool{false, true} {
			if failure.name == stopped && !staged {
				continue // A direct commit stops as one with a refused draft write does.
			}
			for _, saved := range []bool{false, true} {
				if failure.name == "change file" && saved {
					continue // Nothing of the change is in that file.
				}
				for _, action := range actions {
					name := failure.name + map[bool]string{false: "/direct", true: "/staged"}[staged] +
						map[bool]string{false: "/unsaved/", true: "/saved/"}[saved] + action.name
					t.Run(name, func(t *testing.T) {
						c := overriddenStart(t, map[bool]string{false: "file", true: overriddenStored}[staged], saved)
						if failure.name == stopped {
							overriddenStop(t, c.thomas)
						} else {
							c.stopAt(failure.path(c.configPath), failure.at)
							warned := overriddenForce(t, c.thomas, staged)
							c.goOn()
							assert.Contains(t, warned, "commit applied")
							assert.Contains(t, warned, overriddenUntold+overriddenOwner+"\n")
						}
						require.True(t, config.MayHoldOverriddenChange([]byte(c.draft(t))))

						marie := action.act(t, c)
						c.requireGone(t, marie)

						if action.name != "commit" {
							result, err := marie.CommitSession()
							require.NoError(t, err)
							require.Empty(t, result.Conflicts)
						}
						sibling := draftRebuildSibling()
						if action.name == "edit" {
							sibling["mtu"] = "1600"
						}
						noteRequireCommitted(t, marie, draftMarkerWant{
							"sibling": sibling, "target": {"description": "original", "mtu": "1500"},
						}, noteFirstRouter)
					})
				}
			}
		}
	}
}

// TestOverriddenWrittenWithTheNote stops a forced commit at the draft write
// before the publication and at the one after it.
//
// VALIDATES: AC-51: the draft names what the commit takes, and who takes it,
// before anything is published. When that write is refused nothing is published,
// and marie keeps her change.
// PREVENTS: a published commit that nobody can finish, because it stopped before
// it said what it took.
func TestOverriddenWrittenWithTheNote(t *testing.T) {
	requireLine := func(t *testing.T, c *overriddenCase) {
		t.Helper()
		record := c.record(t)
		_, noted := record.NoteOf(c.thomas.session.ID)
		assert.True(t, noted)
		lines := record.OverriddenBy(c.thomas.session.ID)
		require.Len(t, lines, 1)
		require.Len(t, record.Overridden, 1)
		assert.Equal(t, c.marie.session.ID, lines[0].Owner())
		assert.Contains(t, lines[0].Line(), "set bgp router-id "+noteSecondRouter)
	}
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsaved", true: "saved"}[saved], func(t *testing.T) {
			t.Run("direct", func(t *testing.T) {
				c := overriddenStart(t, "file", saved)
				c.stopAt(DraftPath(c.configPath), 3)
				overriddenForce(t, c.thomas, false)
				requireLine(t, c)
			})
			t.Run("staged", func(t *testing.T) {
				c := overriddenStart(t, overriddenStored, saved)
				overriddenStage(t, c.thomas)
				requireLine(t, c)
				assert.Equal(t, []string{noteSecondRouter}, overriddenRouters(c.marie), "nothing is taken while the commit runs")
			})
			t.Run("refused", func(t *testing.T) {
				c := overriddenStart(t, "file", saved)
				c.stopAt(DraftPath(c.configPath), 2)
				_, err := c.thomas.CommitSessionForce()
				c.goOn()
				require.ErrorIs(t, err, errResumeStopped)
				assert.ErrorContains(t, err, "the commit was not applied")
				noteRequireCommitted(t, c.thomas, noteUnswapped(), noteSeedRouter)
				assert.Empty(t, c.record(t).Overridden)
				assert.Equal(t, []string{noteSecondRouter}, overriddenRouters(c.marie))
				assert.Empty(t, c.notices(t, overriddenOwner))
			})
		})
	}
}

// TestOverriddenTakesASettingWithItsRename forces a commit over a rename, below
// whose new name the colleague set a value.
//
// VALIDATES: AC-51: each change that goes has its line, the setting that only
// the rename gave a place included, and both go when the owner returns.
// PREVENTS: a setting under a name that no longer exists, left in the change
// file, which the next commit of its owner would create an entry for.
func TestOverriddenTakesASettingWithItsRename(t *testing.T) {
	c := &overriddenCase{}
	c.store, c.stopping, c.configPath = noteStopStore(t, overriddenStored)
	c.marie, c.thomas = c.login(t, overriddenOwner, 1), c.login(t, "thomas", 2)
	savedReuseMove(t, c.marie, "rename", "target", "moved")
	draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
	draftRebuildSet(t, c.thomas, "target", "mtu", "1450")

	overriddenStop(t, c.thomas)
	lines := c.record(t).OverriddenBy(c.thomas.session.ID)
	require.Len(t, lines, 2)
	texts := lines[0].Line() + "\n" + lines[1].Line()
	assert.Contains(t, texts, "rename ")
	assert.Contains(t, texts, "set interface dummy moved mtu 1500")

	require.NoError(t, noteSetRouter(c.marie, overriddenThird))
	assert.Equal(t, []string{"set " + overriddenPath}, pendingKinds(c.marie, c.marie.session.ID))
	assert.NotContains(t, c.changeFile(t), "moved")
	assert.NotEmpty(t, c.marie.TakeDiscardNotice())
	result, err := c.marie.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	noteRequireCommitted(t, c.marie, draftMarkerWant{
		"sibling": draftRebuildSibling(), "target": {"description": "original", "mtu": "1450"},
	}, overriddenThird)
}

// TestOverriddenOfARefusedCommit has the daemon refuse a forced commit, once by
// itself and once over an earlier one that nobody can tell the end of.
//
// VALIDATES: AC-51, AC-41: a refused commit takes nothing: its lines go with
// its note, and marie keeps her change and hears nothing. The lines and the note
// of the earlier commit come back.
// PREVENTS: a change taken by a commit that never applied, and an unfinished
// commit that forgets what it was taking.
func TestOverriddenOfARefusedCommit(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsaved", true: "saved"}[saved], func(t *testing.T) {
			c := overriddenStart(t, overriddenStored, saved)
			requireKept := func(t *testing.T) {
				t.Helper()
				assert.Equal(t, []string{noteSecondRouter}, overriddenRouters(c.marie))
				assert.Empty(t, c.notices(t, overriddenOwner))
				noteRequireCommitted(t, c.thomas, noteUnswapped(), noteSeedRouter)
			}

			overriddenStage(t, c.thomas)
			_, err := c.thomas.SettleFailedCommit(errDaemonRefused)
			require.ErrorIs(t, err, errDaemonRefused)
			assert.Empty(t, c.record(t).Overridden)
			assert.Equal(t, noteNone, noteStateNow(c.thomas, c.thomas.session.ID))
			requireKept(t)

			overriddenStage(t, c.thomas)
			require.NoError(t, storage.ClearCandidate(c.store, c.configPath), "ze starts again")
			require.Equal(t, noteNeither, noteStateNow(c.thomas, c.thomas.session.ID))
			earlier := c.record(t).Overridden
			require.Len(t, earlier, 1)

			overriddenStage(t, c.thomas)
			_, err = c.thomas.SettleFailedCommit(errDaemonRefused)
			require.ErrorIs(t, err, errDaemonRefused)
			assert.Equal(t, noteNeither, noteStateNow(c.thomas, c.thomas.session.ID))
			now := c.record(t).Overridden
			require.Len(t, now, 1)
			assert.Equal(t, earlier[0].Line(), now[0].Line())
			committer, named := now[0].Committer()
			assert.True(t, named)
			assert.Equal(t, c.thomas.session.ID, committer)
			requireKept(t)
		})
	}
}

// TestOverriddenCommitterReturnsFirst has the operator who forced go on before
// the colleague does.
//
// VALIDATES: AC-51: the cleanup of the commit takes its note, and the line stays
// as done. The change file of the colleague is not touched, and she still
// finishes the discard and is told once.
// PREVENTS: a line that goes with the note of its commit, so that the colleague's
// change comes back and she never hears of it.
func TestOverriddenCommitterReturnsFirst(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		for _, saved := range []bool{false, true} {
			name := map[bool]string{false: "draft refused", true: "ze stopped"}[stopped] +
				map[bool]string{false: "/unsaved", true: "/saved"}[saved]
			t.Run(name, func(t *testing.T) {
				c := overriddenStart(t, overriddenStored, saved)
				if stopped {
					overriddenStop(t, c.thomas)
				} else {
					c.stopAt(DraftPath(c.configPath), 3)
					overriddenForce(t, c.thomas, false)
					c.goOn()
				}
				filed := c.changeFile(t)

				draftRebuildSet(t, c.thomas, "sibling", "mtu", "1600")

				assert.Equal(t, noteNone, noteStateNow(c.thomas, c.thomas.session.ID))
				assert.Equal(t, filed, c.changeFile(t), "thomas wrote the change file of marie")
				lines := c.record(t).Overridden
				require.Len(t, lines, 1)
				_, named := lines[0].Committer()
				assert.False(t, named, "the commit is known to have happened")
				assert.Empty(t, overriddenRouters(c.marie))

				require.NoError(t, c.marie.SaveDraft())
				c.requireGone(t, c.marie)
			})
		}
	}
}

// TestOverriddenOwnerStops refuses each write with which the owner finishes the
// discard, and then lets her type the command again.
//
// VALIDATES: AC-51: the edit is refused, and the refusal says that a forced
// commit or a confirmed discard took a change of hers. The next command finishes
// from there, and she is told once.
// PREVENTS: a discard that is finished with nobody told, and one told twice.
func TestOverriddenOwnerStops(t *testing.T) {
	for at, write := range []func(string) string{
		func(configPath string) string { return ChangePath(configPath, overriddenOwner) },
		func(configPath string) string { return DiscardNoticePath(configPath, overriddenOwner) },
		DraftPath,
	} {
		t.Run([]string{"change file", "notice", "draft"}[at], func(t *testing.T) {
			c := overriddenStart(t, overriddenStored, false)
			overriddenStop(t, c.thomas)
			c.stopAt(write(c.configPath), 1)
			err := c.marie.SetValue(savedReuseDummy("sibling"), "mtu", "1600")
			c.goOn()
			require.ErrorIs(t, err, errResumeStopped)
			assert.ErrorContains(t, err, "a forced commit or a confirmed discard took a change of yours, "+
				"and Ze could not finish removing it, so nothing else was done")
			assert.NotContains(t, c.changeFile(t), "1600")
			assert.True(t, config.MayHoldOverriddenChange([]byte(c.draft(t))))

			draftRebuildSet(t, c.marie, "sibling", "mtu", "1600")
			c.requireGone(t, c.marie)
			assert.Contains(t, c.changeFile(t), "1600")
		})
	}
}

// TestOverriddenNoticeShownFirst shows the notice of a forced commit whose last
// write failed, before the owner types a command.
//
// VALIDATES: AC-51: showing the notice finishes the discard, so the next command
// says nothing.
// PREVENTS: an operator who is told of one discarded change twice, and looks for
// a second one.
func TestOverriddenNoticeShownFirst(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsaved", true: "saved"}[saved], func(t *testing.T) {
			c := overriddenStart(t, "file", saved)
			c.stopAt(DraftPath(c.configPath), 3)
			overriddenForce(t, c.thomas, false)
			c.goOn()

			notice := c.marie.TakeDiscardNotice()
			assert.Contains(t, notice, overriddenPath+" was discarded by thomas's forced commit")
			assert.NotContains(t, notice, "could not reload")
			require.NoError(t, c.marie.SaveDraft())

			assert.Equal(t, []string{overriddenPath}, c.notices(t, overriddenOwner))
			assert.Empty(t, c.marie.TakeDiscardNotice())
			assert.Empty(t, overriddenRouters(c.marie))
			assert.False(t, config.MayHoldOverriddenChange([]byte(c.draft(t))))
		})
	}
}

// TestOverriddenNamesTheColleagues forces a commit over two colleagues.
//
// VALIDATES: AC-32, AC-51: the warning names each colleague who still has the
// change, and nobody else. One whose files were written is finished with.
// PREVENTS: a warning that sends the operator to the wrong colleague.
func TestOverriddenNamesTheColleagues(t *testing.T) {
	force := func(t *testing.T, path func(string) string, at int) (*overriddenCase, string) {
		t.Helper()
		c := overriddenStart(t, "file", false)
		bob := c.login(t, overriddenOther, 3)
		require.NoError(t, noteSetRouter(bob, overriddenThird))
		c.stopAt(path(c.configPath), at)
		warned := overriddenForce(t, c.thomas, false)
		c.goOn()
		return c, warned
	}

	t.Run("both", func(t *testing.T) {
		c, warned := force(t, DraftPath, 3)
		assert.Contains(t, warned, overriddenUntold+overriddenOther+", "+overriddenOwner+"\n")
		assert.Len(t, c.record(t).Overridden, 2)
	})
	t.Run("one of them", func(t *testing.T) {
		c, warned := force(t, func(configPath string) string { return DiscardNoticePath(configPath, overriddenOwner) }, 1)
		assert.Contains(t, warned, overriddenUntold+overriddenOwner+"\n")
		assert.Equal(t, []string{overriddenPath}, c.notices(t, overriddenOther))
		lines := c.record(t).Overridden
		require.Len(t, lines, 1)
		assert.Equal(t, c.marie.session.ID, lines[0].Owner())
	})
}

// TestOverriddenHidesASecret forces a commit over the MD5 key of a colleague,
// with the notice refused, and refuses her first command as well.
//
// VALIDATES: AC-51, AC-17: the key goes although each print encodes it anew. No
// warning, refusal, notice or log line holds a value, clear or encoded, and no
// file holds one in clear.
// PREVENTS: a credential in a text that others read, and a secret that the line
// about it does not find, so that it comes back.
func TestOverriddenHidesASecret(t *testing.T) {
	const marieKey, thomasKey = "marie-md5-key-4b1f-tail", "thomas-md5-key-27ce-tail"
	key := []string{"bgp", "peer", "peer1", "connection", "md5"}
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsaved", true: "saved"}[saved], func(t *testing.T) {
			var logged bytes.Buffer
			logger := draftLogger
			draftLogger = slogutil.LoggerWithOutput("cli.editor.draft", "debug", &logged)
			t.Cleanup(func() { draftLogger = logger })

			c := &overriddenCase{}
			c.store, c.stopping, c.configPath = noteStopStore(t, "file")
			c.marie = c.login(t, overriddenOwner, 1)
			require.NoError(t, c.marie.SetValue(key, "password", marieKey))
			if saved {
				require.NoError(t, c.marie.SaveDraft())
			}
			c.thomas = c.login(t, "thomas", 2)
			require.NoError(t, c.thomas.SetValue(key, "password", thomasKey))

			notice := DiscardNoticePath(c.configPath, overriddenOwner)
			c.stopAt(notice, 1)
			warned := overriddenForce(t, c.thomas, false)
			require.Contains(t, warned, overriddenUntold)
			stored := c.draft(t)
			require.Contains(t, stored, "$9$", "the line holds the key as the configuration would")
			refused := noteSetRouter(c.marie, noteSecondRouter)
			c.goOn()
			require.ErrorIs(t, refused, errResumeStopped)

			require.NoError(t, noteSetRouter(c.marie, noteSecondRouter))
			assert.Equal(t, []string{"set " + overriddenPath}, pendingKinds(c.marie, c.marie.session.ID))
			assert.NotContains(t, c.changeFile(t), "$9$")
			assert.NotContains(t, c.draft(t), "$9$")
			told := noteStored(t, c.store, notice)
			require.Contains(t, told, "md5 password")

			for name, text := range map[string]string{
				"warning": warned, "refusal": refused.Error(), "notice log": told,
				"notice": c.marie.TakeDiscardNotice(), "log": logged.String(),
			} {
				assert.NotContains(t, text, "$9$", name)
				assert.NotContains(t, text, marieKey, name)
				assert.NotContains(t, text, thomasKey, name)
			}
			assert.False(t, slices.ContainsFunc([]string{marieKey, thomasKey}, func(clear string) bool {
				return strings.Contains(stored, clear)
			}), "the draft holds a key in clear")
		})
	}
}
