// Design: docs/architecture/config/change-file-structural-ops.md -- what a forced commit took, until its owner was told
// Related: draft_record.go -- OverriddenChange, and the notes whose fate the lines share

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	draftOverriddenOwner  = "marie@local%2026-12-27T11:00:00Z"
	draftOverriddenSecond = "#marie @local %2026-12-27T11:00:00Z set hostname edge"
	draftOverriddenDelete = "#marie @local %2026-12-27T11:00:00Z delete-entry interface dummy b"
)

// draftOverriddenLine is the line that says who takes a change. by is a
// session, or done.
func draftOverriddenLine(by, change string) string { return "# ze-overridden " + by + " " + change }

// draftOverriddenRecord reads a draft in which the commits of thomas and bob
// each take one change of marie, and a third change is settled. The operation
// is one that thomas saved.
func draftOverriddenRecord(t *testing.T) (record *DraftRecord, thomas, bob string) {
	t.Helper()
	saved := followTestOp("thomas", 10, "a")
	thomas, bob = saved.SessionKey(), followTestOp("bob", 10, "a").SessionKey()
	content := "# ze-draft\n" +
		notesTestNote(t, thomas, "by thomas").text() + "\n" +
		notesTestNote(t, bob, "by bob").text() + "\n" +
		"# ze-held " + formatStructuralLine(saved) + "\n" +
		draftOverriddenLine(thomas, draftTestSetting) + "\n" +
		draftOverriddenLine(bob, draftOverriddenSecond) + "\n" +
		draftOverriddenLine(draftDone, draftOverriddenDelete) + "\n"
	require.True(t, MayHoldOverriddenChange([]byte(content)))
	_, _, record, err := ParseDraft(content, NewSetParser(baseTestSchema()))
	require.NoError(t, err)
	require.Len(t, record.Overridden, 3)
	return record, thomas, bob
}

// draftOverriddenText answers the lines of the record as the draft holds them,
// and checks that they are read back as they were.
func draftOverriddenText(t *testing.T, record *DraftRecord) []string {
	t.Helper()
	content, err := SerializeDraft(NewTree(), NewMetaTree(), record, baseTestSchema())
	require.NoError(t, err)
	assert.Equal(t, len(record.Overridden) != 0, MayHoldOverriddenChange([]byte(content)))
	_, _, again, err := ParseDraft(content, NewSetParser(baseTestSchema()))
	require.NoError(t, err)
	require.Len(t, again.Overridden, len(record.Overridden))
	lines := make([]string, 0, len(again.Overridden))
	for i := range again.Overridden {
		assert.Equal(t, record.Overridden[i], again.Overridden[i])
		lines = append(lines, again.Overridden[i].text())
	}
	return lines
}

// TestDraftOverriddenLines settles, moves and drops the changes that one of two
// commits takes.
//
// VALIDATES: AC-51: each step touches the lines of the named commit alone, and
// the draft is read back as it was written. A settled line keeps the change and
// its owner, and names no commit. Dropping a note drops the lines of its commit,
// and a settled line stays. A copy of the record changes on its own.
// PREVENTS: a colleague who is never told what a commit took, because the lines
// went with the note of another commit, and a change that a refused commit
// still takes.
func TestDraftOverriddenLines(t *testing.T) {
	record, thomas, bob := draftOverriddenRecord(t)
	byThomas := draftOverriddenLine(thomas, draftTestSetting)
	byBob := draftOverriddenLine(bob, draftOverriddenSecond)
	settled := draftOverriddenLine(draftDone, draftOverriddenDelete)
	before := []string{byThomas, byBob, settled}
	require.Equal(t, before, draftOverriddenText(t, record))

	t.Run("taken by one commit", func(t *testing.T) {
		taken := record.OverriddenBy(thomas)
		require.Len(t, taken, 1)
		assert.Equal(t, draftTestSetting, taken[0].Line())
		assert.Equal(t, draftOverriddenOwner, taken[0].Owner())
		committer, named := taken[0].Committer()
		assert.True(t, named)
		assert.Equal(t, thomas, committer)
		assert.Empty(t, record.OverriddenBy(draftOverriddenOwner), "the owner is no committer")
	})

	t.Run("settled", func(t *testing.T) {
		changed := record.Clone()
		changed.SettleOverridden(thomas)
		assert.Equal(t, []string{draftOverriddenLine(draftDone, draftTestSetting), byBob, settled}, draftOverriddenText(t, changed))
		_, named := changed.Overridden[0].Committer()
		assert.False(t, named)
		assert.Equal(t, draftOverriddenOwner, changed.Overridden[0].Owner())
		require.True(t, changed.DropNote(thomas))
		assert.Len(t, changed.Overridden, 3, "marie is still to be told")
	})

	t.Run("moved", func(t *testing.T) {
		changed := record.Clone()
		later := followTestOp("thomas", 11, "a").SessionKey()
		changed.MoveOverridden(thomas, later)
		assert.Equal(t, []string{draftOverriddenLine(later, draftTestSetting), byBob, settled}, draftOverriddenText(t, changed))
	})

	t.Run("dropped with the note", func(t *testing.T) {
		changed := record.Clone()
		require.True(t, changed.DropNote(thomas))
		assert.Equal(t, []string{byBob, settled}, draftOverriddenText(t, changed))
	})

	t.Run("dropped by the caller", func(t *testing.T) {
		changed := record.Clone()
		assert.False(t, changed.DropOverridden(func(OverriddenChange) bool { return false }))
		assert.True(t, changed.DropOverridden(func(OverriddenChange) bool { return true }))
		assert.Empty(t, draftOverriddenText(t, changed))
	})

	assert.Equal(t, before, draftOverriddenText(t, record), "a copy changed the record it is of")
}

// TestDraftOverriddenFollowsResume has the change file say that a later session
// of thomas took over his operation, as a resume that stopped halfway leaves it.
//
// VALIDATES: AC-51: the lines go to the later session together with the note,
// and those of another commit stay.
// PREVENTS: a line that names a session with no note, which would count as a
// commit that was refused, so the colleague's change comes back.
func TestDraftOverriddenFollowsResume(t *testing.T) {
	record, thomas, bob := draftOverriddenRecord(t)
	later := followTestOp("thomas", 11, "a")

	record.FollowOwners([]StructuralOp{later})

	_, noted := record.NoteOf(later.SessionKey())
	require.True(t, noted)
	assert.Empty(t, record.OverriddenBy(thomas))
	taken := record.OverriddenBy(later.SessionKey())
	require.Len(t, taken, 1)
	assert.Equal(t, draftTestSetting, taken[0].Line())
	assert.Len(t, record.OverriddenBy(bob), 1)
}
