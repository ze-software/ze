// Design: docs/architecture/config/syntax.md — the screen's short forms, and the full blocks that open them
// Related: diff_tree.go — renderDiffLines maps the change view's rows onto the working text
// Related: model_render.go — validationLineMapping maps a view onto the validated text
// Related: validated_span.go — the lines of the validated text a view under a path prints

package cli

import "strings"

// unfolding reads rows printed in full blocks against a text that prints the
// same statements in the screen's short forms (config.FormScreen). The screen
// prints a key-only entry as `hop 192.0.2.1`, a container holding one
// statement on that statement's line (`next hop 192.0.2.1`, `next interface
// ppp0 2`), and every form prints a container's one leaf inline (`bgp
// router-id 192.0.2.2`). Rows open such a line into `next {`, `hop 192.0.2.1
// {`, `}`, `}`.
//
// One row stands for the short line: the row of the statement the line ends
// on (`hop 192.0.2.1 {`, `ppp0 2`, `router-id 192.0.2.2`), which is where a
// validation hint on that line belongs. The rows that open the containers
// above it, and every closing row, stand for no line. A row the short line
// does not print (a display-only password row inside the opened block) stands
// for none either.
//
// It is the one reader of this shape: the change view's rows against the
// working text (renderDiffLines) and a view against the validated text
// (Model.validationLineMapping) both walk it. The view is the whole
// configuration against the whole validated text, or a view under a path
// against the lines of that text the path prints (validatedSpan), in the
// screen's short forms or in the full blocks of its change view. The zero
// value has nothing open. NOT safe for concurrent use.
type unfolding struct {
	line     int      // 1-based number of the short line the rows are opening
	rest     string   // what that line holds that no row printed yet, as its row prints it; "" once printed
	closings []string // the closing rows the opened blocks owe, innermost last
}

// opened reports whether a row opened a block that has not closed yet. While
// it has, every row goes to inside and none to begin.
func (u *unfolding) opened() bool {
	return len(u.closings) > 0
}

// begin reads row against short, the next line of the short-form text,
// numbered line. taken reports that row is that line or opens it, so the
// caller's walk moves past the line; a row that is neither leaves the line to
// a later row. mapped reports that row stands for the line. MUST NOT be called
// while opened answers true.
func (u *unfolding) begin(row, short string, line int) (mapped, taken bool) {
	row = foldStatement(row)
	short = foldStatement(short)
	if row == short {
		return true, true
	}
	if row == short+" {" {
		// A key-only entry, opened as its block: the row is the whole line.
		u.line = line
		u.closings = append(u.closings, closingRow(row))
		return true, true
	}
	rest, ok := unfoldedRest(row, short)
	if !ok {
		return false, false
	}
	u.line = line
	u.rest = rest
	u.closings = append(u.closings, closingRow(row))
	return false, true
}

// inside reads a row of the block the rows opened, and answers the short
// line's number when row is the statement that line ends on. MUST be called
// only while opened answers true.
func (u *unfolding) inside(row string) (line int, mapped bool) {
	row = foldStatement(row)
	if row == u.closings[len(u.closings)-1] {
		u.closings = u.closings[:len(u.closings)-1]
		if len(u.closings) == 0 {
			u.line = 0
			u.rest = ""
		}
		return 0, false
	}
	if u.rest == "" {
		return 0, false
	}
	if row == u.rest {
		u.rest = ""
		return u.line, true
	}
	if row == u.rest+" {" {
		u.rest = ""
		u.closings = append(u.closings, closingRow(row))
		return u.line, true
	}
	if rest, ok := unfoldedRest(row, u.rest); ok {
		u.rest = rest
		u.closings = append(u.closings, closingRow(row))
	}
	return 0, false
}

// unfoldedPositions walks rows, a print of the statements of short that may
// open its lines into blocks and add rows of its own, and answers the 1-based
// line of short each row stands for. A row short does not print (a
// display-only row, an opening row above the line's statement, a closing row
// of an opened block) has no entry. complete is false when a line of short is
// left that no row opened: the two texts then differ by more than opened
// lines and added rows, and the positions found so far place nothing reliably.
func unfoldedPositions(rows, short []string) (positions map[int]int, complete bool) {
	positions = make(map[int]int)
	next := 0
	var open unfolding
	for i, row := range rows {
		if open.opened() {
			if line, mapped := open.inside(row); mapped {
				positions[i+1] = line
			}
			continue
		}
		if next >= len(short) {
			continue
		}
		mapped, taken := open.begin(row, short[next], next+1)
		if !taken {
			continue // A row short does not print.
		}
		next++
		if mapped {
			positions[i+1] = next
		}
	}
	return positions, next == len(short)
}

// unfoldedRest matches a row that opens a block against the short line that
// holds the block's one statement. It answers that statement as the next row
// prints it, one tab deeper: `\thop 192.0.2.1` for the row `next {` and the
// line `next hop 192.0.2.1`. ok is false when row opens no block, when short
// does not start with the row's own words, and when short ends on a brace: a
// line that opens or closes a block folds nothing, and `peer A {` would
// otherwise read as `peer A` holding `{`.
func unfoldedRest(row, short string) (rest string, ok bool) {
	head, opens := strings.CutSuffix(row, " {")
	if !opens {
		return "", false
	}
	if strings.HasSuffix(short, "{") {
		return "", false
	}
	if strings.HasSuffix(short, "}") {
		return "", false
	}
	rest, ok = strings.CutPrefix(short, head+" ")
	if !ok {
		return "", false
	}
	return lineIndent(head) + "\t" + rest, true
}

// closingRow answers the row that closes the block row opens: `}` at the
// row's own indentation.
func closingRow(row string) string {
	return lineIndent(row) + "}"
}

// lineIndent answers the tabs a printed line starts with.
func lineIndent(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, "\t"))]
}

// foldStatement answers line without its trailing comment, its indentation
// kept: two prints of one statement compare equal whether or not one of them
// carries the comment the screen prints after a statement.
func foldStatement(line string) string {
	return lineIndent(line) + diffStatementKey(line)
}
