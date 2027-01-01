//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- pidfs identity capture before execing VPP.
package vpp

import (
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
