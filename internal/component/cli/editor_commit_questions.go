// Design: docs/architecture/config/change-file-structural-ops.md -- what a commit asks before it validates or saves
// Related: editor_commit.go -- commitSession and commitSessionCandidate, which ask again under the lock they publish with
// Related: editor_commit_candidate.go -- CommitCandidate, which asks before the caller validates
// Related: editor_draft.go -- pendingChangesConflict, which judges one pair of changes
// Related: editor_overridden.go -- takenFrom, what a forced commit takes from a colleague
// Related: editor_commit_stale.go -- askOwnChanges, what moved under the changes of the session
// Related: editor_commit_pending.go -- askPending, an entry that only a colleague's pending change makes
// Related: editor_commit_joined.go -- askJoined, the changes that a resume joined
// Related: editor_commit_unfitting.go -- unfittingChanges, the changes that force does not pass
// Related: editor_save_notice.go -- SaveNotice, which tells some of it at a save
// Related: editor_set_again.go -- a deletion whose entry was set again
// Related: conflicts_text.go -- prints the questions, and writes their fixes

package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// commitQuestions is everything a commit of the session asks about, as read
// under one lock.
type commitQuestions struct {
	// live asks about pending changes of colleagues that a forced commit drops.
	live []liveQuestion
	// overlaps has every pair of changes behind live. A forced commit takes the
	// colleague's change of each pair and nothing else, so a question that costs
	// a colleague nothing MUST NOT add one.
	overlaps []liveOverlap
	// unreadable names the colleagues whose change file does not parse.
	unreadable []Conflict
	// unfitting holds the changes of the session that no longer fit the committed
	// configuration, and contested its settings whose committed value moved.
	unfitting, contested []Conflict
	// unfit is the first operation that cannot be applied and that no discard of a
	// path drops, so no conflict describes it.
	unfit error
	// blocked says that a forced commit would fail as well, for a reason that none
	// of the questions is about.
	blocked bool
	// own asks what became of the entries that the session changed. A forced
	// commit takes nothing from a colleague for one of these.
	own []ownQuestion
	// others is what the other sessions have pending, and makers the same by
	// session, as the files hold it.
	others []config.PendingChange
	makers []changeMaker
}

// liveQuestion is one LIVE conflict, the path that `discard` takes to end it,
// and the changes it is about.
type liveQuestion struct {
	conflict Conflict
	discard  string
	met      *meeting
	// noticed says that a save tells about it already (SaveNotice).
	noticed bool
}

// asks counts the questions, those about a contested value and those about a
// change that does not fit apart.
func (q *commitQuestions) asks() int {
	return len(q.live) + len(q.unreadable) + len(q.own)
}

// commitMerge is what a commit is about to apply: the committed configuration,
// migrated, and the changes of the session. ops MUST have gone through
// withoutCommittedSources.
type commitMerge struct {
	tree    *config.Tree
	entries []config.SessionEntry
	ops     []config.StructuralOp
}

// askBeforeCommit is askForCommit under a lock of its own. A commit calls it
// before it saves anything, so a refused commit leaves every file as it was.
func (e *Editor) askBeforeCommit(force, staging bool) ([]Conflict, error) {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, fmt.Errorf("commit lock: %w", err)
	}
	conflicts, err := e.askForCommit(guard, force, staging)
	if err != nil {
		guard.Release() //nolint:errcheck // The refusal is the answer.
		return nil, err
	}
	// Settling an earlier commit can have written.
	if err := guard.Release(); err != nil {
		return nil, fmt.Errorf("commit unlock: %w", err)
	}
	return conflicts, nil
}

// askForCommit finishes what earlier commits left behind, refuses over a
// configuration that was created or removed meanwhile, and answers the conflicts
// that refuse the commit. The caller MUST hold guard. staging is set by a commit
// that stages a candidate: it decides its own overrides, so those of an earlier
// candidate that the daemon refused are forgotten, unless that one still runs.
func (e *Editor) askForCommit(guard storage.WriteGuard, force, staging bool) ([]Conflict, error) {
	earlier, err := e.settleForCommit(guard, force)
	if err != nil {
		return nil, err
	}
	if staging {
		e.overridden, e.staged = nil, nil
	}
	if _, err := e.readCommittedForCommit(guard); err != nil {
		return nil, err
	}
	asked, err := e.commitQuestions(guard, nil)
	if err != nil {
		return nil, err
	}
	return e.refusedQuestions(asked, force, earlier)
}

// commitQuestions collects what the commit of the session has to ask. It reads
// the stored files and not the memory of the editor, so a change that a colleague
// saved a moment ago counts. It writes nothing. The caller MUST hold guard.
//
// merge is what the commit is about to apply. A caller that has not saved yet
// passes nil, and the changes are then taken as a save would write them.
func (e *Editor) commitQuestions(guard storage.WriteGuard, merge *commitMerge) (*commitQuestions, error) {
	pending, err := e.readSavedDraft(guard)
	if err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	taken := e.takenBy(guard, pending)
	stored := pending.record.Clone() // readPending adds to the draft what is not saved.
	view, err := e.readPending(guard, pending, e.session.User, e.session.ID)
	if err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	entries := view.saved.meta.SessionEntriesOrdered(e.schema, e.session.ID, view.saved.tree)
	ops := filterStructuralOps(view.operations, e.session.ID)
	asked := &commitQuestions{}
	if len(entries) == 0 && len(ops) == 0 && merge == nil {
		return asked, nil
	}

	if err := e.askColleagues(guard, asked, &view, taken, e.changesFrom(entries, ops), ops); err != nil {
		return nil, err
	}
	if merge == nil {
		tree, _, _, err := e.parseForCommit(view.text)
		if err != nil {
			// The commit refuses this text itself, with the reason, forced or not.
			asked.blocked = true
			return asked, nil //nolint:nilerr // The save and the merge that follow report it.
		}
		merge = &commitMerge{tree: tree, entries: entries, ops: withoutCommittedSources(e.schema, tree, ops)}
	}
	if err := e.askCommitted(guard, asked, &view, merge); err != nil {
		return nil, err
	}
	if err := e.askOwnChanges(guard, asked, &view, stored, entries, ops); err != nil {
		return nil, fmt.Errorf("commit conflict check: %w", err)
	}
	return asked, nil
}

// askCommitted asks about each change of merge that the committed configuration
// has moved under. The caller MUST have asked about the colleagues first.
func (e *Editor) askCommitted(guard storage.WriteGuard, asked *commitQuestions, view *pendingView, merge *commitMerge) error {
	pending := func(entry []string) (string, error) {
		sessions, _, err := (&ownChanges{editor: e, asked: asked, view: view}).colleaguesWith(entry)
		if err != nil {
			return "", err
		}
		users := make([]string, 0, len(sessions))
		for _, session := range sessions {
			users = append(users, sessionUser(session))
		}
		return e.names(users), nil
	}
	asked.unfitting, asked.unfit = e.unfittingChanges(guard, merge, pending)
	contested, err := e.entryStaleConflicts(merge.tree, merge.ops, merge.entries)
	if err != nil {
		if asked.unfit != nil {
			return nil //nolint:nilerr // The same operation fails both, and unfit reports it.
		}
		return err
	}
	asked.contested = contested
	return nil
}

// refusedQuestions answers the conflicts that refuse the commit. A forced commit
// passes them all, except those about a change that does not fit: that one is
// refused with the text of a plain commit, and nothing else is asked beside it.
//
// Force is named only where it helps. A forced commit applies every change of the
// session or none, so one change that does not fit takes force out of the fix of
// every other question.
func (e *Editor) refusedQuestions(asked *commitQuestions, force bool, earlier noteState) ([]Conflict, error) {
	if force {
		return e.refusedForced(asked, earlier)
	}
	if asked.unfit != nil {
		if asked.asks()+len(asked.contested)+len(asked.unfitting) == 0 {
			return nil, e.unfitAfter(earlier, asked.unfit)
		}
		asked.blocked = true
	}

	commands := e.sessionCommands()
	forced := len(asked.unfitting) == 0 && !asked.blocked
	conflicts := make([]Conflict, 0, asked.asks())
	for i := range asked.live {
		conflict := asked.live[i].conflict
		conflict.Unforceable = asked.blocked
		conflict.Fix = commands.conflictFix(&conflict, asked.live[i].discard, forced)
		conflicts = append(conflicts, conflict)
	}
	for i := range asked.unreadable {
		conflict := asked.unreadable[i]
		conflict.Unforceable = asked.blocked
		conflict.Fix = commands.unreadableFix(conflict.OtherUser, forced)
		conflicts = append(conflicts, conflict)
	}
	for i := range asked.own {
		conflict := asked.own[i].conflict
		conflict.Unforceable = asked.blocked
		conflict.Fix = commands.ownFix(&asked.own[i], forced)
		conflicts = append(conflicts, conflict)
	}
	for i := range asked.contested {
		asked.contested[i].Unforceable = asked.blocked
	}
	return append(conflicts, e.refusedStale(asked.unfitting, asked.contested).Conflicts...), nil
}

// refusedForced answers what refuses a forced commit. Over a commit that did not
// finish, the operator has to know that the change can be applied already, so the
// answer is that error.
func (e *Editor) refusedForced(asked *commitQuestions, earlier noteState) ([]Conflict, error) {
	if len(asked.unfitting) == 0 {
		if asked.unfit != nil {
			return nil, e.unfitAfter(earlier, asked.unfit)
		}
		return nil, nil
	}
	if earlier == noteNeither {
		first := &asked.unfitting[0]
		return nil, e.unfitUnfinished(first.Path, errors.New(first.OtherValue))
	}
	return e.refusedStale(asked.unfitting, nil).Conflicts, nil
}

// changesFrom answers entries and ops as pending changes, each once.
func (e *Editor) changesFrom(entries []config.SessionEntry, ops []config.StructuralOp) []config.PendingChange {
	var changes []config.PendingChange
	for i := range entries {
		changes = append(changes, config.PendingChangeFromSessionEntry(entries[i]))
	}
	for i := range ops {
		changes = append(changes, ops[i].PendingChange(e.schema))
	}
	changes = eachChangeOnce(changes)
	config.SortPendingChanges(changes)
	return changes
}

// eachChangeOnce keeps the first of the changes that are about the same thing.
func eachChangeOnce(changes []config.PendingChange) []config.PendingChange {
	seen := make(map[string]bool, len(changes))
	return slices.DeleteFunc(changes, func(change config.PendingChange) bool {
		key := pendingChangeKey(change)
		if seen[key] {
			return true
		}
		seen[key] = true
		return false
	})
}

// colleagueChanges puts what every other session has pending in asked, and
// answers the users whose change file does not parse. What is in a change file
// goes before what is saved, so a value that its owner typed after a save is the
// one shown. Another
// login of the same account is a session like any other. The changes of view
// already leave out what is pending for nobody, and taken does so for the files.
func (e *Editor) colleagueChanges(guard storage.WriteGuard, asked *commitQuestions, view *pendingView, taken takenChanges) (unreadable []string, err error) {
	files, err := guard.List(filepath.Dir(e.originalPath))
	if err != nil {
		return nil, fmt.Errorf("commit: list the pending changes of other users: %w", err)
	}
	var changes []config.PendingChange
	for _, path := range e.selectChangeFiles(files) {
		user := changeUser(e.originalPath, path)
		if user == changeUser(e.originalPath, ChangePath(e.originalPath, e.session.User)) {
			continue // The view has it.
		}
		_, meta, ops, err := e.readChangeFile(guard, path)
		if errors.Is(err, errChangeFileUnparsable) {
			unreadable = append(unreadable, user)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("commit: %w", err)
		}
		entries := slices.DeleteFunc(allSessionEntries(e.schema, meta), func(entry config.SessionEntry) bool {
			return e.hidesSetting(taken, &entry)
		})
		ops = e.operationsLeft(taken, ops)
		changes = append(changes, e.changesFrom(entries, ops)...)
		asked.addMakers(e.session.ID, meta, ops, view.saved.meta)
	}
	asked.addMakers(e.session.ID, view.saved.meta, view.saved.record.Held, nil)
	changes = append(changes, e.changesFrom(allSessionEntries(e.schema, view.saved.meta), view.saved.record.Held)...)
	changes = slices.DeleteFunc(changes, func(change config.PendingChange) bool {
		return change.SessionID == "" || change.SessionID == e.session.ID
	})
	changes = eachChangeOnce(changes)
	config.SortPendingChanges(changes)
	slices.Sort(unreadable)
	asked.others = changes
	return unreadable, nil
}

// addMakers adds each session that meta and ops, one file, name, except own and
// those that are there already. A change file MUST go before the draft: it has
// every operation of its sessions, and the draft can hold more of their settings,
// which saved adds. saved is nil for the draft itself.
func (q *commitQuestions) addMakers(own string, meta *config.MetaTree, ops []config.StructuralOp, saved *config.MetaTree) {
	sessions := meta.AllSessions()
	for i := range ops {
		sessions = append(sessions, ops[i].SessionKey())
	}
	for _, session := range sessions {
		if session == own {
			continue
		}
		if slices.ContainsFunc(q.makers, func(maker changeMaker) bool { return maker.session == session }) {
			continue
		}
		q.makers = append(q.makers, changeMaker{session: session, metas: []*config.MetaTree{meta, saved}, ops: ops})
	}
}

func allSessionEntries(schema *config.Schema, meta *config.MetaTree) []config.SessionEntry {
	sessions := meta.AllSessions()
	entries := make([]config.SessionEntry, 0, len(sessions))
	for _, session := range sessions {
		entries = append(entries, meta.SessionEntries(schema, session)...)
	}
	return entries
}

// askColleagues asks about each pending change of a colleague that meets one of
// mine, which has ops in it. The pairs of one deletion, rename or copy are one
// question.
func (e *Editor) askColleagues(guard storage.WriteGuard, asked *commitQuestions, view *pendingView, taken takenChanges, mine []config.PendingChange, ops []config.StructuralOp) error {
	unreadable, err := e.colleagueChanges(guard, asked, view, taken)
	if err != nil {
		return err
	}
	for _, user := range unreadable {
		var problem textbuf.Buffer
		asked.unreadable = append(asked.unreadable, Conflict{
			Path: ChangePath(e.originalPath, user), Type: ConflictLive, OtherUser: user,
			Problem: problem.Str("the pending changes of ").Str(user).
				Str(" cannot be read, so Ze cannot tell whether they conflict with yours").String(),
		})
	}
	overlaps, err := overlapsBetween(e.schema, mine, ops, asked.others)
	if err != nil {
		return fmt.Errorf("commit conflict check: %w", err)
	}
	overlaps, err = e.withoutWaitingCopies(asked, view, overlaps, ops)
	if err != nil {
		return fmt.Errorf("commit conflict check: %w", err)
	}
	overlaps = e.withoutSameMove(asked, overlaps, ops)
	if len(overlaps) == 0 {
		return nil
	}

	var meetings []*meeting
	byKey := make(map[string]*meeting)
	for i := range overlaps {
		met, err := meetingOf(e.schema, &overlaps[i])
		if err != nil {
			return fmt.Errorf("commit conflict check: %w", err)
		}
		key := met.key(overlaps[i].other.SessionID)
		if there := byKey[key]; key != "" && there != nil {
			there.pairs = append(there.pairs, overlaps[i])
			continue
		}
		met.pairs = []liveOverlap{overlaps[i]}
		byKey[key] = met
		meetings = append(meetings, met)
	}

	// readPending changed the draft it was given, and this looks at the stored one.
	stored, err := e.readSavedDraft(guard)
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	for _, met := range meetings {
		asked.live = append(asked.live, e.meetingQuestion(guard, stored, view.committed, met))
		asked.overlaps = append(asked.overlaps, met.pairs...)
	}
	return nil
}

// withoutSameMove leaves out the moves of each entry that both sessions put in the
// same place in the end. Only the last move of an entry decides where it goes, so
// an earlier one is in no result. While the last ones differ every pair stays: a
// forced commit has to take each move of the colleague. ops is the operations of
// this session.
func (e *Editor) withoutSameMove(asked *commitQuestions, overlaps []liveOverlap, ops []config.StructuralOp) []liveOverlap {
	asking := make([]liveOverlap, 0, len(overlaps))
	for i := range overlaps {
		if !e.sameMove(asked, &overlaps[i], ops) {
			asking = append(asking, overlaps[i])
		}
	}
	return asking
}

// sameMove reports whether overlap is of two moves of one entry, and the last move
// of it is the same in both sessions.
func (e *Editor) sameMove(asked *commitQuestions, overlap *liveOverlap, ops []config.StructuralOp) bool {
	mine, other := &overlap.mine, &overlap.other
	if mine.Kind != config.PendingChangeInsert {
		return false
	}
	if other.Kind != config.PendingChangeInsert {
		return false
	}
	at := slices.IndexFunc(asked.makers, func(maker changeMaker) bool { return maker.session == other.SessionID })
	if at < 0 {
		return false
	}
	place, found := e.lastPlace(ops, e.session.ID, mine.Path)
	if !found {
		return false
	}
	theirs, found := e.lastPlace(asked.makers[at].ops, other.SessionID, other.Path)
	if !found {
		return false
	}
	return place == theirs
}

// lastPlace answers where the last move of path by session in ops puts it, as
// typed, and false when there is no move of it.
func (e *Editor) lastPlace(ops []config.StructuralOp, session, path string) (string, bool) {
	for i := range slices.Backward(ops) {
		if !isMove(ops[i]) {
			continue
		}
		if ops[i].SessionKey() != session {
			continue
		}
		if ops[i].SourcePath(e.schema) == path {
			return ops[i].PendingChange(e.schema).Value, true
		}
	}
	return "", false
}

// withoutWaitingCopies leaves out each pair whose other side is a copy that waits
// for this commit (copyWaits), and each one where a move waits for the rename or
// the copy of the other side (moveWaits). ops is the operations of this session.
func (e *Editor) withoutWaitingCopies(asked *commitQuestions, view *pendingView, overlaps []liveOverlap, ops []config.StructuralOp) ([]liveOverlap, error) {
	mine := changeMaker{session: e.session.ID, metas: []*config.MetaTree{view.saved.meta}, ops: ops}
	asking := make([]liveOverlap, 0, len(overlaps))
	for i := range overlaps {
		waits, err := e.copyWaits(asked, view.committed, &overlaps[i], &mine)
		if err != nil {
			return nil, err
		}
		if waits {
			continue
		}
		waits, err = e.moveWaits(asked, view.committed, &overlaps[i], &mine)
		if err != nil {
			return nil, err
		}
		if waits {
			continue
		}
		asking = append(asking, overlaps[i])
	}
	return asking, nil
}

// moveWaits reports whether one side of overlap renames or copies an entry to a new
// name, and the other side moves the entry of that name, or something in it, without
// making it. The move cannot be committed before the entry is, so one order is
// possible, and it loses neither. The commit of whoever makes the entry asks nothing
// then, and the other one says that the entry is not in the configuration
// (moveConflict).
func (e *Editor) moveWaits(asked *commitQuestions, committed *config.Tree, overlap *liveOverlap, mine *changeMaker) (bool, error) {
	maker, move := &overlap.mine, &overlap.other
	if move.Kind != config.PendingChangeInsert {
		maker, move = move, maker
	}
	if move.Kind != config.PendingChangeInsert {
		return false, nil
	}
	if !isEntryMove(maker.Kind) {
		return false, nil
	}
	made, err := canonicalTokens(e.schema, maker.NewPath)
	if err != nil {
		return false, err
	}
	moved, err := canonicalTokens(e.schema, move.Path)
	if err != nil {
		return false, err
	}
	inside, err := e.addressCovers(made, moved)
	if err != nil {
		return false, err
	}
	if !inside {
		return false, nil // It moves the entry under its old name.
	}
	if walkPath(committed, e.schema, made) != nil {
		return false, nil
	}

	mover := mine
	if move.SessionID != mine.session {
		at := slices.IndexFunc(asked.makers, func(other changeMaker) bool { return other.session == move.SessionID })
		if at < 0 {
			return false, nil
		}
		mover = &asked.makers[at]
	}
	makes, err := e.sessionMakes(made, committed, mover)
	if err != nil {
		return false, err
	}
	return !makes, nil
}

// copyWaits reports whether the colleague's side of overlap is a copy of an entry
// that only the session of mine makes. The copy cannot be committed before that
// entry is, so one order is possible, and it gives both what the draft shows
// (AC-28). A question here would leave neither of them able to commit.
//
// It answers false for a change of mine at the new name, for one that takes the
// entry away from its name, and where the copier made the entry too, without
// knowing of mine: the copy can then go first. A setting that the copier typed in
// the entry knowing of mine makes nothing, and waits as the copy does.
func (e *Editor) copyWaits(asked *commitQuestions, committed *config.Tree, overlap *liveOverlap, mine *changeMaker) (bool, error) {
	duplicate, change := &overlap.other, &overlap.mine
	if duplicate.Kind != config.PendingChangeCopy {
		return false, nil
	}
	if change.Kind == config.PendingChangeDelete {
		return false, nil
	}
	for _, path := range change.ConflictPaths() {
		atCopy, err := pathOverlaps(e.schema, duplicate.NewPath, path)
		if err != nil {
			return false, err
		}
		if atCopy {
			return false, nil
		}
	}
	if change.Kind == config.PendingChangeRename {
		leaves, err := pathOverlaps(e.schema, duplicate.OldPath, change.OldPath)
		if err != nil {
			return false, err
		}
		if leaves {
			return false, nil
		}
	}

	source, err := canonicalTokens(e.schema, duplicate.OldPath)
	if err != nil {
		return false, err
	}
	if walkPath(committed, e.schema, source) != nil {
		return false, nil
	}
	for i := range asked.makers {
		if asked.makers[i].session != duplicate.SessionID {
			continue
		}
		makes, err := e.sessionMakes(source, committed, &asked.makers[i])
		if err != nil {
			return false, err
		}
		if makes {
			return false, nil
		}
	}
	return e.sessionMakes(source, committed, mine)
}

// meetingKind says which operation makes the changes of two sessions meet.
type meetingKind uint8

const (
	// meetingPlain is the zero value: both changed the same node.
	meetingPlain meetingKind = iota
	// meetingDeletion: one deletes a node, and the other changed something in it.
	meetingDeletion
	// meetingMove: one renames or copies an entry, and the other changed something
	// at one of its names.
	meetingMove
)

// meeting is the pairs of changes that one question is about.
type meeting struct {
	kind  meetingKind
	lead  config.PendingChange // The deletion, rename or copy.
	yours bool                 // The lead is a change of this session.
	at    string               // The path where the other side has its changes.
	pairs []liveOverlap
}

func (m *meeting) key(other string) string {
	if m.kind == meetingPlain {
		return ""
	}
	var key textbuf.Buffer
	return key.Str(pendingChangeKey(m.lead)).Byte('|').Str(m.at).Byte('|').Str(other).String()
}

// meetingOf says how the two changes of pair meet. It leaves the pairs empty.
func meetingOf(schema *config.Schema, pair *liveOverlap) (*meeting, error) {
	for _, side := range []struct {
		lead, change *config.PendingChange
		yours        bool
	}{{&pair.mine, &pair.other, true}, {&pair.other, &pair.mine, false}} {
		if !isEntryMove(side.lead.Kind) {
			continue
		}
		at, err := metAt(schema, side.lead, side.change)
		if err != nil {
			return nil, err
		}
		return &meeting{kind: meetingMove, lead: *side.lead, yours: side.yours, at: at}, nil
	}
	for _, side := range []struct {
		lead, change *config.PendingChange
		yours        bool
	}{{&pair.mine, &pair.other, true}, {&pair.other, &pair.mine, false}} {
		inside, err := belowDeletion(schema, *side.lead, *side.change)
		if err != nil {
			return nil, err
		}
		if !inside && !deletesCreation(*side.lead, *side.change) {
			continue
		}
		return &meeting{kind: meetingDeletion, lead: *side.lead, yours: side.yours, at: side.lead.Path}, nil
	}
	return &meeting{kind: meetingPlain}, nil
}

// deletesCreation reports whether deletion takes the very entry that created
// makes. The two MUST conflict already.
func deletesCreation(deletion, created config.PendingChange) bool {
	return deletion.Kind == config.PendingChangeDelete && deletion.Member == "" && entryCreation(created)
}

// metAt answers the name of move at which change is, or the path of change where
// that is above the name.
func metAt(schema *config.Schema, move, change *config.PendingChange) (string, error) {
	for _, name := range move.ConflictPaths() {
		for _, path := range change.ConflictPaths() {
			meets, err := pathOverlaps(schema, name, path)
			if err != nil {
				return "", err
			}
			if !meets {
				continue
			}
			above, err := config.EditPathHasPrefix(schema, name, path)
			if err != nil {
				return "", err
			}
			if above {
				return path, nil
			}
			return name, nil
		}
	}
	return move.OldPath, nil
}

// meetingQuestion writes the question about met, and gives each of its pairs the
// path that the colleague is told when a forced commit takes the change.
func (e *Editor) meetingQuestion(guard storage.WriteGuard, stored savedDraft, committed *config.Tree, met *meeting) liveQuestion {
	first := &met.pairs[0]
	if met.kind == meetingPlain {
		conflict := first.conflict
		conflict.OtherUser = e.names([]string{conflict.OtherUser})
		conflict.Changes = e.listChanges([]config.PendingChange{first.other})
		return liveQuestion{conflict: conflict, discard: discardPathOf(first.mine), met: met}
	}
	if met.kind == meetingDeletion && !met.yours {
		for i := range met.pairs {
			met.pairs[i].conflict.Path = met.lead.Path
		}
	}

	conflict := first.conflict
	listed := e.changesTaken(guard, stored, met.pairs)
	discard := discardPathOf(first.mine)
	if !met.yours {
		own := make([]config.PendingChange, 0, len(met.pairs))
		for i := range met.pairs {
			own = append(own, met.pairs[i].mine)
		}
		own = eachChangeOnce(own)
		listed = append(listed, own...)
		if len(own) > 1 {
			discard = met.at
		}
	}
	conflict.OtherUser = e.names([]string{conflict.OtherUser})
	conflict.Problem = met.problem(conflict.OtherUser, e.publishesPart(committed, met))
	conflict.Changes = e.listChanges(listed)
	return liveQuestion{conflict: conflict, discard: discard, met: met}
}

// problem says how the two sides meet. user names the other one (Editor.names).
// part says that the new name of the colleague's rename or copy would be
// published without what it was made from.
func (m *meeting) problem(user string, part bool) string {
	var b textbuf.Buffer
	if m.kind == meetingDeletion {
		if m.yours {
			return b.Str(user).Str(" has pending changes in ").Str(m.at).Str(", which you delete").String()
		}
		return b.Str("you have pending changes in ").Str(m.at).Str(", which ").Str(user).Str(" deletes").String()
	}

	verb := " rename"
	if m.lead.Kind == config.PendingChangeCopy {
		verb = " copy"
	}
	if m.yours {
		return b.Str("you").Str(verb).Byte(' ').Str(m.lead.OldPath).Str(" to ").Str(m.lead.NewPath).
			Str(", and ").Str(user).Str(" has pending changes in ").Str(m.at).String()
	}
	b.Str(user)
	if m.lead.Kind == config.PendingChangeCopy {
		b.Str(" copies ")
	} else {
		b.Str(" renames ")
	}
	b.Str(m.lead.OldPath).Str(" to ").Str(m.lead.NewPath).Str(", and you have pending changes in ").Str(m.at)
	if part {
		b.Str(". ").Str(m.lead.NewPath).Str(" is not committed, and would hold only your settings listed here")
	}
	return b.String()
}

// publishesPart reports whether a forced commit would create the new name of the
// colleague's rename or copy with the settings of this session alone.
func (e *Editor) publishesPart(committed *config.Tree, met *meeting) bool {
	if met.kind != meetingMove {
		return false
	}
	if met.yours {
		return false
	}
	if met.at != met.lead.NewPath {
		return false
	}
	sets := slices.ContainsFunc(met.pairs, func(pair liveOverlap) bool { return pair.mine.Kind == config.PendingChangeSet })
	if !sets {
		return false
	}
	entry, err := config.ParseEditPath(met.lead.NewPath)
	// refuse-by-default: guards meetingQuestion -- the overlap check read the same path, and the question is asked with or without this sentence
	if err != nil {
		return false
	}
	return walkPath(committed, e.schema, entry) == nil
}

// changesTaken answers the changes of the colleague that a forced commit takes
// for pairs, which are all of one session. With a rename or a copy go the
// settings at its new name, so the question lists them too.
func (e *Editor) changesTaken(guard storage.WriteGuard, stored savedDraft, pairs []liveOverlap) []config.PendingChange {
	var changes []config.PendingChange
	for i := range pairs {
		changes = append(changes, pairs[i].other)
	}
	taken, err := e.takenFrom(guard, stored, sessionUser(pairs[0].other.SessionID), pairs)
	if err != nil {
		// The forced commit reports it. The pairs themselves are still listed.
		draftLogger.Warn("what goes along with an overridden change is not listed",
			"code", diagnostic.CodeDoctorStoreIntegrity, "path", DraftPath(e.originalPath), "error", err)
		taken = nil
	}
	changes = eachChangeOnce(append(changes, e.pendingOf(taken)...))
	config.SortPendingChanges(changes)
	return changes
}

// listChanges writes changes in the lines of the review, masked. When a record
// cannot be written, the text says why in their place.
func (e *Editor) listChanges(changes []config.PendingChange) string {
	text, err := RenderPendingChanges(e.schema, contractChanges(changes))
	if err != nil {
		var why textbuf.Buffer
		return why.Str("the changes cannot be listed: ").Str(err.Error()).String()
	}
	// A deleted or created entry has no value, which leaves a space at the end.
	return strings.ReplaceAll(text, " \n", "\n")
}
