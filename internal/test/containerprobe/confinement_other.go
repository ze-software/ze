// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: confinement_linux.go -- the Linux observation and judgment

//go:build !linux

package main

import (
	"errors"
	"fmt"
	"syscall"

	"golang.org/x/sys/unix"
)

// readTermios is the ioctl that reads the terminal settings.
const readTermios = unix.TIOCGETA

// filterAnswers needs Linux: no other system has the filter or the calls.
func filterAnswers() (unshare, above syscall.Errno) {
	return syscall.ENOSYS, syscall.ENOSYS
}

// observeConfinement needs Linux: a container runs only there.
func observeConfinement() (string, error) {
	return "", errors.New("the confinement facts are read on Linux only")
}

// confined needs Linux: a container runs only there.
func confined(_, _ string) bool {
	fmt.Println("probe: FAIL the confinement is judged on Linux only")
	return false
}
