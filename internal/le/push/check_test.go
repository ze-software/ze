// VALIDATES: `./le push check` answers one line per stage, every red with its
// own lines and rerun command, exit 0 clean, 1 red and 3 could not run, and
// records a clean or red verdict against the commit it started on.
// PREVENTS: a check that hides a red behind another, reads an unrunnable stage
// as clean, loses its verdict because HEAD moved, or claims to have judged the
// commit HEAD moved to.
package push

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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

// TestHeadThatMovedIsRecordedAgainstTheStart proves the verdict of a run HEAD
// moved under is kept, about the commit it started on and never the new HEAD,
// and that the report names both commits and what the stages may have read.
func TestHeadThatMovedIsRecordedAgainstTheStart(t *testing.T) {
	root := t.TempDir()
	// HEAD is read before the queue, once the slot is held, and at the end.
	report := check(context.Background(), root, fakeMachine(redRun(), headCommit, headCommit, otherCommit))
	record, err := pushrecord.Read(root)
	if err != nil {
		t.Fatalf("a check whose HEAD moved during the run was not recorded: %v (%s)", err, report.Record)
	}
	if record.Commit() != headCommit || record.EndCommit() != otherCommit {
		t.Errorf("recorded start %s and end %s, want %s and %s",
			record.Commit(), record.EndCommit(), headCommit, otherCommit)
	}
	if record.Verdict() != pushrecord.VerdictRed || record.Reds() != 2 {
		t.Errorf("record %+v, want red with 2 red stages", record)
	}
	if report.Commit != headCommit {
		t.Errorf("the report is of %s, want the start commit %s", report.Commit, headCommit)
	}
	for _, want := range []string{
		"against " + headCommit + ", the commit the check started on",
		"HEAD moved from " + headCommit + " to " + otherCommit,
		"may have read content that is not in " + headCommit,
		"no check has judged " + otherCommit,
		"push-check=NOT RUN on 444444444444",
	} {
		if !strings.Contains(report.Record, want) {
			t.Errorf("record note %q does not hold %q", report.Record, want)
		}
	}
}

// TestHeadThatMovedInTheQueueIsTheStart proves the commit a check starts on is
// the one HEAD names once its slot is held, not the one it queued behind.
func TestHeadThatMovedInTheQueueIsTheStart(t *testing.T) {
	root := t.TempDir()
	report := check(context.Background(), root, fakeMachine(redRun(), headCommit, otherCommit))
	record, err := pushrecord.Read(root)
	if err != nil {
		t.Fatalf("not recorded: %v (%s)", err, report.Record)
	}
	if record.Commit() != otherCommit || record.EndCommit() != otherCommit {
		t.Errorf("recorded start %s and end %s, want %s for both", record.Commit(), record.EndCommit(), otherCommit)
	}
	if strings.Contains(report.Record, "HEAD moved") {
		t.Errorf("record note %q says HEAD moved during a run it did not move under", report.Record)
	}
}

// TestUnreadableEndHeadIsNotRecorded proves a run that cannot say where HEAD
// ended writes no record, rather than one that says HEAD stayed or moved.
func TestUnreadableEndHeadIsNotRecorded(t *testing.T) {
	root := t.TempDir()
	report := check(context.Background(), root, fakeMachine(redRun(), headCommit, headCommit, job.Unknown))
	if _, err := pushrecord.Read(root); err == nil {
		t.Fatal("a check that could not read HEAD at its end was recorded")
	}
	if !strings.Contains(report.Record, "whether HEAD moved during the check could not be read") {
		t.Errorf("record note %q does not say HEAD could not be read", report.Record)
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

// TestAnOlderCheckKeepsTheNewerVerdict proves a check HEAD moved under does not
// replace the verdict of a check that started on a commit that landed while it
// ran, whether HEAD ended on that commit or past it, and does replace a verdict
// about an older or unrelated commit.
func TestAnOlderCheckKeepsTheNewerVerdict(t *testing.T) {
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	tree := fixtureGit(t, root, "write-tree")
	older := fixtureGit(t, root, "commit-tree", tree, "-m", "older")
	start := fixtureGit(t, root, "commit-tree", tree, "-p", older, "-m", "start")
	landed := fixtureGit(t, root, "commit-tree", tree, "-p", start, "-m", "landed")
	last := fixtureGit(t, root, "commit-tree", tree, "-p", landed, "-m", "last")
	clean := verifyengine.CheckRun{Stages: []verifyengine.CheckStage{
		{Identity: identity("doc wiring"), Verdict: verifyengine.VerdictPass},
	}}
	cases := []struct {
		name     string
		recorded string
		end      string
		kept     bool
	}{
		{"about the commit HEAD ended on", landed, landed, true},
		{"about a commit between the two", landed, last, true},
		{"about an older commit", older, landed, false},
		{"about a commit the repository does not hold", otherCommit, landed, false},
	}
	for _, current := range cases {
		existing, err := pushrecord.New(current.recorded, current.recorded, true, pushrecord.VerdictRed, 5, 3, 0, time.Now())
		if err != nil {
			t.Fatalf("%s: %v", current.name, err)
		}
		if err := pushrecord.Write(root, existing); err != nil {
			t.Fatalf("%s: %v", current.name, err)
		}
		report := check(context.Background(), root, fakeMachine(clean, start, start, current.end))
		after, err := pushrecord.Read(root)
		if err != nil {
			t.Fatalf("%s: %v", current.name, err)
		}
		if !current.kept {
			if after.Commit() != start || after.Verdict() != pushrecord.VerdictClean {
				t.Errorf("%s: record %+v, want this check's clean verdict on %s (%s)", current.name, after, start, report.Record)
			}
			continue
		}
		if after.Text() != existing.Text() {
			t.Errorf("%s: the newer record became\n%s\nwant\n%s", current.name, after.Text(), existing.Text())
		}
		for _, want := range []string{
			"not written: HEAD moved from " + start + " to " + current.end,
			"a check that started on " + landed, "RED", "3 stage(s)", pushrecord.Command,
		} {
			if !strings.Contains(report.Record, want) {
				t.Errorf("%s: record note %q does not hold %q", current.name, report.Record, want)
			}
		}
		if strings.Contains(report.Record, "no check has judged") {
			t.Errorf("%s: record note %q denies the newer verdict", current.name, report.Record)
		}
	}
}

// TestASharedCheckNamesNoCommit proves a check that waited and then shared
// another one's verdict does not answer the commit it queued on as the one that
// was judged, and still answers the shared verdict and log.
func TestASharedCheckNamesNoCommit(t *testing.T) {
	machine := fakeMachine(redRun(), headCommit)
	machine.admit = func(context.Context, string) (*job.Ticket, error) {
		return &job.Ticket{Label: jobLabel, Kind: job.KindAttached, Code: codeRed, Log: "tmp/jobs/shared.log"}, nil
	}
	report := check(context.Background(), t.TempDir(), machine)
	if report.Commit != "" || report.WorkingTree != "" || report.Anchor != "" || report.Upstream != "" {
		t.Errorf("a shared check answered what it queued on: %+v", report)
	}
	if report.Code != codeRed || report.Attached != "tmp/jobs/shared.log" {
		t.Errorf("code %d and log %q, want the shared check's %d and tmp/jobs/shared.log", report.Code, report.Attached, codeRed)
	}
}

// TestAStartLostInTheQueueReleasesTheSlot proves a change set that lost its
// start while the check waited ends the check with its fix, runs no stage and
// gives the slot back to the real job registry.
func TestAStartLostInTheQueueReleasesTheSlot(t *testing.T) {
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	tree := fixtureGit(t, root, "write-tree")
	fixtureGit(t, root, "update-ref", "HEAD", fixtureGit(t, root, "commit-tree", tree, "-m", "start"))
	// The test may itself run inside an admitted job, whose slot it would share.
	restore, err := job.NameParent("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := restore(); err != nil {
			t.Error(err)
		}
	})

	var ticket *job.Ticket
	entry := ""
	machine := fakeMachine(redRun(), headCommit)
	machine.admit = func(ctx context.Context, root string) (*job.Ticket, error) {
		admission, err := job.NewIn(root)
		if err != nil {
			return nil, err
		}
		ticket, err = admission.AdmitContext(ctx, jobLabel, []string{"le", area, "check"})
		if err != nil {
			return nil, err
		}
		entry = filepath.Join(root, filepath.FromSlash(ticket.Entry))
		return ticket, nil
	}
	machine.anchor = func(string) (repochanged.Anchor, error) {
		if ticket == nil {
			return repochanged.Anchor{Commit: anchorSHA, Upstream: "@{u}"}, nil
		}
		if ticket.Kind != job.KindClaimed {
			t.Errorf("the start was read again with ticket kind %v, want the slot held", ticket.Kind)
		}
		if _, err := os.Stat(entry); err != nil {
			t.Errorf("the held slot has no registry entry: %v", err)
		}
		return repochanged.Anchor{}, repochanged.ErrNoUpstream
	}
	machine.run = func(context.Context, string, verifyengine.Slot) verifyengine.CheckRun {
		t.Error("a check whose change set lost its start ran its stages")
		return verifyengine.CheckRun{}
	}

	report := check(t.Context(), root, machine)
	if ticket == nil {
		t.Fatalf("the check was never admitted: %s", report.Problem)
	}
	if report.Code != codeNotRun {
		t.Errorf("code %d, want %d", report.Code, codeNotRun)
	}
	if !strings.Contains(report.Problem, "git branch --set-upstream-to=origin/<branch>") {
		t.Errorf("problem %q names no fix", report.Problem)
	}
	if _, err := os.Stat(entry); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the slot's registry entry %s is still there after the check ended: %v", entry, err)
	}
}

// fixtureGit runs one git command in a fixture repository and answers its
// trimmed output, with an author of its own so the runner needs none.
func fixtureGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // fixed fixture commands
	command.Dir = root
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}
