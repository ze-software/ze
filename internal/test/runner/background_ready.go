// Design: docs/architecture/testing/ci-format.md -- cmd=background ready= and cmd=stop await= barriers
// Related: runner_exec.go -- runOrchestrated starts the process and tees its output here
// Related: record_parse_cmd.go -- parseCmdExec reads ready=, parseCmdStop reads await=
// Related: process_owner.go -- done closes after final output copying joins

package runner

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// awaitBackgroundReady blocks until a cmd=background process has printed its
// ready= text, and reports whether it did.
//
// The wait is bounded by ctx, the test's own context, so the barrier can never
// outlive the budget the runner kills the test at. It has no deadline of its
// own on purpose: a fixed one is either shorter than a slow start on a loaded
// host, which turns a harness delay into a failure, or longer than the test,
// which is a branch that cannot run.
//
// On failure it records FailTypeBackgroundNeverReady on rec and names the
// command, the text it waited for, and everything the process printed, so the
// operator reads why the step never started rather than a later protocol stall.
func awaitBackgroundReady(ctx context.Context, rec *Record, cmd *RunCommand, sw *syncWriter) bool {
	if sw.waitFor(ctx) {
		return true
	}
	rec.Error = fmt.Errorf("cmd seq=%d (%s): background process never printed ready=%q before the test budget ended (output=%q)",
		cmd.Seq, cmd.Exec, cmd.Ready, sw.String())
	rec.FailureType = FailTypeBackgroundNeverReady
	return false
}

// stopAwaitText answers the await= text of the cmd=stop that ends the background
// process named name, or "" when that stop declares none. later MUST be the
// steps after the one that starts the process. A later cmd=background with the
// same name takes the handle over, so a stop after it ends that process instead.
func stopAwaitText(later []*RunCommand, name string) string {
	if name == "" {
		return ""
	}
	for _, cmd := range later {
		if cmd.Name != name {
			continue
		}
		if cmd.Mode == modeStop {
			return cmd.Await
		}
		if cmd.Mode == modeBackground {
			return ""
		}
	}
	return ""
}

// awaitBeforeStop holds a cmd=stop step until the process it names has printed
// the step's await= text, and reports whether it did. sw MUST have watched both
// streams of proc since its start.
//
// The wait is bounded by ctx, the test's own context, and has no deadline of its
// own, for the reason awaitBackgroundReady gives. A process that has exited can
// print nothing more, so its exit ends the wait too.
//
// On failure it records FailTypeStopTextNeverPrinted on rec and names the
// process, the text, what ended the wait, and everything the process printed.
func awaitBeforeStop(ctx context.Context, rec *Record, cmd *RunCommand, proc *ownedProcess, sw *syncWriter) bool {
	ended := awaitText(ctx, proc, sw)
	if ended == nil {
		return true
	}
	rec.Error = fmt.Errorf("cmd seq=%d: background process %q never printed await=%q, so the stop was not sent: %w (output=%q)",
		cmd.Seq, cmd.Name, cmd.Await, ended, sw.String())
	rec.FailureType = FailTypeStopTextNeverPrinted
	return false
}

// awaitText blocks until sw has seen its text, and answers what ended the wait
// when the text never came: the end of ctx, or the exit of proc.
func awaitText(ctx context.Context, proc *ownedProcess, sw *syncWriter) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		// Read before the look at the output: done closes after the last output
		// byte was copied, so a miss after an exit is final.
		exited := false
		select {
		case <-proc.done:
			exited = true
		default:
		}
		if len(sw.missing()) == 0 {
			return nil
		}
		// The end of the budget kills the process, so it is judged first: the
		// exit is then its consequence, not the cause.
		if ctx.Err() != nil {
			return fmt.Errorf("the test budget ended first: %w", ctx.Err())
		}
		if exited {
			if err := proc.Wait(); err != nil {
				return fmt.Errorf("the process exited first: %w", err)
			}
			return errors.New("the process exited first, with status 0")
		}
		select {
		case <-ctx.Done():
		case <-proc.done:
		case <-ticker.C:
		}
	}
}
