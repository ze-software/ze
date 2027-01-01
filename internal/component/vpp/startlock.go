// Design: docs/architecture/vpp-direct-start.md -- a VPP that loads is found before it has a start record.
// Detail: startlock_unix.go -- the lock itself
// Related: startcommand.go -- takes the lock before it loads VPP
// Related: runningvpp.go -- what a ze that comes back does with the process it finds
package vpp

import (
	"errors"
	"path/filepath"
	"strconv"
)

// vppStartLockFile is beside the start record. Nobody deletes it: a lock on a deleted
// file would not meet the lock on the next one.
const vppStartLockFile = "start.lock"

// startLockAsksMax bounds how often lockedVPP looks again when the holder ended between
// two questions.
const startLockAsksMax = 5

// startLockHolderFn answers the PID that holds the start lock, and 0 when nobody does.
var startLockHolderFn = startLockHolder

// startLock is held by a start command from before it loads VPP, and by the VPP that it
// becomes. So it proves which process is Ze's VPP when there is no start record yet, or
// none that can be read.
type startLock struct{ descriptor int }

// startLockHeldError names the process that holds the lock, or 0 for one that ended just
// now.
type startLockHeldError struct{ pid int }

func (e *startLockHeldError) Error() string {
	return "the process " + strconv.Itoa(e.pid) + " holds the start lock"
}

func startLockBeside(recordPath string) string {
	return vppStartFiles{dir: filepath.Dir(filepath.Clean(recordPath))}.path(vppStartLockFile)
}

// lockedVPP answers the process that holds the start lock beside recordPath, and its PID.
// It answers nil when nobody does. The caller MUST release the process. An error says that
// Ze cannot tell whether a VPP of its own runs.
func lockedVPP(recordPath string) (*processWitness, int, error) {
	path := startLockBeside(recordPath)
	for range startLockAsksMax {
		pid, err := startLockHolderFn(path)
		if err != nil {
			return nil, 0, err
		}
		if pid == 0 {
			return nil, 0, nil
		}
		process, err := openProcessFn(pid)
		if errors.Is(err, errProcessEnded) {
			continue // Its lock ended with it.
		}
		if err != nil {
			return nil, 0, err
		}
		// Linux gives a PID again. This process is the holder when it still runs after
		// the kernel named its PID a second time.
		again, err := startLockHolderFn(path)
		if err != nil {
			return nil, 0, errors.Join(err, process.release())
		}
		if again == pid && !processGone(process) {
			return process, pid, nil
		}
		if err := process.release(); err != nil {
			return nil, 0, err
		}
	}
	return nil, 0, errors.New("the process that holds the start lock changed each time that Ze looked")
}
