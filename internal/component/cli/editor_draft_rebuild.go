// Design: docs/architecture/config/change-file-structural-ops.md -- the shared draft is computed from its record.
// Related: editor_draft.go -- SaveDraft adds to the record, rebuilds and writes.
// Related: editor_view.go -- showPending rebuilds the screen, with what is not saved yet.
// Related: editor_saved_draft.go -- the record, its reader and its writer.
// Related: editor_create_entry.go -- planCreations plans the operations of one session.
// Related: editor_saved_delete.go -- dropDeletedAssignments, the leaves a deletion takes.

package cli

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// draftRebuild is what the content of a draft is computed from. rebuildDraft
// changes nothing in it.
type draftRebuild struct {
	// committed is the configuration the saved changes apply to.
	committed *config.Tree
	// saved holds the operations and the leaves of every session. Its tree is
	// the content before the rebuild, which only gives list positions and the
	// stored text of secrets.
	saved savedDraft
	// session is the one that acts. The entries it made take their place from
	// candidate, the tree it shows, which can be nil. The entries of the others
	// take theirs from saved.
	session   string
	candidate *config.Tree
	// alone leaves every other session out: the result is what a commit of
	// session would publish, as far as its changes fit.
	alone bool
	// unfinished puts in the operations of a commit of session that nobody can
	// tell the end of (noteNeither), as `commit now force` would publish them.
	// Those of the other sessions stay out, unless no session acts.
	unfinished bool
}

// draftLeaf is one leaf of the record with every change saved to it, the last
// save last.
type draftLeaf struct {
	path    config.EditTokens
	changes []config.MetaEntry
}

// draftBuilder is one run of rebuildDraft.
type draftBuilder struct {
	editor *Editor
	from   draftRebuild
	tree   *config.Tree
	// planned are the sessions whose operations the rebuild runs
	// (plannedOperations). What another one deleted is not gone from tree.
	planned map[string]bool
	// filled says that the saved leaves are in tree.
	filled bool
	// leafOnly names each entry that a waiting copy or rename makes and that
	// can be in tree for its leaves alone until then.
	leafOnly map[string]bool
	// touched are the addresses that an operation changed after the leaves were
	// applied, so the leaves there are applied again.
	touched []config.EditPath
	// moves are the entries that the copies and renames which ran made.
	moves []entryBySession
	// marks are the activations and the member operations that ran.
	marks []config.StructuralOp
	// undone are those of them that a deletion of another session took away
	// since the last operation of run.
	undone []config.StructuralOp
	// own and others are the entries that saved changes made, also at a name the
	// committed configuration has: those of the acting session, and the rest.
	own, others map[string]bool
	// copies are the entries that a copy or a rename made of one that is itself only
	// pending, under their last name. A copy of a committed entry is not among them.
	copies map[string]bool
}

// entryBySession is an entry that an operation of session made or reads.
type entryBySession struct {
	session string
	entry   config.EditPath
}

// rebuildDraft answers the content of a draft: the committed configuration with
// the saved operations of all sessions, then their saved leaves, then the
// operations that had to wait for a leaf or for each other, and last the moves,
// which order the lists that are then complete (entryOrder). Nothing it applies
// is in the tree already, so it never judges whether something was applied.
//
// What does not fit is left out and logged. Its line stays in the record, so
// the next rebuild tries it again, and the commit of its session judges it. An
// error means that a saved leaf has no place in the tree, which would lose it.
func (e *Editor) rebuildDraft(from draftRebuild) (*config.Tree, error) {
	b := &draftBuilder{
		editor: e, from: from, tree: from.committed.Clone(), planned: map[string]bool{},
		leafOnly: map[string]bool{}, own: map[string]bool{}, others: map[string]bool{}, copies: map[string]bool{},
	}
	ops, listed, err := b.plannedOperations()
	if err != nil {
		return nil, err
	}
	waiting, _ := b.run(ops)
	leaves, err := b.savedLeaves()
	if err != nil {
		return nil, err
	}
	for i := range waiting {
		if !movesEntry(waiting[i]) {
			continue
		}
		made, err := structuralEntryTokens(e.schema, waiting[i], waiting[i].NewKey)
		if err == nil && walkPath(b.tree, e.schema, made) == nil {
			b.leafOnly[waiting[i].DestinationPath(e.schema)] = true
		}
	}
	for i := range leaves {
		if err := b.applyLeaf(&leaves[i]); err != nil {
			return nil, err
		}
	}
	b.filled = true
	// Every round runs at least one operation. Only a deletion makes another
	// one wait again, and each deletion runs once, so the rounds end.
	for progress := true; progress && len(waiting) != 0; {
		waiting, progress = b.run(b.membersFirst(waiting))
		if err := b.applyTouched(leaves); err != nil {
			return nil, err
		}
	}
	for i := range waiting {
		b.skip(&waiting[i], "its target is not there")
	}
	for entry := range b.own {
		delete(b.others, entry)
	}
	order, err := newEntryOrder(e.schema, from.committed, listed)
	if err != nil {
		return nil, fmt.Errorf("order the entries that moves name: %w", err)
	}
	own, others := slices.Sorted(maps.Keys(b.own)), slices.Sorted(maps.Keys(b.others))
	copies := slices.Sorted(maps.Keys(b.copies))
	made := slices.Concat(own, others, copies)
	// An editor that opens does not show the entries of its session yet, so
	// those the candidate lacks keep the place they were saved at.
	for _, places := range []*config.Tree{from.saved.tree, from.candidate} {
		if err := e.positionCreatedEntries(b.tree, places, order.outside(own), made); err != nil {
			return nil, fmt.Errorf("place the entries of %s: %w", from.session, err)
		}
	}
	// A copy moves with the entries of the others: left where it stands, it would be
	// the anchor of the one that follows it in the saved draft.
	if err := e.positionCreatedEntries(b.tree, from.saved.tree, order.outside(slices.Concat(others, copies)), made); err != nil {
		return nil, fmt.Errorf("place the entries of other sessions: %w", err)
	}
	// The saved draft lacks a copy that is new. The entry that it was made from has
	// its place now, and can have left it behind.
	if err := e.positionCreatedEntries(b.tree, from.candidate, order.outside(copies), made); err != nil {
		return nil, fmt.Errorf("place the copies of pending entries: %w", err)
	}
	if err := e.placeMoved(b.tree, order); err != nil {
		return nil, fmt.Errorf("place the moved entries: %w", err)
	}
	if err := b.placeUnrecorded(order); err != nil {
		return nil, fmt.Errorf("place the entries beside the moved ones: %w", err)
	}
	if err := e.runWaitingMoves(b.tree, order, func(op *config.StructuralOp, err error) error {
		b.skip(op, err.Error())
		return nil
	}); err != nil {
		return nil, fmt.Errorf("move the entries that settings made: %w", err)
	}
	return b.tree, nil
}

func (b *draftBuilder) skip(op *config.StructuralOp, reason string) {
	draftLogger.Debug("saved operation left out of the draft; it stays pending",
		"type", string(op.Type), "path", op.SourcePath(b.editor.schema), "session", op.SessionKey(), "reason", reason)
}

// plannedOperations answers the saved operations, those of each session planned
// on their own as its commit plans them. The session whose last operation stands
// last in the record goes last, because that one can act on what the others made.
// listed holds the operations as they were typed, in the order of the record,
// which is how newEntryOrder runs them: a later operation of a session does not
// take its earlier moves behind the deletion of a colleague.
func (b *draftBuilder) plannedOperations() (planned, listed []config.StructuralOp, err error) {
	schema, record := b.editor.schema, b.from.saved.record
	var sessions []string // The one that goes last comes first.
	for i := range slices.Backward(record.Held) {
		if session := record.Held[i].SessionKey(); !slices.Contains(sessions, session) {
			sessions = append(sessions, session)
		}
	}
	for _, session := range slices.Backward(sessions) {
		if b.from.alone && session != b.from.session {
			continue
		}
		if b.leavesOut(session) {
			continue
		}
		ops := slices.DeleteFunc(filterStructuralOps(record.Held, session), func(op config.StructuralOp) bool {
			return refuseUnaddressable(schema, &op) != nil
		})
		ops = withoutCommittedSources(schema, b.from.committed, ops)
		committed := filledIn(schema, b.from.committed)
		plan, err := creationReplayPlan(schema, ops, func(entry string, remade bool) (bool, error) {
			held, err := committed(entry, remade)
			if err != nil {
				return false, err
			}
			if held {
				return true, nil
			}
			return b.filledByOthers(session, entry)
		})
		if err != nil {
			// One session's record must not stop the others from saving.
			draftLogger.Warn("saved operations of a session cannot be planned; the draft shows none of them",
				"code", diagnostic.CodeDoctorStoreIntegrity, "session", session, "error", err)
			continue
		}
		b.planned[session] = true
		planned = append(planned, plan.ops...)
		for _, entry := range plan.positions {
			b.madeBy(session)[entry] = true
		}
		for j := range plan.ops {
			if plan.ops[j].Type != config.StructuralOpCreateEntry {
				continue
			}
			created, err := config.ParseEditPath(plan.ops[j].SourcePath(schema))
			if err != nil {
				return nil, nil, err
			}
			b.makes(session, created)
		}
	}
	for i := range record.Held {
		if b.planned[record.Held[i].SessionKey()] {
			listed = append(listed, record.Held[i])
		}
	}
	return planned, listed, nil
}

// filledByOthers reports whether a session other than session has something saved at
// or below entry, a setting or an inserted member, or made the entry or a node around or
// in it by a copy or a rename, which brings content along. The operations run before the
// settings of all sessions, so a copy of such an entry has to wait.
func (b *draftBuilder) filledByOthers(session, entry string) (bool, error) {
	if b.from.alone {
		return false, nil
	}
	schema, saved := b.editor.schema, b.from.saved
	tokens, err := config.ParseEditPath(entry)
	if err != nil {
		return false, err
	}
	if under := walkMetaReadOnly(saved.meta, schema, tokens); under != nil {
		if slices.ContainsFunc(under.AllSessions(), func(owner string) bool { return owner != session }) {
			return true, nil
		}
	}
	address, err := config.ResolveEditPath(schema, entry)
	if err != nil {
		return false, err
	}
	for i := range saved.record.Held {
		op := &saved.record.Held[i]
		if op.SessionKey() == session {
			continue
		}
		if movesEntry(*op) {
			made, err := config.ResolveEditPath(schema, op.DestinationPath(schema))
			if err != nil {
				continue // It names no entry, so it makes none.
			}
			if made.HasPrefix(address) {
				return true, nil
			}
			if address.HasPrefix(made) {
				return true, nil
			}
			continue
		}
		if op.Type != config.StructuralOpInsertMember {
			continue
		}
		member, err := config.ResolveEditPath(schema, op.SourcePath(schema))
		if err != nil {
			continue // It names no node, so it puts nothing in the entry.
		}
		if member.HasPrefix(address) {
			return true, nil
		}
	}
	return false, nil
}

// leavesOut reports whether the operations of session stay out of the draft,
// because its commit may have applied them to the committed configuration: a
// swap of two names would be undone by a second run. Its saved leaves stay in,
// since they give the same value again.
func (b *draftBuilder) leavesOut(session string) bool {
	switch b.from.saved.stateOf(session) {
	case noteNone, noteRunning:
		return false
	case noteHappened:
		return true
	case noteNeither:
		if !b.from.unfinished {
			return true
		}
		return b.from.session != "" && b.from.session != session
	default:
		panic("BUG: unknown state of a commit note")
	}
}

func (b *draftBuilder) madeBy(session string) map[string]bool {
	if session == b.from.session {
		return b.own
	}
	return b.others
}

// refuseUnaddressable refuses a deletion that the schema cannot address, and
// logs it. An earlier build could record one (`delete-container <leaf>
// <value>`). It removes no node and takes no leaf. Every other operation passes.
func refuseUnaddressable(schema *config.Schema, op *config.StructuralOp) error {
	if !deletesNode(*op) {
		return nil
	}
	path := op.SourcePath(schema)
	if _, err := config.ResolveEditPath(schema, path); err != nil {
		draftLogger.Warn("structural deletion names no configuration node; it removes nothing",
			"code", diagnostic.CodeDoctorStoreIntegrity,
			"path", path, "session", op.SessionKey(), "error", err)
		return fmt.Errorf("deletion of %s: %w", path, err)
	}
	return nil
}

// makes records that a change of session is about to make every list entry on
// path that the tree lacks.
func (b *draftBuilder) makes(session string, path config.EditTokens) {
	entries := b.madeBy(session)
	for end := 1; end <= len(path); end++ {
		// A prefix that stops inside an address, or at a container, is no entry.
		target, ok, err := config.WalkListEntryPath(b.editor.schema, path[:end])
		if err != nil {
			continue
		}
		if !ok {
			continue
		}
		if target.End != end {
			continue
		}
		if walkPath(b.tree, b.editor.schema, path[:end]) == nil {
			entries[path[:end].String()] = true
		}
	}
}

// savedLeaves answers each saved leaf once, sorted by path so that equal
// records give equal drafts. Those that nobody saved yet come last, in the order
// of the change file: nothing else says where an entry that one of them makes
// stands. The changes of one leaf keep their stored order.
func (b *draftBuilder) savedLeaves() ([]draftLeaf, error) {
	schema, meta := b.editor.schema, b.from.saved.meta
	var leaves []draftLeaf
	seen := map[string]bool{}
	for _, session := range meta.AllSessions() {
		if b.from.alone && session != b.from.session {
			continue
		}
		for _, entry := range meta.SessionEntries(schema, session) {
			last := len(entry.Path) - 1
			b.makes(session, entry.Path[:last])
			path := entry.Path.String()
			if seen[path] {
				continue
			}
			seen[path] = true
			owned := walkMetaReadOnly(meta, schema, entry.Path[:last])
			if owned == nil {
				return nil, fmt.Errorf("saved setting has no place in the draft: %s", entry.Path)
			}
			changes := owned.GetAllEntries(entry.Path[last])
			if b.from.alone {
				changes = slices.DeleteFunc(changes, func(change config.MetaEntry) bool {
					return change.SessionKey() != b.from.session
				})
			}
			leaves = append(leaves, draftLeaf{path: entry.Path, changes: changes})
		}
	}
	typed := make(map[string]int, len(b.from.saved.typed))
	for i, path := range b.from.saved.typed {
		typed[path] = i + 1
	}
	slices.SortFunc(leaves, func(x, y draftLeaf) int {
		xPath, yPath := x.path.String(), y.path.String()
		return cmp.Or(cmp.Compare(typed[xPath], typed[yPath]), strings.Compare(xPath, yPath))
	})
	return leaves, nil
}

// applyLeaf applies every change of one leaf. In a draft its entry is created
// even when the change deletes the leaf: the printer reaches the owner of a
// leaf only through its entry, so the change would be lost without it.
func (b *draftBuilder) applyLeaf(leaf *draftLeaf) error {
	last := len(leaf.path) - 1
	parent, name := leaf.path[:last], leaf.path[last]
	sets := slices.ContainsFunc(leaf.changes, func(change config.MetaEntry) bool { return change.Value != "" })
	if sets || !b.from.alone {
		if _, err := walkOrCreateTreeLike(b.tree, b.repeatsOf(parent), b.editor.schema, parent); err != nil {
			return fmt.Errorf("apply saved setting %s: %w", leaf.path, err)
		}
	}
	for _, change := range leaf.changes {
		if err := b.editor.applySessionEntryToTree(b.tree, parent, name, change); err != nil {
			return fmt.Errorf("apply saved setting %s: %w", leaf.path, err)
		}
	}
	b.keepSecretText(parent, name)
	return nil
}

// repeatsOf answers the tree that says whether an entry on path is a repeat,
// stored under a generated key: the candidate or the draft before the rebuild,
// whichever holds the path.
func (b *draftBuilder) repeatsOf(path config.EditTokens) *config.Tree {
	if b.from.candidate != nil && walkPath(b.from.candidate, b.editor.schema, path) != nil {
		return b.from.candidate
	}
	return b.from.saved.tree
}

// keepSecretText gives a secret the encoded text it was stored with. Encoding
// draws a random salt, so a save that changes nothing would else write another
// text each time.
func (b *draftBuilder) keepSecretText(parent config.EditTokens, name string) {
	target := walkPath(b.tree, b.editor.schema, parent)
	if target == nil {
		return
	}
	value, set := target.Get(name)
	if !set {
		return
	}
	for _, source := range []*config.Tree{b.from.candidate, b.from.saved.tree} {
		if source == nil {
			continue
		}
		stood := walkPath(source, b.editor.schema, parent)
		if stood == nil {
			continue
		}
		stored, encoded := stood.StoredSecret(name)
		if !encoded {
			continue
		}
		if before, _ := stood.Get(name); before == value {
			target.SetStoredSecret(name, stored)
			return
		}
	}
}

// applyTouched applies again the leaves at or under the addresses that the last
// round changed: what an operation put or removed there came after them.
func (b *draftBuilder) applyTouched(leaves []draftLeaf) error {
	touched := b.touched
	b.touched = nil
	if len(touched) == 0 {
		return nil
	}
	for i := range leaves {
		under, err := b.editor.underAny(leaves[i].path, touched)
		if err != nil {
			return err
		}
		if !under {
			continue
		}
		if err := b.applyLeaf(&leaves[i]); err != nil {
			return err
		}
	}
	return nil
}

// run applies ops in order. It answers those that have to wait, and whether it
// applied or refused at least one.
func (b *draftBuilder) run(ops []config.StructuralOp) (waiting []config.StructuralOp, progress bool) {
	held := map[string]bool{}    // The activations and member lists that have an operation waiting.
	var unmade []config.EditPath // The entries that waiting operations will make.
	var unread []entryBySession  // The entries in the tree that waiting copies will read.
	for i := range ops {
		op := &ops[i]
		if b.waits(op, held, unmade, unread) {
			waiting = append(waiting, *op)
			if entry := b.copySource(op); entry != nil && !b.filled {
				if source, err := config.ResolveEditPath(b.editor.schema, entry.String()); err == nil {
					unread = append(unread, entryBySession{session: op.SessionKey(), entry: source})
				}
			}
			if address, marks := markAddress(op); marks {
				held[address] = true
			}
			if movesEntry(*op) {
				if made, err := config.ResolveEditPath(b.editor.schema, op.DestinationPath(b.editor.schema)); err == nil {
					unmade = append(unmade, made)
				}
			}
			continue
		}
		progress = true
		b.apply(op)
		waiting = append(waiting, b.undone...)
		b.undone = nil
	}
	return waiting, progress
}

// markAddress names what an activation or a member operation marks. Those that
// mark the same thing run in the order they were typed: once one waits, the
// later ones do. marks is false for every other operation.
func markAddress(op *config.StructuralOp) (address string, marks bool) {
	target := "\x00" + op.ParentPath.String() + "\x00" + op.ListName
	if isMemberOp(*op) {
		return "member" + target, true
	}
	_, marks = activationTargetPath(*op)
	return "activation" + target, marks
}

// membersFirst answers waiting with each member operation of one session in front of the
// copies of the others that read its list. The copy takes what the entry holds, and the
// operations of the session that saved one last are planned behind it.
func (b *draftBuilder) membersFirst(waiting []config.StructuralOp) []config.StructuralOp {
	ordered := make([]config.StructuralOp, 0, len(waiting))
	for i := range waiting {
		at := len(ordered)
		if isMemberOp(waiting[i]) {
			if read := slices.IndexFunc(ordered, func(before config.StructuralOp) bool {
				return b.readsListOf(&before, &waiting[i])
			}); read >= 0 {
				at = read
			}
		}
		ordered = slices.Insert(ordered, at, waiting[i])
	}
	return ordered
}

// readsListOf reports whether duplicate is a copy by another session than that of member,
// a member operation, and reads an entry around its list.
func (b *draftBuilder) readsListOf(duplicate, member *config.StructuralOp) bool {
	if duplicate.Type != config.StructuralOpCopyEntry {
		return false
	}
	if duplicate.SessionKey() == member.SessionKey() {
		return false
	}
	schema := b.editor.schema
	inside, err := config.EditPathHasPrefix(schema, member.SourcePath(schema), duplicate.SourcePath(schema))
	return err == nil && inside
}

// copySource answers the address of the entry that op, a copy, reads in the tree. It is
// nil for every other operation, and for a copy whose source is not there.
func (b *draftBuilder) copySource(op *config.StructuralOp) config.EditTokens {
	if op.Type != config.StructuralOpCopyEntry {
		return nil
	}
	source, err := structuralEntryTokens(b.editor.schema, *op, op.OldKey)
	// refuse-by-default: guards run -- a copy whose source has no address reads no entry, and apply logs it
	if err != nil {
		return nil
	}
	if walkPath(b.tree, b.editor.schema, source) == nil {
		return nil
	}
	return source
}

// lacksSettings reports whether op is a copy of an entry that is in the tree and still
// lacks what another session saved in it. A creation inside the entry, or an operation
// of a colleague, made it before the settings are applied.
//
// The copy of a committed entry holds nothing pending of others, and neither does that
// of an entry which the session of op copied or renamed: its commit does not wait for
// them.
func (b *draftBuilder) lacksSettings(op *config.StructuralOp) bool {
	if b.filled {
		return false
	}
	entry := b.copySource(op)
	if entry == nil {
		return false
	}
	if walkPath(b.from.committed, b.editor.schema, entry) != nil {
		return false
	}
	source, err := config.ResolveEditPath(b.editor.schema, entry.String())
	// refuse-by-default: guards waits -- the tree holds the entry at this address, so it resolves
	if err != nil {
		return false
	}
	if slices.ContainsFunc(b.moves, func(move entryBySession) bool {
		return move.session == op.SessionKey() && source.HasPrefix(move.entry)
	}) {
		return false
	}
	filled, err := b.filledByOthers(op.SessionKey(), entry.String())
	return err == nil && filled
}

// waits reports whether op has to wait: what it acts on is not there or not complete,
// and a saved leaf or a waiting operation can still make it. An operation at, below or
// around an entry of unread waits too, when its session made the copy that waits: the
// copy reads the entry as it was before that operation. What another session does there
// is in the copy, as it is once that session has committed.
func (b *draftBuilder) waits(op *config.StructuralOp, held map[string]bool, unmade []config.EditPath, unread []entryBySession) bool {
	schema := b.editor.schema
	if address, marks := markAddress(op); marks && held[address] {
		return true
	}
	if len(unmade)+len(unread) != 0 {
		path, err := config.ResolveEditPath(schema, op.SourcePath(schema))
		if err == nil && slices.ContainsFunc(unmade, path.HasPrefix) {
			return true
		}
		if err == nil && slices.ContainsFunc(unread, func(read entryBySession) bool {
			return read.session == op.SessionKey() && (path.HasPrefix(read.entry) || read.entry.HasPrefix(path))
		}) {
			return true
		}
	}
	if isMemberOp(*op) {
		if b.changedThisRound(op.ParentPath) {
			return true // The leaves there are applied again first.
		}
		if b.filled {
			// The leaves have removed and added their members, so an insert of a
			// member that is still there has nothing to wait for.
			if target := walkPath(b.tree, schema, op.ParentPath); target != nil && target.HasMultiValueMember(op.ListName, op.NewKey) {
				return false
			}
		}
		return memberOpWaitsForEntries(b.tree, schema, *op)
	}
	if target, activation := activationTargetPath(*op); activation {
		return walkPath(b.tree, schema, target) == nil
	}
	if op.Type != config.StructuralOpCopyEntry {
		return false
	}
	source, err := structuralEntryTokens(schema, *op, op.OldKey)
	if err == nil && walkPath(b.tree, schema, source) == nil {
		return true
	}
	return b.lacksSettings(op)
}

// changedThisRound reports whether an operation of this round changed the node
// around path.
func (b *draftBuilder) changedThisRound(path config.EditTokens) bool {
	if len(b.touched) == 0 {
		return false
	}
	under, err := b.editor.underAny(path, b.touched)
	return err == nil && under
}

// apply runs one operation, or skips it when it does not fit.
func (b *draftBuilder) apply(op *config.StructuralOp) {
	schema := b.editor.schema
	if movesEntry(*op) {
		b.clearLeafOnly(op)
	}
	if err := applyStructuralOps(b.tree, schema, []config.StructuralOp{*op}); err != nil {
		b.skip(op, err.Error())
		return
	}
	if _, marks := markAddress(op); marks {
		b.marks = append(b.marks, *op)
		return
	}
	if movesEntry(*op) {
		b.noteCopy(op)
		if made, err := config.ResolveEditPath(schema, op.DestinationPath(schema)); err == nil {
			b.moves = append(b.moves, entryBySession{session: op.SessionKey(), entry: made})
		}
		delete(b.leafOnly, op.DestinationPath(schema))
		b.touch(op.DestinationPath(schema))
		if op.Type == config.StructuralOpRename {
			b.touch(op.SourcePath(schema))
		}
		return
	}
	if deletesNode(*op) {
		b.touch(op.SourcePath(schema))
		b.undoMarks(op)
	}
}

// noteCopy notes the entry that op, a copy or a rename that ran, made of a pending
// one. Nothing else says that it is pending: the plan of its session does not know
// who made the source, and the entry can have no setting of its own.
func (b *draftBuilder) noteCopy(op *config.StructuralOp) {
	source, err := structuralEntryPath(b.editor.schema, *op, op.OldKey)
	if err != nil {
		return // The operation ran, so its address resolves.
	}
	if !b.own[source] && !b.others[source] && !b.copies[source] {
		return
	}
	made, err := structuralEntryPath(b.editor.schema, *op, op.NewKey)
	if err != nil {
		return // As above.
	}
	if op.Type == config.StructuralOpRename {
		delete(b.copies, source)
	}
	b.copies[made] = true
}

// undoMarks takes the marks at or under a deleted node off the list of those in
// the tree. Those of other sessions run again later: what they marked can come
// back with a saved leaf.
func (b *draftBuilder) undoMarks(deletion *config.StructuralOp) {
	schema := b.editor.schema
	removed, err := config.ResolveEditPath(schema, deletion.SourcePath(schema))
	if err != nil {
		return // plannedOperations dropped such a deletion, so this does not happen.
	}
	var left []config.StructuralOp
	for i := range b.marks {
		under := false
		if path, err := config.ResolveEditPath(schema, b.marks[i].SourcePath(schema)); err == nil {
			under = path.HasPrefix(removed)
		}
		if !under {
			left = append(left, b.marks[i])
			continue
		}
		if b.marks[i].SessionKey() != deletion.SessionKey() {
			b.undone = append(b.undone, b.marks[i])
		}
	}
	b.marks = left
}

// touch marks an address whose leaves have to be applied again, once they were.
func (b *draftBuilder) touch(path string) {
	if !b.filled {
		return
	}
	if address, err := config.ResolveEditPath(b.editor.schema, path); err == nil {
		b.touched = append(b.touched, address)
	}
}

// clearLeafOnly removes the entry at the new name of a copy or a rename when
// only leaves made it, so the operation replaces it. The leaves are applied
// again afterward. An entry that anything else made stays, and the operation
// then does not fit.
func (b *draftBuilder) clearLeafOnly(op *config.StructuralOp) {
	schema := b.editor.schema
	if !b.leafOnly[op.DestinationPath(schema)] {
		return
	}
	parent := walkPath(b.tree, schema, op.ParentPath)
	if parent == nil {
		return
	}
	if parent.GetList(op.ListName)[op.OldKey] == nil {
		return // The operation does not fit, so nothing replaces the entry.
	}
	parent.RemoveListEntry(op.ListName, op.NewKey)
	b.touch(op.DestinationPath(schema))
}

// addUnsaved adds to saved, in memory, everything one account has not saved:
// saved is then the draft as it would be if each session of the account saved
// now. tree, meta and ops are its change file. Where two of its sessions set
// one leaf, the value of session shows, so it goes last.
func (e *Editor) addUnsaved(saved *savedDraft, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp, session string) error {
	owners := meta.AllSessions()
	for i := range ops {
		owners = append(owners, ops[i].SessionKey())
	}
	slices.Sort(owners)
	owners = slices.Compact(owners)
	if at := slices.Index(owners, session); at >= 0 {
		owners = append(slices.Delete(owners, at, at+1), session)
	}
	for _, owner := range owners {
		if err := e.saveOperations(*saved, ops, owner); err != nil {
			return err
		}
		for _, entry := range meta.SessionEntriesOrdered(e.schema, owner, tree) {
			e.saveLeaf(saved.meta, entry)
			saved.typed = append(saved.typed, entry.Path.String())
		}
	}
	return nil
}

// saveOperations makes the operations of session in changeOps, its change file,
// its saved ones. Each that the draft does not hold yet acts once on the saved
// leaves of that session: a rename moves them, and a deletion takes them. The
// leaves of every other session stay where they were typed. An operation that a
// resume moved in the change file, and not yet in the draft, is no new one.
func (e *Editor) saveOperations(saved savedDraft, changeOps []config.StructuralOp, session string) error {
	saved.record.FollowOwners(changeOps)
	fresh := saved.record.NewOperations(session, changeOps)
	for i := range fresh {
		if fresh[i].Type == config.StructuralOpRename {
			if err := rebaseCreatedMetadata(saved.meta, e.schema, fresh[i]); err != nil {
				return fmt.Errorf("move the saved settings of %s: %w", fresh[i].SourcePath(e.schema), err)
			}
			e.dropEmptyEntryMeta(saved.meta, fresh[i])
			continue
		}
		if !deletesNode(fresh[i]) {
			continue
		}
		if refuseUnaddressable(e.schema, &fresh[i]) != nil {
			continue // Logged, and it takes no leaf.
		}
		e.dropDeletedAssignments(saved.meta, fresh[i])
	}
	e.setHeld(saved, session, filterStructuralOps(changeOps, session))
	return nil
}

// dropEmptyEntryMeta removes the record of the old name of a rename when no
// session has a setting there: left behind, it refuses a rename back to it.
func (e *Editor) dropEmptyEntryMeta(meta *config.MetaTree, rename config.StructuralOp) {
	parent := walkMetaReadOnly(meta, e.schema, rename.ParentPath)
	if parent == nil {
		return
	}
	list := parent.GetContainer(rename.ListName)
	if list == nil {
		return
	}
	entry := list.GetListEntry(rename.OldKey)
	if entry == nil {
		return
	}
	if len(entry.AllSessions()) == 0 {
		parent.DeleteMetaListEntry(rename.ListName, rename.OldKey)
	}
}

// saveLeaf adds one change to the saved ones as the last value of its leaf. An
// earlier change of its session that it replaces goes. A change that another
// session saved since stands before it, so the last save wins.
func (e *Editor) saveLeaf(meta *config.MetaTree, entry config.SessionEntry) {
	last := len(entry.Path) - 1
	parent, name, change := entry.Path[:last], entry.Path[last], entry.Entry
	session := change.SessionKey()
	target := walkOrCreateMeta(meta, e.schema, parent)
	changes := target.GetAllEntries(name)
	if change.Member == "" {
		// A whole value goes last, also after what its own session saved, or a
		// member deleted before it would be deleted from it.
		target.RemoveEntry(name)
		for i := range changes {
			if changes[i].SessionKey() == session && wholeReplaces(&change, &changes[i]) {
				continue
			}
			target.SetEntry(name, changes[i])
		}
		target.SetEntry(name, change)
		return
	}
	at := slices.IndexFunc(changes, func(before config.MetaEntry) bool {
		return before.SessionKey() == session && before.Member == change.Member
	})
	savedSince := at >= 0 && slices.ContainsFunc(changes[at:], func(later config.MetaEntry) bool {
		return later.Member == "" || later.SessionKey() != session
	})
	if savedSince {
		target.RemoveSessionMemberEntries(name, session, func(before config.MetaEntry) bool { return before.Member == change.Member })
	}
	target.SetEntry(name, change) // With nothing saved since, it keeps its place among its members.
}

// wholeReplaces reports whether whole, the new value of a leaf, leaves nothing
// of before, an earlier change of the same leaf. A deleted member stays before
// a new list: the committed list can hold it deactivated, and a new list keeps
// that state, while the operator saw the member gone or listed as active.
func wholeReplaces(whole, before *config.MetaEntry) bool {
	if before.Member == "" {
		return true
	}
	if before.Value != "" {
		return true
	}
	return whole.Value == ""
}
