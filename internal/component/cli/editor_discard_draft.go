// Design: docs/architecture/config/change-file-structural-ops.md -- the removal of a saved draft that nobody can read
// Related: editor_commit.go -- DiscardPending, and reloadSessionView
// Related: editor_saved_draft.go -- unreadableDraft, the refusal that names the command
// Related: editor_unread_text.go -- what can still be told of the draft
// Related: model_commands_commit.go -- discardSavedDraft, which writes the audit row

package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// earlierCommitForgotten is for a draft that can hold the note of a commit that
// did not finish. It follows another sentence.
const earlierCommitForgotten = ". An earlier commit may already have been applied, and Ze will not ask about it again"

// discardSaved answers `discard saved all`. It removes a saved draft that nobody
// can read, once request confirms it, and refuses any other draft. warning says
// what is still wrong after the removal.
//
// It reads no change file before the removal, and finishes no earlier commit:
// both need the draft, and the change file of the user can be damaged too. The
// removal is its only write, so a stop leaves all of the draft or nothing.
func (e *Editor) discardSaved(request contract.DiscardRequest) (warning string, err error) {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return "", fmt.Errorf("discard lock: %w", err)
	}
	removed := false
	defer func() {
		// The store in a file writes the removal when the lock goes.
		released := guard.Release()
		if released == nil {
			return
		}
		if !removed {
			return // Nothing was to be written, and the answer says why.
		}
		warning, err = "", e.draftNotRemoved(released)
	}()

	saved, err := e.readSavedDraft(guard)
	if err == nil {
		return "", refuseSavedDiscard(saved.present)
	}
	unread, found := errors.AsType[*unreadText](err)
	if !IsUnreadableDraft(err) {
		found = false
	}
	if !found {
		return "", opererr.Wrap(err, "the saved draft was not removed",
			"Ze removes only a draft that it cannot read, and the configuration store did not answer. Nothing was changed",
			e.sessionCommands().Check)
	}
	if !request.Force {
		return "", e.askSavedDiscard(request, unread)
	}
	if err := e.removeSavedDraft(guard); err != nil {
		return "", e.draftNotRemoved(err)
	}
	removed = true
	e.discardAudit = clearedDraftAudit(DraftPath(e.originalPath), unread.users)
	return e.showClearedDraft(guard), nil
}

func (e *Editor) draftNotRemoved(err error) *opererr.Error {
	return opererr.Wrap(err, "the saved draft could not be removed",
		"nothing else was changed. Until it is removed, nothing can be saved, committed, resumed or discarded",
		e.sessionCommands().Check)
}

// refuseSavedDiscard refuses to remove a draft that can be read, or one that is
// not there.
func refuseSavedDiscard(present bool) *opererr.Error {
	problem := "there is no saved draft to remove"
	if present {
		problem = "the saved draft can be read, so it was not removed"
	}
	return opererr.New(problem,
		"discard saved all is only for a draft that cannot be read, because it drops what every user saved",
		cmdDiscard+" "+cmdAll)
}

// askSavedDiscard says what the removal of the draft drops. It shows nothing of
// the damaged line, which can hold a secret.
func (e *Editor) askSavedDiscard(request contract.DiscardRequest, unread *unreadText) *contract.DiscardQuestion {
	var problem, why textbuf.Buffer
	problem.Str("removing the saved draft ").Str(DraftPath(e.originalPath)).
		Str(" drops what every user saved in it, so nothing was removed")
	if unread.line == 0 {
		why.Str("it does not start as a saved draft does. ")
	} else {
		why.Str("line ").Int(int64(unread.line)).Str(" of it cannot be read. ")
	}
	if len(unread.users) == 0 {
		why.Str("It names no user that can be read")
	} else {
		why.Str("It names ").Join(unread.users, ", ").
			Str(", and others can be missing from this list, because a line whose start cannot be read names nobody")
	}
	if len(unread.plugins) != 0 {
		why.Str(". ").Str(pluginDoubt(unread.plugins))
	}
	why.Str(". Changes that were not saved stay pending")
	if unread.mayHoldNote {
		why.Str(earlierCommitForgotten)
	}
	question := &contract.DiscardQuestion{
		Request: request, Problem: problem.String(), Why: why.String(),
		Command: discardSavedCommand(request.Forced()),
	}
	for _, user := range unread.users {
		question.Lost = append(question.Lost, contract.DiscardLoss{User: user, InDraft: true})
	}
	return question
}

// discardSavedCommand answers request as the user types it.
func discardSavedCommand(request contract.DiscardRequest) string {
	return FrameFix(FixCommand{Verb: cmdDiscard, Args: request.Words()}, nil)
}

// showClearedDraft shows the configuration with what the change files still
// hold, after the draft was removed. The removal cannot fail any more, so
// warning says what the user still has to do. The caller MUST hold guard.
func (e *Editor) showClearedDraft(guard storage.WriteGuard) (warning string) {
	e.draftProblem = nil
	e.draftSaved = false
	e.sawDraft(false, time.Time{}) // This session's own removal is no news to it.
	err := e.reloadSessionView(guard)
	if errors.Is(err, errChangeFileUnparsable) {
		damaged := err
		// The view can still show the settings that went with the draft.
		if _, err = e.showPending(guard, emptySavedDraft(), ""); err == nil {
			e.dirty.Store(true)
			return opererr.Wrap(damaged, "the saved draft was removed, but your own pending changes cannot be read",
				"you can edit, save and commit again once they are dropped",
				e.sessionCommands().DiscardAll).Error()
		}
	}
	if err == nil {
		return ""
	}
	const stale = "the saved draft was removed, but the screen could not be computed again"
	if errors.Is(err, errViewNotRebuilt) {
		return opererr.Wrap(err, stale,
			"a change that is still pending can need a setting that only the draft held. No pending change was dropped",
			e.sessionCommands().DiscardAll).Error()
	}
	return opererr.Wrap(err, stale,
		"it can still show settings that went with the draft. No pending change was dropped",
		e.sessionCommands().Check).Error()
}

// clearedDraftAudit is the detail of the audit row for the removed draft at path.
func clearedDraftAudit(path string, users []string) string {
	var detail textbuf.Buffer
	detail.Str("cleared the unreadable saved draft ").Str(path).Str("; settings of: ")
	if len(users) == 0 {
		return detail.Str("no user that can be read").String()
	}
	return detail.Join(users, ", ").String()
}

// TakeDiscardAudit answers, once, what the last DiscardPending took beyond the
// changes of its own session: the unreadable draft that `discard saved all`
// removed, what `discard session` dropped (sessionAudit), or the changes of others
// that a confirmed discard took (takenAudit).
// It is empty when there was nothing of that kind. The caller of DiscardPending
// MUST put it in the audit row, because no diff of the session shows it.
func (e *Editor) TakeDiscardAudit() string {
	detail := e.discardAudit
	e.discardAudit = ""
	return detail
}
