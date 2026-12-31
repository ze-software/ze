//go:build darwin

// Design: docs/contributing/running-commands.md -- "When the disk is full", identical named builds share their content
// Overview: launchershare.go -- the store trim step that clones
package scratch

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// cloneFile makes target a copy-on-write clone of source: both share their
// blocks until one is written. target MUST NOT exist. A filesystem that cannot
// clone answers an error cannotClone recognizes, and target is not made.
func cloneFile(source, target string) error {
	if err := unix.Clonefile(source, target, unix.CLONE_NOFOLLOW|unix.CLONE_NOOWNERCOPY); err != nil {
		return fmt.Errorf("clone %s: %w", source, err)
	}
	return nil
}
