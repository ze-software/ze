// Design: docs/architecture/config/change-file-structural-ops.md -- the creation records the operator did not ask for.
// Related: editor_draft.go -- writeThroughRename and writeThroughCopy record it.
// Related: editor_create_entry.go -- planCreations replays the recorded creation.
// Related: editor_leaflist.go -- writeThroughMemberOp records one for the parent of an inserted member.
// Related: editor_commit.go -- a discard and a commit judge whether it is still needed.
// Related: editor_commit_force.go -- a forced commit discards for another user.
// Related: editor_change_base.go -- what the recorded creation was typed against.

package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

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
//
// The record is marked Implied: the operator never asked for an empty entry, so
// a discard that leaves nothing else of it drops it (dropIdleSources), and a
// commit that finds the entry in the configuration ignores it
// (withoutCommittedSources).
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
	base, err := e.changeBase(tokens, e.shownEntries(tokens), changeMeta, ops)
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
		Implied:    true,
		Base:       base,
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
// of changeMeta and out of the saved draft. ops is not changed.
func (e *Editor) dropIdleSources(guard storage.WriteGuard, changeMeta *config.MetaTree, ops []config.StructuralOp, sessionID string) ([]config.StructuralOp, error) {
	if !slices.ContainsFunc(ops, func(op config.StructuralOp) bool {
		return op.Implied && op.SessionKey() == sessionID
	}) {
		return ops, nil
	}
	shared, err := e.readSavedDraft(guard)
	if err != nil {
		return nil, err
	}
	draft, draftMeta := shared.tree, shared.meta
	unsaved, err := e.assignedPaths(changeMeta, sessionID)
	if err != nil {
		return nil, err
	}
	saved, err := e.assignedPaths(draftMeta, sessionID)
	if err != nil {
		return nil, err
	}
	var others *otherContent
	// The creation of an entry precedes that of an entry below it, so the walk
	// goes backward: a child that is dropped no longer holds its parent.
	kept := slices.Clone(ops)
	for i := range slices.Backward(ops) {
		if !kept[i].Implied {
			continue
		}
		if kept[i].SessionKey() != sessionID {
			continue
		}
		idle, err := idleSource(e.schema, kept[i:], unsaved, saved)
		if err != nil {
			return nil, err
		}
		if len(idle) > 1 {
			if others == nil {
				others, err = e.readOtherContent(guard, draft, draftMeta, changeMeta, ops, sessionID)
				if err != nil {
					return nil, err
				}
			}
			idle, err = others.spare(e.schema, kept, i, idle)
			if err != nil {
				return nil, err
			}
		}
		for _, offset := range slices.Backward(idle) {
			kept = slices.Delete(kept, i+offset, i+offset+1)
		}
	}
	return kept, nil
}

// otherContent is what one session's operations can act on without its own
// creations: the committed configuration, and what the shared draft holds for
// the pending changes of other sessions.
type otherContent struct {
	committed *config.Tree
	draft     *config.Tree
	pending   []config.PendingChange
}

// readOtherContent reads what spare judges for sessionID. draft,
// draftMeta, changeMeta and ops are the shared draft and that session's change
// file as the caller is about to write it. A failed listing or read is an
// error: it never means that nobody else holds an entry. The caller MUST hold
// guard. The change files of the configuration bound the loop.
func (e *Editor) readOtherContent(guard storage.WriteGuard, draft *config.Tree, draftMeta, changeMeta *config.MetaTree, ops []config.StructuralOp, sessionID string) (*otherContent, error) {
	committed, err := e.readCommittedTree(guard)
	if err != nil {
		return nil, err
	}
	others := &otherContent{committed: committed, draft: draft}
	add := func(change config.PendingChange) {
		if change.SessionID == sessionID {
			return
		}
		if change.Kind == config.PendingChangeDelete {
			return // A deletion puts nothing at its address.
		}
		others.pending = append(others.pending, change)
	}
	addAll := func(meta *config.MetaTree, ops []config.StructuralOp) {
		for _, entry := range e.allSessionEntries(meta) {
			add(config.PendingChangeFromSessionEntry(entry))
		}
		for i := range ops {
			add(ops[i].PendingChange(e.schema))
		}
	}
	addAll(draftMeta, nil)
	addAll(changeMeta, ops)
	files, err := guard.List(filepath.Dir(e.originalPath))
	if err != nil {
		return nil, fmt.Errorf("list pending changes before dropping an emptied entry: %w", err)
	}
	user, _, _ := strings.Cut(sessionID, "@")
	own := changeUser(e.originalPath, ChangePath(e.originalPath, user))
	for _, path := range e.selectChangeFiles(files) {
		if changeUser(e.originalPath, path) == own {
			continue // changeMeta and ops are that file.
		}
		_, meta, pending, err := e.readChangeFile(guard, path)
		if err != nil {
			return nil, err
		}
		addAll(meta, pending)
	}
	return others, nil
}

// spare answers which of idle, the operations that only served the implied
// creation ops[at], a discard drops: all of them, unless the entry is there
// without the creation. idle holds indexes from at, the creation first.
//
// An entry in the configuration: with a rename left, everything stays. The
// shared draft may not hold that entry, or hold it for another session, and then
// the rename alone cannot be replayed on it. The creation gives it a source
// there, and the commit ignores the creation (withoutCommittedSources). With no
// rename the creation goes: a toggle or deletion that finds nothing in the draft
// changes nothing there.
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
	if walkPath(others.draft, schema, entry) == nil {
		return idle, nil
	}
	saved, err := creationHasOwner(schema, creation.SourcePath(schema), others.pending)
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
		if err := applyStructuralOps(tree, schema, ops[i:i+1], true); err != nil {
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
		if err := applyStructuralOps(working, schema, ops[i:i+1], true); err != nil {
			continue // The conflict checks and the commit judge this operation.
		}
	}
	return kept
}
