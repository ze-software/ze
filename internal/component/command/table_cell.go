// Design: docs/architecture/api/commands.md — registered table cells
// Related: pipe_table.go — the renderer that draws a cell in its anchor's place
// Related: pipe.go — the `| match` and `| exclude` search that reads the same projection
// Related: column_order.go — the declaration registries this one joins
//
// table_cell.go holds the registered table cells: a command's declaration that
// one column of its rows renders, in `| text` and `| table` alone, as text a
// formatter builds from one or more fields of the row. The cell is a human
// rendering: the structured formats never run it, and the row itself is never
// changed, so every later pipe step and every structured format still reads the
// separate fields.
//
// This package names no protocol, command, view or field: the command that
// owns the answer registers its cells from its own init().

package command

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// TableCell is one registered table cell: in `| text` and `| table`, a row's
// Column renders as the text Render builds, and the Replaces columns leave the
// table where the cell renders.
//
// Column is the anchor, a JSON key the row emits, so the column orders, the
// payload contract and Tab completion stay over real keys. View is empty, so
// the cell applies to every invocation of the command, or the name of one
// declared answer-replacing view (a pipe operation the command declares that
// replaces its answer, such as `summary`): the cell then applies only when that
// view ran, through its pipe or its one-word shorthand. Label is the heading
// while the cell renders; empty falls back to the column labels, then to the
// key. Replaces names further keys of the row that are hidden where the cell
// renders, never the anchor. Inputs names the keys Render reads, empty meaning
// the anchor alone: a `| select` or `| hide` that removes one suppresses the
// cell for the chain, so it is never drawn from a partial row.
//
// Render reads one row and appends the cell's text to buf, a buffer the caller
// reuses, answering whether the row carries the cell. A row it declines renders
// as if no cell were registered. It MUST NOT write `0` for a field the row does
// not hold (TableRow.NumberText answers "not there" for one).
type TableCell struct {
	Column   string
	View     string
	Label    string
	Replaces []string
	Inputs   []string
	Render   func(row TableRow, buf *textbuf.Buffer) bool

	// child is the key ChildFieldCell shows, empty for every other cell. A
	// rendered child is drawn by the generic cell formatter (cellFromValue),
	// so a list of scalars below the depth limit summarizes as any value does.
	child string
}

// TableRow is a read-only view of one decoded row, taken by value. Each reader
// answers whether the key held a value of its kind, so a field the producer
// did not write is never read as a zero.
type TableRow struct {
	fields map[string]any
}

// Has reports whether key holds a value: present and not JSON null.
func (r TableRow) Has(key string) bool {
	_, held := r.Value(key)
	return held
}

// Value answers the raw decoded value of key, and whether the key held one.
func (r TableRow) Value(key string) (any, bool) {
	value, found := r.fields[key]
	if !found {
		return nil, false
	}
	if value == nil {
		return nil, false
	}
	return value, true
}

// Text answers key read as a string, and whether the key held a string.
func (r TableRow) Text(key string) (string, bool) {
	text, ok := r.fields[key].(string)
	return text, ok
}

// Bool answers key read as a boolean, and whether the key held a boolean.
func (r TableRow) Bool(key string) (value, held bool) {
	value, held = r.fields[key].(bool)
	return value, held
}

// NumberText answers the exact text of the number key holds, and whether it
// held a number. The digits are the ones the pipe decoder kept (json.Number),
// so `0` answers `0`, and an absent key, a JSON null or a value that is no
// number answers "not there": a count no producer answered never reads as 0.
func (r TableRow) NumberText(key string) (string, bool) {
	value, held := r.Value(key)
	if !held {
		return "", false
	}
	var text textbuf.Buffer
	if !appendNumberText(&text, value) {
		return "", false
	}
	return text.String(), true
}

// appendNumberText writes the text of a decoded number, and reports whether v
// is one.
func appendNumberText(buf *textbuf.Buffer, v any) bool {
	switch typed := v.(type) {
	case json.Number:
		buf.Str(typed.String())
	case float64:
		buf.Float(typed, -1)
	case int:
		buf.Int(int64(typed))
	case int64:
		buf.Int(typed)
	case uint64:
		buf.Uint(typed)
	default:
		return false
	}
	return true
}

// tableCellRegistry holds the table cells each command path declares. A
// registration holding no cell is an explicit empty floor that stops a longer
// path inheriting a shorter one's cells, as an empty column registration is.
var tableCellRegistry = newDeclarationRegistry("table cells",
	func(cells []TableCell) bool { return len(cells) == 0 })

// RegisterTableCells declares the table cells of command paths, from the
// owning package's init(). Like the column orders, the cells are inherited by
// the commands below a path unless the parent registers a child boundary
// (RegisterChildBoundary), and passing no cell registers an empty floor.
//
// Registration refuses a Ze defect by panicking with a BUG: message: an empty
// command path, a cell with no anchor or no formatter, an anchor among its own
// replaced keys, and two cells whose views overlap (the same view, or one of
// them empty) and that share an anchor, share a replaced key, or where one's
// anchor is the other's replaced key. Those rules keep the cells of one
// invocation disjoint, so the order they are evaluated in changes nothing.
func RegisterTableCells(commands []string, cells ...TableCell) {
	if len(commands) == 0 {
		panic("BUG: command: RegisterTableCells: no command path")
	}
	for _, path := range commands {
		if strings.TrimSpace(path) == "" {
			panic("BUG: command: RegisterTableCells: an empty command path")
		}
	}
	stored := make([]TableCell, 0, len(cells))
	for _, cell := range cells {
		stored = append(stored, normalizedTableCell(cell))
	}
	refuseOverlappingTableCells(stored)
	tableCellRegistry.declare(commands, stored)
}

// ChildFieldCell builds the cell that shows one child of an object-valued
// column: anchored on column, for every view, replacing nothing, reading the
// anchor alone, and rendering the named child's scalar or list of scalars as
// the generic cell formatter renders them. A row whose column holds no such
// child is declined, so the raw value renders.
func ChildFieldCell(column, child string) TableCell {
	anchor := normalizedTableKey(column)
	shown := normalizedTableKey(child)
	if shown == "" {
		panic("BUG: command: ChildFieldCell: the cell on " + anchor + " names no child key")
	}
	return TableCell{
		Column: anchor,
		child:  shown,
		Render: func(row TableRow, buf *textbuf.Buffer) bool {
			value, found := childFieldValue(row, anchor, shown)
			if !found {
				return false
			}
			appendScalarCellText(buf, value)
			return true
		},
	}
}

// childFieldValue answers the child of row's column, and whether the column is
// an object holding that child as a scalar or a list of scalars.
func childFieldValue(row TableRow, column, child string) (any, bool) {
	object, isObject := row.fields[column].(map[string]any)
	if !isObject {
		return nil, false
	}
	value, found := object[child]
	if !found {
		return nil, false
	}
	if !scalarCellValue(value) {
		return nil, false
	}
	return value, true
}

// scalarCellValue reports whether v is a scalar or a list of scalars.
func scalarCellValue(v any) bool {
	switch typed := v.(type) {
	case map[string]any:
		return false
	case []any:
		for _, item := range typed {
			switch item.(type) {
			case map[string]any, []any:
				return false
			}
		}
	}
	return true
}

// appendScalarCellText writes a scalar or a list of scalars as one line, the
// form cellFromValue gives an inline value. The search of `| match` reads it.
func appendScalarCellText(buf *textbuf.Buffer, v any) {
	list, isList := v.([]any)
	if !isList {
		appendScalarText(buf, v)
		return
	}
	if len(list) == 0 {
		return
	}
	buf.Byte('[')
	for i, item := range list {
		if i > 0 {
			buf.Str(", ")
		}
		appendScalarText(buf, item)
	}
	buf.Byte(']')
}

func appendScalarText(buf *textbuf.Buffer, v any) {
	switch typed := v.(type) {
	case nil:
		return
	case string:
		buf.Str(typed)
		return
	case bool:
		buf.Bool(typed)
		return
	}
	appendNumberText(buf, formatNumber(v))
}

func normalizedTableKey(key string) string {
	return strings.ToLower(strings.TrimSpace(key))
}

func normalizedTableKeys(keys []string) []string {
	normalized := make([]string, 0, len(keys))
	for _, key := range keys {
		if key = normalizedTableKey(key); key != "" {
			normalized = append(normalized, key)
		}
	}
	return normalized
}

func normalizedTableCell(cell TableCell) TableCell {
	cell.Column = normalizedTableKey(cell.Column)
	if cell.Column == "" {
		panic("BUG: command: RegisterTableCells: a cell names no anchor column")
	}
	if cell.Render == nil {
		panic("BUG: command: RegisterTableCells: the cell on " + cell.Column + " has no formatter")
	}
	cell.View = normalizedTableKey(cell.View)
	cell.Replaces = normalizedTableKeys(cell.Replaces)
	cell.Inputs = normalizedTableKeys(cell.Inputs)
	if slices.Contains(cell.Replaces, cell.Column) {
		panic("BUG: command: RegisterTableCells: the cell on " + cell.Column + " replaces its own anchor")
	}
	return cell
}

// refuseOverlappingTableCells panics on two cells of one registration that
// could apply to the same invocation and touch the same column.
func refuseOverlappingTableCells(cells []TableCell) {
	for i := range cells {
		for j := i + 1; j < len(cells); j++ {
			first, second := cells[i], cells[j]
			if !tableCellViewsOverlap(first.View, second.View) {
				continue
			}
			if first.Column == second.Column {
				panic("BUG: command: RegisterTableCells: two cells anchored on " + first.Column + " apply to one view")
			}
			if slices.Contains(second.Replaces, first.Column) {
				panic("BUG: command: RegisterTableCells: the anchor " + first.Column + " is replaced by another cell of its view")
			}
			if slices.Contains(first.Replaces, second.Column) {
				panic("BUG: command: RegisterTableCells: the anchor " + second.Column + " is replaced by another cell of its view")
			}
			for _, key := range first.Replaces {
				if slices.Contains(second.Replaces, key) {
					panic("BUG: command: RegisterTableCells: two cells of one view replace " + key)
				}
			}
		}
	}
}

// tableCellViewsOverlap reports whether two cells' views can apply to one
// invocation: the same view, or either one applying to every view.
func tableCellViewsOverlap(first, second string) bool {
	if first == "" {
		return true
	}
	if second == "" {
		return true
	}
	return first == second
}

// tableCellsForView answers the cells of registered that apply to an
// invocation that ran view ("" for none): the cells for every view, and the
// cells for that one.
func tableCellsForView(registered []TableCell, view string) []TableCell {
	var kept []TableCell
	for _, cell := range registered {
		if cell.View == "" {
			kept = append(kept, cell)
			continue
		}
		if view != "" && cell.View == view {
			kept = append(kept, cell)
		}
	}
	return kept
}

// liveTableCells answers the cells that survive the `| select` and `| hide`
// steps of ops, the operations before the step that uses the cells.
func liveTableCells(cells []TableCell, ops []pipeOp) []TableCell {
	if len(cells) == 0 {
		return nil
	}
	live := make([]TableCell, 0, len(cells))
	for _, cell := range cells {
		if tableCellSuppressed(cell, ops) {
			continue
		}
		live = append(live, cell)
	}
	return live
}

// tableCellSuppressed reports whether a `| hide` or `| select` of ops removes
// what the cell reads or asks for a column it replaces, so the raw fields
// render in its place:
//
//   - a `| hide` naming the anchor or an input;
//   - a `| select` naming a replaced key, with or without `| fill`: the
//     operator asked for that raw column;
//   - a `| select` with no `| fill` leaving out an input other than the
//     anchor. Leaving out the anchor needs no rule: the column is gone, and
//     the cell has no place to render in.
func tableCellSuppressed(cell TableCell, ops []pipeOp) bool {
	filled := slices.ContainsFunc(ops, func(op pipeOp) bool { return op.kind == pipeFill })
	for _, op := range ops {
		// Only the two column-shaping operators can remove what a cell reads.
		//exhaustive:ignore
		switch op.kind {
		case pipeHide:
			for _, field := range parseHide(op.arg) {
				if tableCellReads(cell, field) {
					return true
				}
			}
		case pipeSelect:
			fields := parseSelect(op.arg)
			for _, key := range cell.Replaces {
				if fieldsNameKey(fields, key) {
					return true
				}
			}
			if filled {
				continue
			}
			for _, input := range cell.Inputs {
				if input == cell.Column {
					continue
				}
				if !fieldsNameKey(fields, input) {
					return true
				}
			}
		}
	}
	return false
}

// tableCellReads reports whether field names the cell's anchor or an input.
func tableCellReads(cell TableCell, field string) bool {
	if fieldNamesKey(field, cell.Column) {
		return true
	}
	for _, input := range cell.Inputs {
		if fieldNamesKey(field, input) {
			return true
		}
	}
	return false
}

func fieldsNameKey(fields []string, key string) bool {
	for _, field := range fields {
		if fieldNamesKey(field, key) {
			return true
		}
	}
	return false
}

// fieldNamesKey reports whether a `| select` or `| hide` field names key: the
// key itself, or a dotted path ending in it (`attributes.as-path`).
func fieldNamesKey(field, key string) bool {
	if field == key {
		return true
	}
	return strings.HasSuffix(field, "."+key)
}

// chainRendersHuman reports whether a chain renders `| text` or `| table`, the
// two formats a cell is drawn in. A chain prepared for an operator carries its
// default format by then.
func chainRendersHuman(ops []pipeOp) bool {
	for _, op := range ops {
		if op.kind == pipeText {
			return true
		}
		if op.kind == pipeTable {
			return true
		}
	}
	return false
}

// cellProjection is what the live cells make of one row: for each cell the row
// rendered, what shows in its anchor's place, and the keys it replaces. Zero
// means no cell rendered.
type cellProjection struct {
	shown    map[string]projectedCell
	replaced map[string]struct{}
}

// projectedCell is one rendered cell of a row. A ChildFieldCell carries the
// child value, which the table draws with the generic cell formatter.
type projectedCell struct {
	text  string
	value any
	child bool
}

// projectTableRow evaluates the live cells over row, reusing buf. It is the one
// row projection the multi-row table, the one-row card and the search of
// `| match` and `| exclude` share, so every rendering and every search derives
// a cell the same way.
func projectTableRow(cells []TableCell, row map[string]any, buf *textbuf.Buffer) cellProjection {
	var projection cellProjection
	if len(cells) == 0 {
		return projection
	}
	view := TableRow{fields: row}
	for i := range cells {
		cell := &cells[i]
		buf.Reset()
		if !cell.Render(view, buf) {
			continue
		}
		if projection.shown == nil {
			projection.shown = make(map[string]projectedCell, len(cells))
			projection.replaced = make(map[string]struct{})
		}
		// The buffer is reused for the next cell, so the text is copied out.
		shown := projectedCell{text: strings.Clone(buf.String())}
		if cell.child != "" {
			shown.value, shown.child = childFieldValue(view, cell.Column, cell.child)
		}
		projection.shown[cell.Column] = shown
		for _, key := range cell.Replaces {
			projection.replaced[key] = struct{}{}
		}
	}
	return projection
}
