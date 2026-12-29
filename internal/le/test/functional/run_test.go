// Related: run.go, actions.go -- the two callers of Execute these tests hold together
//
// VALIDATES: a suite run under ZE_COVER records coverage whichever action
// started it, and the decision has one producer.
// PREVENTS: an instrumented run that collects nothing and still exits 0.

package testfunctional

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/test/runner"
)

func TestSuiteCoverageIsSilentUntilZeCoverIsSet(t *testing.T) {
	suite := Suite{Name: "encode"}
	env.ResetCache()

	cover, reduce := suiteCoverage(gotoolchain.Toolchain{Root: t.TempDir()}, suite, "")
	if cover != "" {
		t.Fatalf("a run that records nothing named a coverage directory %q", cover)
	}
	reduce()

	covers := t.TempDir()
	cover, _ = suiteCoverage(gotoolchain.Toolchain{Root: t.TempDir()}, suite, covers)
	if cover != filepath.Join(covers, suite.Name) {
		t.Fatalf("coverage directory = %q, want the suite's own under %q", cover, covers)
	}
}

// TestEverySuiteRunTakesItsCoverageFromOneProducer is the test the defect asked
// for. `ZE_COVER=1 ./le test functional <suite>` built instrumented binaries and
// collected nothing, because the gating loop derived GOCOVERDIR and the
// single-suite action passed a literal empty string in its place. A behavioral
// test cannot reach that: proving it would mean running a whole suite twice.
// What CAN be held is the property that made the two answers diverge, so this
// reads the source and refuses any call to Execute whose coverage argument is
// not the one suiteCoverage produced.
func TestEverySuiteRunTakesItsCoverageFromOneProducer(t *testing.T) {
	const coverArgument = 4

	found := 0
	for _, name := range []string{"run.go", "actions.go"} {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(".", name), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, isCall := node.(*ast.CallExpr)
			if !isCall {
				return true
			}
			callee, named := call.Fun.(*ast.Ident)
			if !named || callee.Name != "Execute" || len(call.Args) <= coverArgument {
				return true
			}
			found++
			argument, isIdent := call.Args[coverArgument].(*ast.Ident)
			if !isIdent || argument.Name != "cover" {
				t.Errorf("%s: Execute takes its coverage from something other than suiteCoverage", name)
			}
			return true
		})
		if !strings.Contains(sourceOf(t, name), "suiteCoverage(") {
			t.Errorf("%s calls Execute without asking suiteCoverage for the directory", name)
		}
	}
	if found != 2 {
		t.Fatalf("found %d calls to Execute, want the gating loop and the single-suite action", found)
	}
}

func sourceOf(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(".", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(raw)
}

// TestEverySuiteRecordsACoverageProfile holds the wiring A-2 was broken on: a
// suite whose GOCOVERDIR never reaches its processes records nothing, and a
// suite that records nothing is a suite the map can say nothing about. Every
// gating suite must get its own absolute directory and carry it into the
// environment its .ci processes inherit.
//
// VALIDATES: spec-verify-scope-5-suite-coverage-map AC-1.
func TestEverySuiteRecordsACoverageProfile(t *testing.T) {
	suites, err := GatingSuites(Gating, Suites)
	if err != nil {
		t.Fatalf("resolve the gating suites: %v", err)
	}
	covers := filepath.Join(t.TempDir(), "covdata")
	tc := gotoolchain.Toolchain{Root: t.TempDir()}

	seen := map[string]string{}
	for _, suite := range suites {
		cover, _ := suiteCoverage(tc, suite, covers)
		if cover == "" {
			t.Errorf("suite %s records into no directory", suite.Name)
			continue
		}
		if !filepath.IsAbs(cover) {
			t.Errorf("suite %s records into %q, which is relative: a .ci with tmpfs= resolves it against its own directory",
				suite.Name, cover)
		}
		if owner, taken := seen[cover]; taken {
			t.Errorf("suite %s records into %q, which suite %s already owns", suite.Name, cover, owner)
		}
		seen[cover] = suite.Name

		environ := coverEnvironment([]string{"PATH=/usr/bin"}, cover)
		var exported string
		for _, entry := range environ {
			if value, is := strings.CutPrefix(entry, "GOCOVERDIR="); is {
				exported = value
			}
		}
		if exported != cover {
			t.Errorf("suite %s exports GOCOVERDIR=%q, want %q", suite.Name, exported, cover)
		}
		if info, err := os.Stat(cover); err != nil || !info.IsDir() {
			t.Errorf("suite %s exports a directory the runtime cannot emit into: %v", suite.Name, err)
		}
	}
	if len(seen) != len(suites) {
		t.Errorf("%d of %d gating suites record a profile", len(seen), len(suites))
	}

	// A run that is not recording exports nothing, so an uninstrumented suite
	// cannot leave a stray directory behind for the map to read.
	for _, entry := range coverEnvironment([]string{"PATH=/usr/bin"}, "") {
		if strings.HasPrefix(entry, "GOCOVERDIR=") {
			t.Errorf("a run with coverage off exports %q", entry)
		}
	}
}

// TestASuiteThatExecutedNoTestFailsTheGatingRun proves AC-3: a gating suite
// that exits 3 or exits 0 with zero executed tests (either absent summary or
// all-skipped) lands in FailedNames and reports "examined nothing".
func TestASuiteThatExecutedNoTestFailsTheGatingRun(t *testing.T) {
	env.ResetCache()
	encode, ok := SuiteNamed(suiteEncode)
	if !ok {
		t.Fatal("missing encode suite")
	}

	for _, tc := range []struct {
		name   string
		status int
		tally  runner.SuiteTally
	}{
		{name: "exit_3_empty", status: runner.ExitExaminedNothing},
		{name: "exit_0_all_skipped", status: 0, tally: runner.SuiteTally{Seen: true, Tests: 0, Skipped: true, SkippedCount: 4}},
		{name: "exit_0_no_summary", status: 0, tally: runner.SuiteTally{Seen: false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := NewRun(1)
			run.recordTally(encode, 5, tc.status, tc.tally)
			report := run.Report()
			if len(report.FailedNames) != 1 || report.FailedNames[0] != suiteEncode {
				t.Fatalf("FailedNames = %v, want [%s]", report.FailedNames, suiteEncode)
			}
			if len(report.Runtimes) != 1 || !strings.Contains(report.Runtimes[0], "examined nothing") {
				t.Fatalf("Runtimes = %v, want examined nothing line", report.Runtimes)
			}
		})
	}
}

// TestADeclaredAllSkippedSuiteStaysGreen proves AC-3's declaration contract
// over the real Suites table: a suite declaring NativeReport (smoke) or
// AllowAllSkipped (policy, rsvpte) stays green and states why, while any
// undeclared suite fails.
func TestADeclaredAllSkippedSuiteStaysGreen(t *testing.T) {
	env.ResetCache()
	policy, ok := SuiteNamed(suitePolicy)
	if !ok {
		t.Fatal("missing policy suite")
	}
	if policy.AllowAllSkipped == "" {
		t.Fatal("policy row does not declare AllowAllSkipped")
	}
	smoke, ok := SuiteNamed(suiteSmoke)
	if !ok {
		t.Fatal("missing smoke suite")
	}
	if !smoke.NativeReport {
		t.Fatal("smoke row does not declare NativeReport")
	}

	run := NewRun(2)
	run.recordTally(policy, 4, runner.ExitExaminedNothing, runner.SuiteTally{Seen: true, ExaminedNothing: true, Skipped: true, SkippedCount: 10})
	run.recordTally(smoke, 6, 0, runner.SuiteTally{Seen: false})
	report := run.Report()
	if len(report.FailedNames) != 0 {
		t.Fatalf("FailedNames = %v, want empty for declared suites", report.FailedNames)
	}
	if len(report.Runtimes) != 2 || !strings.Contains(report.Runtimes[0], "examined nothing (declared: "+policy.AllowAllSkipped+")") {
		t.Fatalf("policy runtime line = %v, want declared examined-nothing reason", report.Runtimes)
	}
	if !strings.Contains(report.Runtimes[1], "native report") {
		t.Fatalf("smoke runtime line = %v, want native report note", report.Runtimes[1])
	}
}
