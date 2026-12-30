// Design: docs/guide/config-editor.md -- `discard <path>` in the terminal: its answer and its audit row
// Related: model_commands_commit.go -- cmdDiscardSession
// Related: editor_take_out.go -- takeOutPath, what lies at a path
// Related: editor_discard_unsaved_rename_test.go -- what the discard leaves in the draft

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
)

const discardNothing = "you have no pending change at "

// TestDiscardCommandUnderUnsavedRename types a discard at the name that a rename
// gave, before the rename is saved, and types it once more.
//
// VALIDATES: the first one answers that it discarded, and its row holds the saved
// setting and nothing that it kept. The second is refused and has no row.
// PREVENTS: an answer and a row that disagree with what the next commit publishes.
func TestDiscardCommandUnderUnsavedRename(t *testing.T) {
	const command = "discard interface dummy moved mtu"
	ed := savedReplayEditor(t)
	unsavedRename(t, ed)
	m, recorder := auditRowModel(t, ed, "thomas")

	result, err := m.dispatchCommand(command)
	require.NoError(t, err)
	assert.Equal(t, "Discarded: interface dummy moved mtu", result.statusMessage)
	rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Detail, "interface dummy moved mtu 1310")
	assert.NotContains(t, rows[0].Detail, takeOutKeptID)

	_, err = m.dispatchCommand(command)
	require.ErrorContains(t, err, discardNothing+"interface dummy moved mtu")
	assert.Len(t, recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard}), 1)
}

// TestDiscardCommandThatBringsSettingsBack discards a rename and a deletion that
// are not saved. Two settings that were saved before them are pending again, so as
// many changes are pending as before.
//
// VALIDATES: the discard is answered as done, and has its row.
// PREVENTS: a discard judged by the number of pending changes, which says that
// nothing was discarded.
func TestDiscardCommandThatBringsSettingsBack(t *testing.T) {
	ed := savedReplayEditor(t)
	draftRebuildSet(t, ed, "sibling", "mtu", "1310")
	draftRebuildSet(t, ed, "sibling", "description", "typed")
	draftMarkerSave(t, ed, 1)
	savedReuseMove(t, ed, "rename", "sibling", "moved")
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("moved")))
	require.Len(t, ed.PendingChanges(ed.session.ID), 2)
	m, recorder := auditRowModel(t, ed, "thomas")

	result, err := m.dispatchCommand("discard interface dummy moved")
	require.NoError(t, err)
	assert.Equal(t, "Discarded: interface dummy moved", result.statusMessage)
	assert.Len(t, recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard}), 1)
	assert.ElementsMatch(t, []string{"set interface dummy sibling mtu", "set interface dummy sibling description"},
		pendingKinds(ed, ed.session.ID))
}

// TestDiscardCommandOfOneMember discards one member of a leaf-list that was set or
// deleted, saved or not, beside a change of another member.
//
// VALIDATES: the change of that member goes and the other one is committed.
// PREVENTS: a member that is found only when an operation names it.
func TestDiscardCommandOfOneMember(t *testing.T) {
	list := savedReuseCommunity("first")
	set := func(member string) func(*Editor) error {
		return func(ed *Editor) error { return ed.SetValue(list, "send", member) }
	}
	insert := func(ed *Editor) error {
		return ed.InsertLeafListValue(list, "send", "extended", config.InsertLast, "")
	}
	for _, tc := range []struct {
		name          string
		first, second func(*Editor) error
		discard       string
	}{
		{"set beside a set", set("large"), set("extended"), "large"},
		{"set beside an insert", set("large"), insert, "large"},
		{"deleted beside a set", func(ed *Editor) error {
			return ed.DeleteByPath(append(savedReuseCommunity("first"), "send", "standard"))
		}, set("extended"), "standard"},
	} {
		for _, saved := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: "/unsaved", true: "/first one saved"}[saved], func(t *testing.T) {
				ed := savedReuseSeedGroups(t)
				require.NoError(t, tc.first(ed))
				if saved {
					draftMarkerSave(t, ed, 1)
				}
				require.NoError(t, tc.second(ed))
				m, recorder := auditRowModel(t, ed, "thomas")

				path := strings.Join(append(savedReuseCommunity("first"), "send", tc.discard), " ")
				result, err := m.dispatchCommand("discard " + path)
				require.NoError(t, err)
				assert.Equal(t, "Discarded: "+path, result.statusMessage)
				assert.Len(t, recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard}), 1)
				for _, change := range ed.PendingChanges(ed.session.ID) {
					assert.NotEqual(t, tc.discard, change.Member)
				}
				committed := walkPath(savedReplayCommitted(t, ed), ed.schema, list)
				require.NotNil(t, committed)
				assert.ElementsMatch(t, []string{"standard", "extended"}, committed.GetMultiValues("send"))
			})
		}
	}
}

// TestDiscardCommandOfWholeList assigns a whole leaf-list, and discards one of its
// members and then the list.
//
// VALIDATES: the assignment has no path below the list, so the first is refused and
// changes nothing. The path of the list takes it.
// PREVENTS: a discard of one member that drops the others with it.
func TestDiscardCommandOfWholeList(t *testing.T) {
	list := strings.Join(append(savedReuseCommunity("first"), "send"), " ")
	for _, saves := range []int{0, 1} {
		t.Run(map[int]string{0: "unsaved", 1: "saved"}[saves], func(t *testing.T) {
			ed := savedReuseSeedGroups(t)
			require.NoError(t, ed.setWholeLeafList(savedReuseCommunity("first"), "send", []string{"extended", "large"}))
			draftMarkerSave(t, ed, saves)
			m, _ := auditRowModel(t, ed, "thomas")

			_, err := m.dispatchCommand("discard " + list + " large")
			require.ErrorContains(t, err, discardNothing+list+" large")
			require.Len(t, ed.PendingChanges(ed.session.ID), 1)

			_, err = m.dispatchCommand("discard " + list)
			require.NoError(t, err)
			assert.Empty(t, ed.PendingChanges(ed.session.ID))
			savedReuseRequireGroupSends(t, ed, ed.tree, "first")
		})
	}
}

// TestDiscardMemberAsItWasTyped sets a host address, which is stored with its
// prefix length, and discards it in the words of the set.
//
// VALIDATES: the same member after `set` and after `discard` is one member.
// PREVENTS: a refusal over a change that is pending.
func TestDiscardMemberAsItWasTyped(t *testing.T) {
	forEachAddressLeaf(t, func(t *testing.T, leaf string, family addressFamily) {
		ed := openInsertSession(t, addressSeed(leaf, []string{family.seed}))
		require.NoError(t, ed.SetValue(addressTermWhen, leaf, family.host))
		pending := ed.PendingChanges(ed.session.ID)
		require.Len(t, pending, 1)
		require.Equal(t, family.stored, pending[0].Member)
		m, _ := auditRowModel(t, ed, "thomas")

		_, err := m.dispatchCommand("discard " + strings.Join(addressTermWhen, " ") + " " + leaf + " " + family.host)
		require.NoError(t, err)
		assert.Empty(t, ed.PendingChanges(ed.session.ID))
	})
}

// TestConflictFixNamesTheMember asks for the path that a `fix:` line gives for a
// member that was set, and for an assignment of the whole list.
//
// VALIDATES: the first has the list and the member, quoted where a command needs
// it, and the second the list alone. TestDiscardCommandOfOneMember types such paths.
// PREVENTS: a fix that drops every change of the list for one member.
func TestConflictFixNamesTheMember(t *testing.T) {
	list := strings.Join(append(savedReuseCommunity("first"), "send"), " ")
	for _, member := range []string{"extended", "a b"} {
		change := config.PendingChange{Kind: config.PendingChangeSet, Path: list, Value: member, Member: member}
		assert.Equal(t, list+" "+config.QuoteIfNeeded(member), discardPathOf(change))
	}
	assert.Equal(t, list, discardPathOf(config.PendingChange{Kind: config.PendingChangeSet, Path: list, Value: "[ a b ]"}))
}
