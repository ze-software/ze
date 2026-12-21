// Design: docs/contributing/committing.md -- the push check, run before a push
// Detail: report.go -- the answer it prints and the record it leaves
//
// Package push holds `./le push check`: the stages of CI's verify that judge
// structure or text and finish in minutes, run in this checkout over the change
// set the next push publishes plus the uncommitted work, so a red is met before
// `git push` rather than after it.
package push

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/job"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	pushrecord "github.com/ze-software/ze/internal/le/push/record"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
	verifydispatch "github.com/ze-software/ze/internal/le/verify/dispatch"
	verifyengine "github.com/ze-software/ze/internal/le/verify/engine"
)

// jobLabel is the name a push check claims in the shared job registry, so it
// queues behind the machine's other heavy work and a second check of the same
// tree takes the running one's verdict.
const jobLabel = "push-check"

// gitDeadline bounds each git query the check makes around its stages.
const gitDeadline = 30 * time.Second

// The exit codes, in le's vocabulary: 0 nothing red, 1 a stage judged the
// change and found it wrong, 3 the check could not reach a verdict.
const (
	codeClean  = 0
	codeRed    = 1
	codeNotRun = 3
)

// checking is what one check needs from the machine, so a test can run the
// whole action with no real gate, git or job registry.
type checking struct {
	head   func(root string) string
	dirty  func(root string) (bool, error)
	anchor func(root string) (repochanged.Anchor, error)
	admit  func(ctx context.Context, root string) (*job.Ticket, error)
	run    func(ctx context.Context, root string, slot verifyengine.Slot) verifyengine.CheckRun
	now    func() time.Time
}

// machine is the real one.
func machine() checking {
	return checking{
		head:   job.Head,
		dirty:  dirtyTree,
		anchor: func(root string) (repochanged.Anchor, error) { return repochanged.ResolveAnchor(root, gitQuery) },
		admit: func(ctx context.Context, root string) (*job.Ticket, error) {
			admission, err := job.NewIn(root)
			if err != nil {
				return nil, err
			}
			return admission.AdmitContext(ctx, jobLabel, []string{"le", area, "check"})
		},
		run: func(ctx context.Context, root string, slot verifyengine.Slot) verifyengine.CheckRun {
			return verifyengine.RunChecks(ctx, root, verifydispatch.RunAction, slot)
		},
		now: time.Now,
	}
}

// answerCheck is `./le push check`.
func answerCheck() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.New(
			"push check: the Ze checkout could not be found ("+oneLine(err.Error())+")",
			"so there is no change set to check",
			"cd to the Ze checkout, then run "+pushrecord.Command,
		))
		return nil, codeNotRun
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, failure := checkAnswer(ctx, root, machine())
	if failure != nil {
		leaction.ReportError(failure)
		return nil, report.Code
	}
	return &report, report.Code
}

// notRun ends report with the operator error that says why the check reached
// no verdict: its exit code, its rendered Problem and the error itself.
func notRun(report Report, failure *opererr.Error) Report {
	report.Code = codeNotRun
	report.Problem = failure.Error()
	report.failure = failure
	return report
}

// checkAnswer runs check and answers, beside its report, the operator error
// that says why it reached no verdict, or nil when it reached one.
func checkAnswer(ctx context.Context, root string, with checking) (Report, *opererr.Error) {
	report := check(ctx, root, with)
	return report, report.failure
}

// begin reads what a check starts on: HEAD, the working tree and where the
// change set starts. A report that carries a failure started on nothing.
func begin(root string, with checking) (Report, recordFacts) {
	facts := recordFacts{with: with}
	head := with.head(root)
	if head == job.Unknown {
		return notRun(Report{}, opererr.New(
			"push check: git named no HEAD commit in "+root,
			"so there is no change set to check: the checkout has no commit yet, or git could not read it",
			"run git -C "+root+" rev-parse HEAD to see the cause, then run "+pushrecord.Command,
		)), facts
	}
	report := Report{Commit: head}
	facts.dirtyBefore, facts.dirtyErr = with.dirty(root)
	report.WorkingTree = treeState(facts.dirtyBefore, facts.dirtyErr)
	anchor, err := with.anchor(root)
	if err != nil {
		return notRun(report, opererr.New(
			"push check: the change set has no start ("+oneLine(err.Error())+")",
			"so no stage can be scoped to it",
			"git branch --set-upstream-to=origin/<branch>",
		)), facts
	}
	report.Anchor = anchor.Commit
	report.Upstream = anchor.Upstream
	return report, facts
}

// check runs the push check at root and records its verdict.
func check(ctx context.Context, root string, with checking) Report {
	report, _ := begin(root, with)
	if report.failure != nil {
		return report
	}
	ticket, err := with.admit(ctx, root)
	if err != nil {
		return notRun(report, opererr.New(
			"push check: the job registry did not admit the check ("+oneLine(err.Error())+")",
			"so no stage ran; ./le job list shows what holds the machine",
			pushrecord.Command,
		))
	}
	if ticket.Kind == job.KindAttached {
		// What was read above is where this check queued, not what the shared
		// one started on, so the answer names no commit and no change set.
		return Report{Code: ticket.Code, Attached: ticket.Log,
			Record: "not written by this run: the check it shared writes it"}
	}
	// HEAD can move while the claim waits behind other jobs, so what the stages
	// start on is read again now that the slot is held. The read above only
	// refuses, before the wait, a check that could never run.
	report, facts := begin(root, with)
	if report.failure != nil {
		ticket.Release(report.Code)
		return report
	}
	slot, closeSlot := slotFor(root, ticket)
	run := with.run(ctx, root, slot)
	closeSlot()
	fillStages(&report, run)
	ticket.Release(report.Code)

	report.Record = record(root, &report, run, facts)
	return report
}

// recordFacts is what record reads besides the run: the working tree as the
// run started, and the machine to ask again as it ends.
type recordFacts struct {
	dirtyBefore bool
	dirtyErr    error
	with        checking
}

// record writes the verdict of a finished run against the commit it started on,
// and answers the line that says what it wrote or why it wrote nothing. Only a
// run that reached every stage and found it clean or red is recorded: a run
// that could not judge a stage, and had no red, has no verdict to keep. A HEAD
// that moved during the run does not lose the verdict: the record names the
// commit HEAD ended on too, and never claims to have judged it. It does not
// replace the verdict of a check that started on one of the commits that landed
// during the run and finished first, because that verdict is the newer one.
func record(root string, report *Report, run verifyengine.CheckRun, facts recordFacts) string {
	if stoppedEarly(run) {
		return "not written: the check stopped before its last stage; to record a verdict, run " + pushrecord.Command
	}
	var verdict pushrecord.Verdict
	switch report.Code {
	case codeClean:
		verdict = pushrecord.VerdictClean
	case codeRed:
		verdict = pushrecord.VerdictRed
	default:
		return "not written: no verdict, because a stage could not run and none was red; fix what stopped it, then run " +
			pushrecord.Command
	}
	if facts.dirtyErr != nil {
		return "not written: whether the working tree held uncommitted changes could not be read (" +
			oneLine(facts.dirtyErr.Error()) + "); run git status to see the cause, then run " + pushrecord.Command
	}
	after := facts.with.head(root)
	if after == job.Unknown {
		return "not written: git named no HEAD commit at the end, so whether HEAD moved during the check could not be read; " +
			"run git rev-parse HEAD to see the cause, then run " + pushrecord.Command
	}
	dirtyAfter, err := facts.with.dirty(root)
	if err != nil {
		return "not written: whether the working tree held uncommitted changes could not be read (" +
			oneLine(err.Error()) + "); run git status to see the cause, then run " + pushrecord.Command
	}
	moved := ""
	if after != report.Commit {
		movement := "HEAD moved from " + report.Commit + " to " + after + " during the check"
		newer, found, err := judgedSince(root, report.Commit, after)
		if err != nil {
			return "not written: " + movement + ", and whether the record there is about a newer commit could not be read (" +
				oneLine(err.Error()) + "); fix that, then run " + pushrecord.Command
		}
		if found {
			return "not written: " + movement + ", and " + pushrecord.Path + " already holds the verdict of a check that started on " +
				newer + ", which is newer; ./le commit push prints it as push-check=" + pushrecord.Line(root, after)
		}
		moved = " against " + report.Commit + ", the commit the check started on; " + movement +
			", so its stages may have read content that is not in " + report.Commit + ", and no check has judged " + after
	}
	// A tree that was clean when the check started and is dirty now was judged
	// partly dirty, so the record says it was not clean.
	clean := !facts.dirtyBefore && !dirtyAfter
	reds, notRun := report.counts()
	written, err := pushrecord.New(report.Commit, after, clean, verdict, len(report.Stages), reds, notRun, facts.with.now())
	if err != nil {
		return "not written: " + oneLine(err.Error()) + "; run " + pushrecord.Command + " again"
	}
	if err := pushrecord.Write(root, written); err != nil {
		return "not written: " + oneLine(err.Error()) + "; make tmp/ writable, then run " + pushrecord.Command
	}
	return "written to " + pushrecord.Path + moved + "; ./le commit push prints it as push-check=" +
		pushrecord.Line(root, after)
}

// judgedSince answers the commit the record at root is about when that commit
// landed after start and is in end, so a check that started on it judged newer
// content than one that started on start. An absent or malformed record holds no
// verdict to keep. It asks git for the commits that landed rather than about
// the recorded one, which a rebase may have removed from the repository.
func judgedSince(root, start, end string) (string, bool, error) {
	existing, err := pushrecord.Read(root)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if errors.Is(err, pushrecord.ErrMalformed) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	landed, err := gitQuery(root, "rev-list", start+".."+end)
	if err != nil {
		return "", false, err
	}
	if !slices.Contains(strings.Fields(landed), existing.Commit()) {
		return "", false, nil
	}
	return existing.Commit(), true, nil
}

// stoppedEarly reports whether the run ended before its last stage: an
// interrupt, a run that broke, or a stage it never started.
func stoppedEarly(run verifyengine.CheckRun) bool {
	if run.Interrupted {
		return true
	}
	if run.Broken != "" {
		return true
	}
	return len(run.Unreached) != 0
}

// treeState spells what the working tree held as the check started.
func treeState(dirty bool, err error) string {
	if err != nil {
		return "unknown (" + oneLine(err.Error()) + ")"
	}
	if dirty {
		return "uncommitted changes"
	}
	return "clean"
}

// dirtyTree answers whether any path of the checkout differs from HEAD, by the
// definition every verify record reads (job.DirtyManifest).
func dirtyTree(root string) (bool, error) {
	manifest, err := job.DirtyManifest(root)
	if err != nil {
		return false, err
	}
	return len(manifest) != 0, nil
}

// gitQuery runs one git query at root and answers its standard output, the
// shape repochanged.ResolveAnchor asks for.
func gitQuery(root string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitDeadline)
	defer cancel()
	command := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed git queries; every value is an argv operand.
	command.Dir = root
	var stdout, complaint strings.Builder
	command.Stdout = &stdout
	command.Stderr = &complaint
	if err := command.Run(); err != nil {
		var text textbuf.Buffer
		return "", errors.New(text.Str("git ").Join(args, " ").Str(": ").Err(err).Str(": ").
			Str(strings.TrimSpace(complaint.String())).String())
	}
	return stdout.String(), nil
}

// slotFor answers what a claimed ticket gives the run, and the close that MUST
// run after the run ends and before the ticket is released, because Release
// removes the log a writer would still hold.
func slotFor(root string, ticket *job.Ticket) (verifyengine.Slot, func()) {
	var slot verifyengine.Slot
	if ticket.Entry != "" {
		slot.Entry = filepath.Join(root, filepath.FromSlash(ticket.Entry))
	}
	if ticket.Log == "" {
		return slot, func() {}
	}
	//nolint:gosec // this run's own registry log, named from a validated label
	file, err := os.OpenFile(filepath.Join(root, filepath.FromSlash(ticket.Log)),
		os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		leaction.ReportError(opererr.New(
			"push check: its progress log "+ticket.Log+" could not be opened ("+oneLine(err.Error())+")",
			"so the job registry sees no growth and can stop the check",
			"free the disk, then run "+pushrecord.Command,
		))
		return slot, func() {}
	}
	slot.Progress = file
	return slot, func() {
		if err := file.Close(); err != nil {
			leaction.ReportError(opererr.New(
				"push check: its progress log "+ticket.Log+" could not be closed ("+oneLine(err.Error())+")",
				"so its last progress lines may be missing; the verdict is unaffected",
				pushrecord.Command,
			))
		}
	}
}

// oneLine keeps a message on the line it is printed in.
func oneLine(message string) string {
	return strings.Join(strings.Fields(message), " ")
}
