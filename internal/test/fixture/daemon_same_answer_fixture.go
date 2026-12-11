// Design: docs/functional-tests.md — comparing two spellings of one command over SSH
// Related: daemon_await_answer_fixture.go — the runs, the budget and the failure tails it shares
// Related: register_daemon_same_answer.go — the registration of this comparison

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// sameAnswerVerdict is what one bracketed attempt decided.
type sameAnswerVerdict uint8

const (
	// sameAnswerUnspecified is the zero value; no attempt answers it.
	sameAnswerUnspecified sameAnswerVerdict = iota
	// sameAnswerNotYet: a pipe-form run failed, the two pipe-form answers
	// differ (the state moved between them), or the stable answer lacks the
	// needle (the state has not arrived). The attempt decides nothing.
	sameAnswerNotYet
	// sameAnswerEqual: the shorthand answered byte for byte as the stable
	// pipe form did.
	sameAnswerEqual
	// sameAnswerDiffers: the pipe form held still and the shorthand, run
	// between its two runs, answered something else or failed.
	sameAnswerDiffers
)

// daemonSameAnswer proves that two spellings of one command answer the same
// bytes: it runs `ze cli -c <pipe-form>`, then `ze cli -c <shorthand>`, then
// the pipe form again. When the two pipe-form runs exit zero with the same
// stdout holding <needle>, the state held still across the shorthand run, so
// the shorthand MUST exit zero with that same stdout, or the step fails at
// once. When the pipe form moved (an uptime or a counter ticked between its
// runs) or does not yet carry the needle, the attempt decides nothing and the
// bracket runs again, inside a share of the test's budget (WaitBudget); a
// budget that ends with no stable bracket is a failure, never a pass.
//
// Arguments: <needle> <pipe-form> <shorthand>. The needle keeps two identical
// refusals or two empty answers from passing: it is text only the answer the
// test expects carries. The client takes its address and credentials from the
// environment the runner gave this process, as `daemon/await-answer` does.
func daemonSameAnswer(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: daemon/same-answer <needle> <pipe-form> <shorthand>")
	}
	needle, pipeForm, shorthand := args[0], args[1], args[2]
	if needle == "" {
		return errors.New("daemon/same-answer: an empty needle matches any answer, a refusal included")
	}
	if pipeForm == shorthand {
		return errors.New("daemon/same-answer: the two spellings are one line, so the comparison proves nothing")
	}
	waitCtx, cancel := context.WithTimeout(ctx, WaitBudget(50, 30*time.Second))
	defer cancel()

	attempts := WaitAttempts(50, awaitAnswerDelay, 120)
	environment := os.Environ()
	run := func(command string) awaitAnswerRun {
		var answer awaitAnswerRun
		answer.code, answer.stdout, answer.stderr, answer.err = runCaptured(waitCtx, environment, "", "ze", "cli", "-c", command)
		return answer
	}
	verdict := sameAnswerUnspecified
	var before, short, after *awaitAnswerRun
	Poll(waitCtx, attempts, awaitAnswerDelay, func() bool {
		first, middle, last := run(pipeForm), run(shorthand), run(pipeForm)
		// A run the budget's end killed answered nothing: keep the last
		// complete bracket, which is what the failure quotes.
		if waitCtx.Err() != nil {
			return false
		}
		before, short, after = &first, &middle, &last
		verdict = judgeSameAnswer(needle, before, short, after)
		return verdict != sameAnswerNotYet
	})
	switch verdict {
	case sameAnswerEqual:
		fmt.Println("OK: `ze cli -c " + shorthand + "` answered the " + strconv.Itoa(len(short.stdout)) +
			" octets `ze cli -c " + pipeForm + "` answered, holding " + needle)
		return nil
	case sameAnswerDiffers:
		return sameAnswerMismatch(pipeForm, shorthand, before, short)
	case sameAnswerNotYet, sameAnswerUnspecified:
		return sameAnswerUnsettled(needle, pipeForm, before, after)
	}
	return sameAnswerUnsettled(needle, pipeForm, before, after)
}

// judgeSameAnswer decides one bracket: the shorthand run sits between two
// runs of the pipe form.
func judgeSameAnswer(needle string, before, short, after *awaitAnswerRun) sameAnswerVerdict {
	if before.err != nil {
		return sameAnswerNotYet
	}
	if after.err != nil {
		return sameAnswerNotYet
	}
	if before.code != 0 {
		return sameAnswerNotYet
	}
	if after.code != 0 {
		return sameAnswerNotYet
	}
	if before.stdout != after.stdout {
		return sameAnswerNotYet
	}
	if !strings.Contains(before.stdout, needle) {
		return sameAnswerNotYet
	}
	if short.err != nil {
		return sameAnswerDiffers
	}
	if short.code != 0 {
		return sameAnswerDiffers
	}
	if short.stdout != before.stdout {
		return sameAnswerDiffers
	}
	return sameAnswerEqual
}

// sameAnswerMismatch names where the shorthand's answer left the pipe form's,
// with both tails, so the reader sees what the shorthand ran as.
func sameAnswerMismatch(pipeForm, shorthand string, want, got *awaitAnswerRun) error {
	if got.err != nil {
		return fmt.Errorf("`ze cli -c %s` did not start while `ze cli -c %s` held still: %w", shorthand, pipeForm, got.err)
	}
	if got.code != 0 {
		return fmt.Errorf("`ze cli -c %s` exited %d while `ze cli -c %s` held still and exited 0; stderr: %q",
			shorthand, got.code, pipeForm, awaitAnswerTail(got.stderr))
	}
	offset := 0
	for offset < len(want.stdout) && offset < len(got.stdout) && want.stdout[offset] == got.stdout[offset] {
		offset++
	}
	return fmt.Errorf("`ze cli -c %s` answered other bytes than `ze cli -c %s` from octet %d (%d octets against %d); shorthand stdout: %q; pipe-form stdout: %q",
		shorthand, pipeForm, offset, len(got.stdout), len(want.stdout),
		awaitAnswerTail(got.stdout), awaitAnswerTail(want.stdout))
}

// sameAnswerUnsettled reports a budget that ended before the pipe form held
// still with the needle, quoting the last bracket's pipe-form runs.
func sameAnswerUnsettled(needle, pipeForm string, before, after *awaitAnswerRun) error {
	if before == nil {
		return fmt.Errorf("`ze cli -c %s` never held still with %q: no bracket completed inside the wait budget", pipeForm, needle)
	}
	if before.err != nil {
		return fmt.Errorf("`ze cli -c %s` never held still with %q: the last run did not start: %w", pipeForm, needle, before.err)
	}
	return fmt.Errorf("`ze cli -c %s` never held still with %q: the last two runs exited %d and %d; first stdout: %q; second stdout: %q; stderr: %q",
		pipeForm, needle, before.code, after.code,
		awaitAnswerTail(before.stdout), awaitAnswerTail(after.stdout), awaitAnswerTail(before.stderr))
}
