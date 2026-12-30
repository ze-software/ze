// Design: docs/architecture/config/change-file-structural-ops.md -- the one reader and the one writer of the shared draft
// Related: editor_draft.go -- SaveDraft, LoadDraft and checkDraftChanged
// Related: editor_draft_rebuild.go -- computes the settings from the record
// Related: editor_resume.go -- a resume moves what the draft says of a session
// Related: editor_take_out.go -- what a discard and a forced commit take out, and settleDraft
// Related: editor_session_cleanup.go -- a commit takes out what it published
// Related: editor_overridden.go -- what a forced commit overrode
// Related: editor_discard_draft.go -- removes a draft that nobody can read
// Related: editor_settle.go -- judges the notes of commits that did not finish

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/component/cli/contract"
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
	// typed names each setting that addUnsaved added, in the order of the change
	// file. It is never stored: a save keeps the order in tree.
	typed []string
	// against is what the notes of record are judged by (stateOf), as it was when
	// the draft was read. It is empty when there was no note.
	against publication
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
		return savedDraft{}, e.unreadableDraft(fmt.Errorf("%w: %w", errDraftUnreadable, e.newUnreadDraft(data, err)))
	}
	saved := savedDraft{present: true, tree: tree, meta: meta, record: record}
	if len(record.Publishing) == 0 {
		return saved, nil
	}
	if saved.against, err = e.readPublication(reader); err != nil {
		return savedDraft{}, fmt.Errorf("judge the unfinished commits in %s: %w", path, err)
	}
	return saved, nil
}

// savedDraftToShow answers the content of the shared draft for a command that
// shows or compares it. present is false when nothing was ever saved. An error
// is a refusal the operator can act on.
//
// With operations saved, the content is rebuilt, because the settings of the
// draft file alone are not it: a member that was deleted and inserted again has
// its delete among them and its insert in the record. What a forced commit
// or a confirmed discard took is left out, because it is pending for nobody.
func (e *Editor) savedDraftToShow() (tree *config.Tree, present bool, err error) {
	// refuse-by-default: guards Model.savedSource -- an editor with no store has nowhere to save a draft, so there is none
	if e.store == nil {
		return nil, false, nil
	}
	saved, err := e.readSavedDraft(e.store)
	if err == nil {
		tree, present = saved.tree, saved.present
		if len(saved.record.Held) != 0 || len(saved.record.Overridden) != 0 {
			tree, present, err = e.savedContent()
		}
	}
	if err == nil {
		return tree, present, nil
	}
	if errors.Is(err, errDraftUnreadable) {
		return nil, false, err
	}
	return nil, false, opererr.Wrap(err, "the saved draft cannot be shown",
		"the configuration store did not answer, so nobody can tell what is saved", e.sessionCommands().Check)
}

// savedContent rebuilds the draft from the committed configuration, both read
// under one lock.
func (e *Editor) savedContent() (tree *config.Tree, present bool, err error) {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, false, fmt.Errorf("lock %s to read what is saved: %w", e.originalPath, err)
	}
	defer guard.Release() //nolint:errcheck // Nothing was written under it.
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return nil, false, err
	}
	data, err := e.readCommitted(guard)
	if err != nil {
		return nil, false, fmt.Errorf("read config %s: %w", e.originalPath, err)
	}
	committed, _, err := parseEditingConfig(string(data), e.schema)
	if err != nil {
		return nil, false, fmt.Errorf("parse config %s: %w", e.originalPath, err)
	}
	tree, err = e.rebuildDraft(draftRebuild{committed: committed, saved: e.withoutDone(guard, saved)})
	return tree, saved.present, err
}

// readSavedDraftForEdit reads what is saved and not published yet, for an edit,
// which is recorded even when nobody can tell. known is false then, and the draft
// is empty. The caller MUST NOT store the draft.
func (e *Editor) readSavedDraftForEdit(guard storage.WriteGuard) (draft savedDraft, known bool) {
	draft, known = e.readStoredDraftForEdit(guard)
	return e.withoutTaken(draft, e.takenBy(guard, draft)), known
}

func (e *Editor) readStoredDraftForEdit(guard storage.WriteGuard) (draft savedDraft, known bool) {
	draft, err := e.readSavedDraft(guard)
	if err != nil {
		draftLogger.Warn("saved draft not read; the edit is recorded without a look at what is saved",
			"code", diagnostic.CodeDoctorStoreIntegrity, "path", DraftPath(e.originalPath), "error", err)
		return emptySavedDraft(), false
	}
	return draft, true
}

// writeSavedDraft is the only writer of the shared draft: its settings and its
// record are always one write. The record keeps the baseline and the note of a
// session only while that session has something saved.
func (e *Editor) writeSavedDraft(guard storage.WriteGuard, draft savedDraft) error {
	draft.dropIdleNotes()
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
	err = guard.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		return fmt.Errorf("write saved draft %s: %w", path, err)
	}
	return nil
}

// removeSavedDraft removes the shared draft. The caller MUST have found it idle,
// or unreadable with a confirmation of the user.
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

// clone answers a copy whose owners and record can change on their own. The
// settings are shared, because only a rebuild makes others.
func (d savedDraft) clone() savedDraft {
	d.meta = d.meta.Clone()
	d.record = d.record.Clone()
	return d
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
	if len(d.record.Publishing) != 0 {
		return false
	}
	return len(d.record.Overridden) == 0
}

// setHeld makes ops the saved operations of session, in their order. One that is
// saved already keeps its place among those of the other sessions, because a
// colleague can have saved an operation over what it did. New ones that nothing
// saved follows go last. Without a new one the record stays as it is.
func (e *Editor) setHeld(draft savedDraft, session string, ops []config.StructuralOp) {
	keys, left := make([]changeKey, len(ops)), make(map[changeKey]int, len(ops))
	for i := range ops {
		keys[i] = e.operationKey(&ops[i])
		left[keys[i]]++
	}
	held := make([]config.StructuralOp, 0, len(draft.record.Held)+len(ops))
	next := 0 // The first of ops that is not in held yet. left counts from there.
	for i := range draft.record.Held {
		op := draft.record.Held[i]
		if op.SessionKey() != session {
			held = append(held, op)
			continue
		}
		key := e.operationKey(&op)
		if left[key] == 0 {
			continue // The session has it no more.
		}
		for {
			added := keys[next]
			held = append(held, ops[next])
			left[added]--
			next++
			if added == key {
				break
			}
		}
	}
	held = append(held, ops[next:]...)
	draft.record.Held = held
}

// dropRecordOf takes the saved operations, the note, the joined settings and the
// baseline of sessionID out of the record, and reports whether there were any. What a
// published commit of it took from others stays listed for them.
func (d savedDraft) dropRecordOf(sessionID string) bool {
	d.settleTaken(sessionID)
	dropped := d.record.KeepHeld(sessionID, nil)
	if d.record.DropNote(sessionID) {
		dropped = true
	}
	if d.dropJoined(func(joined *config.JoinedSetting) bool { return joined.Session() == sessionID }) {
		dropped = true
	}
	if d.record.Baseline(sessionID) == config.ChangeBaselineExisting {
		return dropped
	}
	d.record.DropBaseline(sessionID)
	return true
}

// unreadableDraft refuses an action over a saved draft that cannot be read.
// cause MUST wrap errDraftUnreadable.
func (e *Editor) unreadableDraft(cause error) *opererr.Error {
	path := DraftPath(e.originalPath)
	var text textbuf.Buffer
	problem := text.Str("the saved draft ").Str(path).Str(" cannot be read").String()
	why := "it holds what every user saved, so nothing can be saved, committed, resumed or discarded until it is cleared. " +
		"Clearing it drops those saved settings, and leaves the changes that are not saved yet"
	unread, found := errors.AsType[*unreadText](cause)
	if found && len(unread.plugins) != 0 {
		why = text.Reset().Str(why).Str(". ").Str(pluginDoubt(unread.plugins)).String()
	}
	if e.draftClear != "" {
		// That command asks nothing, so what the question of `discard saved all`
		// says of an earlier commit is said here.
		if found && unread.mayHoldNote {
			return opererr.Wrap(cause, problem, why+earlierCommitForgotten, e.draftClear)
		}
		return opererr.Wrap(cause, problem, why, e.draftClear)
	}
	if e.session == nil {
		// `discard saved all` needs a session (errNoSharedDraftHere).
		fix := text.Reset().Str("ze data rm ").Str(configtext.QuoteCommandWord(zefs.KeyFileActive.Key(filepath.Base(path)))).String()
		return opererr.Wrap(cause, problem,
			why+". The command works only while the daemon is stopped, because a running daemon owns the store", fix)
	}
	return opererr.Wrap(cause, problem, why, discardSavedCommand(contract.DiscardRequest{Saved: true}))
}

// SetDraftClearCommand names the command that removes the saved draft of this
// editor's configuration, for a session whose user cannot type
// `discard saved all`. A refusal over an unreadable draft prints it as the fix.
func (e *Editor) SetDraftClearCommand(command string) {
	e.draftClear = command
	if refusal, found := errors.AsType[*opererr.Error](e.draftProblem); found {
		if errors.Is(refusal, errDraftUnreadable) {
			e.draftProblem = e.unreadableDraft(refusal.Unwrap())
		}
	}
}

// loadDraftAtOpen shows the saved draft in an editor that opens. A session
// opens on the committed configuration when the draft is not readable, or when
// the view cannot be rebuilt from it, and DraftNotice says so: the operator
// needs the editor to see what is there. A store that does not answer still
// refuses.
func (e *Editor) loadDraftAtOpen() error {
	if e.LoadDraft() {
		return nil
	}
	if errors.Is(e.draftProblem, errDraftUnreadable) {
		return nil
	}
	if errors.Is(e.draftProblem, errViewNotRebuilt) {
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
	return UnreadDraftNotice(e.draftProblem)
}

// UnreadDraftNotice is the text of DraftNotice for problem, which MUST be the
// error of the operation that could not show the saved draft.
func UnreadDraftNotice(problem error) string {
	var notice textbuf.Buffer
	return notice.Str("This session shows the configuration without what was saved to the draft:\n").
		Err(problem).Byte('\n').String()
}

// IsUnreadableDraft reports whether err, from ResumeSession, says that nobody
// can read the saved draft. The editor then works without it, and its owner
// MUST tell the operator (UnreadDraftNotice).
func IsUnreadableDraft(err error) bool {
	return errors.Is(err, errDraftUnreadable)
}

// draftProblemStatus is a draft problem on the one line of a status.
func draftProblemStatus(problem error) string {
	return StatusLine(problem.Error())
}
