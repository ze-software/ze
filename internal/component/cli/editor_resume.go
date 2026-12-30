// Design: docs/architecture/config/change-file-structural-ops.md -- the one resume: draft, notice, change file, draft
// Detail: editor_resume_merge.go -- which setting stays, and which one asks at the commit
// Detail: editor_resume_notice.go -- what a resume says of the values it replaced
// Related: editor_resume_earlier.go -- `resume session`, which names the sessions
// Related: editor_draft_rebuild.go -- saveOperations and rebuildDraft
// Related: editor_baseline_record.go -- the baseline the reopened changes were made over.
// Related: editor_saved_draft.go -- the one reader and the one writer of the shared draft.

package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ResumeSession takes over what every earlier session of this account and
// connection origin left pending. The caller MUST assign SetSession first and
// MUST keep the editor to itself until this returns. It is not safe for
// concurrent use. After an error another attempt, by this session or a later
// one, loses nothing and applies nothing twice (resume).
//
// Over a saved draft that cannot be read it answers the refusal
// (IsUnreadableDraft), and the editor can still be used: it shows the committed
// configuration with what the account has not saved, records edits, and
// DraftNotice says why. A later call takes in what was saved. Every other error
// leaves the editor unfit to show, the refusal beside a commit that the daemon
// still applies included (errCommitRunning): the same call works once it ended.
func (e *Editor) ResumeSession() error {
	if e.session == nil {
		return errNoSessionSet
	}
	if e.store == nil {
		return resumeSessionFailure(storage.ErrNoStore)
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return resumeSessionFailure(err)
	}
	pending, resumeErr := e.resume(guard, nil)
	if err := errors.Join(resumeErr, guard.Release()); err != nil {
		return resumeSessionFailure(err)
	}
	e.openReopened(pending)
	return nil
}

func resumeSessionFailure(err error) error {
	if errors.Is(err, errDraftUnreadable) {
		return err // It says what to run, and a second fix would hide it.
	}
	if errors.Is(err, errCommitRunning) {
		return err // The same: nothing is broken, and the fix is to wait.
	}
	return opererr.Wrap(err,
		"Your preserved configuration changes could not be reopened.",
		"The pending changes remain in storage; repair the named file or storage error before reopening the candidate",
		"Reload /show/")
}

// ResumeSessionChanges takes over what the sessions in earlier left pending, in
// an editor that is open. All of them join in one step, because the order in
// which they started decides which value stays. Which sessions an operator may
// resume is ResumeEarlierSession's question. Sessions with nothing pending
// change nothing.
func (e *Editor) ResumeSessionChanges(earlier ...string) error {
	if e.session == nil {
		return errNoSessionSet
	}
	if len(earlier) == 0 {
		return nil
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return e.errResumeLockFailed(strings.Join(earlier, ", "), err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock
	pending, err := e.resume(guard, earlier)
	if err != nil {
		return err
	}
	e.dirty.Store(pending)
	return nil
}

// resumeFiles is what a resume, a discard and a forced commit change: the shared
// draft and the change file of one account, as read under one guard.
type resumeFiles struct {
	saved savedDraft
	path  string // Of the change file.
	tree  *config.Tree
	meta  *config.MetaTree
	ops   []config.StructuralOp
}

// sessions answers every session that one of the files names. One can be there
// more than once.
func (f *resumeFiles) sessions() []string {
	sessions := slices.Concat(f.saved.sessions(), f.meta.AllSessions(), f.meta.BaselineSessions())
	for i := range f.ops {
		sessions = append(sessions, f.ops[i].SessionKey())
	}
	return sessions
}

// holds reports whether session has a pending change, saved or not.
func (f *resumeFiles) holds(session string) bool {
	if f.saved.holds(session) {
		return true
	}
	return changeFileHoldsSession(f.meta, f.ops, session)
}

// filed reports whether the change file has a line of session.
func (f *resumeFiles) filed(session string) bool {
	if f.meta.Baseline(session) != config.ChangeBaselineExisting {
		return true
	}
	return changeFileHoldsSession(f.meta, f.ops, session)
}

// resume gives the current session what the sessions in earlier have pending,
// or every other session of its account and origin when earlier is nil. It
// answers whether the session then has anything pending. The caller MUST hold
// guard.
//
// It first finishes what earlier commits of the account left (settle), and
// refuses when one of the sessions has a commit that still runs. The note of a
// commit that did not finish goes to the current session (joinedNote), whose
// next commit then asks.
//
// The order of the writes is what makes a repeat safe, whichever of them fails:
//
//  1. The baseline line, when recordJoinedBaseline finds it due.
//  2. The draft: the operations of each session are saved under its own id, so
//     each acts on the saved settings of its own session only.
//  3. The notice of the values that go. The next write is the first to lose one.
//  4. The change file, with the new id. The settings of a session that started
//     after this one keep theirs: under the new id a repeat would take them for
//     older than what that session saved.
//  5. The draft, with the new id.
//  6. The change file again, when write 4 left settings under a later id.
//
// Between 4 and 5 the two files name different sessions for one operation, and
// DraftRecord.FollowOwners puts that right for whoever reads them next.
func (e *Editor) resume(guard storage.WriteGuard, earlier []string) (pending bool, err error) {
	// A draft that cannot be read is answered below, where it is read again.
	if _, err := e.settle(guard); err != nil {
		if !errors.Is(err, errDraftUnreadable) {
			return false, err
		}
	}
	data, present, err := e.readCommittedState(guard)
	if err != nil {
		return false, fmt.Errorf("read config %s: %w", e.originalPath, err)
	}
	committed, _, err := parseEditingConfig(string(data), e.schema)
	if err != nil {
		return false, fmt.Errorf("parse config %s: %w", e.originalPath, err)
	}
	files := resumeFiles{path: ChangePath(e.originalPath, e.session.User)}
	files.saved, err = e.readSavedDraft(guard)
	if errors.Is(err, errDraftUnreadable) {
		if earlier != nil {
			return false, err // The open editor keeps what it shows.
		}
		return false, e.showWithoutDraft(guard, err)
	}
	if err != nil {
		return false, err
	}
	files.saved = e.withoutDone(guard, files.saved)
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	if err != nil {
		return false, err
	}
	if earlier == nil {
		earlier = e.session.OrphanedSessions(files.sessions())
	} else if !slices.ContainsFunc(earlier, files.holds) {
		return e.dirty.Load(), nil
	}
	sessions := e.oldestFirst(earlier)
	if err := e.refuseRunning(files.saved, sessions); err != nil {
		return false, err
	}

	guard.SetModifier(e.session.ID)
	joined, err := e.recordJoinedBaseline(guard, files.path, sessions, files.saved, files.tree, files.meta, files.ops)
	if err != nil {
		return false, fmt.Errorf("resume write change file %s: %w", files.path, err)
	}
	pending = slices.ContainsFunc(sessions, files.holds)
	// Set before the writes below: one that fails can leave the resumed changes
	// with this session in an editor that stays open. With nothing pending the
	// file is taken as it is.
	if e.baseline != baselineRequired {
		e.baseline = baselineOf(present)
		if pending {
			e.baseline = baselineRecorded(joined)
		}
	}

	leaves, err := e.saveJoinedOperations(&files, sessions)
	if err != nil {
		return false, fmt.Errorf("resume: %w", err)
	}
	// Before the writes give every change to the current session.
	note, noted, err := e.joinedNote(&files, sessions)
	if err != nil {
		return false, fmt.Errorf("resume: %w", err)
	}
	drafted := slices.ContainsFunc(sessions, files.saved.holds) || namesOverridden(files.saved.record, sessions)
	if drafted {
		if err := e.writeResumedDraft(guard, committed, &files); err != nil {
			return false, err
		}
	}
	replaced, err := e.replacedSettings(leaves)
	if err != nil {
		return false, fmt.Errorf("resume: %w", err)
	}
	if err := e.tellReplaced(guard, replaced); err != nil {
		return false, err
	}

	filed := slices.ContainsFunc(sessions, files.filed)
	if filed {
		upToThis := func(session string) bool { return session <= e.session.ID }
		if err := e.joinChangeFile(guard, &files, leaves, sessions, joined, upToThis); err != nil {
			return false, err
		}
	}
	if drafted {
		if err := e.joinDraft(&files, leaves, sessions, joined); err != nil {
			return false, err
		}
		if noted {
			files.saved.record.SetNote(note)
		}
		if err := e.writeResumedDraft(guard, committed, &files); err != nil {
			return false, err
		}
	}
	if filed && slices.ContainsFunc(sessions, func(session string) bool { return session > e.session.ID && files.meta.HasSession(session) }) {
		if err := e.joinChangeFile(guard, &files, leaves, sessions, joined, everySession); err != nil {
			return false, err
		}
	}
	if err := e.reloadSessionView(guard); err != nil {
		return false, err
	}
	e.draftProblem = nil
	return pending, nil
}

func everySession(string) bool { return true }

// refuseRunning refuses a resume that would move the changes of a commit which
// the daemon still applies: its cleanup would not find them.
func (e *Editor) refuseRunning(saved savedDraft, sessions []string) error {
	for _, session := range sessions {
		if saved.stateOf(session) != noteRunning {
			continue
		}
		if session == e.session.ID {
			return refuseWhileCommitRuns("")
		}
		return refuseWhileCommitRuns(session)
	}
	return nil
}

// joinedNote answers the note of an unfinished commit that the current session
// has once it holds the changes of sessions. noted is false when none of them
// has one. The note keeps the text to publish only while all the changes are of
// that one commit: beside others, that text cannot show that all are applied.
func (e *Editor) joinedNote(files *resumeFiles, sessions []string) (note config.PublishingNote, noted bool, err error) {
	holding, notes := 0, 0
	for _, session := range sessions {
		if files.holds(session) {
			holding++
		}
		if own, found := files.saved.record.NoteOf(session); found {
			notes++
			note = own
		}
	}
	if notes == 0 {
		return config.PublishingNote{}, false, nil
	}
	if max(holding, notes) > 1 {
		note = note.WithoutPublished()
	}
	note, err = note.ForSession(e.session.ID)
	return note, err == nil, err
}

// oldestFirst answers the sessions of a resume, the current one included, by
// their start. The ids differ in their start time alone. UTC RFC3339 has second
// resolution, so an attempt that failed before can have written this very id.
func (e *Editor) oldestFirst(earlier []string) []string {
	sessions := append(slices.Clone(earlier), e.session.ID)
	slices.Sort(sessions)
	return slices.Compact(sessions)
}

// saveJoinedOperations makes the operations of each session saved ones, under
// its own id, and marks each setting that comes back with an entry another of
// the sessions removes. It changes files in memory, and answers the settings of
// the sessions.
func (e *Editor) saveJoinedOperations(files *resumeFiles, sessions []string) ([]resumedLeaf, error) {
	removals := e.resumedRemovals(files, sessions)
	for _, session := range sessions {
		if len(filterStructuralOps(files.ops, session)) != 0 {
			if err := e.saveOperations(files.saved, files.ops, session); err != nil {
				return nil, err
			}
		}
		if !files.saved.holds(session) {
			continue
		}
		// The next change-file write takes the line of the session out.
		baseline := pendingBaseline(session, files.saved, files.meta)
		if files.saved.record.Baseline(session) == baseline {
			continue
		}
		owner, err := ownerOf(session)
		if err != nil {
			return nil, err
		}
		files.saved.record.SetBaseline(owner, baseline)
	}
	leaves := e.resumedLeaves(sessions, files.saved.meta, files.meta)
	if err := e.markJoined(files.saved.record, leaves, removals); err != nil {
		return nil, err
	}
	return leaves, nil
}

// ownerOf answers the metadata that names session, whatever its account and
// origin. An origin can hold a percent sign (`fe80::1%eth0`), so the start is
// what follows the last one.
func ownerOf(session string) (config.MetaEntry, error) {
	at := strings.LastIndexByte(session, '%')
	start, err := time.Parse(time.RFC3339, session[at+1:])
	if err != nil {
		return config.MetaEntry{}, fmt.Errorf("start of session %s: %w", session, err)
	}
	user, origin, _ := strings.Cut(session[:max(at, 0)], "@")
	return config.MetaEntry{User: user, Source: origin, Time: start}, nil
}

// writeResumedDraft computes the settings of the draft from its record and
// writes both.
func (e *Editor) writeResumedDraft(guard storage.WriteGuard, committed *config.Tree, files *resumeFiles) error {
	rebuilt, err := e.rebuildDraft(draftRebuild{
		committed: committed, saved: files.saved, session: e.session.ID, candidate: e.tree,
	})
	if err != nil {
		return fmt.Errorf("resume: %w", err)
	}
	files.saved.tree = rebuilt
	if err := e.writeSavedDraft(guard, files.saved); err != nil {
		return fmt.Errorf("resume: %w", err)
	}
	return nil
}

// joinChangeFile gives the current session the operations of every session, and
// the settings of those that moves names, and writes the change file.
func (e *Editor) joinChangeFile(guard storage.WriteGuard, files *resumeFiles, leaves []resumedLeaf, sessions []string, joined config.ChangeBaseline, moves func(string) bool) error {
	files.ops = joinOperations(files.ops, sessions, e.sessionOwner())
	for _, session := range sessions {
		files.meta.DropBaseline(session)
	}
	if err := e.putUnsaved(files, leaves, sessions, moves); err != nil {
		return fmt.Errorf("resume change file %s: %w", files.path, err)
	}
	files.meta.SetBaseline(e.sessionOwner(), joined)
	for _, session := range sessions {
		if session == e.session.ID {
			continue
		}
		if !files.meta.HasSession(session) {
			continue
		}
		owner, err := ownerOf(session)
		if err != nil {
			return err
		}
		files.meta.SetBaseline(owner, joined)
	}
	if err := e.writeChangeFileRemainder(guard, files.path, files.tree, files.meta, files.ops); err != nil {
		return fmt.Errorf("resume write change file %s: %w", files.path, err)
	}
	return nil
}

// joinDraft gives the current session, in memory, everything that the draft
// says of the others, but the notes of their commits. The caller MUST set the
// joined one (joinedNote) and MUST write the draft: the writer drops the note of
// a session that holds nothing any more.
func (e *Editor) joinDraft(files *resumeFiles, leaves []resumedLeaf, sessions []string, joined config.ChangeBaseline) error {
	record := files.saved.record
	record.Held = joinOperations(record.Held, sessions, e.sessionOwner())
	for i := range leaves {
		e.putLeaf(files.saved.meta, &leaves[i], true, sessions, everySession)
	}
	for _, session := range sessions {
		record.DropBaseline(session)
	}
	record.SetBaseline(e.sessionOwner(), joined)
	settings := record.Joined
	record.Joined = nil
	for _, setting := range settings {
		if !slices.Contains(sessions, setting.Session()) {
			if !e.leftJoined(files, setting.Session()) {
				record.Joined = append(record.Joined, setting)
			}
			continue
		}
		if err := e.addJoined(record, setting.Path()); err != nil {
			return err
		}
	}
	return e.joinOverridden(record, sessions)
}

// leftJoined reports whether a joined line of session says nothing any more: a
// resume by that session, one of this account and origin with no change of its
// own, stopped before it got any. This resume has marked the same settings.
func (e *Editor) leftJoined(files *resumeFiles, session string) bool {
	if len(e.session.OrphanedSessions([]string{session})) == 0 {
		return false
	}
	return !files.holds(session)
}

// joinOperations gives owner the operations of sessions, which are in the order
// they started, each session's in the order they were typed. They take the places
// that the operations of sessions had among those of everybody else: behind them,
// they would run after what a colleague saved over them, and a resume with nothing
// new would change the draft (setHeld).
func joinOperations(ops []config.StructuralOp, sessions []string, owner config.MetaEntry) []config.StructuralOp {
	joined := make([]config.StructuralOp, 0, len(ops))
	for _, session := range sessions {
		joined = append(joined, filterStructuralOps(ops, session)...)
	}
	result := slices.Clone(ops)
	next := 0
	for i := range result {
		if !slices.Contains(sessions, result[i].SessionKey()) {
			continue
		}
		result[i] = joined[next]
		result[i].User, result[i].Source, result[i].Time = owner.User, owner.Source, owner.Time
		next++
	}
	return result
}

// showWithoutDraft makes the view of an editor that opens over a saved draft
// nobody can read: the committed configuration with what this account and
// origin has not saved, as a resume joins it. It writes nothing, and answers
// refusal, which DraftNotice then says.
func (e *Editor) showWithoutDraft(guard storage.WriteGuard, refusal error) error {
	view, err := e.readPending(guard, emptySavedDraft(), "", "")
	if err != nil {
		return err
	}
	files := resumeFiles{saved: view.saved, path: ChangePath(e.originalPath, e.session.User)}
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	if err != nil {
		return err
	}
	sessions := e.oldestFirst(e.session.OrphanedSessions(files.sessions()))
	leaves := e.resumedLeaves(sessions, files.saved.meta, files.meta)
	if err := e.putUnsaved(&files, leaves, sessions, everySession); err != nil {
		return err
	}
	view.changes, view.operations = files.meta, joinOperations(files.ops, sessions, e.sessionOwner())
	if err := e.addUnsaved(&view.saved, files.tree, view.changes, view.operations, e.session.ID); err != nil {
		return err
	}
	if err := e.showView(&view, e.session.ID); err != nil {
		return err
	}
	e.draftProblem = refusal
	e.openReopened(changeFileHoldsSession(view.changes, view.operations, e.session.ID))
	return refusal
}

// openReopened starts an editor on the view that a resume left in it.
func (e *Editor) openReopened(pending bool) {
	e.treeValid = true
	e.workingContent = config.Serialize(e.tree, e.schema)
	e.dirty.Store(pending)
	e.draftSaved = false
}

// ownMetadata answers meta without the other pending owners, for candidate text.
// meta itself is not changed, because the conflict checks need all of it. The
// serializer otherwise emits every contested value, even with an isolated value
// tree. Callers MUST have an active session, and meta MUST NOT be nil.
func (e *Editor) ownMetadata(meta *config.MetaTree) *config.MetaTree {
	own := meta.Clone()
	for _, session := range own.AllSessions() {
		if session != e.session.ID {
			own.RemoveSession(session)
		}
	}
	return own
}
