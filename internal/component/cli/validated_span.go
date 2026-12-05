// Design: docs/architecture/config/yang-config-design.md — config editor
// Related: model_render.go — validationLineMapping places the rows of a view under a path through this span
// Related: line_fold.go — unfoldedPositions reads the view's rows against the span's rows
// Related: editor_mask.go — serializeView prints the span's rows

package cli

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
)

// validatedSpan is the part of the validated text that a view under a path
// prints: the lines of the statements at that path. Validation numbers its
// issues from the first line of the whole text, and a view under a path
// numbers its rows from its own first statement, so the span is what places
// one against the other.
type validatedSpan struct {
	// rows are those lines as a view prints them: from the first column,
	// secrets masked, in the screen's short forms.
	rows []string
	// above is how many lines of the validated text come before rows[0]. A
	// container folded onto its statement's line (`next hop 192.0.2.1`) has
	// its one row on that line, after the container's name.
	above int
}

// positions answers, for each row of content, the 1-based line of the
// validated text it stands for. content is a print of the span's statements:
// the screen's text, or the full blocks of a change view, which unfolding
// reads against the span's rows. A row the validated text does not print has
// no entry. The answer is empty, and places no row, when content differs
// from the span by more than opened lines and added rows.
func (s validatedSpan) positions(content string) map[int]int {
	placed := make(map[int]int)
	found, complete := unfoldedPositions(splitDiffLines(content), s.rows)
	if !complete {
		return placed
	}
	for row, line := range found {
		placed[row] = s.above + line
	}
	return placed
}

// validatedSpanAt answers the span of the view at path in validated, the text
// the validator checked (Editor.ContentAtPath of the whole configuration).
//
// The text is parsed back with a parser that records where each statement
// sits (config.Parser.RecordStatements) and keeps a value it would refuse as
// written (config.Parser.KeepRefusedValues), and path is followed in that
// tree. A candidate can hold a value the parser refuses, written by an API
// client that leaves it to commit-time validation, and the validator's hint
// for it names its statement's line: that statement is placed like any other.
// The tree read back is used only to place rows and is discarded.
//
// The span is then checked against the text itself: its rows, printed from
// the tree read back, MUST be the lines the record names. ok is false
// whenever one of those steps cannot answer, and the caller then places no
// hint: the text does not parse for a reason other than a value (a broken
// structure, a refused list key), the path reaches nothing, the parser kept
// no record of the block (a freeform or flex body, a row of positional
// values), or the lines found there are not the view's rows.
func (e *Editor) validatedSpanAt(validated string, path []string) (span validatedSpan, ok bool) {
	if !e.treeValid {
		return span, false
	}
	if e.tree == nil {
		return span, false
	}
	if e.schema == nil {
		return span, false
	}
	if config.DetectFormat(validated) != config.FormatHierarchical {
		return span, false
	}
	parser := config.NewParser(e.schema)
	parser.RecordStatements()
	parser.KeepRefusedValues()
	readBack, err := parser.Parse(validated)
	if err != nil {
		// A text whose structure, or a list key, the parser refuses has no
		// tree to place a statement in, so the view shows none of its hints.
		// The validator still reports it with its line, which `top show` draws.
		return span, false
	}
	target, ok := e.readBackTargetOf(readBack, path)
	if !ok {
		return span, false
	}
	line, folded, ok := target.start(parser)
	if !ok {
		return span, false
	}
	// The record is read. The tree is private to this call, so it is masked in
	// place and printed the way the view is.
	config.MaskSecretsInPlace(readBack, e.schema)
	rows := splitDiffLines(e.serializeView(readBack, target.path, config.FormScreen))
	if len(rows) == 0 {
		return span, false
	}
	lines := validatedLines{
		validated: splitDiffLines(validated),
		masked:    splitDiffLines(e.serializeView(readBack, nil, config.FormScreen)),
	}
	if folded {
		if len(rows) != 1 {
			return span, false
		}
		if !lines.endsWith(line, rows[0]) {
			return span, false
		}
		return validatedSpan{rows: rows, above: line - 1}, true
	}
	if !lines.hold(line, rows) {
		return span, false
	}
	return validatedSpan{rows: rows, above: line - 1}, true
}

// readBackTarget is where a view's path ends in the tree read back from the
// validated text.
type readBackTarget struct {
	// path reaches, in the read-back tree, the statements the view's path
	// reaches in the candidate. A list entry's address may differ between the
	// two (readBackWalk.pairedListKey).
	path []string
	// blocks are the read-back trees the path enters, the root first.
	blocks []*config.Tree
	// statement is the bare list or the leaf the path ends on, a statement of
	// the last block, and "" when the path ends on that block itself.
	statement string
}

// readBackTargetOf follows path in the candidate tree and in readBack at
// once. It enters a container by its name and a list entry by its place in
// the order the printer wrote the list. ok is false when the path reaches
// nothing in either tree.
func (e *Editor) readBackTargetOf(readBack *config.Tree, path []string) (target readBackTarget, ok bool) {
	target.blocks = []*config.Tree{readBack}
	walk := readBackWalk{candidate: e.tree, readBack: readBack}
	var schema schemaGetter = e.schema
	for i := 0; i < len(path); {
		name := path[i]
		node := schema.Get(name)
		if node == nil {
			return target, false
		}
		_, entered, step := walkSchemaNode(node, walk.candidate, name, path, i)
		if entered == nil {
			// The path leaves the blocks here, which only its last word may:
			// it names a bare list or a leaf of the block the walk stands in.
			if i+1 != len(path) {
				return target, false
			}
			target.path = append(target.path, name)
			target.statement = name
			return target, true
		}
		back, address, found := walk.entry(node, name, entered, step == 1)
		if !found {
			return target, false
		}
		target.path = append(append(target.path, name), address...)
		target.blocks = append(target.blocks, back)
		walk = readBackWalk{candidate: entered, readBack: back}
		// The four node kinds walkPathWithSchemaFrom descends into.
		switch n := node.(type) {
		case *config.ContainerNode:
			schema = n
		case *config.ListNode:
			schema = n
		case *config.FlexNode:
			schema = n
		case *config.InlineListNode:
			schema = n
		}
		i += step
	}
	return target, true
}

// start answers the 1-based line of the validated text the target's rows
// start on.
//
//   - A block the parser read statement by statement starts on the first row
//     of its first statement. Its head comments come before that row, and a
//     view of the block prints none of them.
//   - A bare list starts on the first row of its first entry, and a leaf on
//     the first row of its statement, both read from the block's record.
//   - A target in a block the parser kept no record of is folded: it sits on
//     the line of the statement that carries it (`next hop 192.0.2.1` for
//     the container next, `bgp router-id 192.0.2.1` for bgp or its leaf).
//
// ok is false when no record names the target.
func (t readBackTarget) start(parser *config.Parser) (line int, folded, ok bool) {
	statements, _ := parser.Statements(t.blocks[len(t.blocks)-1])
	if len(statements) == 0 {
		line, ok = t.foldedLine(parser)
		return line, true, ok
	}
	if t.statement == "" {
		return statements[0].FirstRow, false, true
	}
	for _, statement := range statements {
		if statement.Name == t.statement {
			return statement.FirstRow, false, true
		}
	}
	return 0, false, false
}

// foldedLine answers the line of the statement the target is folded onto:
// in the nearest block above it the parser recorded, the statement that
// stored the next block on the target's path. ok is false when that block's
// record names no such statement, as for an entry of a list written as rows
// of positional values.
func (t readBackTarget) foldedLine(parser *config.Parser) (line int, ok bool) {
	for i := len(t.blocks) - 2; i >= 0; i-- {
		statements, _ := parser.Statements(t.blocks[i])
		if len(statements) == 0 {
			continue
		}
		for _, statement := range statements {
			if statement.Tree == t.blocks[i+1] {
				return statement.Line, true
			}
		}
		return 0, false
	}
	return 0, false
}

// readBackWalk stands in one block of the candidate tree and in the block of
// the read-back tree that the printer wrote from it.
type readBackWalk struct {
	candidate *config.Tree
	readBack  *config.Tree
}

// entry answers the read-back tree that stands for entered, the tree the
// candidate's walk entered under name, and the path words after name that
// reach it in the read-back tree: none for a container or an anonymous list
// entry, the entry's address for a keyed one.
func (w readBackWalk) entry(node config.Node, name string, entered *config.Tree, anonymous bool) (back *config.Tree, address []string, ok bool) {
	list, keyed := node.(*config.ListNode)
	_, inline := node.(*config.InlineListNode)
	if !keyed && !inline {
		back = w.readBack.GetContainer(name)
		return back, nil, back != nil
	}
	key, paired := w.pairedListKey(name, entered)
	if !paired {
		return nil, nil, false
	}
	back = w.readBack.GetList(name)[key]
	if back == nil {
		return nil, nil, false
	}
	if anonymous {
		// The path names no key, so it reaches only the anonymous entry.
		return back, nil, key == config.KeyDefault
	}
	if keyed {
		return back, config.ListKeyTokens(list, key), true
	}
	return back, []string{key}, true
}

// pairedListKey answers the storage key, in the read-back block, of the
// entry of list name that stands for entry, an entry of that list in the
// candidate block.
//
// The printer writes a list's entries in one order (Tree.ListKeysAsPrinted)
// and the parser stores them in the order it reads them, so the two lists
// pair by position. They do not pair by storage key: of two entries written
// `peer edge`, the candidate can hold the survivor under the generated key
// `edge#1` after its twin was deleted, and the parser stores the one entry
// it reads back under `edge`.
//
// paired is false when the two lists do not read as one print of the other:
// they differ in length, or an entry and the one at its place differ in the
// key as written or in being deactivated. It is false too when entry is not
// in the candidate's list.
func (w readBackWalk) pairedListKey(name string, entry *config.Tree) (key string, paired bool) {
	written := w.candidate.ListKeysAsPrinted(name)
	read := w.readBack.ListKeysAsPrinted(name)
	if len(written) != len(read) {
		return "", false
	}
	candidates := w.candidate.GetList(name)
	readBacks := w.readBack.GetList(name)
	place := -1
	for i, candidateKey := range written {
		if w.candidate.ListEntryKey(name, candidateKey) != w.readBack.ListEntryKey(name, read[i]) {
			return "", false
		}
		if candidates[candidateKey].IsInactive() != readBacks[read[i]].IsInactive() {
			return "", false
		}
		if candidates[candidateKey] == entry {
			place = i
		}
	}
	if place < 0 {
		return "", false
	}
	return read[place], true
}

// validatedLines are the lines of the validated text, beside the lines of
// the masked print of the tree read back from it. The validated text holds
// each secret's value and a view holds its placeholder, so a row that holds
// a placeholder is compared with the masked print's line instead, which
// stands for the validated line only while the two texts have the same
// number of lines.
type validatedLines struct {
	validated []string
	masked    []string
}

// hold reports whether the validated text holds rows from line first on,
// each one tab-indented as deep as that line. Blank separator lines (such as
// the blank line writeBlockBody emits after a block's head comment) carry no
// leading tabs and match "" directly.
func (l validatedLines) hold(first int, rows []string) bool {
	if first < 1 {
		return false
	}
	if first > len(l.validated) {
		return false
	}
	indent := lineIndent(l.validated[first-1])
	for i, row := range rows {
		if !l.matches(first+i, row, func(text string) bool {
			if row == "" {
				return text == ""
			}
			rest, indented := strings.CutPrefix(text, indent)
			if !indented {
				return false
			}
			return rest == row
		}) {
			return false
		}
	}
	return true
}

// endsWith reports whether the validated line ends with row after another
// word: the line of a container folded onto its one statement, which is row.
// Any trailing comment on the folded container line belongs to the container,
// not to the inner row, so it is stripped before matching.
func (l validatedLines) endsWith(line int, row string) bool {
	return l.matches(line, row, func(text string) bool {
		return strings.HasSuffix(strings.TrimLeft(foldStatement(text), "\t"), " "+row)
	})
}

// matches reports whether same accepts the validated line, or, for a row
// that holds a masked secret, the same line of the masked print.
func (l validatedLines) matches(line int, row string, same func(text string) bool) bool {
	if line < 1 {
		return false
	}
	if line > len(l.validated) {
		return false
	}
	if same(l.validated[line-1]) {
		return true
	}
	if !strings.Contains(row, config.SecretDataPlaceholder) {
		return false
	}
	if len(l.masked) != len(l.validated) {
		return false
	}
	return same(l.masked[line-1])
}
