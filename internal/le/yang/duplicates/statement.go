// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
// Overview: duplicates.go -- the check that compares what this file renders
// Related: canonical.go -- the same form for a reader that holds text, not files
//
// statement.go reads the shipped modules and renders a parsed statement in one
// canonical form, so two spellings of one declaration compare as equal text.
// The parser has already removed quoting and string concatenation.

package yangduplicates

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	goyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

const (
	keywordContainer   = "container"
	keywordEnumeration = "enumeration"
	keywordGrouping    = "grouping"
	keywordLeaf        = "leaf"
	keywordLeafList    = "leaf-list"
	keywordList        = "list"
	keywordType        = "type"
	keywordTypedef     = "typedef"
	keywordUses        = "uses"
)

// checkCommand is the line that runs this check again.
const checkCommand = "./le " + area + " check"

// module is one parsed module and the names its import prefixes stand for.
type module struct {
	name      string
	prefixes  map[string]string
	statement *goyang.Statement
}

// readModules parses every shipped module, in path order. yangglue owns the
// list of shipped packages: it leaves out the test plugins, every testdata
// directory and the ExaBGP migration schema.
func readModules(root string) ([]module, error) {
	directories, err := yangglue.DaemonSchemaPackages(root)
	if err != nil {
		return nil, opererr.Wrap(err, "Cannot list the shipped YANG packages",
			"The check compares every shipped module, so it needs a readable checkout.", checkCommand)
	}
	var modules []module
	for _, directory := range directories {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(directory)))
		if err != nil {
			return nil, unreadable(err, directory)
		}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".yang") {
				continue
			}
			relative := path.Join(directory, entry.Name())
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative))) //nolint:gosec // a tool reads the checkout it was pointed at
			if err != nil {
				return nil, unreadable(err, relative)
			}
			parsed, err := parseModules(string(data), relative)
			if err != nil {
				return nil, unreadable(err, relative)
			}
			modules = append(modules, parsed...)
		}
	}
	if len(modules) == 0 {
		return nil, opererr.New("No shipped YANG module was found under "+root,
			"A check that read nothing has proved nothing. Run it from a Ze checkout.", checkCommand)
	}
	return modules, nil
}

// parseModules parses the text of one YANG source. relative names it in the
// locations of its statements and in a parse error.
func parseModules(text, relative string) ([]module, error) {
	statements, err := goyang.Parse(text, relative)
	if err != nil {
		return nil, err
	}
	modules := make([]module, 0, len(statements))
	for _, statement := range statements {
		modules = append(modules, newModule(statement))
	}
	return modules, nil
}

func unreadable(cause error, relative string) error {
	return opererr.Wrap(cause, "Cannot read the YANG source "+relative,
		"The check compares parsed statements, so every shipped module must parse. Correct that file, then run the check again.",
		checkCommand)
}

// newModule records the prefixes a module declares. A submodule's names belong
// to the module it is part of (RFC 7950 Section 7.2.2).
func newModule(statement *goyang.Statement) module {
	m := module{name: statement.Argument, prefixes: make(map[string]string), statement: statement}
	for _, child := range statement.SubStatements() {
		switch child.Keyword {
		case "belongs-to":
			m.name = child.Argument
			m.recordPrefix(child, child.Argument)
		case "import":
			m.recordPrefix(child, child.Argument)
		}
	}
	m.recordPrefix(statement, m.name)
	return m
}

// recordPrefix maps the prefix substatement of holder, if it has one, to name.
func (m module) recordPrefix(holder *goyang.Statement, name string) {
	for _, child := range holder.SubStatements() {
		if child.Keyword == "prefix" {
			m.prefixes[child.Argument] = name
		}
	}
}

// qualify answers a name with its prefix replaced by the module it stands for,
// and a name without a prefix under this module. A prefix the module does not
// declare is kept as written: the schema build refuses that module.
func (m module) qualify(name string) string {
	prefix, local, prefixed := strings.Cut(name, ":")
	if !prefixed {
		return m.name + ":" + name
	}
	if target, declared := m.prefixes[prefix]; declared {
		return target + ":" + local
	}
	return name
}

// keyword answers a statement's keyword, with an extension named by its module.
func (m module) keyword(statement *goyang.Statement) string {
	if strings.Contains(statement.Keyword, ":") {
		return m.qualify(statement.Keyword)
	}
	return statement.Keyword
}

// isText reports whether a qualified keyword carries prose for a reader, whose
// line breaks and indentation mean nothing.
func isText(keyword string) bool {
	switch keyword {
	case "description", "reference", "contact", "organization", "error-message", "ze-extensions:help":
		return true
	}
	return false
}

// argument answers a statement's argument with the spellings that mean the
// same made equal. An argument whose spaces are data (a pattern, a default) is
// answered as written.
func (m module) argument(statement *goyang.Statement) string {
	collapsed := strings.Join(strings.Fields(statement.Argument), " ")
	if isText(m.keyword(statement)) {
		return collapsed
	}
	switch statement.Keyword {
	case keywordType:
		if isBuiltinType(collapsed) {
			return collapsed
		}
		return m.qualify(collapsed)
	case keywordUses, "base":
		return m.qualify(collapsed)
	case "range", "length":
		return strings.ReplaceAll(collapsed, " ", "")
	case "augment", "refine", "path", "must", "when", "if-feature", "key", "unique":
		return m.qualifyExpression(collapsed)
	}
	return statement.Argument
}

// isBuiltinType reports whether name is a type RFC 7950 defines, which no
// module owns.
func isBuiltinType(name string) bool {
	_, builtin := goyang.BaseTypedefs[name]
	return builtin
}

// qualifyExpression replaces each prefix in an XPath expression, a schema path
// or a feature expression with the module it stands for. A quoted literal is
// data and is copied as written, and so is an axis (child::name).
func (m module) qualifyExpression(expression string) string {
	var tb textbuf.Buffer
	quote := byte(0)
	for index := 0; index < len(expression); {
		current := expression[index]
		if quote != 0 {
			if current == quote {
				quote = 0
			}
			tb.Byte(current)
			index++
			continue
		}
		if !isIdentifierByte(current) {
			if strings.IndexByte(`'"`, current) >= 0 {
				quote = current
			}
			tb.Byte(current)
			index++
			continue
		}
		end := index
		for end < len(expression) && isIdentifierByte(expression[end]) {
			end++
		}
		word, rest := expression[index:end], expression[end:]
		if strings.HasPrefix(rest, ":") && !strings.HasPrefix(rest, "::") {
			if target, declared := m.prefixes[word]; declared {
				word = target
			}
		}
		tb.Str(word)
		index = end
	}
	return tb.String()
}

func isIdentifierByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '_', c == '-', c == '.':
		return true
	}
	return false
}

// carriesOrder reports whether the position of a substatement among its
// siblings is part of the declaration: data nodes, and the members of an
// enumeration, a bits type or a union.
func carriesOrder(keyword string) bool {
	switch keyword {
	case keywordContainer, keywordLeaf, keywordLeafList, keywordList, keywordUses, keywordType,
		"anydata", "anyxml", "choice", "case", "enum", "bit", "action", "notification":
		return true
	}
	return false
}

// omission says which substatements a rendering leaves out, by their qualified
// keyword. A nil omission leaves out none.
type omission func(keyword string) bool

// render answers the canonical text of a statement and everything in it, less
// what omit leaves out at any depth. The recursion follows a source file of the
// checkout, never input from a peer.
func (m module) render(statement *goyang.Statement, omit omission) string {
	return m.head(statement) + m.body(statement, omit, omit)
}

func (m module) head(statement *goyang.Statement) string {
	var tb textbuf.Buffer
	tb.Str(m.keyword(statement))
	if statement.HasArgument {
		tb.Byte(' ').Quoted(m.argument(statement))
	}
	return tb.String()
}

// part is one substatement and its canonical text.
type part struct {
	statement *goyang.Statement
	order     string
	text      string
}

// parts answers the substatements that omit does not leave out, each rendered
// less what below leaves out. sorted holds those whose order means nothing, by
// their text. ordered holds the others in source order. Repeated extensions of
// one keyword keep their source order within sorted, because only the extension
// can say whether it matters.
func (m module) parts(statement *goyang.Statement, omit, below omission) (sorted, ordered []part) {
	for _, child := range statement.SubStatements() {
		keyword := m.keyword(child)
		if omit != nil && omit(keyword) {
			continue
		}
		text := m.render(child, below)
		switch {
		case carriesOrder(keyword):
			ordered = append(ordered, part{statement: child, text: text})
		case strings.Contains(keyword, ":"):
			sorted = append(sorted, part{statement: child, order: keyword, text: text})
		default:
			sorted = append(sorted, part{statement: child, order: text, text: text})
		}
	}
	slices.SortStableFunc(sorted, func(a, b part) int { return strings.Compare(a.order, b.order) })
	return sorted, ordered
}

// body renders the parts of a statement: the sorted ones, then the others.
func (m module) body(statement *goyang.Statement, omit, below omission) string {
	sorted, ordered := m.parts(statement, omit, below)
	var tb textbuf.Buffer
	tb.Byte('{')
	for _, one := range sorted {
		tb.Str(one.text).Byte(';')
	}
	for index, one := range ordered {
		if index > 0 {
			tb.Byte(';')
		}
		tb.Str(one.text)
	}
	return tb.Byte('}').String()
}

// substance answers the substatements that are not prose.
func (m module) substance(statement *goyang.Statement) []*goyang.Statement {
	var kept []*goyang.Statement
	for _, child := range statement.SubStatements() {
		if !isText(m.keyword(child)) {
			kept = append(kept, child)
		}
	}
	return kept
}
