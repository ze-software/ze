// Related: editor_saved_draft.go -- the one reader and the one writer of the shared draft

package cli

import (
	"errors"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// savedDraftClear is what an editor over the store of the daemon prints for the
// configuration of writeTestConfig.
const savedDraftClear = "ze data rm file/active/test.conf.draft"

func savedDraftText(t *testing.T, ed *Editor) string {
	t.Helper()
	data, err := ed.store.ReadFile(DraftPath(ed.originalPath))
	require.NoError(t, err)
	return string(data)
}

// savedDraftSettings answers the draft below its record. A setting opens with
// its owner (`#user`), a line of the record with `# `.
func savedDraftSettings(content string) string {
	for strings.HasPrefix(content, "# ") {
		_, content, _ = strings.Cut(content, "\n")
	}
	return content
}

// savedDraftRecord answers what the record says of user, each as the session
// and the line without its digest, and every other line of the record as it is.
func savedDraftRecord(t *testing.T, ed *Editor, user string) (own, others []string) {
	t.Helper()
	for line := range strings.SplitSeq(savedDraftText(t, ed), "\n") {
		if !strings.HasPrefix(line, "# ") {
			continue
		}
		held, found := strings.CutPrefix(line, "# ze-held #"+user+" ")
		if !found {
			others = append(others, line)
			continue
		}
		words := strings.Fields(held)
		require.Greater(t, len(words), 2, line)
		session := user + words[0] + words[1]
		words = slices.DeleteFunc(words[2:], func(word string) bool { return strings.HasPrefix(word, "^") })
		own = append(own, session+" "+strings.Join(words, " "))
	}
	return own, others
}

// savedDraftCommit commits ed as an editor does, or as the daemon does with a
// staged candidate, the cleanup of the session included.
func savedDraftCommit(t *testing.T, ed *Editor, staged bool) {
	t.Helper()
	if !staged {
		result, err := ed.CommitSession()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts)
		require.Empty(t, result.Warnings)
		return
	}
	result, content, err := ed.CommitSessionCandidate(time.Now())
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	require.NoError(t, storage.PromoteCandidate(ed.store, ed.originalPath))
	require.NoError(t, ed.MarkCommittedContent(content))
}

// savedDraftOfColleague saves an operation of bob over no configuration, and
// puts one line of every other kind in the record beside it.
func savedDraftOfColleague(t *testing.T, store storage.Storage, configPath string) {
	t.Helper()
	bob := openCreatingEditor(t, store, configPath, "bob")
	require.NoError(t, bob.CreateEntry(savedReuseDummy("bob-lo")))
	require.NoError(t, bob.SaveDraft())

	tree, meta, record, err := config.ParseDraft(savedDraftText(t, bob), config.NewSetParser(bob.schema))
	require.NoError(t, err)
	note, err := config.NewFirstPublishingNote(bob.SessionID(), config.DigestText([]byte("published")))
	require.NoError(t, err)
	record.Publishing = []config.PublishingNote{note}
	overridden, err := config.NewSettledOverriddenChange("#dave @local %2026-12-27T11:00:00Z set system host dave-host")
	require.NoError(t, err)
	record.Overridden = []config.OverriddenChange{overridden}
	joined, err := config.NewJoinedSetting(bob.SessionID(), config.EditTokens{"system", "host"})
	require.NoError(t, err)
	record.Joined = []config.JoinedSetting{joined}
	content, err := config.SerializeDraft(tree, meta, record, bob.schema)
	require.NoError(t, err)
	require.NoError(t, store.WriteFile(DraftPath(configPath), []byte(content), 0o600))
}

// TestDraftMarkerEveryWriterKeepsRecord runs each function that writes the
// shared draft, over a draft where alice and bob both saved.
//
// VALIDATES: AC-11: a writer changes only what the record says of the session
// it acts for. A save holds, a commit and a discard take out, a resume moves.
// PREVENTS: a writer that drops the record, so that the saved operations of a
// colleague are applied to the draft a second time.
func TestDraftMarkerEveryWriterKeepsRecord(t *testing.T) {
	const made, over = " create-entry interface dummy alice-lo", " new-config"
	// act answers what the record has to say of alice afterwards.
	for _, tt := range []struct {
		name string
		act  func(t *testing.T, alice *Editor) []string
	}{
		{"save", func(t *testing.T, alice *Editor) []string {
			require.NoError(t, alice.CreateEntry(savedReuseDummy("alice-two")))
			require.NoError(t, alice.SaveDraft())
			id := alice.SessionID()
			return []string{id + over, id + made, id + " create-entry interface dummy alice-two"}
		}},
		{"commit direct", func(t *testing.T, alice *Editor) []string {
			savedDraftCommit(t, alice, false)
			return nil
		}},
		{"commit staged", func(t *testing.T, alice *Editor) []string {
			savedDraftCommit(t, alice, true)
			return nil
		}},
		{"forced commit over a saved setting", func(t *testing.T, alice *Editor) []string {
			carol := openCreatingEditor(t, alice.store, alice.originalPath, "carol")
			setHost(t, carol, "carol-host")
			result, err := carol.CommitSessionForce()
			require.NoError(t, err)
			require.Empty(t, result.Warnings)
			require.NotContains(t, savedDraftText(t, alice), "alice-host", "the forced commit took the setting")
			return []string{alice.SessionID() + over, alice.SessionID() + made}
		}},
		{"discard of a saved setting", func(t *testing.T, alice *Editor) []string {
			require.NoError(t, alice.DiscardSessionPath([]string{"system", "host"}))
			require.NotContains(t, savedDraftText(t, alice), "alice-host")
			return []string{alice.SessionID() + over, alice.SessionID() + made}
		}},
		{"discard of a saved operation", func(t *testing.T, alice *Editor) []string {
			require.NoError(t, alice.DiscardSessionPath(savedReuseDummy("alice-lo")))
			return []string{alice.SessionID() + over}
		}},
		{"discard all", func(t *testing.T, alice *Editor) []string {
			require.NoError(t, alice.DiscardSessionPath(nil))
			return nil
		}},
		{"discard session", func(t *testing.T, alice *Editor) []string {
			carol := openCreatingEditor(t, alice.store, alice.originalPath, "carol")
			require.NoError(t, carol.DiscardOtherSession(alice.SessionID()))
			return nil
		}},
		{"resume one session", func(t *testing.T, alice *Editor) []string {
			later := secondAliceSession(t, alice.store, alice.originalPath)
			require.NoError(t, later.ResumeSessionChanges(alice.SessionID()))
			return []string{later.SessionID() + over, later.SessionID() + made}
		}},
		{"resume at open", func(t *testing.T, alice *Editor) []string {
			later := secondAliceSession(t, alice.store, alice.originalPath)
			require.NoError(t, later.ResumeSession())
			return []string{later.SessionID() + over, later.SessionID() + made}
		}},
		{"accept a configuration created meanwhile", func(t *testing.T, alice *Editor) []string {
			createConfig(t, alice.store, alice.originalPath, bobConfig)
			require.NoError(t, alice.RefreshCommittedView())
			return []string{alice.SessionID() + made}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store, configPath := newAbsentStore(t)
			savedDraftOfColleague(t, store, configPath)
			alice := openCreatingEditor(t, store, configPath, "alice")
			require.NoError(t, alice.CreateEntry(savedReuseDummy("alice-lo")))
			setHost(t, alice, "alice-host")
			require.NoError(t, alice.SaveDraft())
			before := savedDraftText(t, alice)
			own, others := savedDraftRecord(t, alice, "alice")
			require.ElementsMatch(t, []string{alice.SessionID() + over, alice.SessionID() + made}, own)
			require.Len(t, others, 6, "the header, the note, two held lines, the overridden and the joined one")

			want := tt.act(t, alice)

			require.NotEqual(t, before, savedDraftText(t, alice), "the draft was written")
			own, kept := savedDraftRecord(t, alice, "alice")
			assert.ElementsMatch(t, want, own)
			assert.Equal(t, others, kept, "what the record says of others")
		})
	}
}

// TestDraftMarkerRenameBetweenSavesStaysTwo renames an entry, saves, and
// renames it again, to a third name and back to the committed one.
//
// VALIDATES: AC-12: a saved rename is not merged with the next one, so the
// draft holds both, and however often it is saved it shows the last name.
// PREVENTS: a merged rename that the draft, which has the entry at the middle
// name, cannot apply.
func TestDraftMarkerRenameBetweenSavesStaysTwo(t *testing.T) {
	for name, last := range map[string]string{"to a third name": "third", "back to the first name": "target"} {
		edit := func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReuseMove(t, ed, "rename", "target", "second")
			require.NoError(t, ed.SaveDraft())
			savedReuseMove(t, ed, "rename", "second", last)
		}
		check := func(t *testing.T, ed *Editor, tree *config.Tree) {
			t.Helper()
			require.ElementsMatch(t, []string{"sibling", last}, draftMarkerNames(tree))
			savedReplayRequireLeaves(t, ed, tree, last, map[string]string{"description": "original", "mtu": "1400"})
		}
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			edit(t, ed)
			for range 3 {
				require.NoError(t, ed.SaveDraft())
				check(t, ed, draftMarkerSaved(t, ed))
				own, _ := savedDraftRecord(t, ed, "thomas")
				require.Equal(t, []string{
					ed.SessionID() + " rename interface dummy target to second",
					ed.SessionID() + " rename interface dummy second to " + last,
				}, own)
			}
		})
		for route, candidate := range map[string]bool{"commit direct": false, "commit staged": true} {
			t.Run(name+", "+route, func(t *testing.T) {
				ed := savedReplayEditor(t)
				edit(t, ed)
				check(t, ed, creationReviewCommit(t, ed, candidate))
			})
		}
	}
}

// TestDraftMarkerCommitKeepsOperationsOfColleague commits beside a draft that
// holds one saved rename and no setting that has an owner.
//
// VALIDATES: AC-8: the draft stays for the rename alone, and goes with the
// commit of the last session that has something in it.
// PREVENTS: a draft that is removed because no setting has an owner, which
// loses the saved work of a colleague.
func TestDraftMarkerCommitKeepsOperationsOfColleague(t *testing.T) {
	for name, staged := range map[string]bool{"direct": false, "staged": true} {
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			savedReuseMove(t, ed, "rename", "target", "moved")
			require.NoError(t, ed.SaveDraft())
			before, _ := savedDraftRecord(t, ed, "thomas")
			require.Len(t, before, 1)

			alice := creationReviewOther(t, ed)
			require.NoError(t, alice.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
			savedDraftCommit(t, alice, staged)
			after, _ := savedDraftRecord(t, ed, "thomas")
			assert.Equal(t, before, after)
			assert.ElementsMatch(t, []string{"sibling", "moved"}, draftMarkerNames(draftMarkerSaved(t, ed)))

			savedDraftCommit(t, ed, staged)
			_, err := ed.store.ReadFile(DraftPath(ed.originalPath))
			require.ErrorIs(t, err, fs.ErrNotExist, "nobody has anything saved")
		})
	}
}

// savedDraftRefused checks that err is the refusal over an unreadable draft: it
// names the draft and the line, and ends with the one command that clears it.
// line is 0 for a text that has no line to name.
func savedDraftRefused(t *testing.T, ed *Editor, err error, line int) {
	t.Helper()
	require.ErrorIs(t, err, errDraftUnreadable)
	refusal, found := errors.AsType[*opererr.Error](err)
	require.True(t, found)
	assert.Equal(t, "the saved draft "+DraftPath(ed.originalPath)+" cannot be read", refusal.Problem())
	assert.Equal(t, savedDraftClear, refusal.Fix())
	text := err.Error()
	assert.True(t, strings.HasSuffix(text, "\nfix: "+savedDraftClear), text)
	assert.Equal(t, 1, strings.Count(text, "\nfix: "), text)
	if line != 0 {
		assert.Contains(t, text, "line "+strconv.Itoa(line)+":")
	}
}

// TestUnreadableDraftRefusedNotIgnored damages a saved draft in each way that
// makes it unreadable.
//
// VALIDATES: a save, a commit, a resume and a discard are refused and write
// nothing. A session still opens, on the committed configuration, and says so.
// An edit is still recorded.
// PREVENTS: a damaged draft that is taken for one with nothing saved, and then
// written over with what one session has.
func TestUnreadableDraftRefusedNotIgnored(t *testing.T) {
	seed := func(t *testing.T) (*Editor, string) {
		t.Helper()
		ed := savedReplayEditor(t)
		savedReuseMove(t, ed, "rename", "target", "moved")
		require.NoError(t, ed.SetValue(savedReuseDummy("moved"), "mtu", "1450"))
		require.NoError(t, ed.SaveDraft())
		return ed, savedDraftText(t, ed)
	}
	for _, tt := range []struct {
		name   string
		damage func(good string) (text string, line int)
	}{
		{"no header", func(good string) (string, int) { return strings.TrimPrefix(good, "# ze-draft\n"), 0 }},
		{"empty text", func(string) (string, int) { return "", 0 }},
		{"broken setting", func(good string) (string, int) {
			return good + "set no-such-setting 1\n", strings.Count(good, "\n") + 1
		}},
		{"broken record line", func(good string) (string, int) {
			return strings.Replace(good, "# ze-held #thomas", "# ze-held thomas", 1), 2
		}},
		{"unknown record line", func(good string) (string, int) {
			return strings.Replace(good, "# ze-held", "# ze-later", 1), 2
		}},
		{"record line below the settings", func(good string) (string, int) {
			held := strings.SplitAfter(good, "\n")[1]
			return good + held, strings.Count(good, "\n") + 1
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ed, good := seed(t)
			text, line := tt.damage(good)
			require.NotEqual(t, good, text)
			require.NoError(t, ed.store.WriteFile(DraftPath(ed.originalPath), []byte(text), 0o600))
			changePath := ChangePath(ed.originalPath, "thomas")

			refuseAll := func() {
				changes, err := ed.store.ReadFile(changePath)
				require.NoError(t, err)
				for _, action := range []struct {
					name string
					run  func() error
				}{
					{"save", ed.SaveDraft},
					{"commit direct", func() error { _, err := ed.CommitSession(); return err }},
					{"commit staged", func() error { _, _, err := ed.CommitSessionCandidate(time.Now()); return err }},
					{"commit forced", func() error { _, err := ed.CommitSessionForce(); return err }},
					{"resume at open", ed.ResumeSession},
					{"resume one session", func() error { return ed.ResumeSessionChanges("thomas@ssh%2026-12-27T10:00:00Z") }},
					{"discard all", func() error { return ed.DiscardSessionPath(nil) }},
					{"discard a path", func() error { return ed.DiscardSessionPath(savedReuseDummy("moved")) }},
					{"discard session", func() error { return ed.DiscardOtherSession("alice@ssh%2026-12-27T10:00:00Z") }},
				} {
					t.Log(action.name)
					savedDraftRefused(t, ed, action.run(), line)
					require.Equal(t, text, savedDraftText(t, ed), "the draft is as it was")
					after, err := ed.store.ReadFile(changePath)
					require.NoError(t, err)
					require.Equal(t, string(changes), string(after), "the changes are as they were")
				}
			}
			refuseAll()

			require.NoError(t, ed.SetValue(savedReuseDummy("sibling"), "mtu", "1500"))
			savedReuseMove(t, ed, "rename", "sibling", "brother")
			changes, err := ed.store.ReadFile(changePath)
			require.NoError(t, err)
			assert.Contains(t, string(changes), "set interface dummy brother mtu 1500\n")
			assert.Contains(t, string(changes), "rename interface dummy sibling to brother\n")
			refuseAll()

			for _, open := range []func() (*Editor, error){
				func() (*Editor, error) {
					return NewSessionEditor(SessionEditorSpec{Store: ed.store, ConfigPath: ed.originalPath,
						User: "thomas", Origin: "ssh", Start: time.Now().Add(time.Minute)})
				},
				func() (*Editor, error) { return NewOfflineSessionEditor(ed.store, ed.originalPath, "thomas") },
			} {
				opened, err := open()
				require.NoError(t, err)
				t.Cleanup(func() { opened.Close() }) //nolint:errcheck // Best effort cleanup.
				said, refusal, _ := strings.Cut(opened.DraftNotice(), "\n")
				assert.Equal(t, "This session shows the configuration without what was saved to the draft:", said)
				assert.Contains(t, refusal, DraftPath(ed.originalPath))
				assert.True(t, strings.HasSuffix(refusal, "\nfix: "+savedDraftClear+"\n"), refusal)
				savedReplayRequireLeaves(t, opened, opened.tree, "target", map[string]string{"description": "original", "mtu": "1400"})
			}
		})
	}

	t.Run("commit of saved settings alone", func(t *testing.T) {
		ed := savedReplayEditor(t)
		require.NoError(t, ed.SetValue(savedReuseDummy("target"), "mtu", "1450"))
		require.NoError(t, ed.SaveDraft())
		require.NoError(t, ed.store.WriteFile(DraftPath(ed.originalPath), nil, 0o600))
		_, err := ed.CommitSession()
		savedDraftRefused(t, ed, err, 0)
		_, _, err = ed.CommitSessionCandidate(time.Now())
		savedDraftRefused(t, ed, err, 0)
	})

	t.Run("a draft that is read gives no notice", func(t *testing.T) {
		ed, _ := seed(t)
		opened, err := NewOfflineSessionEditor(ed.store, ed.originalPath, "thomas")
		require.NoError(t, err)
		t.Cleanup(func() { opened.Close() }) //nolint:errcheck // Best effort cleanup.
		assert.Empty(t, opened.DraftNotice())
		savedReplayRequireLeaves(t, opened, opened.tree, "moved", map[string]string{"description": "original", "mtu": "1450"})
	})
}

// TestDraftRecordInvisibleToReaders shows and compares a draft with a record.
//
// VALIDATES: AC-24: the operator sees the saved configuration as it is without
// the record.
// PREVENTS: the record of the draft shown as configuration, and a draft that a
// reader takes for another format because of its first line.
func TestDraftRecordInvisibleToReaders(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReuseMove(t, ed, "rename", "target", "moved")
	require.NoError(t, ed.SetValue(savedReuseDummy("moved"), "mtu", "1450"))
	require.NoError(t, ed.SaveDraft())
	draft := savedDraftText(t, ed)
	bare := savedDraftSettings(draft)
	require.NotEqual(t, draft, bare)
	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	for _, format := range []string{fmtTree, fmtConfig} {
		t.Run(format, func(t *testing.T) {
			shown, err := model.cmdShowDisplayWithSource(format, "", srcSaved)
			require.NoError(t, err)
			require.NotNil(t, shown.configView)
			assert.Contains(t, shown.configView.content, "moved")
			assert.NotContains(t, shown.configView.content, "ze-")
			settings, _, err := parseConfigWithFormat(bare, ed.schema)
			require.NoError(t, err)
			assert.Equal(t, model.renderTreeAtPath(settings, nil, format, config.FormScreen), shown.configView.content)

			compared, err := model.cmdShowDisplayWithSource(format, srcConfirmed, srcSaved)
			require.NoError(t, err)
			require.NotNil(t, compared.configView)
			assert.Contains(t, compared.configView.content, "moved")
			assert.NotContains(t, compared.configView.content, "ze-")

			against, err := model.cmdShowDisplayWithSource(format, srcSaved, srcConfirmed)
			require.NoError(t, err)
			require.NotNil(t, against.configView)
			assert.Contains(t, against.configView.originalContent, "moved")
			assert.NotContains(t, against.configView.originalContent, "ze-")
		})
	}
}

// TestDeltaSessionWritesNoFile edits and commits as a REST, gRPC or gNMI
// session does.
//
// VALIDATES: AC-23: the commit publishes the rename, the copy and the delete,
// and there is no change file and no draft at any moment.
// PREVENTS: an API session whose changes land in the draft of the operators.
func TestDeltaSessionWritesNoFile(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig+
		"interface { dummy first { mtu 1400; } dummy second { mtu 1300; } dummy third { mtu 1200; } }\n")
	store := newTestTreeStore(t, configPath)
	ed := openDeltaEditor(t, store, configPath)
	noFile := func() {
		t.Helper()
		assertNoChangeFiles(t, store, configPath)
		_, err := store.ReadFile(DraftPath(configPath))
		require.ErrorIs(t, err, fs.ErrNotExist)
	}
	savedReuseMove(t, ed, "rename", "first", "moved")
	savedReuseMove(t, ed, "copy", "second", "twin")
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("third")))
	noFile()

	_, err := ed.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
	require.NoError(t, err)
	noFile()
	tree, _ := readActiveTree(t, store, configPath)
	draftMarkerRequire(t, ed, tree, draftMarkerWant{
		"moved": {"mtu": "1400"}, "second": {"mtu": "1300"}, "twin": {"mtu": "1300"},
	})
}
