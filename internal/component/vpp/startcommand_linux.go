//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- pidfs identity capture before execing VPP.
package vpp

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func currentPidfdInode() (uint64, error) { return pidfdInode(os.Getpid()) }

// pidfdInode answers the identity that the kernel gives the process of pid. Another
// process that gets the number later has another identity.
func pidfdInode(pid int) (uint64, error) {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return 0, err
	}
	defer func() { _ = unix.Close(fd) }()

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return 0, err
	}
	return st.Ino, nil
}

// openProcess is openProcessFn. An ended process that nobody has waited for yet still has
// its PID, and counts as ended. So does one whose number a thread of another process has
// now: Linux answers EINVAL for such a number, and newer kernels ENOENT. Nothing else
// gives these two for a positive number without flags.
func openProcess(pid int) (*processWitness, error) {
	fd, err := unix.PidfdOpen(pid, 0)
	switch {
	case errors.Is(err, unix.ESRCH), errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOENT):
		return nil, errProcessEnded
	}
	if err != nil {
		return nil, err
	}
	return processWitnessForPIDFD(fd)
}
