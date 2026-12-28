// Design: docs/architecture/config/change-file-structural-ops.md -- what a recorded delete takes.
// Related: editor_draft_rebuild.go -- a delete that a save adds to the draft takes the session's saved leaves.
// Related: editor_create_entry.go -- planCreations moves a recorded deletion with its entry.

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
)

// recordedDeletion is one delete operation of a change file with the address its
// replay removes. current is where the deleted address is after the session's
// later renames, because the creation plan replays a descendant deletion at its
// renamed ancestor (planCreations). A rename of an entry made after the deletion
// does not move it. index is its place in the operations it was read from.
type recordedDeletion struct {
	index   int
	op      config.StructuralOp
	current config.EditPath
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
		if _, err := config.ResolveEditPath(schema, ops[i].SourcePath(schema)); err != nil {
			// A deletion the schema cannot address removes no node, so no
			// assignment depends on it. refuseUnaddressable logs such a record.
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
		deletions = append(deletions, recordedDeletion{index: i, op: ops[i], current: resolved})
	}
	return deletions, nil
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

// restoreOtherAssignments puts back into tree the leaves that meta still holds
// below the node op removed from it. They are what other logins of the account
// have not saved: a line of the change file prints the value in the tree, so
// without this their settings would go from the file with the node. The caller
// MUST have called dropDeletedAssignments.
func (e *Editor) restoreOtherAssignments(tree *config.Tree, meta *config.MetaTree, op config.StructuralOp) error {
	parent := walkMetaReadOnly(meta, e.schema, op.ParentPath)
	if parent == nil {
		return nil
	}
	node := parent.GetContainer(op.ListName)
	if node == nil {
		return nil
	}
	if op.Type == config.StructuralOpDeleteEntry && node.GetListEntry(op.OldKey) == nil {
		return nil
	}
	removed, err := config.ResolveEditPath(e.schema, op.SourcePath(e.schema))
	if err != nil {
		return err
	}
	for _, entry := range e.allSessionEntries(meta) {
		under, err := e.underAny(entry.Path, []config.EditPath{removed})
		if err != nil {
			return err
		}
		if !under {
			continue
		}
		if err := e.rebuildLeaf(tree, meta, entry.Path); err != nil {
			return err
		}
	}
	return nil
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

// allSessionEntries answers the assignments of every session in meta.
func (e *Editor) allSessionEntries(meta *config.MetaTree) []config.SessionEntry {
	sessions := meta.AllSessions()
	entries := make([]config.SessionEntry, 0, len(sessions))
	for _, sessionID := range sessions {
		entries = append(entries, meta.SessionEntries(e.schema, sessionID)...)
	}
	return entries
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
