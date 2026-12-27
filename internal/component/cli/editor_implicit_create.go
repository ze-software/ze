// Design: docs/architecture/config/change-file-structural-ops.md -- the creation record of an entry `set` created.
// Related: editor_draft.go -- writeThroughRename and writeThroughCopy record it.
// Related: editor_create_entry.go -- planCreations replays the recorded creation.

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
// when this session holds no change under it: another session's saved entry
// stays that session's. Nor does one the session opened with and somebody else
// removed since, because recreating it would hide that conflict.
func (e *Editor) recordImplicitCreation(guard storage.WriteGuard, changeMeta *config.MetaTree, ops []config.StructuralOp, next config.StructuralOp) ([]config.StructuralOp, error) {
	tokens, err := structuralEntryTokens(e.schema, next, next.OldKey)
	if err != nil {
		return nil, err
	}
	entry, err := config.ResolveEditPath(e.schema, tokens.String())
	if err != nil {
		return nil, err
	}
	changed, err := e.sessionChangesUnder(entry, changeMeta, ops)
	if err != nil {
		return nil, err
	}
	if !changed {
		return ops, nil
	}
	committed, err := e.readCommittedTree(guard)
	if err != nil {
		return nil, err
	}
	opened, _, err := parseConfigWithFormat(e.originalContent, e.schema)
	if err != nil {
		return nil, fmt.Errorf("read the configuration this session opened: %w", err)
	}
	for _, base := range []*config.Tree{committed, opened} {
		if e.recordedOpsProduce(base, ops, next, tokens.String()) {
			return ops, nil
		}
	}
	at, err := e.creationIndex(ops, entry)
	if err != nil {
		return nil, err
	}
	return slices.Insert(ops, at, config.StructuralOp{
		Type:       config.StructuralOpCreateEntry,
		User:       next.User,
		Source:     next.Source,
		Time:       next.Time,
		ParentPath: tokens[:len(tokens)-1],
		ListName:   tokens[len(tokens)-1],
	}), nil
}

// sessionChangesUnder reports whether this session assigned, created or toggled
// anything at or under entry, saved or not. A deletion of the entry is no claim
// to the entry another session puts there afterward.
func (e *Editor) sessionChangesUnder(entry config.EditPath, changeMeta *config.MetaTree, ops []config.StructuralOp) (bool, error) {
	for _, meta := range []*config.MetaTree{e.meta, changeMeta} {
		if meta == nil {
			continue
		}
		for _, change := range meta.SessionEntries(e.schema, e.session.ID) {
			path, err := config.ResolveEditPath(e.schema, change.Path.String())
			if err != nil {
				return false, err
			}
			if path.HasPrefix(entry) {
				return true, nil
			}
		}
	}
	for i := range ops {
		if ops[i].SessionKey() != e.session.ID {
			continue
		}
		if deletesNode(ops[i]) {
			continue
		}
		path, err := config.ResolveEditPath(e.schema, ops[i].SourcePath(e.schema))
		if err != nil {
			return false, err
		}
		if path.HasPrefix(entry) {
			return true, nil
		}
	}
	return false, nil
}

// recordedOpsProduce runs this session's entry operations once, as recorded, on
// a copy of base and reports whether next's source entry is there at the end.
// An operation that finds nothing to act on is skipped: conflict checks judge
// it, and here it only produces nothing. A creation below the entry
// materializes the entry without recording it, so that does not count.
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
		creates := ops[i].Type == config.StructuralOpCreateEntry
		if !creates && !movesEntry(ops[i]) && !deletesNode(ops[i]) {
			continue
		}
		before := parentHolding()
		if err := applyStructuralOps(working, e.schema, ops[i:i+1], true); err != nil {
			continue
		}
		if creates && before == nil && ops[i].SourcePath(e.schema) != source {
			if parent := parentHolding(); parent != nil {
				parent.RemoveListEntry(next.ListName, next.OldKey)
			}
		}
	}
	return parentHolding() != nil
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
