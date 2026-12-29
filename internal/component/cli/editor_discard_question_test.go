// Design: docs/architecture/config/change-file-structural-ops.md -- a discard that takes a colleague's change asks first
// Related: editor_discard_question.go -- askDiscard, and the lines of a confirmed discard
// Related: editor_overridden_test.go -- overriddenCase, and what a forced commit took

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
)

// discardMoved is what the tests discard: the entry that thomas made.
var discardMoved = contract.DiscardRequest{Path: savedReuseDummy("moved")}

// discardStart is a store in which thomas saved a rename or a copy of sibling to
// moved. Nobody else is logged in.
func discardStart(t *testing.T, verb string) *overriddenCase {
	t.Helper()
	c := &overriddenCase{}
	c.store, c.stopping, c.configPath = noteStopStore(t, "file")
	c.thomas = c.login(t, "thomas", 1)
	savedReuseMove(t, c.thomas, verb, "sibling", "moved")
	require.NoError(t, c.thomas.SaveDraft())
	return c
}

// discardAsked runs request on ed, and answers its question. No file changes.
func discardAsked(t *testing.T, c *overriddenCase, ed *Editor, request contract.DiscardRequest) *contract.DiscardQuestion {
	t.Helper()
	paths := []string{DraftPath(c.configPath)}
	for _, user := range []string{"thomas", overriddenOwner, overriddenOther} {
		paths = append(paths, ChangePath(c.configPath, user), DiscardNoticePath(c.configPath, user))
	}
	var before []string
	for _, path := range paths {
		before = append(before, noteStored(t, c.store, path))
	}
	warning, err := ed.DiscardPending(request)
	question := &contract.DiscardQuestion{}
	require.ErrorAs(t, err, &question)
	assert.Empty(t, warning)
	for i, path := range paths {
		assert.Equal(t, before[i], noteStored(t, c.store, path), path)
	}
	return question
}

// discardConfirmed confirms question as the operator does.
func discardConfirmed(t *testing.T, ed *Editor, question *contract.DiscardQuestion) {
	t.Helper()
	warning, err := ed.DiscardPending(question.Request.Forced())
	require.NoError(t, err)
	assert.Empty(t, warning)
}

// TestDiscardAsksForColleague discards a saved rename and a saved copy after a
// colleague set something at the new name.
//
// VALIDATES: AC-34, AC-35, AC-47: the discard changes nothing, names marie, lists
// her change and says how to confirm. Confirmed, both changes go, she is told
// once who did it, and her other change stays.
// PREVENTS: a setting of a colleague left pending below an entry that is gone,
// with nobody asked and nobody told.
func TestDiscardAsksForColleague(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		for _, saved := range []bool{false, true} {
			for _, all := range []bool{false, true} {
				name := verb + map[bool]string{false: "/unsaved", true: "/saved"}[saved] +
					map[bool]string{false: "/path", true: "/all"}[all]
				t.Run(name, func(t *testing.T) {
					c := discardStart(t, verb)
					c.marie = c.login(t, overriddenOwner, 2)
					draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
					if saved {
						require.NoError(t, c.marie.SaveDraft())
					}
					draftRebuildSet(t, c.marie, "target", "mtu", "1450")

					request, what, command := discardMoved, "interface dummy moved", "discard force interface dummy moved"
					if all {
						request, what, command = contract.DiscardRequest{}, "all your changes", "discard force all"
					}
					question := discardAsked(t, c, c.thomas, request)
					assert.Equal(t, "discarding "+what+" takes away the entry interface dummy moved, "+
						"in which marie changed settings, so nothing was discarded", question.Problem)
					assert.Contains(t, question.Why, "these changes would be lost with it:\n")
					assert.Contains(t, question.Why, "    + interface dummy moved mtu 1500\n")
					assert.NotContains(t, question.Why, "target")
					assert.Contains(t, question.Error(), "\nfix: "+command)
					assert.Equal(t, []string{"interface dummy moved"}, question.Entries)
					require.Len(t, question.Lost, 1)
					assert.Equal(t, overriddenOwner, question.Lost[0].User)
					assert.Equal(t, saved, question.Lost[0].InDraft)

					discardConfirmed(t, c.thomas, question)
					assert.Empty(t, c.thomas.PendingChanges(c.thomas.session.ID))
					assert.NotContains(t, c.draft(t), "moved")
					assert.NotContains(t, c.changeFile(t), "1500")
					assert.Contains(t, c.changeFile(t), "1450")
					assert.Equal(t, []string{"interface dummy moved mtu"}, c.notices(t, overriddenOwner))
					assert.Equal(t, "Your change at interface dummy moved mtu was discarded by thomas, "+
						"who discarded the rename or copy that made its entry", c.marie.TakeDiscardNotice())
					assert.Empty(t, c.marie.TakeDiscardNotice(), "once")
					assert.Equal(t, []string{"set interface dummy target mtu"}, pendingKinds(c.marie, c.marie.session.ID))
					creationReviewCommit(t, c.marie, false)
					assert.NotContains(t, noteStored(t, c.store, c.configPath), "moved", "her commit does not bring the entry back")
				})
			}
		}
	}
}

// TestDiscardAsksNothing discards an entry beside a colleague who loses nothing
// by it.
//
// VALIDATES: AC-47: nothing is asked, nobody is told, and the change of the
// colleague stays.
// PREVENTS: a question that has nothing to ask, which teaches people to force.
func TestDiscardAsksNothing(t *testing.T) {
	for _, tc := range []struct {
		name, entry, theirs string
		early               bool // The colleague types before thomas saves the rename.
	}{
		{name: "another entry", entry: "moved", theirs: "target"},
		{name: "the old name", entry: "moved", theirs: "sibling", early: true},
		{name: "an entry made by a setting", entry: "fresh", theirs: "fresh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &overriddenCase{}
			c.store, c.stopping, c.configPath = noteStopStore(t, "file")
			c.thomas, c.marie = c.login(t, "thomas", 1), c.login(t, overriddenOwner, 2)
			if tc.early {
				draftRebuildSet(t, c.marie, tc.theirs, "mtu", "1500")
			}
			if tc.entry == "moved" {
				verb := "rename"
				if tc.early {
					verb = "copy" // A rename of an entry that she edits is refused.
				}
				savedReuseMove(t, c.thomas, verb, "sibling", "moved")
			} else {
				draftRebuildSet(t, c.thomas, tc.entry, "description", "typed")
			}
			require.NoError(t, c.thomas.SaveDraft())
			if !tc.early {
				c.marie = c.login(t, overriddenOwner, 3)
				draftRebuildSet(t, c.marie, tc.theirs, "mtu", "1500")
			}
			filed := c.changeFile(t)

			require.NoError(t, c.thomas.DiscardSessionPath(savedReuseDummy(tc.entry)))
			assert.Empty(t, c.thomas.PendingChanges(c.thomas.session.ID))
			assert.Equal(t, filed, c.changeFile(t))
			assert.Empty(t, c.notices(t, overriddenOwner))
		})
	}
}

// TestDiscardAsksForUnreadableColleague discards a saved rename beside a change
// file that does not parse.
//
// VALIDATES: AC-35: the question says that nobody can tell what is in the file.
// Confirmed, the rename goes and the file stays as it is.
// PREVENTS: a damaged file of one user that keeps everybody else from discarding.
func TestDiscardAsksForUnreadableColleague(t *testing.T) {
	c := discardStart(t, "rename")
	damaged := "#marie @ssh %2026-10-10T01:02:03Z create-entry\n"
	require.NoError(t, c.store.WriteFile(ChangePath(c.configPath, overriddenOwner), []byte(damaged), 0o600))

	question := discardAsked(t, c, c.thomas, discardMoved)
	assert.Contains(t, question.Problem, "takes away the entry interface dummy moved, and the pending changes of marie "+
		"cannot be read, so nobody can tell whether they are in it. Nothing was discarded")
	assert.Contains(t, question.Why, ChangePath(c.configPath, overriddenOwner))
	assert.Contains(t, question.Why, "cannot be read, so its changes cannot be listed. The file stays as it is")
	require.ErrorIs(t, question, errChangeFileUnparsable)
	require.Len(t, question.Lost, 1)
	assert.True(t, question.Lost[0].Unreadable)

	discardConfirmed(t, c.thomas, question)
	assert.Empty(t, c.thomas.PendingChanges(c.thomas.session.ID))
	assert.Equal(t, damaged, noteStored(t, c.store, ChangePath(c.configPath, overriddenOwner)))
	assert.Empty(t, c.notices(t, overriddenOwner))
}

// TestDiscardSessionAsks discards the session of another user, whose rename made
// an entry in which the operator and a third user set something.
//
// VALIDATES: AC-47: the question is the same, and says "you" for the operator.
// PREVENTS: `discard session` that takes a change of a third user, or your own,
// without a word.
func TestDiscardSessionAsks(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
	bob := c.login(t, overriddenOther, 3)
	draftRebuildSet(t, bob, "moved", "description", "typed")

	session := c.thomas.session.ID
	question := discardAsked(t, c, bob, contract.DiscardRequest{Session: session})
	assert.Equal(t, "discarding session "+session+" takes away the entry interface dummy moved, "+
		"in which you and marie changed settings, so nothing was discarded", question.Problem)
	assert.Contains(t, question.Why, "  of you:\n")
	assert.Contains(t, question.Why, "  of marie:\n")
	assert.Contains(t, question.Command, "discard force session ")
	require.Len(t, question.Lost, 2)

	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	m, err := NewModel(bob, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })
	m.SetAuditRecorder(recorder, audit.SSH, overriddenOther, "192.0.2.10:2222")
	_, err = m.dispatchCommand(question.Command)
	require.NoError(t, err)
	rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, rows, 1)
	detail := rows[0].Detail
	assert.Contains(t, detail, "discarded the pending changes of session "+session+":\n")
	assert.Contains(t, detail, "to interface dummy moved")
	assert.Contains(t, detail, "also discarded, of marie:\n+ interface dummy moved mtu 1500")
	assert.Contains(t, detail, "also discarded, of "+overriddenOther+":\n")
	assert.Len(t, c.notices(t, overriddenOwner), 1)
	assert.Len(t, c.notices(t, overriddenOther), 1)
	for _, ed := range []*Editor{c.thomas, c.marie, bob} {
		ed.TakeDiscardNotice() // An editor that is open drops the change here.
		assert.Empty(t, ed.PendingChanges(ed.session.ID), ed.session.ID)
	}
}

// TestDiscardAsksForOwnOtherLogin discards a rename after another login of the
// same account set something at the new name.
//
// VALIDATES: AC-47: both logins share one change file, and the other one still
// counts as somebody else.
// PREVENTS: a change of your other login lost because the file is your own.
func TestDiscardAsksForOwnOtherLogin(t *testing.T) {
	c := discardStart(t, "rename")
	other := c.login(t, "thomas", 2)
	draftRebuildSet(t, other, "moved", "mtu", "1500")

	question := discardAsked(t, c, c.thomas, discardMoved)
	assert.Contains(t, question.Problem, "in which another login of yours changed settings")
	discardConfirmed(t, c.thomas, question)
	assert.Equal(t, []string{"interface dummy moved mtu"}, c.notices(t, "thomas"))
	other.TakeDiscardNotice()
	assert.Empty(t, other.PendingChanges(other.session.ID))
}

// TestDiscardAsksForCopyOfColleaguesEntry discards a copy of an entry that is
// there only because a colleague saved settings in it.
//
// VALIDATES: AC-47: the copy made its entry, so a change of a third user in it is
// asked about.
// PREVENTS: a check that rebuilds the draft without the settings that the copy
// needs, and so finds nothing to lose.
func TestDiscardAsksForCopyOfColleaguesEntry(t *testing.T) {
	c := &overriddenCase{}
	c.store, c.stopping, c.configPath = noteStopStore(t, "file")
	c.marie = c.login(t, overriddenOwner, 1)
	draftRebuildSet(t, c.marie, "fresh", "mtu", "1500")
	require.NoError(t, c.marie.SaveDraft())
	c.thomas = c.login(t, "thomas", 2)
	savedReuseMove(t, c.thomas, "copy", "fresh", "moved")
	require.NoError(t, c.thomas.SaveDraft())
	bob := c.login(t, overriddenOther, 3)
	draftRebuildSet(t, bob, "moved", "description", "typed")

	question := discardAsked(t, c, c.thomas, discardMoved)
	require.Len(t, question.Lost, 1)
	assert.Equal(t, overriddenOther, question.Lost[0].User)
}

// TestDiscardAsksForNameBeyond discards a rename whose new name a colleague
// copied once more, and a third user set something at that last name.
//
// VALIDATES: AC-47: both names go, so both users are named, and both are told.
// PREVENTS: a setting left without its entry one copy further on.
func TestDiscardAsksForNameBeyond(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	savedReuseMove(t, c.marie, "copy", "moved", "final")
	require.NoError(t, c.marie.SaveDraft())
	bob := c.login(t, overriddenOther, 3)
	draftRebuildSet(t, bob, "final", "mtu", "1600")

	question := discardAsked(t, c, c.thomas, discardMoved)
	assert.Equal(t, []string{"interface dummy moved", "interface dummy final"}, question.Entries)
	assert.Contains(t, question.Problem, "in which bob and marie changed settings")

	discardConfirmed(t, c.thomas, question)
	assert.Len(t, c.notices(t, overriddenOwner), 1)
	assert.Len(t, c.notices(t, overriddenOther), 1)
	for _, ed := range []*Editor{c.marie, bob} {
		ed.TakeDiscardNotice()
		assert.Empty(t, ed.PendingChanges(ed.session.ID), ed.session.ID)
	}
}

// TestDiscardAsksForUnsavedNameBeyond discards a rename whose new name one login of
// a colleague copied once more without a save, and another login of that colleague
// set something at that last name. A third user works at that name too. A rename in
// place of the copy is refused when it is typed (validateRenameLiveConflict).
//
// VALIDATES: AC-47: only the logins of marie see her unsaved name, so it goes for
// both of them and for nobody else. The change of bob made an entry of his own.
// PREVENTS: a setting of her other login left pending below an entry that is gone,
// and a change of bob taken with a name that he never saw.
func TestDiscardAsksForUnsavedNameBeyond(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	savedReuseMove(t, c.marie, "copy", "moved", "final")
	other := c.login(t, overriddenOwner, 3)
	draftRebuildSet(t, other, "final", "mtu", "1600")
	bob := c.login(t, overriddenOther, 4)
	draftRebuildSet(t, bob, "final", "description", "typed")

	question := discardAsked(t, c, c.thomas, discardMoved)
	assert.Equal(t, []string{"interface dummy moved", "interface dummy final"}, question.Entries)
	require.Len(t, question.Lost, 1)
	assert.Equal(t, overriddenOwner, question.Lost[0].User)
	assert.Contains(t, question.Lost[0].Changes, "interface dummy final mtu 1600")

	discardConfirmed(t, c.thomas, question)
	for _, ed := range []*Editor{c.marie, other} {
		ed.TakeDiscardNotice()
		assert.Empty(t, ed.PendingChanges(ed.session.ID), ed.session.ID)
	}
	assert.Empty(t, c.notices(t, overriddenOther))
	assert.Len(t, bob.PendingChanges(bob.session.ID), 1)
}

// TestDiscardSessionOverOwnUnreadableChanges discards the session of a colleague
// while the change file of the user who types it cannot be read.
//
// VALIDATES: the changes of the colleague go, the answer is a success with a
// warning that names `discard all`, and the text of the audit row is there.
// PREVENTS: an error for a discard that happened, which leaves no audit row.
func TestDiscardSessionOverOwnUnreadableChanges(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	draftRebuildSet(t, c.marie, "other", "mtu", "1500")
	damaged := unreadSavedDamage(t, c.store, c.configPath, overriddenOwner)

	warning, err := c.marie.DiscardPending(contract.DiscardRequest{Session: c.thomas.session.ID, Force: true})
	require.NoError(t, err)
	assert.Contains(t, warning, "the changes were discarded, but the screen could not be computed again")
	assert.Contains(t, warning, "discard all")
	assert.NotContains(t, warning, "private-unparseable-secret")
	assert.Contains(t, c.marie.TakeDiscardAudit(), "discarded the pending changes of session "+c.thomas.session.ID)
	assert.NotContains(t, noteStored(t, c.store, DraftPath(c.configPath)), "moved")
	assert.Equal(t, damaged, noteStored(t, c.store, ChangePath(c.configPath, overriddenOwner)))
}

// TestDiscardListsChangesMasked discards the rename of a peer in which a
// colleague set the key.
//
// VALIDATES: AC-50: the question lists the setting and does not show the key.
// PREVENTS: a password of a colleague on your screen.
func TestDiscardListsChangesMasked(t *testing.T) {
	c := &overriddenCase{}
	c.store, c.stopping, c.configPath = noteStopStore(t, "file")
	c.thomas = c.login(t, "thomas", 1)
	require.NoError(t, c.thomas.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"}))
	require.NoError(t, c.thomas.SaveDraft())
	c.marie = c.login(t, overriddenOwner, 2)
	require.NoError(t, c.marie.SetValue([]string{"bgp", "peer", "peer2", "connection", "md5"}, "password", contestedKeyTheirs))

	question := discardAsked(t, c, c.thomas, contract.DiscardRequest{})
	assert.Contains(t, question.Error(), "    + bgp peer peer2 connection md5 password "+config.SecretDataPlaceholder+"\n")
	require.Len(t, question.Lost, 1)
	for _, key := range []string{contestedKeyTheirs, "$9$"} {
		assert.NotContains(t, question.Error(), key)
		assert.NotContains(t, question.Lost[0].Changes, key)
	}
	assert.Empty(t, c.thomas.TakeDiscardAudit(), "nothing was taken yet")

	_, err := c.thomas.DiscardPending(question.Request.Forced())
	require.NoError(t, err)
	taken := c.thomas.TakeDiscardAudit()
	assert.Equal(t, "also discarded, of marie:\n+ bgp peer peer2 connection md5 password "+config.SecretDataPlaceholder, taken)
	assert.Empty(t, c.thomas.TakeDiscardAudit(), "once")
}

// TestDiscardLeavesColleaguesScreen confirms a discard while marie, who saved her
// setting, has the configuration on her screen.
//
// VALIDATES: her next look at the draft tells her, and draws the configuration
// without the setting that went.
// PREVENTS: a screen that still shows a value nobody has pending.
func TestDiscardLeavesColleaguesScreen(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	m, err := NewModel(c.marie, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })
	m.showConfigContent()
	for _, command := range []string{"set interface dummy moved mtu 1500", "save"} {
		result, err := m.dispatchCommand(command)
		require.NoError(t, err)
		next, _ := m.handleCommandResult(commandResultMsg{result: result})
		shown, isModel := next.(Model)
		require.True(t, isModel)
		m = shown
	}
	m.showConfigContent() // The answer of the save stays on the screen until then.
	require.Contains(t, m.ViewportContent(), "1500")

	_, err = c.thomas.DiscardPending(discardMoved.Forced())
	require.NoError(t, err)
	next, _ := m.handleDraftPoll()
	told, isModel := next.(Model)
	require.True(t, isModel)
	assert.Contains(t, told.StatusMessage(), "was discarded by thomas")
	assert.NotContains(t, c.marie.WorkingContent(), "1500")
	assert.NotContains(t, told.ViewportContent(), "1500")
}

// TestDiscardAuditIsOfTheLastDiscard discards twice, and asks for the audit text
// only after the second one, as a caller does that records nothing for the first.
//
// VALIDATES: the text is of the last discard, which took nothing from others.
// PREVENTS: an audit row that blames a discard for what an earlier one took.
func TestDiscardAuditIsOfTheLastDiscard(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
	_, err := c.thomas.DiscardPending(discardMoved.Forced())
	require.NoError(t, err)

	draftRebuildSet(t, c.thomas, "sibling", "mtu", "1350")
	_, err = c.thomas.DiscardPending(contract.DiscardRequest{})
	require.NoError(t, err)
	assert.Empty(t, c.thomas.TakeDiscardAudit())
}

// TestDiscardFinishedLater fails one write of a confirmed discard, and then lets
// the colleague act.
//
// VALIDATES: AC-51: the discard happened, and warns by the name of the colleague.
// Her next command drops the change and tells her once, and her commit publishes
// her other change alone.
// PREVENTS: a discarded change that comes back with the commit of its owner, as
// an entry that holds one setting.
func TestDiscardFinishedLater(t *testing.T) {
	const late = "was discarded by a forced commit or a confirmed discard"
	for _, tc := range []struct {
		name string
		path func(configPath string) string
		at   int
		told string
	}{
		{"change file", func(configPath string) string { return ChangePath(configPath, overriddenOwner) }, 1, late},
		{"notice", func(configPath string) string { return DiscardNoticePath(configPath, overriddenOwner) }, 1, late},
		// The first write holds the lines, and the second one strikes them.
		{"draft", DraftPath, 2, "was discarded by thomas, who discarded the rename or copy that made its entry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := discardStart(t, "rename")
			c.marie = c.login(t, overriddenOwner, 2)
			draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
			draftRebuildSet(t, c.marie, "target", "mtu", "1450")

			c.stopAt(tc.path(c.configPath), tc.at)
			warning, err := c.thomas.DiscardPending(discardMoved.Forced())
			c.goOn()
			require.NoError(t, err)
			assert.Contains(t, warning, "discarded, but a change it took was not discarded yet, of marie\n")
			assert.Contains(t, warning, "\nfix: run show doctor")
			assert.Empty(t, c.thomas.PendingChanges(c.thomas.session.ID))
			assert.Equal(t, []string{"set interface dummy target mtu"}, pendingKinds(c.marie, c.marie.session.ID),
				"the change is pending for nobody")

			require.NoError(t, c.marie.SaveDraft())
			assert.NotContains(t, c.changeFile(t), "moved")
			assert.False(t, config.MayHoldOverriddenChange([]byte(c.draft(t))))
			assert.Equal(t, []string{"interface dummy moved mtu"}, c.notices(t, overriddenOwner))
			assert.Contains(t, c.marie.TakeDiscardNotice(), tc.told)

			result, err := c.marie.CommitSession()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			noteRequireCommitted(t, c.marie, draftMarkerWant{
				"sibling": draftRebuildSibling(), "target": {"description": "original", "mtu": "1450"},
			}, noteSeedRouter)
		})
	}
}

// TestDiscardCommandAsks types the discard, and then the command it names.
//
// VALIDATES: AC-47: the refusal ends with the command that confirms it. Only the
// discard that happened has a row in the audit log.
// PREVENTS: a question whose answer the editor does not take, and a row for a
// discard that did not happen.
func TestDiscardCommandAsks(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	m, err := NewModel(c.thomas, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })
	m.SetAuditRecorder(recorder, audit.SSH, "thomas", "192.0.2.10:2222")

	_, err = m.dispatchCommand("discard interface dummy moved")
	question := &contract.DiscardQuestion{}
	require.ErrorAs(t, err, &question)
	assert.Empty(t, recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard}))

	result, err := m.dispatchCommand(question.Command)
	require.NoError(t, err)
	assert.Equal(t, "Discarded: interface dummy moved", result.statusMessage)
	rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Detail, "also discarded, of marie:\n+ interface dummy moved mtu 1500",
		"the row says what the discard took from her")

	draftRebuildSet(t, c.thomas, "sibling", "mtu", "1350")
	_, err = m.dispatchCommand("discard all")
	require.NoError(t, err)
	rows = recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, rows, 2)
	named := 0
	for _, row := range rows {
		named += strings.Count(row.Detail, "marie")
	}
	assert.Equal(t, 1, named, "the next row does not name her again")
}

// TestDiscardCommandWarns confirms a discard whose colleague cannot be told.
//
// VALIDATES: AC-51: the status says that it was discarded, and carries the
// warning. The viewport has its lines.
// PREVENTS: a discard that reads as finished while a change is left over.
func TestDiscardCommandWarns(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
	m, err := NewModel(c.thomas, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })

	c.stopAt(DiscardNoticePath(c.configPath, overriddenOwner), 1)
	result, err := m.dispatchCommand("discard force all")
	c.goOn()
	require.NoError(t, err)
	assert.Contains(t, result.statusMessage, "Session changes discarded (warning: discarded, but a change it took")
	assert.Contains(t, result.output, "warning: discarded, but a change it took was not discarded yet, of marie\n")
}

// TestDiscardSavedAllRefusesReadableDraft types `discard saved all` when nothing
// is wrong with the draft.
//
// VALIDATES: AC-44: it is refused, and drops nothing.
// PREVENTS: the saved work of everybody dropped by a command for a damaged file.
func TestDiscardSavedAllRefusesReadableDraft(t *testing.T) {
	c := discardStart(t, "rename")
	before := c.draft(t)
	for _, force := range []bool{false, true} {
		_, err := c.thomas.DiscardPending(contract.DiscardRequest{Saved: true, Force: force})
		require.ErrorContains(t, err, "the saved draft can be read, so it was not removed")
		assert.Equal(t, before, c.draft(t))
	}
	require.NoError(t, c.thomas.DiscardSessionPath(nil))
	_, err := c.thomas.DiscardPending(contract.DiscardRequest{Saved: true})
	require.ErrorContains(t, err, "there is no saved draft to remove")
}

// TestDiscardAsksForCreationBelow discards a rename after a colleague saved a new
// unit in the renamed entry, alone and beside a setting.
//
// VALIDATES: AC-47: the creation is a change that would be lost.
// PREVENTS: the unit of the colleague taken for a sign that the entry stays, so
// that the discard leaves an entry with nothing but that unit, and asks nobody.
func TestDiscardAsksForCreationBelow(t *testing.T) {
	for _, set := range []bool{false, true} {
		t.Run(map[bool]string{false: "alone", true: "beside a setting"}[set], func(t *testing.T) {
			c := discardStart(t, "rename")
			c.marie = c.login(t, overriddenOwner, 2)
			require.NoError(t, c.marie.CreateEntry(changeBaseUnit("moved", "made")))
			if set {
				draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
			}
			require.NoError(t, c.marie.SaveDraft())

			question := discardAsked(t, c, c.thomas, discardMoved)
			assert.Contains(t, question.Problem, "in which marie changed settings")
			assert.Contains(t, question.Why, "interface dummy moved unit made")
			discardConfirmed(t, c.thomas, question)
			assert.NotContains(t, c.draft(t), "moved")
		})
	}
}

// TestDiscardAsksWhenSourceWasDeleted discards a copy after a colleague deleted
// the entry it was made from and went on in the copy.
//
// VALIDATES: AC-47: the draft has the copy, because it was made before the
// deletion, so its loss is asked about.
// PREVENTS: a check that runs the operations in another order than the draft, does
// not find the copy, and discards the content that the colleague works on.
func TestDiscardAsksWhenSourceWasDeleted(t *testing.T) {
	c := discardStart(t, "copy")
	c.marie = c.login(t, overriddenOwner, 2)
	require.NoError(t, c.marie.DeleteByPath(savedReuseDummy("sibling")))
	draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
	require.NoError(t, c.marie.SaveDraft())

	question := discardAsked(t, c, c.thomas, discardMoved)
	assert.Contains(t, question.Problem, "in which marie changed settings")
	assert.Contains(t, question.Why, "interface dummy moved mtu 1500")
}

// TestDiscardOfUnsavedMoveAsksNothing discards a rename and a copy that were never
// saved, beside a colleague who made an entry of the same name.
//
// VALIDATES: AC-35, AC-47: only a saved rename or copy makes an entry for others.
// PREVENTS: a question about an entry that the colleague made alone, whose answer
// would delete it.
func TestDiscardOfUnsavedMoveAsksNothing(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		t.Run(verb, func(t *testing.T) {
			c := &overriddenCase{}
			c.store, c.stopping, c.configPath = noteStopStore(t, "file")
			c.thomas, c.marie = c.login(t, "thomas", 1), c.login(t, overriddenOwner, 2)
			savedReuseMove(t, c.thomas, verb, "sibling", "moved")
			draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
			filed := c.changeFile(t)

			require.NoError(t, c.thomas.DiscardSessionPath(nil))
			assert.Empty(t, c.thomas.PendingChanges(c.thomas.session.ID))
			assert.Equal(t, filed, c.changeFile(t))
			assert.Empty(t, c.notices(t, overriddenOwner))
		})
	}
}

// TestDiscardAsksWhenSavedMoveWentOn discards a saved rename that was renamed once
// more without a save, after a colleague worked at the name that was saved.
//
// VALIDATES: AC-47: what the colleague sees is the saved draft, so that name counts.
// PREVENTS: a check of the last name only, which the colleague never saw.
func TestDiscardAsksWhenSavedMoveWentOn(t *testing.T) {
	c := discardStart(t, "copy")
	c.marie = c.login(t, overriddenOwner, 2)
	savedReuseMove(t, c.thomas, "rename", "moved", "final")
	draftRebuildSet(t, c.marie, "moved", "mtu", "1500")

	question := discardAsked(t, c, c.thomas, contract.DiscardRequest{})
	assert.Equal(t, []string{"interface dummy moved"}, question.Entries)
	assert.Contains(t, question.Problem, "in which marie changed settings")
}

// TestDiscardWaitsForColleaguesCommit discards a saved rename while the daemon
// applies the commit of the colleague who works in the renamed entry.
//
// VALIDATES: AC-41, AC-47: the discard is refused, with force too, and writes
// nothing.
// PREVENTS: a colleague told that a change was discarded which the daemon then
// publishes.
func TestDiscardWaitsForColleaguesCommit(t *testing.T) {
	c := discardStart(t, "rename")
	c.marie = c.login(t, overriddenOwner, 2)
	draftRebuildSet(t, c.marie, "moved", "mtu", "1500")
	_, _, err := c.marie.CommitSessionCandidateForce(time.Now())
	require.NoError(t, err)
	require.Equal(t, noteRunning, noteStateNow(c.marie, c.marie.session.ID))
	draft, filed := c.draft(t), c.changeFile(t)

	for _, request := range []contract.DiscardRequest{discardMoved, discardMoved.Forced()} {
		_, err := c.thomas.DiscardPending(request)
		require.ErrorIs(t, err, errCommitRunning)
		assert.Equal(t, draft, c.draft(t))
		assert.Equal(t, filed, c.changeFile(t))
		assert.Empty(t, c.notices(t, overriddenOwner))
	}
}
