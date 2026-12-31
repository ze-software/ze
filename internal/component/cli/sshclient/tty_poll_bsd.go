//go:build darwin || freebsd || netbsd || openbsd || dragonfly

// Design: docs/architecture/system-architecture.md -- cancellable TTY stdin polling via select on BSD/Darwin.
// Related: client.go -- copyInteractiveTTYStdin consumer loop.

package sshclient

import (
	"errors"
	"math"

	"golang.org/x/sys/unix"
)

// waitTTYReadableOrStop blocks until ttyFd is readable or stopFd wakes/closes.
// Darwin poll(2) and kqueue(2) do not reliably report readiness on /dev/tty, so
// BSD targets use select(2) and fall back to poll(2) only when an fd exceeds
// FD_SETSIZE. stopFd is always checked before ttyFd.
func waitTTYReadableOrStop(ttyFd, stopFd int) (ttyReady, stopped bool, err error) {
	if ttyFd < 0 {
		return false, false, unix.EBADF
	}
	if stopFd < 0 {
		return false, false, unix.EBADF
	}
	maxFd := max(ttyFd, stopFd)
	if maxFd >= unix.FD_SETSIZE {
		return waitTTYReadableOrStopPoll(ttyFd, stopFd)
	}

	var rfds unix.FdSet
	for {
		rfds.Zero()
		rfds.Set(ttyFd)
		rfds.Set(stopFd)
		n, selErr := unix.Select(maxFd+1, &rfds, nil, nil, nil)
		if errors.Is(selErr, unix.EINTR) {
			continue
		}
		if selErr != nil {
			return false, false, selErr
		}
		if n == 0 {
			continue
		}
		if rfds.IsSet(stopFd) {
			return false, true, nil
		}
		if rfds.IsSet(ttyFd) {
			return true, false, nil
		}
	}
}

func waitTTYReadableOrStopPoll(ttyFd, stopFd int) (ttyReady, stopped bool, err error) {
	if ttyFd > math.MaxInt32 {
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
