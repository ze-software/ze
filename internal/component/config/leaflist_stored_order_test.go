// Design: docs/architecture/config/change-file-structural-ops.md -- a leaf-list prints its changes in the order they were stored

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLeafListPrintsStoredOrder prints and reads a leaf-list that holds the
// changes of a whole list and of single members, twice.
//
// VALIDATES: the members read back are those that the changes give in their
// stored order, each change keeps its owner, its own value and its place, and
// no change is printed twice.
// PREVENTS: a member delete printed after the whole list that was set since,
// which removes the member from that list when the text is read.
func TestLeafListPrintsStoredOrder(t *testing.T) {
	const alice, bob = "#alice @ssh %2026-01-01T10:00:00Z ", "#bob @ssh %2026-01-01T11:00:00Z "
	schema := NewSchema()
	schema.Define("bracket", &BracketLeafListNode{Type: TypeString})
	schema.Define("plain", &ValueOrArrayNode{Type: TypeString})
	for _, tt := range []struct {
		name  string
		lines []string
		leaf  string
		want  string
	}{
		{"bracket: a delete, then the list", []string{
			alice + "delete bracket two",
			alice + "set bracket [ one two three ]",
		}, "bracket", "one two three"},
		{"bracket: the list, then a delete", []string{
			alice + "set bracket [ one two three ]",
			alice + "delete bracket two",
		}, "bracket", "one three"},
		{"bracket: the delete of a colleague, then the list", []string{
			bob + "delete bracket two",
			alice + "set bracket [ one two three ]",
		}, "bracket", "one two three"},
		{"bracket: the list, then the delete of a colleague", []string{
			alice + "set bracket [ one two three ]",
			bob + "delete bracket two",
		}, "bracket", "one three"},
		{"bracket: every member deleted since", []string{
			alice + "set bracket [ one two ]",
			bob + "delete bracket one",
			bob + "delete bracket two",
		}, "bracket", ""},
		{"plain: the delete of a colleague, then the list", []string{
			bob + "delete plain two",
			alice + "replace-members plain [ one two three ]",
		}, "plain", "one two three"},
		{"plain: a member of a colleague, then the list", []string{
			bob + "set plain two",
			alice + "replace-members plain [ one three ]",
		}, "plain", "one three"},
		{"plain: the list, then the changes of a colleague", []string{
			alice + "replace-members plain [ one two three ]",
			bob + "delete plain two",
			bob + "set plain four",
		}, "plain", "one three four"},
		{"plain: the list deleted, then a member of a colleague", []string{
			alice + "delete plain",
			bob + "set plain four",
		}, "plain", "four"},
		{"plain: every member deleted since", []string{
			alice + "replace-members plain [ one two ]",
			bob + "delete plain one",
			bob + "delete plain two",
		}, "plain", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want := strings.Join(tt.lines, "\n") + "\n"
			text := want
			for range 2 {
				tree, meta, err := NewSetParser(schema).ParseWithMeta(text)
				require.NoError(t, err)
				assert.Equal(t, tt.want, strings.Join(tree.GetMultiValues(tt.leaf), " "))
				text = SerializeSetWithMeta(tree, meta, schema)
				assert.Equal(t, want, text)
			}
		})
	}
}

// TestLeafListCommittedLineComesFirst prints a list that nobody replaced and
// that one session deleted a member of.
//
// VALIDATES: the committed line, with the annotation of its commit or without
// one, says the members the list has now, and the delete follows it.
// PREVENTS: a member that comes back from the value an old annotation holds.
func TestLeafListCommittedLineComesFirst(t *testing.T) {
	schema := NewSchema()
	schema.Define("bracket", &BracketLeafListNode{Type: TypeString})
	for _, annotation := range []string{"", "#carol %2026-01-01T09:00:00Z "} {
		remove := "#bob @ssh %2026-01-01T11:00:00Z delete bracket two\n"
		tree, meta, err := NewSetParser(schema).ParseWithMeta(annotation + "set bracket [ one two three ]\n" + remove)
		require.NoError(t, err)
		assert.Equal(t, annotation+"set bracket [ one three ]\n"+remove, SerializeSetWithMeta(tree, meta, schema))
	}
}

// TestDeleteInAbsentContainerIsPrinted reads the delete of the only leaf of a
// container, where no line makes that container, and prints it twice.
//
// VALIDATES: the delete of a leaf, of a list and of one member stays, at each
// depth, with its owner.
// PREVENTS: a saved delete that is lost when a draft is read and written again,
// and a setting printed there, which would make the container again.
func TestDeleteInAbsentContainerIsPrinted(t *testing.T) {
	const alice = "#alice @ssh %2026-01-01T10:00:00Z "
	schema := NewSchema()
	schema.Define("outer", Container(
		Field("leaf", Leaf(TypeString)),
		Field("inner", Container(
			Field("bracket", &BracketLeafListNode{Type: TypeString}),
			Field("plain", &ValueOrArrayNode{Type: TypeString}),
		)),
	))
	for _, line := range []string{
		"delete outer leaf", "delete outer inner bracket", "delete outer inner plain", "delete outer inner plain two",
	} {
		t.Run(line, func(t *testing.T) {
			text := alice + line + "\n"
			for range 2 {
				tree, meta, err := NewSetParser(schema).ParseWithMeta(text)
				require.NoError(t, err)
				require.Nil(t, tree.GetContainer("outer"))
				text = SerializeSetWithMeta(tree, meta, schema)
				require.Equal(t, alice+line+"\n", text)
			}
		})
	}

	_, meta, err := NewSetParser(schema).ParseWithMeta(alice + "set outer leaf value\n")
	require.NoError(t, err)
	assert.Empty(t, SerializeSetWithMeta(NewTree(), meta, schema))
}
