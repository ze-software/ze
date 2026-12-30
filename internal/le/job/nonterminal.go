// Design: docs/contributing/running-commands.md -- ownership of a job's process group.
package job

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/le/gaterun"
	"github.com/ze-software/ze/internal/test/runner"
)

// streamOwned keeps the group identity pinned until the sole reaper has
// stopped descendants. No PID from a memory sample is ever signaled.
func (a *Admission) streamOwned(ctx context.Context, command *exec.Cmd) (code int) {
	if ctx.Err() != nil {
		return gaterun.CannotStart
	}
	var signals chan os.Signal
	if !a.OwnProcessGroup {
		signals = make(chan os.Signal, len(forwardedSignals))
		if caught := relayedSignals(); len(caught) != 0 {
			signal.Notify(signals, caught...)
		}
		defer signal.Stop(signals)
	} else if ctx.Done() == nil {
		// Preserve SIGINT/TERM handling for nonterminal callers whose root is
		// Background without racing a caller's own signal root (e.g. SIGHUP
		// canceling runQEMUHere's ctx so the build stops with SIGTERM).
		signals = make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(signals)
	}
	if command.Stdin == os.Stdin {
		if fg, err := unix.IoctlGetInt(0, unix.TIOCGPGRP); err == nil && fg == syscall.Getpgrp() {
			// A background group reading the controlling tty would get SIGTTIN.
			command.SysProcAttr = &syscall.SysProcAttr{Foreground: true}
			defer func() {
				if err := restoreTerminal(fg); err != nil {
					a.note(errorLine(err))
					if code == 0 {
						code = 1
					}
				}
			}()
		}
	}
	owner, err := runner.StartServerProcess(command)
	if err != nil {
		a.note(errorLine(err))
		return gaterun.CannotStart
	}
	defer func() {
		if err := owner.Close(); err != nil {
			if _, exited := err.(*exec.ExitError); !exited { //nolint:errorlint // A joined cleanup error must still be reported.
				a.note(errorLine(err))
			}
			if code == 0 {
				code = 1
			}
		}
	}()

	ticker := time.NewTicker(MemoryPoll)
	defer ticker.Stop()
	for {
		select {
		case <-owner.Done():
			return gaterun.ExitCode(owner.Wait())
		case <-ctx.Done():
			// Close reports any cleanup failure from this stop.
			_ = owner.Stop(syscall.SIGTERM, runner.TeardownGraceTimeout, 0) //nolint:errcheck // checked by Close
			return gaterun.ExitCode(owner.Wait())
		case caught := <-signals:
			sig, ok := caught.(syscall.Signal)
			if !ok {
				continue
			}
			_ = owner.StopGroup(sig, runner.TeardownGraceTimeout, 0) //nolint:errcheck // checked by Close
			return gaterun.ExitCode(owner.Wait())
		case <-ticker.C:
			if err := a.watch.check(command.Process.Pid); err != nil {
				select {
				case <-owner.Done():
					return gaterun.ExitCode(owner.Wait())
				default:
				}
				// The job can allocate gigabytes during a TERM grace period.
				_ = owner.Close() //nolint:errcheck // checked by deferred Close
				a.note(memoryFailure(command.Args[0], err))
				return memoryStopCode
			}
		}
	}
}

// tcsetpgrp from a background process otherwise suspends the caller.
func restoreTerminal(group int) error {
	if !signal.Ignored(syscall.SIGTTOU) {
		signal.Ignore(syscall.SIGTTOU)
		defer signal.Reset(syscall.SIGTTOU)
	}
	return unix.IoctlSetPointerInt(0, unix.TIOCSPGRP, group)
}
