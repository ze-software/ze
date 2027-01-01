// VALIDATES: the native pre-commit orchestrator preserves the complete ordered
// stage population, structured results, logs, status, failure propagation, and
// interruption semantics of the current producer.
// PREVENTS: a missing registration or empty injected answer certifying a commit.
package verifyengine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFullStagesMatchesNativeActionPopulation(t *testing.T) {
	want := []string{
		"go lint/run",
		"go staticcheck/check/part/1/of/6",
		"go staticcheck/check/part/2/of/6",
		"go staticcheck/check/part/3/of/6",
		"go staticcheck/check/part/4/of/6",
		"go staticcheck/check/part/5/of/6",
		"go staticcheck/check/part/6/of/6",
		"verify deps/unit-cached/part/1/of/2", "verify deps/unit-cached/part/2/of/2",
		"verify deps/unit-race-changed/part/1/of/3", "verify deps/unit-race-changed/part/2/of/3",
		"verify deps/unit-race-changed/part/3/of/3", "test functional/gating",
		"arch tier/check", "rfc/check", "arch iface-resolution", "arch name-resolution/check", "arch exposed-surface/check",
		"arch metric-form/check",
		"plugin boundary/check", "config coercion/check", "deps/check", "arch fs-persistence/check",
		"cli stdio/check", "config ports/check", "go version-pin/check", "go patch-stamps/check", "config claims",
		"test sensitivity/check", "cli grammar/check",
		"repo compiles/check", "doc wiring",
		"doc check/all", "doc check/links", "doc check/retired-commands", "doc check/retired-selector-values", "repo/check/tree",
		"plugin imports/check", "plugin gated-table/check", "plugin coupling/check", "plugin declarations/check", "plugin registration-sites/check", "arch enumeration/check",
		"arch compound-guard/check", "arch refuse-by-default/check",
		"arch error-wrap/check", "arch operator-error/check",
		"yang glue/check", "yang duplicates/check", "repo feature-tags/check",
		"doc check/templ-output", "web vendor/check", "web assets/check",
		"doc index/check", "ai rules/check/render",
		"ai rules/check/condensed", "ai rules/check/metadata", "repo arch-map/check",
		"test health/check", "site facts/check", "site history/check",
		"web htmx/check", "verify deps/evidence-vet", "ai hooks/unit",
		"verify deps/vulnerability", "test functional/fleet-web", "test functional/exabgp", "verify deps/alloc",
		"test unit/pkg/vendor-patches",
	}
	stages := fullStages()
	if len(stages) != len(want) {
		t.Fatalf("full stage population = %d, want %d", len(stages), len(want))
	}
	seen := make(map[string]bool, len(stages))
	for index, current := range stages {
		if current.Identity.Name != want[index] {
			t.Errorf("stage %d = %q, want %q", index, current.Identity.Name, want[index])
		}
		if seen[current.Identity.Name] {
			t.Errorf("stage %q appears twice", current.Identity.Name)
		}
		seen[current.Identity.Name] = true
		derived := stage(current.Identity.Command, current.Identity.Args...).Identity
		if !reflect.DeepEqual(current.Identity, derived) {
			t.Errorf("%s identity = %#v, want %#v", current.Identity.Name, current.Identity, derived)
		}
	}
}

func TestEveryActionStageCarriesExplicitArgsOrIsBare(t *testing.T) {
	bare := map[string]bool{
		"arch iface-resolution": true,
		"config claims":         true,
		"doc wiring":            true,
	}
	for _, current := range fullStages() {
		if len(current.Identity.Args) != 0 || bare[current.Identity.Name] {
			continue
		}
		t.Errorf("%s names action root %q without explicit args",
			current.Identity.Name, current.Identity.Command)
	}
}

func TestRunCallsEveryRegisteredActionInOrderAndWritesStatus(t *testing.T) {
	root := t.TempDir()
	var called []Identity
	runner := func(_ context.Context, gotRoot string, identity Identity) ActionResult {
		if gotRoot != root {
			t.Fatalf("runner root = %q, want %q", gotRoot, root)
		}
		called = append(called, identity)
		return ActionResult{Identity: identity, Registered: true, Completed: true, Output: "native answer"}
	}

	report := run(context.Background(), root, "0123456789abcdef", runner, func() time.Time {
		return time.Date(2026, 8, 27, 10, 11, 12, 0, time.UTC)
	})

	if report.Code != 0 || !report.Completed || report.Failure != nil {
		t.Fatalf("report = %#v", report)
	}
	want := fullStages()
	if len(called) != len(want) {
		t.Fatalf("called %d stages, want %d", len(called), len(want))
	}
	for index := range want {
		if !reflect.DeepEqual(called[index], want[index].Identity) {
			t.Fatalf("call %d = %#v, want %#v", index, called[index], want[index].Identity)
		}
	}
	status, err := os.ReadFile(filepath.Join(root, "tmp", "ze-verify.status"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"exit=0", "mode=full", "git_sha=0123456789abcdef"} {
		if !strings.Contains(string(status), line) {
			t.Errorf("status lacks %q: %s", line, status)
		}
	}
}

func TestRunCertificateRecordsSkippedSuitesAsPartialEvidence(t *testing.T) {
	t.Setenv("ZE_SKIP_SUITES", "firewall,web")
	root := t.TempDir()
	runner := func(_ context.Context, _ string, identity Identity) ActionResult {
		return ActionResult{Identity: identity, Registered: true, Completed: true}
	}
	report := RunMode(context.Background(), root, "abc", Mode, Plan{}, runner, Slot{})
	if report.Code != 0 || !report.Completed {
		t.Fatalf("run report = %#v", report)
	}
	certificate, err := ReadCertificate(root)
	if err != nil {
		t.Fatal(err)
	}
	if certificate.Skipped != "firewall,web" {
		t.Fatalf("certificate skipped = %q", certificate.Skipped)
	}
	freshness := CheckCertificate(root, nil)
	if freshness.Fresh || !strings.Contains(freshness.Reason, "skipped suites (firewall,web)") {
		t.Fatalf("partial certificate freshness = %#v", freshness)
	}
}

func TestAStageFailureIsStructuredLoggedAndDoesNotHideLaterStages(t *testing.T) {
	root := t.TempDir()
	var calls int
	runner := func(_ context.Context, _ string, identity Identity) ActionResult {
		calls++
		result := ActionResult{Identity: identity, Registered: true, Completed: true, Output: "output from " + identity.Name}
		if calls == 2 {
			result.Code = 37
		}
		return result
	}

	report := RunMode(context.Background(), root, "abc", Mode, Plan{}, runner, Slot{})
	if report.Code != 1 || calls != len(fullStages()) {
		t.Fatalf("code=%d calls=%d, want code 1 and %d calls", report.Code, calls, len(fullStages()))
	}
	failed := report.Stages[1]
	if failed.Code != 37 || failed.Failure == nil || failed.Failure.Kind != "stage-failed" {
		t.Fatalf("failed stage = %#v", failed)
	}
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(failed.Log)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "output from "+failed.Identity.Name) {
		t.Fatalf("stage log did not preserve runner output: %s", content)
	}
	if !strings.Contains(string(content), "Command: go staticcheck check part 1 of 6") {
		t.Fatalf("stage log omitted native action args: %s", content)
	}
}

func TestEmptyAndUnregisteredAnswersFailClosed(t *testing.T) {
	for _, test := range []struct {
		name string
		run  ActionRunner
		kind string
	}{
		{name: "nil runner", run: nil, kind: "unregistered"},
		{name: "zero result", run: func(context.Context, string, Identity) ActionResult { return ActionResult{} }, kind: "unregistered"},
		{name: "registered without result", run: func(_ context.Context, _ string, identity Identity) ActionResult {
			return ActionResult{Identity: identity, Registered: true}
		}, kind: "empty-result"},
		{name: "missing action args", run: func(_ context.Context, _ string, identity Identity) ActionResult {
			identity.Args = nil
			return ActionResult{Identity: identity, Registered: true, Completed: true}
		}, kind: "identity-mismatch"},
		{name: "wrong action args", run: func(_ context.Context, _ string, identity Identity) ActionResult {
			identity.Args = append([]string{}, identity.Args...)
			identity.Args = append(identity.Args, "wrong-action")
			return ActionResult{Identity: identity, Registered: true, Completed: true}
		}, kind: "identity-mismatch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			report := RunMode(context.Background(), t.TempDir(), "abc", Mode, Plan{}, test.run, Slot{})
			if report.Code != 2 || report.Completed || len(report.Stages) != 1 {
				t.Fatalf("report = %#v", report)
			}
			if report.Failure == nil || report.Failure.Kind != test.kind {
				t.Fatalf("failure = %#v, want kind %q", report.Failure, test.kind)
			}
		})
	}
}

func TestInterruptionStopsBeforeTheNextStageAndRecordsStatus(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	runner := func(_ context.Context, _ string, identity Identity) ActionResult {
		calls++
		cancel()
		return ActionResult{Identity: identity, Registered: true, Completed: true}
	}

	report := RunMode(ctx, root, "abc", Mode, Plan{}, runner, Slot{})
	if report.Code != Interrupted || report.Completed || calls != 1 {
		t.Fatalf("report=%#v calls=%d", report, calls)
	}
	if report.Failure == nil || report.Failure.Kind != "interrupted" {
		t.Fatalf("failure = %#v", report.Failure)
	}
	status, err := os.ReadFile(filepath.Join(root, "tmp", "ze-verify.status"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(status), "exit=130") {
		t.Fatalf("interrupted status = %s", status)
	}
}

// TestRunnerRefusalReachesTheReport proves a runner's own refusal of a stage
// (a stage process killed by a signal) is what the report carries, rather than
// the engine's generic empty-result. Method: a runner answers that refusal.
func TestRunnerRefusalReachesTheReport(t *testing.T) {
	runner := func(_ context.Context, _ string, identity Identity) ActionResult {
		return ActionResult{Identity: identity, Registered: true, Code: 2,
			Failure: &Failure{Kind: "killed", Stage: identity.Name, Message: "signal: killed"}}
	}
	report := RunMode(context.Background(), t.TempDir(), "abc", Mode, Plan{}, runner, Slot{})
	if report.Code != 2 || report.Completed || len(report.Stages) != 1 {
		t.Fatalf("report = %#v", report)
	}
	if report.Failure == nil || report.Failure.Kind != "killed" {
		t.Fatalf("failure = %#v, want kind killed", report.Failure)
	}
}

func TestFleetWebStageInPopulationsAndScoped(t *testing.T) {
	const wantName = "test functional/fleet-web"
	for _, mode := range []string{Mode, FastMode, ChangedMode} {
		idx := slices.IndexFunc(StagesForMode(mode), func(one Stage) bool {
			return one.Identity.Name == wantName
		})
		if idx < 0 {
			t.Fatalf("%s missing from %s population", wantName, mode)
		}
		st := StagesForMode(mode)[idx]
		if st.Class != ClassTests {
			t.Fatalf("%s in %s has class %s, want tests", wantName, mode, st.Class)
		}
		if st.Whole {
			t.Fatalf("%s in %s must not claim Whole (it reads the change scope)", wantName, mode)
		}
	}
	for _, mode := range []string{FastMode, ChangedMode} {
		part, err := JudgesInPart(mode, wantName)
		if err != nil {
			t.Fatalf("JudgesInPart(%s, %s): %v", mode, wantName, err)
		}
		if !part {
			t.Fatalf("JudgesInPart(%s, %s) = false, want true", mode, wantName)
		}
	}
}

// TestInterruptionDuringAStageAnswersInterrupted proves an interrupt that
// lands while a stage runs ends the run as interrupted (130), whether the
// run's context saw it or only the stage did. Method: the runner refuses the
// stage as interrupted, once with the context canceled and once without.
func TestInterruptionDuringAStageAnswersInterrupted(t *testing.T) {
	for _, cancelRun := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		runner := func(_ context.Context, _ string, identity Identity) ActionResult {
			calls++
			if cancelRun {
				cancel()
			}
			return ActionResult{Identity: identity, Registered: true, Code: Interrupted,
				Failure: &Failure{Kind: "interrupted", Stage: identity.Name, Message: "interrupted"}}
		}
		report := RunMode(ctx, t.TempDir(), "abc", Mode, Plan{}, runner, Slot{})
		cancel()
		if report.Code != Interrupted || report.Completed || calls != 1 {
			t.Fatalf("cancelRun=%v report=%#v calls=%d", cancelRun, report, calls)
		}
		if report.Failure == nil || report.Failure.Kind != "interrupted" {
			t.Fatalf("cancelRun=%v failure = %#v", cancelRun, report.Failure)
		}
	}
}

// TestCrashedStageIsARedStageAndTheRunContinues proves a stage whose process
// crashed reads as a failed stage, never as unjudged or a broken run, and does
// not hide the stages after it. Method: the second stage answers crashed.
func TestCrashedStageIsARedStageAndTheRunContinues(t *testing.T) {
	calls := 0
	runner := func(_ context.Context, _ string, identity Identity) ActionResult {
		calls++
		if calls == 2 {
			return ActionResult{Identity: identity, Registered: true, Completed: true, Code: 1,
				Failure: &Failure{Kind: "crashed", Stage: identity.Name, Message: "panic"}}
		}
		return ActionResult{Identity: identity, Registered: true, Completed: true}
	}
	report := RunMode(context.Background(), t.TempDir(), "abc", Mode, Plan{}, runner, Slot{})
	if report.Code != 1 || calls != len(fullStages()) {
		t.Fatalf("code=%d calls=%d, want code 1 and %d calls", report.Code, calls, len(fullStages()))
	}
	if crashed := report.Stages[1]; crashed.Failure == nil || crashed.Failure.Kind != "crashed" {
		t.Fatalf("crashed stage = %#v", crashed)
	}
}
