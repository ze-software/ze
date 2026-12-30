// Design: docs/architecture/config/change-file-structural-ops.md -- the creation records the operator did not ask for.
// Related: editor_draft.go -- writeThroughRename and writeThroughCopy record it.
// Related: editor_create_entry.go -- planCreations replays the recorded creation.
// Related: editor_leaflist.go -- writeThroughMemberOp records one for the node around an inserted member.
// Related: editor_commit.go -- a discard and a commit judge whether it is still needed.
// Related: editor_commit_force.go -- a forced commit discards for another user.
// Related: editor_change_base.go -- what the recorded creation was typed against.

package cli

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// recordImplicitCreation answers ops with a create-entry record for the entry
// next names as its source (ParentPath, ListName, OldKey), when this session
// created that entry with assignments alone. `set` records no creation, and an
// operation that takes the entry elsewhere is replayed before the assignments,
// where its source would not exist. The caller MUST hold guard, and MUST append
// next after this returns. changeMeta and ops are the session's change file.
//
// An entry gets no record when the recorded operations already produce it, or
// when this session put nothing in it (sessionChangesUnder): another session's saved
// entry stays that session's. Nor does one the session opened with and somebody else
// removed since, because recreating it would hide that conflict.
//
// The record is marked Implied: the operator never asked for an empty entry, so
// a discard that leaves nothing else of it drops it (dropIdleSources), and a
// commit that finds the entry in the configuration ignores it
// (withoutCommittedSources).
func (e *Editor) recordImplicitCreation(guard storage.WriteGuard, changeMeta *config.MetaTree, ops []config.StructuralOp, next config.StructuralOp) ([]config.StructuralOp, error) {
	creation, at, err := e.implicitCreation(guard, changeMeta, ops, next)
	if err != nil {
		return nil, err
	}
	if creation == nil {
		return ops, nil
	}
	return slices.Insert(ops, at, *creation), nil
}

// implicitCreation answers the record that recordImplicitCreation adds and its
// index in ops, or nil when the entry gets none.
func (e *Editor) implicitCreation(guard storage.WriteGuard, changeMeta *config.MetaTree, ops []config.StructuralOp, next config.StructuralOp) (*config.StructuralOp, int, error) {
	tokens, err := structuralEntryTokens(e.schema, next, next.OldKey)
	if err != nil {
		return nil, 0, err
	}
	entry, err := config.ResolveEditPath(e.schema, tokens.String())
	if err != nil {
		return nil, 0, err
	}
	changed, err := e.sessionChangesUnder(entry, tokens, changeMeta, ops)
	if err != nil {
		return nil, 0, err
	}
	if !changed {
		return nil, 0, nil
	}
	committed, err := e.readCommittedTree(guard)
	if err != nil {
		return nil, 0, err
	}
	opened, err := e.openedText()
	if err != nil {
		return nil, 0, err
	}
	for _, base := range []*config.Tree{committed, opened.tree} {
		if e.recordedOpsProduce(base, ops, next, tokens.String()) {
			return nil, 0, nil
		}
	}
	return e.creationRecord(changeMeta, ops, next, tokens)
}

// creationRecord answers the record of the node at tokens, which the caller
// found to need one, and its index in ops. next gives its owner. The record says
// whose the node was (pendingEntryBase), or else what the entries around it were
// (changeBase), so a commit can ask about it (typedChanges).
func (e *Editor) creationRecord(changeMeta *config.MetaTree, ops []config.StructuralOp, next config.StructuralOp, tokens config.EditTokens) (*config.StructuralOp, int, error) {
	entry, err := config.ResolveEditPath(e.schema, tokens.String())
	if err != nil {
		return nil, 0, err
	}
	at, err := e.creationIndex(ops, entry)
	if err != nil {
		return nil, 0, err
	}
	base, err := e.pendingEntryBase(tokens, changeMeta, ops)
	if err != nil {
		return nil, 0, err
	}
	if base.IsZero() {
		base, err = e.changeBase(tokens, e.shownEntries(tokens), changeMeta, ops)
		if err != nil {
			return nil, 0, err
		}
	}
	return &config.StructuralOp{
		Type:       config.StructuralOpCreateEntry,
		User:       next.User,
		Source:     next.Source,
		Time:       next.Time,
		ParentPath: tokens[:len(tokens)-1],
		ListName:   tokens[len(tokens)-1],
		Implied:    true,
		Base:       base,
	}, at, nil
}

// pendingEntryBase answers the mark of the list entry that tokens name when only
// another session's pending change makes it, and nothing otherwise, also for a node
// that is no list entry. changeBase judges the entries around tokens alone. A digest
// is no answer here: the text can hold an entry of that name that the session
// deleted and set again.
func (e *Editor) pendingEntryBase(tokens config.EditTokens, changeMeta *config.MetaTree, ops []config.StructuralOp) (config.ChangeBase, error) {
	if e.viewScope.isolatesSession() {
		return config.ChangeBase{}, nil // It shows no change of another session.
	}
	_, isEntry, err := config.WalkListEntryPath(e.schema, tokens)
	if err != nil {
		return config.ChangeBase{}, err
	}
	// refuse-by-default: guards creationRecord -- no mark here sends it to changeBase
	if !isEntry {
		return config.ChangeBase{}, nil
	}
	if walkPath(e.tree, e.schema, tokens) == nil {
		return config.ChangeBase{}, nil
	}
	opened, err := e.openedText()
	if err != nil {
		return config.ChangeBase{}, err
	}
	base, err := e.entryBase(&opened, tokens, true, changeMeta, ops)
	if err != nil {
		return config.ChangeBase{}, err
	}
	// refuse-by-default: guards creationRecord -- no mark here sends it to changeBase
	if _, pending := base.PendingList(); !pending {
		return config.ChangeBase{}, nil
	}
	return base, nil
}

// recordImplicitContainer answers ops with a creation record for the node at path,
// which holds the leaf-list of an insert, when settings of this session made that
// node. The insert can take the last of them as an operation (addedMembersAsInserts),
// and a later delete or discard can take any other. Without the record no replay then
// finds a place for the inserted members. The caller MUST hold guard, MUST have found a
// setting of this session under path before the insert took them
// (sessionSettingsUnder), and MUST append the insert after this returns.
//
// There is no record for a node that the operations produce, or that the session
// opened with and somebody else removed since, as for an entry
// (recordImplicitCreation).
func (e *Editor) recordImplicitContainer(guard storage.WriteGuard, changeMeta *config.MetaTree, ops []config.StructuralOp, path []string) ([]config.StructuralOp, error) {
	node, err := config.CanonicalEditPath(e.schema, path)
	if err != nil {
		return nil, err
	}
	committed, err := e.readCommittedTree(guard)
	if err != nil {
		return nil, err
	}
	opened, err := e.openedText()
	if err != nil {
		return nil, err
	}
	for _, base := range []*config.Tree{committed, opened.tree} {
		if entryRemains(e.schema, base.Clone(), ops, e.session.ID, node) {
			return ops, nil
		}
	}
	owner := config.StructuralOp{User: e.session.User, Source: e.session.Origin, Time: e.session.StartTime}
	creation, at, err := e.creationRecord(changeMeta, ops, owner, node)
	if err != nil {
		return nil, err
	}
	return slices.Insert(ops, at, *creation), nil
}

// sessionSettingsUnder reports whether this session set or deleted a leaf or a
// member under the node at path, saved or not.
func (e *Editor) sessionSettingsUnder(changeMeta *config.MetaTree, path []string) bool {
	return slices.ContainsFunc([]*config.MetaTree{e.meta, changeMeta}, func(meta *config.MetaTree) bool {
		under := walkMetaReadOnly(meta, e.schema, path)
		return under != nil && under.HasSession(e.session.ID)
	})
}

// sessionChangesUnder reports whether this session put anything at or under entry,
// saved or not: a setting, an operation that fills it (fillsEntry), or a creation that
// Ze recorded for this session. A toggle, the deletion of a node, a move, and a copy that
// reads the entry put nothing in it. A record made for one of those would leave an empty
// entry once the colleague who made it discards it.
//
// What the session put there before it deleted the entry, or renamed it away, does not
// count: an entry of that name is another one since.
//
// A recorded creation counts although it can hold nothing any more: the session made a
// node there, and without a record of the entry a rename of it has no source, and a
// discard at the new name leaves the creation behind.
//
// The answer does not say that this session alone fills the entry. A colleague can have
// settings there too, and the draft then copies the entry with them (staysCopy).
// tokens is the canonical address of entry.
func (e *Editor) sessionChangesUnder(entry config.EditPath, tokens config.EditTokens, changeMeta *config.MetaTree, ops []config.StructuralOp) (bool, error) {
	for _, meta := range []*config.MetaTree{e.meta, changeMeta} {
		if meta == nil {
			continue
		}
		if under := walkMetaReadOnly(meta, e.schema, tokens); under != nil && under.HasSession(e.session.ID) {
			return true, nil
		}
	}
	changed := false
	for i := range ops {
		if ops[i].SessionKey() != e.session.ID {
			continue
		}
		deletes := deletesNode(ops[i])
		if !deletes && !fillsEntry(ops[i]) && !ops[i].Implied {
			continue
		}
		path, err := config.ResolveEditPath(e.schema, ops[i].SourcePath(e.schema))
		if err != nil {
			if deletes {
				continue // It names no node, so it removed nothing.
			}
			return false, err
		}
		if deletes || ops[i].Type == config.StructuralOpRename {
			if entry.HasPrefix(path) {
				changed = false
				continue
			}
		}
		if deletes {
			continue
		}
		if !path.HasPrefix(entry) {
			continue
		}
		if ops[i].Type == config.StructuralOpCopyEntry && entry.HasPrefix(path) {
			continue // The entry itself is the source.
		}
		changed = true
	}
	return changed, nil
}

// recordedOpsProduce runs this session's entry operations once, as recorded, on
// a copy of base and reports whether next's source entry is there at the end.
// An operation that finds nothing to act on is skipped: conflict checks judge
// it, and here it only produces nothing. A creation below the entry
// materializes the entry without recording it, so that does not count. A copy counts
// also when only a colleague has its source (runProducing).
func (e *Editor) recordedOpsProduce(base *config.Tree, ops []config.StructuralOp, next config.StructuralOp, source string) bool {
	working := base.Clone()
	parentHolding := func() *config.Tree {
		parent := walkPath(working, e.schema, next.ParentPath)
		if parent == nil {
			return nil
		}
		if parent.GetList(next.ListName)[next.OldKey] == nil {
			return nil
		}
		return parent
	}
	for i := range ops {
		if ops[i].SessionKey() != e.session.ID {
			continue
		}
		if ops[i].Type != config.StructuralOpCreateEntry && !movesEntry(ops[i]) && !deletesNode(ops[i]) {
			continue
		}
		before := parentHolding()
		made, err := runProducing(working, e.schema, &ops[i])
		if err != nil {
			continue
		}
		if made != "" && before == nil && made != source {
			if parent := parentHolding(); parent != nil {
				parent.RemoveListEntry(next.ListName, next.OldKey)
			}
		}
	}
	return parentHolding() != nil
}

// runProducing runs op on tree, a copy that only tells which entries the operations of
// a session leave. made is the address of the entry that op puts there with nothing in
// it, or empty.
//
// A creation does so. So does a copy whose source tree lacks, because only a pending
// change of a colleague makes that source. The copy makes its entry once the source is
// there. A creation record for it would take the place of what the copy reads.
func runProducing(tree *config.Tree, schema *config.Schema, op *config.StructuralOp) (made string, err error) {
	err = applyStructuralOps(tree, schema, []config.StructuralOp{*op})
	if op.Type == config.StructuralOpCreateEntry {
		return op.SourcePath(schema), err
	}
	if err == nil {
		return "", nil
	}
	if op.Type != config.StructuralOpCopyEntry {
		return "", err
	}
	source, addressErr := structuralEntryTokens(schema, *op, op.OldKey)
	if addressErr != nil {
		return "", addressErr
	}
	if walkPath(tree, schema, source) != nil {
		return "", err // Its new name is taken.
	}
	destination, addressErr := structuralEntryTokens(schema, *op, op.NewKey)
	if addressErr != nil {
		return "", addressErr
	}
	if walkPath(tree, schema, destination) != nil {
		return "", err
	}
	if _, err := walkOrCreateTree(tree, schema, destination); err != nil {
		return "", err
	}
	return destination.String(), nil
}

func movesEntry(op config.StructuralOp) bool {
	return op.Type == config.StructuralOpRename || op.Type == config.StructuralOpCopyEntry
}

// creationIndex answers where the creation of entry belongs in ops: after the
// last operation of this session that removed the entry from that address or
// put its ancestor there, and before the first later one that names something
// at or under it, which needs the entry to exist.
func (e *Editor) creationIndex(ops []config.StructuralOp, entry config.EditPath) (int, error) {
	start := 0
	for i := range ops {
		if ops[i].SessionKey() != e.session.ID {
			continue
		}
		covers := false
		if deletesNode(ops[i]) || ops[i].Type == config.StructuralOpRename {
			source, err := config.ResolveEditPath(e.schema, ops[i].SourcePath(e.schema))
			if err != nil {
				if deletesNode(ops[i]) {
					continue // It names no node, so it removed nothing.
				}
				return 0, err
			}
			covers = entry.HasPrefix(source)
		}
		if movesEntry(ops[i]) {
			destination, err := config.ResolveEditPath(e.schema, ops[i].DestinationPath(e.schema))
			if err != nil {
				return 0, err
			}
			covers = covers || entry.HasPrefix(destination)
		}
		if covers {
			start = i + 1
		}
	}
	for i := start; i < len(ops); i++ {
		if ops[i].SessionKey() != e.session.ID {
			continue
		}
		path, err := config.ResolveEditPath(e.schema, ops[i].SourcePath(e.schema))
		if err != nil {
			continue // Replay judges a record the schema cannot address.
		}
		if path.HasPrefix(entry) {
			return i, nil
		}
	}
	return len(ops), nil
}

// dropIdleSources answers ops without the implied creations of sessionID that
// no longer create anything the session holds, and without the renames,
// toggles and deletions below that only served them. A discard calls it once it
// removed what it was asked to: the creation stands at the entry's first name,
// which the discard of a later name does not cover, and alone it would commit an
// empty entry. What the operator created stays, and so does a creation a
// remaining copy reads. When somebody else also holds the entry, the other
// operations can act on that one, and then they stay (spare).
//
// The caller MUST hold guard, and MUST have taken the discarded assignments out
// of changeMeta and out of shared, the saved draft. ops is not changed. dropped
// answers what kept leaves out.
func (e *Editor) dropIdleSources(guard storage.WriteGuard, shared savedDraft, changeMeta *config.MetaTree, ops []config.StructuralOp, sessionID string) (kept, dropped []config.StructuralOp, err error) {
	if !slices.ContainsFunc(ops, func(op config.StructuralOp) bool {
		return op.Implied && op.SessionKey() == sessionID
	}) {
		return ops, nil, nil
	}
	unsaved, err := e.assignedPaths(changeMeta, sessionID)
	if err != nil {
		return nil, nil, err
	}
	saved, err := e.assignedPaths(shared.meta, sessionID)
	if err != nil {
		return nil, nil, err
	}
	var others *otherContent
	// The creation of an entry precedes that of an entry below it, so the walk
	// goes backward: a child that is dropped no longer holds its parent.
	kept = slices.Clone(ops)
	for i := range slices.Backward(ops) {
		if !kept[i].Implied {
			continue
		}
		if kept[i].SessionKey() != sessionID {
			continue
		}
		idle, err := idleSource(e.schema, kept[i:], unsaved, saved)
		if err != nil {
			return nil, nil, err
		}
		if len(idle) > 1 {
			if others == nil {
				others, err = e.readOtherContent(guard, shared, sessionID)
				if err != nil {
					return nil, nil, err
				}
			}
			idle, err = others.spare(e.schema, kept, i, idle)
			if err != nil {
				return nil, nil, err
			}
		}
		for _, offset := range slices.Backward(idle) {
			dropped = append(dropped, kept[i+offset])
			kept = slices.Delete(kept, i+offset, i+offset+1)
		}
	}
	return kept, dropped, nil
}

// otherContent is what one session's operations can act on without its own
// creations: the committed configuration, and what other sessions saved.
type otherContent struct {
	committed *config.Tree
	saved     []config.PendingChange
}

// readOtherContent answers what spare judges for sessionID. shared is the saved
// draft. Its record says what is of somebody else; its settings can still show
// what the caller takes out. Lines of the configuration that this build does
// not know refuse nothing here. The caller MUST hold guard.
func (e *Editor) readOtherContent(guard storage.WriteGuard, shared savedDraft, sessionID string) (*otherContent, error) {
	data, err := e.readCommitted(guard)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", e.originalPath, err)
	}
	committed, _, err := parseEditingConfig(string(data), e.schema)
	if err != nil {
		return nil, fmt.Errorf("parse config %s: %w", e.originalPath, err)
	}
	others := &otherContent{committed: committed}
	add := func(change config.PendingChange) {
		if change.SessionID == sessionID {
			return
		}
		if change.Kind == config.PendingChangeDelete {
			return // A deletion puts nothing at its address.
		}
		others.saved = append(others.saved, change)
	}
	for _, entry := range e.allSessionEntries(shared.meta) {
		add(config.PendingChangeFromSessionEntry(entry))
	}
	for i := range shared.record.Held {
		add(shared.record.Held[i].PendingChange(e.schema))
	}
	return others, nil
}

// spare answers which of idle, the operations that only served the implied
// creation ops[at], a discard drops: all of them, unless the entry is there
// without the creation. idle holds indexes from at, the creation first.
//
// An entry in the configuration: with a rename left, everything stays, because
// the rename moves that entry. The draft and the commit both ignore the creation
// while the configuration holds the entry (withoutCommittedSources). With no
// rename the creation goes, and the toggles and deletions stay: they act on the
// entry of the configuration.
//
// An entry another session saved: its toggles stay. A rename goes, because it
// moved this session's entry and left the other one in place. A change that
// session has not saved shows this session no entry, so nothing was meant for it.
func (others *otherContent) spare(schema *config.Schema, ops []config.StructuralOp, at int, idle []int) ([]int, error) {
	before, creation := ops[:at], ops[at]
	entry := append(slices.Clone(creation.ParentPath), creation.ListName)
	renamed := slices.ContainsFunc(idle, func(offset int) bool {
		return ops[at+offset].Type == config.StructuralOpRename
	})
	working := others.committed.Clone()
	if entryRemains(schema, working, before, creation.SessionKey(), entry) {
		if renamed {
			return nil, nil
		}
		return idle[:1], nil
	}
	if renamed {
		return idle, nil
	}
	saved, err := creationHasOwner(schema, creation.SourcePath(schema), others.saved)
	if err != nil {
		return nil, err
	}
	if !saved {
		return idle, nil
	}
	working = others.committed.Clone()
	if _, err := walkOrCreateTree(working, schema, entry); err != nil {
		return nil, err
	}
	if entryRemains(schema, working, before, creation.SessionKey(), entry) {
		return idle[:1], nil
	}
	return idle, nil
}

// entryRemains runs the entry operations of sessionID in ops on tree and
// reports whether tree then holds entry: one they deleted or moved away is
// not there. tree is changed.
func entryRemains(schema *config.Schema, tree *config.Tree, ops []config.StructuralOp, sessionID string, entry []string) bool {
	for i := range ops {
		if ops[i].SessionKey() != sessionID {
			continue
		}
		if ops[i].Type != config.StructuralOpCreateEntry && !movesEntry(ops[i]) && !deletesNode(ops[i]) {
			continue
		}
		if err := applyStructuralOps(tree, schema, ops[i:i+1]); err != nil {
			continue // It found nothing to act on, so it moved nothing.
		}
	}
	return walkPath(tree, schema, entry) != nil
}

// assignedPaths answers the address of every assignment sessionID has in meta.
func (e *Editor) assignedPaths(meta *config.MetaTree, sessionID string) ([]config.EditPath, error) {
	var paths []config.EditPath
	for _, entry := range meta.SessionEntries(e.schema, sessionID) {
		path, err := config.ResolveEditPath(e.schema, entry.Path.String())
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// idleSource follows the entry ops[0] creates through the later operations of
// its session. It answers nothing when the session still holds something of
// the entry, else the indexes in ops, ascending, that only served it.
// An unsaved assignment is at the entry's last name. A saved one can still be
// at any name the entry had since the save, so each of them is looked up.
func idleSource(schema *config.Schema, ops []config.StructuralOp, unsaved, saved []config.EditPath) ([]int, error) {
	address := ops[0].SourcePath(schema)
	entry, err := config.ResolveEditPath(schema, address)
	if err != nil {
		return nil, err
	}
	names := []config.EditPath{entry}
	idle := []int{0}
	for i := 1; i < len(ops); i++ {
		if ops[i].SessionKey() != ops[0].SessionKey() {
			continue
		}
		source, err := config.ResolveEditPath(schema, ops[i].SourcePath(schema))
		if err != nil {
			if deletesNode(ops[i]) {
				continue // It names no node, so it removed nothing.
			}
			return nil, err
		}
		if ops[i].Type == config.StructuralOpInsertEntry {
			reference, err := structuralEntryPath(schema, ops[i], ops[i].NewKey)
			if err != nil {
				return nil, err
			}
			beside, err := config.ResolveEditPath(schema, reference)
			if err != nil {
				return nil, err
			}
			if source.HasPrefix(entry) {
				return nil, nil // The move needs both entries it names.
			}
			if beside.HasPrefix(entry) {
				return nil, nil
			}
			continue
		}
		if ops[i].Type == config.StructuralOpRename && entry.HasPrefix(source) {
			if entry.Equal(source) {
				idle = append(idle, i)
			}
			address, err = config.RebaseEditPath(schema, address, ops[i].SourcePath(schema), ops[i].DestinationPath(schema))
			if err != nil {
				return nil, err
			}
			entry, err = config.ResolveEditPath(schema, address)
			if err != nil {
				return nil, err
			}
			names = append(names, entry)
			continue
		}
		if entry.HasPrefix(source) && (movesEntry(ops[i]) || deletesNode(ops[i])) {
			return nil, nil // A copy reads the entry, or a deletion accounts for it.
		}
		if movesEntry(ops[i]) {
			destination, err := config.ResolveEditPath(schema, ops[i].DestinationPath(schema))
			if err != nil {
				return nil, err
			}
			if destination.HasPrefix(entry) {
				return nil, nil
			}
		}
		if !source.HasPrefix(entry) {
			continue
		}
		if fillsEntry(ops[i]) {
			return nil, nil
		}
		idle = append(idle, i)
	}
	if slices.ContainsFunc(unsaved, func(path config.EditPath) bool { return path.HasPrefix(entry) }) {
		return nil, nil
	}
	for _, name := range names {
		if slices.ContainsFunc(saved, func(path config.EditPath) bool { return path.HasPrefix(name) }) {
			return nil, nil
		}
	}
	return idle, nil
}

// fillsEntry reports whether op puts content below an entry. A toggle and a
// deletion only change content that something else put there, and an implied
// creation only holds content that an assignment or another operation puts there.
func fillsEntry(op config.StructuralOp) bool {
	if movesEntry(op) {
		return true
	}
	if op.Type == config.StructuralOpCreateEntry {
		return !op.Implied
	}
	return op.Type == config.StructuralOpInsertMember
}

// withoutCommittedSources answers ops, one session's, without the implied
// creations of nodes that committed already holds when their turn comes. The
// session recorded such a creation because the configuration lacked the node,
// and another commit added it since. A rename or copy then reads the entry
// the configuration holds, as it does any other: with the creation, it would
// take this session's leaves alone and lose the rest without a word. An
// inserted member goes into the committed container either way.
// Every replay on a committed tree MUST go through it first. committed is not
// changed.
func withoutCommittedSources(schema *config.Schema, committed *config.Tree, ops []config.StructuralOp) []config.StructuralOp {
	if !slices.ContainsFunc(ops, func(op config.StructuralOp) bool { return op.Implied }) {
		return ops
	}
	working := committed.Clone()
	kept := make([]config.StructuralOp, 0, len(ops))
	for i := range ops {
		if ops[i].Implied {
			entry := append(slices.Clone(ops[i].ParentPath), ops[i].ListName)
			if walkPath(working, schema, entry) != nil {
				continue
			}
		}
		kept = append(kept, ops[i])
		if ops[i].Type != config.StructuralOpCreateEntry && !movesEntry(ops[i]) && !deletesNode(ops[i]) {
			continue
		}
		if err := applyStructuralOps(working, schema, ops[i:i+1]); err != nil {
			continue // The conflict checks and the commit judge this operation.
		}
	}
	return kept
}
