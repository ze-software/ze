// Design: docs/architecture/config/syntax.md — entries written under one key
// Related: list_repeat.go -- the record line and its refusals
// Related: serialize_annotated.go -- serializeAnnotatedSetList, serializeAnnotatedSetInlineList

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// annotatedSetLines answers the lines of a set view with columns whose gutter
// is blank (no metadata), with the gutter removed.
func annotatedSetLines(view string) []string {
	var lines []string
	for line := range strings.Lines(view) {
		lines = append(lines, strings.TrimLeft(strings.TrimSuffix(line, "\n"), " "))
	}
	return lines
}

// inlineRepeatSchema is a root inline list route, one word of key and one
// next-hop leaf.
func inlineRepeatSchema() *Schema {
	schema := NewSchema()
	schema.Define("route", InlineList(TypeString, Field("next-hop", Leaf(TypeString))))
	return schema
}

// TestAnnotatedSetAddressesARepeatByItsStorageKey prints a deactivated entry
// and an active one written under one key in the set view with columns.
//
// VALIDATES: the set view with columns addresses each entry as the set form
// does (serializeSetList, serializeSetInlineList): the repeat by its storage
// key, opened by its record line, so each line names one entry, in a keyed
// list and in an inline list.
// PREVENTS: both entries printed under the key as written, two entries under
// one address that a paste of the lines merges into one.
func TestAnnotatedSetAddressesARepeatByItsStorageKey(t *testing.T) {
	columns := ShowColumns{Author: true}

	view := SerializeAnnotatedSet(repeatedShadeTree(t), NewMetaTree(), refusalSchema(), columns)
	lines := annotatedSetLines(view)
	assert.Contains(t, lines, `set top shade "red#1" !list-key red`, "the record line of the repeat:\n%s", view)
	assert.Contains(t, lines, `set top shade "red#1" label new`, "the repeat's own line:\n%s", view)
	assert.Contains(t, lines, "set top shade red label old", "the first entry's line:\n%s", view)
	assert.NotContains(t, lines, "set top shade red label new", "the repeat printed under the first entry's address:\n%s", view)
	assert.Less(t, strings.Index(view, "!list-key"), strings.Index(view, "label new"), "the record line comes first:\n%s", view)

	routes := NewTree()
	first := NewTree()
	first.Set("next-hop", "192.0.2.1")
	first.SetInactive(true)
	second := NewTree()
	second.Set("next-hop", "192.0.2.2")
	routes.AddListEntry("route", "alpha", first)
	routes.AddListEntry("route", "alpha", second)
	view = SerializeAnnotatedSet(routes, NewMetaTree(), inlineRepeatSchema(), columns)
	lines = annotatedSetLines(view)
	assert.Contains(t, lines, `set route "alpha#1" !list-key alpha`, "the record line of the inline repeat:\n%s", view)
	assert.Contains(t, lines, `set route "alpha#1" next-hop 192.0.2.2`, "the inline repeat's own line:\n%s", view)
	assert.Contains(t, lines, "set route alpha next-hop 192.0.2.1", "the first inline entry's line:\n%s", view)
}

// TestRecordLineRefusalsCarryAFix reads each record line the set parser
// refuses.
//
// VALIDATES: every record-line refusal ends with a fix line, and a fix that is
// a set line parses and files the repeat under a generated key with the key
// it names recorded.
// PREVENTS: a refusal that says what is wrong and leaves the operator to guess
// the line that is right (ai/rules/user-facing-errors.md).
func TestRecordLineRefusalsCarryAFix(t *testing.T) {
	for _, tc := range []struct {
		name   string
		schema func() *Schema
		text   string
		first  string // the first line of the refusal, unchanged
		fix    string // the set line the refusal proposes
		list   []string
	}{
		{
			name: "no key", schema: refusalSchema,
			text:  "set top shade \"red#1\" !list-key\n",
			first: `shade red#1: !list-key is followed by no key`,
			fix:   `set top shade "red#1" !list-key red`, list: []string{"top", "shade"},
		},
		{
			name: "two keys", schema: refusalSchema,
			text:  "set top shade \"red#1\" !list-key red blue\n",
			first: `shade red#1: !list-key is followed by more than one key`,
			fix:   `set top shade "red#1" !list-key red`, list: []string{"top", "shade"},
		},
		{
			name: "not a generated key", schema: refusalSchema,
			text:  "set top shade red label first\nset top shade blue !list-key red\n",
			first: `shade blue: !list-key names the key red`,
			fix:   `set top shade "red#1" !list-key red`, list: []string{"top", "shade"},
		},
		{
			name: "inline list, no key", schema: inlineRepeatSchema,
			text:  "set route \"alpha#1\" !list-key\n",
			first: `route alpha#1: !list-key is followed by 0 words`,
			fix:   `set route "alpha#1" !list-key alpha`, list: []string{"route"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewSetParser(tc.schema()).Parse(tc.text)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.first, err.Error())
			_, fix, found := strings.Cut(err.Error(), "\nfix: ")
			require.True(t, found, "the refusal carries no fix: %s", err.Error())
			require.Equal(t, tc.fix, fix)

			tree, err := NewSetParser(tc.schema()).Parse(fix + "\n")
			require.NoError(t, err, "the fix does not parse: %s", fix)
			holder := tree
			for _, name := range tc.list[:len(tc.list)-1] {
				holder = holder.GetContainer(name)
				require.NotNil(t, holder, name)
			}
			name := tc.list[len(tc.list)-1]
			_, isRepeat := holder.listRepeat(name, storageKeys(holder, name)[0])
			assert.True(t, isRepeat, "the fix files a repeat: %v", storageKeys(holder, name))
		})
	}
}

// TestRecordLineAfterTheEntryNamesTheMove reads a record line for an entry an
// earlier line already filed under its own key.
//
// VALIDATES: the refusal ends with a fix that names the move: the record line
// goes above every other line of the entry.
// PREVENTS: a refusal with no fix.
func TestRecordLineAfterTheEntryNamesTheMove(t *testing.T) {
	text := "set bgp peer \"edge#1\" session capability route-refresh enable\n" +
		"set bgp peer \"edge#1\" !list-key edge\n"
	_, err := NewSetParser(refusalSchema()).Parse(text)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "an earlier line wrote this entry under the key edge#1")
	assert.True(t, strings.HasSuffix(err.Error(), "\nfix: move this !list-key line above every other line of bgp peer \"edge#1\""),
		err.Error())
}
