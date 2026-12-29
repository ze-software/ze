// Design: docs/architecture/config/yang-config-design.md -- API session in-memory delta mutation recording
// Overview: editor_delta.go -- delta commit, staging, and stale-conflict detection
// Related: editor_draft.go -- write-through session mutation recording
// Related: editor_leaflist.go -- leaf-list member write-through semantics
package cli

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
)

func (e *Editor) deltaCreate(path []string) error {
	if walkPath(e.tree, e.schema, path) != nil {
		return nil
	}
	canonical, err := config.CanonicalEditPath(e.schema, path)
	if err != nil {
		return fmt.Errorf("delta create address: %w", err)
	}
	if _, err := e.walkOrCreateIn(e.probeTree(), canonical); err != nil {
		if _, refused := valueRefusal(err); refused {
			return err
		}
		return fmt.Errorf("delta create path: %w", err)
	}
	if _, err := e.walkOrCreate(canonical); err != nil {
		return err
	}
	e.deltaOps = append(e.deltaOps, config.StructuralOp{
		Type:       config.StructuralOpCreateEntry,
		User:       deltaSessionUser,
		Source:     deltaSessionSource,
		ParentPath: canonical[:len(canonical)-1],
		ListName:   canonical[len(canonical)-1],
	})
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaSet(path []string, key, value, stored string) error {
	if _, err := e.walkOrCreateIn(e.probeTree(), path); err != nil {
		return err
	}
	if e.bracketLeafList(path, key) != nil || e.isValueOrArrayLeaf(path, key) {
		var err error
		value, e.deltaOps, err = e.replaceDeltaMembers(path, key, value)
		if err != nil {
			return err
		}
	}

	metaPath := append(slices.Clip(path), key)
	original, err := committedPathOf(e.schema, e.deltaOps, metaPath)
	if err != nil {
		return err
	}
	previous := getValueAtPath(e.deltaBaseTree, e.schema, original)

	target, err := e.walkOrCreate(path)
	if err != nil {
		return err
	}
	e.storeLeaf(target, path, key, value)
	keepStoredSecret(target, key, stored)

	metaTarget := walkOrCreateMeta(e.deltaMeta, e.schema, path)
	pathKey := config.FormatEditPath(metaPath)
	// Reverting a leaf back to its opening value in deltaBaseTree (when no
	// earlier op in this session deleted an ancestor) leaves no net delta.
	if previous != "" && value == previous && !e.opsDeletedPath(e.deltaOps, original) {
		metaTarget.RemoveSessionEntry(key, deltaSessionID)
		delete(e.deltaSecrets, pathKey)
	} else {
		entry := config.MetaEntry{
			User:     deltaSessionUser,
			Source:   deltaSessionSource,
			Previous: previous,
			Value:    value,
		}
		metaTarget.SetEntry(key, entry)
		if stored == "" {
			delete(e.deltaSecrets, pathKey)
		} else {
			if e.deltaSecrets == nil {
				e.deltaSecrets = make(map[string]string)
			}
			e.deltaSecrets[pathKey] = stored
		}
	}

	e.dirty.Store(true)
	return nil
}

func (e *Editor) replaceDeltaMembers(path []string, key, value string) (string, []config.StructuralOp, error) {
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

	var baseNode *config.Tree
	if e.deltaBaseTree != nil {
		original, err := committedPathOf(e.schema, e.deltaOps, path)
		if err != nil {
			return "", nil, err
		}
		baseNode = walkPath(e.deltaBaseTree, e.schema, original)
	}
	baseHolds := func(member string) bool {
		if baseNode == nil {
			return false
		}
		present, _ := baseNode.MultiValueMemberState(key, member)
		return present
	}
	ops := dropSessionMemberOps(e.deltaOps, deltaSessionID, path, key, func(op config.StructuralOp) bool {
		if op.Type == config.StructuralOpInsertMember {
			return true
		}
		if slices.Contains(items, op.NewKey) {
			return false
		}
		return op.Type != config.StructuralOpActivateMember || !baseHolds(op.NewKey)
	})

	dropEntry := func(entry config.MetaEntry) bool {
		if e.isValueOrArrayLeaf(path, key) {
			return true
		}
		return entry.Value != "" || slices.Contains(items, entry.Member)
	}
	removed := walkOrCreateMeta(e.deltaMeta, e.schema, path).RemoveSessionMemberEntries(key, deltaSessionID, dropEntry)
	for _, entry := range removed {
		if entry.Value != "" {
			continue
		}
		if baseNode == nil {
			continue
		}
		if present, inactive := baseNode.MultiValueMemberState(key, entry.Member); present && inactive {
			ops = append(ops, config.StructuralOp{
				Type:       config.StructuralOpActivateMember,
				User:       deltaSessionUser,
				Source:     deltaSessionSource,
				ParentPath: slices.Clone(path),
				ListName:   key,
				NewKey:     entry.Member,
			})
		}
	}
	return value, ops, nil
}

func (e *Editor) deltaSetsWholeLeaf(path []string, key string) bool {
	if e.bracketLeafList(path, key) == nil && !e.isValueOrArrayLeaf(path, key) {
		return false
	}
	meta := walkMetaReadOnly(e.deltaMeta, e.schema, path)
	if meta == nil {
		return false
	}
	for _, entry := range meta.GetAllEntries(key) {
		if entry.SessionKey() == deltaSessionID && entry.Member == "" {
			return true
		}
	}
	return false
}

func (e *Editor) deltaRewriteWholeLeaf(path []string, key string, edit func(*config.Tree) error) error {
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
		return e.deltaDelete(path, key)
	}
	return e.setWholeLeafList(path, key, memberValues(states))
}

func (e *Editor) deltaSetMember(path []string, key, member string) error {
	if e.deltaSetsWholeLeaf(path, key) {
		return e.deltaRewriteWholeLeaf(path, key, func(tree *config.Tree) error {
			tree.AddMultiValueMember(key, member)
			return nil
		})
	}
	if _, err := e.walkOrCreateIn(e.probeTree(), path); err != nil {
		return err
	}

	asInsert, err := e.deltaAddsMemberAsInsert(path, key, member)
	if err != nil {
		return err
	}
	if asInsert {
		target := walkPath(e.tree, e.schema, path)
		if target == nil {
			return errPathNotFound
		}
		if present, _ := target.MultiValueMemberState(key, member); present {
			return nil
		}
		if err := target.InsertMultiValue(key, member, config.InsertLast, ""); err != nil {
			return err
		}
		e.deltaOps = append(e.deltaOps, config.StructuralOp{
			Type:       config.StructuralOpInsertMember,
			User:       deltaSessionUser,
			Source:     deltaSessionSource,
			ParentPath: slices.Clone(path),
			ListName:   key,
			NewKey:     member,
			Position:   config.InsertLast,
		})
		e.dirty.Store(true)
		return nil
	}

	target, err := e.walkOrCreate(path)
	if err != nil {
		return err
	}
	target.AddMultiValueMember(key, member)

	entry := config.MetaEntry{
		User:   deltaSessionUser,
		Source: deltaSessionSource,
		Value:  member,
		Member: member,
	}
	walkOrCreateMeta(e.deltaMeta, e.schema, path).SetEntry(key, entry)
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaAddsMemberAsInsert(path []string, key, member string) (bool, error) {
	for i := range e.deltaOps {
		if e.deltaOps[i].Type == config.StructuralOpInsertMember && isSessionMemberOp(e.deltaOps[i], deltaSessionID, path, key) {
			return true, nil
		}
	}
	meta := walkMetaReadOnly(e.deltaMeta, e.schema, path)
	if meta == nil {
		return false, nil
	}
	deleted := false
	for _, entry := range meta.GetAllEntries(key) {
		if entry.SessionKey() == deltaSessionID && entry.Member == member && entry.Value == "" {
			deleted = true
			break
		}
	}
	if !deleted {
		return false, nil
	}
	return e.deltaBaseHoldsMember(path, key, member)
}

func (e *Editor) deltaBaseHoldsMember(path []string, key, member string) (bool, error) {
	if e.deltaBaseTree == nil {
		return false, nil
	}
	original, err := committedPathOf(e.schema, e.deltaOps, path)
	if err != nil {
		return false, err
	}
	target := walkPath(e.deltaBaseTree, e.schema, original)
	if target == nil {
		return false, nil
	}
	present, _ := target.MultiValueMemberState(key, member)
	return present, nil
}

func (e *Editor) deltaDeleteMember(path []string, leafListName, value string) error {
	target := walkPath(e.tree, e.schema, path)
	if target == nil {
		return errPathNotFound
	}
	present, inactive := target.MultiValueMemberState(leafListName, value)
	if !present {
		return fmt.Errorf("%q not found in %s", value, leafListName)
	}
	if !inactive && (e.deltaSetsWholeLeaf(path, leafListName) || (e.rejectsEmptyList(path, leafListName) && len(target.GetMultiValuesState(leafListName)) == 1)) {
		return e.deltaRewriteWholeLeaf(path, leafListName, func(t *config.Tree) error {
			t.RemoveMultiValueMember(leafListName, value)
			return nil
		})
	}

	if memberOccurrences(target, leafListName, value) == 1 {
		e.deltaOps = dropSessionMemberOps(e.deltaOps, deltaSessionID, path, leafListName, func(op config.StructuralOp) bool {
			return op.NewKey == value
		})
	}

	inBase, err := e.deltaBaseHoldsMember(path, leafListName, value)
	if err != nil {
		return err
	}
	metaTarget := walkOrCreateMeta(e.deltaMeta, e.schema, path)
	if inBase {
		metaTarget.SetEntry(leafListName, config.MetaEntry{
			User:   deltaSessionUser,
			Source: deltaSessionSource,
			Member: value,
		})
	} else {
		metaTarget.RemoveSessionMemberEntries(leafListName, deltaSessionID, func(entry config.MetaEntry) bool {
			return entry.Member == value
		})
	}

	e.keepMemberList(target, path, leafListName, value)
	target.RemoveMultiValueMember(leafListName, value)
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaInsertMember(path []string, leafListName, value, position, ref string) error {
	if e.deltaSetsWholeLeaf(path, leafListName) {
		return e.deltaRewriteWholeLeaf(path, leafListName, func(t *config.Tree) error {
			return t.InsertMultiValue(leafListName, value, position, ref)
		})
	}
	return e.deltaMemberOp(path, config.StructuralOpInsertMember, leafListName, value, position, ref)
}

func (e *Editor) deltaMemberOp(path []string, opType config.StructuralOpType, leafListName, member, position, ref string) error {
	staged := e.tree.Clone()
	target := walkPath(staged, e.schema, path)
	createdParent := target == nil && opType == config.StructuralOpInsertMember
	if createdParent {
		var err error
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

	if createdParent {
		e.deltaOps = append(e.deltaOps, config.StructuralOp{
			Type:       config.StructuralOpCreateEntry,
			User:       deltaSessionUser,
			Source:     deltaSessionSource,
			ParentPath: slices.Clone(path[:len(path)-1]),
			ListName:   path[len(path)-1],
		})
	}
	if opType == config.StructuralOpInsertMember && e.isValueOrArrayLeaf(path, leafListName) {
		added := func(entry config.MetaEntry) bool { return entry.Value != "" }
		removed := walkOrCreateMeta(e.deltaMeta, e.schema, path).RemoveSessionMemberEntries(leafListName, deltaSessionID, added)
		for _, entry := range removed {
			e.deltaOps = append(e.deltaOps, config.StructuralOp{
				Type:       config.StructuralOpInsertMember,
				User:       deltaSessionUser,
				Source:     deltaSessionSource,
				ParentPath: slices.Clone(path),
				ListName:   leafListName,
				NewKey:     entry.Member,
				Position:   config.InsertLast,
			})
		}
	}
	e.deltaOps = append(e.deltaOps, config.StructuralOp{
		Type:       opType,
		User:       deltaSessionUser,
		Source:     deltaSessionSource,
		ParentPath: slices.Clone(path),
		ListName:   leafListName,
		NewKey:     member,
		OldKey:     ref,
		Position:   position,
	})
	e.tree = staged
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaDelete(path []string, key string) error {
	target := walkPath(e.tree, e.schema, path)
	if target == nil {
		return errPathNotFound
	}
	metaPath := append(slices.Clip(path), key)
	original, err := committedPathOf(e.schema, e.deltaOps, metaPath)
	if err != nil {
		return err
	}
	previous := getValueAtPath(e.deltaBaseTree, e.schema, original)

	e.deltaOps = dropSessionMemberOps(e.deltaOps, deltaSessionID, path, key, func(config.StructuralOp) bool { return true })
	metaTarget := walkOrCreateMeta(e.deltaMeta, e.schema, path)
	metaTarget.RemoveSessionEntry(key, deltaSessionID)
	delete(e.deltaSecrets, config.FormatEditPath(metaPath))

	// Only record a leaf deletion when the leaf existed at session start.
	// Setting and then deleting a brand-new leaf is a clean net no-op.
	if previous != "" {
		metaTarget.SetEntry(key, config.MetaEntry{
			User:     deltaSessionUser,
			Source:   deltaSessionSource,
			Previous: previous,
		})
	}

	target.Delete(key)
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaDeleteListEntry(parentPath []string, listName, key string) error {
	target := e.sessionDeleteParent(parentPath)
	if target == nil {
		return errPathNotFound
	}
	op := config.StructuralOp{
		Type:       config.StructuralOpDeleteEntry,
		User:       deltaSessionUser,
		Source:     deltaSessionSource,
		ParentPath: slices.Clone(parentPath),
		ListName:   listName,
		OldKey:     key,
	}
	entryTokens, err := structuralEntryTokens(e.schema, op, key)
	if err != nil {
		return err
	}
	origTokens, err := committedPathOf(e.schema, e.deltaOps, entryTokens)
	if err != nil {
		return err
	}
	entryPath := config.FormatEditPath(entryTokens)

	// Clear any prior in-session leaf edits and ops under the deleted entry.
	if metaParent := walkMetaReadOnly(e.deltaMeta, e.schema, parentPath); metaParent != nil {
		metaParent.DeleteMetaListEntry(listName, key)
	}
	e.dropDeltaSecretsUnder(entryPath)

	if walkPath(e.deltaBaseTree, e.schema, origTokens) == nil {
		// Entry did not exist at session start: dropping our creation/edits is a no-op.
		e.deltaOps = e.dropDeltaOpsUnder(e.deltaOps, entryPath)
	} else {
		kept, err := dropDeletedMemberOps(e.schema, e.deltaOps, op)
		if err != nil {
			return err
		}
		kept = append(kept, op)
		e.deltaOps = kept
	}

	target.RemoveListEntry(listName, key)
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaDeleteNamed(parentPath []string, name string, opType config.StructuralOpType, remove func(*config.Tree, string)) error {
	target := e.sessionDeleteParent(parentPath)
	if target == nil {
		return errPathNotFound
	}
	op := config.StructuralOp{
		Type:       opType,
		User:       deltaSessionUser,
		Source:     deltaSessionSource,
		ParentPath: slices.Clone(parentPath),
		ListName:   name,
	}
	targetTokens := append(slices.Clone(parentPath), name)
	origTokens, err := committedPathOf(e.schema, e.deltaOps, targetTokens)
	if err != nil {
		return err
	}
	targetPath := config.FormatEditPath(targetTokens)

	if metaParent := walkMetaReadOnly(e.deltaMeta, e.schema, parentPath); metaParent != nil {
		metaParent.DeleteMetaContainer(name)
	}
	e.dropDeltaSecretsUnder(targetPath)

	existedInBase := false
	if opType == config.StructuralOpDeleteList {
		origParent := origTokens[:len(origTokens)-1]
		if baseParent := walkPath(e.deltaBaseTree, e.schema, origParent); baseParent != nil {
			existedInBase = len(baseParent.GetList(name)) > 0
		}
	} else {
		existedInBase = walkPath(e.deltaBaseTree, e.schema, origTokens) != nil
	}

	if existedInBase {
		kept, err := dropDeletedMemberOps(e.schema, e.deltaOps, op)
		if err != nil {
			return err
		}
		kept = append(kept, op)
		e.deltaOps = kept
	} else {
		e.deltaOps = e.dropDeltaOpsUnder(e.deltaOps, targetPath)
	}

	remove(target, name)
	e.dirty.Store(true)
	return nil
}

func (e *Editor) dropDeltaOpsUnder(ops []config.StructuralOp, prefix string) []config.StructuralOp {
	kept := make([]config.StructuralOp, 0, len(ops))
	for i := range ops {
		within, err := structuralOpUnderDiscard(e.schema, ops[i], prefix)
		if err == nil && within {
			continue
		}
		kept = append(kept, ops[i])
	}
	return kept
}

func (e *Editor) dropDeltaSecretsUnder(prefix string) {
	if len(e.deltaSecrets) == 0 {
		return
	}
	for path := range e.deltaSecrets {
		within, err := config.EditPathHasPrefix(e.schema, path, prefix)
		if err == nil && within {
			delete(e.deltaSecrets, path)
		}
	}
}

func (e *Editor) deltaRename(parentPath []string, listName, oldKey, newKey string) error {
	if oldKey == newKey {
		return errNewKeyMustDifferFromCurrent
	}
	var target *config.Tree
	if len(parentPath) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(parentPath)
	}
	if target == nil {
		return errPathNotFound
	}
	if err := target.RenameListEntry(listName, oldKey, newKey); err != nil {
		return err
	}
	if metaTarget := walkMetaReadOnly(e.deltaMeta, e.schema, parentPath); metaTarget != nil {
		if err := metaTarget.RenameListEntry(listName, oldKey, newKey); err != nil {
			return err
		}
	}
	op := config.StructuralOp{
		Type:       config.StructuralOpRename,
		User:       deltaSessionUser,
		Source:     deltaSessionSource,
		ParentPath: slices.Clone(parentPath),
		ListName:   listName,
		OldKey:     oldKey,
		NewKey:     newKey,
	}
	e.deltaOps = append(e.deltaOps, op)
	e.deltaOps = config.CoalesceRenameOps(e.deltaOps, nil)
	if err := rebaseSessionMemberOps(e.schema, e.deltaOps, op); err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaCopy(parentPath []string, listName, srcKey, dstKey string) error {
	probe := walkPath(e.tree.Clone(), e.schema, parentPath)
	if probe == nil {
		return errPathNotFound
	}
	if err := probe.CopyListEntry(listName, srcKey, dstKey); err != nil {
		return err
	}
	op := config.StructuralOp{
		Type:       config.StructuralOpCopyEntry,
		User:       deltaSessionUser,
		Source:     deltaSessionSource,
		ParentPath: slices.Clone(parentPath),
		ListName:   listName,
		OldKey:     srcKey,
		NewKey:     dstKey,
	}
	source, err := structuralEntryTokens(e.schema, op, srcKey)
	if err != nil {
		return err
	}
	destination, err := structuralEntryTokens(e.schema, op, dstKey)
	if err != nil {
		return err
	}
	var copied []config.SessionEntry
	for _, entry := range e.deltaMeta.SessionEntriesOrdered(e.schema, deltaSessionID, e.tree) {
		rebased, err := config.RebaseEditTokens(e.schema, entry.Path, source, destination)
		if err != nil {
			return err
		}
		if slices.Equal(rebased, entry.Path) {
			continue
		}
		entry.Path = rebased
		entry.Entry.Previous = ""
		entry.Entry.Base = config.ChangeBase{}
		copied = append(copied, entry)
	}
	copiedMembers, err := copySessionMemberOps(e.schema, e.deltaOps, op, config.ChangeBase{})
	if err != nil {
		return err
	}
	if err := applyStructuralOps(e.tree, e.schema, []config.StructuralOp{op}); err != nil {
		return err
	}
	for _, entry := range copied {
		parent := walkOrCreateMeta(e.deltaMeta, e.schema, entry.Path[:len(entry.Path)-1])
		parent.SetEntry(entry.Path[len(entry.Path)-1], entry.Entry)
	}
	e.deltaOps = append(e.deltaOps, op)
	e.deltaOps = append(e.deltaOps, copiedMembers...)
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaToggle(opType config.StructuralOpType, parentPath []string, name string) error {
	op := config.StructuralOp{
		Type:       opType,
		User:       deltaSessionUser,
		Source:     deltaSessionSource,
		ParentPath: slices.Clone(parentPath),
		ListName:   name,
	}
	if err := applyStructuralOps(e.tree, e.schema, []config.StructuralOp{op}); err != nil {
		return err
	}
	e.deltaOps = append(e.deltaOps, op)
	e.dirty.Store(true)
	return nil
}

func (e *Editor) deltaPathToggle(opType config.StructuralOpType, path []string) error {
	if len(path) == 0 {
		return fmt.Errorf("%w: the root cannot be deactivated or activated", ErrPathNotFound)
	}
	return e.deltaToggle(opType, path[:len(path)-1], path[len(path)-1])
}
