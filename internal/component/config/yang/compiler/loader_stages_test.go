package compiler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	gyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestStagesRunEveryStageOfResolve compares the compiler's real stage calls
// with the staged entry points. It also requires BenchmarkSchemaBuildStages
// to call the source-load, process, emit, link and reference stages.
// VALIDATES: AC-19, the staged benchmark runs each compiler stage.
func TestStagesRunEveryStageOfResolve(t *testing.T) {
	fset := token.NewFileSet()
	loaderFile, err := parser.ParseFile(fset, "loader.go", nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	boundaryFile, err := parser.ParseFile(fset, "loader_boundary.go", nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	stagesFile, err := parser.ParseFile(fset, "loader_stages.go", nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	inputFile, err := parser.ParseFile(fset, "source_inputs.go", nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	benchFile, err := parser.ParseFile(fset, "../../../plugin/all/schema_build_bench_test.go", nil, parser.SkipObjectResolution)
	require.NoError(t, err)

	var stages []string
	for _, fn := range []*ast.FuncDecl{
		loaderFunc(inputFile, "StageLoad"),
		loaderFunc(loaderFile, "resolveRaw"),
		loaderFunc(boundaryFile, "CompileWithBusParticipants"),
	} {
		require.NotNil(t, fn)
		stages = append(stages, buildStages(fn)...)
	}
	for _, known := range []string{"NewLoader", "AddModuleSources", "refuseLoad", "process",
		"checkExtensions", "checkPatterns", "checkStructure", "resolveRaw",
		"emitRaw", "LinkWithBusParticipants", "CheckReferences"} {
		require.Contains(t, stages, known, "the collector missed a current compiler stage")
	}

	staged := calledNames(stagesFile)
	for name := range calledNames(inputFile) {
		staged[name] = true
	}
	for _, stage := range stages {
		if stage == "hasDeviations" {
			// StageReferences deliberately measures reference checks even for a
			// benchmark input whose link already checked a deviation.
			continue
		}
		require.True(t, staged[stage], "no staged function calls %s", stage)
	}
	bench := calledNames(benchFile)
	for _, name := range []string{"StageLoad", "StageProcess", "StageEmit", "StageLink",
		"StageReferences", "RecheckExtensions", "RecheckPatterns", "RecheckStructure"} {
		require.True(t, bench[name], "BenchmarkSchemaBuildStages does not call %s", name)
	}
}

// TestStageProcessRunsOnceAsResolve: StageProcess runs goyang's Process once,
// and leaves its Loader refusing every load, Resolve and StageProcess, as
// Resolve does.
//
// Method: stage the embedded modules, then ask again for each of the three.
//
// VALIDATES: AC-19, the process stage leaves the loader in the state Resolve
// leaves it in.
// PREVENTS: a staged Loader that a later load or Resolve reuses, so a set no
// check ever read reaches a reader.
func TestStageProcessRunsOnceAsResolve(t *testing.T) {
	l := NewLoader()
	require.NoError(t, l.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions))
	require.NoError(t, l.StageProcess())

	require.ErrorIs(t, l.StageProcess(), ErrLoaderResolved)
	require.ErrorIs(t, l.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions), ErrLoaderResolved)
	resolved, err := l.Resolve()
	require.ErrorIs(t, err, ErrLoaderResolved)
	require.Nil(t, resolved)
}

// TestRecheckAnswersResolveVerdict: each Recheck method runs its check over a
// Resolved's module set and answers the check's verdict: nil for a set
// Resolve accepted, and the check's own refusal for a set holding a module
// that check refuses.
//
// Method: resolve the embedded modules and recheck them, each recheck nil.
// Then, for each of the four rechecks, stage without Resolve the embedded
// modules and one module that only that check refuses (goyang's Process
// accepts it: StageProcess answers nil), and recheck through a Resolved built
// over the staged set. Only a test of this package can build that Resolved,
// since Resolve refuses such a set; it is the one way to show a recheck
// reports what its check finds rather than nil.
//
// VALIDATES: AC-19, a recheck answers what Resolve's own check answers.
// PREVENTS: a Recheck that answers nil whatever its check finds, so the
// benchmark line times a stage that refuses nothing.
func TestRecheckAnswersResolveVerdict(t *testing.T) {
	l := NewLoader()
	require.NoError(t, l.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions))
	resolved, err := l.StageResolve()
	require.NoError(t, err)
	require.NoError(t, resolved.RecheckExtensions())
	require.NoError(t, resolved.RecheckPatterns())
	require.NoError(t, resolved.RecheckStructure())
	require.NoError(t, linkStaged(t, resolved).CheckReferences())

	cases := []struct {
		name     string
		body     string
		recheck  func(*CompilerStages) error
		sentinel error
	}{
		{"extensions", `container top { ze:no-such-extension; }`,
			(*CompilerStages).RecheckExtensions, ErrUndeclaredExtension},
		{"patterns", `leaf probe { type string { pattern '[a-z'; } }`,
			(*CompilerStages).RecheckPatterns, ErrUncompilablePattern},
		{"structure", `leaf probe { type string { length "10..20 | 1..5"; } }`,
			(*CompilerStages).RecheckStructure, ErrLengthOrder},
		{"references", `container top { leaf peer { type leafref { path "/rp:top/rp:no-such-node"; } } }`,
			func(s *CompilerStages) error { return linkStaged(t, s).CheckReferences() }, configyang.ErrLeafrefPath},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			staged := stagedWithProbe(t, tc.body)
			require.ErrorIs(t, tc.recheck(staged), tc.sentinel)
		})
	}
}

// TestRecheckRefusesAJoinedSet: on a Resolved the join built, whose
// compiled-in modules the join marked judged, the extension, pattern and
// structure rechecks refuse with ErrRecheckJoinedSet instead of judging the
// unjudged modules alone, and the leafref recheck, which judges the whole set,
// still answers its verdict.
//
// Method: compile a module that imports a compiled-in module through
// the actual external closure loader, then recheck the compiler stage input.
//
// VALIDATES: AC-19, a recheck never measures a smaller set under its name.
// PREVENTS: a benchmark over a joined set reporting the cost of judging the
// external modules as the cost of the whole check.
func TestRecheckRefusesAJoinedSet(t *testing.T) {
	base, err := configyang.Link([]*model.Module{coreyang.ZeTypes, coreyang.ZeExtensions})
	require.NoError(t, err)
	extern := configyang.ExternalModule{
		Plugin: "fixture", Module: "stage-join-probe", Namespace: "urn:test:stage-join-probe",
		Text: `module stage-join-probe {
    namespace "urn:test:stage-join-probe";
    prefix probe;
    import ze-types { prefix types; }
    leaf port { type types:port; }
}`,
	}
	module, err := parseExternal(extern)
	require.NoError(t, err)
	reloaded := NewLoader()
	require.NoError(t, loadExternalClosure(reloaded, base, []configyang.CompiledExternalModule{{
		Declaration: extern, Module: &model.Module{Name: extern.Module},
	}}, []*gyang.Module{module}))
	require.NoError(t, reloaded.AddModuleFromText(externalFile(extern), extern.Text))
	joined, err := reloaded.StageResolve()
	require.NoError(t, err)

	require.ErrorIs(t, joined.RecheckExtensions(), ErrRecheckJoinedSet)
	require.ErrorIs(t, joined.RecheckPatterns(), ErrRecheckJoinedSet)
	require.ErrorIs(t, joined.RecheckStructure(), ErrRecheckJoinedSet)
	require.NoError(t, linkStaged(t, joined).CheckReferences())
}

// stagedWithProbe answers a Resolved over the embedded modules and one probe
// module whose top level is body, after goyang's Process alone: no Ze check
// ran, so the set may hold what Resolve refuses.
func stagedWithProbe(t *testing.T, body string) *CompilerStages {
	t.Helper()
	staged := NewLoader()
	require.NoError(t, staged.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions))
	require.NoError(t, staged.AddModuleFromText("recheck-probe.yang", `module recheck-probe {
  namespace "urn:test:recheck-probe";
  prefix rp;
  import ze-extensions { prefix ze; }
  `+body+`
}`))
	require.NoError(t, staged.StageProcess())
	return &CompilerStages{raw: &rawResolved{modules: staged.modules}}
}

func linkStaged(t *testing.T, stages *CompilerStages) *configyang.Resolved {
	t.Helper()
	modules, err := stages.StageEmit()
	require.NoError(t, err)
	linked, err := StageLink(modules)
	require.NoError(t, err)
	return linked
}

// loaderFunc answers the function or method named name that file declares,
// or nil.
func loaderFunc(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

// buildStages answers, in call order, every call fn makes through a selector
// chain that starts at its Loader `l` (`l.X()`, `l.modules.X()`) and every
// package function it calls by its bare name, builtins aside.
func buildStages(fn *ast.FuncDecl) []string {
	var stages []string
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch callee := call.Fun.(type) {
		case *ast.SelectorExpr:
			switch selectorRoot(callee) {
			case "l", "linked", "loader", "configyang":
				stages = append(stages, callee.Sel.Name)
			}
		case *ast.Ident:
			if types.Universe.Lookup(callee.Name) == nil {
				stages = append(stages, callee.Name)
			}
		}
		return true
	})
	return stages
}

// selectorRoot answers the identifier a selector chain starts at (`l` for
// `l.modules.X`), or "" when the chain starts at anything else, such as a
// call's result.
func selectorRoot(selector *ast.SelectorExpr) string {
	expr := selector.X
	// Bounded by the depth of the selector expression in the source.
	for {
		switch x := expr.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			expr = x.X
		default:
			return ""
		}
	}
}

// calledNames answers the name of every function and method file calls, by
// the name at the call: the selector of a method or a qualified function, the
// identifier of a bare call.
func calledNames(file *ast.File) map[string]bool {
	names := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch callee := call.Fun.(type) {
		case *ast.SelectorExpr:
			names[callee.Sel.Name] = true
		case *ast.Ident:
			names[callee.Name] = true
		}
		return true
	})
	return names
}
