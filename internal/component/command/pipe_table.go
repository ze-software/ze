// Design: docs/architecture/api/commands.md — CLI table rendering
// Detail: pipe_table_layout.go — depth-limited summaries and width-aware table orientation
// Related: table_cell.go — the registered table cells drawn in an anchor's place
// Overview: pipe.go — pipe operator framework (table is one operator)
//
// pipe_table.go renders JSON data as nushell-style tables with box-drawing
// characters (table mode) or space-aligned columns (text mode).
// Supports bounded-depth nested tables and width-aware orientation.
package command

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const emptyMarker = "(empty)\n"
const pipeMetaKey = "pipe"

// tableStyle controls rendering: box-drawing (table) or plain spacing (text).
type tableStyle struct {
	plain       bool              // true = space-aligned columns, no box-drawing
	orders      []ColumnOrder     // the command's declared column orders; nil renders alphabetically
	request     columnRequest     // what `| select` and `| fill` asked for; it replaces orders rather than joining them
	labels      map[string]string // object field to heading in row tables
	width       int               // terminal width in columns; <= 0 means unbounded horizontal
	maxDepth    int               // 0 = default (1 for tables, 2 for single record), >0 = cap, RenderDepthRecursive = unbounded
	depth       int               // current nesting depth during recursive rendering
	orientation TableOrientation  // layout orientation override
	// registered is every table cell the command path declares, for any view
	// (table_cell.go); cells is those the invocation's view keeps (forView).
	registered []TableCell
	cells      []TableCell
	// chain is the whole residual chain the style renders for, and chainAt the
	// index in it of the first operation of the segment being applied: a
	// counted document applies the chain in two segments, and suppression of a
	// cell reads every operation before the step in both (cellsAt).
	chain   []pipeOp
	chainAt int
	// live is the cells a rendering step draws, after suppression.
	live []TableCell
}

func tableStyleForCommand(path string) tableStyle {
	cells, _ := tableCellRegistry.lookup(path)
	labels, _ := tableColumnLabels.lookup(path)
	return tableStyle{orders: ColumnsForCommand(path), labels: labels, registered: cells, cells: tableCellsForView(cells, "")}
}

func tableStyleForWords(words []string) tableStyle {
	cells, _ := tableCellRegistry.lookupWords(words)
	labels, _ := tableColumnLabels.lookupWords(words)
	orders, _ := columnRegistry.lookupWords(words)
	return tableStyle{orders: orders, labels: labels, registered: cells, cells: tableCellsForView(cells, "")}
}

// forView keeps the registered cells that apply to an invocation that ran the
// declared answer-replacing view the chain partition recorded
// (pipePartition.view), "" for none.
func (s tableStyle) forView(view string) tableStyle {
	s.cells = tableCellsForView(s.registered, view)
	return s
}

// withChain records the residual chain the style renders for, so the cells a
// step draws are judged over the operations before it (cellsAt).
func (s tableStyle) withChain(ops []pipeOp) tableStyle {
	s.chain = ops
	s.chainAt = 0
	return s
}

// cellsAt answers the cells that survive the `| select` and `| hide` steps
// before step, an index into the segment being applied.
func (s tableStyle) cellsAt(step int) []TableCell {
	end := min(s.chainAt+step, len(s.chain))
	return liveTableCells(s.cells, s.chain[:end])
}

// searchCellsAt answers the cells `| match` and `| exclude` at step search the
// rendered row through: the live cells on a chain that renders `| text` or
// `| table`, and none on a structured chain, whose raw values are searched.
func (s tableStyle) searchCellsAt(step int) []TableCell {
	if !chainRendersHuman(s.chain) {
		return nil
	}
	return s.cellsAt(step)
}

func hasTableStyleOp(ops []pipeOp) bool {
	for i := range ops {
		if ops[i].kind == pipeTable {
			return true
		}
		if ops[i].kind == pipeText {
			return true
		}
	}
	return false
}

func (s tableStyle) heading(field string) string {
	if label := s.labels[field]; label != "" {
		return label
	}
	return field
}

// tableCellPlan is the projection of the live cells over the rows of one
// table or record (projectTableRow): what each row shows in a rendered cell's
// place, which replaced keys leave the table, and the heading of each anchor a
// row rendered.
type tableCellPlan struct {
	rows    []cellProjection
	dropped map[string]struct{}
	labels  map[string]string
}

// planTableCells evaluates the live cells once per row. A replaced key leaves
// the table only when at least one row rendered the cell and every row
// carrying that key rendered it, so no row the cell declined loses a value. A
// nil entry of rows is a row that is no object, which no cell renders.
func (s tableStyle) planTableCells(rows []map[string]any) tableCellPlan {
	if len(s.live) == 0 {
		return tableCellPlan{}
	}
	plan := tableCellPlan{rows: make([]cellProjection, len(rows))}
	var buf textbuf.Buffer
	for i, row := range rows {
		if row == nil {
			continue
		}
		plan.rows[i] = projectTableRow(s.live, row, &buf)
	}
	for _, cell := range s.live {
		if !plan.rendered(cell.Column) {
			continue
		}
		if cell.Label != "" {
			if plan.labels == nil {
				plan.labels = make(map[string]string)
			}
			plan.labels[cell.Column] = cell.Label
		}
		for _, key := range cell.Replaces {
			if !plan.replacedOnEveryRow(rows, cell.Column, key) {
				continue
			}
			if plan.dropped == nil {
				plan.dropped = make(map[string]struct{})
			}
			plan.dropped[key] = struct{}{}
		}
	}
	return plan
}

// rendered reports whether at least one row rendered the cell on anchor.
func (p tableCellPlan) rendered(anchor string) bool {
	for _, row := range p.rows {
		if _, shown := row.shown[anchor]; shown {
			return true
		}
	}
	return false
}

// replacedOnEveryRow reports whether every row carrying key rendered the cell
// on anchor that replaces it.
func (p tableCellPlan) replacedOnEveryRow(rows []map[string]any, anchor, key string) bool {
	for i, row := range rows {
		if _, carries := row[key]; !carries {
			continue
		}
		if _, shown := p.rows[i].shown[anchor]; !shown {
			return false
		}
	}
	return true
}

func (p tableCellPlan) row(i int) cellProjection {
	if i < len(p.rows) {
		return p.rows[i]
	}
	return cellProjection{}
}

// visible answers keys less the replaced keys that leave the table. The anchor
// keeps its slot in the column order, which was chosen over the whole key set.
func (p tableCellPlan) visible(keys []string) []string {
	if len(p.dropped) == 0 {
		return keys
	}
	kept := make([]string, 0, len(keys))
	for _, key := range keys {
		if _, gone := p.dropped[key]; gone {
			continue
		}
		kept = append(kept, key)
	}
	return kept
}

// planHeading answers the heading of a column: the label of a cell a row
// rendered in it, else the column label, else the key.
func (s tableStyle) planHeading(plan tableCellPlan, key string) string {
	if label := plan.labels[key]; label != "" {
		return label
	}
	return s.heading(key)
}

// cellAt renders one field of a row: the text of a cell the row rendered in its
// place, a ChildFieldCell's child by the generic cell formatter, or the value.
func (s tableStyle) cellAt(projection cellProjection, key string, value any) tableCell {
	shown, rendered := projection.shown[key]
	if !rendered {
		return s.cellFromValue(value)
	}
	if shown.child {
		return s.cellFromValue(shown.value)
	}
	return cellFromString(shown.text)
}

// tableCell holds pre-rendered cell content, potentially multi-line for nested tables.
type tableCell struct {
	lines []string
	width int // max display width across all lines
}

// ApplyTable parses JSON input and renders it as a box-drawing table with
// alphabetical columns. Non-JSON input passes through unchanged.
func ApplyTable(input string) string {
	return applyTableStyled(input, tableStyle{})
}

// applyTableStyled parses JSON input and renders it with the given style.
// Non-JSON input passes through unchanged.
func applyTableStyled(input string, style tableStyle) string {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return input
	}
	return style.renderValue(data)
}

// renderValue dispatches to the appropriate table renderer based on type.
func (s tableStyle) renderValue(v any) string {
	switch val := v.(type) {
	case nil:
		// A JSON null is an answer that carries nothing, which is what
		// emptyMarker states for an empty map and an empty list already. Without
		// this case it reaches the fmt.Sprint below and an operator reads
		// "<nil>", a Go spelling of a Go zero value, for a command that
		// succeeded and had nothing to report.
		//
		// The value stays null on every machine-facing rendering: | json, | yaml
		// and | raw answer a program, and null is what a program parses. This is
		// the human rendering alone (owner directive, 2026-08-21: returning nil
		// is fine, printing it is not).
		return emptyMarker
	case map[string]any:
		if _, hasPipe := val[pipeMetaKey]; hasPipe && len(val) == 2 {
			for k, inner := range val {
				if k != pipeMetaKey {
					return s.renderValue(inner)
				}
			}
		}
		if len(val) == 0 {
			return emptyMarker
		}
		// Single-key wrapper map (e.g., {"peers": ...}): unwrap and render the value.
		// Common JSON API pattern where the top key is just a namespace.
		if len(val) == 1 {
			for _, inner := range val {
				switch inner.(type) {
				case map[string]any, []any:
					return s.renderValue(inner)
				}
			}
		}
		// Check if this is a map-of-maps with homogeneous keys (e.g., peers indexed by IP).
		// Render as columnar table with the parent key as first column.
		if childKeys := homogeneousMapOfMapsKeys(val); childKeys != nil {
			return s.renderMapOfMaps(val, childKeys)
		}
		return s.renderRecord(val)
	case []any:
		if len(val) == 0 {
			return emptyMarker
		}
		if _, ok := val[0].(map[string]any); ok {
			return s.renderList(val)
		}
		return s.renderPrimitiveList(val)
	}
	var tb textbuf.Buffer
	return tb.Str(fmt.Sprint(formatNumber(v))).Byte('\n').String()
}

// homogeneousMapOfMapsKeys returns the shared child keys if every value in m is a map
// with identical key sets, or nil if the map is not a homogeneous map-of-maps.
func homogeneousMapOfMapsKeys(m map[string]any) []string {
	if len(m) < 2 {
		return nil
	}
	var refKeys []string
	for _, v := range m {
		child, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		keys := tableSortedKeys(child)
		if len(keys) == 0 {
			return nil
		}
		if refKeys == nil {
			refKeys = keys
			continue
		}
		if len(keys) != len(refKeys) {
			return nil
		}
		for i, k := range keys {
			if k != refKeys[i] {
				return nil
			}
		}
	}
	return refKeys
}

// renderMapOfMaps renders a map-of-maps as a columnar table, auto-fitting to
// terminal width or applying explicit orientation modifiers.
// The parent key becomes the first column; child keys become the remaining columns.
func (s tableStyle) renderMapOfMaps(m map[string]any, childKeys []string) string {
	s = s.withDefaultMaxDepth(defaultTableMaxDepth)
	// The parent keys identify rows (a peer address, a family name), so they
	// stay alphabetical. Only the child keys are columns.
	parentKeys := tableSortedKeys(m)
	children := make([]map[string]any, len(parentKeys))
	for i, parentKey := range parentKeys {
		children[i], _ = m[parentKey].(map[string]any)
	}
	plan := s.planTableCells(children)
	childKeys = plan.visible(s.orderKeys(childKeys))

	// All columns: parent key header + child key headers.
	allCols := make([]string, 0, 1+len(childKeys))
	allCols = append(allCols, "") // first column has no header (it's the key)
	for _, childKey := range childKeys {
		allCols = append(allCols, s.planHeading(plan, childKey))
	}

	// Initialize widths from header names.
	widths := make([]int, len(allCols))
	for i, col := range allCols {
		widths[i] = displayWidth(col)
	}

	// Build rows.
	rows := make([][]tableCell, len(parentKeys))
	for rowIdx, parentKey := range parentKeys {
		row := make([]tableCell, len(allCols))
		row[0] = cellFromString(parentKey)
		if row[0].width > widths[0] {
			widths[0] = row[0].width
		}
		child := children[rowIdx]
		for colIdx, childKey := range childKeys {
			if v, ok := child[childKey]; ok {
				row[colIdx+1] = s.cellAt(plan.row(rowIdx), childKey, v)
			} else {
				row[colIdx+1] = cellFromString("")
			}
			if row[colIdx+1].width > widths[colIdx+1] {
				widths[colIdx+1] = row[colIdx+1].width
			}
		}
		rows[rowIdx] = row
	}

	return s.renderTableMatrix(tableMatrix{
		headings:         allCols,
		rows:             rows,
		colWidths:        widths,
		firstColIsRowKey: true,
	})
}

// objectList returns the non-empty slice when v is a list of JSON objects.
func objectList(v any) ([]any, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	if len(arr) == 0 {
		return nil, false
	}
	if _, ok := arr[0].(map[string]any); !ok {
		return nil, false
	}
	return arr, true
}

// renderRecord renders a map as a two-column key-value table, placing any
// sibling object lists full-width below the scalar block under a "<key>:"
// heading.
func (s tableStyle) renderRecord(m map[string]any) string {
	return s.renderRecordWithHeadings(m, false)
}

func (s tableStyle) renderRecordWithHeadings(m map[string]any, useHeadings bool) string {
	s = s.withDefaultMaxDepth(defaultRecordMaxDepth)
	// For each cell the record renders, its replaced keys leave and its text
	// takes the anchor's value. A record no cell renders (the speaker header
	// above a table of peers) renders untouched, and its nested lists render
	// with the same cells.
	plan := s.planTableCells([]map[string]any{m})
	projection := plan.row(0)
	keys := plan.visible(s.orderKeys(tableSortedKeys(m)))
	if len(keys) == 0 {
		return emptyMarker
	}

	type listSection struct {
		key string
		arr []any
	}
	var scalarKeys []string
	var lists []listSection
	canExpandNested := !s.exceedsMaxDepth(s.depth + 1)
	for _, k := range keys {
		_, shown := projection.shown[k]
		if canExpandNested && !shown {
			if arr, isList := objectList(m[k]); isList {
				lists = append(lists, listSection{key: k, arr: arr})
				continue
			}
		}
		scalarKeys = append(scalarKeys, k)
	}

	if len(lists) == 0 {
		return s.renderKeyValues(m, scalarKeys, useHeadings, plan)
	}

	var b textbuf.Buffer
	if len(scalarKeys) > 0 {
		b.WriteString(s.renderKeyValues(m, scalarKeys, useHeadings, plan))
	}
	nestedStyle := s.nested()
	for _, section := range lists {
		if b.Len() > 0 {
			b.Byte('\n')
		}
		label := section.key
		if useHeadings {
			label = s.heading(section.key)
		}
		b.WriteString(label)
		b.WriteString(":\n")
		b.WriteString(nestedStyle.renderList(section.arr))
	}
	return b.String()
}

func (s tableStyle) renderKeyValues(m map[string]any, keys []string, useHeadings bool, plan tableCellPlan) string {
	keyCells := make([]tableCell, len(keys))
	valCells := make([]tableCell, len(keys))
	keyWidth, valWidth := 0, 0

	for i, k := range keys {
		label := k
		if useHeadings {
			label = s.heading(k)
		}
		if cellLabel := plan.labels[k]; cellLabel != "" {
			label = cellLabel
		}
		keyCells[i] = cellFromString(label)
		valCells[i] = s.cellAt(plan.row(0), k, m[k])
		if keyCells[i].width > keyWidth {
			keyWidth = keyCells[i].width
		}
		if valCells[i].width > valWidth {
			valWidth = valCells[i].width
		}
	}

	widths := []int{keyWidth, valWidth}
	var b textbuf.Buffer
	b.WriteString(s.drawBorder(widths, '┌', '┬', '┐'))
	for i := range keys {
		s.writeRow(&b, []tableCell{keyCells[i], valCells[i]}, widths)
	}
	b.WriteString(s.drawBorder(widths, '└', '┴', '┘'))
	return b.String()
}

// renderList renders an array of objects as a columnar table with headers (or
// transposed / stacked vertical blocks according to width and orientation), or
// as vertical key-value rows when the array holds a single object.
func (s tableStyle) renderList(arr []any) string {
	if len(arr) == 1 {
		if m, ok := arr[0].(map[string]any); ok {
			return s.renderRecordWithHeadings(m, true)
		}
	}

	s = s.withDefaultMaxDepth(defaultTableMaxDepth)

	// Collect union of all keys.
	keySet := make(map[string]bool)
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			for k := range m {
				if k == pipeMetaKey {
					continue
				}
				keySet[k] = true
			}
		}
	}
	if len(keySet) == 0 {
		return emptyMarker
	}

	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// The cells are evaluated once per row, and the matrix holds the rendered
	// text, so width fitting and every orientation measure a cell as shown.
	objects := make([]map[string]any, len(arr))
	for i, item := range arr {
		objects[i], _ = item.(map[string]any)
	}
	plan := s.planTableCells(objects)
	keys = plan.visible(s.orderKeys(keys))

	// Initialize headings and widths from header names.
	headings := make([]string, len(keys))
	widths := make([]int, len(keys))
	for i, k := range keys {
		headings[i] = s.planHeading(plan, k)
		widths[i] = displayWidth(headings[i])
	}

	// Build data rows and update widths.
	rows := make([][]tableCell, len(arr))
	for rowIdx, item := range arr {
		row := make([]tableCell, len(keys))
		m, ok := item.(map[string]any)
		for colIdx, k := range keys {
			if ok {
				if v, exists := m[k]; exists {
					row[colIdx] = s.cellAt(plan.row(rowIdx), k, v)
				} else {
					row[colIdx] = cellFromString("")
				}
			} else {
				// Non-object in array — put in first column only.
				if colIdx == 0 {
					row[colIdx] = s.cellFromValue(item)
				} else {
					row[colIdx] = cellFromString("")
				}
			}
			if row[colIdx].width > widths[colIdx] {
				widths[colIdx] = row[colIdx].width
			}
		}
		rows[rowIdx] = row
	}

	return s.renderTableMatrix(tableMatrix{
		headings:  headings,
		rows:      rows,
		colWidths: widths,
	})
}

// renderPrimitiveList renders an array of non-object values as a single-column table.
func (s tableStyle) renderPrimitiveList(arr []any) string {
	s = s.withDefaultMaxDepth(defaultTableMaxDepth)
	cells := make([]tableCell, len(arr))
	width := 0
	for i, item := range arr {
		cells[i] = s.cellFromValue(item)
		if cells[i].width > width {
			width = cells[i].width
		}
	}

	widths := []int{width}
	var b textbuf.Buffer
	b.WriteString(s.drawBorder(widths, '┌', '┬', '┐'))
	for _, c := range cells {
		s.writeRow(&b, []tableCell{c}, widths)
	}
	b.WriteString(s.drawBorder(widths, '└', '┴', '┘'))
	return b.String()
}

// cellFromValue creates a table cell from any JSON value.
// Objects and arrays render as nested sub-tables while below maxDepth, and as
// compact single-line summaries at or beyond maxDepth.
func (s tableStyle) cellFromValue(v any) tableCell {
	nextDepth := s.depth + 1
	switch val := v.(type) {
	case map[string]any:
		if s.exceedsMaxDepth(nextDepth) {
			return cellFromString(summarizeMap(val))
		}
		if len(val) == 0 {
			return cellFromString("")
		}
		return cellFromString(strings.TrimRight(s.nested().renderRecord(val), "\n"))
	case []any:
		if s.exceedsMaxDepth(nextDepth) {
			return cellFromString(summarizeSlice(val))
		}
		if len(val) == 0 {
			return cellFromString("")
		}
		if _, ok := val[0].(map[string]any); ok {
			return cellFromString(strings.TrimRight(s.nested().renderList(val), "\n"))
		}
		// Inline array of primitives.
		parts := make([]string, len(val))
		for i, item := range val {
			parts[i] = fmt.Sprint(formatNumber(item))
		}
		var tb textbuf.Buffer
		return cellFromString(tb.Byte('[').Join(parts, ", ").Byte(']').String())
	case bool:
		return cellFromString(fmt.Sprint(val))
	case nil:
		return cellFromString("")
	}
	return cellFromString(fmt.Sprint(formatNumber(v)))
}

// cellFromString wraps a string (possibly multi-line) into a tableCell.
func cellFromString(s string) tableCell {
	if s == "" {
		return tableCell{lines: []string{""}, width: 0}
	}
	lines := strings.Split(s, "\n")
	width := 0
	for _, line := range lines {
		if w := displayWidth(line); w > width {
			width = w
		}
	}
	return tableCell{lines: lines, width: width}
}

// drawBorder creates a horizontal border line using box-drawing characters.
// In plain mode, returns empty string (no borders).
func (s tableStyle) drawBorder(widths []int, left, mid, right rune) string {
	if s.plain {
		return ""
	}
	var b textbuf.Buffer
	b.WriteRune(left)
	for i, w := range widths {
		b.Repeat("─", w+2)
		if i < len(widths)-1 {
			b.WriteRune(mid)
		}
	}
	b.WriteRune(right)
	b.Byte('\n')
	return b.String()
}

// writeRow writes a potentially multi-line row to the builder.
// In box mode: │-delimited cells with padding. In plain mode: space-aligned columns.
func (s tableStyle) writeRow(b *textbuf.Buffer, cells []tableCell, widths []int) {
	// Find max height across all cells.
	height := 1
	for _, c := range cells {
		if len(c.lines) > height {
			height = len(c.lines)
		}
	}

	for lineIdx := range height {
		if !s.plain {
			b.WriteRune('│')
		}
		for colIdx, c := range cells {
			if s.plain && colIdx > 0 {
				b.WriteString("  ")
			}
			if !s.plain {
				b.WriteByte(' ')
			}
			line := ""
			if lineIdx < len(c.lines) {
				line = c.lines[lineIdx]
			}
			b.WriteString(line)
			// Pad to column width. Skip trailing padding on last column in plain mode.
			if !s.plain || colIdx < len(cells)-1 {
				for range widths[colIdx] - displayWidth(line) {
					b.WriteByte(' ')
				}
			}
			if !s.plain {
				b.WriteString(" │")
			}
		}
		b.WriteByte('\n')
	}
}

// orderKeys returns keys in the sequence the answer renders them, and drops
// the ones the operator chose not to see.
//
// Four cases, and the operators are additive. `| display` names the fields the
// answer leads with. `| fill` says whether the fields it did not name appear at
// all and in what sequence.
//
//   - Neither operator: the command's own declaration first, then the rest.
//   - `| fill` alone: every field, in the way it named. Nothing was displayed,
//     so every field is a remaining field.
//   - `| display` alone: the named fields alone, in the order they were named.
//     A record that holds none of them keeps every field, in the command's
//     own declared order.
//   - Both: the named fields, then the rest in the way fill named.
//
// The two sequences are independent, and they cover disjoint key sets. The
// names `| display` gave order the fields it named. The command's own
// declaration still orders the rest whenever `| fill` names no way of its own.
//
// A BUILT-IN order never hides a field: a reader who did not ask for the order
// reads an absent column as an absent value. An operator who typed `| display`
// DID ask, so a key this method drops is one they chose to drop.
//
// An operator's request replaces the declared orders rather than joining them.
// It names the few columns the question is about. Ranking it against a
// nineteen-name declaration by how many keys each one hits would lose it every
// time.
//
// No caller measures a column to answer this. `| fill overall` ordered by
// rendered width and was removed on 2026-08-19, so every way here is decided
// from the key set alone and this method reads no cell.
func (s tableStyle) orderKeys(keys []string) []string {
	request := s.request
	if len(request.selected) == 0 && request.fill == fillNone {
		return s.declaredKeys(keys)
	}

	selected, rest := splitByOrder(keys, request.selected)
	if request.fill == fillNone {
		// A record that shares none of the selected fields is not the one
		// whose columns the operator was choosing. Emptying it would answer a
		// nested sub-table with a box and no rows, and the request says
		// nothing about its sequence, so the command's own declaration orders
		// it as it does when the operator asks for nothing: `select peers`
		// keeps the peer rows whole and leading with the peer.
		if len(selected) > 0 {
			return selected
		}
		return s.declaredKeys(keys)
	}
	return append(selected, s.fillKeys(keys, rest)...)
}

// declaredKeys returns keys with the columns the command declared first, in the
// declared order. Every other key comes after them in the order given, which
// every caller has already sorted alphabetically. Nothing is dropped.
//
// A command declares one order per record shape, so the order applied here is
// the one that fits these keys best (bestColumnOrder). That is what tells the
// peer rows of `show bgp` from the record that carries them. Both hold
// "uptime", and only the key set says which record is being rendered.
func (s tableStyle) declaredKeys(keys []string) []string {
	order := bestColumnOrder(s.orders, keys)
	if len(order) == 0 {
		return keys
	}
	declared, rest := splitByOrder(keys, order)
	return append(declared, rest...)
}

// splitByOrder divides keys into the ones order names, sorted into its
// sequence, and the ones it does not, left in the order they arrived.
func splitByOrder(keys []string, order ColumnOrder) (named, rest []string) {
	if len(order) == 0 {
		return nil, keys
	}

	rank := make(map[string]int, len(order))
	for i, name := range order {
		if _, seen := rank[name]; !seen {
			rank[name] = i
		}
	}

	named = make([]string, 0, len(keys))
	rest = make([]string, 0, len(keys))
	for _, k := range keys {
		if _, ok := rank[k]; ok {
			named = append(named, k)
			continue
		}
		rest = append(rest, k)
	}
	sort.SliceStable(named, func(i, j int) bool { return rank[named[i]] < rank[named[j]] })
	return named, rest
}

// fillKeys returns the remaining keys in the sequence `| fill` asked for.
//
// keys is the whole key set of the record, which is what says WHICH record
// shape is being rendered. rest is the part `| display` did not name, which is
// what gets ordered.
func (s tableStyle) fillKeys(keys, rest []string) []string {
	filled := make([]string, len(rest))
	copy(filled, rest)

	switch s.request.fill {
	case fillAlpha:
		slices.Sort(filled)
	case fillDefault:
		// The command's own declaration orders what the operator did not name.
		// The shape is read from the whole key set, because that is what tells
		// one record shape of a command from another. The declaration is then
		// applied to the part that is left. A command that declared none leaves
		// the remainder as it arrived, which is by name.
		declared, undeclared := splitByOrder(filled, bestColumnOrder(s.orders, keys))
		filled = slices.Concat(declared, undeclared)
	case fillNone:
		// Unreachable: orderKeys answers before it calls this.
	default:
		panic("BUG: unknown column fill order")
	}

	if s.request.reverse {
		slices.Reverse(filled)
	}
	return filled
}

// bestColumnOrder returns the declared order that names the most of keys, and
// nil when no order names any of them. An equal count goes to the tighter
// order, the one with fewer of its names absent from keys, and only when that
// is equal too to the order declared first. So the order a record renders in
// is the declaration that fits its key set, whichever order a package declares
// its orders in: a compact row a short order names whole is not drawn in the
// order of a long one that also names every key it holds.
func bestColumnOrder(orders []ColumnOrder, keys []string) ColumnOrder {
	if len(orders) == 0 {
		return nil
	}

	present := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		present[k] = struct{}{}
	}

	var best ColumnOrder
	bestHits, bestAbsent := 0, 0
	for _, order := range orders {
		hits := 0
		for _, name := range order {
			if _, ok := present[name]; ok {
				hits++
			}
		}
		absent := len(order) - hits
		if hits > bestHits {
			best, bestHits, bestAbsent = order, hits, absent
			continue
		}
		if hits == 0 {
			continue
		}
		if hits < bestHits {
			continue
		}
		if absent < bestAbsent {
			best, bestAbsent = order, absent
		}
	}
	return best
}

// tableSortedKeys returns map keys sorted alphabetically,
// excluding the "pipe" metadata key which is infrastructure, not user data.
func tableSortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		if k == pipeMetaKey {
			continue
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
