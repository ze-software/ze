// VALIDATES: the push check population is derived from the class each stage
// declares, and a check run reports every stage's verdict, red and unrunnable
// stages included, without writing a verify record.
// PREVENTS: a test-running stage entering `./le push check` (or a structural
// one leaving it) because a list of names was edited, and a check run that
// stops at its first red or overwrites a verify certificate.
package verifyengine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestEveryStageDeclaresAClass proves no stage of any population leaves its
// class at the zero value, which would put it on neither side of the push
// check by omission.
func TestEveryStageDeclaresAClass(t *testing.T) {
	for _, mode := range []string{Mode, FastMode, ChangedMode} {
		for _, current := range StagesForMode(mode) {
			if current.Class == ClassUnspecified {
				t.Errorf("%s stage %q declares no Class: list it under classed() where its population names it",
					mode, current.Identity.Name)
			}
		}
	}
}

// TestCheckStagesFollowTheClassNotTheName hands the selection stages whose
// names say the opposite of their class: a test pass declared structural is
// taken, a structural gate declared as tests is left, and a stage with no class
// is left. Only the class can produce that answer.
func TestCheckStagesFollowTheClassNotTheName(t *testing.T) {
	testsNamedStructurally := classed(ClassTests, stage("doc wiring"))
	structureNamedAsTests := classed(ClassStructure, stage("verify deps", "unit-changed"))
	unclassed := stage("rfc", "check")
	host := classed(ClassHost, stage("arch tier", "check"))
	population := slices.Concat(testsNamedStructurally, structureNamedAsTests, []Stage{unclassed}, host,
		classed(ClassStructure, stage("verify deps", "unit-changed")))

	got := structureStages(population)
	if len(got) != 1 {
		t.Fatalf("selected %d stages, want only the one declared ClassStructure, once: %v", len(got), got)
	}
	if got[0].Identity.Name != "verify deps/unit-changed" {
		t.Errorf("selected %q, want the stage declared ClassStructure", got[0].Identity.Name)
	}
}

// TestCheckStagesHoldOnlyStructure proves the real population holds every
// structural stage of the full and changed populations, the change set's lint
// among them, and no stage of another class.
func TestCheckStagesHoldOnlyStructure(t *testing.T) {
	check := CheckStages()
	if len(check) == 0 {
		t.Fatal("the push check population is empty")
	}
	names := make(map[string]bool, len(check))
	for _, current := range check {
		if current.Class != ClassStructure {
			t.Errorf("push check holds %q of class %s", current.Identity.Name, current.Class)
		}
		if names[current.Identity.Name] {
			t.Errorf("push check holds %q twice", current.Identity.Name)
		}
		names[current.Identity.Name] = true
	}
	for _, current := range slices.Concat(fullStages(), changedStages()) {
		if current.Class == ClassStructure && !names[current.Identity.Name] {
			t.Errorf("push check leaves out the structural stage %q", current.Identity.Name)
		}
		if current.Class != ClassStructure && names[current.Identity.Name] {
			t.Errorf("push check holds %q of class %s", current.Identity.Name, current.Class)
		}
	}
	lint := stage("go lint", "run", "changed").Identity.Name
	if !names[lint] {
		t.Errorf("push check does not lint the change set's packages (%s)", lint)
	}
}

// TestRunChecksReportsEveryStage runs a red, a stage that could not judge, an
// unregistered one and a pass, and proves every one ran, each verdict is its
// own, each log exists, and no verify record was written.
func TestRunChecksReportsEveryStage(t *testing.T) {
	root := t.TempDir()
	stages := classed(ClassStructure,
		stage("doc wiring"), stage("rfc", "check"), stage("arch tier", "check"), stage("deps", "check"))
	runner := func(_ context.Context, _ string, identity Identity) ActionResult {
		switch identity.Name {
		case "doc wiring":
			return ActionResult{Identity: identity, Registered: true, Completed: true, Code: 1,
				Output: "doc wiring: docs/x.md names a missing file\nfix: ./le doc wiring\n"}
		case "rfc/check":
			return ActionResult{Identity: identity, Registered: true, Completed: true, Code: 2,
				Output: "rfc check: no upstream\n"}
		case "arch tier/check":
			return ActionResult{Identity: identity}
		}
		return ActionResult{Identity: identity, Registered: true, Completed: true, Output: "ok\n"}
	}
	run := runChecks(context.Background(), root, stages, runner, Slot{}, fixedClock())

	if run.Interrupted || run.Broken != "" || len(run.Unreached) != 0 {
		t.Fatalf("the run stopped early: %+v", run)
	}
	want := []Verdict{VerdictRed, VerdictNotRun, VerdictNotRun, VerdictPass}
	if len(run.Stages) != len(want) {
		t.Fatalf("ran %d stages, want %d: a red must not stop the check", len(run.Stages), len(want))
	}
	for index, verdict := range want {
		if run.Stages[index].Verdict != verdict {
			t.Errorf("stage %q verdict %s, want %s", run.Stages[index].Identity.Name, run.Stages[index].Verdict, verdict)
		}
		log, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(run.Stages[index].Log)))
		if err != nil {
			t.Errorf("stage %q wrote no log: %v", run.Stages[index].Identity.Name, err)
			continue
		}
		if !strings.Contains(string(log), "verdict="+verdict.String()) {
			t.Errorf("stage %q log does not end with its verdict:\n%s", run.Stages[index].Identity.Name, log)
		}
	}
	if got := run.Stages[0].Tail; !slices.Equal(got, []string{"doc wiring: docs/x.md names a missing file", "fix: ./le doc wiring"}) {
		t.Errorf("red tail = %q, want the stage's own two lines", got)
	}
	if run.Stages[2].Reason == "" {
		t.Error("the unregistered stage carries no reason")
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(StatusPath))); !os.IsNotExist(err) {
		t.Errorf("a check run wrote the verify certificate %s (err %v)", StatusPath, err)
	}
}

// TestRunChecksStopsAtAnInterrupt proves an interrupt after the first stage
// starts no other one and names each of them unreached.
func TestRunChecksStopsAtAnInterrupt(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stages := classed(ClassStructure, stage("doc wiring"), stage("rfc", "check"), stage("deps", "check"))
	calls := 0
	runner := func(_ context.Context, _ string, identity Identity) ActionResult {
		calls++
		cancel()
		return ActionResult{Identity: identity, Registered: true, Completed: true}
	}
	run := runChecks(ctx, root, stages, runner, Slot{}, fixedClock())
	if calls != 1 {
		t.Fatalf("ran %d stages after the interrupt, want 1", calls)
	}
	if !run.Interrupted {
		t.Error("the run does not say an interrupt stopped it")
	}
	if len(run.Unreached) != 2 {
		t.Errorf("unreached = %v, want the two stages after the interrupt", run.Unreached)
	}
}

// TestOutputTailKeepsTheLastLinesWithText proves the tail skips blank lines and
// keeps the order the stage printed.
func TestOutputTailKeepsTheLastLinesWithText(t *testing.T) {
	got := outputTail("one\n\ntwo\nthree\n\n", 2)
	if !slices.Equal(got, []string{"two", "three"}) {
		t.Errorf("tail = %q, want two, three", got)
	}
	if got := outputTail("", 3); len(got) != 0 {
		t.Errorf("tail of nothing = %q, want none", got)
	}
}

func fixedClock() func() time.Time {
	return func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }
}
