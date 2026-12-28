// Design: docs/architecture/config/change-file-structural-ops.md -- one note for each session
// Related: draft_record.go -- NoteOf, SetNote, FollowOwners and readLine
// Related: draft_follow_owners_test.go -- followTestOp

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// notesTestNote answers the note of a commit of session from old to published.
func notesTestNote(t *testing.T, session, published string) PublishingNote {
	t.Helper()
	note, err := NewPublishingNote(session, DigestText([]byte("old")), DigestText([]byte(published)))
	require.NoError(t, err)
	return note
}

// TestDraftHoldsNoteOfEachSession prints a record with the notes of two
// sessions, reads it back, and has thomas resume in a later session.
//
// VALIDATES: AC-41, AC-42: each session has its own note, a second one of the
// same session replaces the first, and dropping one leaves the other. After the
// resume the note of thomas is under the later session and names no text to
// publish, and that of marie is as it was.
// PREVENTS: a commit that makes Ze forget the unfinished one of a colleague, and
// a resume that takes the note of a colleague along.
func TestDraftHoldsNoteOfEachSession(t *testing.T) {
	schema := baseTestSchema()
	earlier, later := followTestOp("thomas", 10, "a"), followTestOp("thomas", 11, "a")
	colleague := followTestOp("marie", 10, "b")
	thomas := notesTestNote(t, earlier.SessionKey(), "by thomas")
	marie := notesTestNote(t, colleague.SessionKey(), "by marie")
	written := &DraftRecord{Held: []StructuralOp{earlier, colleague}}
	written.SetNote(notesTestNote(t, earlier.SessionKey(), "by thomas before"))
	written.SetNote(marie)
	written.SetNote(thomas)

	content, err := SerializeDraft(NewTree(), NewMetaTree(), written, schema)
	require.NoError(t, err)
	assert.True(t, MayHoldPublishingNote([]byte(content)))
	tree, meta, record, err := ParseDraft(content, NewSetParser(schema))
	require.NoError(t, err)
	assert.Equal(t, []PublishingNote{thomas, marie}, record.Publishing)
	again, err := SerializeDraft(tree, meta, record, schema)
	require.NoError(t, err)
	assert.Equal(t, content, again)

	record.FollowOwners([]StructuralOp{later})

	require.Len(t, record.Publishing, 2)
	_, found := record.NoteOf(earlier.SessionKey())
	assert.False(t, found, "the note stayed behind")
	moved, found := record.NoteOf(later.SessionKey())
	require.True(t, found)
	replaced, named := moved.Replaced()
	assert.True(t, named)
	assert.Equal(t, DigestText([]byte("old")), replaced)
	_, named = moved.Published()
	assert.False(t, named, "no text shows that all changes of the later session are published")
	kept, found := record.NoteOf(colleague.SessionKey())
	require.True(t, found)
	assert.Equal(t, marie, kept)

	assert.True(t, record.DropNote(later.SessionKey()))
	assert.False(t, record.DropNote(later.SessionKey()))
	assert.Equal(t, []PublishingNote{marie}, record.Publishing)
}

// TestDraftRefusesTwoNotesOfOneSession reads a draft in which one session has
// two notes, with that of a colleague between them.
//
// VALIDATES: the draft is refused, and the refusal names the second one by its
// line.
// PREVENTS: Ze picking one of two answers to what became of a commit.
func TestDraftRefusesTwoNotesOfOneSession(t *testing.T) {
	thomas, marie := followTestOp("thomas", 10, "a"), followTestOp("marie", 10, "b")
	content := "# ze-draft\n" +
		notesTestNote(t, thomas.SessionKey(), "one").text() + "\n" +
		notesTestNote(t, marie.SessionKey(), "one").text() + "\n" +
		notesTestNote(t, thomas.SessionKey(), "two").text() + "\n"

	_, _, record, err := ParseDraft(content, NewSetParser(baseTestSchema()))
	require.ErrorIs(t, err, errDraftTwice)
	assert.ErrorContains(t, err, "line 4:")
	assert.Nil(t, record)
}
