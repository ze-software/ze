// Design: docs/architecture/cli/output-and-pipes.md — depth-limited nested summaries and width-aware table orientation
// Overview: pipe_table.go — table and text rendering entry points
//
// pipe_table_layout.go implements bounded-depth nested summaries, ANSI/UTF-8
// display width measurement, and width-aware multi-row table orientation
// (horizontal columns, auto-transpose, banded explicit transpose, and stacked
// vertical key-value blocks).
package command

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// defaultTableMaxDepth collapses nested objects and lists inside multi-row
	// table cells by default so tables stay readable without nested boxes.
	defaultTableMaxDepth = 1
	// defaultRecordMaxDepth expands depth-1 nested sections of a single
	// vertical record while summarizing depth-2+ descendants.
	defaultRecordMaxDepth = 2
	// maxRecursiveRenderDepth bounds internal recursion under `| recursive` so
	// deeply crafted JSON cannot exhaust the stack.
	maxRecursiveRenderDepth = 128

	inlineObjectMaxKeys         = 3
	inlineObjectMaxWidth        = 40
	stateBreakdownMaxKinds      = 3
	stateBreakdownMaxWidth      = 64
	stateBreakdownMaxValueWidth = 24
	emptyObjectSummary          = "-"

	// wrappedValueWidthMin is the narrowest value column wrapValue fills: below
	// it a sentence becomes one word per line, harder to read than a long line.
	wrappedValueWidthMin = 20
)

// tableMatrix is a pre-measured multi-row table shared by horizontal,
// transposed, and stacked vertical renderers.
type tableMatrix struct {
	headings         []string
	rows             [][]tableCell
	colWidths        []int
	firstColIsRowKey bool
}

// displayWidth returns the visual terminal column width of s, ignoring ANSI
// escape sequences and honoring Unicode wide characters.
func displayWidth(s string) int {
	return ansi.StringWidth(s)
}

func (s tableStyle) withDefaultMaxDepth(defaultCap int) tableStyle {
	if s.maxDepth == 0 {
		s.maxDepth = defaultCap
	}
	return s
}

func (s tableStyle) nested() tableStyle {
	s.depth++
	return s
}

func (s tableStyle) exceedsMaxDepth(depth int) bool {
	if s.maxDepth == RenderDepthRecursive {
		return depth >= maxRecursiveRenderDepth
	}
	if s.maxDepth <= 0 {
		return false
	}
	return depth >= s.maxDepth
}

// renderedTableWidth returns the exact maximum visual line width produced by
// drawBorder and writeRow for a table with the given column widths.
func (s tableStyle) renderedTableWidth(widths []int) int {
	if len(widths) == 0 {
		return 0
	}
	total := 0
	for _, w := range widths {
		total += w
	}
	if s.plain {
		return total + 2*(len(widths)-1)
	}
	return 1 + total + 3*len(widths)
}

// renderTableMatrix chooses and renders the horizontal, transposed, or stacked
// vertical layout for a multi-row table according to s.orientation and s.width.
func (s tableStyle) renderTableMatrix(m tableMatrix) string {
	if len(m.headings) == 0 {
		return emptyMarker
	}
	if len(m.rows) == 0 {
		return emptyMarker
	}

	switch s.orientation {
	case OrientationWide:
		return s.renderHorizontalMatrix(m)
	case OrientationVertical:
		return s.renderVerticalBlocks(m)
	case OrientationTranspose:
		return s.renderTransposedMatrix(m)
	case OrientationAuto:
		return s.renderAutoFitMatrix(m)
	default:
		panic("BUG: command: unknown TableOrientation")
	}
}

func (s tableStyle) renderAutoFitMatrix(m tableMatrix) string {
	if s.width <= 0 {
		return s.renderHorizontalMatrix(m)
	}
	if s.renderedTableWidth(m.colWidths) <= s.width {
		return s.renderHorizontalMatrix(m)
	}
	if len(m.rows) >= 2 {
		labelWidth, itemWidths := matrixTransposedWidths(m)
		allWidths := make([]int, 0, 1+len(itemWidths))
		allWidths = append(allWidths, labelWidth)
		allWidths = append(allWidths, itemWidths...)
		if s.renderedTableWidth(allWidths) <= s.width {
			return s.renderTransposedBand(m, labelWidth, itemWidths, 0, len(m.rows))
		}
	}
	return s.renderVerticalBlocks(m)
}

func (s tableStyle) renderHorizontalMatrix(m tableMatrix) string {
	var b textbuf.Buffer
	b.WriteString(s.drawBorder(m.colWidths, '┌', '┬', '┐'))

	headerCells := make([]tableCell, len(m.headings))
	for i, heading := range m.headings {
		headerCells[i] = cellFromString(heading)
	}
	s.writeRow(&b, headerCells, m.colWidths)
	b.WriteString(s.drawBorder(m.colWidths, '├', '┼', '┤'))

	for _, row := range m.rows {
		s.writeRow(&b, row, m.colWidths)
	}
	b.WriteString(s.drawBorder(m.colWidths, '└', '┴', '┘'))
	return b.String()
}

func (s tableStyle) renderTransposedMatrix(m tableMatrix) string {
	labelWidth, itemWidths := matrixTransposedWidths(m)
	if s.width <= 0 {
		return s.renderTransposedBand(m, labelWidth, itemWidths, 0, len(m.rows))
	}

	var b textbuf.Buffer
	bandGap := 3
	if s.plain {
		bandGap = 2
	}

	for start := 0; start < len(m.rows); {
		end := start + 1
		bandWidth := s.renderedTableWidth([]int{labelWidth, itemWidths[start]})
		for end < len(m.rows) {
			nextWidth := bandWidth + bandGap + itemWidths[end]
			if nextWidth > s.width {
				break
			}
			bandWidth = nextWidth
			end++
		}
		if start > 0 {
			b.Byte('\n')
		}
		b.WriteString(s.renderTransposedBand(m, labelWidth, itemWidths, start, end))
		start = end
	}
	return b.String()
}

func (s tableStyle) renderTransposedBand(m tableMatrix, labelWidth int, itemWidths []int, start, end int) string {
	bandCount := end - start
	widths := make([]int, 1+bandCount)
	widths[0] = labelWidth
	for i := range bandCount {
		widths[i+1] = itemWidths[start+i]
	}

	var b textbuf.Buffer
	b.WriteString(s.drawBorder(widths, '┌', '┬', '┐'))

	cells := make([]tableCell, 1+bandCount)
	cells[0] = cellFromString(m.headings[0])
	for i := range bandCount {
		cells[i+1] = m.rows[start+i][0]
	}
	s.writeRow(&b, cells, widths)

	if len(m.headings) > 1 {
		b.WriteString(s.drawBorder(widths, '├', '┼', '┤'))
		for fieldIdx := 1; fieldIdx < len(m.headings); fieldIdx++ {
			cells[0] = cellFromString(m.headings[fieldIdx])
			for i := range bandCount {
				cells[i+1] = m.rows[start+i][fieldIdx]
			}
			s.writeRow(&b, cells, widths)
		}
	}

	b.WriteString(s.drawBorder(widths, '└', '┴', '┘'))
	return b.String()
}

func (s tableStyle) renderVerticalBlocks(m tableMatrix) string {
	startField := 0
	if m.firstColIsRowKey {
		startField = 1
	}

	keyWidth := 0
	for fieldIdx := startField; fieldIdx < len(m.headings); fieldIdx++ {
		if w := displayWidth(m.headings[fieldIdx]); w > keyWidth {
			keyWidth = w
		}
	}

	var b textbuf.Buffer
	for rowIdx, row := range m.rows {
		if rowIdx > 0 {
			b.Byte('\n')
		}
		if m.firstColIsRowKey {
			if len(row[0].lines) > 0 && row[0].lines[0] != "" {
				b.Str(row[0].lines[0]).Str(":\n")
			}
		}

		values := make([]tableCell, len(m.headings))
		valWidth := 0
		for fieldIdx := startField; fieldIdx < len(m.headings); fieldIdx++ {
			values[fieldIdx] = s.wrapValue(row[fieldIdx], keyWidth)
			if values[fieldIdx].width > valWidth {
				valWidth = values[fieldIdx].width
			}
		}

		widths := []int{keyWidth, valWidth}
		b.WriteString(s.drawBorder(widths, '┌', '┬', '┐'))
		for fieldIdx := startField; fieldIdx < len(m.headings); fieldIdx++ {
			s.writeRow(&b, []tableCell{cellFromString(m.headings[fieldIdx]), values[fieldIdx]}, widths)
		}
		b.WriteString(s.drawBorder(widths, '└', '┴', '┘'))
	}
	return b.String()
}

// wrapValue breaks a one-line value at its spaces so that a key-value row whose
// key column is keyWidth wide fits s.width, its later lines aligned under the
// first. A value with several lines is a nested table and is left whole, as is
// every value under `| wide`, with no known width, or where fewer than
// wrappedValueWidthMin columns are left. A word longer than the room (a URL)
// keeps its own line and is never cut, so it can still be copied.
func (s tableStyle) wrapValue(cell tableCell, keyWidth int) tableCell {
	if s.width <= 0 {
		return cell
	}
	if s.orientation == OrientationWide {
		return cell
	}
	if len(cell.lines) != 1 {
		return cell
	}
	room := s.width - s.renderedTableWidth([]int{keyWidth, 0})
	if room < wrappedValueWidthMin {
		return cell
	}
	if cell.width <= room {
		return cell
	}

	var wrapped tableCell
	var line textbuf.Buffer
	lineWidth := 0
	flush := func() {
		wrapped.lines = append(wrapped.lines, line.String())
		wrapped.width = max(wrapped.width, lineWidth)
		line.Reset()
		lineWidth = 0
	}
	for word := range strings.FieldsSeq(cell.lines[0]) {
		wordWidth := displayWidth(word)
		if lineWidth > 0 {
			if lineWidth+1+wordWidth > room {
				flush()
			} else {
				line.Byte(' ')
				lineWidth++
			}
		}
		line.Str(word)
		lineWidth += wordWidth
	}
	flush()
	return wrapped
}

func matrixTransposedWidths(m tableMatrix) (labelWidth int, itemWidths []int) {
	for _, heading := range m.headings {
		if w := displayWidth(heading); w > labelWidth {
			labelWidth = w
		}
	}
	itemWidths = make([]int, len(m.rows))
	for rowIdx, row := range m.rows {
		w := 0
		for _, cell := range row {
			if cell.width > w {
				w = cell.width
			}
		}
		itemWidths[rowIdx] = w
	}
	return labelWidth, itemWidths
}

// summarizeMap renders a single-line compact summary for a nested object at or
// beyond the rendering depth cap.
func summarizeMap(m map[string]any) string {
	keys := tableSortedKeys(m)
	if len(keys) == 0 {
		return emptyObjectSummary
	}
	if inline, ok := inlineScalarMap(m, keys); ok {
		return inline
	}
	return countLabel(len(keys), "field", "fields")
}

// inlineScalarMap formats a small map of scalar key-value pairs as
// "k1=v1, k2=v2" when it holds at most inlineObjectMaxKeys keys and fits within
// inlineObjectMaxWidth visual columns.
func inlineScalarMap(m map[string]any, keys []string) (string, bool) {
	if len(keys) > inlineObjectMaxKeys {
		return "", false
	}
	var tb textbuf.Buffer
	for i, k := range keys {
		scalar, ok := formatInlineScalar(m[k])
		if !ok {
			return "", false
		}
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(k).Byte('=').Str(scalar)
	}
	candidate := tb.String()
	if displayWidth(candidate) > inlineObjectMaxWidth {
		return "", false
	}
	return candidate, true
}

func formatInlineScalar(v any) (string, bool) {
	switch val := v.(type) {
	case map[string]any, []any:
		return "", false
	case nil:
		return "null", true
	case string:
		if strings.ContainsAny(val, "\n\r\t") {
			return "", false
		}
		return val, true
	case bool:
		return fmt.Sprint(val), true
	default:
		text := fmt.Sprint(formatNumber(v))
		if strings.ContainsAny(text, "\n\r\t") {
			return "", false
		}
		return text, true
	}
}

// summarizeSlice renders a single-line compact summary for a nested array at or
// beyond the rendering depth cap, including a bounded state breakdown when rows
// carry a state/status/peer-state scalar.
func summarizeSlice(arr []any) string {
	base := countLabel(len(arr), "item", "items")
	if len(arr) == 0 {
		return base
	}
	breakdown, ok := summarizeSliceStates(arr)
	if !ok {
		return base
	}
	var tb textbuf.Buffer
	tb.Str(base).Str(" (").Str(breakdown).Byte(')')
	candidate := tb.String()
	if displayWidth(candidate) > stateBreakdownMaxWidth {
		return base
	}
	return candidate
}

type stateCount struct {
	name  string
	count int
}

const summaryKeyState = "state"

var summaryStateKeys = []string{summaryKeyState, pipeNameStatus, "peer-state"}

func summarizeSliceStates(arr []any) (string, bool) {
	counts := make(map[string]int)
	totalMatched := 0
	for _, elem := range arr {
		row, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		state, found := rowSummaryState(row)
		if !found {
			continue
		}
		counts[state]++
		totalMatched++
		if len(counts) > stateBreakdownMaxKinds {
			return "", false
		}
	}
	if totalMatched == 0 {
		return "", false
	}

	entries := make([]stateCount, 0, len(counts))
	for name, count := range counts {
		entries = append(entries, stateCount{name: name, count: count})
	}
	slices.SortFunc(entries, func(a, b stateCount) int {
		if a.count != b.count {
			return b.count - a.count
		}
		return strings.Compare(a.name, b.name)
	})

	var tb textbuf.Buffer
	for i, entry := range entries {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Int(int64(entry.count)).Byte(' ').Str(entry.name)
	}
	return tb.String(), true
}

func rowSummaryState(row map[string]any) (string, bool) {
	for _, key := range summaryStateKeys {
		raw, exists := row[key]
		if !exists {
			continue
		}
		val, ok := raw.(string)
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		if strings.ContainsAny(val, "\n\r\t") {
			return "", false
		}
		if displayWidth(val) > stateBreakdownMaxValueWidth {
			return "", false
		}
		return val, true
	}
	return "", false
}

func countLabel(n int, singular, plural string) string {
	var tb textbuf.Buffer
	tb.Int(int64(n)).Byte(' ')
	if n == 1 {
		tb.Str(singular)
		return tb.String()
	}
	tb.Str(plural)
	return tb.String()
}
