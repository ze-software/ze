// Design: docs/architecture/config/yang-config-design.md -- config tree mutation commands
// Overview: model_commands_insert.go -- cmdInsertEntry, the entry form of insert
// Related: model_commands_edit.go -- cmdInsert, which asks for these refusals
// Related: fix_frame.go -- FrameFix, the one framer of editor fix lines

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// insertEntryRule and insertPathRule are the reasons behind a refused path.
	insertEntryRule = "insert places a leaf-list member first, last, before or after another member, and moves a list entry before or after another entry."
	insertPathRule  = "Each word of the path names what the configuration schema has at that place."
	// insertMemberSide holds the place of a leaf-list position the operator chooses.
	insertMemberSide = "<first|last>"
	// insertAnyEntryForm is the entry form for a list the line does not name.
	insertAnyEntryForm = "<list path> <entry> before <entry>"
)

// splitMemberInsert reads the leaf-list form of insert from the end of args. It
// answers no words when args hold no position where that form reads one.
func splitMemberInsert(args []string) (pathAndValue []string, position, ref string) {
	if len(args) < 3 {
		return nil, "", ""
	}
	last := args[len(args)-1]
	switch last {
	case config.InsertFirst, config.InsertLast:
		return args[:len(args)-1], last, ""
	}
	if len(args) < 4 {
		return nil, "", ""
	}
	if side := args[len(args)-2]; isInsertSide(side) {
		return args[:len(args)-2], side, last
	}
	return nil, "", ""
}

// isInsertSide reports whether word is a position both forms of insert take.
func isInsertSide(word string) bool {
	return word == config.InsertBefore || word == config.InsertAfter
}

// isLeafListNode reports whether insert places a member in node.
func isLeafListNode(node config.Node) bool {
	switch node.(type) {
	case *config.ValueOrArrayNode, *config.BracketLeafListNode:
		return true
	}
	return false
}

// insertWords turns words the operator typed into words of a proposed line.
func insertWords(words ...string) []insertWord {
	line := make([]insertWord, 0, len(words))
	for _, word := range words {
		line = append(line, insertWord{text: word})
	}
	return line
}

// insertInside says where path, a path from the root, stands.
func insertInside(path []string) string {
	if len(path) == 0 {
		return "at the top of the configuration"
	}
	var tb textbuf.Buffer
	return tb.Str("inside ").Join(path, " ").String()
}

// knownInsertWords answers how many words at the front of path the schema
// knows, and the node the last of them reaches: nil when it knows none.
func (m *Model) knownInsertWords(path []string) (int, config.Node) {
	for n := len(path); n > 0; n-- {
		if node := m.editor.schema.LookupTokenPath(path[:n]); node != nil {
			return n, node
		}
	}
	return 0, nil
}

// insertScope answers the node that holds the names a word behind path can
// take, and false when nothing stands under path.
func (m *Model) insertScope(path []string) (config.ChildProvider, bool) {
	return insertScopeIn(m.editor.schema, path)
}

// insertScopeIn is insertScope over schema: completion holds no editor.
func insertScopeIn(schema *config.Schema, path []string) (config.ChildProvider, bool) {
	if len(path) == 0 {
		return schema, schema != nil
	}
	scope, holds := schema.LookupTokenPath(path).(config.ChildProvider)
	return scope, holds
}

// insertTargets answers the children of scope an insert path can go through or
// end at: a plain leaf is neither.
func insertTargets(scope config.ChildProvider) []string {
	var names []string
	for _, name := range scope.Children() {
		node := scope.Get(name)
		switch node.(type) {
		case *config.ContainerNode, *config.FlexNode, *config.ListNode:
			names = append(names, name)
		default:
			if isLeafListNode(node) {
				names = append(names, name)
			}
		}
	}
	return names
}

// insertPathRefusal answers an `insert` whose path names neither a leaf-list
// nor a list entry: the word at fault, or what the path stops short of. walkErr
// is what the walk of fullPath, every word after the verb behind the context,
// answered for an entry address it refused; nil when no address is at fault.
func (m *Model) insertPathRefusal(args, fullPath []string, walkErr error) error {
	if walkErr != nil {
		return m.insertWalkRefusal(walkErr, args, fullPath)
	}
	for i := range fullPath {
		if _, inline := m.editor.schema.LookupTokenPath(fullPath[:i+1]).(*config.InlineListNode); inline {
			return m.unaddressedListRefusal(fullPath[:i+1], fullPath[i]+" is written inline")
		}
	}

	known, node := m.knownInsertWords(fullPath)
	if isLeafListNode(node) {
		return m.insertMemberRefusal(fullPath, known)
	}
	if _, holds := m.insertScope(fullPath[:known]); !holds {
		name := "the path"
		if known > 0 {
			name = fullPath[known-1]
		}
		return opererr.New(
			"insert failed: "+name+" is not a leaf-list and names no list entry.",
			insertEntryRule,
			cmdInsert+" "+insertAnyEntryForm)
	}
	if known < len(fullPath) {
		if refusal := m.insertResolvedRefusal(fullPath, known); refusal != nil {
			return refusal
		}
		return m.insertUnknownWordRefusal(fullPath, known, "")
	}

	fix := m.insertLineFix(m.completeInsertLine(insertWords(fullPath...)))
	if list, isList := node.(*config.ListNode); isList && list.KeyName != "" {
		place := m.insertPlace(config.ListEntryTarget{ParentPath: fullPath[:known-1], ListName: fullPath[known-1], Node: list})
		return opererr.New("insert does not name an entry of "+fullPath[known-1]+".", place.addressRule(), fix)
	}
	return opererr.New(
		"insert names no list entry and no leaf-list "+insertInside(fullPath)+".",
		insertEntryRule,
		fix)
}

// insertMemberRefusal answers a line that reaches a leaf-list with its first
// known words and then holds no value, or a word behind the value that is no
// position.
func (m *Model) insertMemberRefusal(fullPath []string, known int) error {
	name, rest := fullPath[known-1], fullPath[known:]
	line := insertWords(fullPath[:known]...)
	// Of `first` or `before <ref>` alone, no word is the value.
	hasValue := len(rest) >= 2
	if hasValue && len(rest) == 2 {
		hasValue = !isInsertSide(rest[0])
	}
	if !hasValue {
		line = append(line, insertWord{text: valuePlaceholder, holder: true})
		if len(rest) == 0 {
			line = append(line, insertWord{text: insertMemberSide, holder: true})
		}
		return opererr.New(
			"insert does not name the value to place in "+name+".",
			insertEntryRule,
			m.insertLineFix(append(line, insertWords(rest...)...)))
	}
	return opererr.New(
		quotedWord(rest[1])+" stands where the position belongs, behind the value of "+name+".",
		"A leaf-list member is placed first, last, before or after another member.",
		m.insertLineFix(append(line, insertWord{text: rest[0]}, insertWord{text: insertMemberSide, holder: true})))
}

// insertResolvedRefusal answers the word at fullPath[at], which names nothing
// there, when the words behind it show what the line means: a path read from a
// level above the operator's position, or an entry whose list name is missing
// or misspelled. It answers nil when they do not.
func (m *Model) insertResolvedRefusal(fullPath []string, at int) error {
	if at == len(m.contextPath) {
		if line := m.enclosingInsertLine(fullPath[at:]); line != nil {
			return opererr.New(
				insertNamesNothing(fullPath, at),
				"insert reads its path from where you are in the configuration. The line below writes the whole path.",
				FrameFix(FixCommand{Verb: cmdInsert, Args: line}, m.operatorPosition()))
		}
	}
	list, missing := m.insertListHolding(fullPath, at)
	if list == "" {
		return nil
	}
	front, listWord := insertWords(fullPath[:at]...), insertWords(list)
	if missing {
		line := slices.Concat(front, listWord, insertWords(fullPath[at:]...))
		return opererr.New(
			quotedWord(fullPath[at])+" stands where the name of a list belongs, "+insertInside(fullPath[:at])+".",
			"It is the key of an entry of "+list+", and an entry is named by its list, then its key.",
			m.insertLineFix(m.completeInsertLine(line)))
	}
	line := slices.Concat(front, listWord, insertWords(fullPath[at+1:]...))
	return opererr.New(
		insertNamesNothing(fullPath, at),
		"The words behind it name an entry of "+list+".",
		m.insertLineFix(m.completeInsertLine(line)))
}

// insertUnknownWordRefusal answers the word at fullPath[at], which names nothing
// there. The fix is the line typed with the word corrected, or with a
// placeholder for it. fallback, when it is not empty, is the fix that replaces
// the placeholder form.
func (m *Model) insertUnknownWordRefusal(fullPath []string, at int, fallback string) error {
	problem := insertNamesNothing(fullPath, at)
	var targets []string
	if scope, holds := m.insertScope(fullPath[:at]); holds {
		targets = insertTargets(scope)
	}
	front, behind := insertWords(fullPath[:at]...), insertWords(fullPath[at+1:]...)
	if corrected := suggest.Correction(fullPath[at], targets); corrected != "" {
		line := slices.Concat(front, insertWords(corrected), behind)
		return opererr.New(problem, insertPathRule, m.insertLineFix(m.completeInsertLine(line)))
	}

	why := insertPathRule
	if len(targets) > 0 {
		var tb textbuf.Buffer
		why = tb.Str(insertPathRule).Str(" Here it is one of: ").Join(targets, ", ").Byte('.').String()
	}
	if fallback != "" {
		return opererr.New(problem, why, fallback)
	}
	if len(behind) == 0 {
		return opererr.New(problem, why, m.insertLineFix(m.completeInsertLine(front)))
	}
	line := slices.Concat(front, []insertWord{{text: "<name>", holder: true}}, behind)
	return opererr.New(problem, why, m.insertLineFix(line))
}

// insertNamesNothing is the problem line of a word the schema does not know.
func insertNamesNothing(fullPath []string, at int) string {
	return quotedWord(fullPath[at]) + " names nothing " + insertInside(fullPath[:at]) + "."
}

// enclosingInsertLine answers args behind the closest level above the context
// where they are a whole insert, as a path from the root; nil when there is no
// such level.
func (m *Model) enclosingInsertLine(args []string) []string {
	for n := range slices.Backward(m.contextPath) {
		if line := slices.Concat(m.contextPath[:n], args); m.insertLineResolves(line) {
			return line
		}
	}
	return nil
}

// insertLineResolves reports whether words, a line from the root, place an
// entry the configuration holds or a member of a leaf-list.
func (m *Model) insertLineResolves(words []string) bool {
	target, isEntry, err := config.WalkListEntryPath(m.editor.schema, words)
	switch {
	case isEntry:
		rest := words[target.End:]
		return target.Keyless == "" && len(rest) >= 2 && isInsertSide(rest[0]) && m.insertPlace(target).holds(target.Address.Key)
	case err == nil:
		pathAndValue, _, _ := splitMemberInsert(words)
		_, _, isLeafList := m.resolveLeafListValue(pathAndValue)
		return isLeafList
	}
	return false // an address on the way is refused
}

// insertListHolding answers the one list under fullPath[:at] that holds the
// entry the line names. missing is true when that entry is named from
// fullPath[at] on, so the name of its list is left out; false when it is named
// behind that word, which then stands for the list. The name is empty when no
// list, or more than one, holds such an entry.
func (m *Model) insertListHolding(fullPath []string, at int) (name string, missing bool) {
	scope, holds := m.insertScope(fullPath[:at])
	if !holds {
		return "", false
	}
	targets := insertTargets(scope)
	behind := fullPath[at+1:]
	var here, next []string
	for _, listName := range targets {
		list, isList := scope.Get(listName).(*config.ListNode)
		if !isList {
			continue
		}
		if list.KeyName == "" {
			continue // no word names its entries
		}
		place := m.insertPlace(config.ListEntryTarget{ParentPath: fullPath[:at], ListName: listName, Node: list})
		if _, held := place.held(fullPath[at:]); held {
			here = append(here, listName)
		}
		if address, held := place.held(behind); held {
			if rest := behind[address.Tokens:]; len(rest) == 0 || isInsertSide(rest[0]) {
				next = append(next, listName)
			}
		}
	}
	if len(here) == 1 {
		return here[0], true
	}
	if len(here) == 0 && len(next) == 1 && suggest.Correction(fullPath[at], targets) == "" {
		return next[0], false
	}
	return "", false
}

// completeInsertLine adds to line, a path from the root, the words an insert
// still needs behind it, each one a placeholder. A line that holds them, or one
// it cannot read, is answered as it is.
func (m *Model) completeInsertLine(line []insertWord) []insertWord {
	words := make([]string, 0, len(line))
	for _, word := range line {
		words = append(words, word.text)
	}
	target, isEntry, err := config.WalkListEntryPath(m.editor.schema, words)
	if err != nil {
		return line
	}
	before := insertWords(config.InsertBefore)
	if isEntry {
		if target.Keyless != "" {
			return line
		}
		if target.End < len(words) {
			return line
		}
		return slices.Concat(line, before, m.insertPlace(target).addressForm(""))
	}

	known, node := m.knownInsertWords(words)
	missing := len(words) - known
	if isLeafListNode(node) {
		side := insertWord{text: insertMemberSide, holder: true}
		switch missing {
		case 0:
			return append(line, insertWord{text: valuePlaceholder, holder: true}, side)
		case 1:
			return append(line, side)
		}
		return line
	}
	if missing > 0 {
		return line
	}
	if list, isList := node.(*config.ListNode); isList && list.KeyName != "" {
		form := insertEntryPlace{target: config.ListEntryTarget{Node: list}}.addressForm("")
		return slices.Concat(line, form, before, form)
	}
	return append(line, insertWord{text: insertAnyEntryForm, holder: true})
}

// insertLineFix writes line, a path from the root and what follows it, as the
// fix of a refusal: relative when it goes on from the context, from the root
// otherwise.
func (m *Model) insertLineFix(line []insertWord) string {
	relative := len(line) > len(m.contextPath)
	for i, word := range m.contextPath {
		if !relative {
			break
		}
		relative = line[i] == insertWord{text: word}
	}
	fix := FixCommand{Verb: cmdInsert}
	if relative {
		fix.At = m.contextPath
		line = line[len(m.contextPath):]
	}
	return FrameFix(fix.withInsertWords(line), m.operatorPosition())
}
