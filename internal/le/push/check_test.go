// VALIDATES: `./le push check` answers one line per stage, every red with its
// own lines and rerun command, exit 0 clean, 1 red and 3 could not run, and
// records a clean or red verdict against the commit it judged.
// PREVENTS: a check that hides a red behind another, reads an unrunnable stage
// as clean, or records a verdict about a commit HEAD moved away from.
package push

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/job"
	pushrecord "github.com/ze-software/ze/internal/le/push/record"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
	verifyengine "github.com/ze-software/ze/internal/le/verify/engine"
)

const (
	headCommit  = "3333333333333333333333333333333333333333"
	otherCommit = "4444444444444444444444444444444444444444"
	anchorSHA   = "5555555555555555555555555555555555555555"
)

func identity(command string, args ...string) verifyengine.Identity {
	name := command
	if len(args) != 0 {
		name += "/" + strings.Join(args, "/")
	}
	return verifyengine.Identity{Name: name, Command: command, Args: args}
}

// fakeMachine answers a check with the given run and no real git, registry or
// gate. heads is the HEAD each call answers, in order; the last repeats.
func fakeMachine(run verifyengine.CheckRun, heads ...string) checking {
	calls := 0
	return checking{
		head: func(string) string {
			head := heads[min(calls, len(heads)-1)]
			calls++
			return head
		},
		dirty: func(string) (bool, error) { return false, nil },
		anchor: func(string) (repochanged.Anchor, error) {
			return repochanged.Anchor{Commit: anchorSHA, Upstream: "@{u}"}, nil
		},
		admit: func(context.Context, string) (*job.Ticket, error) {
			return &job.Ticket{Label: jobLabel, Kind: job.KindInside}, nil
		},
		run: func(context.Context, string, verifyengine.Slot) verifyengine.CheckRun { return run },
		now: func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) },
	}
}

func redRun() verifyengine.CheckRun {
	return verifyengine.CheckRun{LogDir: "tmp/push-check/check-1", Stages: []verifyengine.CheckStage{
		{Identity: identity("arch tier", "check"), Verdict: verifyengine.VerdictPass, Seconds: 1.5, Log: "tmp/push-check/check-1/01-arch-tier-check.log"},
		{Identity: identity("doc wiring"), Code: 1, Verdict: verifyengine.VerdictRed, Seconds: 9,
			Log: "tmp/push-check/check-1/02-doc-wiring.log", Tail: []string{"doc wiring: docs/x.md names a missing file"}},
		{Identity: identity("rfc", "check"), Code: 2, Verdict: verifyengine.VerdictNotRun,
			Reason: "exited 2: the gate could not judge its subject; its log says why", Log: "tmp/push-check/check-1/03-rfc-check.log"},
		{Identity: identity("go lint", "run", "changed"), Code: 1, Verdict: verifyengine.VerdictRed,
			Log: "tmp/push-check/check-1/04-go-lint-run-changed.log", Tail: []string{"x.go:3:1: unused (unused)"}},
	}}
}

func TestReportNamesEveryStageAndEachRed(t *testing.T) {
	root := t.TempDir()
	report := check(context.Background(), root, fakeMachine(redRun(), headCommit))
	if report.Code != codeRed {
		t.Fatalf("code %d, want %d: a red outranks a stage that could not run", report.Code, codeRed)
	}
	text := report.Text()
	for _, want := range []string{
		"push check of " + headCommit + " (working tree: clean), change set since " + anchorSHA + " (@{u})",
		"pass", "RED", "could not run",
		"result: 2 red, 1 could not run or not reached, 1 passed, of 4 stage(s)",
		"RED: doc wiring (exit 1)", "  | doc wiring: docs/x.md names a missing file", "./le doc wiring",
		"RED: go lint/run/changed (exit 1)", "  | x.go:3:1: unused (unused)", "./le go lint run changed",
		"could not run: rfc/check (exit 2): exited 2", "./le rfc check",
		"log: tmp/push-check/check-1/02-doc-wiring.log",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report does not hold %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "rerun it with:\n  ./le arch tier check") {
		t.Errorf("the report lists a passing stage among the reds:\n%s", text)
	}
	record, err := pushrecord.Read(root)
	if err != nil {
		t.Fatalf("a red run was not recorded: %v (%s)", err, report.Record)
	}
	if record.Commit() != headCommit || record.Verdict() != pushrecord.VerdictRed || record.Reds() != 2 {
		t.Errorf("record %+v, want red with 2 red stages at %s", record, headCommit)
	}
}

func TestExitCodes(t *testing.T) {
	clean := verifyengine.CheckRun{Stages: []verifyengine.CheckStage{
		{Identity: identity("doc wiring"), Verdict: verifyengine.VerdictPass},
	}}
	notRun := verifyengine.CheckRun{Stages: []verifyengine.CheckStage{
		{Identity: identity("doc wiring"), Verdict: verifyengine.VerdictPass},
		{Identity: identity("rfc", "check"), Code: 2, Verdict: verifyengine.VerdictNotRun, Reason: "no upstream"},
	}}
	interrupted := verifyengine.CheckRun{Interrupted: true,
		Stages:    []verifyengine.CheckStage{{Identity: identity("doc wiring"), Verdict: verifyengine.VerdictPass}},
		Unreached: []verifyengine.Identity{identity("rfc", "check")}}
	cases := []struct {
		name   string
		run    verifyengine.CheckRun
		code   int
		record bool
	}{
		{"clean", clean, codeClean, true},
		{"could not run", notRun, codeNotRun, false},
		{"interrupted", interrupted, codeNotRun, false},
		{"empty", verifyengine.CheckRun{}, codeNotRun, false},
	}
	for _, current := range cases {
		root := t.TempDir()
		report := check(context.Background(), root, fakeMachine(current.run, headCommit))
		if report.Code != current.code {
			t.Errorf("%s: code %d, want %d", current.name, report.Code, current.code)
		}
		_, err := pushrecord.Read(root)
		if current.record && err != nil {
			t.Errorf("%s: not recorded: %v (%s)", current.name, err, report.Record)
		}
		if !current.record && err == nil {
			t.Errorf("%s: recorded a run with no verdict", current.name)
		}
	}
}

func TestHeadThatMovedIsNotRecorded(t *testing.T) {
	root := t.TempDir()
	report := check(context.Background(), root, fakeMachine(redRun(), headCommit, otherCommit))
	if _, err := pushrecord.Read(root); err == nil {
		t.Fatal("a check whose HEAD moved during the run was recorded")
	}
	if !strings.Contains(report.Record, "HEAD moved from "+headCommit+" to "+otherCommit) {
		t.Errorf("record note %q does not say HEAD moved", report.Record)
	}
}

func TestNoAnchorCannotRun(t *testing.T) {
	machine := fakeMachine(redRun(), headCommit)
	machine.anchor = func(string) (repochanged.Anchor, error) { return repochanged.Anchor{}, repochanged.ErrNoUpstream }
	machine.run = func(context.Context, string, verifyengine.Slot) verifyengine.CheckRun {
		t.Fatal("a check with no change set ran its stages")
		return verifyengine.CheckRun{}
	}
	report := check(context.Background(), t.TempDir(), machine)
	if report.Code != codeNotRun {
		t.Errorf("code %d, want %d", report.Code, codeNotRun)
	}
	if !strings.Contains(report.Problem, "git branch --set-upstream-to=origin/<branch>") {
		t.Errorf("problem %q names no fix", report.Problem)
	}
}

func TestDirtyTreeIsRecordedAsSuch(t *testing.T) {
	root := t.TempDir()
	machine := fakeMachine(verifyengine.CheckRun{Stages: []verifyengine.CheckStage{
		{Identity: identity("doc wiring"), Verdict: verifyengine.VerdictPass},
	}}, headCommit)
	machine.dirty = func(string) (bool, error) { return true, nil }
	check(context.Background(), root, machine)
	record, err := pushrecord.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	if record.Clean() {
		t.Error("a check over uncommitted changes was recorded as over a clean tree")
	}
	machine.dirty = func(string) (bool, error) { return false, errors.New("git status failed") }
	unknown := t.TempDir()
	report := check(context.Background(), unknown, machine)
	if _, err := pushrecord.Read(unknown); err == nil {
		t.Errorf("a check that could not read the working tree was recorded (%s)", report.Record)
	}
}
