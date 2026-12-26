// Design: docs/contributing/rfc-conformance-gates.md -- mutant/revert route split and revert assertion guard
package rfc

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestCheckReportSplitsMutantAndRevertProvenCounts proves CheckReport separates
// verified mutant and revert proofs in both its JSON envelope and summary line
// while keeping DiscriminationProven equal to their sum.
//
// VALIDATES: CheckReport publishes discrimination-proven-mutant and
// discrimination-proven-revert alongside discrimination-proven, and renders
// `discrimination: 2 proven (1 mutant, 1 revert), 0 owed, 1 escaped`.
// PREVENTS: whole-function revert proofs being hidden inside an aggregate
// proven count alongside clause-level mutant proofs.
func TestCheckReportSplitsMutantAndRevertProvenCounts(t *testing.T) {
	const secondCIPath = "test/plugin/widget_revert.ci"
	files := map[string]string{
		selftestCIPath: "# RFC requirement: " + selftestRIDSend + " positive\n" +
			"# RFC requirement: " + selftestRIDSend +
			" negative -- a widget outside the Widgets table is dropped\n" +
			selftestCIDirective + "\n",
		secondCIPath: "# RFC requirement: " + selftestRIDSend + " positive\n" +
			selftestCIDirective + "\n",
		selftestProducerPath: selftestProducerSource,
		selftestTablePath:    selftestTableSource,
		selftestCITablePath:  selftestCITableSource,
	}
	mutantProof := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: selftestCIPath, Route: RouteMutant, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	revertProof := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: secondCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: "body of SendWidget replaced by " + revertBody,
	})
	escape := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityNegative,
		Unit: selftestCIPath, Route: RouteNoBreak,
		Reason: escapeDeclaration, Producer: selftestCITablePath,
	})
	putDiscrimination(t, files, mutantProof, revertProof, escape)
	root := checkFixtureTree(t, files)

	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("fixture tree could not run: %s", report.CannotRun)
	}
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("proven fixture answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if report.DiscriminationProven != 2 || report.DiscriminationProvenMutant != 1 || report.DiscriminationProvenRevert != 1 || report.DiscriminationEscaped != 1 {
		t.Fatalf("counts = proven:%d (mutant:%d revert:%d) escaped:%d, want 2 (1, 1) and 1",
			report.DiscriminationProven, report.DiscriminationProvenMutant,
			report.DiscriminationProvenRevert, report.DiscriminationEscaped)
	}
	if want := "discrimination: 2 proven (1 mutant, 1 revert), 0 owed, 1 escaped"; !strings.Contains(report.Text(), want) {
		t.Errorf("summary omits %q:\n%s", want, report.Text())
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"discrimination-proven":2`, `"discrimination-proven-mutant":1`, `"discrimination-proven-revert":1`, `"discrimination-escaped":1`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("JSON envelope missing %s:\n%s", key, raw)
		}
	}
}

// TestRevertRefusesAssertionlessUnitTest proves revertUnitRequiresTestingUse
// rejects Go unit tests that never reference their testing handle while
// admitting tests that assert directly or delegate the handle to a helper.
//
// VALIDATES: unused named `t *testing.T`, blank `_ *testing.T`, unnamed
// `*testing.T`, and field access `foo.t` are refused; `t.Errorf(...)` and
// passing `t` to a helper are accepted.
// PREVENTS: an assertionless Go unit test earning a `route: revert` proof
// solely because replacing the producer body with panic crashes the test.
func TestRevertRefusesAssertionlessUnitTest(t *testing.T) {
	const file = "internal/sample/widget_test.go"
	source := `package sample

import "testing"

type box struct{ t int }

func helperAssert(tb testing.TB, got int) {
	if got != 1 {
		tb.Fatalf("got %d", got)
	}
}

func TestUnusedParam(t *testing.T) {
	_ = SendWidget(1)
}

func TestBlankParam(_ *testing.T) {
	_ = SendWidget(1)
}

func TestUnnamedParam(*testing.T) {
	_ = SendWidget(1)
}

func TestFieldNameOnly(t *testing.T) {
	b := box{t: SendWidget(1)}
	_ = b.t
}

func TestDirectAssertion(t *testing.T) {
	if SendWidget(1) != 1 {
		t.Error("wrong")
	}
}

func TestHelperAssertion(t *testing.T) {
	helperAssert(t, SendWidget(1))
}
`
	reader := newTextReader(map[string]string{file: source})
	for _, fn := range []string{"TestUnusedParam", "TestBlankParam", "TestUnnamedParam", "TestFieldNameOnly"} {
		err := revertUnitRequiresTestingUse(reader, file+"::"+fn, "test")
		if err == nil {
			t.Errorf("revertUnitRequiresTestingUse(%s) = nil, want refusal", fn)
			continue
		}
		if !strings.Contains(err.Error(), "never asserts through its testing parameter") {
			t.Errorf("revertUnitRequiresTestingUse(%s) error = %q, want testing-parameter refusal", fn, err.Error())
		}
	}
	for _, fn := range []string{"TestDirectAssertion", "TestHelperAssertion"} {
		if err := revertUnitRequiresTestingUse(reader, file+"::"+fn, "test"); err != nil {
			t.Errorf("revertUnitRequiresTestingUse(%s) = %v, want nil", fn, err)
		}
	}
}

// TestRevertFourShapeWeaknessMatrix evaluates the four controlled test shapes:
// (1) calls producer and ignores result, (2) calls only t.Parallel / t.Log and
// ignores result, (3) asserts required behavior directly, and (4) delegates
// assertions to a helper. It verifies both the static guard and the behavioral
// difference between a panic break (route: revert) and a plausible wrong return
// (route: mutant).
//
// VALIDATES: revertUnitRequiresTestingUse refuses t.Parallel/t.Log-only tests
// while admitting direct assertions and helper delegation; behaviorally, a
// plausible wrong return exposes assertionless tests that a panic break falsely
// turns red.
// PREVENTS: t.Parallel() or t.Log() bypassing the revert assertion guard and
// sealing false-positive route: revert proofs on assertionless tests.
func TestRevertFourShapeWeaknessMatrix(t *testing.T) {
	const file = "internal/sample/shapes_test.go"
	source := `package sample

import "testing"

func assertRequired(tb testing.TB, got int) {
	if got != 42 {
		tb.Fatalf("got %d, want 42", got)
	}
}

func TestShape1CallsAndIgnores(t *testing.T) {
	_ = Compute()
}

func TestShape2ParallelAndLogOnly(t *testing.T) {
	t.Parallel()
	got := Compute()
	t.Log("computed", got)
}

func TestShape3ChecksRequiredBehavior(t *testing.T) {
	t.Parallel()
	if got := Compute(); got != 42 {
		t.Fatalf("got %d, want 42", got)
	}
}

func TestShape4DelegatesToHelper(t *testing.T) {
	t.Parallel()
	assertRequired(t, Compute())
}
`
	reader := newTextReader(map[string]string{file: source})
	for _, weak := range []string{"TestShape1CallsAndIgnores", "TestShape2ParallelAndLogOnly"} {
		if err := revertUnitRequiresTestingUse(reader, file+"::"+weak, "test"); err == nil {
			t.Errorf("revertUnitRequiresTestingUse(%s) = nil, want refusal", weak)
		}
	}
	for _, strong := range []string{"TestShape3ChecksRequiredBehavior", "TestShape4DelegatesToHelper"} {
		if err := revertUnitRequiresTestingUse(reader, file+"::"+strong, "test"); err != nil {
			t.Errorf("revertUnitRequiresTestingUse(%s) = %v, want nil", strong, err)
		}
	}

	// Behavioral contrast: run all four shapes against (a) a panicking producer
	// (route: revert) and (b) a plausible wrong-return producer (route: mutant).
	// A panic crashes every shape (including the two weak ones); only the wrong
	// return separates the two asserting shapes from the two weak ones.
	runShape := func(fn func(fail func())) (failed bool) {
		defer func() {
			if recover() != nil {
				failed = true
			}
		}()
		fn(func() { failed = true })
		return failed
	}
	panicProducer := func() int { panic("ze rfc revert: disabled") }
	wrongProducer := func() int { return 99 } // plausible but wrong (want 42)

	shapes := []struct {
		name           string
		wantPanicFail  bool
		wantMutantFail bool
		run            func(prod func() int, fail func())
	}{
		{"calls-and-ignores", true, false, func(prod func() int, _ func()) { _ = prod() }},
		{"log-only", true, false, func(prod func() int, _ func()) { _ = prod() }},
		{"direct-assert", true, true, func(prod func() int, fail func()) {
			if prod() != 42 {
				fail()
			}
		}},
		{"helper-assert", true, true, func(prod func() int, fail func()) {
			check := func(got int) {
				if got != 42 {
					fail()
				}
			}
			check(prod())
		}},
	}
	for _, shape := range shapes {
		gotPanic := runShape(func(fail func()) { shape.run(panicProducer, fail) })
		gotMutant := runShape(func(fail func()) { shape.run(wrongProducer, fail) })
		if gotPanic != shape.wantPanicFail || gotMutant != shape.wantMutantFail {
			t.Errorf("shape %s: panicFailed=%v (want %v), mutantFailed=%v (want %v)",
				shape.name, gotPanic, shape.wantPanicFail, gotMutant, shape.wantMutantFail)
		}
	}
}
