// Related: draft_record.go -- the lines a saved draft keeps about itself

package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	draftTestSession = "thomas@ssh%2026-12-27T10:00:00Z"
	draftTestZoned   = "marie@fe80::1%eth0%2026-12-27T11:00:00Z"
	draftTestSetting = "#marie @local %2026-12-27T11:00:00Z ^1500 set interface dummy a mtu 9000"
	draftTestBody    = draftTestSetting + "\n"
)

// draftTestFull is a draft that holds every kind of line, in the order the
// writer prints them.
func draftTestFull() string {
	digest := DigestText([]byte("old")).String()
	return "# ze-draft\n" +
		"# ze-publishing " + draftTestSession + " " + digest + " " + DigestText([]byte("new")).String() + "\n" +
		"# ze-held #alice @web %2026-12-27T10:00:00Z new-config\n" +
		"# ze-held #marie @local %2026-12-27T11:00:00Z mixed-config\n" +
		"# ze-held " + baseTestOwner + "^" + digest + " delete-entry interface dummy x\n" +
		"# ze-held " + baseTestOwner + "^pending:interface/dummy create-entry interface dummy a unit 0\n" +
		"# ze-held " + baseTestOwner + "rename interface dummy sibling to target\n" +
		"# ze-held " + baseTestOwner + "deactivate-path interface dummy a\n" +
		"# ze-held " + baseTestOwner + "deactivate-path interface dummy a\n" +
		"# ze-overridden " + draftTestSession + " " + draftTestSetting + "\n" +
		"# ze-overridden done #marie @local %2026-12-27T11:00:00Z delete-entry interface dummy b\n" +
		"# ze-joined " + draftTestZoned + " interface dummy \"a b\" mtu\n" +
		draftTestBody
}

// VALIDATES: every line of the record is read and printed back exactly, in
// order and with its repeats, and a damaged one is refused by its number.
// PREVENTS: a saved operation that a rewrite of the draft forgets, so that the
// next save applies it again, and a damaged record that reads as nothing saved.
func TestDraftRecordRoundTrip(t *testing.T) {
	schema := baseTestSchema()

	t.Run("every kind of line", func(t *testing.T) {
		content := draftTestFull()
		tree, meta, record, err := ParseDraft(content, NewSetParser(schema))
		require.NoError(t, err)

		require.Len(t, record.Held, 5)
		assert.Equal(t, record.Held[3], record.Held[4], "a repeated operation is held twice")
		assert.False(t, record.Held[0].Base.IsZero())
		assert.Equal(t, ChangeBaselineNew, record.Baseline("alice@web%2026-12-27T10:00:00Z"))
		assert.Equal(t, ChangeBaselineMixed, record.Baseline("marie@local%2026-12-27T11:00:00Z"))
		assert.Equal(t, ChangeBaselineExisting, record.Baseline(draftTestSession))

		require.Len(t, record.Publishing, 1)
		assert.Equal(t, draftTestSession, record.Publishing[0].Session())
		replaced, named := record.Publishing[0].Replaced()
		assert.True(t, named)
		assert.Equal(t, DigestText([]byte("old")), replaced)
		published, named := record.Publishing[0].Published()
		assert.True(t, named)
		assert.Equal(t, DigestText([]byte("new")), published)

		require.Len(t, record.Overridden, 2)
		committer, waiting := record.Overridden[0].Committer()
		assert.True(t, waiting)
		assert.Equal(t, draftTestSession, committer)
		assert.Equal(t, "marie@local%2026-12-27T11:00:00Z", record.Overridden[0].Owner())
		assert.Equal(t, draftTestSetting, record.Overridden[0].Line())
		_, waiting = record.Overridden[1].Committer()
		assert.False(t, waiting)

		require.Len(t, record.Joined, 1)
		assert.Equal(t, draftTestZoned, record.Joined[0].Session())
		assert.Equal(t, EditTokens{"interface", "dummy", "a b", "mtu"}, record.Joined[0].Path())

		again, err := SerializeDraft(tree, meta, record, schema)
		require.NoError(t, err)
		assert.Equal(t, content, again)
	})

	t.Run("a move of an entry", func(t *testing.T) {
		held := "# ze-held " + baseTestOwner + "^pending:interface/dummy insert-entry interface dummy b before a\n"
		tree, meta, record, err := ParseDraft("# ze-draft\n"+held+draftTestBody, NewSetParser(schema))
		require.NoError(t, err)
		require.Len(t, record.Held, 1)
		assert.Equal(t, StructuralOpInsertEntry, record.Held[0].Type)
		again, err := SerializeDraft(tree, meta, record, schema)
		require.NoError(t, err)
		assert.Contains(t, again, held)
	})

	t.Run("no header is not nothing saved", func(t *testing.T) {
		_, _, record, err := ParseDraft("# ze-draft\n"+draftTestBody, NewSetParser(schema))
		require.NoError(t, err)
		assert.Empty(t, record.Held)

		for _, content := range []string{
			"", draftTestBody, "\n# ze-draft\n", " # ze-draft\n", "# ze-draft 2\n", "# ze-drafts\n",
			"# ze-held " + baseTestOwner + "rename interface dummy a to b\n",
		} {
			_, _, record, err := ParseDraft(content, NewSetParser(schema))
			require.ErrorIs(t, err, ErrDraftNoHeader, content)
			assert.Nil(t, record, content)
		}
	})

	digest := DigestText(nil).String()
	rename := baseTestOwner + "rename interface dummy a to b"
	refused := []struct{ name, line string }{
		{"unknown word", "# ze-heldd " + rename},
		{"plain comment", "# a comment"},
		{"empty comment", "#"},
		{"indented", " # ze-held " + rename},
		{"held setting", "# ze-held " + draftTestSetting},
		{"held nothing", "# ze-held"},
		{"held with no owner", "# ze-held rename interface dummy a to b"},
		{"held with a damaged digest", "# ze-held " + baseTestOwner + "^sha256:" + baseTestHidden + " delete-entry interface dummy a"},
		{"held cut short", "# ze-held " + baseTestOwner + "rename interface dummy " + baseTestHidden + " to"},
		{"held with spaces", "# ze-held " + baseTestOwner + "rename interface  dummy a to b"},
		{"held baseline with no owner", "# ze-held new-config"},
		{"note with one digest", "# ze-publishing " + draftTestSession + " " + digest},
		{"note with a short digest", "# ze-publishing " + draftTestSession + " none " + digest[:len(digest)-1]},
		{"note with a long digest", "# ze-publishing " + draftTestSession + " none " + digest + "0"},
		{"note that publishes nothing", "# ze-publishing " + draftTestSession + " " + digest + " none"},
		{"note that replaces unknown", "# ze-publishing " + draftTestSession + " unknown " + digest},
		{"note with no session", "# ze-publishing none " + digest},
		{"note with no time", "# ze-publishing thomas@ssh none " + digest},
		{"overridden with no committer", "# ze-overridden " + draftTestSetting},
		{"overridden with no owner", "# ze-overridden done set interface dummy a mtu " + baseTestHidden},
		{"overridden with no change", "# ze-overridden done #marie @local"},
		{"overridden comment", "# ze-overridden done #marie @local comment " + baseTestHidden},
		{"joined with no path", "# ze-joined " + draftTestSession},
		{"joined with no session", "# ze-joined interface dummy a mtu"},
		{"joined with an open quote", "# ze-joined " + draftTestSession + " interface dummy \"" + baseTestHidden},
	}
	for _, tt := range refused {
		t.Run("refused: "+tt.name, func(t *testing.T) {
			_, _, _, err := ParseDraft("# ze-draft\n\n"+tt.line+"\n"+draftTestBody, NewSetParser(schema))
			require.Error(t, err)
			require.NotErrorIs(t, err, ErrDraftNoHeader)
			assert.Contains(t, err.Error(), "line 3:")
			assert.NotContains(t, err.Error(), "ze-")
			assert.NotContains(t, err.Error(), baseTestHidden)
		})
	}

	t.Run("refused: said twice, or below the settings", func(t *testing.T) {
		note := "# ze-publishing " + draftTestSession + " none " + digest + "\n"
		joined := "# ze-joined " + draftTestSession + " interface dummy a mtu\n"
		baseline := "# ze-held " + baseTestOwner + "new-config\n"
		for _, two := range []string{note + note, joined + joined, baseline + baseline, draftTestBody + "# ze-held " + rename + "\n"} {
			_, _, _, err := ParseDraft("# ze-draft\n"+two, NewSetParser(schema))
			require.Error(t, err, two)
			assert.Contains(t, err.Error(), "line 3:", two)
		}
	})
}

// VALIDATES: the note has a form of its own for no configuration before and for
// no text to publish, and no digest stands for either.
// PREVENTS: a first commit that reads as one over an empty configuration.
func TestPublishingNoteForms(t *testing.T) {
	empty := DigestText(nil)

	first, err := NewFirstPublishingNote(draftTestSession, empty)
	require.NoError(t, err)
	_, named := first.Replaced()
	assert.False(t, named)

	overEmpty, err := NewPublishingNote(draftTestSession, empty, empty)
	require.NoError(t, err)
	replaced, named := overEmpty.Replaced()
	assert.True(t, named)
	assert.Equal(t, empty, replaced)

	resumed, err := first.WithoutPublished().ForSession(draftTestZoned)
	require.NoError(t, err)
	for _, note := range []PublishingNote{first, overEmpty, resumed} {
		content, err := SerializeDraft(NewTree(), NewMetaTree(), &DraftRecord{Publishing: []PublishingNote{note}}, baseTestSchema())
		require.NoError(t, err)
		_, _, record, err := ParseDraft(content, NewSetParser(baseTestSchema()))
		require.NoError(t, err)
		require.Len(t, record.Publishing, 1)
		assert.Equal(t, note, record.Publishing[0])
	}
	_, named = resumed.Published()
	assert.False(t, named)

	_, err = NewPublishingNote(draftTestSession, TextDigest{}, empty)
	require.Error(t, err)
	_, err = NewPublishingNote(draftTestSession, empty, TextDigest{})
	require.Error(t, err)
	_, err = NewFirstPublishingNote("thomas", empty)
	require.Error(t, err)
}

// VALIDATES: a record that cannot be read back is not written.
// PREVENTS: a draft that locks every account out of its saved changes.
func TestSerializeDraftRefusesWhatCannotBeRead(t *testing.T) {
	records := map[string]*DraftRecord{
		"no record":           nil,
		"a zero note":         {Publishing: []PublishingNote{{}}},
		"a zero change":       {Overridden: []OverriddenChange{{}}},
		"a zero setting":      {Joined: []JoinedSetting{{}}},
		"an ownerless rename": {Held: []StructuralOp{{Type: StructuralOpRename, ParentPath: EditTokens{"interface"}, ListName: "dummy", OldKey: "a", NewKey: "b"}}},
	}
	for name, record := range records {
		t.Run(name, func(t *testing.T) {
			content, err := SerializeDraft(NewTree(), NewMetaTree(), record, baseTestSchema())
			require.Error(t, err)
			assert.Empty(t, content)
		})
	}
}

// VALIDATES: only the saved operations of the session that are no longer pending
// go. One left of two equal ones keeps one, and those of others stay.
// PREVENTS: a discard of one toggle that drops its twin from the draft too.
func TestDraftRecordKeepHeld(t *testing.T) {
	other := "# ze-held #marie @local %2026-12-27T11:00:00Z rename interface dummy c to d\n"
	parser := NewSetParser(baseTestSchema())
	_, _, record, err := ParseDraft(strings.Replace(draftTestFull(), "# ze-overridden", other+"# ze-overridden", 1), parser)
	require.NoError(t, err)
	all := slices.Clone(record.Held)
	require.Len(t, all, 6)
	require.Equal(t, all[3], all[4], "the same operation twice")

	assert.False(t, record.KeepHeld(draftTestSession, all[:5]), "all are pending")
	assert.Equal(t, all, record.Held)
	assert.False(t, record.KeepHeld("alice@web%2026-12-27T10:00:00Z", nil), "she has a baseline and no operation")
	assert.Equal(t, all, record.Held)

	assert.True(t, record.KeepHeld(draftTestSession, []StructuralOp{all[4], all[0]}))
	assert.Equal(t, []StructuralOp{all[0], all[3], all[5]}, record.Held, "in the order of the draft")

	assert.True(t, record.KeepHeld(draftTestSession, nil))
	assert.Equal(t, all[5:], record.Held)
}

// VALIDATES: the new operations of a session are those whose line the draft
// lacks, repeats counted, in order, and no other session's.
// PREVENTS: a second toggle taken for the one that is saved, and a saved one
// applied to the saved settings again.
func TestDraftRecordNewOperations(t *testing.T) {
	_, _, record, err := ParseDraft(draftTestFull(), NewSetParser(baseTestSchema()))
	require.NoError(t, err)
	held := slices.Clone(record.Held)
	require.Equal(t, held[3], held[4], "the same operation twice")
	other := held[2]
	other.User = "marie"

	assert.Empty(t, record.NewOperations(draftTestSession, held))
	again := append(slices.Clone(held), other, held[3], held[2])
	assert.Equal(t, []StructuralOp{held[3], held[2]}, record.NewOperations(draftTestSession, again))
	assert.Equal(t, []StructuralOp{other}, record.NewOperations(other.SessionKey(), again))
	assert.Equal(t, held, record.Held, "nothing is changed")
}

// VALIDATES: a reader that does not know the record answers the same settings
// and the same format with it and without it.
// PREVENTS: the record of a draft being read as configuration.
func TestDraftRecordInvisibleToReaders(t *testing.T) {
	schema := baseTestSchema()
	content := draftTestFull()
	assert.Equal(t, DetectFormat(draftTestBody), DetectFormat(content))

	tree, meta, err := NewSetParser(schema).ParseWithMeta(content)
	require.NoError(t, err)
	assert.Equal(t, draftTestBody, SerializeSetWithMeta(tree, meta, schema))
	assert.NotContains(t, Serialize(tree, schema), "ze-")
}

// FuzzDraftRecord checks that whatever is read as a record is printed back as
// the same lines, and never panics.
func FuzzDraftRecord(f *testing.F) {
	for line := range strings.SplitSeq(draftTestFull(), "\n") {
		f.Add(line)
	}
	schema := baseTestSchema()
	f.Fuzz(func(t *testing.T, line string) {
		if strings.Contains(line, "\n") || trimTokenSpace(line) == "" {
			t.Skip("one line of the record")
		}
		record := &DraftRecord{}
		if record.readLine(schema, line) != nil {
			return
		}
		again, err := SerializeDraft(NewTree(), NewMetaTree(), record, schema)
		if err != nil {
			t.Fatalf("%q was read and cannot be written: %v", line, err)
		}
		if again != draftHeaderLine+"\n"+line+"\n" {
			t.Fatalf("%q was printed back as %q", line, again)
		}
	})
}
