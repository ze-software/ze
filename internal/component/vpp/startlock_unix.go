//go:build linux || darwin

// Design: docs/architecture/vpp-direct-start.md -- the lock that a start command holds, and the VPP that it becomes.
// Related: startlock.go -- what the lock proves
package vpp

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// takeStartLock makes this process the owner of the lock at path, or answers a
// startLockHeldError. The lock lives across execve and ends with the process.
//
// The kernel drops the lock when this process closes ANY descriptor of the file. So
// nothing in the process may open the file again, and the lock keeps a plain number: an
// os.File closes itself once nobody uses it. The number stays open across execve, and is
// the lowest free one. That is below the numbers of the memory files and of their table,
// because the lock is taken before they are made.
//
// Since Linux 5.11 the execve of a program with threads, as every Go program is, keeps the
// lock. VPP needs Linux 6.9 under Ze.
func takeStartLock(path string) (startLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return startLock{}, err
	}
	descriptor, err := unix.Open(path, unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW, 0o644)
	if err != nil {
		return startLock{}, &os.PathError{Op: "open", Path: path, Err: err}
	}
	lock := startLock{descriptor: descriptor}
	// The daemon can run as another user than VPP and has to read the file. A file that
	// another user made has its mode already.
	if err := unix.Fchmod(descriptor, 0o644); err != nil && !errors.Is(err, unix.EPERM) {
		return startLock{}, errors.Join(&os.PathError{Op: "chmod", Path: path, Err: err}, lock.release())
	}
	err = unix.FcntlFlock(uintptr(descriptor), unix.F_SETLK, wholeFileLock())
	switch {
	case err == nil:
		return lock, nil
	case errors.Is(err, unix.EAGAIN), errors.Is(err, unix.EACCES):
		holder, holderErr := lockHolder(descriptor)
		return startLock{}, errors.Join(&startLockHeldError{pid: holder}, holderErr, lock.release())
	}
	return startLock{}, errors.Join(fmt.Errorf("lock %s: %w", path, err), lock.release())
}

func (l startLock) release() error { return unix.Close(l.descriptor) }

// startLockHolder answers the PID that holds the lock at path, and 0 when nobody does.
// The start command MUST NOT call it: see takeStartLock.
func startLockHolder(path string) (pid int, failure error) {
	file, err := os.Open(path) //nolint:gosec // G304: a fixed name in Ze's run folder.
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer func() { failure = errors.Join(failure, file.Close()) }()
	return lockHolder(int(file.Fd()))
}

func lockHolder(descriptor int) (int, error) {
	lock := wholeFileLock()
	if err := unix.FcntlFlock(uintptr(descriptor), unix.F_GETLK, lock); err != nil {
		return 0, fmt.Errorf("ask who holds the start lock: %w", err)
	}
	if lock.Type == unix.F_UNLCK {
		return 0, nil
	}
	if lock.Pid <= 0 {
		return 0, errors.New("a process that this ze cannot see holds the start lock, such as one of another container")
	}
	return int(lock.Pid), nil
}

func wholeFileLock() *unix.Flock_t {
	return &unix.Flock_t{Type: unix.F_WRLCK, Whence: io.SeekStart}
}
