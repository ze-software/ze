//go:build !darwin && !linux

// Design: docs/contributing/running-commands.md -- "When the disk is full", identical named builds share their content
// Overview: launchershare.go -- the store trim step that clones
package scratch

import "errors"

// cloneFile answers that this platform cannot clone, so no build is shared.
func cloneFile(_, _ string) error { return errors.ErrUnsupported }
