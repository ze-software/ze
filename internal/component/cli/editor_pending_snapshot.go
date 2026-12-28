// Design: docs/architecture/web-interface.md -- read-only discard snapshots.
// Related: editor_resume.go -- active recovery changes custody; this read does not.
// Related: editor_view.go -- readPending, the read that a view shares.

package cli

import (
	"errors"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// PendingDiscardChanges reads this account and origin's durable intent without
// assigning a session, rebinding custody or changing the editor. The editor
// remains private: callers MUST NOT publish it as an active candidate without
// SetSession and ResumeSession. The one storage guard supplies a coherent read;
// missing intent is empty, while a read, parse or release failure is an error.
func (e *Editor) PendingDiscardChanges(username, origin string) ([]contract.PendingChange, error) {
	if err := ValidateUser(username); err != nil {
		return nil, err
	}
	if e.store == nil {
		return nil, pendingDiscardFailure(storage.ErrNoStore)
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, pendingDiscardFailure(err)
	}
	changes, readErr := e.readPendingDiscardChanges(guard, username, origin)
	releaseErr := guard.Release()
	if err := errors.Join(readErr, releaseErr); err != nil {
		return nil, pendingDiscardFailure(err)
	}
	return contractChanges(changes), nil
}

func contractChanges(changes []config.PendingChange) []contract.PendingChange {
	answer := make([]contract.PendingChange, len(changes))
	for i, change := range changes {
		answer[i] = contract.PendingChange{
			User: change.User, Kind: contract.PendingChangeKind(change.Kind),
			Path: change.Path, Previous: change.Previous, Value: change.Value,
			OldPath: change.OldPath, NewPath: change.NewPath, Member: change.Member,
		}
	}
	return answer
}

func pendingDiscardFailure(err error) error {
	if errors.Is(err, errDraftUnreadable) {
		return err // It says what to run, and a second fix would hide it.
	}
	return opererr.Wrap(err,
		"Your pending configuration changes could not be read.",
		"The changes remain in storage; repair the named file or storage error before discarding them",
		"Reload /show/")
}

// readPendingDiscardChanges holds guard across every source of durable intent.
// readPending adds what the account has not saved to what it saved, as a save
// does, so a saved setting is answered at the name its entry has now. No other
// account's file is read: only this one's changes are answered. A change that
// is in both files is answered once.
func (e *Editor) readPendingDiscardChanges(guard storage.WriteGuard, username, origin string) ([]config.PendingChange, error) {
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return nil, err
	}
	view, err := e.readPending(guard, saved, username, "")
	if err != nil {
		return nil, err
	}
	draftMeta, ops := view.saved.meta, view.operations
	seen := make(map[string]bool)
	var changes []config.PendingChange
	add := func(change config.PendingChange) {
		if change.User != username {
			return
		}
		key := pendingChangeKey(change)
		if seen[key] {
			return
		}
		seen[key] = true
		changes = append(changes, change)
	}
	for _, session := range draftMeta.AllSessions() {
		for _, entry := range draftMeta.SessionEntries(e.schema, session) {
			if entry.Entry.Source != origin {
				continue
			}
			add(config.PendingChangeFromSessionEntry(entry))
		}
	}
	for i := range ops {
		if ops[i].Source != origin {
			continue
		}
		add(ops[i].PendingChange(e.schema))
	}
	config.SortPendingChanges(changes)
	return changes, nil
}
