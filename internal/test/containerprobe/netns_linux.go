// Design: docs/architecture/container/network.md -- the container network a container dials out of
// Related: inside.go -- the inside mode, the one caller
// Related: netns_other.go -- the refusal on every other system

//go:build linux

package main

import (
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// enterNetwork moves the calling goroutine's thread into the network
// namespace the file at path names (/proc/PID/ns/net), and keeps the
// goroutine on that thread. The thread is never unlocked: it holds the
// container's namespace until the probe exits, and the runtime discards a
// thread whose goroutine ends while locked, so no other goroutine runs there.
// A socket opened by the caller afterwards lives in the container's
// namespace, because it is opened on that thread.
func enterNetwork(path string) error {
	runtime.LockOSThread()
	namespace, err := os.Open(path) //nolint:gosec // the namespace of the container the .ci step names
	if err != nil {
		return err
	}
	defer namespace.Close()                                   //nolint:errcheck // a namespace handle, read-only
	return unix.Setns(int(namespace.Fd()), unix.CLONE_NEWNET) //nolint:gosec // a descriptor number always fits an int
}
