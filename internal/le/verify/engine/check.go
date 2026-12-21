// Design: docs/architecture/testing/verify-freshness-scope.md -- the push check population, run in place
//
// A check run is the population `./le push check` runs before a push: every
// stage that reads the checkout and finishes in minutes (CheckStages), over the
// working tree, with the change set published as a scoped verify run publishes
// it. It is not a verification. It writes no certificate, no failure index and
// no stage-time history, because those records answer for verify runs and a
// check run must never replace one of them.

package verifyengine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// CheckMode is the name a check run goes by: in its log directory, and to the
// scope selector, which publishes the change set for every mode but the full
// one (scopeFor).
const CheckMode = "check"

// CheckLogParent is where a check run writes its stage logs, one directory per
// run, relative to the checkout root.
const CheckLogParent = "tmp/push-check"

// checkTailLines bounds the lines a check run keeps of a stage's output for its
// report. A gate prints its finding and its fix last, and the log keeps all of
// it.
const checkTailLines = 20

// Verdict is what one stage of a check run answered.
type Verdict uint8

const (
	// VerdictUnspecified is a stage nobody judged.
	VerdictUnspecified Verdict = iota
	// VerdictPass is a stage that exited 0.
	VerdictPass
	// VerdictRed is a stage that judged the checkout and found it wrong, or
	// crashed.
	VerdictRed
	// VerdictNotRun is a stage that could not judge: it exited 2 or 3, the
	// codes le actions answer when they cannot reach a verdict, or the runner
	// could not start it, killed it or found no such action.
	VerdictNotRun
)

// String names the verdict as the report prints it.
func (v Verdict) String() string {
	switch v {
	case VerdictPass:
		return "pass"
	case VerdictRed:
		return "red"
	case VerdictNotRun:
		return "could not run"
	case VerdictUnspecified:
		return "unspecified"
	}
	return "verdict-" + strconv.Itoa(int(v))
}

// CheckStage is one stage a check run started.
type CheckStage struct {
	Identity Identity
	// Code is the stage's exit status, or the runner's when it refused it.
	Code    int
	Verdict Verdict
	Seconds float64
	// Log is the stage's whole output, relative to the root.
	Log string
	// Reason says why a stage could not run, from the runner's refusal or its
	// exit status. It is empty for a stage that passed or was red.
	Reason string
	// Tail is the last lines the stage printed, where a gate names what it
	// found and how to fix it.
	Tail []string
}

// CheckRun is what RunChecks answers.
type CheckRun struct {
	// LogDir holds every stage's log, relative to the root. It is empty when
	// the run could not create it, and Broken then says why.
	LogDir string
	Stages []CheckStage
	// Unreached names every stage the run never started, because an interrupt
	// landed or the run broke.
	Unreached []Identity
	// Interrupted says an interrupt ended the run.
	Interrupted bool
	// Broken says why the run stopped before its end for a reason that is not
	// an interrupt, such as a log the disk refused. It is empty otherwise.
	Broken string
}

// RunChecks runs the push check population (CheckStages) in place at root, in
// declared order, through runner, inside slot. A red stage and a stage that
// could not run do not stop it, so one run reports every red; an interrupt
// does, before another stage starts.
func RunChecks(ctx context.Context, root string, runner ActionRunner, slot Slot) CheckRun {
	leave, err := enterVerifyEnvironment()
	if err != nil {
		return CheckRun{Broken: messageWithError("the verify environment could not be set: ", err)}
	}
	defer leave()
	return runChecks(ctx, root, CheckStages(), runner, slot, time.Now)
}

// runChecks is RunChecks over the stages it is handed and the clock it reads,
// so a test can run a population nobody declared.
func runChecks(ctx context.Context, root string, stages []Stage, runner ActionRunner, slot Slot, now func() time.Time) CheckRun {
	run := CheckRun{Stages: make([]CheckStage, 0, len(stages))}
	logParent := filepath.Join(root, filepath.FromSlash(CheckLogParent))
	if err := os.MkdirAll(logParent, 0o750); err != nil {
		run.Broken = messageWithError("create the check log directory: ", err)
		run.Unreached = identities(stages)
		return run
	}
	logDir, err := os.MkdirTemp(logParent, CheckMode+"-")
	if err != nil {
		run.Broken = messageWithError("create the check log directory: ", err)
		run.Unreached = identities(stages)
		return run
	}
	logRel, err := filepath.Rel(root, logDir)
	if err != nil {
		run.Broken = messageWithError("name the check log directory: ", err)
		run.Unreached = identities(stages)
		return run
	}
	run.LogDir = filepath.ToSlash(logRel)

	// One selection of the change set for every stage, as a verify run makes
	// it (scope.go).
	restoreScope := publishChangeScope(root, logDir, CheckMode)
	defer restoreScope()
	restoreParent := nameJobParent(slot.Entry)
	defer restoreParent()

	for index, current := range stages {
		if err := ctx.Err(); err != nil {
			run.Interrupted = true
			run.Unreached = identities(stages[index:])
			return run
		}
		expected := cloneIdentity(current.Identity)
		result := ActionResult{}
		started := now()
		if runner != nil {
			stopBeat := beat(slot.Progress, expected.Name, heartbeatInterval)
			result = runner(ctx, root, cloneIdentity(expected))
			stopBeat()
		}
		report := validateResult(expected, result)
		checked := CheckStage{
			Identity: expected,
			Code:     report.Code,
			Seconds:  now().Sub(started).Seconds(),
			Log:      stageLogPath(run.LogDir, index+1, expected.Name),
			Tail:     outputTail(result.Output, checkTailLines),
		}
		checked.Verdict, checked.Reason = checkVerdict(report)
		interrupted := cutShort(ctx, report)
		if interrupted {
			checked.Verdict = VerdictNotRun
			checked.Reason = "an interrupt stopped it"
		}

		block := checkLogBlock(index+1, len(stages), current.Identity, result.Output, checked)
		tell(slot.Progress, block)
		writeErr := os.WriteFile(filepath.Join(root, filepath.FromSlash(checked.Log)), block, 0o600)
		run.Stages = append(run.Stages, checked)
		if writeErr != nil {
			run.Broken = messageWithError("write the stage log "+checked.Log+": ", writeErr)
			run.Unreached = identities(stages[index+1:])
			return run
		}
		// An interrupt that landed while the stage ran stops the run, whether
		// or not it cut the stage short.
		if ctx.Err() != nil {
			run.Interrupted = true
			run.Unreached = identities(stages[index+1:])
			return run
		}
		if interrupted {
			run.Interrupted = true
			run.Unreached = identities(stages[index+1:])
			return run
		}
	}
	return run
}

// cutShort reports whether an interrupt, not the stage, decided its status: the
// runner refused it as interrupted, or the interrupt landed and the stage
// answered 130, as a stage that handles SIGINT itself does when Ctrl-C reaches
// its process group. Either status is no verdict.
func cutShort(ctx context.Context, report StageReport) bool {
	if report.Failure != nil && report.Failure.Kind == "interrupted" {
		return true
	}
	if ctx.Err() == nil {
		return false
	}
	return report.Code == Interrupted
}

// checkVerdict reads one stage's validated report as a verdict, and the reason
// a stage that could not run gives. A stage that answered 2 or 3 says it could
// not judge its subject (stageUnjudged, Unjudged), so it is not red: reading it
// as red would send the reader to fix a tree the stage never judged.
func checkVerdict(report StageReport) (Verdict, string) {
	if report.Code == 0 {
		if report.Failure == nil {
			return VerdictPass, ""
		}
		return VerdictNotRun, report.Failure.Message
	}
	if report.Failure == nil {
		return VerdictNotRun, "exited " + strconv.Itoa(report.Code) + " with no reason recorded"
	}
	if !redStage(report.Failure.Kind) {
		return VerdictNotRun, report.Failure.Message
	}
	if report.Code == stageUnjudged {
		return VerdictNotRun, "exited 2: the gate could not judge its subject; its log says why"
	}
	if report.Code == Unjudged {
		return VerdictNotRun, "exited 3: the gate could not run; its log says why"
	}
	return VerdictRed, ""
}

// checkLogBlock is one stage's log: the command, everything it printed, and the
// verdict last.
func checkLogBlock(number, total int, identity Identity, output string, checked CheckStage) []byte {
	var block textbuf.Buffer
	block.Str("### Stage ")
	appendTwoDigits(&block, number)
	block.Byte('/')
	appendTwoDigits(&block, total)
	block.Str(": ").Str(identity.Name).Str("\nCommand: ./le ").Str(invocation(identity)).Byte('\n').Str(output)
	if output != "" && !strings.HasSuffix(output, "\n") {
		block.Byte('\n')
	}
	block.Str("### Stage result: ").Str(identity.Name).Str(" exit=").Int(int64(checked.Code)).
		Str(" verdict=").Str(checked.Verdict.String()).Byte('\n')
	return block.Bytes()
}

// outputTail answers the last count lines of output that hold text.
func outputTail(output string, count int) []string {
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	kept := make([]string, 0, count)
	for _, line := range slices.Backward(lines) {
		if len(kept) == count {
			break
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		kept = append(kept, strings.TrimRight(line, "\r"))
	}
	slices.Reverse(kept)
	return kept
}

// identities answers the identity of each stage, in order.
func identities(stages []Stage) []Identity {
	answer := make([]Identity, 0, len(stages))
	for _, current := range stages {
		answer = append(answer, cloneIdentity(current.Identity))
	}
	return answer
}

// Invocation answers the line that runs identity's stage on its own, as an
// operator types it.
func Invocation(identity Identity) string { return "./le " + invocation(identity) }
