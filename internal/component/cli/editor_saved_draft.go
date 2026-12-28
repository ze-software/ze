// Design: docs/architecture/config/change-file-structural-ops.md -- the one reader and the one writer of the shared draft
// Related: editor_draft.go -- SaveDraft, LoadDraft and checkDraftChanged
// Related: editor_draft_rebuild.go -- computes the settings from the record
// Related: editor_resume.go -- a resume moves what the draft says of a session
// Related: editor_discard_saved.go -- a discard takes the settings of a session out
// Related: editor_create_entry.go -- a discard takes the operations out
// Related: editor_session_cleanup.go -- a commit takes out what it published
// Related: editor_commit_force.go -- a forced commit takes out what it overrode

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// errDraftUnreadable is in the chain of every error about a saved draft that is
// there and cannot be read as one. What is saved is then unknown, which is not
// the same as nothing.
var errDraftUnreadable = errors.New("it is damaged, or another version of Ze wrote it")

// savedDraft is the shared draft: its settings, who saved each of them, and
// what it says about itself. Nothing in it is nil. Build it with
// readSavedDraft, and store it with writeSavedDraft.
type savedDraft struct {
	present bool // False when nothing was ever saved. The rest is then empty.
	tree    *config.Tree
	meta    *config.MetaTree
	record  *config.DraftRecord
}

// savedDraftReader is a store, or a guard of one.
type savedDraftReader interface {
	ReadFile(string) ([]byte, error)
}

func emptySavedDraft() savedDraft {
	return savedDraft{tree: config.NewTree(), meta: config.NewMetaTree(), record: &config.DraftRecord{}}
}

// readSavedDraft is the only reader of the shared draft. An error means that
// nobody knows what is saved: no caller may go on as if it were nothing. It
// wraps errDraftUnreadable when the draft was read and is not one.
func (e *Editor) readSavedDraft(reader savedDraftReader) (savedDraft, error) {
	path := DraftPath(e.originalPath)
	data, err := reader.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptySavedDraft(), nil
	}
	if err != nil {
		return savedDraft{}, fmt.Errorf("read saved draft %s: %w", path, err)
	}
	tree, meta, record, err := config.ParseDraft(string(data), config.NewSetParser(e.schema))
	if err != nil {
		return savedDraft{}, e.unreadableDraft(fmt.Errorf("%w: %w", errDraftUnreadable, err))
	}
	return savedDraft{present: true, tree: tree, meta: meta, record: record}, nil
}

// savedDraftToShow reads the settings of the shared draft for a command that
// shows or compares them. present is false when nothing was ever saved. An error
// is a refusal the operator can act on.
func (e *Editor) savedDraftToShow() (tree *config.Tree, present bool, err error) {
	// refuse-by-default: guards Model.savedSource -- an editor with no store has nowhere to save a draft, so there is none
	if e.store == nil {
		return nil, false, nil
	}
	draft, err := e.readSavedDraft(e.store)
	if err == nil {
		return draft.tree, draft.present, nil
	}
	if errors.Is(err, errDraftUnreadable) {
		return nil, false, err
	}
	return nil, false, opererr.Wrap(err, "the saved draft cannot be shown",
		"the configuration store did not answer, so nobody can tell what is saved", "run show doctor")
}

// readSavedDraftForEdit reads the shared draft for an edit, which is recorded
// even when nobody can tell what is saved. known is false then, and the draft
// is empty.
func (e *Editor) readSavedDraftForEdit(guard storage.WriteGuard) (draft savedDraft, known bool) {
	draft, err := e.readSavedDraft(guard)
	if err != nil {
		draftLogger.Warn("saved draft not read; the edit is recorded without a look at what is saved",
			"code", diagnostic.CodeDoctorStoreIntegrity, "path", DraftPath(e.originalPath), "error", err)
		return emptySavedDraft(), false
	}
	return draft, true
}

// writeSavedDraft is the only writer of the shared draft: its settings and its
// record are always one write. The record keeps the baseline of a session only
// while that session has something saved.
func (e *Editor) writeSavedDraft(guard storage.WriteGuard, draft savedDraft) error {
	for _, session := range draft.record.BaselineSessions() {
		if !draft.holds(session) {
			draft.record.DropBaseline(session)
		}
	}
	path := DraftPath(e.originalPath)
	content, err := config.SerializeDraft(draft.tree, draft.meta, draft.record, e.schema)
	if err != nil {
		return fmt.Errorf("prepare saved draft %s: %w", path, err)
	}
	if err := guard.WriteFile(path, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write saved draft %s: %w", path, err)
	}
	return nil
}

// removeSavedDraft removes the shared draft. The caller MUST have found it idle.
func (e *Editor) removeSavedDraft(guard storage.WriteGuard) error {
	path := DraftPath(e.originalPath)
	err := guard.Remove(path)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("remove saved draft %s: %w", path, err)
}

// removeIdleDraft removes the shared draft when it holds nothing of anybody.
func (e *Editor) removeIdleDraft(guard storage.WriteGuard) error {
	draft, err := e.readSavedDraft(guard)
	if err != nil {
		return err
	}
	if !draft.present {
		return nil
	}
	if !draft.idle() {
		return nil
	}
	return e.removeSavedDraft(guard)
}

// holds reports whether sessionID has a saved setting or a saved operation.
func (d savedDraft) holds(sessionID string) bool {
	if d.meta.HasSession(sessionID) {
		return true
	}
	return d.holdsOperation(sessionID)
}

func (d savedDraft) holdsOperation(sessionID string) bool {
	for i := range d.record.Held {
		if d.record.Held[i].SessionKey() == sessionID {
			return true
		}
	}
	return false
}

// sessions answers every session that the draft names as an owner. One can be
// there more than once.
func (d savedDraft) sessions() []string {
	sessions := slices.Concat(d.meta.AllSessions(), d.record.BaselineSessions())
	for i := range d.record.Held {
		sessions = append(sessions, d.record.Held[i].SessionKey())
	}
	return sessions
}

// idle reports whether the draft holds nothing that anybody still needs: no
// saved setting, no saved operation, no note of a commit and no record of an
// overridden change.
func (d savedDraft) idle() bool {
	if len(d.meta.AllSessions()) != 0 {
		return false
	}
	if len(d.record.Held) != 0 {
		return false
	}
	if d.record.Publishing != nil {
		return false
	}
	return len(d.record.Overridden) == 0
}

// setHeld makes ops the saved operations of sessionID, after those of every
// other session.
func (d savedDraft) setHeld(sessionID string, ops []config.StructuralOp) {
	d.record.KeepHeld(sessionID, nil)
	d.record.Held = append(d.record.Held, ops...)
}

// dropRecordOf takes the saved operations and the baseline of sessionID out of
// the record, and reports whether there were any.
func (d savedDraft) dropRecordOf(sessionID string) bool {
	dropped := d.record.KeepHeld(sessionID, nil)
	if d.record.Baseline(sessionID) == config.ChangeBaselineExisting {
		return dropped
	}
	d.record.DropBaseline(sessionID)
	return true
}

// giveRecordTo moves the saved operations of sessions to owner, each in its
// place, and makes joined the baseline of owner's saved changes. It reports
// whether the record has to be written for it. The settings MUST have their new
// owner already.
func (d savedDraft) giveRecordTo(owner config.MetaEntry, sessions []string, joined config.ChangeBaseline) bool {
	found := false
	before := d.record.Baseline(owner.SessionKey())
	for i := range d.record.Held {
		op := &d.record.Held[i]
		if !slices.Contains(sessions, op.SessionKey()) {
			continue
		}
		op.User, op.Source, op.Time = owner.User, owner.Source, owner.Time
		found = true
	}
	for _, session := range d.record.BaselineSessions() {
		if slices.Contains(sessions, session) {
			d.record.DropBaseline(session)
			found = true
		}
	}
	d.record.SetBaseline(owner, joined)
	if before == joined {
		return found
	}
	if d.holds(owner.SessionKey()) {
		return true
	}
	return found
}

// unreadableDraft refuses an action over a saved draft that cannot be read.
// cause MUST wrap errDraftUnreadable.
func (e *Editor) unreadableDraft(cause error) *opererr.Error {
	path := DraftPath(e.originalPath)
	var problem, fix textbuf.Buffer
	problem.Str("the saved draft ").Str(path).Str(" cannot be read")
	const why = "it holds what every user saved, so nothing can be saved, committed, resumed or discarded until it is cleared. " +
		"Clearing it drops those saved settings, and leaves the changes that are not saved yet"
	if e.draftClear != "" {
		return opererr.Wrap(cause, problem.String(), why, e.draftClear)
	}
	fix.Str("ze data rm ").Str(configtext.QuoteCommandWord(zefs.KeyFileActive.Key(filepath.Base(path))))
	return opererr.Wrap(cause, problem.String(),
		why+". The command works only while the daemon is stopped, because a running daemon owns the store", fix.String())
}

// SetDraftClearCommand names the command that removes the saved draft of this
// editor's configuration, for a store other than the one the daemon serves. A
// refusal over an unreadable draft prints it as the fix.
func (e *Editor) SetDraftClearCommand(command string) {
	e.draftClear = command
	if refusal, found := errors.AsType[*opererr.Error](e.draftProblem); found {
		if errors.Is(refusal, errDraftUnreadable) {
			e.draftProblem = e.unreadableDraft(refusal.Unwrap())
		}
	}
}

// loadDraftAtOpen shows the saved draft in an editor that opens. A session
// opens on the committed configuration when the draft is not readable, and
// DraftNotice says so: the operator needs the editor to see what is there. A
// store that does not answer still refuses.
func (e *Editor) loadDraftAtOpen() error {
	if e.LoadDraft() {
		return nil
	}
	if errors.Is(e.draftProblem, errDraftUnreadable) {
		return nil
	}
	return e.draftProblem
}

// DraftNotice answers what the operator has to be told of a saved draft that
// this editor could not show, with the command that clears it. It is empty
// when the draft was read, or when there is none.
func (e *Editor) DraftNotice() string {
	if e.draftProblem == nil {
		return ""
	}
	var notice textbuf.Buffer
	return notice.Str("This session shows the configuration without what was saved to the draft:\n").
		Err(e.draftProblem).Byte('\n').String()
}

// draftProblemStatus is a draft problem on the one line of a status.
func draftProblemStatus(problem error) string {
	return strings.ReplaceAll(problem.Error(), "\n", "; ")
}
