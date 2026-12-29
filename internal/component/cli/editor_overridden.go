// Design: docs/architecture/config/change-file-structural-ops.md -- what a forced commit or a confirmed discard took, until its owner was told
// Related: editor_discard_question.go -- the lines of a confirmed discard
// Detail: editor_overridden_change.go -- which change of a file a recorded line is
// Overview: editor_settle.go -- judges the commit, and runs the owner's side
// Related: editor_publishing_note.go -- writes the lines together with the note
// Related: editor_commit_force.go -- the notice log, and the warning of the commit
// Related: editor_take_out.go -- what goes along with an overridden change

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// unnamedChange stands in a notice when no path of a change can be read any more.
const unnamedChange = "a path that Ze can no longer read"

// overlapsByUser groups the overridden changes by the account that owns them.
func overlapsByUser(overlaps []liveOverlap) map[string][]liveOverlap {
	byUser := make(map[string][]liveOverlap)
	for i := range overlaps {
		user := sessionUser(overlaps[i].other.SessionID)
		byUser[user] = append(byUser[user], overlaps[i])
	}
	return byUser
}

// lineOwners answers the accounts that own lines, sorted.
func lineOwners(lines []config.OverriddenChange) []string {
	users := make([]string, 0, len(lines))
	for i := range lines {
		users = append(users, sessionUser(lines[i].Owner()))
	}
	slices.Sort(users)
	return slices.Compact(users)
}

func linesOf(lines []config.OverriddenChange, user string) []config.OverriddenChange {
	return slices.DeleteFunc(slices.Clone(lines), func(line config.OverriddenChange) bool {
		return sessionUser(line.Owner()) != user
	})
}

// overriddenLines answers a line for each change that the forced commit of the
// current session is about to take, with the settings that go along with a rename
// or a copy. It writes nothing. The caller MUST hold guard.
func (e *Editor) overriddenLines(guard storage.WriteGuard, saved savedDraft, overlaps []liveOverlap) ([]config.OverriddenChange, error) {
	byUser := overlapsByUser(overlaps)
	var lines []config.OverriddenChange
	for _, user := range slices.Sorted(maps.Keys(byUser)) {
		taken, err := e.takenFrom(guard, saved, user, byUser[user])
		if err != nil {
			return nil, err
		}
		for i := range taken {
			text, err := e.changeLine(&taken[i])
			if err != nil {
				return nil, err
			}
			line, err := config.NewOverriddenChange(e.session.ID, text)
			if err != nil {
				return nil, err
			}
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// takenFrom answers what a forced commit takes from user for owned, with what goes
// along. It writes nothing. The unsaved changes of a change file that does not
// parse are left out: nobody can tell what they are, so the commit says that it
// cannot read them and drops none. The caller MUST hold guard.
func (e *Editor) takenFrom(guard storage.WriteGuard, saved savedDraft, user string, owned []liveOverlap) ([]fileChange, error) {
	files := resumeFiles{saved: saved.clone(), path: ChangePath(e.originalPath, user)}
	var err error
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	if errors.Is(err, errChangeFileUnparsable) {
		files.tree, files.meta, files.ops, err = config.NewTree(), config.NewMetaTree(), nil, nil
	}
	if err != nil {
		return nil, err
	}
	rule, err := e.takeOutOverridden(owned, make([]bool, len(owned)))
	if err != nil {
		return nil, err
	}
	sessions := make([]string, 0, len(owned))
	for i := range owned {
		sessions = append(sessions, owned[i].other.SessionID)
	}
	filed, held, err := e.dryTakeOut(guard, &files, user, sessions, rule)
	if err != nil {
		return nil, fmt.Errorf("list what the forced commit takes from %s: %w", user, err)
	}
	return append(filed, missingChanges(held, filed)...), nil
}

// dryTakeOut takes what rule names of sessions, which are all of user, out of
// files, in memory alone. It answers all that went: filed from the change file,
// and held from the draft. A change that was in both is in both answers.
func (e *Editor) dryTakeOut(guard storage.WriteGuard, files *resumeFiles, user string, sessions []string, rule takeOutRule) (filed, held []fileChange, err error) {
	record := files.saved.record
	record.FollowOwners(files.ops)
	filed = e.changesOf(files.tree, files.meta, files.ops, user)
	held = e.changesOf(files.saved.tree, files.saved.meta, record.Held, user)

	sessions = slices.Sorted(slices.Values(sessions))
	for _, session := range slices.Compact(sessions) {
		if _, err := e.takeOut(guard, files, session, rule); err != nil {
			return nil, nil, err
		}
	}
	filed = missingChanges(filed, e.changesOf(files.tree, files.meta, files.ops, user))
	held = missingChanges(held, e.changesOf(files.saved.tree, files.saved.meta, record.Held, user))
	return filed, held, nil
}

// doneLines answers the overridden changes whose commit is known to have
// happened. They are pending for nobody, and wait for their owner to be told.
func (d savedDraft) doneLines() []config.OverriddenChange {
	var done []config.OverriddenChange
	for _, line := range d.record.Overridden {
		if committer, named := line.Committer(); named && d.stateOf(committer) != noteHappened {
			continue
		}
		done = append(done, line)
	}
	return done
}

// takenChanges is what counts as pending for nobody: the changes of a session
// whose commit was published, and the ones a forced commit or a
// confirmed discard took. Every list, count and check asks it. The zero value hides nothing.
type takenChanges struct {
	sessions []string
	keys     []changeKey
}

func (t takenChanges) none() bool { return len(t.sessions) == 0 && len(t.keys) == 0 }

func (e *Editor) hidesSetting(taken takenChanges, entry *config.SessionEntry) bool {
	if slices.Contains(taken.sessions, entry.Entry.SessionKey()) {
		return true
	}
	return slices.Contains(taken.keys, settingKey(entry))
}

// operationsLeft answers the operations of one file that taken does not hide.
// Of two equal ones, one recorded line hides one, as dropChanges takes one.
func (e *Editor) operationsLeft(taken takenChanges, ops []config.StructuralOp) []config.StructuralOp {
	if taken.none() {
		return ops
	}
	hidden := make(map[changeKey]int, len(taken.keys))
	for _, key := range taken.keys {
		hidden[key]++
	}
	var left []config.StructuralOp
	for i := range ops {
		if slices.Contains(taken.sessions, ops[i].SessionKey()) {
			continue
		}
		key := e.operationKey(&ops[i])
		if hidden[key] != 0 {
			hidden[key]--
			continue
		}
		left = append(left, ops[i])
	}
	return left
}

// takenBy answers what is pending for nobody, by what saved says. reader gives
// the change files of the owners, and can be nil.
func (e *Editor) takenBy(reader savedDraftReader, saved savedDraft) takenChanges {
	taken := takenChanges{sessions: saved.published()}
	done := saved.doneLines()
	for _, user := range lineOwners(done) {
		var there []fileChange
		if reader != nil {
			// A file that does not read holds nothing that a reader shows.
			if meta, ops, err := e.readChangeFileContent(reader, ChangePath(e.originalPath, user)); err == nil {
				there = e.changesOf(nil, meta, ops, user)
			}
		}
		there = append(there, e.changesOf(saved.tree, saved.meta, saved.record.Held, user)...)
		taken.keys = append(taken.keys, e.recordedKeys(linesOf(done, user), there)...)
	}
	return taken
}

// takenNow is takenBy for a reader that has not read the saved draft.
func (e *Editor) takenNow(reader savedDraftReader) takenChanges {
	if reader == nil {
		return takenChanges{}
	}
	// refuse-by-default: guards Editor.pendingChanges -- the store of a loose file holds its history alone, and no draft
	if e.looseFile {
		return takenChanges{}
	}
	saved, _ := e.readNoted(reader) // Empty when nobody can read it: every change then still shows as pending.
	if saved.record == nil {
		return takenChanges{}
	}
	return e.takenBy(reader, saved)
}

// withoutTaken answers the draft without what is pending for nobody. saved stays
// as it is.
func (e *Editor) withoutTaken(saved savedDraft, taken takenChanges) savedDraft {
	if taken.none() {
		return saved
	}
	left := saved.clone()
	for _, session := range taken.sessions {
		left.meta.RemoveSession(session)
		left.dropRecordOf(session)
	}
	left.record.Held, _ = e.dropChanges(taken.keys, left.tree, left.meta, left.record.Held)
	return left
}

// withoutDone answers the draft to store: without the changes that a forced
// commit took. Their lines stay, because their owners were not told yet.
func (e *Editor) withoutDone(reader savedDraftReader, saved savedDraft) savedDraft {
	taken := e.takenBy(reader, saved)
	taken.sessions = nil
	return e.withoutTaken(saved, taken)
}

// dropLines takes the changes of user that lines hold out of files, and writes
// the change file. The caller MUST have read files under guard, and MUST write
// the draft. It answers what was still there.
func (e *Editor) dropLines(guard storage.WriteGuard, files *resumeFiles, user string, lines []config.OverriddenChange) ([]fileChange, error) {
	record := files.saved.record
	record.FollowOwners(files.ops)
	there := append(e.changesOf(files.tree, files.meta, files.ops, user),
		e.changesOf(files.saved.tree, files.saved.meta, record.Held, user)...)
	keys := e.recordedKeys(lines, there)

	left, fromFile := e.dropChanges(keys, files.tree, files.meta, files.ops)
	held, fromDraft := e.dropChanges(keys, files.saved.tree, files.saved.meta, record.Held)
	files.ops, record.Held = left, held
	if err := e.rebuildDropped(files.tree, files.meta, fromFile); err != nil {
		return nil, err
	}
	if len(fromFile) != 0 {
		if err := e.writeChangeFileRemainder(guard, files.path, files.tree, files.meta, files.ops); err != nil {
			return nil, fmt.Errorf("rewrite %s: %w", files.path, err)
		}
	}
	return append(fromFile, missingChanges(fromDraft, fromFile)...), nil
}

// strikeLines takes lines out of the record, whatever commit they name by now.
func strikeLines(record *config.DraftRecord, lines []config.OverriddenChange) {
	record.DropOverridden(func(there config.OverriddenChange) bool {
		return slices.ContainsFunc(lines, func(line config.OverriddenChange) bool {
			return line.Settled() == there.Settled()
		})
	})
}

// cleanupCommit finishes the published commit of the current session: its own
// changes, and for a forced one those it overrode. The caller MUST hold guard.
// Both errors are warnings on a commit that applied. overriddenErr names the
// colleagues whose changes are still in their files.
//
// The change file and the notice of each owner go before the draft. The lines of
// an owner that fails stay in the draft, which is what makes the next command of
// that owner drop the change. Which changes go is what the draft says, so a value
// typed since stays. overlaps names the owners when the draft cannot be read.
func (e *Editor) cleanupCommit(guard storage.WriteGuard, overlaps []liveOverlap) (cleanupErr, overriddenErr error) {
	session := e.session.ID
	cleanupErr = e.cleanupSessionChanges(guard, session)
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		cleanupErr = errors.Join(cleanupErr, err)
		if len(overlaps) == 0 {
			return cleanupErr, nil
		}
		return cleanupErr, e.overriddenNotDiscarded(slices.Sorted(maps.Keys(overlapsByUser(overlaps))), err)
	}
	lines := saved.record.OverriddenBy(session)
	if len(lines) == 0 {
		if cleanupErr != nil {
			return cleanupErr, nil
		}
		return e.cleanupSessionDraft(guard, session), nil
	}

	saved.record.SettleOverridden(session)
	if cleanupErr == nil {
		saved.meta.RemoveSession(session)
		saved.dropRecordOf(session)
	}
	// The owner reads who forced the commit.
	failed, failures := e.takeFromOwners(guard, &saved, lines, e.session.User)
	if err := e.settleDraft(guard, saved); err != nil {
		cleanupErr = errors.Join(cleanupErr, err)
		failed, failures = lineOwners(lines), append(failures, err)
	}
	if len(failures) == 0 {
		return cleanupErr, nil
	}
	return cleanupErr, e.overriddenNotDiscarded(failed, errors.Join(failures...))
}

// takeFromOwners runs takeFromOwner for each owner of lines. It answers the
// owners that still have a change, and one failure for each.
func (e *Editor) takeFromOwners(guard storage.WriteGuard, saved *savedDraft, lines []config.OverriddenChange, forcer string) (failed []string, failures []error) {
	for _, user := range lineOwners(lines) {
		if err := e.takeFromOwner(guard, saved, user, linesOf(lines, user), forcer); err != nil {
			failed, failures = append(failed, user), append(failures, err)
		}
	}
	return failed, failures
}

// takeFromOwner takes what lines hold from user, tells that account, and strikes
// the lines from saved. After an error saved is as it was, lines included.
// forcer is what the notice stores (tellOverridden).
func (e *Editor) takeFromOwner(guard storage.WriteGuard, saved *savedDraft, user string, lines []config.OverriddenChange, forcer string) error {
	files := resumeFiles{saved: saved.clone(), path: ChangePath(e.originalPath, user)}
	var err error
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	if err != nil {
		return err
	}
	dropped, err := e.dropLines(guard, &files, user, lines)
	if err != nil {
		return err
	}
	// The owner reads what they lost, not where it met a change of the commit.
	if err := e.tellOverridden(guard, user, forcer, e.changePaths(dropped)); err != nil {
		return err
	}
	strikeLines(files.saved.record, lines)
	*saved = files.saved
	return nil
}

// finishOverridden is the owner's side: it takes what forced commits and
// confirmed discards took from this account out of files, tells the account, and
// then strikes the lines from the draft. finished says whether there was any. The
// caller MUST hold guard. A repeat goes on where a write failed: until the last
// one, the lines are there.
func (e *Editor) finishOverridden(guard storage.WriteGuard, files *resumeFiles) (finished bool, err error) {
	lines := linesOf(files.saved.doneLines(), e.session.User)
	if len(lines) == 0 {
		return false, nil
	}
	if err := e.dropOwnLines(guard, files, lines); err != nil {
		return false, opererr.Wrap(err,
			"a forced commit or a confirmed discard took a change of yours, and Ze could not finish removing it, so nothing else was done",
			"it would come back with your next commit. Your other changes are kept, and your next command tries again",
			e.sessionCommands().Check)
	}
	return true, nil
}

func (e *Editor) dropOwnLines(guard storage.WriteGuard, files *resumeFiles, lines []config.OverriddenChange) error {
	guard.SetModifier(e.session.ID)
	changes, err := e.dropLines(guard, files, e.session.User, lines)
	if err != nil {
		return err
	}
	// A run that stopped after the change file finds only the lines. A setting that
	// has another value of this account by now was replaced by its owner, so there
	// is nothing to tell: until the lines are gone, no edit is recorded after a stop.
	left := e.changesOf(files.tree, files.meta, files.ops, e.session.User)
	replaced := false
	for i := range lines {
		change, err := e.recordedChange(lines[i])
		if err != nil {
			continue
		}
		if slices.ContainsFunc(left, func(there fileChange) bool { return sameSetting(&there, &change) }) {
			replaced = true
			continue
		}
		changes = append(changes, change)
	}
	paths := e.changePaths(changes)
	if len(paths) == 0 && !replaced {
		paths = []string{unnamedChange}
	}
	paths, err = e.withoutWaiting(guard, e.session.User, paths)
	if err != nil {
		return err
	}
	// The line says no more who forced.
	if err := e.tellOverridden(guard, e.session.User, "", paths); err != nil {
		return err
	}
	strikeLines(files.saved.record, lines)
	return e.settleDraft(guard, files.saved)
}

// withoutWaiting answers paths without those that a notice already names, and
// that no session of user has shown yet. The forced commit or the confirmed
// discard wrote it before a later write failed.
func (e *Editor) withoutWaiting(guard storage.WriteGuard, user string, paths []string) ([]string, error) {
	noticePath := DiscardNoticePath(e.originalPath, user)
	data, err := guard.ReadFile(noticePath)
	if errors.Is(err, fs.ErrNotExist) {
		return paths, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", noticePath, err)
	}
	waiting := slices.DeleteFunc(parseDiscardNotice(data), func(line discardNoticeLine) bool {
		return line.shown != 0 || line.path == resumeNoticeWord
	})
	return slices.DeleteFunc(paths, func(path string) bool {
		return slices.ContainsFunc(waiting, func(line discardNoticeLine) bool {
			if line.path == path {
				return true
			}
			same, err := pathOverlaps(e.schema, line.path, path)
			return err == nil && same // A path that does not resolve is told again.
		})
	}), nil
}

// dropGoneLines drops the lines about changes of session that a discard has just
// taken out of files, and reports whether there was one. A commit that happened
// keeps its lines, because the owner is still to be told.
func (e *Editor) dropGoneLines(files *resumeFiles, session string) bool {
	user, record := sessionUser(session), files.saved.record
	left := append(e.changesOf(files.tree, files.meta, files.ops, user),
		e.changesOf(files.saved.tree, files.saved.meta, record.Held, user)...)
	return record.DropOverridden(func(line config.OverriddenChange) bool {
		if line.Owner() != session {
			return false
		}
		committer, named := line.Committer()
		if !named {
			return false
		}
		if files.saved.stateOf(committer) == noteHappened {
			return false
		}
		change, err := e.recordedChange(line)
		if err != nil {
			return false
		}
		return !slices.ContainsFunc(left, func(there fileChange) bool { return there.key == change.key })
	})
}

// namesOverridden reports whether a line of record is about a change of one of
// sessions, or names the commit of one.
func namesOverridden(record *config.DraftRecord, sessions []string) bool {
	return slices.ContainsFunc(record.Overridden, func(line config.OverriddenChange) bool {
		if slices.Contains(sessions, line.Owner()) {
			return true
		}
		committer, named := line.Committer()
		return named && slices.Contains(sessions, committer)
	})
}

// joinOverridden gives the current session the lines of sessions, on both sides:
// those that their commits wrote, and those about their changes. A line that
// this build cannot read keeps its owner.
func (e *Editor) joinOverridden(record *config.DraftRecord, sessions []string) error {
	owner := e.sessionOwner()
	for _, session := range sessions {
		record.MoveOverridden(session, e.session.ID)
	}
	for i, line := range record.Overridden {
		if line.Owner() == e.session.ID {
			continue
		}
		if !slices.Contains(sessions, line.Owner()) {
			continue
		}
		change, err := e.recordedChange(line)
		if err != nil {
			continue
		}
		if change.op != nil {
			change.op.User, change.op.Source, change.op.Time = owner.User, owner.Source, owner.Time
		} else {
			change.entry.Entry.User, change.entry.Entry.Source, change.entry.Entry.Time = owner.User, owner.Source, owner.Time
		}
		text, err := e.changeLine(&change)
		if err != nil {
			return err
		}
		moved, err := config.NewSettledOverriddenChange(text)
		if committer, named := line.Committer(); named {
			moved, err = config.NewOverriddenChange(committer, text)
		}
		if err != nil {
			return err
		}
		record.Overridden[i] = moved
	}
	return nil
}
