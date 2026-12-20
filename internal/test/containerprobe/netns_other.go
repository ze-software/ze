// Design: docs/architecture/container/network.md -- the container network a container dials out of
// Related: netns_linux.go -- the Linux entry into a container's namespace

//go:build !linux

package main

import "errors"

// enterNetwork refuses: only Linux has network namespaces to enter.
func enterNetwork(string) error {
	return errors.New("entering a network namespace needs Linux")
}
