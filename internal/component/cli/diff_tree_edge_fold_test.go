package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestUnfoldedRest checks the match of a display line that opens a line the
// validated text folded.
//
// VALIDATES: `authentication {` opens `authentication user alice` and
// answers `\tuser alice` one tab deeper; a line that is not such an opening
// answers no match.
// PREVENTS: validation hints dropped for a lone user whose display-only
// password row unfolds its container.
func TestUnfoldedRest(t *testing.T) {
	rest, ok := unfoldedRest("\t\tauthentication {", "\t\tauthentication user alice")
	require.True(t, ok)
	assert.Equal(t, "\t\t\tuser alice", rest)

	// A leaf fold opened by a pending password row: the validated text writes
	// `basic-auth username u`, the display opens basic-auth to add the row.
	rest, ok = unfoldedRest("\t\tbasic-auth {", "\t\tbasic-auth username u")
	require.True(t, ok)
	assert.Equal(t, "\t\t\tusername u", rest)

	_, ok = unfoldedRest("\t\tauthentication user alice", "\t\tauthentication user alice")
	assert.False(t, ok, "a line that opens no block is the caller's plain match")
	_, ok = unfoldedRest("\t\tauth {", "\t\tauthentication user alice")
	assert.False(t, ok, "a head that is not a whole word of the folded line")
	_, ok = unfoldedRest("\tpeer A {", "\tpeer A {")
	assert.False(t, ok, "a line that opens a block folds nothing")
	_, ok = unfoldedRest("\tpeer A {", "\tpeer A B {")
	assert.False(t, ok, "another entry's opening line is not this row's short form")
}

// TestUnfoldedPositionsKeepsTheHintOnTheStatementRow checks a display that
// opens two lines of the validated text to hold a display-only password row,
// with the expected map written out.
//
// VALIDATES: `authentication {`, `user alice {`, the password row and the two
// closing rows against `authentication user alice` place only the `user
// alice {` row on that line; `basic-auth {`, the password row, `username u`
// and `}` against `basic-auth username u` place only the `username u` row,
// though the password row comes first; the rows after them keep their own
// lines; a validated line no row opens answers not complete.
// PREVENTS: a hint drawn on the opening `authentication {` row or on the
// password row, which name another statement, and a closing row of an opened
// block read as the validated text's next `}`.
func TestUnfoldedPositionsKeepsTheHintOnTheStatementRow(t *testing.T) {
	rows := []string{
		"system {",
		"\tauthentication {",
		"\t\tuser alice {",
		"\t\t\tplaintext-password SECRET-DATA",
		"\t\t}",
		"\t}",
		"\tbasic-auth {",
		"\t\tplaintext-password SECRET-DATA",
		"\t\tusername u",
		"\t}",
		"\thost-name r1",
		"}",
	}
	validated := []string{
		"system {",
		"\tauthentication user alice",
		"\tbasic-auth username u",
		"\thost-name r1",
		"}",
	}

	positions, complete := unfoldedPositions(rows, validated)
	assert.True(t, complete)
	assert.Equal(t, map[int]int{1: 1, 3: 2, 9: 3, 11: 4, 12: 5}, positions)

	_, complete = unfoldedPositions(rows[:11], validated)
	assert.False(t, complete, "the validated text's closing line has no row")
}

// edgeFoldDiffCase is one change-view comparison: the diff lines want, and
// the working text whose lines the non-removed diff lines must match.
type edgeFoldDiffCase struct {
	name               string
	original, modified string
	want               []diffLine
}

// runEdgeFoldDiffCases checks each case's diff lines, then the map
// renderDiffLines builds onto the working text (assertEdgeFoldMapping). The
// working text is the screen's (config.FormScreen), short forms included: it
// is what the editor hands the mapper (Model.candidateConfigView passes
// Editor.DisplayContentAtPath) and what the validator numbers
// (Editor.ContentAtPath).
func runEdgeFoldDiffCases(t *testing.T, schema *config.Schema, cases []edgeFoldDiffCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines, err := computeTreeAnnotatedDiff(tc.original, tc.modified, schema)
			require.NoError(t, err)
			assert.Equal(t, tc.want, lines)

			tree, err := config.NewParser(schema).Parse(tc.modified)
			require.NoError(t, err)
			assertEdgeFoldMapping(t, lines, config.FormScreen.Serialize(tree, schema))
		})
	}
}

// assertEdgeFoldMapping walks the rows that are not removed against the
// working text's lines, in order, and checks renderDiffLines's map for each.
// It reads the shapes with its own string checks, never with the reader the
// mapper uses, so the mapper does not decide its own expectations.
//
// A row equal to the next working line maps to that line. Every other row
// opens the next working line, which prints on one line what the rows print
// as blocks:
//
//   - `peer A {` and its `}` against `peer A`, a key-only entry: the opening
//     row maps to the line, the closing row to none.
//   - `bgp {`, `router-id 192.0.2.2`, `}` against `bgp router-id 192.0.2.2`;
//     `next {`, `hop 192.0.2.1 {`, `}`, `}` against `next hop 192.0.2.1`;
//     `next {`, `interface {`, `ppp0 2`, `}`, `}` against `next interface
//     ppp0 2`. Each opening row holds the line's next words, one tab deeper
//     than the row before it, and maps to none. The row of the statement the
//     line ends on maps to the line, so the line's validation hint stays on
//     the screen. Each closing row maps to none.
//
// The words of those rows, in order, are exactly the working line. A removed
// row maps to no working line, and every working line that holds a statement
// is consumed once.
func assertEdgeFoldMapping(t *testing.T, lines []diffLine, working string) {
	t.Helper()
	_, mapping := renderDiffLines(lines, working)
	source := splitDiffLines(working)
	next := 0             // index into source of the next working line to consume
	var closings []string // the closing rows the opened blocks owe, innermost last
	owed := ""            // the words of the opened line no row printed yet
	indent := ""          // the indentation the next row of the opened line has
	for i, line := range lines {
		display := i + 1
		position, mapped := mapping[display]
		if line.Marker == diffRemoved {
			assert.False(t, mapped, "removed row %q maps to working line %d", line.Text, position)
			continue
		}
		if len(closings) > 0 && owed == "" {
			require.Equal(t, closings[len(closings)-1], line.Text, "the row after the opened line's statement is not its closing row:\n%s", working)
			assert.False(t, mapped, "closing row %q of the opened block maps to line %d", line.Text, position)
			closings = closings[:len(closings)-1]
			continue
		}
		if len(closings) > 0 {
			statement, indented := strings.CutPrefix(line.Text, indent)
			require.True(t, indented, "row %q is not one level under the row that opened the line:\n%s", line.Text, working)
			head, opens := strings.CutSuffix(statement, " {")
			if head == owed {
				assert.True(t, mapped, "row %q, the statement the working line ends on, maps to no line:\n%s", line.Text, working)
				assert.Equal(t, next, position, "row %q maps to line %d, want %d:\n%s", line.Text, position, next, working)
				owed = ""
				if opens {
					closings = append(closings, indent+"}")
				}
				continue
			}
			inner, holds := strings.CutPrefix(owed, head+" ")
			require.True(t, opens, "row %q is not the statement %q the working line still owes:\n%s", line.Text, owed, working)
			require.True(t, holds, "row %q opens no block of the words %q the working line still owes:\n%s", line.Text, owed, working)
			assert.False(t, mapped, "opening row %q of the opened block maps to line %d", line.Text, position)
			closings = append(closings, indent+"}")
			owed = inner
			indent += "\t"
			continue
		}
		for next < len(source) && isCommentOrBlankLine(source[next]) {
			next++
		}
		require.Less(t, next, len(source), "row %q has no working line left:\n%s", line.Text, working)
		short := source[next]
		next++
		if line.Text == short {
			assert.Equal(t, next, position, "row %q maps to line %d, want %d:\n%s", line.Text, position, next, working)
			continue
		}
		head, opens := strings.CutSuffix(line.Text, " {")
		require.True(t, opens, "row %q differs from working line %q:\n%s", line.Text, short, working)
		rowIndent := head[:len(head)-len(strings.TrimLeft(head, "\t"))]
		closings = append(closings, rowIndent+"}")
		if head == short {
			assert.Equal(t, next, position, "row %q, a key-only entry's block, maps to line %d, want %d:\n%s", line.Text, position, next, working)
			continue
		}
		inner, holds := strings.CutPrefix(short, head+" ")
		require.True(t, holds, "row %q does not open working line %q:\n%s", line.Text, short, working)
		assert.False(t, mapped, "opening row %q of the opened block maps to line %d", line.Text, position)
		owed = inner
		indent = rowIndent + "\t"
	}
	assert.Empty(t, owed, "the opened block never printed the statement its line ends on")
	assert.Empty(t, closings, "the opened block never closed")
	for next < len(source) && isCommentOrBlankLine(source[next]) {
		next++
	}
	assert.Equal(t, len(source), next, "working lines no row stands for:\n%s", working)
}

// TestRenderDiffLinesMapsScreenShortForms checks the line map of full-block
// rows against a working text that prints the screen's three short forms,
// with the expected map written out.
//
// VALIDATES: `next {` then `hop 192.0.2.2 {` against `next hop 192.0.2.2`
// maps the hop's row to that line, trailing comment or not; `next {`,
// `interface {`, `ppp0 2` against `next interface ppp0 2` maps the `ppp0 2`
// row; `peer A {` against the key-only `peer A` maps that row; every opening
// row above the statement, every closing row of an opened block and every
// removed row map to none; the rows after each short form map to their own
// lines.
// PREVENTS: the validation hint of a statement the screen folds dropped from
// the change view, and the closing `}` of an opened block taken for a later
// `}` of the working text, which puts every hint after it on another row.
func TestRenderDiffLinesMapsScreenShortForms(t *testing.T) {
	diffs := []diffLine{
		{diffUnchanged, "route 10.0.0.0/8 {"},
		{diffUnchanged, "\tnext {"},
		{diffRemoved, "\t\thop 192.0.2.1 {"},
		{diffRemoved, "\t\t}"},
		{diffUnchanged, "\t\thop 192.0.2.2 {"},
		{diffUnchanged, "\t\t}"},
		{diffUnchanged, "\t}"},
		{diffUnchanged, "}"},
		{diffAdded, "route 10.0.1.0/24 {"},
		{diffAdded, "\tnext {"},
		{diffAdded, "\t\tinterface {"},
		{diffAdded, "\t\t\tppp0 2"},
		{diffAdded, "\t\t}"},
		{diffAdded, "\t}"},
		{diffAdded, "}"},
		{diffUnchanged, "peers {"},
		{diffUnchanged, "\tpeer A {"},
		{diffUnchanged, "\t}"},
		{diffUnchanged, "\tpeer B {"},
		{diffUnchanged, "\t\tweight 5"},
		{diffUnchanged, "\t}"},
		{diffUnchanged, "}"},
	}
	working := "route 10.0.0.0/8 {\n" +
		"\tnext hop 192.0.2.2 # the survivor\n" +
		"}\n" +
		"route 10.0.1.0/24 {\n" +
		"\tnext interface ppp0 2\n" +
		"}\n" +
		"peers {\n" +
		"\tpeer A\n" +
		"\tpeer B {\n" +
		"\t\tweight 5\n" +
		"\t}\n" +
		"}\n"

	_, mapping := renderDiffLines(diffs, working)
	assert.Equal(t, map[int]int{
		1: 1, 5: 2, 8: 3,
		9: 4, 12: 5, 15: 6,
		16: 7, 17: 8, 19: 9, 20: 10, 21: 11, 22: 12,
	}, mapping)
}

// TestRenderDiffLinesMapsAnOpenedContainer checks the line map of a
// container the change view opened into its block while the working text
// prints it on one line, followed by a block the working text prints as one.
//
// VALIDATES: the opened block's leaf row (`\trouter-id 192.0.2.2`) maps to
// the working line `bgp router-id 192.0.2.2`; its opening and closing rows
// and its removed rows map to none; the `next` block after it maps row for
// row, its own `next {` taken as a plain block, not an opening.
// PREVENTS: the opened container's validation hint dropped, and its closing
// `}` row taken for the next `}` in the working text, which would push every
// later row past its own line.
func TestRenderDiffLinesMapsAnOpenedContainer(t *testing.T) {
	diffs := []diffLine{
		{diffUnchanged, "bgp {"},
		{diffModified, "\trouter-id 192.0.2.2"},
		{diffRemoved, "\tpeer A {"},
		{diffRemoved, "\t}"},
		{diffUnchanged, "}"},
		{diffUnchanged, "next {"},
		{diffUnchanged, "\thop 192.0.2.1 {"},
		{diffUnchanged, "\t}"},
		{diffUnchanged, "}"},
	}
	working := "bgp router-id 192.0.2.2\nnext {\n\thop 192.0.2.1 {\n\t}\n}\n"

	_, mapping := renderDiffLines(diffs, working)
	assert.Equal(t, map[int]int{2: 1, 6: 2, 7: 3, 8: 4, 9: 5}, mapping)
}

// TestTreeDiffEdgeFold checks that the change view never folds: a key-only
// list entry, and a container holding only such an entry, print in full
// blocks, and a statement the working text no longer holds still shows.
//
// VALIDATES: an added, a changed and an unchanged key-only entry each print
// as `peer A {` and `}`; a container whose only statement is a key-only
// entry keeps its `bgp {` block, with what it lost as removed rows inside it;
// a one-leaf container (`bgp router-id`, the inline form that predates the
// edge fold) is one modified line only when its leaf was revalued in place,
// and opens into its block when it lost another statement (a whole peer),
// its leaf row then mapping to the working line `bgp router-id 192.0.2.2`.
// PREVENTS: the short form of the screen (`peer A`, `bgp peer A`) in the
// change view (syntax.md, "Design decisions": "Show compare never
// collapse"), and a deleted statement hidden behind one `~` line.
func TestTreeDiffEdgeFold(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	withRemote := "bgp {\n\trouter-id 192.0.2.1\n\tpeer A {\n\t\tconnection {\n\t\t\tremote {\n\t\t\t\tip 192.0.2.9\n\t\t\t}\n\t\t}\n\t}\n}\n"
	keyOnly := "bgp {\n\trouter-id 192.0.2.1\n\tpeer A {\n\t}\n}\n"
	noPeer := "bgp {\n\trouter-id 192.0.2.1\n}\n"
	peerAlone := "bgp {\n\tpeer A {\n\t}\n}\n"
	otherRouterID := "bgp {\n\trouter-id 192.0.2.2\n}\n"

	runEdgeFoldDiffCases(t, schema, []edgeFoldDiffCase{
		{
			name:     "added",
			original: noPeer,
			modified: keyOnly,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\trouter-id 192.0.2.1"},
				{diffAdded, "\tpeer A {"},
				{diffAdded, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "changed to key-only",
			original: withRemote,
			modified: keyOnly,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\trouter-id 192.0.2.1"},
				{diffUnchanged, "\tpeer A {"},
				{diffRemoved, "\t\tconnection {"},
				{diffRemoved, "\t\t\tremote ip 192.0.2.9"},
				{diffRemoved, "\t\t}"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "unchanged",
			original: keyOnly,
			modified: keyOnly,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffUnchanged, "\trouter-id 192.0.2.1"},
				{diffUnchanged, "\tpeer A {"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "container whose only statement is a key-only entry",
			original: noPeer,
			modified: peerAlone,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffRemoved, "\trouter-id 192.0.2.1"},
				{diffAdded, "\tpeer A {"},
				{diffAdded, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "one-leaf container beside a dropped peer",
			original: withRemote,
			modified: otherRouterID,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffModified, "\trouter-id 192.0.2.2"},
				{diffRemoved, "\tpeer A {"},
				{diffRemoved, "\t\tconnection {"},
				{diffRemoved, "\t\t\tremote ip 192.0.2.9"},
				{diffRemoved, "\t\t}"},
				{diffRemoved, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "container whose only statement is an entry that lost its block",
			original: withRemote,
			modified: peerAlone,
			want: []diffLine{
				{diffUnchanged, "bgp {"},
				{diffRemoved, "\trouter-id 192.0.2.1"},
				{diffUnchanged, "\tpeer A {"},
				{diffRemoved, "\t\tconnection {"},
				{diffRemoved, "\t\t\tremote ip 192.0.2.9"},
				{diffRemoved, "\t\t}"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "one-leaf container revalued in place",
			original: noPeer,
			modified: otherRouterID,
			want: []diffLine{
				{diffModified, "bgp router-id 192.0.2.2"},
			},
		},
	})
}

// edgeFoldDiffSchema has a static route's next container (a hop list whose
// entries take a weight), and two presence containers: tracked holds a list,
// flagged holds one leaf.
func edgeFoldDiffSchema() *config.Schema {
	hop := config.List(config.TypeString, config.Field("weight", config.Leaf(config.TypeUint16)))
	tracked := config.Container(config.Field("probe", config.List(config.TypeString, config.Field("run", config.Leaf(config.TypeString)))))
	tracked.Presence = true
	flagged := config.Container(config.Field("level", config.Leaf(config.TypeString)))
	flagged.Presence = true

	schema := config.NewSchema()
	schema.Define("next", config.Container(config.Field("hop", hop)))
	schema.Define("tracked", tracked)
	schema.Define("flagged", flagged)
	return schema
}

// TestTreeDiffEdgeFoldShowsRemovedHops checks the change view of a next
// container the screen would fold after the change.
//
// VALIDATES: deleting one of two hops shows the `next {` block with the
// deleted hop's `hop 192.0.2.1 {` and `}` as removed rows and the survivor's
// block unchanged; dropping a hop's weight shows the hop's own block with
// `weight 5` removed inside it; both at once show both.
// PREVENTS: `~ next hop 192.0.2.2`, the screen's short form, in the change
// view, and a hop that only lost its weight read like a hop replaced (the
// entry's opening and closing lines are unchanged rows, never removed ones).
func TestTreeDiffEdgeFoldShowsRemovedHops(t *testing.T) {
	runEdgeFoldDiffCases(t, edgeFoldDiffSchema(), []edgeFoldDiffCase{
		{
			name:     "one of two hops deleted",
			original: "next {\n\thop 192.0.2.1 {\n\t}\n\thop 192.0.2.2 {\n\t}\n}\n",
			modified: "next {\n\thop 192.0.2.2 {\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffRemoved, "\thop 192.0.2.1 {"},
				{diffRemoved, "\t}"},
				{diffUnchanged, "\thop 192.0.2.2 {"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "the hop's weight deleted",
			original: "next {\n\thop 192.0.2.1 {\n\t\tweight 5\n\t}\n}\n",
			modified: "next {\n\thop 192.0.2.1 {\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\thop 192.0.2.1 {"},
				{diffRemoved, "\t\tweight 5"},
				{diffUnchanged, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "one hop's weight deleted beside a deleted hop",
			original: "next {\n\thop 192.0.2.1 {\n\t\tweight 5\n\t}\n\thop 192.0.2.2 {\n\t}\n}\n",
			modified: "next {\n\thop 192.0.2.1 {\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "next {"},
				{diffUnchanged, "\thop 192.0.2.1 {"},
				{diffRemoved, "\t\tweight 5"},
				{diffUnchanged, "\t}"},
				{diffRemoved, "\thop 192.0.2.2 {"},
				{diffRemoved, "\t}"},
				{diffUnchanged, "}"},
			},
		},
	})
}

// TestTreeDiffPresenceContainerKeepsBlock checks that the change view never
// folds a presence container, whether it holds one key-only entry or one
// leaf, added or changed.
//
// VALIDATES: diffPresenceContainer reaches diffContainer, and CanInlineContainer
// refuses the presence container there, so the view prints the block Serialize
// prints.
// PREVENTS: `+ tracked probe p1` or `~ flagged level 4`: a folded presence
// container does not parse, because the line after the name is read as the
// presence container's value.
func TestTreeDiffPresenceContainerKeepsBlock(t *testing.T) {
	runEdgeFoldDiffCases(t, edgeFoldDiffSchema(), []edgeFoldDiffCase{
		{
			name:     "list child added",
			original: "",
			modified: "tracked {\n\tprobe p1 {\n\t}\n}\n",
			want: []diffLine{
				{diffAdded, "tracked {"},
				{diffAdded, "\tprobe p1 {"},
				{diffAdded, "\t}"},
				{diffAdded, "}"},
			},
		},
		{
			name:     "list child changed",
			original: "tracked {\n\tprobe p1 {\n\t}\n}\n",
			modified: "tracked {\n\tprobe p2 {\n\t}\n}\n",
			want: []diffLine{
				{diffUnchanged, "tracked {"},
				{diffRemoved, "\tprobe p1 {"},
				{diffRemoved, "\t}"},
				{diffAdded, "\tprobe p2 {"},
				{diffAdded, "\t}"},
				{diffUnchanged, "}"},
			},
		},
		{
			name:     "leaf child added",
			original: "",
			modified: "flagged {\n\tlevel 3\n}\n",
			want: []diffLine{
				{diffAdded, "flagged {"},
				{diffAdded, "\tlevel 3"},
				{diffAdded, "}"},
			},
		},
		{
			name:     "leaf child changed",
			original: "flagged {\n\tlevel 3\n}\n",
			modified: "flagged {\n\tlevel 4\n}\n",
			want: []diffLine{
				{diffUnchanged, "flagged {"},
				{diffModified, "\tlevel 4"},
				{diffUnchanged, "}"},
			},
		},
	})
}
