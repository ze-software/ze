// Design: docs/architecture/testing/ci-format.md -- compiled functional-test observers
// Related: plugin_shell_extra_1.go -- extra1Daemon, extra1StartDaemon, stop and waitSSH
// Related: budget.go -- WaitBudget and WaitAttempts, which size the waits

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// extra1DumpWait is how long a daemon that hangs gets to end after SIGQUIT. The Go
// runtime writes the dump by itself, so a program whose goroutines are all blocked
// still writes it.
const extra1DumpWait = 3 * time.Second

// newExtra1Daemon takes over a process that was started, and starts the one worker
// that waits for it. Nobody else may call command.Wait. The caller MUST call stop.
func newExtra1Daemon(command *exec.Cmd, logFile *os.File, logPath string) *extra1Daemon {
	daemon := &extra1Daemon{command: command, log: logFile, logPath: logPath, ended: make(chan struct{})}
	go extra1Reap(command, daemon.ended)
	return daemon
}

// extra1Reap waits for the process and closes ended. command.ProcessState may be
// read once ended is closed.
//
// LIFETIME: it runs until the process ends. stop, awaitEnd and dump kill a process
// that does not end by itself.
func extra1Reap(command *exec.Cmd, ended chan<- struct{}) {
	defer close(ended)
	_ = command.Wait() //nolint:errcheck // the reader of ended takes the exit status from ProcessState
}

func (daemon *extra1Daemon) hasEnded() bool {
	select {
	case <-daemon.ended:
		return true
	default:
		return false
	}
}

// awaitStart polls until reached answers true. A daemon that ended stops the wait at
// once, and the error has its exit status. A daemon that is still running after the
// last attempt is ended with a dump of its goroutines in its log. goal completes the
// sentence "the daemon has not ...". The caller MUST still call stop after an error.
func (daemon *extra1Daemon) awaitStart(
	ctx context.Context, attempts int, delay time.Duration, goal string, reached func() bool,
) error {
	var ended, done bool
	Poll(ctx, attempts, delay, func() bool {
		// The end is read first, so what the daemon did just before it is still seen.
		ended = daemon.hasEnded()
		done = reached()
		return done || ended
	})
	if done {
		return nil
	}
	if ended {
		return fmt.Errorf("the daemon ended (%s) and had not %s", daemon.command.ProcessState, goal)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("the daemon has not %s: %w", goal, err)
	}
	if !daemon.dump() {
		return fmt.Errorf("the daemon ended (%s) and had not %s", daemon.command.ProcessState, goal)
	}
	return fmt.Errorf("the daemon still ran after %s and had not %s: the end of its log has its goroutines",
		time.Duration(attempts)*delay, goal)
}

// awaitReadyFile waits until the daemon has written the ready file at path, for a fifth
// of the test's budget, and for attemptsMin looks at least (one every 100 ms).
func (daemon *extra1Daemon) awaitReadyFile(ctx context.Context, path string, attemptsMin int) error {
	const delay = 100 * time.Millisecond
	attempts := max(attemptsMin, WaitAttempts(20, delay, attemptsMin))
	return daemon.awaitStart(ctx, attempts, delay, "written its ready file", func() bool {
		_, err := os.Stat(path)
		// refuse-by-default: guards awaitStart -- a file that cannot be read is not there yet.
		if err != nil {
			return false
		}
		return true
	})
}

// awaitEnd waits until the daemon ends by itself, for budget at most. The caller
// reads the exit code from ProcessState when the error is nil. A daemon that does not
// end is ended with a dump of its goroutines in its log.
func (daemon *extra1Daemon) awaitEnd(ctx context.Context, budget time.Duration) error {
	limit := time.NewTimer(budget)
	defer limit.Stop()
	select {
	case <-daemon.ended:
		return nil
	case <-ctx.Done():
		daemon.kill()
		return ctx.Err()
	case <-limit.C:
	}
	// The timer decides, and not the exit status: a Go program ends with exit code 2
	// after SIGQUIT, as after a panic of its own.
	if !daemon.dump() {
		return fmt.Errorf("the daemon ended (%s), and a process it started was still there after %s",
			daemon.command.ProcessState, budget)
	}
	return fmt.Errorf("the daemon still ran after %s: the end of its log has its goroutines", budget)
}

// dump sends SIGQUIT to the daemon alone, which makes the Go runtime write the stack
// of every goroutine to the log and exit. It kills the process group when that does
// not end the daemon. It answers false when the daemon had already ended, so that
// there is no dump.
func (daemon *extra1Daemon) dump() (running bool) {
	running = !errors.Is(daemon.command.Process.Signal(syscall.SIGQUIT), os.ErrProcessDone)
	limit := time.NewTimer(extra1DumpWait)
	defer limit.Stop()
	select {
	case <-daemon.ended:
	case <-limit.C:
		daemon.kill()
	}
	return running
}

// kill ends the whole process group and waits for it.
func (daemon *extra1Daemon) kill() {
	_ = syscall.Kill(-daemon.command.Process.Pid, syscall.SIGKILL) //nolint:errcheck // the group can be gone already
	<-daemon.ended
}
