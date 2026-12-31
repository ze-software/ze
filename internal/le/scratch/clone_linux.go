//go:build linux

// Design: docs/contributing/running-commands.md -- "When the disk is full", identical named builds share their content
// Overview: launchershare.go -- the store trim step that clones
package scratch

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// cloneFile makes target a copy-on-write clone of source: both share their
// blocks until one is written. target MUST NOT exist. A filesystem that cannot
// clone answers an error cannotClone recognizes, and leaves an empty target the
// caller MUST remove.
func cloneFile(source, target string) error {
	input, err := os.Open(source) //nolint:gosec // a named build under the checkout's bin/
	if err != nil {
		return err
	}
	defer input.Close() //nolint:errcheck // opened for reading only

	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the staging name beside a named build
	if err != nil {
		return err
	}
	if err := unix.IoctlFileClone(int(output.Fd()), int(input.Fd())); err != nil {
		return errors.Join(fmt.Errorf("clone %s: %w", source, err), output.Close())
	}
	return output.Close()
}
