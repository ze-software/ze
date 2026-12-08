// VALIDATES: AC-3 through AC-10 -- RunSelftest drives the zetest-only
// fakecrash plugin through every failure class and clean mode in both
// in-daemon and separate-process modes, confirming each fault goes red and
// clean mode passes.
// PREVENTS: a smoke harness that fails to catch panics, recovered panics,
// unstarted plugins, data races, config refusals, mid-hold exits, or unclean
// shutdowns, or that fails unconditionally.
package testsmoke

import (
	"context"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

func TestSmokeSelftestEveryModeRed(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	report, err := RunSelftest(context.Background(), root)
	if err != nil {
		t.Fatalf("RunSelftest returned error: %v", err)
	}
	if !report.Passed {
		t.Fatalf("RunSelftest.Passed = false, want true:\n%s", report.Text())
	}
	if report.ExitCode() != 0 {
		t.Fatalf("RunSelftest.ExitCode() = %d, want 0", report.ExitCode())
	}

	wantFailureModes := []string{
		"mode-a",
		"mode-b",
		"mode-c",
		"mode-d",
		"refuse",
		"mid-hold-exit",
		"unclean-stop",
	}
	seenFailure := make(map[string]bool, len(wantFailureModes)*2)
	seenClean := make(map[string]bool, 2)

	for _, c := range report.Cases {
		if c.Mode == "clean" {
			if !c.Passed {
				t.Errorf("clean mode (%s) did not pass: %s", c.ProcessMode, c.Detail)
			}
			seenClean[c.ProcessMode] = true
			continue
		}
		if !c.Discriminated {
			t.Errorf("failure mode %q (%s) was not discriminated: %s", c.Mode, c.ProcessMode, c.Detail)
		}
		seenFailure[c.Mode+":"+c.ProcessMode] = true
	}

	for _, mode := range wantFailureModes {
		for _, procMode := range []string{ProcessModeInternal, ProcessModeExternal} {
			if !seenFailure[mode+":"+procMode] {
				t.Errorf("selftest report missing failure mode %q (%s)", mode, procMode)
			}
		}
	}
	for _, procMode := range []string{ProcessModeInternal, ProcessModeExternal} {
		if !seenClean[procMode] {
			t.Errorf("selftest report missing clean case for process mode %q", procMode)
		}
	}
}
