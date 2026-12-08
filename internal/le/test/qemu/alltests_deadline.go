// Design: docs/architecture/testing/qemu-integration.md -- native suite deadlines.
// Related: alltests.go -- the suite consumer and non-suite child execution.

package testqemu

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/le/gaterun"
	testfunctional "github.com/ze-software/ze/internal/le/test/functional"
	"github.com/ze-software/ze/internal/test/runner"
)

// suiteKillGrace preserves the former timeout wrapper's TERM-to-KILL budget.
const suiteKillGrace = 15 * time.Second

// suiteTimeoutKey is the operator's one cap for every suite of the run. Unset,
// each suite takes the cap suiteTimeout derives for it.
const suiteTimeoutKey = "ZE_QEMU_SUITE_TIMEOUT"

// suiteTimeout answers the wall-clock cap one suite runs under in the guest.
//
// An explicit ZE_QEMU_SUITE_TIMEOUT owns every suite. Otherwise the cap is the
// suite's functional budget (testfunctional's Suite.Budget, whose per-suite
// table is the one declaration of how long a suite may take), scaled by how
// much less concurrency the guest gives the suite than the budget was set for.
// The 2026-12-07 nightly ran the plugin suite under one 900s cap for every
// suite at -p 2, where the host budget holds 1500s at -p 8: the cap cut the
// run at 887.7s and every test still running reported "context canceled".
func (a *allTestsRun) suiteTimeout(suite vmSuite) (time.Duration, error) {
	if a.Timeout != "" {
		return explicitSuiteTimeout(a.Timeout)
	}
	return a.derivedSuiteTimeout(suite)
}

// explicitSuiteTimeout refuses an absent or unbounded operator cap.
func explicitSuiteTimeout(text string) (time.Duration, error) {
	duration, err := time.ParseDuration(text)
	if err != nil {
		return 0, fmt.Errorf("qemu: invalid suite timeout %q. Fix: set %s to a positive duration such as 1500s, or unset it so each suite takes its own budget: %w", text, suiteTimeoutKey, err)
	}
	if duration <= 0 {
		return 0, fmt.Errorf("qemu: suite timeout %q is not positive. Fix: set %s to a positive duration such as 1500s, or unset it so each suite takes its own budget", text, suiteTimeoutKey)
	}
	return duration, nil
}

// derivedSuiteTimeout scales the suite's functional budget by the ratio of the
// concurrency the budget was set for to the concurrency the guest runs it at,
// rounded up, and never below the budget itself.
func (a *allTestsRun) derivedSuiteTimeout(suite vmSuite) (time.Duration, error) {
	declared, found := testfunctional.SuiteNamed(suite.Name)
	if !found {
		return 0, fmt.Errorf("qemu: suite %q has no functional budget: testfunctional.Suites does not declare it. Fix: declare the suite there, or set %s", suite.Name, suiteTimeoutKey)
	}
	budget := declared.Budget()
	seconds := testfunctional.DurationSeconds(budget)
	if seconds <= 0 {
		return 0, fmt.Errorf("qemu: suite %s has budget %q, which is not a whole positive duration. Fix: set %s to whole seconds such as 1500s", suite.Name, budget, declared.BudgetVar())
	}
	budgetConcurrency := declared.BudgetConcurrency()
	guestConcurrency, err := a.guestConcurrency(suite, budgetConcurrency)
	if err != nil {
		return 0, err
	}
	factor := max(1, (budgetConcurrency+guestConcurrency-1)/guestConcurrency)
	return time.Duration(seconds*factor) * time.Second, nil
}

// guestConcurrency answers the -p the guest runs a suite at. A suite that takes
// the runner's own default runs at least at the budget's concurrency
// (runner.DefaultSuiteConcurrency floors at runner.SuiteConcurrencyFloor), so
// it answers that.
func (a *allTestsRun) guestConcurrency(suite vmSuite, budgetConcurrency int) (int, error) {
	text := suite.Concurrency
	switch suite.Concurrency {
	case takeNoP:
		return budgetConcurrency, nil
	case scaledConcurrency:
		text = a.Parallel
	}
	parsed, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("qemu: suite %s concurrency %q is not a number. Fix: set ZE_QEMU_PARALLEL to a positive whole number such as 4: %w", suite.Name, text, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("qemu: suite %s concurrency %q is not positive. Fix: set ZE_QEMU_PARALLEL to a positive whole number such as 4", suite.Name, text)
	}
	return parsed, nil
}

// verifySuiteTimeouts refuses the run before any child starts when one listed
// suite has no usable cap, so a bad knob is not met an hour into the run.
func (a *allTestsRun) verifySuiteTimeouts() error {
	for _, suite := range vmSuites {
		if _, err := a.suiteTimeout(suite); err != nil {
			return err
		}
	}
	return nil
}

// suiteCode runs one suite under its own cap and answers its exit code.
func (a *allTestsRun) suiteCode(suite vmSuite, argv, environ []string, tally io.Writer) int {
	limit, err := a.suiteTimeout(suite)
	if err != nil {
		a.note(err.Error())
		return gaterun.CannotStart
	}
	return a.suiteChild(limit, argv, environ, tally)
}

// suiteChild owns the suite deadline, streamed tally and process group through
// the runner's existing sole-reaper lifecycle. A successful start MUST defer
// Close before using the owner; Wait and StopGroup retain its cleanup verdict.
func (a *allTestsRun) suiteChild(limit time.Duration, argv, environ []string, tally io.Writer) int {
	if a.Run != nil {
		return a.Run(argv, environ, tally)
	}
	if len(argv) == 0 {
		a.note("qemu: suite declared no command. Fix: register its executable and test selectors")
		return gaterun.CannotStart
	}
	//nolint:gosec // The suite registry and the guest shim supply this closed argv.
	command := exec.CommandContext(context.Background(), argv[0], argv[1:]...)
	command.Dir, command.Env = a.Workspace, environ
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	if tally != nil {
		command.Stdout = io.MultiWriter(os.Stdout, tally)
	}
	owner, err := runner.StartServerProcess(command)
	if err != nil {
		a.note("qemu: cannot start suite " + argv[0] + ": " + err.Error() + ". Fix: inspect the guest executable and its permissions")
		return gaterun.CannotStart
	}
	defer owner.Close() //nolint:errcheck // Wait or StopGroup below retains cleanup errors; this also covers panic unwinding.
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-owner.Done():
		return gaterun.ExitCode(owner.Wait())
	case <-timer.C:
		// A completed command retains its own verdict when both become ready.
		select {
		case <-owner.Done():
			return gaterun.ExitCode(owner.Wait())
		default:
		}
		if err := owner.StopGroup(syscall.SIGTERM, suiteKillGrace, 0); err != nil {
			a.note("qemu: timed-out suite cleanup failed: " + err.Error() + ". Fix: inspect the suite's remaining processes")
		}
		if code := gaterun.ExitCode(owner.Wait()); code == 128+int(syscall.SIGKILL) {
			return code
		}
		return 124
	}
}
