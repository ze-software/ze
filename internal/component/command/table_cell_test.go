// Design: docs/architecture/api/commands.md -- registered table cells.
package command

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Synthetic commands of the table-cell tests, named so no other test of the
// package types them. RegisterCommandPath keeps a path for the process.
const (
	cellCommand       = "show celltest"
	cellChildCommand  = "show cellchild"
	cellParentCommand = "show cellparent"
	cellFloorCommand  = "show cellfloor"
)

// cellAnswer is the answer of `show celltest | summary`: a header scalar and
// two rows. alpha's cell reads "up/fast#3"; beta is switched off and reads
// "off". mode, admin-off and extra are the replaced columns.
const cellAnswer = `{"total":2,"items":[` +
	`{"name":"alpha","phase":"up","mode":"fast","admin-off":false,"extra":"e1","note":"n1","count":3},` +
	`{"name":"beta","phase":"down","mode":"slow","admin-off":true,"extra":"e2","note":"n2","count":0}]}`

// renderProbeCell combines phase, mode and count, and reads "off" for a row
// switched off; a row with no phase is declined.
func renderProbeCell(row TableRow, buf *textbuf.Buffer) bool {
	phase, ok := row.Text("phase")
	if !ok {
		return false
	}
	if off, held := row.Bool("admin-off"); held {
		if off {
			buf.Str("off")
			return true
		}
	}
	buf.Str(phase).Byte('/')
	if mode, has := row.Text("mode"); has {
		buf.Str(mode)
	} else {
		buf.Byte('-')
	}
	buf.Byte('#')
	if count, has := row.NumberText("count"); has {
		buf.Str(count)
	} else {
		buf.Byte('-')
	}
	return true
}

func cellFixture(t *testing.T) {
	t.Helper()
	t.Cleanup(tableCellRegistry.emptyForTest())
	t.Cleanup(columnRegistry.emptyForTest())
	t.Cleanup(tableColumnLabels.emptyForTest())
	t.Cleanup(EmptyPipeFiltersForTest())
	require.NoError(t, RegisterCommandPath(cellCommand))
	RegisterPipeFilters([]string{cellCommand},
		PipeFilter{Name: "summary", Description: "the compact view", Argument: ArgNone},
		PipeFilter{Name: "status", Description: "the health view", Argument: ArgNone},
	)
	RegisterColumns([]string{cellCommand},
		ColumnOrder{"total", "items"},
		ColumnOrder{"name", "phase", "mode", "admin-off", "extra", "note", "count"},
	)
	RegisterTableColumnLabels([]string{cellCommand}, map[string]string{
		"name": "Name", "phase": "Phase", "mode": "Mode", "admin-off": "Off",
		"extra": "Extra", "note": "Note", "count": "Count",
	})
	RegisterTableCells([]string{cellCommand}, TableCell{
		Column:   "phase",
		View:     "summary",
		Replaces: []string{"mode", "admin-off", "extra"},
		Inputs:   []string{"phase", "mode", "admin-off", "count"},
		Render:   renderProbeCell,
	})
}

func renderCellLine(t *testing.T, line, answer string) string {
	t.Helper()
	return renderCellLineWith(t, line, answer, RenderOptions{})
}

func renderCellLineWith(t *testing.T, line, answer string, opts RenderOptions) string {
	t.Helper()
	_, format, problem := ProcessPipesDefaultFormatResultWithOptions(line, "", opts)
	require.Empty(t, problem, "line %q", line)
	out, failure := format(answer)
	require.Empty(t, failure, "line %q", line)
	return out
}

// assertCellDrawn asserts the cell's text in both rows and no replaced column.
func assertCellDrawn(t *testing.T, out string) {
	t.Helper()
	assert.Contains(t, out, "up/fast#3", "alpha's cell")
	assert.Contains(t, out, "off", "beta's cell")
	for _, heading := range []string{"Mode", "Off", "Extra"} {
		assert.NotContains(t, out, heading, "a replaced column is hidden where the cell renders")
	}
	for _, heading := range []string{"Phase", "Name", "Note", "Count"} {
		assert.Contains(t, out, heading, "the anchor keeps its heading and every other column stays")
	}
}

// assertRawColumns asserts the separate fields and no cell.
func assertRawColumns(t *testing.T, out string) {
	t.Helper()
	assert.NotContains(t, out, "up/fast", "no cell")
	for _, value := range []string{"fast", "slow", "e1"} {
		assert.Contains(t, out, value, "each raw field renders")
	}
}

// VALIDATES: AC-7, the rendering: a cell registered on a command's summary
// view draws one combined cell in `| text` and `| table`, in place of its anchor
// and with its replaced columns hidden, under the outer header, for the pipe
// and its one-word shorthand alike; the structured formats keep every field
// apart; bare invocation and another view do not apply the view's cell.
// PREVENTS: a cell leaking into JSON, a cell applied to the wrong view, and the
// shorthand answering differently from its pipe.
// Red before: no cell registry existed.
func TestTableCellRendersInTextAndTableNotStructured(t *testing.T) {
	cellFixture(t)

	text := renderCellLine(t, cellCommand+" | summary", cellAnswer)
	assertCellDrawn(t, text)
	assert.Contains(t, text, "total", "the outer header renders")

	table := renderCellLine(t, cellCommand+" | summary | table", cellAnswer)
	assertCellDrawn(t, table)
	assert.Contains(t, table, "│", "the table keeps its borders")

	shorthand := renderCellLine(t, cellCommand+" summary", cellAnswer)
	assert.Equal(t, text, shorthand, "the one-word view renders byte for byte as its pipe")

	for _, format := range []string{"json", "yaml", "ndjson", "raw"} {
		out := renderCellLine(t, cellCommand+" | summary | "+format, cellAnswer)
		assert.NotContains(t, out, "up/fast", "| %s carries no cell", format)
		assert.Contains(t, out, "admin-off", "| %s keeps the replaced field", format)
		assert.Contains(t, out, "fast", "| %s keeps the raw value", format)
	}

	assertRawColumns(t, renderCellLine(t, cellCommand, cellAnswer))
	assertRawColumns(t, renderCellLine(t, cellCommand+" | status", cellAnswer))
}

// VALIDATES: AC-7: the cell renders in the one-row card and in every
// orientation of a multi-row table, the replaced columns hidden in each.
// PREVENTS: a layout that measures or draws the raw columns.
// Red before: the separate columns appeared.
func TestTableCellSingleRowAndOrientations(t *testing.T) {
	cellFixture(t)

	const oneRow = `{"total":1,"items":[{"name":"alpha","phase":"up","mode":"fast","admin-off":false,"extra":"e1","note":"n1","count":3}]}`
	card := renderCellLine(t, cellCommand+" | summary", oneRow)
	assert.Contains(t, card, "up/fast#3")
	assert.NotContains(t, card, "Mode")
	assert.NotContains(t, card, "Extra")

	for _, layout := range []string{"wide", "transpose", "vertical"} {
		out := renderCellLine(t, cellCommand+" | summary | "+layout, cellAnswer)
		assertCellDrawn(t, out)
	}
	narrow := renderCellLineWith(t, cellCommand+" | summary", cellAnswer, RenderOptions{Width: 24})
	assertCellDrawn(t, narrow)
}

// VALIDATES: AC-7: a parent's child boundary keeps its cells off its children,
// and an empty RegisterTableCells is a floor its children inherit nothing past.
// PREVENTS: the state cell of `show bgp | summary` reaching `show bgp peer`.
// Red before: no cell registry existed.
func TestTableCellChildBoundaryAndFloor(t *testing.T) {
	t.Cleanup(tableCellRegistry.emptyForTest())
	t.Cleanup(shapeRegistry.emptyForTest())
	t.Cleanup(columnRegistry.emptyForTest())
	t.Cleanup(tableColumnLabels.emptyForTest())
	t.Cleanup(addressFieldRegistry.emptyForTest())
	t.Cleanup(aliasRegistry.emptyForTest())
	t.Cleanup(EmptyPipeFiltersForTest())
	cell := TableCell{Column: "phase", Render: renderProbeCell}

	RegisterTableCells([]string{cellParentCommand}, cell)
	assert.Len(t, tableStyleForCommand(cellParentCommand+" leaf").cells, 1, "without a boundary a child inherits")
	RegisterChildBoundary(cellParentCommand)
	assert.Len(t, tableStyleForCommand(cellParentCommand).cells, 1, "the parent keeps its cell")
	assert.Empty(t, tableStyleForCommand(cellParentCommand+" leaf").cells, "the child inherits nothing past the boundary")

	RegisterTableCells([]string{cellFloorCommand}, cell)
	RegisterTableCells([]string{cellFloorCommand + " sub"})
	assert.Len(t, tableStyleForCommand(cellFloorCommand).cells, 1)
	assert.Empty(t, tableStyleForCommand(cellFloorCommand+" sub").cells, "an empty registration is a floor")
	assert.Empty(t, tableStyleForCommand(cellFloorCommand+" sub deeper").cells, "below the floor nothing is inherited")
}

func assertBugPanic(t *testing.T, name string, register func()) {
	t.Helper()
	defer func() {
		recovered := recover()
		message, isText := recovered.(string)
		if !isText {
			t.Errorf("%s: panic %v, want a BUG: message", name, recovered)
			return
		}
		assert.True(t, strings.HasPrefix(message, "BUG:"), "%s: %q", name, message)
	}()
	register()
}

// VALIDATES: AC-7: registration refuses each defect with a BUG: panic: an
// empty command path, an empty anchor, no formatter, an anchor among its own
// replaced keys, two cells with one anchor in overlapping views, overlapping
// replaced keys, and an anchor replaced by another cell of its view; two cells
// with one anchor in disjoint views register.
// PREVENTS: cells of one invocation that depend on evaluation order.
// Red before: no registration existed.
func TestTableCellRegistrationConflictsPanic(t *testing.T) {
	t.Cleanup(tableCellRegistry.emptyForTest())
	good := func(column, view string, replaces ...string) TableCell {
		return TableCell{Column: column, View: view, Replaces: replaces, Render: renderProbeCell}
	}

	assertBugPanic(t, "no command", func() { RegisterTableCells(nil, good("a", "")) })
	assertBugPanic(t, "empty command", func() { RegisterTableCells([]string{" "}, good("a", "")) })
	assertBugPanic(t, "empty anchor", func() { RegisterTableCells([]string{"show cellpanic"}, good(" ", "")) })
	assertBugPanic(t, "no formatter", func() {
		RegisterTableCells([]string{"show cellpanic"}, TableCell{Column: "a"})
	})
	assertBugPanic(t, "anchor replaced by itself", func() {
		RegisterTableCells([]string{"show cellpanic"}, good("a", "", "b", "a"))
	})
	assertBugPanic(t, "one anchor, overlapping views", func() {
		RegisterTableCells([]string{"show cellpanic"}, good("a", "summary"), good("a", ""))
	})
	assertBugPanic(t, "one anchor, one view", func() {
		RegisterTableCells([]string{"show cellpanic"}, good("a", "summary"), good("a", "summary"))
	})
	assertBugPanic(t, "overlapping replaced keys", func() {
		RegisterTableCells([]string{"show cellpanic"}, good("a", "", "x"), good("b", "summary", "x"))
	})
	assertBugPanic(t, "anchor replaced by another cell", func() {
		RegisterTableCells([]string{"show cellpanic"}, good("a", "summary"), good("b", "summary", "a"))
	})
	assertBugPanic(t, "no child key", func() { ChildFieldCell("a", "") })
	assert.NotPanics(t, func() {
		RegisterTableCells([]string{"show cellpanic disjoint"}, good("a", "summary", "x"), good("a", "status", "x"))
	}, "one anchor in two disjoint views is no conflict")
}

// VALIDATES: AC-7 and AC-12: `| where` and `| sort` act on the real fields
// with the cell drawn on the rows left; `| hide` of an unrelated or a
// replaced-only key keeps the cell, of an input or the anchor suppresses it;
// `| select` leaving out an input suppresses it, `| select ... | fill` keeps it
// in the anchor's place, and `| select` naming a replaced key suppresses it;
// `| match` and `| exclude` keep and drop rows by the cell's text on a chain
// that renders `| text` or `| table` (the default, explicit, line-rendered,
// and the counted-document route), and by the raw values on a chain ending in
// `| json`; a `| match` before a `| select` matches on the cell.
// PREVENTS: a cell drawn from a partial row, and a word the operator reads on
// screen that `| match` cannot find.
// Red before: `| match off` answered no row and no suppression existed.
func TestTableCellSelectHideFillAndMatchInteractions(t *testing.T) {
	cellFixture(t)
	render := func(chain string) string {
		t.Helper()
		return renderCellLine(t, cellCommand+" | summary | "+chain, cellAnswer)
	}

	where := render("where phase == down")
	assert.Contains(t, where, "beta")
	assert.NotContains(t, where, "alpha")
	assert.Contains(t, where, "off", "the cell is drawn on the row left")
	assertCellDrawn(t, render("sort count"))

	// Hiding a field the cell does not read keeps the cell and the columns it
	// replaced stay gone; `| fill` draws no column for the hidden note.
	hiddenNote := render("hide note | fill")
	assert.Contains(t, hiddenNote, "up/fast#3", "hiding an unrelated field keeps the cell")
	for _, gone := range []string{"Mode", "Off", "Note"} {
		assert.NotContains(t, hiddenNote, gone, "%q must not render once the cell replaced it or it is hidden", gone)
	}
	kept := render("hide extra")
	assert.Contains(t, kept, "up/fast#3", "a replaced-only key hidden keeps the cell")
	for _, chain := range []string{"hide admin-off", "hide phase", "hide count"} {
		out := render(chain)
		assert.NotContains(t, out, "up/fast", "%s removes what the cell reads", chain)
	}
	assert.Contains(t, render("hide admin-off"), "Mode", "the raw columns render in its place")

	selected := render("select name phase")
	assert.NotContains(t, selected, "up/fast", "a select leaving out an input suppresses the cell")
	assert.Contains(t, selected, "down", "the raw anchor value shows")
	filled := render("select name count | fill")
	assert.Contains(t, filled, "up/fast#3", "select | fill keeps every input")
	assert.NotContains(t, filled, "Mode")
	assert.NotContains(t, render("select name mode | fill"), "up/fast", "a select naming a replaced key suppresses the cell")

	for _, chain := range []string{"match off", "match off | table", "table | match off", "text | match off"} {
		out := render(chain)
		assert.Contains(t, out, "beta", "%s keeps the row whose cell reads off", chain)
		assert.NotContains(t, out, "alpha", "%s drops the other row", chain)
	}
	excluded := render("exclude off")
	assert.Contains(t, excluded, "alpha")
	assert.NotContains(t, excluded, "beta")
	assert.NotContains(t, render("match slow"), "beta", "a replaced key's raw value is not searched on a human chain")

	structured := render("match slow | json")
	assert.Contains(t, structured, "beta", "a structured chain searches the raw values")
	assert.NotContains(t, render("match off | json"), "beta", "no raw value of beta holds off")

	beforeSelect := render("match off | select name note")
	assert.Contains(t, beforeSelect, "beta", "the match before the select reads the cell")
	assert.NotContains(t, beforeSelect, "alpha")

	counted, _, err := RenderCountedDocumentWithOptions(cellCommand+" | summary | match off", "", cellAnswer, 2, 0, RenderOptions{})
	require.NoError(t, err)
	assert.Contains(t, counted, "beta", "the counted-document route still knows the chain renders text")
	assert.NotContains(t, counted, "alpha")
}

// VALIDATES: AC-7: ChildFieldCell shows the child of an object-valued column,
// as RegisterTableColumnValues did, in a table row, a list of scalars included,
// and in a nested record under `| recursive`; a row whose column holds no such
// child shows the raw object; the structured formats keep the whole object.
// PREVENTS: the RIB's attribute columns changing when the registry moved.
// Red before: ChildFieldCell did not exist.
func TestTableCellChildFieldReplacesColumnValues(t *testing.T) {
	t.Cleanup(tableCellRegistry.emptyForTest())
	require.NoError(t, RegisterCommandPath(cellChildCommand))
	RegisterTableCells([]string{cellChildCommand}, ChildFieldCell("attr", "value"))

	const rows = `{"items":[` +
		`{"name":"one","attr":{"value":"shown-one","flags":"flag-one"}},` +
		`{"name":"two","attr":{"flags":"flag-two"}},` +
		`{"name":"three","attr":{"value":[1,2],"flags":"flag-three"}}]}`
	out := renderCellLine(t, cellChildCommand+" | text", rows)
	assert.Contains(t, out, "shown-one")
	assert.NotContains(t, out, "flag-one", "the child replaces the object")
	assert.Contains(t, out, "2 items", "a list of scalars renders as the generic cell formatter renders it at this depth")
	assert.NotContains(t, out, "flag-three")
	assert.Contains(t, out, "flags=flag-two", "a row with no child keeps its raw object")

	const nested = `{"route":{"name":"r","attr":{"value":"shown-nine","flags":"flag-nine"}}}`
	deep := renderCellLine(t, cellChildCommand+" | recursive", nested)
	assert.Contains(t, deep, "shown-nine")
	assert.NotContains(t, deep, "flag-nine")

	assert.Contains(t, renderCellLine(t, cellChildCommand+" | json", rows), "flag-one", "json keeps the object")
}

// VALIDATES: AC-7: TableRow's number text answers "not there" for an absent
// key, a JSON null and a value that is no number, and the exact digits of a
// number, 0 answering 0 and present.
// PREVENTS: a count no producer answered read as 0.
// Red before: TableRow did not exist.
func TestTableRowNumberTextNeverFakesZero(t *testing.T) {
	row := TableRow{fields: map[string]any{
		"ten":   json.Number("10"),
		"zero":  json.Number("0"),
		"large": json.Number("18446744073709551615"),
		"null":  nil,
		"text":  "10",
		"flag":  false,
	}}
	for _, key := range []string{"absent", "null", "text", "flag"} {
		text, held := row.NumberText(key)
		assert.False(t, held, "%s holds no number", key)
		assert.Empty(t, text, key)
	}
	for key, want := range map[string]string{"ten": "10", "zero": "0", "large": "18446744073709551615"} {
		text, held := row.NumberText(key)
		assert.True(t, held, key)
		assert.Equal(t, want, text, key)
	}
	assert.False(t, row.Has("null"), "a JSON null holds no value")
	assert.True(t, row.Has("flag"), "false is a value")
	down, held := row.Bool("flag")
	assert.True(t, held)
	assert.False(t, down)
	_, held = row.Bool("absent")
	assert.False(t, held)
}

// VALIDATES: AC-11 (b): two declared orders that match a row on the same
// number of keys go to the one with fewer of its names absent from the row,
// whichever is declared first; equal on both counts, the first declared wins.
// PREVENTS: the column order of `show bgp | summary` depending on which order
// its package declared first.
// Red before: the order declared first won the tie.
func TestBestColumnOrderTieGoesToTighterOrder(t *testing.T) {
	keys := []string{"a", "b", "c"}
	loose := ColumnOrder{"a", "b", "c", "d", "e", "f"}
	tight := ColumnOrder{"c", "b", "a", "x"}
	assert.Equal(t, tight, bestColumnOrder([]ColumnOrder{loose, tight}, keys), "the tighter order declared last")
	assert.Equal(t, tight, bestColumnOrder([]ColumnOrder{tight, loose}, keys), "the tighter order declared first")

	first := ColumnOrder{"a", "b", "c", "d"}
	second := ColumnOrder{"c", "b", "a", "e"}
	assert.Equal(t, first, bestColumnOrder([]ColumnOrder{first, second}, keys), "an equal fit goes to the first declared")

	more := ColumnOrder{"a", "b", "c", "d", "e", "f", "g"}
	fewer := ColumnOrder{"a", "b"}
	assert.Equal(t, more, bestColumnOrder([]ColumnOrder{fewer, more}, keys), "more hits still win over a tighter fit")
	assert.Nil(t, bestColumnOrder([]ColumnOrder{{"y"}, {"z"}}, keys), "no hit answers no order")
}
