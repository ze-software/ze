// Design: docs/architecture/config/change-file-structural-ops.md -- the baseline kept with the pending changes
// Overview: editor_absent.go -- the baseline and the commits it refuses
// Related: editor_resume.go -- a reopened editor takes the baseline back from here

package cli

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// The baseline of an editor that may create MUST outlive the editor: an idle
// editor is evicted and a daemon restarts, while the pending changes stay in
// the store. It is kept with those changes, as a line of the change file: a
// session with pending changes and a new-config line made them over no
// configuration, one with a mixed-config line made some over none and some
// over an existing one, and one with neither line made them all over an
// existing one. A session with nothing pending has no baseline to keep.

// sessionOwner answers the metadata that names the current session.
func (e *Editor) sessionOwner() config.MetaEntry {
	return config.MetaEntry{User: e.session.User, Source: e.session.Origin, Time: e.session.StartTime}
}

// markBaseline records in a parsed change file what the current session's
// changes are made over, once an edit was added to it. The caller writes the
// file. An editor that did not ask to create edits over an existing
// configuration, so its edit beside resumed changes made over none leaves a
// mix. It writes no line of its own.
func (e *Editor) markBaseline(meta *config.MetaTree) {
	switch e.baseline {
	case baselineRequired:
		if meta.Baseline(e.session.ID) == config.ChangeBaselineNew {
			meta.SetBaseline(e.sessionOwner(), config.ChangeBaselineMixed)
		}
	case baselinePresent:
		meta.DropBaseline(e.session.ID)
	case baselineAbsent:
		meta.SetBaseline(e.sessionOwner(), config.ChangeBaselineNew)
	case baselineMixed:
		meta.SetBaseline(e.sessionOwner(), config.ChangeBaselineMixed)
	default:
		panic("BUG: unknown committed baseline")
	}
}

// baselineRecorded answers the baseline of an editor that may create and took
// over pending changes recorded as made over recorded.
func baselineRecorded(recorded config.ChangeBaseline) committedBaseline {
	switch recorded {
	case config.ChangeBaselineExisting:
		return baselinePresent
	case config.ChangeBaselineNew:
		return baselineAbsent
	case config.ChangeBaselineMixed:
		return baselineMixed
	default:
		panic("BUG: unknown change baseline")
	}
}

// takeBaseline makes the configuration, present or absent, the one the next
// commit is made over, in the store first and then in the editor, so an error
// leaves both as they were. With nothing pending no line is kept. The caller
// MUST hold guard, and MUST NOT call it on an editor that did not ask to
// create.
func (e *Editor) takeBaseline(guard storage.WriteGuard, present bool) error {
	path := ChangePath(e.originalPath, e.session.User)
	tree, meta, ops, err := e.readChangeFile(guard, path)
	if err != nil {
		return err
	}
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return err
	}
	savedPending := saved.holds(e.session.ID)
	recorded := config.ChangeBaselineExisting
	if !present {
		if savedPending || changeFileHoldsSession(meta, ops, e.session.ID) {
			recorded = config.ChangeBaselineNew
		}
	}
	// The draft goes first: until the change file is written, the next resume
	// still finds the line there.
	if savedPending && saved.record.Baseline(e.session.ID) != recorded {
		saved.record.SetBaseline(e.sessionOwner(), recorded)
		if err := e.writeSavedDraft(guard, saved); err != nil {
			return fmt.Errorf("record the configuration your saved changes were made over: %w", err)
		}
	}
	if meta.Baseline(e.session.ID) != recorded {
		meta.SetBaseline(e.sessionOwner(), recorded)
		if err := e.writeChangeFileRemainder(guard, path, tree, meta, ops); err != nil {
			return fmt.Errorf("record the configuration your changes were made over: %w", err)
		}
	}
	e.baseline = baselineOf(present)
	return nil
}

// sessionPending reports whether the current session has a pending change,
// saved in the draft or not. meta and ops MUST be its change file as read
// under guard.
func (e *Editor) sessionPending(guard storage.WriteGuard, meta *config.MetaTree, ops []config.StructuralOp) (bool, error) {
	if changeFileHoldsSession(meta, ops, e.session.ID) {
		return true, nil
	}
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return false, err
	}
	return saved.holds(e.session.ID), nil
}

// changeFileHoldsSession reports whether a parsed change file holds a change
// of sessionID. A new-config or mixed-config line is no change.
func changeFileHoldsSession(meta *config.MetaTree, ops []config.StructuralOp, sessionID string) bool {
	if meta.HasSession(sessionID) {
		return true
	}
	return slices.ContainsFunc(ops, func(op config.StructuralOp) bool { return op.SessionKey() == sessionID })
}

// joinedBaseline answers what the pending changes of sessions were made over
// once one session holds them all: the baseline they share, or the mix. A
// session with nothing pending takes no part, and with nothing pending at all
// the answer is ChangeBaselineExisting, which records no line.
func joinedBaseline(sessions []string, saved savedDraft, changes *config.MetaTree, ops []config.StructuralOp) config.ChangeBaseline {
	joined := config.ChangeBaselineExisting
	found := false
	for _, session := range sessions {
		pending := saved.holds(session)
		if !pending {
			pending = changeFileHoldsSession(changes, ops, session)
		}
		if !pending {
			continue
		}
		recorded := pendingBaseline(session, saved, changes)
		if !found {
			joined, found = recorded, true
			continue
		}
		if recorded != joined {
			return config.ChangeBaselineMixed
		}
	}
	return joined
}

// pendingBaseline answers what the pending changes of session were made over.
// The line of the change file counts. Without one, the copy that a save put in
// the draft does: a resume that stopped before its last write took the line out
// of the change file, and left the saved changes under the session.
func pendingBaseline(session string, saved savedDraft, changes *config.MetaTree) config.ChangeBaseline {
	if recorded := changes.Baseline(session); recorded != config.ChangeBaselineExisting {
		return recorded
	}
	return saved.record.Baseline(session)
}

// recordJoinedBaseline answers the joinedBaseline of the pending changes that
// sessions hold, before the current session takes them over. When some are
// saved in the draft, it also records the answer for the current session now,
// so no later write of the resume can leave saved changes under the current
// session without it: the next resume would read them as made over an existing
// configuration.
//
// sessions MUST include the current session. saved, tree, changes and ops MUST
// be the draft and the change file at path as read under guard, with no owner
// rewritten yet. The caller MUST then write the change file with the answer as
// the current session's only line.
func (e *Editor) recordJoinedBaseline(guard storage.WriteGuard, path string, sessions []string, saved savedDraft, tree *config.Tree, changes *config.MetaTree, ops []config.StructuralOp) (config.ChangeBaseline, error) {
	joined := joinedBaseline(sessions, saved, changes, ops)
	if changes.Baseline(e.session.ID) == joined {
		return joined, nil
	}
	savedElsewhere := slices.ContainsFunc(sessions, func(session string) bool {
		return session != e.session.ID && saved.holds(session)
	})
	if !savedElsewhere {
		return joined, nil
	}
	changes.SetBaseline(e.sessionOwner(), joined)
	if err := e.writeChangeFileRemainder(guard, path, tree, changes, ops); err != nil {
		return joined, fmt.Errorf("record the configuration your changes were made over: %w", err)
	}
	return joined, nil
}

// changeFileEmpty reports whether a parsed change file holds nothing to keep.
// A new-config or mixed-config line is kept: the changes it speaks for may be
// in the draft.
func changeFileEmpty(meta *config.MetaTree, ops []config.StructuralOp) bool {
	if changeFileHoldsIntent(meta, ops) {
		return false
	}
	return len(meta.BaselineSessions()) == 0
}

// changeFileHoldsIntent reports whether a parsed change file holds a change of
// any session. A new-config or mixed-config line is no change.
func changeFileHoldsIntent(meta *config.MetaTree, ops []config.StructuralOp) bool {
	if len(ops) != 0 {
		return true
	}
	return len(meta.AllSessions()) != 0
}
