// Design: docs/architecture/config/yang-config-design.md -- API session in-memory delta tracking and commit
// Overview: editor.go -- editor state and lifecycle
package cli

import (
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// EnableDeltaTracking switches the editor into in-memory delta-tracking mode
// for API config sessions (REST, gRPC, and gNMI).
func (e *Editor) EnableDeltaTracking() {
	e.deltaTracking = true
}

// StageDeltaCandidate validates the candidate, evaluates the management commit
// lockout guard, and stages a timestamped candidate revision in storage.
func (e *Editor) StageDeltaCandidate(
	stamp time.Time,
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (content, version string, warnings []string, err error) {
	if err := e.checkDeltaPreconditions(origin, validate); err != nil {
		return "", "", nil, err
	}
	return e.StageCandidate(stamp)
}

// CommitDelta validates the candidate, evaluates the management commit lockout
// guard, and saves the configuration.
func (e *Editor) CommitDelta(
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) ([]string, error) {
	if err := e.checkDeltaPreconditions(origin, validate); err != nil {
		return nil, err
	}
	return e.Save()
}

// ClearCandidate removes any staged candidate revision from storage.
// When the editor has no backing store, it is a no-op and returns nil.
func (e *Editor) ClearCandidate() error {
	if e.store == nil {
		return nil
	}
	return storage.ClearCandidate(e.store, e.originalPath)
}

func (e *Editor) checkDeltaPreconditions(
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) error {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return err
		}
	}
	prevMap, candMap, err := e.LockoutConfigMaps()
	if err != nil {
		return err
	}
	return sourceaccess.CheckCommitLockout(origin, prevMap, candMap)
}
