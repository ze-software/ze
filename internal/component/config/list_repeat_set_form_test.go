package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// repeatedShadeTree answers a root holding `top shade red` twice, as the
// hierarchical parser stores `inactive: shade red { label old }` followed by
// `shade red { label new }`: the deactivated entry under `red`, the active one
// under the generated key `red#1`. The shade list is keyed by an enumeration
// (red, blue), so its key leaf refuses the generated key as typed.
func repeatedShadeTree(t *testing.T) *Tree {
	t.Helper()
	shades := NewTree()
	deactivated := NewTree()
	deactivated.Set("label", "old")
	deactivated.SetInactive(true)
	active := NewTree()
	active.Set("label", "new")
	shades.AddListEntry("shade", "red", deactivated)
	shades.AddListEntry("shade", "red", active)
	require.Equal(t, "red", shades.ListEntryKey("shade", "red#1"), "the second entry is stored under a generated key")
	root := NewTree()
	root.SetContainer("top", shades)
	return root
}

// requireRepeatedShade asserts tree holds the two entries repeatedShadeTree
// built, each with its own activation and label, in the order written.
func requireRepeatedShade(t *testing.T, tree *Tree, form string) {
	t.Helper()
	top := tree.GetContainer("top")
	require.NotNil(t, top, "top, read from:\n%s", form)
	require.Equal(t, []string{"red", "red"}, writtenKeys(top, "shade"), "read from:\n%s", form)
	entries := top.GetListOrdered("shade")
	assert.True(t, entries[0].Value.IsInactive(), "the entry written first stays deactivated, read from:\n%s", form)
	assert.False(t, entries[1].Value.IsInactive(), "the entry written second stays active, read from:\n%s", form)
	first, _ := entries[0].Value.Get("label")
	second, _ := entries[1].Value.Get("label")
	assert.Equal(t, "old", first, "the deactivated entry keeps its value, read from:\n%s", form)
	assert.Equal(t, "new", second, "the active entry keeps its value, read from:\n%s", form)
}

// TestSetFormRoundTripsADeactivatedTwin prints a deactivated entry and an
// active one written under one key in set form, and reads the text back.
//
// VALIDATES: the set form addresses the repeat by its storage key, opens it
// with its record line, and reads back to two entries written under the key,
// each with its own activation and values; the file form of the tree read
// back is the file form of the tree printed.
// PREVENTS: both entries written as lines of `shade red`, which the set
// parser merges into one deactivated entry holding the active entry's values.
func TestSetFormRoundTripsADeactivatedTwin(t *testing.T) {
	schema := refusalSchema()
	tree := repeatedShadeTree(t)

	set := SerializeSet(tree, schema)
	assert.Contains(t, set, "set top shade \"red#1\" !list-key red\n", "the record line of the repeat:\n%s", set)
	assert.Contains(t, set, "set top shade \"red#1\" label new\n", "the repeat's own line:\n%s", set)
	assert.Contains(t, set, "set top shade red label old\n", "the first entry's line:\n%s", set)
	assert.Less(t, strings.Index(set, "!list-key"), strings.Index(set, "label new"), "the record line comes first:\n%s", set)

	again, err := NewSetParser(schema).Parse(set)
	require.NoError(t, err, "the set form does not parse:\n%s", set)
	requireRepeatedShade(t, again, set)
	assert.Equal(t, Serialize(tree, schema), Serialize(again, schema), "the set form read back to another tree:\n%s", set)
}

// TestSetMetaFormRoundTripsADeactivatedTwin is the same round trip through the
// set form with metadata, the form a session commit and the editor's working
// content write.
//
// VALIDATES: SerializeSetWithMeta and ParseWithMeta keep a deactivated entry
// and an active one written under one key as two entries.
// PREVENTS: a session commit that deactivates the active entry and overwrites
// the deactivated entry's values with the active entry's.
func TestSetMetaFormRoundTripsADeactivatedTwin(t *testing.T) {
	schema := refusalSchema()
	tree := repeatedShadeTree(t)

	text := SerializeSetWithMeta(tree, NewMetaTree(), schema)
	assert.Contains(t, text, "set top shade \"red#1\" !list-key red\n", "the record line of the repeat:\n%s", text)

	again, _, err := NewSetParser(schema).ParseWithMeta(text)
	require.NoError(t, err, "the set form with metadata does not parse:\n%s", text)
	requireRepeatedShade(t, again, text)
	assert.Equal(t, Serialize(tree, schema), Serialize(again, schema), "the set form read back to another tree:\n%s", text)
	assert.Equal(t, text, SerializeSetWithMeta(again, NewMetaTree(), schema), "the tree read back prints another text")
}

// TestSetLineReachesARepeatOnATypedKey types the generated key of a repeat
// the tree holds, on a list whose key leaf refuses that spelling.
//
// VALIDATES: a set line naming the generated key of a stored repeat sets the
// repeat's leaf and leaves the first entry as it was.
// PREVENTS: the line refused as an enumeration value, so no set line reaches
// a repeat on a list keyed by a typed leaf. A key that only ends like a
// generated one, stored with no record, stays refused
// (TestSetLineKeyOnStoredEntryStaysRefused).
func TestSetLineReachesARepeatOnATypedKey(t *testing.T) {
	root := repeatedShadeTree(t)
	parser := NewSetParser(refusalSchema())

	require.NoError(t, parser.parseLine(root, "set top shade red#1 label changed", 1))

	shades := root.GetContainer("top").GetList("shade")
	repeat, _ := shades["red#1"].Get("label")
	first, _ := shades["red"].Get("label")
	assert.Equal(t, "changed", repeat, "the repeat holds the value")
	assert.Equal(t, "old", first, "the first entry is unchanged")
	assert.Len(t, shades, 2, "no entry is created")
}

// TestSetFormRefusesTwoActiveEntriesUnderOneKey reads a record line that
// declares a second active entry under a key an active entry holds.
//
// VALIDATES: the set parser refuses the repeat once the text is read, as the
// hierarchical parser refuses a duplicate list key, and its fix is the line
// that deactivates the repeat.
// PREVENTS: a record line admitting two active entries under one key, which
// no file form holds and which a reader of the lowered map sees as a second
// entry under a generated name.
func TestSetFormRefusesTwoActiveEntriesUnderOneKey(t *testing.T) {
	text := "set top shade red label first\n" +
		"set top shade \"red#1\" !list-key red\n" +
		"set top shade \"red#1\" label second\n"

	_, err := NewSetParser(refusalSchema()).Parse(text)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate list key for shade: red is written twice and both entries are active")
	assert.True(t, strings.HasSuffix(err.Error(), "\nfix: inactive top shade \"red#1\""), err.Error())

	_, _, err = NewSetParser(refusalSchema()).ParseWithMeta(text)
	require.Error(t, err, "the set form with metadata refuses it too")
}

// TestSetFormAcceptsARepeatALaterLineDeletes reads a record line that declares
// a second active entry under a key an active entry holds, then a delete line
// that removes that repeat before the text ends.
//
// VALIDATES: a repeat that is gone when the text is judged is not refused
// (declaredRepeat.refusal answers nil for it, the guard
// refuseUnadmittedRepeats relies on), and the list keeps the one entry left.
// PREVENTS: a text that ends with one entry under the key refused as a
// duplicate, because the repeat a later line deleted is still judged.
func TestSetFormAcceptsARepeatALaterLineDeletes(t *testing.T) {
	text := "set top shade red label first\n" +
		"set top shade \"red#1\" !list-key red\n" +
		"set top shade \"red#1\" label second\n" +
		"delete top shade \"red#1\"\n"

	tree, err := NewSetParser(refusalSchema()).Parse(text)
	require.NoError(t, err, "a repeat deleted before the text ends is refused")
	shades := tree.GetContainer("top").GetList("shade")
	require.Len(t, shades, 1, "only the first entry is left")
	label, _ := shades["red"].Get("label")
	assert.Equal(t, "first", label, "the first entry keeps its value")

	_, _, err = NewSetParser(refusalSchema()).ParseWithMeta(text)
	require.NoError(t, err, "the set form with metadata accepts it too")
}

// TestSetFormRecordLineNamesAGeneratedKey reads a record line whose storage
// key is not one the tree generates for the key it names.
//
// VALIDATES: a record line files an entry only under `<key>#<number>`.
// PREVENTS: a record line that makes any entry print under another key.
func TestSetFormRecordLineNamesAGeneratedKey(t *testing.T) {
	for _, storage := range []string{"blue", "red#0", "red#01", "red#x", "red#"} {
		_, err := NewSetParser(refusalSchema()).Parse("set top shade \"" + storage + "\" !list-key red\n")
		require.Error(t, err, "storage key %q", storage)
		assert.Contains(t, err.Error(), "!list-key names the key red", "storage key %q", storage)
	}
}
