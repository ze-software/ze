// Design: docs/architecture/testing/smoke-run.md -- what a stopped run reports
package testsmoke

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: a case whose run was stopped before it started reports NOT RUN with
// the stop, and a skip decided from the registration stays a skip.
// PREVENTS: a killed run that reports every plugin it never reached as a
// failure of that plugin (111 of the 129 failures of one CI run).
func TestStoppedRunNamesItsUnstartedCasesNotRun(t *testing.T) {
	fixturePath := filepath.Join(t.TempDir(), fixtureFile)
	fixture := "cmd=background:seq=1:exec=ze start running.conf:ready=Ze running.\n"
	if err := os.WriteFile(fixturePath, []byte(fixture), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	ctx, stop := context.WithCancelCause(t.Context())
	stop(errors.New("terminated by the suite budget"))

	spec := CaseSpec{Plugin: PluginEntry{Name: "example"}, FixturePath: fixturePath, ProcessMode: ProcessModeExternal}
	got := RunCase(ctx, spec, CaseOptions{})
	if got.Status != CaseNotRun {
		t.Fatalf("status = %s (%s), want %s", got.Status, got.Verdict.Detail, CaseNotRun)
	}
	if !strings.Contains(got.SkipReason, "terminated by the suite budget") {
		t.Errorf("reason = %q, want the cause of the stop", got.SkipReason)
	}

	spec.Plugin.RunsInProcessOnly = true
	if got := RunCase(ctx, spec, CaseOptions{}); got.Status != CaseSkipped {
		t.Errorf("an in-process-only plugin reports %s in a stopped run, want %s", got.Status, CaseSkipped)
	}
}

// VALIDATES: a run with a case that never ran does not pass, counts it apart
// from the failures, and prints it.
// PREVENTS: a stopped run that exits 0 because nothing it reached had failed.
func TestStoppedRunDoesNotPass(t *testing.T) {
	report := RunReport{SelectedPlugins: []string{"a", "b"}, Cases: []CaseResult{
		{Plugin: "a", ProcessMode: ProcessModeInternal, Status: CasePassed},
		notRunResult(CaseResult{Plugin: "b", ProcessMode: ProcessModeInternal}, context.Canceled),
	}}
	tallyRunReport(&report)
	if report.Passed {
		t.Error("the report passed with a case that never ran")
	}
	if report.FailedCount != 0 {
		t.Errorf("failed = %d, want 0", report.FailedCount)
	}
	if report.NotRunCount != 1 {
		t.Errorf("not run = %d, want 1", report.NotRunCount)
	}
	text := report.Text()
	for _, want := range []string{
		"1 passed, 0 failed, 0 skipped, 1 not run)",
		"[NOT RUN] b (internal): the run was stopped before this case started: context canceled",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
}

// VALIDATES: a failure of a case that ran when the run was stopped names the
// stop first and keeps its class and detail, and a run nobody stopped changes
// no failure.
// PREVENTS: a kill read as a defect of the plugin it interrupted, and a crash
// hidden behind the kill.
func TestStopIsNamedOnTheCaseItInterrupted(t *testing.T) {
	failed := CaseResult{Status: CaseFailed, Verdict: CaseVerdict{Class: FailureCrashSignature, Detail: "panic: boom"}}

	untouched := failed
	blameStoppedRun(t.Context(), &untouched)
	if untouched.Verdict.Detail != "panic: boom" {
		t.Errorf("a run nobody stopped rewrote the detail to %q", untouched.Verdict.Detail)
	}

	ctx, stop := context.WithCancel(t.Context())
	stop()
	blameStoppedRun(ctx, &failed)
	if want := "the run was stopped while this case ran (context canceled): panic: boom"; failed.Verdict.Detail != want {
		t.Errorf("detail = %q, want %q", failed.Verdict.Detail, want)
	}
	if failed.Verdict.Class != FailureCrashSignature {
		t.Errorf("class = %s, want %s", failed.Verdict.Class, FailureCrashSignature)
	}
}

// VALIDATES: a stopped query names the stop before what the command had
// printed, and a command that failed by itself names its exit and its output.
// PREVENTS: partial stdout printed in place of the cause, which read as the
// answer of the plugin under test.
func TestSubsystemQueryFailureNamesTheCause(t *testing.T) {
	exit := errors.New("exit status 1")
	for _, tt := range []struct {
		name           string
		stopped        error
		stderr, stdout string
		want           string
	}{
		{"stopped", context.Canceled, "", "partial\n", "the query was stopped before it answered: context canceled; stdout: partial"},
		{"failed with stderr", nil, "error: refused\n", "", "exit status 1; stderr: error: refused"},
		{"failed silently", nil, "", "", "exit status 1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := subsystemQueryFailure(tt.stopped, exit, tt.stderr, tt.stdout).Error(); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
