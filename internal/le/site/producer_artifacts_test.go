// Design: website/AI.md -- every published route is written by one named producer
// Related: producer.go -- namedArtifacts, the list this test holds the writers against
package site

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// dynamicArtifactNames are the names written through writeNamedArtifact that
// are built at run time, so no constant states them and this test cannot read
// them from the source. Each entry is "<file> <function> <argument>", the
// argument as go/types prints it, and says why the name is not a constant.
// Every entry must still match a call, so a removed writer removes its entry.
var dynamicArtifactNames = map[string]string{
	// The loop writes the feed under changesFeedDest and changesLegacyFeedDest,
	// both constants namedArtifacts lists.
	"changes.go renderChanges dest": "the loop variable over the two feed names",
	// A drawn page's style and its pictures. The page links the first and shows
	// the others, and the link check of ./le site check follows both.
	`drawn.go writeBeside path.Join(directory, "page.css")`: "the stylesheet beside a drawn page",
	"drawn.go writeBeside path.Join(directory, name)":       "a file a drawn page shows, named by the page",
	// The looking-glass replay's frame and transcript sit in a directory
	// joined from lgReplayPage at run time. namedArtifacts does not list them.
	`lgreplay.go renderLGReplay directory + "/" + lgReplayFrame`:      "the replay frame, beside the page that carries it",
	`lgreplay.go renderLGReplay directory + "/" + lgReplayTranscript`: "the replay transcript, beside the page that carries it",
	// One data file per RFC stem and per release profile: the set is the
	// recorded RFC data's, so no fixed list can name it. The index beside them,
	// rfcDataIndexFile, is a constant namedArtifacts lists.
	"rfcdata.go writeRFCData rfcStemDataFile(data.stems[index].Stem)":       "one file per RFC stem",
	"rfcdata.go writeRFCData rfcProfileDataFile(data.profiles[index].Name)": "one file per release profile",
	// The RFC map's two page assets, copied from fixed sources through a
	// table. namedArtifacts does not list them.
	"rfcmap.go renderRFCMap asset.target": "the RFC map's stylesheet and script",
}

// artifactSource is the package's production source, parsed once.
type artifactSource struct {
	files     map[string]*ast.File
	constants map[string]ast.Expr
}

// parseArtifactSource parses every non-test Go file of this package and
// gathers its package-level constants with a value.
func parseArtifactSource(t *testing.T) (*token.FileSet, artifactSource) {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fileSet := token.NewFileSet()
	source := artifactSource{files: map[string]*ast.File{}, constants: map[string]ast.Expr{}}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fileSet, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		source.files[name] = file
		for _, declaration := range file.Decls {
			general, isGeneral := declaration.(*ast.GenDecl)
			if !isGeneral || general.Tok != token.CONST {
				continue
			}
			for _, spec := range general.Specs {
				value, isValue := spec.(*ast.ValueSpec)
				if !isValue {
					t.Fatalf("%s: a const declaration holds a %T", name, spec)
				}
				for index, constant := range value.Names {
					if index < len(value.Values) {
						source.constants[constant.Name] = value.Values[index]
					}
				}
			}
		}
	}
	if len(source.files) == 0 {
		t.Fatal("the package directory holds no production Go file to read")
	}
	return fileSet, source
}

// constantString answers the value of a string constant expression: a
// literal, a package-level constant, or a sum of them. depth bounds the walk
// through constants defined from constants.
func (s artifactSource) constantString(expression ast.Expr, depth int) (string, bool) {
	if depth > 16 {
		return "", false
	}
	switch node := expression.(type) {
	case *ast.BasicLit:
		if node.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(node.Value)
		return value, err == nil
	case *ast.Ident:
		defined, isConstant := s.constants[node.Name]
		if !isConstant {
			return "", false
		}
		return s.constantString(defined, depth+1)
	case *ast.ParenExpr:
		return s.constantString(node.X, depth+1)
	case *ast.BinaryExpr:
		if node.Op != token.ADD {
			return "", false
		}
		left, leftKnown := s.constantString(node.X, depth+1)
		if !leftKnown {
			return "", false
		}
		right, rightKnown := s.constantString(node.Y, depth+1)
		return left + right, rightKnown
	}
	return "", false
}

// parameterIndex answers the position of the parameter named name among the
// parameters of function.
func parameterIndex(function *ast.FuncDecl, name string) (int, bool) {
	position := 0
	for _, field := range function.Type.Params.List {
		for _, parameter := range field.Names {
			if parameter.Name == name {
				return position, true
			}
			position++
		}
		if len(field.Names) == 0 {
			position++
		}
	}
	return 0, false
}

// artifactWrite is one call that hands a published file's name to a sink.
type artifactWrite struct {
	file     string
	function *ast.FuncDecl
	call     *ast.CallExpr
	name     ast.Expr
}

// artifactWrites answers every call to a sink, a function that takes a
// published file's name at the given argument position.
func (s artifactSource) artifactWrites(sinks map[string]int) []artifactWrite {
	var writes []artifactWrite
	for file, parsed := range s.files {
		for _, declaration := range parsed.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Body == nil {
				continue
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				call, isCall := node.(*ast.CallExpr)
				if !isCall {
					return true
				}
				callee, isIdent := call.Fun.(*ast.Ident)
				if !isIdent {
					return true
				}
				at, isSink := sinks[callee.Name]
				if !isSink || at >= len(call.Args) {
					return true
				}
				writes = append(writes, artifactWrite{file: file, function: function, call: call, name: call.Args[at]})
				return true
			})
		}
	}
	return writes
}

// VALIDATES: every published file whose name the source states as a constant
// or a literal, passed to writeNamedArtifact directly or through a function
// that forwards one of its parameters to it, is listed in namedArtifacts, so
// ./le site check refuses an artifact that stops carrying it. A name built at
// run time must be one dynamicArtifactNames states, and every entry there
// must still match a call.
// PREVENTS: a new data file (data/release-history.json, data/rfc-map.json)
// being published with nothing to notice when a build stops writing it.
func TestEveryNamedArtifactWrittenIsListed(t *testing.T) {
	fileSet, source := parseArtifactSource(t)
	// A function that passes one of its own parameters on as the name is a
	// sink too, and its callers are checked in turn, until no sink is added.
	sinks := map[string]int{"writeNamedArtifact": 1}
	for grown := true; grown; {
		grown = false
		for _, write := range source.artifactWrites(sinks) {
			forwarded, isIdent := write.name.(*ast.Ident)
			if !isIdent {
				continue
			}
			at, isParameter := parameterIndex(write.function, forwarded.Name)
			if !isParameter {
				continue
			}
			if write.function.Recv != nil {
				t.Errorf("%s: the method %s forwards a published file's name; this test follows functions only, so teach it methods", fileSet.Position(write.call.Pos()), write.function.Name.Name)
				continue
			}
			if _, known := sinks[write.function.Name.Name]; !known {
				sinks[write.function.Name.Name] = at
				grown = true
			}
		}
	}
	used := map[string]bool{}
	checked := 0
	for _, write := range source.artifactWrites(sinks) {
		if name, isConstant := source.constantString(write.name, 0); isConstant {
			checked++
			if !slices.Contains(namedArtifacts, name) {
				t.Errorf("%s: %s writes %q, which namedArtifacts does not list, so ./le site check would not notice it missing", fileSet.Position(write.call.Pos()), write.function.Name.Name, name)
			}
			continue
		}
		if forwarded, isIdent := write.name.(*ast.Ident); isIdent {
			if _, isParameter := parameterIndex(write.function, forwarded.Name); isParameter {
				continue // a forwarding sink: its callers were checked as its own writes
			}
		}
		key := write.file + " " + write.function.Name.Name + " " + types.ExprString(write.name)
		if _, stated := dynamicArtifactNames[key]; !stated {
			t.Errorf("%s: %s writes a name built at run time (%s); list the file in namedArtifacts through a constant, or state %q in dynamicArtifactNames with the reason no constant names it", fileSet.Position(write.call.Pos()), write.function.Name.Name, types.ExprString(write.name), key)
			continue
		}
		used[key] = true
	}
	if checked == 0 {
		t.Fatal("no constant name reaches writeNamedArtifact, so the walk over the source found nothing to check")
	}
	for key := range dynamicArtifactNames {
		if !used[key] {
			t.Errorf("dynamicArtifactNames states %q, which no call writes any more; remove it", key)
		}
	}
}
