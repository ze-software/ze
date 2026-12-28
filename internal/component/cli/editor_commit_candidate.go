// Design: docs/architecture/config/change-file-structural-ops.md -- a commit asks before it validates
// Related: editor_commit_questions.go -- askForCommit, which every commit repeats under its own lock
// Related: editor_draft_rebuild.go -- rebuildDraft, with the operations of the unfinished commit
// Related: editor_view.go -- readPending, and the view that leaves those operations out

package cli

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// CommitCandidate answers the text that a commit of this session has to
// validate. It first finishes what earlier commits of the account left behind,
// so it refuses as the commit would: beside one that the daemon still applies,
// and, unless force is set, over one that did not finish. What the commit would
// ask about comes next, as a *contract.ConflictError, and with force that is only
// a change that does not fit the configuration. A caller that
// validates before it commits MUST call it with the force of that commit, and
// MUST read OriginalContent after it, because finishing an earlier commit can
// move the committed text. The commit repeats these checks under its own lock.
//
// The text is what the commit publishes: the committed configuration with the
// changes of this session alone. It differs from the view (WorkingContent) in
// two ways. The view of a shared draft has what colleagues saved, which must
// neither refuse this commit nor hide a mistake in it. The view also leaves out
// the operations of an unfinished commit, which a forced commit applies.
func (e *Editor) CommitCandidate(force bool) (string, error) {
	if e.session == nil {
		return e.WorkingContent(), nil
	}
	// refuse-by-default: guards Model.runCommitSession -- an editor with no store has no draft, so no commit of it left a note
	if e.store == nil {
		return e.WorkingContent(), nil
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return "", fmt.Errorf("commit lock: %w", err)
	}
	content, err := e.commitCandidate(guard, force)
	if err != nil {
		guard.Release() //nolint:errcheck // The refusal is the answer.
		return "", err
	}
	if err := guard.Release(); err != nil {
		return "", fmt.Errorf("commit unlock: %w", err)
	}
	return content, nil
}

func (e *Editor) commitCandidate(guard storage.WriteGuard, force bool) (string, error) {
	conflicts, err := e.askForCommit(guard, force, false)
	if err != nil {
		return "", err
	}
	if len(conflicts) != 0 {
		return "", &contract.ConflictError{Conflicts: conflicts}
	}
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}
	view, err := e.readPending(guard, saved, e.session.User, e.session.ID)
	if err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}
	tree, err := e.rebuildDraft(draftRebuild{
		committed: view.committed, saved: view.saved, session: e.session.ID, candidate: e.tree,
		alone: true, unfinished: true,
	})
	if err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}
	return config.SerializeSetWithMeta(tree, e.ownMetadata(view.owners()), e.schema), nil
}
