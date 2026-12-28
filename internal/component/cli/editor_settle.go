// Design: docs/architecture/config/change-file-structural-ops.md -- an account finishes its own unfinished commit first
// Detail: editor_overridden.go -- finishes what a forced commit took from this account
// Detail: editor_publishing_note.go -- a commit writes the note, and settles it when publication answers an error
// Related: editor_session_cleanup.go -- cleanupSessionFiles, which takes out what a commit published
// Related: editor_saved_draft.go -- the record that holds the notes
// Related: editor_draft_rebuild.go -- a rebuild leaves out the operations of an unfinished commit

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// noteState says what became of the commit that a `# ze-publishing` note is of.
type noteState uint8

const (
	// noteNone is the zero value: the session has no note.
	noteNone noteState = iota
	// noteHappened: the stored configuration is the text the commit was to
	// publish. Its changes are pending for nobody.
	noteHappened
	// noteRunning: that text is staged, so the daemon still applies it.
	noteRunning
	// noteNeither: nobody can tell whether the commit was published. The
	// configuration can have been replaced since, by the very text the commit
	// had replaced.
	noteNeither
)

// errCommitRunning is in the chain of every refusal over a commit that the
// daemon still applies.
var errCommitRunning = errors.New("the daemon has not answered yet")

// publication is what a note is judged against. The zero digest stands for a
// configuration that is not stored, and for a candidate that is not staged.
type publication struct {
	stored    config.TextDigest
	candidate config.TextDigest
}

func (p publication) judge(note config.PublishingNote) noteState {
	published, named := note.Published()
	if !named {
		return noteNeither
	}
	if p.stored == published {
		return noteHappened
	}
	if p.candidate == published {
		return noteRunning
	}
	return noteNeither
}

// readPublication reads the staged text, and then the stored one. In that order
// a reader without the lock cannot miss both while a commit is being published.
//
// A candidate of an editor that publishes in its own store is no running commit:
// no daemon applies it.
func (e *Editor) readPublication(reader savedDraftReader) (publication, error) {
	if stage, loading := reader.(*loadStage); loading {
		reader = stage.guard // The stage refuses the reads of the history.
	}
	guard, locked := reader.(storage.WriteGuard)
	var against publication
	if !e.offlinePromotion {
		candidate, staged, err := e.readStaged(guard, locked)
		if err != nil {
			return publication{}, fmt.Errorf("read the staged configuration: %w", err)
		}
		if staged {
			against.candidate = config.DigestText(candidate)
		}
	}
	var stored []byte
	var err error
	if locked {
		stored, err = storage.ReadAuthorityConfigWithGuard(e.store, guard, e.originalPath)
	} else {
		stored, err = storage.ReadAuthorityConfig(e.store, e.originalPath)
	}
	if err == nil {
		against.stored = config.DigestText(stored)
		return against, nil
	}
	if configAbsent(err) {
		return against, nil
	}
	return publication{}, fmt.Errorf("read the stored configuration: %w", err)
}

func (e *Editor) readStaged(guard storage.WriteGuard, locked bool) (candidate []byte, staged bool, err error) {
	if locked {
		return storage.ReadCandidateConfigWithGuard(e.store, guard, e.originalPath)
	}
	candidate, _, staged, err = storage.ReadCandidateConfig(e.store, e.originalPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil // Published or refused since its pointer was read.
	}
	return candidate, staged, err
}

// stateOf judges the note of sessionID.
func (d savedDraft) stateOf(sessionID string) noteState {
	note, found := d.record.NoteOf(sessionID)
	if !found {
		return noteNone
	}
	return d.against.judge(note)
}

// published answers the sessions whose noted commit is the stored configuration.
func (d savedDraft) published() []string {
	var sessions []string
	for i := range d.record.Publishing {
		session := d.record.Publishing[i].Session()
		if d.stateOf(session) == noteHappened {
			sessions = append(sessions, session)
		}
	}
	return sessions
}

// settleTaken records in the changes that the commit of sessionID takes that it
// happened, when it did. Their owners are still to be told once the note is gone.
func (d savedDraft) settleTaken(sessionID string) {
	if d.stateOf(sessionID) == noteHappened {
		d.record.SettleOverridden(sessionID)
	}
}

// dropIdleNotes drops the note of each session that has nothing saved any more.
// Every change of a commit is in the draft, so there is nothing left to ask.
func (d savedDraft) dropIdleNotes() {
	for _, note := range slices.Clone(d.record.Publishing) {
		d.settleTaken(note.Session())
		if !d.holds(note.Session()) {
			d.record.DropNote(note.Session())
		}
	}
}

func sessionUser(sessionID string) string {
	user, _, _ := strings.Cut(sessionID, "@")
	return user
}

// settle finishes what earlier commits of this account left behind, and answers
// how the noted commit of the current session stands. It MUST run before the
// account does anything with its change file. The caller MUST hold guard, the
// config lock. A repeat changes nothing.
//
// A commit that was published is cleaned up. For one that is neither published
// nor running, the operation lines that its cleanup had taken out of the change
// file are put back from the draft: without them a forced commit would publish
// the saved settings and not the renames they belong to.
//
// What the forced commit of another account took from this one, and could not
// finish, goes as well (finishOverridden).
func (e *Editor) settle(guard storage.WriteGuard) (noteState, error) {
	if e.session == nil {
		return noteNone, nil
	}
	path := DraftPath(e.originalPath)
	data, err := guard.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return noteNone, nil
	}
	if err != nil {
		return noteNone, fmt.Errorf("read saved draft %s: %w", path, err)
	}
	if !mayOweSettling(data) {
		return noteNone, nil
	}
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return noteNone, err
	}
	return e.settleSaved(guard, saved)
}

// mayOweSettling reports whether data, the text of a saved draft, can hold
// something for settle to finish.
func mayOweSettling(data []byte) bool {
	return config.MayHoldPublishingNote(data) || config.MayHoldOverriddenChange(data)
}

// settleForEdit is settle for an edit, which is recorded even when nobody can
// tell what is saved. It refuses an edit beside a commit that is not finished.
func (e *Editor) settleForEdit(guard storage.WriteGuard) error {
	data, err := guard.ReadFile(DraftPath(e.originalPath))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && !mayOweSettling(data) {
		return nil
	}
	saved, known := e.readStoredDraftForEdit(guard) // Logs a draft that nobody can read.
	// refuse-by-default: guards Editor.loadStaged -- an edit goes to the change file, and a draft that nobody can read must not stop it
	if !known {
		return nil
	}
	state, err := e.settleSaved(guard, saved)
	if err != nil {
		return err
	}
	switch state {
	case noteNone, noteHappened:
		return nil
	case noteRunning:
		return refuseWhileCommitRuns("")
	case noteNeither:
		commands := e.sessionCommands()
		return opererr.New("an earlier commit of yours did not finish, so this edit was not recorded",
			unfinishedWhy+". "+commands.ways(), commands.answers())
	default:
		panic("BUG: unknown state of a commit note")
	}
}

func (e *Editor) settleSaved(guard storage.WriteGuard, saved savedDraft) (noteState, error) {
	files, err := e.readSettling(guard, saved)
	if err != nil {
		return noteNone, err
	}
	cleaned, err := e.finishPublished(guard, files.saved)
	if err != nil {
		return noteNone, err
	}
	if cleaned {
		if saved, err = e.readSavedDraft(guard); err != nil {
			return noteNone, err
		}
		if files, err = e.readSettling(guard, saved); err != nil {
			return noteNone, err
		}
	}
	finished, err := e.finishOverridden(guard, &files)
	if err != nil {
		return noteNone, err
	}
	if finished {
		// The screen still has the change that went.
		if err := e.refreshAfterDiscard(guard); err != nil {
			return noteNone, err
		}
		if saved, err = e.readSavedDraft(guard); err != nil {
			return noteNone, err
		}
		if files, err = e.readSettling(guard, saved); err != nil {
			return noteNone, err
		}
	}
	if err := e.restoreUnfinished(guard, &files); err != nil {
		return noteNone, err
	}
	return files.saved.stateOf(e.session.ID), nil
}

// readSettling reads the change file of the account beside saved, whose lines
// then follow a resume that stopped halfway.
func (e *Editor) readSettling(guard storage.WriteGuard, saved savedDraft) (resumeFiles, error) {
	files := resumeFiles{saved: saved, path: ChangePath(e.originalPath, e.session.User)}
	var err error
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	if err != nil {
		return resumeFiles{}, err
	}
	files.saved.record.FollowOwners(files.ops)
	return files, nil
}

// finishPublished cleans up each published commit of this account, and reports
// whether there was one.
func (e *Editor) finishPublished(guard storage.WriteGuard, saved savedDraft) (cleaned bool, err error) {
	for _, session := range saved.published() {
		if sessionUser(session) != e.session.User {
			continue
		}
		if err := e.cleanupSessionFiles(guard, session); err != nil {
			return cleaned, fmt.Errorf("finish an earlier commit: %w", err)
		}
		cleaned = true
		if e.meta != nil {
			e.meta.RemoveSession(session)
		}
		if session != e.session.ID {
			continue
		}
		e.markCommitted()
		if config.DigestText([]byte(e.originalContent)) == saved.against.stored {
			continue
		}
		// The commit was answered as failed, so the view is of the text before it.
		if err := e.reloadSessionView(guard); err != nil {
			return cleaned, err
		}
	}
	return cleaned, nil
}

// restoreUnfinished puts the lines of each unfinished commit of this account
// that the draft lists and the change file lacks back into the change file.
func (e *Editor) restoreUnfinished(guard storage.WriteGuard, files *resumeFiles) error {
	record := files.saved.record
	restored := false
	for i := range record.Publishing {
		session := record.Publishing[i].Session()
		if sessionUser(session) != e.session.User {
			continue
		}
		if files.saved.stateOf(session) != noteNeither {
			continue
		}
		filed := &config.DraftRecord{Held: files.ops}
		if missing := filed.NewOperations(session, record.Held); len(missing) != 0 {
			files.ops = append(slices.Clone(files.ops), missing...)
			restored = true
		}
		baseline := record.Baseline(session)
		if baseline == config.ChangeBaselineExisting {
			continue
		}
		if files.meta.Baseline(session) != config.ChangeBaselineExisting {
			continue
		}
		owner, err := ownerOf(session)
		if err != nil {
			return err
		}
		files.meta.SetBaseline(owner, baseline)
		restored = true
	}
	if !restored {
		return nil
	}
	guard.SetModifier(e.session.ID)
	if err := e.writeChangeFileRemainder(guard, files.path, files.tree, files.meta, files.ops); err != nil {
		return fmt.Errorf("restore the changes of an unfinished commit: %w", err)
	}
	return nil
}

// settleForCommit is settle for a commit. It refuses beside a commit that still
// runs, and, unless force is set, over one that did not finish. The answer says
// how the earlier commit stands. The caller MUST hold guard.
func (e *Editor) settleForCommit(guard storage.WriteGuard, force bool) (noteState, error) {
	state, err := e.settle(guard)
	if err != nil {
		return noteNone, fmt.Errorf("commit: %w", err)
	}
	switch state {
	case noteNone, noteHappened:
		return state, nil
	case noteRunning:
		return state, refuseWhileCommitRuns("")
	case noteNeither:
		if force {
			return state, nil
		}
		return state, e.refuseUnfinished(guard)
	default:
		panic("BUG: unknown state of a commit note")
	}
}

// settleBeforeCommit is settleForCommit under a lock of its own. A commit calls
// it first, because its checks read what is pending without the lock.
func (e *Editor) settleBeforeCommit(force bool) error {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("commit lock: %w", err)
	}
	if _, err := e.settleForCommit(guard, force); err != nil {
		guard.Release() //nolint:errcheck // The refusal is the answer.
		return err
	}
	if err := guard.Release(); err != nil {
		return fmt.Errorf("commit unlock: %w", err)
	}
	return nil
}

// unfinishedWhy is in every message about an unfinished commit. What to type is
// in SessionCommands.
const unfinishedWhy = "Ze cannot tell whether that commit was applied, because the daemon stopped before it answered, " +
	"or the configuration was replaced since"

// refuseWhileCommitRuns refuses beside a commit that the daemon still applies:
// that of sessionID, or the operator's own when it is empty.
func refuseWhileCommitRuns(sessionID string) *opererr.Error {
	const why = "it ends when the daemon has answered. If ze stopped before it answered, it ends when ze starts again"
	const fix = "wait for the commit to end, then run the command again"
	if sessionID == "" {
		return opererr.Wrap(errCommitRunning, "your commit is still being applied", why, fix)
	}
	var problem textbuf.Buffer
	return opererr.Wrap(errCommitRunning,
		problem.Str("the commit of session ").Str(sessionID).Str(" is still being applied").String(), why, fix)
}

// refuseUnfinished refuses a commit over one that did not finish, and lists the
// changes of that one. Every change of the session is of it, because no edit is
// recorded beside it.
func (e *Editor) refuseUnfinished(guard storage.WriteGuard) error {
	pending, err := e.readPendingDiscardChanges(guard, e.session.User, e.session.Origin)
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	pending = slices.DeleteFunc(pending, func(change config.PendingChange) bool { return change.SessionID != e.session.ID })
	changes, err := RenderPendingChanges(e.schema, contractChanges(pending))
	if err != nil {
		return fmt.Errorf("commit: list the changes of the earlier one: %w", err)
	}
	commands := e.sessionCommands()
	var why textbuf.Buffer
	why.Str(unfinishedWhy).Str(". These changes may already have been applied:\n").
		Str(strings.TrimRight(changes, "\n")).Byte('\n').Str(commands.ways())
	return opererr.New("an earlier commit of yours did not finish, so nothing was committed", why.String(), commands.answers())
}

// unfitOperation is a recorded operation that does not fit the configuration
// that its commit applies it to.
type unfitOperation struct {
	op    config.StructuralOp
	cause error
}

func (u *unfitOperation) Error() string { return u.cause.Error() }
func (u *unfitOperation) Unwrap() error { return u.cause }

// unfitAfter answers err, from applying the changes of a commit. When the commit
// was forced over an unfinished one, earlier says so, and the answer names the
// command that drops the one change which does not fit (SessionCommands).
func (e *Editor) unfitAfter(earlier noteState, err error) error {
	if earlier != noteNeither {
		return err
	}
	unfit, found := errors.AsType[*unfitOperation](err)
	if !found {
		return err
	}
	path := unfit.op.SourcePath(e.schema) // A member operation has its member in it.
	var problem textbuf.Buffer
	problem.Str("your change at ").Str(path).Str(" does not fit the configuration as it is now, so nothing was committed")
	return opererr.Wrap(err, problem.String(),
		"it is from an earlier commit of yours that did not finish, and it may already have been applied",
		e.sessionCommands().dropOne(path))
}

// UnfinishedCommitNotice answers what the operator has to be told of a commit
// of this account and origin that did not finish. It is empty when there is
// none. A draft that cannot be read is DraftNotice's to report.
func (e *Editor) UnfinishedCommitNotice() string {
	if e.session == nil {
		return ""
	}
	// refuse-by-default: guards Model.OfferResume -- an editor with no store has no draft, so no commit of it left a note
	if e.store == nil {
		return ""
	}
	saved, noted := e.readNoted(e.store)
	// refuse-by-default: guards Model.OfferResume -- a draft without a note has no unfinished commit, and DraftNotice reports one that cannot be read
	if !noted {
		return ""
	}
	if saved.stateOf(e.session.ID) == noteNeither {
		var notice textbuf.Buffer
		return notice.Str("An earlier commit of yours did not finish. ").Str(unfinishedWhy).Str(". ").
			Str(e.sessionCommands().ways()).Str(".\n").String()
	}
	sessions := make([]string, 0, len(saved.record.Publishing))
	for i := range saved.record.Publishing {
		sessions = append(sessions, saved.record.Publishing[i].Session())
	}
	var notice textbuf.Buffer
	for _, session := range e.session.OrphanedSessions(sessions) {
		if saved.stateOf(session) != noteNeither {
			continue
		}
		notice.Str("The last commit of your earlier session ").Str(session).Str(" did not finish. ").Str(unfinishedWhy).
			Str(". Take its changes over with resume session ").Str(session).Str(". Then ").Str(e.sessionCommands().ways()).Str(".\n")
	}
	return notice.String()
}

// readNoted reads the saved draft for a reader that only asks after its notes
// and the changes that a forced commit took. noted is false when it holds no
// note, and when it cannot be read, which is logged. saved.record is nil when it
// was not read.
func (e *Editor) readNoted(reader savedDraftReader) (saved savedDraft, noted bool) {
	data, err := reader.ReadFile(DraftPath(e.originalPath))
	if err != nil {
		return savedDraft{}, false // Whoever shows or changes the draft reports it.
	}
	if !mayOweSettling(data) {
		return savedDraft{}, false
	}
	saved, err = e.readSavedDraft(reader)
	if err != nil {
		draftLogger.Warn("saved draft not read; the changes of a commit that did not finish count as pending",
			"code", diagnostic.CodeDoctorStoreIntegrity, "path", DraftPath(e.originalPath), "error", err)
		return savedDraft{}, false
	}
	return saved, len(saved.record.Publishing) != 0
}

// publishedSessions answers the sessions whose changes are in the stored
// configuration, and only wait for the cleanup of their commit. They are
// pending for nobody.
func (e *Editor) publishedSessions(reader savedDraftReader) []string {
	if reader == nil {
		return nil
	}
	// refuse-by-default: guards Editor.pendingChanges -- the store of a loose file holds its history alone, and no draft
	if e.looseFile {
		return nil
	}
	saved, noted := e.readNoted(reader)
	// refuse-by-default: guards Editor.pendingChanges -- with no note, or a draft that nobody can read, every change is still shown as pending
	if !noted {
		return nil
	}
	return saved.published()
}
