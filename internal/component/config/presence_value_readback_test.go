// Related: setparser.go -- presenceValue, the value form of a presence container on a line
// Related: parser_diagnostics.go -- syntaxRefusal, which SplitLine looks through
// Related: draft_record.go -- unreadableSetting, what a draft that cannot be read back says

package config

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: a presence container written as a word in a file (`mode off;`, as
// `graceful-restart disable;` is), active or deactivated, is the same after the
// set form, and after a saved draft, was written and read.
// PREVENTS: a word that the file parser takes, the set printers write and the set
// readers refuse, so that no draft of that configuration can be saved.
func TestPresenceValueReadsBack(t *testing.T) {
	schema := readbackSchema()
	for name, tc := range map[string]struct{ file, line string }{
		"active":          {"box { mode off; }", "set box mode off\n"},
		"deactivated":     {"box { inactive: mode off; }", "nop box mode off\n"},
		"quoted word":     {`box { mode "two words"; }`, "set box mode \"two words\"\n"},
		"beside settings": {"box { mode off; count 4; }", "set box mode off\n"},
	} {
		t.Run(name, func(t *testing.T) {
			tree, err := NewParser(schema).Parse(tc.file)
			require.NoError(t, err)
			want := Serialize(tree, schema)

			text := SerializeSet(tree, schema)
			assert.Contains(t, text, tc.line)
			read, err := NewSetParser(schema).Parse(text)
			require.NoError(t, err, text)
			assert.Equal(t, want, Serialize(read, schema))

			draft, err := SerializeDraft(tree, NewMetaTree(), &DraftRecord{}, schema)
			require.NoError(t, err)
			saved, _, _, err := ParseDraft(draft, NewSetParser(schema))
			require.NoError(t, err, draft)
			assert.Equal(t, want, Serialize(saved, schema))
		})
	}
}

// VALIDATES: a word that a session set on a presence container is read back from
// the draft and from the change file as the change of that session.
// PREVENTS: `set ... graceful-restart disable` in the editor, whose change file
// nobody could read.
func TestPresenceValueKeepsItsOwner(t *testing.T) {
	schema := readbackSchema()
	change := MetaEntry{
		User: "thomas", Source: "ssh", Value: "off",
		Time: time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC),
	}
	tree, meta := NewTree(), NewMetaTree()
	tree.GetOrCreateContainer("box").Set("mode", "off")
	meta.GetOrCreateContainer("box").SetEntry("mode", change)

	draft, err := SerializeDraft(tree, meta, &DraftRecord{}, schema)
	require.NoError(t, err)
	_, saved, _, err := ParseDraft(draft, NewSetParser(schema))
	require.NoError(t, err, draft)
	changes := SerializeChangeFile(tree, meta, nil, schema)
	_, filed, _, err := ParseCandidateChangeFile(changes, schema)
	require.NoError(t, err, changes)
	for _, read := range []*MetaTree{saved, filed} {
		box := read.GetContainer("box")
		require.NotNil(t, box)
		assert.Equal(t, []MetaEntry{change}, box.GetAllEntries("mode"))
	}
}

// VALIDATES: a line that gives a presence container more than one word, or names a
// setting of its block with no value, is still refused, by both set readers. The
// refusal has its line apart from its text, and says what to write.
// PREVENTS: the value form that takes what it should not, and a refusal whose line
// SplitLine cannot find, so that nobody can name the setting.
func TestPresenceRefusalNamesItsLine(t *testing.T) {
	schema := readbackSchema()
	for name, tc := range map[string]struct{ line, want string }{
		"two words":               {"set box mode off now", "  write: mode { level VALUE; }"},
		"a setting with no value": {"set box mode level", "expects exactly one value"},
	} {
		t.Run(name, func(t *testing.T) {
			input := "set box count 4\n" + tc.line + "\n"
			_, plainErr := NewSetParser(schema).Parse(input)
			_, _, metaErr := NewSetParser(schema).ParseWithMeta(input)
			for _, err := range []error{plainErr, metaErr} {
				require.Error(t, err)
				line, message := SplitLine(err)
				assert.Equal(t, 2, line)
				assert.Contains(t, message, tc.want)
				assert.NotContains(t, message, "line 2")
				assert.Equal(t, 1, strings.Count(err.Error(), "line 2: "), err.Error())
			}
		})
	}
}

// VALIDATES: the refusal of a draft that cannot be read back says what kind of
// fault the reader met and gives a command, and repeats nothing of the value. A
// setting of the committed configuration gets a command that can remove it.
// PREVENTS: "a setting to save cannot be read back" with nothing to go on, a secret
// in that message, and a `discard` that removes nothing.
func TestUnreadableDraftSaysTheKindOfFault(t *testing.T) {
	schema := readbackSchema()
	const owner = "#thomas @ssh "
	for name, tc := range map[string]struct{ line, fault, fix string }{
		"an unknown word": {
			owner + "set box mode " + baseTestHidden + " now", "names no setting there", "discard box mode",
		},
		"an unknown word in a committed line": {
			"set box mode " + baseTestHidden + " now", "names no setting there", "delete box mode",
		},
		"an unknown section": {
			owner + "set " + baseTestHidden + " now", "names no setting there", "discard all",
		},
		"a value of another type": {
			owner + "set box count " + baseTestHidden, "does not have the form", "discard box count",
		},
		"an open quote": {
			owner + `set box count "` + baseTestHidden, "no closing quote", "discard all",
		},
		"a damaged owner": {
			owner + "^sha256:" + baseTestHidden + " set box count 4", "who made the change", "discard all",
		},
	} {
		t.Run(name, func(t *testing.T) {
			content := draftHeaderLine + "\n" + tc.line + "\n"
			_, _, err := NewSetParser(schema).ParseWithMeta(content)
			require.Error(t, err)
			refusal := unreadableSetting(content, err, schema)
			assert.Contains(t, refusal.Why(), tc.fault)
			assert.Equal(t, tc.fix, refusal.Fix())
			assert.NotContains(t, refusal.Error(), baseTestHidden)
		})
	}

	refusal := unreadableSetting(draftHeaderLine+"\n", errors.New(baseTestHidden), schema)
	assert.Contains(t, refusal.Why(), "cannot tell which line")
	assert.Equal(t, "discard all", refusal.Fix())
	assert.NotContains(t, refusal.Error(), baseTestHidden)
}
