// Design: docs/architecture/config/yang-config-design.md — leaf-list member write-through
// Overview: editor_draft.go — write-through draft protocol (scalar leaves, structural op apply)
// Related: editor_commit.go — commit/discard protocol consuming member entries and ops
// Related: editor_walk.go — applySessionEntryToTree (member-aware apply helper)
// Related: editor_change_base.go — what a recorded change was typed against

package cli

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// writeThroughSetMember implements the write-through protocol for adding one
// leaf-list member (JunOS add-member semantics). The member is stored in the
// multi-value map of both the change tree and the in-memory tree, with a
// per-member metadata entry (Member set) so concurrent sessions can add or
// remove independent members without contesting the whole leaf. No Previous
// is recorded: member operations are idempotent and skip stale-conflict
// detection. The line says what it was typed against instead (settingBase).
func (e *Editor) writeThroughSetMember(path []string, key, member string) (err error) {
	if e.sessionSetsWholeLeaf(path, key) {
		return e.rewriteWholeLeaf(path, key, func(tree *config.Tree) error {
			tree.AddMultiValueMember(key, member)
			return nil
		})
	}
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)
	restore := e.keepOwners()
	defer func() { restore(err) }()
	leafPath := append(slices.Clone(path), key)
	shown, made := e.shownEntries(leafPath), e.entryToMake(leafPath)

	// Validate the path against the schema before mutating anything.
	if _, walkErr := e.walkOrCreateIn(e.probeTree(), path); walkErr != nil {
		return fmt.Errorf("write-through set path: %w", walkErr)
	}

	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}

	base, err := e.settingBase(path, key, member, shown, changeMeta, changeOps)
	if err != nil {
		return err
	}
	changeOps, err = e.recordBeforeCreation(guard, changeMeta, changeOps, made)
	if err != nil {
		return err
	}

	// The member goes in as an insert at the end, as the view shows it, in
	// two cases. A member this session deleted and the committed tree holds:
	// an add-member entry would replace the delete entry, and the commit would
	// find the committed member, deactivated or in its old place, and leave it
	// there. And any member once the session holds an insert on the list:
	// every replay applies ops before entries, so an entry would land ahead
	// of the inserts the operator typed before it (addedMembersAsInserts).
	asInsert, err := e.addsMemberAsInsert(guard, changeOps, path, key, member)
	if err != nil {
		return err
	}
	if asInsert {
		target := walkPath(e.tree, e.schema, path)
		if target == nil {
			return errPathNotFound
		}
		if present, _ := target.MultiValueMemberState(key, member); present {
			return nil // Already a member: add-member changes nothing.
		}
		if err := e.forgetMemberDelete(guard, changeTree, changeMeta, changeOps, path, key, member); err != nil {
			return err
		}
		changeOps = append(changeOps, config.StructuralOp{
			Type:       config.StructuralOpInsertMember,
			User:       e.session.User,
			Source:     e.session.Origin,
			Time:       e.session.StartTime,
			ParentPath: path,
			ListName:   key,
			NewKey:     member,
			Position:   config.InsertLast,
			Base:       base,
		})
		if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
			return err
		}
		if err := target.InsertMultiValue(key, member, config.InsertLast, ""); err != nil {
			return err
		}
		e.dirty.Store(true)
		e.draftSaved = false
		return nil
	}

	changeTarget, err := e.walkOrCreateChange(changeTree, path)
	if err != nil {
		return fmt.Errorf("write-through set change path: %w", err)
	}
	changeTarget.AddMultiValueMember(key, member)

	entry := config.MetaEntry{
		User:   e.session.User,
		Source: e.session.Origin,
		Time:   e.session.StartTime,
		Value:  member,
		Member: member,
		Base:   base,
	}
	changeMetaTarget := walkOrCreateMeta(changeMeta, e.schema, path)
	changeMetaTarget.SetEntry(key, entry)

	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	// Update in-memory tree directly (base + own changes).
	target, _ := e.walkOrCreateIn(e.tree, path)
	target.AddMultiValueMember(key, member)
	metaTarget := walkOrCreateMeta(e.meta, e.schema, path)
	metaTarget.SetEntry(key, entry)

	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// keepOwners answers a function that puts the owners of the view back as they are
// now when its edit was refused, because an edit can change them before it writes.
// A load puts them back itself, and a copy for each of its steps would cost too much.
func (e *Editor) keepOwners() func(refused error) {
	if e.loadStage != nil {
		return func(error) {}
	}
	before := e.meta.Clone()
	return func(refused error) {
		if refused != nil {
			e.meta = before
		}
	}
}

// addsMemberAsInsert reports whether `set` of member on the plain leaf-list
// key under path is recorded as an insert at the end rather than an
// add-member entry; writeThroughSetMember says why.
func (e *Editor) addsMemberAsInsert(guard storage.WriteGuard, changeOps []config.StructuralOp, path []string, key, member string) (bool, error) {
	parentPath := path
	for i := range changeOps {
		if changeOps[i].Type == config.StructuralOpInsertMember && isSessionMemberOp(changeOps[i], e.session.ID, parentPath, key) {
			return true, nil
		}
	}
	if !e.sessionDeletesMember(e.meta, path, key, member) {
		return false, nil
	}
	return e.committedHoldsMember(guard, changeOps, path, key, member)
}

// sessionDeletesMember reports whether meta holds this session's member delete
// of member on the leaf-list key under path. The owners of the view (Editor.meta)
// hold a saved delete too, and the change file does not.
func (e *Editor) sessionDeletesMember(meta *config.MetaTree, path []string, key, member string) bool {
	parent := walkMetaReadOnly(meta, e.schema, path)
	if parent == nil {
		return false
	}
	for _, entry := range parent.GetAllEntries(key) {
		if entry.SessionKey() == e.session.ID && entry.Member == member && entry.Value == "" {
			return true
		}
	}
	return false
}

// committedHoldsMember reports whether the committed configuration brings member, in
// any state, to the leaf-list key under path: after the renames, copies and deletions
// of this session (changeOps), which every replay runs first.
func (e *Editor) committedHoldsMember(guard storage.WriteGuard, changeOps []config.StructuralOp, path []string, key, member string) (bool, error) {
	committedTree, err := e.readCommittedTree(guard)
	if err != nil {
		return false, err
	}
	moved := committedTree.Clone()
	if !entryRemains(e.schema, moved, changeOps, e.session.ID, path) {
		return false, nil
	}
	present, _ := walkPath(moved, e.schema, path).MultiValueMemberState(key, member)
	return present, nil
}

// writeThroughDeleteMember implements the write-through protocol for removing
// one leaf-list member. Records a delete intent (Member set, Value empty) in
// the per-user change file and removes the member from both trees.
func (e *Editor) writeThroughDeleteMember(path []string, key, member string) error {
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)

	// Verify the member exists in the in-memory tree before mutating.
	target := walkPath(e.tree, e.schema, path)
	if target == nil {
		return errPathNotFound
	}
	if !target.HasMultiValueMember(key, member) {
		return fmt.Errorf("%q not found in %s", member, key)
	}

	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}

	base, err := e.settingBase(path, key, member, e.shownEntries(append(slices.Clone(path), key)), changeMeta, changeOps)
	if err != nil {
		return err
	}

	// The member leaves the list, so this session's insert, deactivate and
	// activate ops naming it have nothing left to act on. Kept, a deactivate
	// held for a member the session added would run after the delete entry
	// and fail the commit with "not found". A repeated member of an ordered
	// list keeps its ops while another copy stays.
	if memberOccurrences(target, key, member) == 1 {
		changeOps = dropSessionMemberOps(changeOps, e.session.ID, path, key, func(op config.StructuralOp) bool {
			return op.NewKey == member
		})
	}

	// Drop the member from the change tree in case this session added it
	// earlier, and ensure the parent path exists so the serializer can
	// navigate to the delete-intent metadata.
	if _, walkErr := e.walkOrCreateChange(changeTree, path); walkErr != nil {
		return fmt.Errorf("write-through delete change path: %w", walkErr)
	}
	if changeTarget := walkPath(changeTree, e.schema, path); changeTarget != nil {
		changeTarget.RemoveMultiValueMember(key, member)
	}

	entry := config.MetaEntry{
		User:   e.session.User,
		Source: e.session.Origin,
		Time:   e.session.StartTime,
		Member: member,
		Base:   base,
	}
	changeMetaTarget := walkOrCreateMeta(changeMeta, e.schema, path)
	changeMetaTarget.SetEntry(key, entry)

	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	// Update in-memory tree.
	e.keepMemberList(target, path, key, member)
	target.RemoveMultiValueMember(key, member)
	metaTarget := walkOrCreateMeta(e.meta, e.schema, path)
	metaTarget.SetEntry(key, entry)

	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// writeThroughMemberOp records an ordered leaf-list member operation
// (insert at position, deactivate, activate) as a structural op in the
// per-user change file and applies it to the in-memory tree. Structural ops
// preserve the exact position/toggle through SaveDraft and both commit
// paths, where plain add-member metadata entries would degrade to append.
func (e *Editor) writeThroughMemberOp(path []string, opType config.StructuralOpType, leafListName, member, position, ref string) (err error) {
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)
	restore := e.keepOwners()
	defer func() { restore(err) }()
	shown := e.shownEntries(append(slices.Clone(path), leafListName))

	// Stage validation and the operation together. Insertion may create its
	// schema-validated parent; a refused reference or failed write MUST leave
	// the published tree unchanged.
	staged := e.tree.Clone()
	target := walkPath(staged, e.schema, path)
	createdParent := target == nil && opType == config.StructuralOpInsertMember
	if createdParent {
		target, err = e.walkOrCreateIn(staged, path)
		if err != nil {
			return err
		}
	}
	if target == nil {
		return errPathNotFound
	}
	switch opType {
	case config.StructuralOpInsertMember:
		if err := target.InsertMultiValue(leafListName, member, position, ref); err != nil {
			return err
		}
	case config.StructuralOpDeactivateMember:
		if err := target.DeactivateMultiValue(leafListName, member); err != nil {
			return err
		}
	case config.StructuralOpActivateMember:
		if err := target.ActivateMultiValue(leafListName, member); err != nil {
			return err
		}
	case "", config.StructuralOpRename, config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList,
		config.StructuralOpCreateEntry, config.StructuralOpCopyEntry, config.StructuralOpInsertEntry, config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
		config.StructuralOpDeactivatePath, config.StructuralOpActivatePath:
		return fmt.Errorf("unsupported member op %q", opType)
	default:
		panic("BUG: invalid structural member operation")
	}

	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}
	// The base of the insert is judged before its parent is recorded. A toggle
	// takes none.
	var base config.ChangeBase
	if opType == config.StructuralOpInsertMember {
		base, err = e.changeBase(append(slices.Clone(path), leafListName), shown, changeMeta, changeOps)
		if err != nil {
			return err
		}
	}
	if createdParent {
		parentBase, err := e.changeBase(path, shown, changeMeta, changeOps)
		if err != nil {
			return err
		}
		changeOps, err = e.recordBeforeCreation(guard, changeMeta, changeOps, e.entryToMake(append(slices.Clone(path), leafListName)))
		if err != nil {
			return err
		}
		if _, err := e.walkOrCreateChange(changeTree, path); err != nil {
			return err
		}
		// Replay needs the same parent before it can apply the member operation.
		// The operator asked for the member alone, so the creation is Implied:
		// it goes when the member does (dropIdleSources).
		changeOps = append(changeOps, config.StructuralOp{
			Type: config.StructuralOpCreateEntry,
			User: e.session.User, Source: e.session.Origin, Time: e.session.StartTime,
			ParentPath: path[:len(path)-1], ListName: path[len(path)-1],
			Implied: true,
			Base:    parentBase,
		})
	}
	if opType == config.StructuralOpInsertMember {
		changed := e.sessionSettingsUnder(changeMeta, path)
		if e.isValueOrArrayLeaf(path, leafListName) {
			changeOps = e.addedMembersAsInserts(changeTree, changeMeta, changeOps, path, leafListName)
		}
		// This can add a setting, which stays one, so it goes after the call above.
		if err := e.forgetMemberDelete(guard, changeTree, changeMeta, changeOps, path, leafListName, member); err != nil {
			return err
		}
		// The view can have the container for settings alone, which can all go.
		if changed && !createdParent {
			changeOps, err = e.recordImplicitContainer(guard, changeMeta, changeOps, path)
			if err != nil {
				return err
			}
		}
	}
	changeOps = append(changeOps, config.StructuralOp{
		Type:       opType,
		User:       e.session.User,
		Source:     e.session.Origin,
		Time:       e.session.StartTime,
		ParentPath: path,
		ListName:   leafListName,
		NewKey:     member,
		OldKey:     ref,
		Position:   position,
		Base:       base,
	})

	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	e.tree = staged
	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// forgetMemberDelete ends the delete of member by this session, when an insert of
// it is about to be recorded and the committed list does not hold it. Every replay
// runs that insert before the settings, so the delete would take the member away
// again. `set` replaces such a delete by itself. The delete of a committed member
// stays: the insert waits for it (memberOpWaitsForEntries).
//
// A delete that is not saved is dropped. A saved one is in the draft, which no edit
// writes, so a setting of the member is recorded beside the insert: the next save
// puts it in the place of the delete, and a replay finds the member there already.
func (e *Editor) forgetMemberDelete(guard storage.WriteGuard, changeTree *config.Tree, changeMeta *config.MetaTree, changeOps []config.StructuralOp, path []string, key, member string) error {
	if !e.sessionDeletesMember(e.meta, path, key, member) {
		return nil
	}
	holds, err := e.committedHoldsMember(guard, changeOps, path, key, member)
	if err != nil {
		return err
	}
	if holds {
		return nil
	}
	deleted := func(entry config.MetaEntry) bool { return entry.Member == member && entry.Value == "" }
	for _, meta := range []*config.MetaTree{changeMeta, e.meta} {
		walkOrCreateMeta(meta, e.schema, path).RemoveSessionMemberEntries(key, e.session.ID, deleted)
	}
	saved, _ := e.readSavedDraftForEdit(guard) // Without it, the next save is refused.
	// A rename that is not saved has not moved the saved settings yet. The next save
	// does, so the delete is looked for where that save finds it.
	if err := e.saveOperations(saved, changeOps, e.session.ID); err != nil {
		return err
	}
	if !e.sessionDeletesMember(saved.meta, path, key, member) {
		return nil
	}
	changeTarget, err := e.walkOrCreateChange(changeTree, path)
	if err != nil {
		return err
	}
	changeTarget.AddMultiValueMember(key, member)
	// The insert says what the member was typed against.
	setting := config.MetaEntry{
		User: e.session.User, Source: e.session.Origin, Time: e.session.StartTime,
		Value: member, Member: member,
	}
	for _, meta := range []*config.MetaTree{changeMeta, e.meta} {
		walkOrCreateMeta(meta, e.schema, path).SetEntry(key, setting)
	}
	return nil
}

// addedMembersAsInserts records each member that this session added to the plain
// leaf-list key under path as an insert at the end, in the order they were added,
// ahead of an insert about to be recorded. Every replay applies ops before entries,
// so an insert recorded after a `set` would otherwise land ahead of the member that
// `set` appended in the view. As ops they keep the order the operator typed, and
// what each was typed against.
//
// An entry that is not saved leaves the change metadata and the in-memory metadata
// both, and its member leaves the change tree, where it would read back as an
// add-member line. A saved one stays in the draft: it finds the member there, and
// adds nothing. An entry whose member has an insert already is passed over.
func (e *Editor) addedMembersAsInserts(changeTree *config.Tree, changeMeta *config.MetaTree, changeOps []config.StructuralOp, path []string, key string) []config.StructuralOp {
	inserted := map[string]bool{}
	at := len(changeOps) // A toggle of an added member has to find it, so the inserts go in front.
	for i := range slices.Backward(changeOps) {
		if !isSessionMemberOp(changeOps[i], e.session.ID, path, key) {
			continue
		}
		at = i
		if changeOps[i].Type == config.StructuralOpInsertMember {
			inserted[changeOps[i].NewKey] = true
		}
	}
	if len(inserted) != 0 {
		at = len(changeOps)
	}
	adds := func(entry config.MetaEntry) bool { return entry.Value != "" && !inserted[entry.Member] }
	var added []config.MetaEntry
	for _, entry := range walkOrCreateMeta(e.meta, e.schema, path).GetAllEntries(key) {
		if entry.SessionKey() == e.session.ID && entry.Member != "" && adds(entry) {
			added = append(added, entry)
		}
	}
	unsaved := map[string]bool{}
	for _, entry := range walkOrCreateMeta(changeMeta, e.schema, path).RemoveSessionMemberEntries(key, e.session.ID, adds) {
		unsaved[entry.Member] = true
	}
	walkOrCreateMeta(e.meta, e.schema, path).RemoveSessionMemberEntries(key, e.session.ID, func(entry config.MetaEntry) bool {
		return adds(entry) && unsaved[entry.Member]
	})
	changeTarget := walkPath(changeTree, e.schema, path)
	parentPath := path
	inserts := make([]config.StructuralOp, 0, len(added))
	for _, entry := range added {
		if changeTarget != nil && unsaved[entry.Member] {
			changeTarget.RemoveMultiValueMember(key, entry.Member)
		}
		inserts = append(inserts, config.StructuralOp{
			Type:       config.StructuralOpInsertMember,
			User:       e.session.User,
			Source:     e.session.Origin,
			Time:       e.session.StartTime,
			ParentPath: parentPath,
			ListName:   key,
			NewKey:     entry.Member,
			Position:   config.InsertLast,
			Base:       entry.Base,
		})
	}
	return slices.Insert(changeOps, at, inserts...)
}

// replaceSessionMembers prepares a whole-leaf set of the bracket leaf-list key
// under path. It answers the value to record, the ops to keep, and which of
// this session's member entries on the leaf the set replaces; it has already
// removed those from changeMeta, and the caller removes them from the
// in-memory metadata with the same answer.
//
// The list the set writes replaces what the session's member entries added,
// and a delete of a member the list names: replayed after the list line, that
// delete would drop the member again. A delete of a member the list does not
// name stays, as the committed tree may hold that member deactivated, which a
// whole-leaf set keeps. The session's member ops on the leaf go too, except a
// deactivate whose member the view still holds, and an activate whose member
// the view still holds or the committed tree holds: a positional insert means
// nothing once the whole list is written, and any other op would fail the
// commit or bring its member back.
//
// The view keeps a deactivated member the new list does not name
// (Tree.SetLeafListMembers), so the answered value names it as well: the
// commit applies the value to the committed tree, and a member the session
// added and deactivated must be there for its kept deactivate. A member this
// session deleted and now lists again, which the committed tree holds
// deactivated, shows active in the view, so it gets an activate op.
func (e *Editor) replaceSessionMembers(changeMeta *config.MetaTree, changeOps []config.StructuralOp, committedTree *config.Tree, path []string, key, value string) (string, []config.StructuralOp, func(config.MetaEntry) bool, error) {
	items := config.SplitLeafListMembers(value)
	listed := len(items)
	if view := walkPath(e.tree, e.schema, path); view != nil {
		for _, state := range view.GetMultiValuesState(key) {
			if state.Inactive && !slices.Contains(items, state.Value) {
				items = append(items, state.Value)
			}
		}
	}
	if len(items) != listed {
		value = config.JoinLeafListMembers(items)
	}

	// The committed list is read where the session's renames started from,
	// since the committed tree does not hold the renamed entry yet.
	var committed *config.Tree
	if committedTree != nil {
		original, err := committedPathOf(e.schema, changeOps, path)
		if err != nil {
			return "", nil, nil, err
		}
		committed = walkPath(committedTree, e.schema, original)
	}
	committedHolds := func(member string) bool {
		if committed == nil {
			return false
		}
		present, _ := committed.MultiValueMemberState(key, member)
		return present
	}
	changeOps = dropSessionMemberOps(changeOps, e.session.ID, path, key, func(op config.StructuralOp) bool {
		if op.Type == config.StructuralOpInsertMember {
			return true
		}
		if slices.Contains(items, op.NewKey) {
			return false
		}
		return op.Type != config.StructuralOpActivateMember || !committedHolds(op.NewKey)
	})

	dropEntry := func(entry config.MetaEntry) bool {
		return e.listReplaces(path, key, items, committed, &entry)
	}
	removed := walkOrCreateMeta(changeMeta, e.schema, path).RemoveSessionMemberEntries(key, e.session.ID, dropEntry)
	for _, entry := range removed {
		if entry.Value != "" {
			continue // An added member: the list now says whether it stays.
		}
		if committed == nil {
			continue
		}
		if present, inactive := committed.MultiValueMemberState(key, entry.Member); present && inactive {
			changeOps = append(changeOps, config.StructuralOp{
				Type:       config.StructuralOpActivateMember,
				User:       e.session.User,
				Source:     e.session.Origin,
				Time:       e.session.StartTime,
				ParentPath: path,
				ListName:   key,
				NewKey:     entry.Member,
			})
		}
	}
	return value, changeOps, dropEntry, nil
}

// listReplaces reports whether a new whole list for the leaf-list key at path
// leaves nothing of before, a member entry that the same session recorded
// earlier. items are the members of the new list. base is the configuration's
// node around the leaf-list, or nil when there is none. The delete of a member
// that base holds deactivated stays when the list does not name it, because the
// new list would keep that member.
func (e *Editor) listReplaces(path []string, key string, items []string, base *config.Tree, before *config.MetaEntry) bool {
	if before.Value != "" {
		return true
	}
	if slices.Contains(items, before.Member) {
		return true
	}
	if !e.isValueOrArrayLeaf(path, key) {
		return false
	}
	if base == nil {
		return true
	}
	_, inactive := base.MultiValueMemberState(key, before.Member)
	return !inactive
}

// sessionSetsWholeLeaf includes a whole-leaf delete. The next addition
// replaces the committed members with the contents of the edited view.
func (e *Editor) sessionSetsWholeLeaf(path []string, key string) bool {
	if e.bracketLeafList(path, key) == nil && !e.isValueOrArrayLeaf(path, key) {
		return false
	}
	meta := walkMetaReadOnly(e.meta, e.schema, path)
	if meta == nil {
		return false
	}
	for _, entry := range meta.GetAllEntries(key) {
		if entry.SessionKey() == e.session.ID && entry.Member == "" {
			return true
		}
	}
	return false
}

// rewriteWholeLeaf records a member edit after a whole set or delete as a
// fresh whole assignment. A list whose source rejects empty stays present
// even when the last member goes. Replay applies member edits before
// whole assignments, so recording both would undo the member edit.
func (e *Editor) rewriteWholeLeaf(path []string, key string, edit func(*config.Tree) error) error {
	target := walkPath(e.tree, e.schema, path)
	if target == nil {
		return errPathNotFound
	}
	probe := target.Clone()
	if e.rejectsEmptyList(path, key) {
		probe.KeepEmptyList(key)
	}
	if err := edit(probe); err != nil {
		return err
	}
	states := probe.GetMultiValuesState(key)
	if states == nil {
		return e.writeThroughDelete(path, key)
	}
	return e.setWholeLeafList(path, key, memberValues(states))
}

// dropSessionMemberOps answers ops without the member ops (insert, deactivate,
// activate) of session sessionID on the leaf-list key under path that drop
// selects. Every other op stays, in order.
func dropSessionMemberOps(ops []config.StructuralOp, sessionID string, path []string, key string, drop func(config.StructuralOp) bool) []config.StructuralOp {
	parentPath := path
	kept := make([]config.StructuralOp, 0, len(ops))
	for i := range ops {
		if isSessionMemberOp(ops[i], sessionID, parentPath, key) && drop(ops[i]) {
			continue
		}
		kept = append(kept, ops[i])
	}
	return kept
}

// rebaseSessionMemberOps moves this session's leaf-list member ops under the
// renamed entry oldPath to newPath, the way the rename rebases the
// session's entries. Every later edit then names the list by its new path:
// a member delete after the rename finds and drops the ops naming that
// member, which it could not while they kept the old path. On replay a
// rebased op meets no list before the rename, so it waits for the entries
// (memberOpWaitsForEntries), which run after the rename. An op from before the
// session deleted oldPath stays there: that entry is not the one renamed.
//
// An op keeps its place in ops, unless the session deleted newPath after it.
// Such an op goes right behind that deletion: ahead of it, the op would read as
// one on the deleted entry, to replay and to the next rename or copy
// (entryStart). ops is rewritten in place and keeps its length.
func rebaseSessionMemberOps(schema *config.Schema, ops []config.StructuralOp, rename config.StructuralOp) error {
	source, err := structuralEntryTokens(schema, rename, rename.OldKey)
	if err != nil {
		return err
	}
	destination, err := structuralEntryTokens(schema, rename, rename.NewKey)
	if err != nil {
		return err
	}
	start, err := entryStart(schema, ops, source, rename.SessionKey())
	if err != nil {
		return err
	}
	free, err := entryStart(schema, ops, destination, rename.SessionKey())
	if err != nil {
		return err
	}
	// Every address is computed before ops changes, so an error changes nothing.
	rebased := make(map[int]config.EditTokens)
	for i := start; i < len(ops); i++ {
		if !isMemberOp(ops[i]) || ops[i].SessionKey() != rename.SessionKey() {
			continue
		}
		parent, err := config.RebaseEditTokens(schema, ops[i].ParentPath, source, destination)
		if err != nil {
			return err
		}
		if !slices.Equal(parent, ops[i].ParentPath) {
			rebased[i] = parent
		}
	}
	for i, parent := range rebased {
		ops[i].ParentPath = parent
	}
	if start >= free {
		return nil // No deletion of the destination stands behind these ops.
	}
	var late []config.StructuralOp
	kept := start
	for i := start; i < free; i++ {
		if _, moved := rebased[i]; moved {
			late = append(late, ops[i])
			continue
		}
		ops[kept] = ops[i]
		kept++
	}
	copy(ops[kept:free], late)
	return nil
}

// copySessionMemberOps records the copy-time member program independently of
// its source. Subsequent source rebases and deletes must not change this copy.
// An operation from before the source was deleted belongs to an earlier entry.
// A copied insert takes base, never the base of the one it copies.
func copySessionMemberOps(schema *config.Schema, ops []config.StructuralOp, copyOp config.StructuralOp, base config.ChangeBase) ([]config.StructuralOp, error) {
	source, err := structuralEntryTokens(schema, copyOp, copyOp.OldKey)
	if err != nil {
		return nil, err
	}
	destination, err := structuralEntryTokens(schema, copyOp, copyOp.NewKey)
	if err != nil {
		return nil, err
	}
	start, err := entryStart(schema, ops, source, copyOp.SessionKey())
	if err != nil {
		return nil, err
	}
	var copied []config.StructuralOp
	for i := start; i < len(ops); i++ {
		op := ops[i] // A working copy: the body rewrites its parent path before appending it.
		if !isMemberOp(op) || op.SessionKey() != copyOp.SessionKey() {
			continue
		}
		parent, err := config.RebaseEditTokens(schema, op.ParentPath, source, destination)
		if err != nil {
			return nil, err
		}
		if slices.Equal(parent, op.ParentPath) {
			continue
		}
		op.ParentPath = parent
		op.Base = config.ChangeBase{}
		if op.Type == config.StructuralOpInsertMember {
			op.Base = base
		}
		copied = append(copied, op)
	}
	return copied, nil
}

// isSessionMemberOp reports whether op is a member op of session sessionID on
// the leaf-list key under parentPath.
func isSessionMemberOp(op config.StructuralOp, sessionID string, parentPath []string, key string) bool {
	if !isMemberOp(op) {
		return false
	}
	if op.SessionKey() != sessionID {
		return false
	}
	if !slices.Equal(op.ParentPath, parentPath) {
		return false
	}
	return op.ListName == key
}

// memberOccurrences answers how many times the leaf-list key of target holds
// member, deactivated copies included. Only an ordered list repeats one.
func memberOccurrences(target *config.Tree, key, member string) int {
	n := 0
	for _, state := range target.GetMultiValuesState(key) {
		if state.Value == member {
			n++
		}
	}
	return n
}
