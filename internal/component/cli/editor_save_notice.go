// Design: docs/architecture/config/change-file-structural-ops.md -- what a save tells the operator.
// Related: editor_commit_questions.go -- commitQuestions, which the notice is a part of.
// Related: editor_commit_unfitting.go -- unfittingChanges, the changes that do not fit.
// Related: editor_draft.go -- SaveDraft, and withOtherLogins, which sets loginsUnshown.
// Related: editor_settle.go -- UnfinishedCommitNotice.

package cli

import (
	"fmt"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// SaveNotice answers what the operator has to be told after a save: that what
// another login of the account typed is not on the screen, that the next commit
// is refused over a change that no longer fits or over an entry that is not in
// the configuration, and that an earlier commit did not finish. A save asks
// nothing, and the next commit will. It is empty when there is nothing to tell.
// The caller MUST NOT hold the lock of the store.
func (e *Editor) SaveNotice() string {
	var notice textbuf.Buffer
	if e.loginsUnshown != nil {
		notice.Str("Your changes are saved. What another login of yours typed and did not save is not shown here:\n").
			Err(e.loginsUnshown).Str("\nSave it in that login, or type discard all there.\n")
	}
	conflicts, err := e.refusedNext()
	if err != nil {
		notice.Str("As things stand now, the next commit fails: ").Err(err).Byte('\n')
	}
	if len(conflicts) != 0 {
		notice.Str(ConflictsText("As things stand now, the next commit is refused:\n", conflicts))
	}
	return notice.Str(e.UnfinishedCommitNotice()).String()
}

// refusedNext answers the questions of the next commit that a save tells about.
// What a colleague has pending, a deletion of something that changed and a value
// that moved are not among them: the commit asks about those alone.
func (e *Editor) refusedNext() ([]Conflict, error) {
	if e.session == nil {
		return nil, nil
	}
	if e.store == nil {
		return nil, nil // No store has no draft, and nothing to compare with.
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, fmt.Errorf("commit lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Nothing was written.
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return nil, err
	}
	if saved.stateOf(e.session.ID) != noteNone {
		return nil, nil // What became of that commit comes first (UnfinishedCommitNotice).
	}
	asked, err := e.commitQuestions(guard, nil)
	if err != nil {
		return nil, err
	}
	told := &commitQuestions{unfitting: asked.unfitting, unfit: asked.unfit, blocked: asked.blocked}
	for i := range asked.live {
		if asked.live[i].noticed {
			told.live = append(told.live, asked.live[i])
		}
	}
	for i := range asked.own {
		if asked.own[i].noticed {
			told.own = append(told.own, asked.own[i])
		}
	}
	return e.refusedQuestions(told, false, noteNone)
}
