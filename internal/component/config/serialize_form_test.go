package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// formatFileForm parses input, prints it in the file form and checks what
// every saved text owes: Serialize is FormFile, the print parses back to the
// same tree and prints the same bytes again, and the screen's short form of
// the same tree parses back to that tree too and formats to the same file.
func formatFileForm(t *testing.T, schema *Schema, input string) string {
	t.Helper()
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	output := Serialize(tree, schema)
	require.Equal(t, output, FormFile.Serialize(tree, schema), "Serialize prints the file form")

	again, err := NewParser(schema).Parse(output)
	require.NoError(t, err, "the file form does not parse:\n%s", output)
	require.True(t, TreeEqual(tree, again), "the file form parsed to another tree:\n%s", output)
	require.Equal(t, output, Serialize(again, schema), "a second format changed the text")

	screen := FormScreen.Serialize(tree, schema)
	fromScreen, err := NewParser(schema).Parse(screen)
	require.NoError(t, err, "the screen form does not parse:\n%s", screen)
	require.True(t, TreeEqual(tree, fromScreen), "the screen form parsed to another tree:\n%s", screen)
	require.Equal(t, output, Serialize(fromScreen, schema), "the screen form formats to another file")
	return output
}

// TestSerializeFileFormKeepsEveryBlock checks the form every saved or
// formatted text holds.
//
// VALIDATES: Serialize, the printer of `ze config fmt`, `ze config migrate`,
// a commit, a backup and an archive, writes a list entry in its block and a
// grouped list in its group even when the input is the screen's short form:
// `next hop 192.0.2.1` formats to `next { hop 192.0.2.1 { } }` and `next
// interface ppp0 2` to `next { interface { ppp0 2 } }`. A container's one
// leaf stays on its line, as it did before the short forms existed. Each
// golden round-trips, and the short form of the same tree reads back to the
// same tree (formatFileForm).
// PREVENTS: a short form reaching a saved file (Thomas, voice-transcribed:
// "Save document in the yang format don't collapse neither"), and a parser
// that refuses the short form an operator types.
func TestSerializeFileFormKeepsEveryBlock(t *testing.T) {
	for _, tc := range []struct {
		name   string
		schema *Schema
		input  string
		want   string
	}{
		{
			name:   "a key-only hop keeps its block and next's",
			schema: edgeFoldSchema(),
			input:  "route r1 {\n\tdistance 250\n\tnext hop 192.0.2.1\n}\n",
			want:   "route r1 {\n\tdistance 250\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
		},
		{
			name:   "a route with nothing beneath it keeps its block",
			schema: edgeFoldSchema(),
			input:  "route r2\n",
			want:   "route r2 {\n}\n",
		},
		{
			name:   "two key-only hops keep a block each, in the order written",
			schema: edgeFoldSchema(),
			input:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.2\n\t\thop 192.0.2.1\n\t}\n}\n",
			want:   "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.2 {\n\t\t}\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
		},
		{
			name:   "a deactivated next keeps its marker on its block",
			schema: edgeFoldSchema(),
			input:  "route r1 {\n\tdistance 5\n\tinactive: next hop 192.0.2.1\n}\n",
			want:   "route r1 {\n\tdistance 5\n\tinactive: next {\n\t\thop 192.0.2.1 {\n\t\t}\n\t}\n}\n",
		},
		{
			name:   "a quoted key prints quoted on its block's opening line",
			schema: edgeFoldSchema(),
			input:  "route r1 {\n\tnext hop \"a b\"\n}\n",
			want:   "route r1 {\n\tnext {\n\t\thop \"a b\" {\n\t\t}\n\t}\n}\n",
		},
		{
			name:   "a presence container keeps its key-only entry's block",
			schema: edgeFoldSchema(),
			input:  "tracked {\n\tprobe p1\n}\n",
			want:   "tracked {\n\tprobe p1 {\n\t}\n}\n",
		},
		{
			name:   "a grouped list's one entry keeps its group and its container's block",
			schema: edgeFoldSchema(),
			input:  "pool member m1\n",
			want:   "pool {\n\tmember {\n\t\tm1\n\t}\n}\n",
		},
		{
			name:   "a container's one leaf stays on its line",
			schema: edgeFoldSchema(),
			input:  "auth {\n\tusername u\n}\n",
			want:   "auth username u\n",
		},
		{
			name:   "one interface with nothing beneath it keeps its group",
			schema: oneRowSchema(),
			input:  "route r1 {\n\tnext interface ppp0\n}\n",
			want:   "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0\n\t\t}\n\t}\n}\n",
		},
		{
			name:   "one interface with a weight keeps its group",
			schema: oneRowSchema(),
			input:  "route r1 {\n\tnext interface ppp0 2\n}\n",
			want:   "route r1 {\n\tnext {\n\t\tinterface {\n\t\t\tppp0 2\n\t\t}\n\t}\n}\n",
		},
		{
			name:   "one interface beside a hop keeps its group, and the hop its block",
			schema: oneRowSchema(),
			input:  "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1\n\t\tinterface ppp0 2\n\t}\n}\n",
			want:   "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t\tinterface {\n\t\t\tppp0 2\n\t\t}\n\t}\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, formatFileForm(t, tc.schema, tc.input))
		})
	}
}

// TestSerializeKeepsInactiveMarkersInGroupedLists checks a deactivated entry
// and a deactivated value of a list the printer groups.
//
// VALIDATES: in the file form and in the screen form, a list holding a
// deactivated entry or a deactivated value prints one block per entry, each
// `inactive:` marker on its own statement, and the print reads back with the
// entry still deactivated.
// PREVENTS: the group's positional row, which has no place for the marker,
// printing a deactivated entry or value as active, so that formatting a file
// reactivated it.
func TestSerializeKeepsInactiveMarkersInGroupedLists(t *testing.T) {
	schema := oneRowSchema()
	for _, tc := range []struct {
		name     string
		text     string
		inactive bool
	}{
		{
			name:     "a deactivated entry",
			text:     "route r1 {\n\tnext {\n\t\tinactive: interface ppp0 {\n\t\t\tweight 2\n\t\t}\n\t}\n}\n",
			inactive: true,
		},
		{
			name:     "a deactivated entry beside an active one",
			text:     "route r1 {\n\tnext {\n\t\tinactive: interface ppp0 {\n\t\t\tweight 2\n\t\t}\n\t\tinterface eth0 {\n\t\t\tweight 3\n\t\t}\n\t}\n}\n",
			inactive: true,
		},
		{
			name: "a deactivated value",
			text: "route r1 {\n\tnext {\n\t\tinterface ppp0 {\n\t\t\tinactive: weight 2\n\t\t}\n\t}\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := formatFileForm(t, schema, tc.text)
			require.Equal(t, tc.text, output, "the file form")

			tree, err := NewParser(schema).Parse(tc.text)
			require.NoError(t, err)
			require.Equal(t, tc.text, FormScreen.Serialize(tree, schema), "the screen form")

			again, err := NewParser(schema).Parse(output)
			require.NoError(t, err)
			entry := again.GetList("route")["r1"].GetContainer("next").GetList("interface")["ppp0"]
			require.NotNil(t, entry, "the entry survives the format")
			assert.Equal(t, tc.inactive, entry.IsInactive(), "the entry's marker after the format")
		})
	}
}

// TestSerializeAnnotatedFollowsTheForm checks the view with a metadata gutter
// in the file form, which a compare with a column on prints.
//
// VALIDATES: FormFile.SerializeAnnotatedTree writes, with no column, the text
// Serialize writes, and with the changes column on, the empty gutter followed
// by each line Serialize writes: every key-only hop in its block, next in its
// block.
// PREVENTS: a compare with a column on printing `next hop 192.0.2.3` or a bare
// `hop 192.0.2.1` line, the short forms a compare never shows.
func TestSerializeAnnotatedFollowsTheForm(t *testing.T) {
	schema := edgeFoldSchema()
	input := "route r1 {\n\tdistance 5\n\tnext {\n\t\thop 192.0.2.1 {\n\t\t}\n\t\thop 192.0.2.2 {\n\t\t}\n\t}\n}\n" +
		"route r2 {\n\tnext {\n\t\thop 192.0.2.3 {\n\t\t}\n\t}\n}\n"
	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)
	plain := Serialize(tree, schema)
	require.Equal(t, input, plain, "the input is its own file form")
	assert.Equal(t, plain, FormFile.SerializeAnnotatedTree(tree, nil, schema, ShowColumns{}))

	annotated := FormFile.SerializeAnnotatedTree(tree, NewMetaTree(), schema, ShowColumns{Changes: true})
	gutter := strings.Repeat(" ", annotatedChangesWidth+annotatedColumnSpacing)
	var body strings.Builder
	for line := range strings.SplitSeq(strings.TrimSuffix(annotated, "\n"), "\n") {
		text, ok := strings.CutPrefix(line, gutter)
		require.True(t, ok, "a line lacks the empty gutter: %q", line)
		body.WriteString(text)
		body.WriteByte('\n')
	}
	assert.Equal(t, plain, body.String())
}

// TestSerializeRefusesAnUnnamedForm checks the zero Form.
//
// VALIDATES: printing a list in a form no caller named panics as a Ze defect.
// PREVENTS: the zero value printing as one of the two forms, so that a caller
// that forgot its surface saved a short form or showed full blocks unnoticed.
func TestSerializeRefusesAnUnnamedForm(t *testing.T) {
	schema := edgeFoldSchema()
	tree, err := NewParser(schema).Parse("route r2 {\n}\n")
	require.NoError(t, err)
	var unnamed Form
	assert.Panics(t, func() { unnamed.Serialize(tree, schema) })
}
