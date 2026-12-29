// Design: docs/architecture/config/change-file-structural-ops.md -- the note of a commit that is about to publish
// Overview: editor_settle.go -- judges the note, and finishes the commit it is of
// Related: editor_commit.go -- the two commits that write it
// Related: editor_overridden.go -- the changes of others that a forced commit takes

package cli

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// stagedNote is the note of a commit that is being published. earlier is the
// note it took the place of, that of the unfinished commit which `commit now
// force` went over, with the changes of others that it was taking. over is false
// when there was none.
type stagedNote struct {
	config.PublishingNote
	earlier config.PublishingNote
	taken   []config.OverriddenChange
	over    bool
}

// notePublication writes into the shared draft that the current session is about
// to publish or stage committed, and which changes of others go with it:
// overlaps, those that the commit was forced over. The caller MUST hold guard,
// MUST have made every check that can refuse the commit, and MUST NOT publish
// after an error.
func (e *Editor) notePublication(guard storage.WriteGuard, committed []byte, overlaps []liveOverlap) (stagedNote, error) {
	note, err := e.writeNote(guard, committed, overlaps)
	if err == nil {
		return note, nil
	}
	return stagedNote{}, opererr.Wrap(err,
		"the commit was not applied, because the saved draft could not be written",
		"Ze first notes in the draft what it is about to publish, so that a commit which stops halfway is not applied twice. "+
			"The configuration is unchanged, and your changes are kept",
		e.sessionCommands().Check)
}

func (e *Editor) writeNote(guard storage.WriteGuard, committed []byte, overlaps []liveOverlap) (stagedNote, error) {
	against, err := e.readPublication(guard)
	if err != nil {
		return stagedNote{}, err
	}
	published := config.DigestText(committed)
	var note config.PublishingNote
	if against.stored.IsZero() {
		note, err = config.NewFirstPublishingNote(e.session.ID, published)
	} else {
		note, err = config.NewPublishingNote(e.session.ID, against.stored, published)
	}
	if err != nil {
		return stagedNote{}, err
	}
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return stagedNote{}, err
	}
	lines, err := e.overriddenLines(guard, saved, overlaps)
	if err != nil {
		return stagedNote{}, err
	}
	staged := stagedNote{PublishingNote: note, taken: saved.record.OverriddenBy(e.session.ID)}
	staged.earlier, staged.over = saved.record.NoteOf(e.session.ID)
	saved.record.DropNote(e.session.ID)
	saved.record.SetNote(note)
	saved.record.Overridden = append(saved.record.Overridden, lines...)
	guard.SetModifier(e.session.ID)
	return staged, e.writeSavedDraft(guard, saved)
}

// resolveFailedCommit judges a commit whose publication answered cause, from
// what is stored. An error can come after the new configuration was made active.
//
// With the text of note stored the commit succeeded: err is nil, and warning
// says what failed. With the text it was to replace still stored nothing
// happened: the note goes, and err is cause. The note of the unfinished commit
// that this one was forced over then comes back, because nobody knows more of
// that commit than before. In every other case the note stays, and the next
// commit asks. clearErr is why the candidate could not be cleared, if it could
// not: the commit can then still be taken, so the note stays too. The caller
// MUST hold guard.
func (e *Editor) resolveFailedCommit(guard storage.WriteGuard, note stagedNote, cause, clearErr error) (warning string, err error) {
	against, err := e.readPublication(guard)
	if err != nil {
		return "", errors.Join(cause, clearErr, err)
	}
	published, _ := note.Published()
	if against.stored == published {
		return opererr.Wrap(errors.Join(cause, clearErr),
			"the commit is stored as the configuration, but an error followed",
			"the changes are applied, so do not make them again", e.sessionCommands().Check).Error(), nil
	}
	if clearErr != nil {
		return "", errors.Join(cause, clearErr)
	}
	replaced, _ := note.Replaced() // The zero digest when there was no configuration.
	if against.stored != replaced {
		return "", cause
	}
	if err := e.dropNote(guard, note); err != nil {
		return "", errors.Join(cause, fmt.Errorf("take the note of the commit out of the saved draft: %w", err))
	}
	return "", cause
}

// dropNote takes note out of the draft, with the changes of others that its
// commit was taking, and puts back what it replaced.
func (e *Editor) dropNote(guard storage.WriteGuard, note stagedNote) error {
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return err
	}
	if !saved.record.DropNote(note.Session()) {
		return nil
	}
	if note.over {
		saved.record.SetNote(note.earlier)
		saved.record.Overridden = append(saved.record.Overridden, note.taken...)
	}
	return e.settleDraft(guard, saved)
}

// clearLeftCandidate clears a candidate from a store that no daemon owns. A
// commit that stopped there, or a backup of a store in which one was staged,
// leaves it behind, and nobody else would clear it: every later commit would be
// refused. That holds also when the version it names is gone. The caller MUST
// hold guard, the config lock.
func (e *Editor) clearLeftCandidate(guard storage.WriteGuard) error {
	if !e.offlinePromotion {
		return nil // The daemon is applying it, and the staging refuses.
	}
	if err := storage.ClearCandidateWithGuard(e.store, guard, e.originalPath); err != nil {
		return fmt.Errorf("clear the candidate that an earlier commit left: %w", err)
	}
	return nil
}

// SettleFailedCommit judges a staged commit of this session that the daemon
// answered with cause, and clears its candidate. A candidate that another commit
// staged stays. The caller MUST call it once after such an answer, and MUST NOT
// clear the candidate itself.
//
// A nil error says that the configuration is published in spite of cause. The
// caller MUST then go on as after a success, MarkCommittedContent included, and
// MUST report warning beside it. Otherwise err is the failure to report. The
// changes are kept, and the next commit publishes them, or asks when nobody can
// tell what became of this one.
func (e *Editor) SettleFailedCommit(cause error) (warning string, err error) {
	if e.staged == nil {
		return "", cause
	}
	note := *e.staged
	e.staged = nil
	warning, err = e.settleStaged(note, cause)
	if err == nil {
		e.lastReloadError.Store(nil)
		return warning, nil
	}
	detail := err.Error()
	e.lastReloadError.Store(&detail)
	return "", err
}

func (e *Editor) settleStaged(note stagedNote, cause error) (warning string, err error) {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return "", errors.Join(cause, fmt.Errorf("lock the configuration after the failed commit: %w", err))
	}
	published, _ := note.Published()
	clearErr := storage.ClearCandidateTextWithGuard(e.store, guard, e.originalPath, published.String())
	warning, err = e.resolveFailedCommit(guard, note, cause, clearErr)
	releaseErr := guard.Release()
	if err != nil {
		return "", errors.Join(err, releaseErr)
	}
	if releaseErr != nil {
		var both textbuf.Buffer
		warning = both.Str(warning).Str("\nrelease the configuration after the commit: ").Err(releaseErr).String()
	}
	return warning, nil
}
