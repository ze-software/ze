//go:build linux

// Design: docs/architecture/system-architecture.md -- cancellable TTY stdin polling for SSH exec sessions.
// Related: client.go -- copyInteractiveTTYStdin consumer loop.

package sshclient

import (
	"errors"
	"math"

	"golang.org/x/sys/unix"
)

// waitTTYReadableOrStop blocks until either ttyFd has readable data/EOF or
// stopFd wakes/closes, checking stopFd (POLLIN|POLLHUP|POLLERR) before ttyFd.
func waitTTYReadableOrStop(ttyFd, stopFd int) (ttyReady, stopped bool, err error) {
	if ttyFd < 0 {
		return false, false, unix.EBADF
	}
	if ttyFd > math.MaxInt32 {
		return false, false, unix.EBADF
	}
	if stopFd < 0 {
		return false, false, unix.EBADF
	}
	if stopFd > math.MaxInt32 {
		return false, false, unix.EBADF
	}
	pfds := []unix.PollFd{
		{Fd: int32(ttyFd), Events: unix.POLLIN},  //nolint:gosec // bounds validated above
		{Fd: int32(stopFd), Events: unix.POLLIN}, //nolint:gosec // bounds validated above
	}
	for {
		n, pollErr := unix.Poll(pfds, -1)
		if errors.Is(pollErr, unix.EINTR) {
			continue
		}
		if pollErr != nil {
			return false, false, pollErr
		}
		if n == 0 {
			continue
		}
		if pfds[1].Revents&(unix.POLLIN|unix.POLLHUP|unix.POLLERR) != 0 {
			return false, true, nil
		}
		if pfds[0].Revents != 0 {
			return true, false, nil
		}
	}
}
