// Design: docs/architecture/config/change-file-structural-ops.md -- assignments saved under a recorded delete.
// Related: editor_draft.go -- SaveDraft replays a recorded delete at every save.
// Related: editor_create_entry.go -- prepareDraftReplay keeps the other owners.
// Related: editor_discard_saved.go -- discard puts the deleted node back.

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
)

// recordedDeletion is one delete operation of a change file with the two
// addresses its replay can remove. recorded is where the operator deleted.
// current is where that address is after the session's later renames, because
// the creation plan replays a descendant deletion at its renamed ancestor
// (planCreations). A rename of an entry made after the deletion does not move
// it. index is its place in the operations it was read from.
type recordedDeletion struct {
	index    int
	op       config.StructuralOp
	recorded config.EditPath
	current  config.EditPath
}

func deletesNode(op config.StructuralOp) bool {
	// Every other operation keeps the leaves below the node it names.
	//exhaustive:ignore
	switch op.Type {
	case config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
		return true
	}
	return false
}

// recordedDeletions answers the deletions of ops. The operations of one change
// file bound both loops.
func recordedDeletions(schema *config.Schema, ops []config.StructuralOp) ([]recordedDeletion, error) {
	var deletions []recordedDeletion
	for i := range ops {
		if !deletesNode(ops[i]) {
			continue
		}
		recorded, err := config.ResolveEditPath(schema, ops[i].SourcePath(schema))
		if err != nil {
			// A deletion the schema cannot address removes no node, so no
			// assignment depends on it. creationFootprint reports such a record.
			continue
		}
		tokens, err := config.ParseEditPath(ops[i].SourcePath(schema))
		if err != nil {
			return nil, err
		}
		current := config.EditTokens(tokens)
		for j := i + 1; j < len(ops); j++ {
			if ops[j].SessionKey() != ops[i].SessionKey() {
				continue
			}
			if deletesNode(ops[j]) {
				ended, err := config.EditPathHasPrefix(schema, current.String(), ops[j].SourcePath(schema))
				if err != nil {
					continue // It removes no node either.
				}
				if ended {
					break // Later renames move what was made after this one.
				}
				continue
			}
			if ops[j].Type != config.StructuralOpRename {
				continue
			}
			// Replay refuses a rename the schema cannot address. Refusing it here
			// as well would block the discard that removes the record.
			source, err := structuralEntryTokens(schema, ops[j], ops[j].OldKey)
			if err != nil {
				continue
			}
			destination, err := structuralEntryTokens(schema, ops[j], ops[j].NewKey)
			if err != nil {
				continue
			}
			later, err := config.EditPathHasPrefix(schema, source.String(), current.String())
			if err != nil {
				return nil, err
			}
			if later {
				continue // The rename moves an entry made after the deletion.
			}
			current, err = config.RebaseEditTokens(schema, current, source, destination)
			if err != nil {
				return nil, err
			}
		}
		resolved, err := config.ResolveEditPath(schema, current.String())
		if err != nil {
			return nil, err
		}
		deletions = append(deletions, recordedDeletion{index: i, op: ops[i], recorded: recorded, current: resolved})
	}
	return deletions, nil
}

func (deletion *recordedDeletion) removes(path config.EditPath) bool {
	return path.HasPrefix(deletion.recorded) || path.HasPrefix(deletion.current)
}

// assignmentsUnderDelete selects the assignments SaveDraft MUST leave in the
// change file: those a deletion in ops removes when it is replayed. A deletion
// stays recorded until publication and runs again at every save, on a draft that
// already holds what the session set after it. Only an assignment replayed
// after the deletion each time survives that. ops MUST be one session's.
func (e *Editor) assignmentsUnderDelete(ops []config.StructuralOp) (func(config.EditTokens) (bool, error), error) {
	deletions, err := recordedDeletions(e.schema, ops)
	if err != nil {
		return nil, err
	}
	return func(path config.EditTokens) (bool, error) {
		if len(deletions) == 0 {
			return false, nil
		}
		resolved, err := config.ResolveEditPath(e.schema, path.String())
		if err != nil {
			return false, err
		}
		for i := range deletions {
			if deletions[i].removes(resolved) {
				return true, nil
			}
		}
		return false, nil
	}, nil
}

// entryStart answers the index after the last deletion in ops, by sessionID,
// that removed entry. Every operation before it acted on an earlier entry of
// that name, so a rename or a copy of entry takes none of them along.
func entryStart(schema *config.Schema, ops []config.StructuralOp, entry config.EditTokens, sessionID string) (int, error) {
	resolved, err := config.ResolveEditPath(schema, entry.String())
	if err != nil {
		return 0, err
	}
	deletions, err := recordedDeletions(schema, ops)
	if err != nil {
		return 0, err
	}
	start := 0
	for i := range deletions {
		if deletions[i].op.SessionKey() != sessionID {
			continue
		}
		if resolved.HasPrefix(deletions[i].current) {
			start = deletions[i].index + 1
		}
	}
	return start, nil
}

// dropDeletedAssignments removes from meta the assignments of the deleting
// session at or under the node op removes. They went with that node: left
// behind, a later copy or rename of an entry made there again carries them.
// The other sessions keep theirs. With none left the node goes too, because a
// rename onto a name whose metadata is still there is refused.
func (e *Editor) dropDeletedAssignments(meta *config.MetaTree, op config.StructuralOp) {
	parent := walkMetaReadOnly(meta, e.schema, op.ParentPath)
	if parent == nil {
		return
	}
	if op.Type != config.StructuralOpDeleteEntry {
		// A presence or flex container can also hold a value under its name.
		parent.RemoveSessionEntry(op.ListName, op.SessionKey())
	}
	node := parent.GetContainer(op.ListName)
	if node == nil {
		return
	}
	if op.Type == config.StructuralOpDeleteEntry {
		node = node.GetListEntry(op.OldKey)
		if node == nil {
			return
		}
	}
	node.RemoveSession(op.SessionKey())
	if len(node.AllSessions()) != 0 {
		return
	}
	if op.Type == config.StructuralOpDeleteEntry {
		parent.DeleteMetaListEntry(op.ListName, op.OldKey)
		return
	}
	parent.DeleteMetaContainer(op.ListName)
}

// dropDeletedMemberOps answers ops without the member operations that the
// session of deletion recorded at or under the node it removes. They went with
// that node, as its assignments do (dropDeletedAssignments): left behind, a
// rename of an entry above the node would carry them to an address where no
// list is, and the commit would be stale. The caller MUST pass ops as they are
// before it appends deletion. ops is not changed.
func dropDeletedMemberOps(schema *config.Schema, ops []config.StructuralOp, deletion config.StructuralOp) ([]config.StructuralOp, error) {
	if !slices.ContainsFunc(ops, isMemberOp) {
		return ops, nil
	}
	removed, err := config.ResolveEditPath(schema, deletion.SourcePath(schema))
	if err != nil {
		return nil, err
	}
	kept := make([]config.StructuralOp, 0, len(ops))
	for i := range ops {
		if isMemberOp(ops[i]) && ops[i].SessionKey() == deletion.SessionKey() {
			path, err := config.ResolveEditPath(schema, ops[i].SourcePath(schema))
			// Replay judges a record the schema cannot address, so it stays.
			if err == nil && path.HasPrefix(removed) {
				continue
			}
		}
		kept = append(kept, ops[i])
	}
	return kept, nil
}

// retainUnderDelete copies into the change file the assignments of this session
// that draftMeta holds under one of its deletions and the change file lacks. A
// rename brings saved assignments there: they were consumed at the old name,
// and the next replay of the deletion would remove them. A leaf is copied with
// all its assignments, so the members of a leaf-list keep their order.
// The caller MUST write the change file afterward. The parsed draft's entries
// bound every loop.
func (e *Editor) retainUnderDelete(changeTree *config.Tree, changeMeta *config.MetaTree, draft *config.Tree, draftMeta *config.MetaTree, underDelete func(config.EditTokens) (bool, error)) error {
	held := make(map[string]int)
	for _, entry := range changeMeta.SessionEntries(e.schema, e.session.ID) {
		held[entry.Path.String()]++
	}
	saved := make(map[string][]config.SessionEntry)
	var leaves []string
	for _, entry := range draftMeta.SessionEntriesOrdered(e.schema, e.session.ID, draft) {
		path := entry.Path.String()
		if len(saved[path]) == 0 {
			leaves = append(leaves, path)
		}
		saved[path] = append(saved[path], entry)
	}
	for _, path := range leaves {
		entries := saved[path]
		if held[path] == len(entries) {
			continue
		}
		stays, err := underDelete(entries[0].Path)
		if err != nil {
			return err
		}
		if !stays {
			continue
		}
		last := len(entries[0].Path) - 1
		parent, leaf := entries[0].Path[:last], entries[0].Path[last]
		target, err := e.walkOrCreateChange(changeTree, parent)
		if err != nil {
			return err
		}
		owned := walkOrCreateMeta(changeMeta, e.schema, parent)
		owned.RemoveSessionEntry(leaf, e.session.ID)
		for _, entry := range entries {
			owned.SetEntry(leaf, entry.Entry)
		}
		target.Delete(leaf)
		for _, entry := range owned.GetAllEntries(leaf) {
			if err := e.applySessionEntryToTree(changeTree, parent, leaf, entry); err != nil {
				return err
			}
		}
		if source := walkPath(draft, e.schema, parent); source != nil {
			if stored, ok := source.StoredSecret(leaf); ok {
				target.SetStoredSecret(leaf, stored)
			}
		}
	}
	return nil
}

// allSessionEntries answers the assignments of every session in meta.
func (e *Editor) allSessionEntries(meta *config.MetaTree) []config.SessionEntry {
	sessions := meta.AllSessions()
	entries := make([]config.SessionEntry, 0, len(sessions))
	for _, sessionID := range sessions {
		entries = append(entries, meta.SessionEntries(e.schema, sessionID)...)
	}
	return entries
}

// otherOwnersUnderDelete answers the saved assignments that a replayed deletion
// would take from the other sessions. It answers only for a node the deleting
// session set again: that node is in the draft after the replay, so another
// session's edit of it is still an edit of something. ops and pending are the
// operations and assignments of the change file about to be replayed on meta.
func (e *Editor) otherOwnersUnderDelete(meta *config.MetaTree, ops []config.StructuralOp, pending []config.SessionEntry) ([]config.SessionEntry, error) {
	deletions, err := recordedDeletions(e.schema, ops)
	if err != nil {
		return nil, err
	}
	setAgain := false
	remade := make([]bool, len(deletions))
	for i := range deletions {
		for _, entry := range pending {
			if entry.Entry.SessionKey() != deletions[i].op.SessionKey() {
				continue
			}
			path, err := config.ResolveEditPath(e.schema, entry.Path.String())
			if err != nil {
				return nil, err
			}
			if deletions[i].removes(path) {
				remade[i], setAgain = true, true
				break
			}
		}
	}
	if !setAgain {
		return nil, nil
	}
	var kept []config.SessionEntry
	for _, sessionID := range meta.AllSessions() {
		for _, entry := range meta.SessionEntriesOrdered(e.schema, sessionID, e.tree) {
			path, err := config.ResolveEditPath(e.schema, entry.Path.String())
			if err != nil {
				return nil, err
			}
			keep := false
			for i := range deletions {
				if !deletions[i].removes(path) {
					continue
				}
				if deletions[i].op.SessionKey() == sessionID {
					keep = false // Its own deletion decides, whoever else set the node again.
					break
				}
				keep = keep || remade[i]
			}
			if keep {
				kept = append(kept, entry)
			}
		}
	}
	return kept, nil
}

// restoreDeletedNodes puts back into the draft tree the committed content of
// each node that a discarded operation of sessionID removed or moved, then
// replays the assignments the draft still holds below it. A leaf restored by its metadata
// alone leaves out the children nobody assigned. It answers the addresses it
// restored. meta MUST no longer hold the discarded assignments.
func (e *Editor) restoreDeletedNodes(tree, committed *config.Tree, meta *config.MetaTree, ops []config.StructuralOp, sessionID, prefix string) ([]config.EditPath, error) {
	mine := filterStructuralOps(ops, sessionID)
	deletions, err := recordedDeletions(e.schema, mine)
	if err != nil {
		return nil, err
	}
	restored, err := e.restoreMovedEntries(tree, committed, mine, prefix)
	if err != nil {
		return nil, err
	}
	for i := range deletions {
		op := deletions[i].op
		if !deletions[i].recorded.Equal(deletions[i].current) {
			continue // A later rename moved the parent, so the draft has no such address.
		}
		if prefix != "" {
			discarded, err := structuralOpUnderDiscard(e.schema, op, prefix)
			if err != nil {
				return nil, err
			}
			if !discarded {
				continue
			}
		}
		original := walkPath(committed, e.schema, op.ParentPath)
		if original == nil {
			continue
		}
		if !holdsDeletedNode(original, op) {
			continue // The session deleted a node of its own; pruning removes it.
		}
		working, err := e.walkOrCreateIn(tree, op.ParentPath)
		if err != nil {
			return nil, err
		}
		//exhaustive:ignore
		switch op.Type {
		case config.StructuralOpDeleteEntry:
			working.RestoreListEntry(op.ListName, op.OldKey, original)
		case config.StructuralOpDeleteContainer:
			restoreContainer(working, original, op.ListName)
		case config.StructuralOpDeleteList:
			restoreList(working, original, op.ListName)
		}
		restored = append(restored, deletions[i].recorded)
	}
	if len(restored) == 0 {
		return nil, nil
	}
	for _, owner := range meta.AllSessions() {
		for _, entry := range meta.SessionEntriesOrdered(e.schema, owner, e.tree) {
			under, err := e.underAny(entry.Path, restored)
			if err != nil {
				return nil, err
			}
			if !under {
				continue
			}
			leaf := len(entry.Path) - 1
			if err := e.applySessionEntryToTree(tree, entry.Path[:leaf], entry.Path[leaf], entry.Entry); err != nil {
				return nil, err
			}
		}
	}
	return restored, nil
}

// restoreMovedEntries undoes in the draft tree the renames and copies that
// discarding prefix drops from ops, one session's operations. Each name a
// rename left gets its committed entry back, and each name a rename or a copy
// took becomes what the committed configuration holds there, usually nothing.
// Moves of entries the session created are left to pruneDiscardedCreations. It
// answers the addresses it restored.
func (e *Editor) restoreMovedEntries(tree, committed *config.Tree, ops []config.StructuralOp, prefix string) ([]config.EditPath, error) {
	if !slices.ContainsFunc(ops, movesEntry) {
		return nil, nil
	}
	var kept []config.StructuralOp
	if prefix != "" {
		for i := range ops {
			discarded, err := structuralOpUnderDiscard(e.schema, ops[i], prefix)
			if err != nil {
				return nil, err
			}
			if !discarded {
				kept = append(kept, ops[i])
			}
		}
	}
	before, err := planCreations(e.schema, ops)
	if err != nil {
		return nil, err
	}
	after, err := planCreations(e.schema, kept)
	if err != nil {
		return nil, err
	}
	var restored []config.EditPath
	for i := range before.ops {
		op := &before.ops[i]
		if !movesEntry(*op) {
			continue
		}
		if slices.ContainsFunc(after.ops, func(other config.StructuralOp) bool { return sameMove(*op, other) }) {
			continue
		}
		keys := []string{op.NewKey}
		if op.Type == config.StructuralOpRename {
			keys = append(keys, op.OldKey)
		}
		for _, key := range keys {
			address, err := e.restoreMovedName(tree, committed, after.ops, *op, key)
			if err != nil {
				return nil, err
			}
			restored = append(restored, address...)
		}
	}
	return restored, nil
}

func sameMove(a, b config.StructuralOp) bool {
	if a.Type != b.Type {
		return false
	}
	if a.ListName != b.ListName {
		return false
	}
	if a.OldKey != b.OldKey {
		return false
	}
	if a.NewKey != b.NewKey {
		return false
	}
	return slices.Equal(a.ParentPath, b.ParentPath)
}

// restoreMovedName makes the entry key of move's list what the committed
// configuration holds, and answers its address, or nothing when it leaves the
// name alone. remaining are the operations the discard keeps: a name one of
// them still takes stays, and a committed parent one of them renamed is read
// at the name it was committed under.
func (e *Editor) restoreMovedName(tree, committed *config.Tree, remaining []config.StructuralOp, move config.StructuralOp, key string) ([]config.EditPath, error) {
	entry, err := structuralEntryTokens(e.schema, move, key)
	if err != nil {
		return nil, err
	}
	for i := range remaining {
		if !movesEntry(remaining[i]) {
			continue
		}
		taken, err := structuralEntryTokens(e.schema, remaining[i], remaining[i].NewKey)
		if err != nil {
			return nil, err
		}
		if slices.Equal(taken, entry) {
			return nil, nil
		}
	}
	parent, err := committedPathOf(e.schema, remaining, move.ParentPath)
	if err != nil {
		return nil, err
	}
	original := walkPath(committed, e.schema, parent)
	working := walkPath(tree, e.schema, move.ParentPath)
	if working == nil {
		if original == nil {
			return nil, nil // Neither tree holds the list, so nothing was moved there.
		}
		if original.GetList(move.ListName)[key] == nil {
			return nil, nil
		}
		working, err = e.walkOrCreateIn(tree, move.ParentPath)
		if err != nil {
			return nil, err
		}
	}
	working.RestoreListEntry(move.ListName, key, original)
	address, err := config.ResolveEditPath(e.schema, entry.String())
	if err != nil {
		return nil, err
	}
	return []config.EditPath{address}, nil
}

func holdsDeletedNode(parent *config.Tree, op config.StructuralOp) bool {
	entries := parent.GetList(op.ListName)
	if op.Type == config.StructuralOpDeleteContainer {
		// A presence or flex container can also hold a value or named entries.
		_, hasValue := parent.Get(op.ListName)
		return hasValue || len(entries) != 0 || parent.GetContainer(op.ListName) != nil
	}
	if op.Type == config.StructuralOpDeleteList {
		return len(entries) != 0
	}
	return entries[op.OldKey] != nil
}

func (e *Editor) underAny(path config.EditTokens, ancestors []config.EditPath) (bool, error) {
	if len(ancestors) == 0 {
		return false, nil
	}
	resolved, err := config.ResolveEditPath(e.schema, path.String())
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(ancestors, resolved.HasPrefix), nil
}
