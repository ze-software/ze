// Design: docs/architecture/core-design.md -- recording a proof that was observed
// Overview: discriminate_action.go -- the overlay this file's cases are taken from
//
// The cases cover checker source selection and the import prune after a
// producer's body is replaced by a halt. A wrong scenario selects the wrong
// proof; an orphaned import fails the build before the proof can run.
package rfc

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	testoverlay "github.com/ze-software/ze/internal/le/test/overlay"
)

// TestDropOrphanedImportsRemovesWhatTheHaltOrphaned feeds the shape a revert
// produces -- one function whose body is gone, and imports only that body used
// -- and asserts the orphans go while the still-used import stays.
//
// The disabled function takes no argument on purpose. A revert replaces the
// BODY and leaves the signature, so an import a parameter type names is still
// used and MUST survive; only an import the body alone reached is orphaned.
//
// VALIDATES: the overlay a revert hands the compiler builds.
// PREVENTS: the eleven RFC 2865 proofs that could not be recorded on
// 2026-09-01, each refused for "context imported and not used" rather than for
// anything about whether its test discriminates.
func TestDropOrphanedImportsRemovesWhatTheHaltOrphaned(t *testing.T) {
	source := `package radius

import (
	"context"
	"fmt"
	"strings"
)

func Authenticate() error {
	panic("BUG: disabled")
}

func Name(raw string) string {
	return strings.TrimSpace(raw)
}
`
	pruned := dropOrphanedImports("authenticator.go", source)

	if strings.Contains(pruned, `"context"`) {
		t.Errorf("context survived the prune, so the overlay does not build:\n%s", pruned)
	}
	if strings.Contains(pruned, `"fmt"`) {
		t.Errorf("fmt survived the prune, so the overlay does not build:\n%s", pruned)
	}
	if !strings.Contains(pruned, `"strings"`) {
		t.Errorf("strings was dropped while Name still calls it:\n%s", pruned)
	}
}

// TestRevertMarkerIsInsideTheHalt pins the fragment the run's output is matched
// on to the halt the break actually writes.
//
// VALIDATES: a crash the break caused is still recognized as the break's.
// PREVENTS: the two drifting apart, which would leave killedByTheBreak matching
// nothing and every goroutine-served producer unprovable again, with no failure
// saying why.
func TestRevertMarkerIsInsideTheHalt(t *testing.T) {
	if !strings.Contains(revertBody, revertMarker) {
		t.Errorf("the halt %q no longer carries the marker %q, so a run it kills is attributed to nothing",
			revertBody, revertMarker)
	}
}

// TestDropOrphanedImportsKeepsAnImportWithNoName asserts a blank and a dot
// import survive, and that a file needing no prune is returned byte for byte.
//
// VALIDATES: an import reached by no name is never judged unused.
// PREVENTS: dropping a driver registration or a dot import, each of which
// carries an effect no identifier in the file reveals.
func TestDropOrphanedImportsKeepsAnImportWithNoName(t *testing.T) {
	source := `package radius

import (
	_ "embed"
	. "strings"
)

func Name(raw string) string {
	return TrimSpace(raw)
}
`
	pruned := dropOrphanedImports("attr.go", source)

	if pruned != source {
		t.Errorf("a file with nothing to prune was rewritten:\n%s", pruned)
	}
}

// TestDropOrphanedImportsIgnoresAFieldNamedLikeAPackage feeds a file whose only
// call through `bytes` sat in the disabled body while a struct field is also
// named `bytes`, and asserts the import goes: a field is never a package use.
//
// VALIDATES: the prune counts only the left side of a selector.
// PREVENTS: the refusal measured 2026-09-21 on
// internal/component/l2tp/reactor.go::resolveTieBreakerLocked, where
// `pkt.bytes` kept "bytes" imported and unused and the overlay failed to build.
func TestDropOrphanedImportsIgnoresAFieldNamedLikeAPackage(t *testing.T) {
	source := `package l2tp

import (
	"bytes"
)

type packet struct {
	bytes []byte
}

func compare(pkt packet) int {
	panic("BUG: disabled")
}

func size(pkt packet) int {
	return len(pkt.bytes)
}
`
	pruned := dropOrphanedImports("reactor.go", source)

	if strings.Contains(pruned, `"bytes"`) {
		t.Errorf("bytes survived the prune on the strength of the field pkt.bytes:\n%s", pruned)
	}
	if !strings.Contains(pruned, "len(pkt.bytes)") {
		t.Errorf("the field read was rewritten:\n%s", pruned)
	}
}

// TestDropOrphanedImportsKeepsAMajorVersionImportInUse: "math/rand/v2" is
// reached as rand, not v2, because Go names a module's major-version suffix
// after the element before it. Read as v2, the prune found no use and dropped
// an import the rest of the file still called, so the overlay failed to build
// (measured 2026-09-28 on internal/component/bfd/engine/engine.go).
func TestDropOrphanedImportsKeepsAMajorVersionImportInUse(t *testing.T) {
	source := `package engine

import (
	"fmt"
	"math/rand/v2"
)

func disabled() string {
	panic("BUG: disabled")
}

func pick() uint32 {
	return rand.Uint32()
}
`
	pruned := dropOrphanedImports("engine.go", source)

	if !strings.Contains(pruned, `"math/rand/v2"`) {
		t.Errorf("math/rand/v2 was dropped although rand.Uint32 still uses it:\n%s", pruned)
	}
	if strings.Contains(pruned, `"fmt"`) {
		t.Errorf("fmt, used nowhere, survived the prune:\n%s", pruned)
	}
}

// TestInteropScenarioOfConstantDeclarations keeps ordinary single declarations
// and grouped declarations usable through the recorder's source resolver.
func TestInteropScenarioOfConstantDeclarations(t *testing.T) {
	const source = "internal/le/interoplab/bgp/check_fixture.go"
	tests := []struct {
		name        string
		declaration string
	}{
		{
			name:        "single",
			declaration: "\tconst name = \"fixture-scenario\"\n",
		},
		{
			name:        "grouped",
			declaration: "\tconst (\n\t\tname = \"fixture-scenario\"\n\t)\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			suite, err := interopSuiteOf(source)
			if err != nil {
				t.Fatal(err)
			}
			tree := t.TempDir()
			if err := os.MkdirAll(filepath.Join(tree, filepath.FromSlash(suite.ScenarioRoot), "fixture-scenario"), 0o755); err != nil {
				t.Fatal(err)
			}
			reader := newTextReader(map[string]string{
				source: "package bgp\n\nfunc checkFixture() {\n" + tt.declaration + "}\n",
			})
			record := DiscriminationRecord{Unit: source + "::checkFixture"}
			scenario, err := interopScenarioOf(tree, reader, newScopeIndex(), &record, suite)
			if err != nil {
				t.Fatal(err)
			}
			if scenario != "fixture-scenario" {
				t.Fatalf("selected scenario = %q, want fixture-scenario", scenario)
			}
		})
	}
}

// TestDisableBodyOpensAtABraceFollowedByAComment feeds a declaration whose
// opening brace carries a trailing comment, the `//nolint` form gofmt keeps on
// the signature line, and asserts the halt replaces the whole body while a
// generic constraint's own brace is still never taken for the opening one.
//
// VALIDATES: the opening brace is the first one that ends its line, with or
// without a trailing line comment after it.
// PREVENTS: the halt landing one line into the body, leaving its first
// statement's open brace unclosed, so the overlay fails to build and the
// recorder refuses every revert of such a producer
// (Reactor.runIngressPolicyChainMeta, 2026-11-02).
func TestDisableBodyOpensAtABraceFollowedByAComment(t *testing.T) {
	cases := []struct {
		name, text, want string
	}{
		{
			name: "trailing comment",
			text: "func F(x int) int { //nolint:gocritic // a reason\n\tif x == 0 {\n\t\treturn 1\n\t}\n\treturn x\n}",
			want: "func F(x int) int { //nolint:gocritic // a reason\n\t" + revertBody + "\n}",
		},
		{
			name: "generic constraint",
			text: "func G[T interface{ ~int }](x T) T {\n\tif x == 0 {\n\t\treturn 1\n\t}\n\treturn x\n}",
			want: "func G[T interface{ ~int }](x T) T {\n\t" + revertBody + "\n}",
		},
	}
	for _, tc := range cases {
		got, ok := disableBody(tc.text)
		if !ok {
			t.Errorf("%s: disableBody refused %q", tc.name, tc.text)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: disableBody = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestRecordRefusesRevertOnMutatableUnit proves recordDiscrimination refuses
// route: revert on a Go unit carrier whose producer gomu can mutate before any
// observation runs or artifact is written, and that refuseMutatableUnitRevert
// fails closed on unreadable producer files while admitting unmutatable
// producers and non-unit carriers.
//
// VALIDATES: AC-1 (recorder refusal), AC-3, AC-4, and the fail-closed
// unreadable-producer guard in the shared mutability predicate.
// PREVENTS: authors recording new whole-function panic-halt proofs on mutatable
// Go unit tests through `./le rfc record`.
func TestRecordRefusesRevertOnMutatableUnit(t *testing.T) {
	files := goRenameCorpus()
	files[routeRatchetUnitPath] = routeRatchetUnitSource
	root := checkFixtureTree(t, files)

	_, err := recordDiscrimination(root, &recordRequest{
		rid:      selftestRIDSend,
		polarity: PolarityPositive,
		unit:     routeRatchetUnitKey,
		route:    RouteRevert,
		producer: selftestProducerUnit,
	})
	if err == nil {
		t.Fatal("recordDiscrimination admitted route: revert on a mutatable unit producer")
	}
	for _, want := range []string{
		selftestRIDSend, PolarityPositive, routeRatchetUnitKey, RouteMutant,
		"./le rfc discriminate id " + selftestRIDSend + " report <gomu.json>",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal omits %q: %v", want, err)
		}
	}
	artifact := filepath.Join(root, filepath.FromSlash(discriminationRecordRel(selftestStem, selftestRIDSend)))
	if _, statErr := os.Stat(artifact); !os.IsNotExist(statErr) {
		t.Errorf("refused record wrote artifact %s (statErr=%v)", artifact, statErr)
	}

	// Verify the shared helper admits unmutatable producers and non-unit
	// carriers while failing closed when a producer file cannot be read.
	reader := newTextReader(map[string]string{
		".gomuignore":                     "internal/ignored/\n",
		"internal/ignored/widget.go":      "package ignored\n\nfunc SendIgnored() int { return 1 }\n",
		"internal/sample/widget_linux.go": "package sample\n\nfunc SendLinux() int { return 1 }\n",
		"internal/sample/widget_tag.go":   "//go:build ze_custom\n\npackage sample\n\nfunc SendTag() int { return 1 }\n",
		selftestProducerPath:              selftestProducerSource,
	})
	index := newScopeIndex()
	unitCarrier := Carrier{Kind: kindUnit}
	funcCarrier := Carrier{Kind: kindFunctional}

	for _, allowed := range []struct {
		name     string
		carrier  Carrier
		producer string
	}{
		{"gomuignore", unitCarrier, "internal/ignored/widget.go::SendIgnored"},
		{"GOOS suffix", unitCarrier, "internal/sample/widget_linux.go::SendLinux"},
		{"go:build directive", unitCarrier, "internal/sample/widget_tag.go::SendTag"},
		{"functional carrier", funcCarrier, selftestProducerUnit},
	} {
		rec := DiscriminationRecord{
			RID: selftestRIDSend, Polarity: PolarityPositive,
			Unit: routeRatchetUnitKey, Route: RouteRevert,
			Producer: allowed.producer, Source: selftestDiscriminationRel,
		}
		if err := refuseMutatableUnitRevert(reader, index, allowed.carrier, &rec); err != nil {
			t.Errorf("%s: refuseMutatableUnitRevert returned %v, want nil", allowed.name, err)
		}
	}

	unreadableRec := DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: routeRatchetUnitKey, Route: RouteRevert,
		Producer: "internal/sample/missing.go::Send", Source: selftestDiscriminationRel,
	}
	if err := refuseMutatableUnitRevert(reader, index, unitCarrier, &unreadableRec); err == nil ||
		!strings.Contains(err.Error(), "internal/sample/missing.go") {
		t.Errorf("unreadable producer returned %v, want fail-closed refusal naming file", err)
	}
}

// TestDiscriminateRecordRefusesUnreproducibleRed proves AC-10: on route mutant,
// requireRed runs two broken observations under the exact same overlay, refuses
// a flaky red whose second run passes or fails without naming the unit (writing
// nothing), propagates execution errors from the second run, and accepts two
// consecutive attributed reds.
//
// VALIDATES: AC-10 (reproducible 2-run red on route: mutant).
// PREVENTS: flaky unit tests that kill a mutant once and pass on replay from
// landing as verified mutant discrimination records.
func TestDiscriminateRecordRefusesUnreproducibleRed(t *testing.T) {
	const (
		unitFailOutput  = "=== RUN   TestWidget\n--- FAIL: TestWidget (0.00s)\n\twidget_test.go:5: mismatch\nFAIL\n"
		unitPassOutput  = "=== RUN   TestWidget\n--- PASS: TestWidget (0.00s)\nPASS\nok  \texample.test/sample\t0.01s\n"
		otherFailOutput = "=== RUN   TestOther\n--- FAIL: TestOther (0.00s)\nFAIL\n"
		brokenContent   = "package sample\n\nfunc SendWidget(count int) int {\n\treturn 0\n}\n"
	)

	newRunner := func(t *testing.T, route string, outcomes []struct {
		passed bool
		output string
		err    error
	}) (*observationRunner, *int, *[]string) {
		t.Helper()
		t.Setenv("CLAUDE_CODE_SESSION_ID", "ac10-repro-sid")
		calls := 0
		var overlays []string
		runner := &observationRunner{
			tree:     t.TempDir(),
			carrier:  Carrier{Kind: kindUnit},
			unitName: "TestWidget",
			names:    "TestWidget",
			record: DiscriminationRecord{
				RID:      selftestRIDSend,
				Polarity: PolarityPositive,
				Unit:     selftestDiscriminationUnit,
				Route:    route,
				Producer: selftestProducerUnit,
				Break:    selftestBreak,
			},
			runBroken: func(overlay, _ string) (bool, string, error) {
				overlays = append(overlays, overlay)
				idx := calls
				calls++
				if idx >= len(outcomes) {
					t.Fatalf("unexpected runBroken call %d (only %d scripted)", idx+1, len(outcomes))
				}
				return outcomes[idx].passed, outcomes[idx].output, outcomes[idx].err
			},
		}
		return runner, &calls, &overlays
	}

	brokenFile := testoverlay.File{Rel: selftestProducerPath, Content: brokenContent}

	t.Run("first red second green refused", func(t *testing.T) {
		runner, calls, overlays := newRunner(t, RouteMutant, []struct {
			passed bool
			output string
			err    error
		}{
			{passed: false, output: unitFailOutput},
			{passed: true, output: unitPassOutput},
		})
		red, err := runner.requireRed(brokenFile)
		if err == nil {
			t.Fatalf("flaky mutant red (red then green) was accepted: %+v", red)
		}
		if *calls != 2 {
			t.Errorf("runBroken calls = %d, want 2", *calls)
		}
		if len(*overlays) != 2 || (*overlays)[0] == "" || (*overlays)[0] != (*overlays)[1] {
			t.Errorf("overlays = %v, want two identical non-empty overlay paths", *overlays)
		}
		if red != (ObservedRed{}) {
			t.Errorf("refused requireRed returned non-zero ObservedRed: %+v", red)
		}
		for _, want := range []string{
			selftestDiscriminationUnit,
			"not reproducible",
			"first broken run failed",
			"second run under the same overlay passed",
			"no record is written",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("non-reproducible refusal omits %q: %v", want, err)
			}
		}
	})

	t.Run("first red second misattributed refused", func(t *testing.T) {
		runner, calls, overlays := newRunner(t, RouteMutant, []struct {
			passed bool
			output string
			err    error
		}{
			{passed: false, output: unitFailOutput},
			{passed: false, output: otherFailOutput},
		})
		_, err := runner.requireRed(brokenFile)
		if err == nil {
			t.Fatal("flaky mutant red (red then unattributed red) was accepted")
		}
		if *calls != 2 {
			t.Errorf("runBroken calls = %d, want 2", *calls)
		}
		if len(*overlays) != 2 || (*overlays)[0] != (*overlays)[1] {
			t.Errorf("overlays = %v, want two identical overlay paths", *overlays)
		}
		for _, want := range []string{
			selftestDiscriminationUnit,
			"not reproducible",
			"first broken run failed",
			"failed without naming the unit",
			"no record is written",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("misattributed confirmation refusal omits %q: %v", want, err)
			}
		}
	})

	t.Run("second run error propagated", func(t *testing.T) {
		wantErr := errors.New("broken confirmation runner died")
		runner, calls, _ := newRunner(t, RouteMutant, []struct {
			passed bool
			output string
			err    error
		}{
			{passed: false, output: unitFailOutput},
			{err: wantErr},
		})
		_, err := runner.requireRed(brokenFile)
		if !errors.Is(err, wantErr) {
			t.Fatalf("second run error = %v, want %v", err, wantErr)
		}
		if *calls != 2 {
			t.Errorf("runBroken calls = %d, want 2", *calls)
		}
	})

	t.Run("both runs red succeeds", func(t *testing.T) {
		runner, calls, overlays := newRunner(t, RouteMutant, []struct {
			passed bool
			output string
			err    error
		}{
			{passed: false, output: unitFailOutput},
			{passed: false, output: unitFailOutput},
		})
		red, err := runner.requireRed(brokenFile)
		if err != nil {
			t.Fatalf("reproducible mutant red was refused: %v", err)
		}
		if *calls != 2 {
			t.Errorf("runBroken calls = %d, want 2", *calls)
		}
		if len(*overlays) != 2 || (*overlays)[0] == "" || (*overlays)[0] != (*overlays)[1] {
			t.Errorf("overlays = %v, want two identical non-empty overlay paths", *overlays)
		}
		if !strings.Contains(red.Red, "--- FAIL: TestWidget") {
			t.Errorf("recorded red excerpt omits unit failure line: %q", red.Red)
		}
	})

	t.Run("revert route runs once", func(t *testing.T) {
		runner, calls, _ := newRunner(t, RouteRevert, []struct {
			passed bool
			output string
			err    error
		}{
			{passed: false, output: unitFailOutput},
		})
		red, err := runner.requireRed(brokenFile)
		if err != nil {
			t.Fatalf("revert red was refused: %v", err)
		}
		if *calls != 1 {
			t.Errorf("revert runBroken calls = %d, want 1", *calls)
		}
		if !strings.Contains(red.Red, "--- FAIL: TestWidget") {
			t.Errorf("revert red excerpt omits unit failure line: %q", red.Red)
		}
	})
}

// TestMutantProducerIsTheEnclosingFunction proves AC-11 and A-3: functionAtLine
// and mutantBreak always attribute a mutated line to its exact enclosing
// function or receiver-qualified method—never to an immediately adjacent
// function—and refuse lines outside every function.
//
// VALIDATES: AC-11, A-3 (enclosing producer resolution on adjacent functions
// and method receivers).
// PREVENTS: a mutant record crediting a neighboring function or accepting a
// top-level declaration outside every function body.
func TestMutantProducerIsTheEnclosingFunction(t *testing.T) {
	const (
		rel    = "internal/sample/adjacent.go"
		source = "package sample\n" + // line 1
			"\n" + // line 2
			"var beforeFuncs = 1 + 2\n" + // line 3
			"\n" + // line 4
			"func First(x int) int {\n" + // line 5
			"\treturn x + 1\n" + // line 6
			"}\n" + // line 7
			"func Second(x int) int {\n" + // line 8
			"\treturn x + 2\n" + // line 9
			"}\n" + // line 10
			"\n" + // line 11
			"type Widget struct{}\n" + // line 12
			"\n" + // line 13
			"func (w *Widget) Apply(x int) int {\n" + // line 14
			"\treturn x + 3\n" + // line 15
			"}\n" + // line 16
			"\n" + // line 17
			"type Gadget struct{}\n" + // line 18
			"\n" + // line 19
			"func (g *Gadget) Apply(x int) int {\n" + // line 20
			"\treturn x + 4\n" + // line 21
			"}\n" + // line 22
			"\n" + // line 23
			"var afterFuncs = 3 + 4\n" // line 24
	)

	index := newScopeIndex()
	for _, tc := range []struct {
		line int
		want string
	}{
		{3, ""},
		{5, "First"},
		{6, "First"},
		{7, "First"},
		{8, "Second"},
		{9, "Second"},
		{10, "Second"},
		{12, ""},
		{14, "Widget.Apply"},
		{15, "Widget.Apply"},
		{20, "Gadget.Apply"},
		{21, "Gadget.Apply"},
		{24, ""},
	} {
		if got := functionAtLine(index, source, tc.line); got != tc.want {
			t.Errorf("functionAtLine(line %d) = %q, want %q", tc.line, got, tc.want)
		}
	}

	root := discriminationTree(t, map[string]string{rel: source})
	report := filepath.Join(root, "gomu.json")
	mutants := []map[string]any{
		{"filePath": rel, "line": 3, "column": 19, "original": "1 + 2", "mutated": "1 - 2"},
		{"filePath": rel, "line": 6, "column": 9, "original": "x + 1", "mutated": "x - 1"},
		{"filePath": rel, "line": 9, "column": 9, "original": "x + 2", "mutated": "x - 2"},
		{"filePath": rel, "line": 15, "column": 9, "original": "x + 3", "mutated": "x - 3"},
		{"filePath": rel, "line": 21, "column": 9, "original": "x + 4", "mutated": "x - 4"},
		{"filePath": rel, "line": 24, "column": 18, "original": "3 + 4", "mutated": "3 - 4"},
	}
	results := make([]map[string]any, 0, len(mutants))
	for _, m := range mutants {
		results = append(results, map[string]any{"status": "KILLED", "mutant": m})
	}
	raw, err := json.Marshal(map[string]any{"results": results})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(report, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	reader := newSourceReader(root)
	for _, tc := range []struct {
		name         string
		selector     string
		wantProducer string
		wantSnippet  string
		keepSnippet  string
	}{
		{"First body", rel + ":6:9#1", rel + "::First", "return x - 1", "return x + 2"},
		{"Second body", rel + ":9:9#1", rel + "::Second", "return x - 2", "return x + 1"},
		{"Widget method", rel + ":15:9#1", rel + "::Widget.Apply", "return x - 3", "return x + 4"},
		{"Gadget method", rel + ":21:9#1", rel + "::Gadget.Apply", "return x - 4", "return x + 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := DiscriminationRecord{Route: RouteMutant}
			broken, _, err := mutantBreak(root, reader, index, &rec, &recordRequest{
				report:  report,
				mutants: []string{tc.selector},
			})
			if err != nil {
				t.Fatalf("mutantBreak(%s): %v", tc.selector, err)
			}
			if rec.Producer != tc.wantProducer {
				t.Errorf("record.Producer = %q, want %q", rec.Producer, tc.wantProducer)
			}
			if len(broken) != 1 {
				t.Fatalf("broken overlay count = %d, want 1", len(broken))
			}
			if !strings.Contains(broken[0].Content, tc.wantSnippet) {
				t.Errorf("overlay omits expected mutation %q", tc.wantSnippet)
			}
			if !strings.Contains(broken[0].Content, tc.keepSnippet) {
				t.Errorf("overlay disturbed adjacent function snippet %q", tc.keepSnippet)
			}
		})
	}

	for _, outside := range []struct {
		name     string
		selector string
	}{
		{"before first func", rel + ":3:19#1"},
		{"after last func", rel + ":24:18#1"},
	} {
		t.Run(outside.name, func(t *testing.T) {
			rec := DiscriminationRecord{Route: RouteMutant}
			_, _, err := mutantBreak(root, reader, index, &rec, &recordRequest{
				report:  report,
				mutants: []string{outside.selector},
			})
			if err == nil {
				t.Fatalf("mutantBreak(%s) admitted a line outside every function (producer=%q)",
					outside.selector, rec.Producer)
			}
			if !strings.Contains(err.Error(), "sits in no function") {
				t.Errorf("outside-function refusal = %v, want 'sits in no function'", err)
			}
		})
	}
}

// TestMutantRecordReplacesRevertOnSameCover proves AC-13: sealing and storing a
// mutant record over a requirement JSON file that already holds a verified
// revert record for the same (rid, polarity, unit) cover replaces the revert
// record in place with route: "mutant" and preserves other covers in the file.
//
// VALIDATES: AC-13 (in-place cover replacement on revert-to-mutant upgrade).
// PREVENTS: duplicate cover entries or dropped sibling covers when upgrading
// existing revert discrimination proofs to mutant proofs.
func TestMutantRecordReplacesRevertOnSameCover(t *testing.T) {
	files := selftestDiscriminationSources()
	files[selftestWorkflowRel] = selftestWorkflow
	const secondUnit = selftestTestPath + "::TestWidgetNegative"
	files[selftestTestPath] = selftestTestSource + "\n" +
		"// RFC requirement: RFC9999-2-1 negative -- SendWidget returns zero for a zero count.\n" +
		"func TestWidgetNegative() {\n\tif SendWidget(0) != 0 {\n\t\tpanic(\"BUG: unexpected widget\")\n\t}\n}\n"

	revertBreakText := "body of SendWidget replaced by " + revertBody
	revertPrimary := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: selftestDiscriminationUnit, Route: RouteRevert,
		Producer: selftestProducerUnit, Break: revertBreakText,
	})
	revertSibling := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityNegative,
		Unit: secondUnit, Route: RouteRevert,
		Producer: selftestProducerUnit, Break: revertBreakText,
	})
	putDiscrimination(t, files, revertPrimary, revertSibling)
	root := discriminationTree(t, files)

	reader := newSourceReader(root)
	index := newScopeIndex()
	table, err := carriers(root)
	if err != nil {
		t.Fatalf("carriers: %v", err)
	}
	covers, err := tagCoversIn(root)
	if err != nil {
		t.Fatalf("tagCoversIn: %v", err)
	}

	before, err := loadDiscrimination(root)
	if err != nil {
		t.Fatalf("loadDiscrimination before upgrade: %v", err)
	}
	if len(before) != 2 {
		t.Fatalf("loaded %d records before upgrade, want 2", len(before))
	}
	beforeVerdicts, err := verifyDiscrimination(root, before, covers)
	if err != nil {
		t.Fatalf("verifyDiscrimination before upgrade: %v", err)
	}
	for _, v := range beforeVerdicts {
		if !v.Verified() {
			t.Fatalf("initial revert record %s went %s (%s), want verified",
				v.Record.Unit, v.State, v.Detail)
		}
	}

	upgraded := DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: selftestDiscriminationUnit, Route: RouteMutant,
		Producer: selftestProducerUnit, Break: selftestBreak,
		Source: discriminationRecordRel(selftestStem, selftestRIDSend),
	}
	report, err := sealAndStore(root, selftestStem, reader, index, table, covers, &upgraded, ObservedRed{
		Command: "go test", Seconds: 1, Red: "--- FAIL: TestWidget (0.00s)",
	})
	if err != nil {
		t.Fatalf("sealAndStore mutant upgrade: %v", err)
	}
	if report.Record.Route != RouteMutant {
		t.Fatalf("stored report route = %q, want %q", report.Record.Route, RouteMutant)
	}

	after, err := loadDiscrimination(root)
	if err != nil {
		t.Fatalf("loadDiscrimination after upgrade: %v", err)
	}
	if len(after) != 2 {
		t.Fatalf("loaded %d records after upgrade, want 2", len(after))
	}

	primaryCount := 0
	siblingCount := 0
	for i := range after {
		rec := after[i]
		if rec.Cover() == revertPrimary.Cover() {
			primaryCount++
			if rec.Route != RouteMutant {
				t.Errorf("upgraded cover route = %q, want %q", rec.Route, RouteMutant)
			}
			if rec.Break != selftestBreak {
				t.Errorf("upgraded cover break = %q, want %q", rec.Break, selftestBreak)
			}
			continue
		}
		if rec.Cover() == revertSibling.Cover() {
			siblingCount++
			if rec.Route != RouteRevert {
				t.Errorf("sibling cover route = %q, want %q", rec.Route, RouteRevert)
			}
			if rec.Break != revertBreakText {
				t.Errorf("sibling cover break = %q, want %q", rec.Break, revertBreakText)
			}
			continue
		}
		t.Errorf("unexpected record cover after upgrade: %+v", rec.Cover())
	}
	if primaryCount != 1 {
		t.Errorf("upgraded cover record count = %d, want 1", primaryCount)
	}
	if siblingCount != 1 {
		t.Errorf("sibling cover record count = %d, want 1", siblingCount)
	}

	afterVerdicts, err := verifyDiscrimination(root, after, covers)
	if err != nil {
		t.Fatalf("verifyDiscrimination after upgrade: %v", err)
	}
	for _, v := range afterVerdicts {
		if !v.Verified() {
			t.Errorf("record %s (%s) went %s (%s) after upgrade, want verified",
				v.Record.Unit, v.Record.Route, v.State, v.Detail)
		}
	}
}
