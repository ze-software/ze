// Design: docs/architecture/api/process-protocol.md -- the schema a reader of the IPC modules sees.
// Related: identity_test.go -- identitySchemaChild, which walks the module this file resolves.
package yang

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"
)

// zeTypesPath is ze-types.yang seen from this package. A test here cannot
// import the component package that holds it: internal/core imports no component.
const zeTypesPath = "../../../component/config/yang/coreyang/ze-types.yang"

// schemaSource is one parsed module and the modules its prefixes name.
type schemaSource struct {
	module  *goyang.Statement
	imports map[string]*schemaSource
}

// resolvedSchema answers the module source with every uses replaced by the
// nodes of its grouping and every named type replaced by its base type with the
// restrictions that apply. An assertion about a node's shape reads this tree,
// so it holds whether the module declares the node in place or shares it. A
// statement this file does not apply fails the test: a substatement of uses,
// and an enum or bit list that narrows a typedef.
func resolvedSchema(t *testing.T, source, name string) *goyang.Statement {
	t.Helper()
	typesText, err := os.ReadFile(zeTypesPath)
	if err != nil {
		t.Fatal(err)
	}
	types := &schemaSource{module: parseSchemaModule(t, string(typesText), "ze-types")}
	engine := &schemaSource{
		module:  parseSchemaModule(t, ZePluginEngine.SourceText(), "ze-plugin-engine"),
		imports: map[string]*schemaSource{"zt": types},
	}
	root := &schemaSource{
		module:  parseSchemaModule(t, source, name),
		imports: map[string]*schemaSource{"zt": types, "engine": engine},
	}
	var text strings.Builder
	root.write(t, &text, root.module)
	return parseSchemaModule(t, text.String(), name)
}

func parseSchemaModule(t *testing.T, source, name string) *goyang.Statement {
	t.Helper()
	statements, err := goyang.Parse(source, name+".yang")
	if err != nil {
		t.Fatal(err)
	}
	return identitySchemaChild(t, statements, "module", name)
}

// find answers the grouping or typedef named by reference and the module that
// holds it. It answers nil for a name with no prefix the module does not
// declare, which for a type is a YANG built-in type.
func (s *schemaSource) find(t testing.TB, keyword, reference string) (*schemaSource, *goyang.Statement) {
	t.Helper()
	owner, name := s, reference
	if prefix, local, prefixed := strings.Cut(reference, ":"); prefixed {
		owner, name = s.imports[prefix], local
		if owner == nil {
			t.Fatalf("%s %q names a module this test does not load", keyword, reference)
		}
	}
	for _, statement := range owner.module.SubStatements() {
		if statement.Keyword == keyword && statement.Argument == name {
			return owner, statement
		}
	}
	if owner != s {
		t.Fatalf("schema has no %s %q", keyword, reference)
	}
	return nil, nil
}

func (s *schemaSource) write(t testing.TB, text *strings.Builder, statement *goyang.Statement) {
	t.Helper()
	switch statement.Keyword {
	case "uses":
		if refusal := unresolvedUses(statement); refusal != "" {
			t.Fatal(refusal)
		}
		owner, grouping := s.find(t, "grouping", statement.Argument)
		if grouping == nil {
			t.Fatalf("schema has no grouping %q", statement.Argument)
		}
		for _, child := range grouping.SubStatements() {
			if child.Keyword != "description" {
				owner.write(t, text, child)
			}
		}
		return
	case "type":
		s.writeType(t, text, statement, nil)
		return
	}
	writeSchemaHead(text, statement.Keyword, statement.Argument, statement.HasArgument)
	for _, child := range statement.SubStatements() {
		s.write(t, text, child)
	}
	text.WriteString("}\n")
}

// writeType writes the base type of a type statement. A length or range closer
// to the leaf replaces the one of the type it narrows; patterns add up.
func (s *schemaSource) writeType(t testing.TB, text *strings.Builder, statement *goyang.Statement, narrowed []*goyang.Statement) {
	t.Helper()
	restrictions := slices.Clone(narrowed)
	for _, child := range statement.SubStatements() {
		bound := child.Keyword == "length" || child.Keyword == "range"
		replaced := bound && slices.ContainsFunc(narrowed, func(closer *goyang.Statement) bool {
			return closer.Keyword == child.Keyword
		})
		if !replaced {
			restrictions = append(restrictions, child)
		}
	}
	owner, definition := s.find(t, "typedef", statement.Argument)
	if definition != nil {
		if refusal := unresolvedNarrowing(statement); refusal != "" {
			t.Fatal(refusal)
		}
		for _, child := range definition.SubStatements() {
			if child.Keyword == "type" {
				owner.writeType(t, text, child, restrictions)
				return
			}
		}
		t.Fatalf("typedef %q states no type", statement.Argument)
	}
	writeSchemaHead(text, "type", statement.Argument, true)
	for _, child := range restrictions {
		s.write(t, text, child)
	}
	text.WriteString("}\n")
}

// unresolvedUses answers why a uses statement cannot be resolved here, or "".
// A refine or an augment under it changes the nodes write copies as declared.
func unresolvedUses(statement *goyang.Statement) string {
	children := statement.SubStatements()
	if len(children) == 0 {
		return ""
	}
	return "uses " + statement.Argument + " holds a " + children[0].Keyword +
		" statement, which resolvedSchema does not apply; teach write to apply it"
}

// unresolvedNarrowing answers why a type statement that names a typedef cannot
// be resolved here, or "". Its enum or bit list replaces the one of the
// typedef, and writeType would write both.
func unresolvedNarrowing(statement *goyang.Statement) string {
	for _, child := range statement.SubStatements() {
		switch child.Keyword {
		case "enum", "bit":
			return "type " + statement.Argument + " narrows a typedef with " + child.Keyword + " " + child.Argument +
				", which resolvedSchema does not apply; teach writeType to apply it"
		}
	}
	return ""
}

// VALIDATES: resolvedSchema refuses the uses and type statements it would
// otherwise write as if they changed nothing, and accepts the ones it applies.
// PREVENTS: a shape assertion passing over a node whose refine was ignored.
func TestResolvedSchemaRefusesWhatItDoesNotApply(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statement string
		judge     func(*goyang.Statement) string
		refused   string
	}{
		{"plain uses", `uses g;`, unresolvedUses, ""},
		{"uses with refine", `uses g { refine port { default 53; } }`, unresolvedUses, "refine"},
		{"uses with augment", `uses g { augment "a" { leaf b { type string; } } }`, unresolvedUses, "augment"},
		{"plain type", `type mode;`, unresolvedNarrowing, ""},
		{"type with a range", `type percent { range "1..50"; }`, unresolvedNarrowing, ""},
		{"type with an enum", `type mode { enum fast; }`, unresolvedNarrowing, "enum fast"},
		{"type with a bit", `type flags { bit urgent; }`, unresolvedNarrowing, "bit urgent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			statements, err := goyang.Parse(tc.statement, tc.name)
			if err != nil {
				t.Fatal(err)
			}
			if len(statements) != 1 {
				t.Fatalf("parsed %d statements, want 1", len(statements))
			}
			refusal := tc.judge(statements[0])
			if tc.refused == "" {
				if refusal != "" {
					t.Errorf("a statement resolvedSchema applies was refused: %s", refusal)
				}
				return
			}
			if !strings.Contains(refusal, tc.refused) {
				t.Errorf("the refusal is %q, want one that names %q", refusal, tc.refused)
			}
		})
	}
}

// refusalRecorder is a test handle whose Fatal keeps the message and panics
// with the recorder, so a test can read what the helper refuses. Every other
// failure reaches the real test.
type refusalRecorder struct {
	testing.TB
	refusal string
}

func (r *refusalRecorder) Fatal(args ...any) {
	r.refusal = fmt.Sprint(args...)
	panic(r)
}

// refusalOf answers what write refuses in the module, or "" when it writes it.
func refusalOf(t *testing.T, source *schemaSource) (refusal string) {
	t.Helper()
	recorder := &refusalRecorder{TB: t}
	defer func() {
		cause := recover()
		if cause != nil && cause != any(recorder) {
			panic(cause)
		}
		refusal = recorder.refusal
	}()
	var text strings.Builder
	source.write(recorder, &text, source.module)
	return ""
}

// VALIDATES: write and writeType stop on the statements the two judging
// functions refuse, and write a module that holds none.
// PREVENTS: the refusal existing while the helper no longer asks for it.
func TestWriteStopsOnAStatementItDoesNotApply(t *testing.T) {
	for _, tc := range []struct {
		name    string
		node    string
		refused string
	}{
		{"plain uses and type", `uses g; leaf m { type mode; }`, ""},
		{"uses with refine", `uses g { refine port { default 53; } }`, "uses g holds a refine"},
		{"type with an enum", `leaf m { type mode { enum fast; } }`, "type mode narrows a typedef with enum fast"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := &schemaSource{module: parseSchemaModule(t, `module m {
				typedef mode { type enumeration { enum fast; enum slow; } }
				grouping g { leaf port { type uint16; } }
				container c { `+tc.node+` }
			}`, "m")}
			refusal := refusalOf(t, source)
			if tc.refused == "" {
				if refusal != "" {
					t.Errorf("a module the helper applies was refused: %s", refusal)
				}
				return
			}
			if !strings.Contains(refusal, tc.refused) {
				t.Errorf("the refusal is %q, want one that says %q", refusal, tc.refused)
			}
		})
	}
}

// writeSchemaHead writes a statement up to its opening brace. The argument is
// single-quoted, where YANG reads no escape, unless it holds a single quote.
func writeSchemaHead(text *strings.Builder, keyword, argument string, hasArgument bool) {
	text.WriteString(keyword)
	if hasArgument {
		quote := "'"
		if strings.Contains(argument, "'") {
			quote = `"`
			argument = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`).Replace(argument)
		}
		text.WriteString(" " + quote + argument + quote)
	}
	text.WriteString(" {\n")
}
