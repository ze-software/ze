// Design: docs/architecture/api/commands.md -- every caller that resolves a line says who reports its refusal
// Related: refusal_observer.go -- ReportRefusedLine, which a caller that refuses a line calls

package dispatch

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// callerAnswer says who reports a line that a caller refuses.
type callerAnswer string

const (
	reportsHere       callerAnswer = "it reports here"
	reportedElsewhere callerAnswer = "its caller, or a function it calls, reports"
	runsNoLine        callerAnswer = "it never executes a line in the daemon"
)

const (
	dirDispatch = "internal/component/plugin/dispatch"
	dirCommand  = "internal/component/command"
	dirAPI      = "internal/component/api"
	dirMCP      = "internal/component/mcp"
	dirHub      = "cmd/ze/hub"
	dirWeb      = "internal/component/web"

	modulePath = "github.com/ze-software/ze/"
	// lineCallerFloor is below today's count. A scan that finds fewer callers read
	// too little to prove anything.
	lineCallerFloor = 20
)

// sourceFunc names a function by the directory of its package and its name,
// `Receiver.Name` for a method.
type sourceFunc struct{ dir, name string }

// resolvingFuncs lists, by package, the functions that answer the command a line
// names, its handler, or a reading or a formatter made for it. A function that
// hands such an answer back to its caller joins the list.
var resolvingFuncs = map[string][]string{
	dirDispatch: {
		"MatchBuiltinTokens", "resolveLine", "LineCommand", "ReadStreamLine", "GetStreamingHandlerRendered",
		"matchStreamingCommand", "GetMonitorProvider", "matchInteractiveCommand", "matchDynamicInteractive",
		"lookupInteractiveRegistration", "lookupInteractive", "LookupInteractiveInfo",
	},
	dirCommand: {
		"ReadDispatchLine", "ReadDispatchLineWith", "ReadStreamLine", "ReadStreamLineWith",
		"ProcessPipesDefaultFormatChecked", "ProcessPipesDefaultFormatCheckedWithOptions",
		"ProcessPipesDefaultFormatLocal", "ProcessPipesDefaultFormatLocalWithOptions",
		"ProcessPipesDefaultFormatResult", "ProcessPipesDefaultFormatResultWithOptions",
	},
	dirAPI: {"invocationCommandMeta", "prepareCommand", "prepareCommandKind"},
	dirMCP: {"resolveToolCall"},
	dirHub: {"admitSSHStream"},
}

// lineCallers is the declared answer of every other caller. admitSSHStream is in
// the list above and here, because it also refuses.
var lineCallers = map[sourceFunc]callerAnswer{
	{dirDispatch, "Dispatcher.Dispatch"}:               reportsHere,
	{dirDispatch, "Dispatcher.dispatchLine"}:           reportedElsewhere,
	{dirDispatch, "SessionManager.openWithDispatcher"}: reportsHere,

	{dirHub, "serverStreamCommand"}:                               reportsHere,
	{dirHub, "admitSSHStream"}:                                    reportsHere,
	{dirHub, "apiStreamSource"}:                                   reportsHere,
	{dirHub, "sshStreamingExecutorFactory"}:                       reportedElsewhere,
	{dirHub, "sshLiveViewAdmission"}:                              reportedElsewhere,
	{dirHub, "sshMonitorSessionFactory"}:                          reportsHere,
	{dirHub, "cliSubsystemStreams.openDashboardStream"}:           reportsHere,
	{dirHub, "cliSubsystemStreams.openCommandStream"}:             reportsHere,
	{dirAPI, "APIEngine.Execute"}:                                 reportsHere,
	{dirAPI, "APIEngine.Stream"}:                                  reportsHere,
	{dirAPI, "APIEngine.OpenSession"}:                             reportsHere,
	{dirMCP, "Streamable.callTool"}:                               reportsHere,
	{"internal/component/ssh", "Server.execMiddleware"}:           reportsHere,
	{"internal/component/cli", "Model.executeOperationalCommand"}: reportsHere,
	{dirWeb, "executeTerminalOperationalResult"}:                  reportsHere,
	{dirWeb, "dispatchToolCommand"}:                               reportsHere,
	{dirWeb, "HandleRelatedToolRun"}:                              reportsHere,

	{dirDispatch, "Dispatcher.RecognizesCommand"}:             runsNoLine,
	{dirDispatch, "Dispatcher.expandCommandLineAuthzTokens"}:  runsNoLine,
	{"internal/component/plugin/server", "handleArgComplete"}: runsNoLine,
	{dirDispatch, "IsStreamingCommand"}:                       runsNoLine,
	{dirDispatch, "IsInteractiveCommand"}:                     runsNoLine,
	{dirDispatch, "SessionManager.IsInteractiveCommand"}:      runsNoLine,
	{dirDispatch, "Dispatcher.LineResolver"}:                  runsNoLine,
	{dirDispatch, "Dispatcher.reportRefusal"}:                 runsNoLine,
	{dirCommand, "RenderLocalAnswer"}:                         runsNoLine,
	{"internal/component/config/cli", "sshCommandExecutor"}:   runsNoLine,
	{"internal/component/managed", "relayCommandKind"}:        runsNoLine,
}

// goSource is one source file, whatever its build tag.
type goSource struct {
	path string
	src  []byte
}

// lineCallerScan is what the sources hold: every function, and for each caller of
// a listed function its first call.
type lineCallerScan struct {
	declared map[sourceFunc]bool
	callers  map[sourceFunc]string // "file:line calls name"
}

// scanLineCallers reads sources, the files of each directory. The parser knows
// names and no types, so a private function is looked for in its own package
// alone, and an exported one there and in the packages that import it.
func scanLineCallers(t *testing.T, sources map[string][]goSource, listed map[string][]string) lineCallerScan {
	t.Helper()
	scan := lineCallerScan{declared: map[sourceFunc]bool{}, callers: map[sourceFunc]string{}}
	for dir, files := range sources {
		sought := map[string]bool{}
		for home, names := range listed {
			imported := slices.ContainsFunc(files, func(file goSource) bool {
				return bytes.Contains(file.src, []byte(`"`+modulePath+home+`"`))
			})
			for _, name := range names {
				if home == dir || (imported && ast.IsExported(name)) {
					sought[name] = true
				}
			}
		}
		if len(sought) == 0 {
			continue
		}
		for _, source := range files {
			scan.read(t, dir, source, sought)
		}
	}
	return scan
}

// read adds the functions and the package-level values of one file.
func (scan lineCallerScan) read(t *testing.T, dir string, source goSource, sought map[string]bool) {
	t.Helper()
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, source.path, source.src, parser.SkipObjectResolution)
	require.NoError(t, err)
	note := func(caller sourceFunc, body ast.Node) {
		ast.Inspect(body, func(node ast.Node) bool {
			name, ok := node.(*ast.Ident)
			if !ok || !sought[name.Name] {
				return true
			}
			if _, found := scan.callers[caller]; !found {
				scan.callers[caller] = positions.Position(name.Pos()).String() + " calls " + name.Name
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			caller := sourceFunc{dir, declaredName(decl)}
			scan.declared[caller] = true
			if decl.Body != nil {
				note(caller, decl.Body)
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, expr := range value.Values {
					note(sourceFunc{dir, value.Names[0].Name}, expr)
				}
			}
		}
	}
}

// declaredName answers `Receiver.Name` for a method and the name of a function.
func declaredName(decl *ast.FuncDecl) string {
	if decl.Recv == nil {
		return decl.Name.Name
	}
	receiver := decl.Recv.List[0].Type
	if star, ok := receiver.(*ast.StarExpr); ok {
		receiver = star.X
	}
	if generic, ok := receiver.(*ast.IndexExpr); ok {
		receiver = generic.X
	}
	if name, ok := receiver.(*ast.Ident); ok {
		return name.Name + "." + decl.Name.Name
	}
	return decl.Name.Name
}

// bareName answers the name of f without its receiver, as the list writes it.
func (f sourceFunc) bareName() string {
	return f.name[strings.LastIndexByte(f.name, '.')+1:]
}

// faults compares the scan with the list and the table, in both directions.
func (scan lineCallerScan) faults(listed map[string][]string, rows map[sourceFunc]callerAnswer, floor int) []string {
	var found []string
	for caller, call := range scan.callers {
		if _, declared := rows[caller]; declared {
			continue
		}
		if slices.Contains(listed[caller.dir], caller.bareName()) {
			continue
		}
		found = append(found, call+" in "+caller.name+
			", which says nowhere who reports a line it refuses\nfix: add a row to lineCallers, and call ReportRefusedLine if it can refuse a line; add it to resolvingFuncs when it hands the command back")
	}
	for row, answer := range rows {
		switch answer {
		case reportsHere, reportedElsewhere, runsNoLine:
		default:
			found = append(found, "lineCallers gives "+row.dir+" "+row.name+" unsupported answer "+string(answer))
		}
		if !scan.declared[row] {
			found = append(found, "lineCallers names "+row.dir+" "+row.name+", which is gone\nfix: remove the row")
			continue
		}
		if _, calls := scan.callers[row]; !calls {
			found = append(found, "lineCallers names "+row.dir+" "+row.name+", which calls no listed function\nfix: remove the row")
		}
	}
	for dir, names := range listed {
		for _, name := range names {
			gone := true
			for declared := range scan.declared {
				if declared.dir == dir && declared.bareName() == name {
					gone = false
					break
				}
			}
			if gone {
				found = append(found, "resolvingFuncs names "+dir+" "+name+", which is gone\nfix: remove the name")
			}
		}
	}
	if len(scan.callers) < floor {
		found = append(found, "the scan found too few callers to prove anything")
	}
	slices.Sort(found)
	return found
}

// treeSources reads the Go files of the tree that are no test and no helper of
// one. The development tool and the test programs run no operator's line.
func treeSources(t *testing.T) map[string][]goSource {
	t.Helper()
	root := filepath.Join("..", "..", "..", "..")
	_, err := os.Stat(filepath.Join(root, "go.mod"))
	require.NoError(t, err, "the module root moved")
	sources := map[string][]goSource{}
	for _, top := range []string{"internal", "pkg", "cmd"} {
		require.NoError(t, filepath.WalkDir(filepath.Join(root, top), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if entry.IsDir() {
				// A package named like commandtest helps tests alone.
				if rel == "internal/le" || strings.HasSuffix(rel, "test") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			dir := rel[:strings.LastIndexByte(rel, '/')]
			sources[dir] = append(sources[dir], goSource{path: rel, src: src})
			return nil
		}))
	}
	return sources
}

// TestEveryLineCallerIsDeclared compares the declared callers with the source.
//
// VALIDATES: spec-fleet-9 AC-8: every function that holds a resolved command says
// who reports the line it refuses, on a source of its own with each fault first
// and then on the tree, with nothing left owed.
// PREVENTS: a new surface that refuses a line with no report. It cannot see
// whether a declared answer is right, nor a surface that never asks for the
// command of its line.
// MUTATION: remove a row of lineCallers, or add one for a function that calls
// nothing.
func TestEveryLineCallerIsDeclared(t *testing.T) {
	const (
		home  = "internal/lines"
		other = "internal/surface"
	)
	listed := map[string][]string{home: {"Resolve", "match"}}
	control := map[string][]goSource{
		home: {{path: "lines.go", src: []byte("package lines\nfunc Resolve() { match() }\nfunc match() {}\nfunc Private() { match() }\n")}},
		other: {
			{path: "calls.go", src: []byte("package surface\nimport \"" + modulePath + home + "\"\nfunc (s *Server) Run() { lines.Resolve() }\nfunc match() {}\nfunc Own() { match() }\n")},
			{path: "tagged.go", src: []byte("//go:build never\n\npackage surface\nfunc Tagged() { lines.Resolve() }\nvar held = lines.Resolve\nfunc Value() { use(lines.Resolve) }\n")},
		},
		"internal/stranger": {{path: "stranger.go", src: []byte("package stranger\nfunc Resolve() {}\nfunc Calls() { Resolve() }\n")}},
	}
	scan := scanLineCallers(t, control, listed)
	complete := map[sourceFunc]callerAnswer{
		{home, "Private"}: runsNoLine, {other, "Server.Run"}: reportsHere, {other, "Tagged"}: reportsHere,
		{other, "Value"}: reportsHere,
	}
	undeclared := scan.faults(listed, complete, 1)
	require.Len(t, undeclared, 1)
	assert.Contains(t, undeclared[0], "in held, which says nowhere")
	for _, caller := range []string{"Private", "Server.Run", "Tagged", "Value"} {
		assert.Contains(t, strings.Join(scan.faults(listed, nil, 1), "\n"), "in "+caller+", which says nowhere")
	}
	broken := strings.Join(scan.faults(
		map[string][]string{home: {"Resolve", "match", "Gone"}},
		map[sourceFunc]callerAnswer{{other, "Missing"}: reportsHere, {other, "Own"}: reportsHere, {other, "Tagged"}: callerAnswer("owed by WP3c")}, 100), "\n")
	for _, want := range []string{"Missing, which is gone", "Own, which calls no listed function", "Gone, which is gone", "unsupported answer", "too few callers"} {
		assert.Contains(t, broken, want)
	}

	tree := scanLineCallers(t, treeSources(t), resolvingFuncs)
	for _, fault := range tree.faults(resolvingFuncs, lineCallers, lineCallerFloor) {
		t.Error(fault)
	}
}
