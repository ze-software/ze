// Design: docs/contributing/testing.md -- whether a stopped process can still run
// Related: os.go -- OS-conditional test skipping helper
// Related: executable.go -- a test binary another user can start

package testcond

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"

	"github.com/ze-software/ze/internal/core/procfs"
)

// ProcessExited reports whether pid will run no more code. A test asks it about
// a process it did not start itself, such as the plugin a shell started.
//
// A zombie ("Z") and a dead task ("X") have exited. A killed process whose
// parent died first stays a zombie until the init process of its PID namespace
// reaps it. That reaping is not ze's to do, and signal 0 and getpgid answer for
// a zombie as they do for a live process.
//
// A host with no procfs reads no state. There, only a process that has left the
// process table has exited.
//
// The answer does not prove that a parent reaped its own child. A test of that
// asserts that the kernel answers ESRCH for the child.
func ProcessExited(pid int) (bool, error) {
	err := syscall.Kill(pid, 0)
	if errors.Is(err, syscall.ESRCH) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("ask the kernel about process %d: %w", pid, err)
	}
	info, err := procfs.ReadProcessInspect(pid)
	if errors.Is(err, procfs.ErrUnsupported) {
		return false, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil // Reaped since the signal.
	}
	if errors.Is(err, syscall.ESRCH) {
		return true, nil // Reaped between the open and the read of its status.
	}
	if err != nil {
		return false, fmt.Errorf("read the state of process %d: %w", pid, err)
	}
	if info.State == "" {
		return false, fmt.Errorf("process %d has no state in its procfs status", pid)
	}
	if info.State[0] == 'Z' {
		return true, nil
	}
	return info.State[0] == 'X', nil
}
