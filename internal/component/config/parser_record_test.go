// Design: docs/architecture/config/syntax.md — where each statement of a parsed text sits
// Related: parser_record.go — Parser.RecordStatements, Parser.Statements, Parser.KeepRefusedValues

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordSchema holds each block kind the record tells apart: a container and
// a list entry read statement by statement, a container written on its
// statement's line, and a freeform body no comment scope reads.
func recordSchema() *Schema {
	schema := NewSchema()
	schema.Define("router-id", Leaf(TypeIPv4))
	schema.Define("bgp", Container(
		Field("description", Leaf(TypeString)),
		Field("timer", Container(Field("hold", Leaf(TypeUint32)))),
		Field("raw", Freeform()),
		Field("peer", List(TypeString,
			Field("description", Leaf(TypeString)),
			Field("peer-as", Leaf(TypeUint32)),
		)),
	))
	return schema
}

// recordedText is numbered by hand in the tests below: each line's number is
// its position in this slice plus one.
var recordedText = strings.Join([]string{
	"# head of the file",        // 1
	"",                          // 2
	"router-id 192.0.2.1",       // 3
	"bgp {",                     // 4
	"\t# head of bgp",           // 5
	"",                          // 6
	"\t# about the description", // 7
	"\t# its second line",       // 8
	"\tdescription x",           // 9
	"\ttimer hold 90",           // 10
	"\traw {",                   // 11
	"\t\ta b",                   // 12
	"\t}",                       // 13
	"\tinactive: peer edge {",   // 14
	"\t\tpeer-as 65001",         // 15
	"\t}",                       // 16
	"\tpeer edge {",             // 17
	"\t\t# about peer-as",       // 18
	"\t\tpeer-as 65002",         // 19
	"\t}",                       // 20
	"}",                         // 21
	"",
}, "\n")

// parseRecorded parses recordedText with a recording parser.
func parseRecorded(t *testing.T) (*Parser, *Tree) {
	t.Helper()
	parser := NewParser(recordSchema())
	parser.RecordStatements()
	tree, err := parser.Parse(recordedText)
	require.NoError(t, err)
	return parser, tree
}

// TestParserRecordsStatementLines checks the lines a recording parser keeps
// for the statements of the file and of a container.
//
// VALIDATES: each block answers its statements in the order written, with
// the line of the first word and the first row, which is the first leading
// comment when the statement has one; a block's head comments and the blank
// line after them come before the first statement's first row; a statement
// that stored a container carries that container, a leaf carries none.
// PREVENTS: a first row that lands on the head comment, so a view of the
// block, which prints no head, is placed one group of rows too early.
func TestParserRecordsStatementLines(t *testing.T) {
	parser, tree := parseRecorded(t)
	bgp := tree.GetContainer("bgp")
	require.NotNil(t, bgp)

	root, recorded := parser.Statements(tree)
	require.True(t, recorded, "the file is a block")
	assert.Equal(t, []StatementPosition{
		{Name: "router-id", FirstRow: 3, Line: 3},
		{Name: "bgp", FirstRow: 4, Line: 4, Tree: bgp},
	}, root)

	statements, recorded := parser.Statements(bgp)
	require.True(t, recorded)
	require.Len(t, statements, 5)
	assert.Equal(t, StatementPosition{Name: "description", FirstRow: 7, Line: 9}, statements[0],
		"the leading comments start the statement; the head on line 5 belongs to the block")
	assert.Equal(t, "timer", statements[1].Name)
	assert.Equal(t, 10, statements[1].FirstRow)
	assert.Equal(t, 10, statements[1].Line)
	assert.Same(t, bgp.GetContainer("timer"), statements[1].Tree)
}

// TestParserRecordsARepeatedEntry checks the record of two entries written
// under one key.
//
// VALIDATES: `inactive: peer edge` and `peer edge` are two statements named
// peer, each carrying its own entry and its own lines, and the entry's block
// answers its own statements; ListKeysAsPrinted answers the two storage keys
// in the order written.
// PREVENTS: a reader that finds an entry by its name or its storage key
// taking the lines of its twin.
func TestParserRecordsARepeatedEntry(t *testing.T) {
	parser, tree := parseRecorded(t)
	bgp := tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	keys := bgp.ListKeysAsPrinted("peer")
	require.Equal(t, []string{"edge", "edge#1"}, keys)
	peers := bgp.GetList("peer")

	statements, recorded := parser.Statements(bgp)
	require.True(t, recorded)
	require.Len(t, statements, 5)
	assert.Equal(t, StatementPosition{Name: "peer", FirstRow: 14, Line: 14, Tree: peers["edge"]}, statements[3])
	assert.Equal(t, StatementPosition{Name: "peer", FirstRow: 17, Line: 17, Tree: peers["edge#1"]}, statements[4])
	assert.NotSame(t, statements[3].Tree, statements[4].Tree)

	twin, recorded := parser.Statements(peers["edge"])
	require.True(t, recorded)
	assert.Equal(t, []StatementPosition{{Name: "peer-as", FirstRow: 15, Line: 15}}, twin)
	active, recorded := parser.Statements(peers["edge#1"])
	require.True(t, recorded)
	assert.Equal(t, []StatementPosition{{Name: "peer-as", FirstRow: 18, Line: 19}}, active)

	assert.Nil(t, bgp.ListKeysAsPrinted("group"), "a list with no entry has no key")
}

// TestParserRecordsNoStatementOfAScopelessBlock checks the blocks the parser
// does not read statement by statement.
//
// VALIDATES: a container written on its statement's line (`timer hold 90`)
// and a freeform body answer no record, while their own statement in the
// parent's record carries their line and their tree; a parser that was not
// asked to record answers none for any block; a second parse forgets the
// first one's record.
// PREVENTS: a reader taking a missing record for an empty one and placing
// the block's rows on line 0, or reading the lines of an earlier text.
func TestParserRecordsNoStatementOfAScopelessBlock(t *testing.T) {
	parser, tree := parseRecorded(t)
	bgp := tree.GetContainer("bgp")
	require.NotNil(t, bgp)

	timer := bgp.GetContainer("timer")
	require.NotNil(t, timer)
	_, recorded := parser.Statements(timer)
	assert.False(t, recorded, "the folded container has no scope")

	raw := bgp.GetContainer("raw")
	require.NotNil(t, raw)
	_, recorded = parser.Statements(raw)
	assert.False(t, recorded, "a freeform body has no scope")

	statements, recorded := parser.Statements(bgp)
	require.True(t, recorded)
	require.Len(t, statements, 5)
	assert.Equal(t, StatementPosition{Name: "raw", FirstRow: 11, Line: 11, Tree: raw}, statements[2])

	silent := NewParser(recordSchema())
	plain, err := silent.Parse(recordedText)
	require.NoError(t, err)
	_, recorded = silent.Statements(plain)
	assert.False(t, recorded, "a parser records only when asked")

	again, err := parser.Parse("router-id 192.0.2.2\n")
	require.NoError(t, err)
	_, recorded = parser.Statements(tree)
	assert.False(t, recorded, "the record of the first text is gone")
	fresh, recorded := parser.Statements(again)
	require.True(t, recorded)
	assert.Equal(t, []StatementPosition{{Name: "router-id", FirstRow: 1, Line: 1}}, fresh)
}

// refusedText holds two values outside uint32, one in a container written on
// its statement's line and one in a list entry. Each line's number is its
// position in this slice plus one.
var refusedText = strings.Join([]string{
	"bgp {",                   // 1
	"\ttimer hold 4294967296", // 2
	"\tpeer edge {",           // 3
	"\t\tpeer-as 4294967296",  // 4
	"\t}",                     // 5
	"\tdescription x",         // 6
	"}",                       // 7
	"",
}, "\n")

// TestParserKeepsARefusedValueForPlacement checks the mode that reads a text
// the parser refuses only for its values.
//
// VALIDATES: a parser without the mode refuses the text on the line of its
// first refused value; a recording parser that keeps refused values
// (KeepRefusedValues) answers the whole tree, stores each refused value as
// written, and records each statement on its line, the ones after a refused
// value included; it still refuses a broken structure.
// PREVENTS: a view under a path that shows no hint for a candidate holding a
// value the parser refuses (written through an API that leaves the check to
// commit time), and the mode leaking into a parse that did not ask for it.
func TestParserKeepsARefusedValueForPlacement(t *testing.T) {
	_, err := NewParser(recordSchema()).Parse(refusedText)
	require.Error(t, err, "a parser that does not keep refused values refuses the text")
	var lineErr *LineError
	require.ErrorAs(t, err, &lineErr, "the refusal names its line")
	assert.Equal(t, 2, lineErr.Line())

	parser := NewParser(recordSchema())
	parser.RecordStatements()
	parser.KeepRefusedValues()
	tree, err := parser.Parse(refusedText)
	require.NoError(t, err)
	bgp := tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	timer := bgp.GetContainer("timer")
	require.NotNil(t, timer)
	hold, present := timer.Get("hold")
	assert.True(t, present)
	assert.Equal(t, "4294967296", hold, "the refused value is stored as written")
	edge := bgp.GetList("peer")["edge"]
	require.NotNil(t, edge)
	peerAS, present := edge.Get("peer-as")
	assert.True(t, present)
	assert.Equal(t, "4294967296", peerAS)

	statements, recorded := parser.Statements(bgp)
	require.True(t, recorded)
	assert.Equal(t, []StatementPosition{
		{Name: "timer", FirstRow: 2, Line: 2, Tree: timer},
		{Name: "peer", FirstRow: 3, Line: 3, Tree: edge},
		{Name: "description", FirstRow: 6, Line: 6},
	}, statements)
	inside, recorded := parser.Statements(edge)
	require.True(t, recorded)
	assert.Equal(t, []StatementPosition{{Name: "peer-as", FirstRow: 4, Line: 4}}, inside)

	_, err = parser.Parse("bgp {\n\ttimer hold 4294967296\n")
	assert.Error(t, err, "a parser that keeps refused values still refuses a block that never closes")
}
