package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// oneRowSchema has the shape of a static route through an interface: a route
// list whose entry holds a distance and a non-presence next container, next
// holding a hop list (no key name, so never grouped) and an interface list
// keyed by name whose entries take a weight and a description, which the
// printer groups (usesMultiBlockForm).
func oneRowSchema() *Schema {
	hop := List(TypeString, Field("weight", Leaf(TypeUint16)))
	iface := List(TypeString, Field("weight", Leaf(TypeUint16)), Field("description", Leaf(TypeString)))
	iface.KeyName = "name"
	next := Container(Field("hop", hop), Field("interface", iface))
	route := List(TypeString, Field("distance", Leaf(TypeUint32)), Field("next", next))

	// A ze:flatten container holding a list the printer groups: the flat form
	// refuses a positional list (canFlattenContainer), so the container
	// folds onto the one row or keeps its block.
	target := List(TypeString, Field("run", Leaf(TypeString)))
	target.KeyName = "name"
	bind := Container(Field("target", target))
	bind.Flatten = true

	schema := NewSchema()
	schema.Define("route", route)
	schema.Define("bind", bind)
	return schema
}

// formatOneRow parses input, prints it, and checks the round trip: the printed
// text parses back to the same tree and prints the same bytes again, which
// also holds every comment and inactive marker in place.
func formatOneRow(t *testing.T, input string) string {
	t.Helper()
	schema := oneRowSchema()
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	output := FormScreen.Serialize(tree, schema)

	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the printed text does not parse:\n%s", output)
	require.True(t, TreeEqual(tree, again), "the printed text parsed to another tree:\n%s", output)
	require.Equal(t, output, FormScreen.Serialize(again, schema), "a second format changed the text")
	return output
}

// TestSerializeOneRow checks which grouped lists the screen form (FormScreen)
// prints with their one entry on
// the list's own line.
//
// VALIDATES: a list the printer groups, holding one entry, prints that
// entry's row after the list name ("interface ppp0 2"), and a container whose
// only statement is that list folds onto the line ("next interface ppp0 2").
// Two entries keep the group. Every shape the one-line form could not read
// back keeps its block: a value missing before a later one, a deactivated
// entry, a deactivated value, a comment inside the entry. The entry's own
// comments stay on its line and keep the container's block. Each golden
// round-trips (formatOneRow).
// PREVENTS: `next {\n\tinterface {\n\t\tppp0 2\n\t}\n}` for one interface,
// and a fold that loses a value, a comment or an inactive marker.
func TestSerializeOneRow(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{
			name:  "one interface with nothing beneath it folds into next",
			input: "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext interface ppp0\n}\n",
		},
		{
			name:  "one interface with a weight folds into next with its weight",
			input: "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext interface ppp0 2\n}\n",
		},
		{
			name:  "the entry's block form prints the same line",
			input: "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext interface ppp0 2\n}\n",
		},
		{
			name:  "two values print in the list's child order",
			input: "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\tdescription uplink\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext interface ppp0 2 uplink\n}\n",
		},
		{
			name:  "a key and a value with spaces print quoted and read back whole",
			input: "route r1 {\n\tnext {\n\t\tinterface \"ppp 0\" {\n\t\t\tweight 2\n\t\t\tdescription \"to the isp\"\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext interface \"ppp 0\" 2 \"to the isp\"\n}\n",
		},
		{
			name:  "the anonymous entry keeps its block because default is not a valid key for every list",
			input: "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "two interfaces keep the group and next's block",
			input: "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0 2\n\t\t\teth0\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0 2\n\t\t\teth0\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "one interface beside a hop is its own line inside next's block",
			input: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface {\n\t\t\tppp0 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface ppp0 2\n\t}\n}\n",
		},
		{
			name:  "a value missing before a later one keeps the entry's block",
			input: "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\tdescription uplink\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\tdescription uplink\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "a deactivated entry keeps its block and its marker",
			input: "route r1 {\n\tnext {\n\t\tinactive: interface ppp0 {\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\tinactive: interface ppp0 {\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "a deactivated entry beside an active one keeps both blocks",
			input: "route r1 {\n\tnext {\n\t\tinactive: interface ppp0 {\n\t\t\tweight 2\n\t\t}\n\t\tinterface eth0 {\n\t\t\tweight 3\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\tinactive: interface ppp0 {\n\t\t\tweight 2\n\t\t}\n\t\tinterface eth0 {\n\t\t\tweight 3\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "a deactivated value keeps the entry's block and its marker",
			input: "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\tinactive: weight 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\tinactive: weight 2\n\t\t}\n\t}\n}\n",
		},
		{
			name:  "a comment inside the entry keeps its block",
			input: "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\t# primary\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\t# primary\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
		},
		{
			// The parser gives a comment read inside the group's braces to
			// the entry it closes (commentScope.end), as one above the group.
			name:  "a comment above the row inside the group goes above the line",
			input: "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\t# note\n\t\t\tppp0 2\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\t# note\n\t\tinterface ppp0 2\n\t}\n}\n",
		},
		{
			name:  "a comment after the row inside the group goes above the line",
			input: "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0 2 # isp\n\t\t}\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\t# isp\n\t\tinterface ppp0 2\n\t}\n}\n",
		},
		{
			name:  "a flattened container folds onto its list's one row",
			input: "bind {\n\ttarget lg {\n\t\trun x\n\t}\n}\n",
			want:  "bind target lg x\n",
		},
		{
			name:  "a flattened container keeps its block around a group of two",
			input: "bind {\n\ttarget lg {\n\t\trun x\n\t}\n\ttarget web {\n\t\trun y\n\t}\n}\n",
			want:  "bind {\n\ttarget {\n\t\tlg x\n\t\tweb y\n\t}\n}\n",
		},
		{
			name:  "the entry's own comments stay on its line and keep next's block",
			input: "route r1 {\n\tnext {\n\t\t# uplink\n\t\tinterface {\n\t\t\tppp0 2\n\t\t} # isp\n\t}\n}\n",
			want:  "route r1 {\n\tnext {\n\t\t# uplink\n\t\tinterface ppp0 2 # isp\n\t}\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, formatOneRow(t, tc.input))
		})
	}
}

// TestSerializeOneRowShortFormInput checks, at the parser, that the one-line
// forms read back exactly as the grouped form does.
//
// VALIDATES: `interface ppp0`, `interface ppp0 2`, `next interface ppp0` and
// `next interface ppp0 2` each parse to the tree their grouped form parses
// to, holding the key and the weight, and print as the one-line form.
// PREVENTS: a printed one-line form whose parse differs from the group it
// replaced, such as a weight read as a second key or dropped.
func TestSerializeOneRowShortFormInput(t *testing.T) {
	schema := oneRowSchema()
	for _, tc := range []struct{ name, grouped, short, weight string }{
		{
			name:    "interface ppp0",
			grouped: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface {\n\t\t\tppp0\n\t\t}\n\t}\n}\n",
			short:   "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface ppp0\n\t}\n}\n",
		},
		{
			name:    "interface ppp0 2",
			grouped: "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface {\n\t\t\tppp0 2\n\t\t}\n\t}\n}\n",
			short:   "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface ppp0 2\n\t}\n}\n",
			weight:  "2",
		},
		{
			name:    "next interface ppp0",
			grouped: "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0\n\t\t}\n\t}\n}\n",
			short:   "route r1 {\n\tnext interface ppp0\n}\n",
		},
		{
			name:    "next interface ppp0 2",
			grouped: "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0 2\n\t\t}\n\t}\n}\n",
			short:   "route r1 {\n\tnext interface ppp0 2\n}\n",
			weight:  "2",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fromGroup, err := NewParser(schema).Parse(tc.grouped)
			require.NoError(t, err)
			fromShort, err := NewParser(schema).Parse(tc.short)
			require.NoError(t, err)

			require.True(t, TreeEqual(fromGroup, fromShort), "the one-line form parsed to another tree")
			entries := fromShort.GetList("route")["r1"].GetContainer("next").GetList("interface")
			require.Len(t, entries, 1)
			entry := entries["ppp0"]
			require.NotNil(t, entry, "the one-line form stores the entry under its key")
			weight, held := entry.Get("weight")
			assert.Equal(t, tc.weight != "", held, "the weight is held only when the line carries it")
			assert.Equal(t, tc.weight, weight)

			require.Equal(t, FormScreen.Serialize(fromGroup, schema), FormScreen.Serialize(fromShort, schema))
			require.Equal(t, tc.short, FormScreen.Serialize(fromShort, schema))
		})
	}
}

// TestSerializeOneRowOtherPrinters checks the annotated and blame views.
//
// VALIDATES: `show` with and without a column writes the one-row lines
// FormScreen.Serialize writes, folded into next or beside a hop, and the blame view
// writes each as one line.
// PREVENTS: one display printing a one-entry group as a block another prints
// as one line.
func TestSerializeOneRowOtherPrinters(t *testing.T) {
	schema := oneRowSchema()
	input := "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface {\n\t\t\tppp0 2\n\t\t}\n\t}\n}\nroute r2 {\n\tnext {\n\t\tinterface {\n\t\t\teth0 3\n\t\t}\n\t}\n}\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)

	plain := FormScreen.Serialize(tree, schema)
	require.Contains(t, plain, "\t\tinterface ppp0 2\n")
	require.Contains(t, plain, "route r2 {\n\tnext interface eth0 3\n}\n")
	assert.Equal(t, plain, FormScreen.SerializeAnnotatedTree(tree, nil, schema, ShowColumns{}))

	annotated := FormScreen.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true})
	gutter := strings.Repeat(" ", annotatedChangesWidth+annotatedColumnSpacing)
	var body strings.Builder
	for line := range strings.SplitSeq(strings.TrimSuffix(annotated, "\n"), "\n") {
		text, ok := strings.CutPrefix(line, gutter)
		require.True(t, ok, "a line lacks the empty gutter: %q", line)
		body.WriteString(text)
		body.WriteByte('\n')
	}
	assert.Equal(t, plain, body.String())

	blame := SerializeBlame(tree, NewMetaTree(), schema)
	var rows []string
	for line := range strings.SplitSeq(blame, "\n") {
		if strings.Contains(line, "interface ") {
			rows = append(rows, strings.TrimSpace(line))
		}
	}
	assert.Equal(t, []string{"interface ppp0 2", "interface eth0 3"}, rows,
		"the blame view writes each one-entry group as its one line:\n%s", blame)
}

// TestListPrintsOneRowRefusals checks the predicate on the shapes the table
// above cannot reach through the parser.
//
// VALIDATES: one positional entry prints as one row; two entries keep the
// group; a list keyed by two leaves keeps its group though its one entry is
// positional.
// PREVENTS: the one-row line for a multi-key entry, whose first word is only
// part of its address.
func TestListPrintsOneRowRefusals(t *testing.T) {
	node := List(TypeString, Field("weight", Leaf(TypeUint16)))
	node.KeyName = "name"
	one := NewTree()
	one.Set("weight", "2")
	entries := map[string]*Tree{"ppp0": one}
	require.True(t, ListPrintsOneRow(entries, node))

	entries["eth0"] = NewTree()
	require.True(t, ListUsesMultiBlock(entries, node), "two positional entries are grouped")
	assert.False(t, ListPrintsOneRow(entries, node), "two entries keep the group")

	multi := List(TypeString, Field("peer", Leaf(TypeString)), Field("interface", Leaf(TypeString)))
	multi.KeyName = "peer interface"
	entry := NewTree()
	entry.Set("peer", "zulu")
	entry.Set("interface", "eth9")
	single := map[string]*Tree{"zulu": entry}
	require.True(t, ListUsesMultiBlock(single, multi), "the entry must be positional for this test to mean anything")
	assert.False(t, ListPrintsOneRow(single, multi), "a list keyed by two leaves keeps its group")
}
