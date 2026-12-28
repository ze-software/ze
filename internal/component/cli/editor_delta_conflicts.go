// Design: docs/architecture/config/yang-config-design.md -- API delta stale-conflict detection
// Overview: editor_delta.go -- delta commit, staging, and replay
// Related: editor_commit.go -- entryStaleConflicts, memberOpConflicts
// Related: editor_create_entry.go -- structuralOpConflicts
package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
)

// deltaStaleConflicts checks every recorded leaf delta and structural operation
// against committedTree and e.deltaBaseTree, returning STALE conflicts with all
// leaf values masked fail-closed via config.DisplayValueAtPath.
func (e *Editor) deltaStaleConflicts(
	committedTree *config.Tree,
	ops []config.StructuralOp,
	entries []config.SessionEntry,
) ([]Conflict, error) {
	conflicts, err := structuralOpConflicts(committedTree, e.schema, ops)
	if err != nil {
		return nil, fmt.Errorf("commit structural changes: %w", err)
	}
	conflicts = append(conflicts, e.memberOpConflicts(committedTree, ops, entries)...)

	entryConflicts, err := e.entryStaleConflicts(committedTree, ops, entries)
	if err != nil {
		return nil, err
	}
	conflicts = append(conflicts, entryConflicts...)

	reported := make(map[string]bool, len(conflicts))
	for _, c := range conflicts {
		reported[c.Path] = true
	}

	bcryptConflicts, err := e.deltaBcryptCompanionConflicts(committedTree, ops, entries, reported)
	if err != nil {
		return nil, err
	}
	conflicts = append(conflicts, bcryptConflicts...)

	deleteConflicts, err := e.deltaStructuralDeleteConflicts(committedTree, ops, reported)
	if err != nil {
		return nil, err
	}
	conflicts = append(conflicts, deleteConflicts...)

	copyConflicts, err := e.deltaCopyOpConflicts(committedTree, ops, reported)
	if err != nil {
		return nil, err
	}
	conflicts = append(conflicts, copyConflicts...)

	ancestorConflicts, err := e.deltaDeletedAncestorConflicts(committedTree, ops, entries, reported)
	if err != nil {
		return nil, err
	}
	conflicts = append(conflicts, ancestorConflicts...)

	toggleConflicts, err := e.deltaToggleTargetConflicts(committedTree, ops, reported)
	if err != nil {
		return nil, err
	}
	conflicts = append(conflicts, toggleConflicts...)

	createConflicts, err := e.deltaCreatedEntryConflicts(committedTree, ops, entries, conflicts, reported)
	if err != nil {
		return nil, err
	}
	conflicts = append(conflicts, createConflicts...)

	return conflicts, nil
}

// deltaBcryptCompanionConflicts detects stale overlaps when a session sets an
// ephemeral plaintext-<leaf> companion whose canonical ze:bcrypt leaf changed
// in committedTree since session start.
func (e *Editor) deltaBcryptCompanionConflicts(
	committedTree *config.Tree,
	ops []config.StructuralOp,
	entries []config.SessionEntry,
	reported map[string]bool,
) ([]Conflict, error) {
	var conflicts []Conflict
	for _, se := range entries {
		if se.Entry.Member != "" {
			continue
		}
		if se.Entry.Value == "" {
			continue
		}
		if len(se.Path) == 0 {
			continue
		}
		leafName := se.Path[len(se.Path)-1]
		if !strings.HasPrefix(leafName, plaintextPasswordLeafPrefix) {
			continue
		}
		canonicalName := strings.TrimPrefix(leafName, plaintextPasswordLeafPrefix)
		parentPath := se.Path[:len(se.Path)-1]
		parentSchema := e.walkSchema(parentPath)
		if parentSchema == nil {
			continue
		}
		canonicalLeaf, ok := parentSchema.Get(canonicalName).(*config.LeafNode)
		if !ok {
			continue
		}
		if !canonicalLeaf.Bcrypt {
			continue
		}
		canonicalPath := append(slices.Clone(parentPath), canonicalName)
		canonicalKey := config.FormatEditPath(canonicalPath)
		if reported[canonicalKey] {
			continue
		}
		origCanonical, err := committedPathOf(e.schema, ops, canonicalPath)
		if err != nil {
			return nil, err
		}
		baseHash := getValueAtPath(e.deltaBaseTree, e.schema, origCanonical)
		committedHash := getValueAtPath(committedTree, e.schema, origCanonical)
		if committedHash == baseHash {
			continue
		}
		reported[canonicalKey] = true
		conflicts = append(conflicts, Conflict{
			Path:          canonicalKey,
			Type:          ConflictStale,
			MyValue:       config.DisplayValueAtPath(e.schema, se.Path, se.Entry.Value),
			OtherValue:    config.DisplayValueAtPath(e.schema, canonicalPath, committedHash),
			PreviousValue: config.DisplayValueAtPath(e.schema, canonicalPath, baseHash),
		})
	}
	return conflicts, nil
}

// deltaStructuralDeleteConflicts detects when this session deletes a container,
// list, or list entry whose committed subtree changed since session start.
func (e *Editor) deltaStructuralDeleteConflicts(
	committedTree *config.Tree,
	ops []config.StructuralOp,
	reported map[string]bool,
) ([]Conflict, error) {
	var conflicts []Conflict
	for i := range ops {
		op := ops[i]
		// Only structural delete ops check subtree modifications since session start.
		//exhaustive:ignore
		switch op.Type {
		case config.StructuralOpDeleteEntry:
			tokens, err := structuralEntryTokens(e.schema, op, op.OldKey)
			if err != nil {
				return nil, err
			}
			origTokens, err := committedPathOf(e.schema, ops[:i], tokens)
			if err != nil {
				return nil, err
			}
			baseNode := walkPath(e.deltaBaseTree, e.schema, origTokens)
			if baseNode == nil {
				continue
			}
			committedNode := walkPath(committedTree, e.schema, origTokens)
			if committedNode == nil {
				continue
			}
			if treesEqual(baseNode, committedNode) {
				continue
			}
			pathKey := config.FormatEditPath(origTokens)
			if reported[pathKey] {
				continue
			}
			reported[pathKey] = true
			conflicts = append(conflicts, Conflict{
				Path:          pathKey,
				Type:          ConflictStale,
				MyValue:       deltaConflictDelete,
				OtherValue:    deltaConflictModified,
				PreviousValue: deltaConflictPresent,
			})
		case config.StructuralOpDeleteContainer:
			tokens := append(slices.Clone(op.ParentPath), op.ListName)
			origTokens, err := committedPathOf(e.schema, ops[:i], tokens)
			if err != nil {
				return nil, err
			}
			baseNode := walkPath(e.deltaBaseTree, e.schema, origTokens)
			if baseNode == nil {
				continue
			}
			committedNode := walkPath(committedTree, e.schema, origTokens)
			if committedNode == nil {
				continue
			}
			if treesEqual(baseNode, committedNode) {
				continue
			}
			pathKey := config.FormatEditPath(origTokens)
			if reported[pathKey] {
				continue
			}
			reported[pathKey] = true
			conflicts = append(conflicts, Conflict{
				Path:          pathKey,
				Type:          ConflictStale,
				MyValue:       deltaConflictDelete,
				OtherValue:    deltaConflictModified,
				PreviousValue: deltaConflictPresent,
			})
		case config.StructuralOpDeleteList:
			origParent, err := committedPathOf(e.schema, ops[:i], op.ParentPath)
			if err != nil {
				return nil, err
			}
			baseParent := walkPath(e.deltaBaseTree, e.schema, origParent)
			if baseParent == nil {
				continue
			}
			committedParent := walkPath(committedTree, e.schema, origParent)
			if committedParent == nil {
				continue
			}
			if len(baseParent.GetList(op.ListName)) == 0 {
				continue
			}
			if len(committedParent.GetList(op.ListName)) == 0 {
				continue
			}
			if treesEqual(baseParent.ListSubtree(op.ListName), committedParent.ListSubtree(op.ListName)) {
				continue
			}
			listTokens := append(slices.Clone(origParent), op.ListName)
			pathKey := config.FormatEditPath(listTokens)
			if reported[pathKey] {
				continue
			}
			reported[pathKey] = true
			conflicts = append(conflicts, Conflict{
				Path:          pathKey,
				Type:          ConflictStale,
				MyValue:       deltaConflictDelete,
				OtherValue:    deltaConflictModified,
				PreviousValue: deltaConflictPresent,
			})
		}
	}
	return conflicts, nil
}

// deltaCopyOpConflicts checks that a copy op's source was not removed and its
// destination was not created concurrently since session start.
func (e *Editor) deltaCopyOpConflicts(
	committedTree *config.Tree,
	ops []config.StructuralOp,
	reported map[string]bool,
) ([]Conflict, error) {
	var conflicts []Conflict
	for i := range ops {
		op := ops[i]
		if op.Type != config.StructuralOpCopyEntry {
			continue
		}
		srcTokens, err := structuralEntryTokens(e.schema, op, op.OldKey)
		if err != nil {
			return nil, err
		}
		origSrc, err := committedPathOf(e.schema, ops[:i], srcTokens)
		if err != nil {
			return nil, err
		}
		if walkPath(e.deltaBaseTree, e.schema, origSrc) != nil && walkPath(committedTree, e.schema, origSrc) == nil {
			srcKey := config.FormatEditPath(origSrc)
			if !reported[srcKey] {
				reported[srcKey] = true
				conflicts = append(conflicts, Conflict{
					Path:          srcKey,
					Type:          ConflictStale,
					MyValue:       op.PendingChange(e.schema).Summary(e.schema),
					OtherValue:    "copy source missing",
					PreviousValue: deltaConflictPresent,
				})
			}
		}
		dstTokens, err := structuralEntryTokens(e.schema, op, op.NewKey)
		if err != nil {
			return nil, err
		}
		origDst, err := committedPathOf(e.schema, ops[:i], dstTokens)
		if err != nil {
			return nil, err
		}
		if walkPath(e.deltaBaseTree, e.schema, origDst) == nil && walkPath(committedTree, e.schema, origDst) != nil {
			dstKey := config.FormatEditPath(origDst)
			if !reported[dstKey] {
				reported[dstKey] = true
				conflicts = append(conflicts, Conflict{
					Path:       dstKey,
					Type:       ConflictStale,
					MyValue:    op.PendingChange(e.schema).Summary(e.schema),
					OtherValue: "copy destination already exists",
				})
			}
		}
	}
	return conflicts, nil
}

// deltaDeletedAncestorConflicts detects when another commit deleted a container
// or list entry that existed at session start while this session edited a leaf
// or child operation beneath it (preventing silent resurrection of deleted blocks).
func (e *Editor) deltaDeletedAncestorConflicts(
	committedTree *config.Tree,
	ops []config.StructuralOp,
	entries []config.SessionEntry,
	reported map[string]bool,
) ([]Conflict, error) {
	var conflicts []Conflict
	for _, se := range entries {
		if len(se.Path) == 0 {
			continue
		}
		pathKey := se.Path.String()
		if reported[pathKey] {
			continue
		}
		if se.Entry.Value == "" && se.Entry.Member == "" && se.Entry.Previous == "" {
			continue
		}
		parentPath := se.Path[:len(se.Path)-1]
		ancestorPath, deleted, err := e.findDeletedAncestor(committedTree, ops, parentPath)
		if err != nil {
			return nil, err
		}
		if !deleted {
			continue
		}
		reported[pathKey] = true
		myVal := config.DisplayValueAtPath(e.schema, se.Path, se.Entry.Value)
		if se.Entry.Member != "" {
			if se.Entry.Value == "" {
				myVal = deltaConflictDelete + " " + se.Entry.Member
			} else {
				myVal = se.Entry.Member
			}
		}
		conflicts = append(conflicts, Conflict{
			Path:          pathKey,
			Type:          ConflictStale,
			MyValue:       myVal,
			OtherValue:    "ancestor removed: " + ancestorPath,
			PreviousValue: config.DisplayValueAtPath(e.schema, se.Path, se.Entry.Previous),
		})
	}

	for i := range ops {
		op := ops[i]
		// Delete ops are checked by deltaStructuralDeleteConflicts; renames and
		// copies have their own source checks.
		//exhaustive:ignore
		switch op.Type {
		case config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList,
			config.StructuralOpRename, config.StructuralOpCopyEntry:
			continue
		}
		srcKey := op.SourcePath(e.schema)
		if reported[srcKey] {
			continue
		}
		ancestorPath, deleted, err := e.findDeletedAncestor(committedTree, ops[:i], op.ParentPath)
		if err != nil {
			return nil, err
		}
		if !deleted {
			continue
		}
		reported[srcKey] = true
		conflicts = append(conflicts, Conflict{
			Path:       srcKey,
			Type:       ConflictStale,
			MyValue:    op.PendingChange(e.schema).Summary(e.schema),
			OtherValue: "ancestor removed: " + ancestorPath,
		})
	}
	return conflicts, nil
}

// findDeletedAncestor walks parentPath in e.deltaBaseTree and committedTree
// simultaneously, returning the first container or list entry that existed at
// session start, was not deleted by ops itself, and is now absent in
// committedTree.
func (e *Editor) findDeletedAncestor(
	committedTree *config.Tree,
	ops []config.StructuralOp,
	parentPath []string,
) (ancestorPath string, deleted bool, err error) {
	if len(parentPath) == 0 {
		return "", false, nil
	}
	origParent, err := committedPathOf(e.schema, ops, parentPath)
	if err != nil {
		return "", false, err
	}
	baseCur := e.deltaBaseTree
	commCur := committedTree
	var curSchema schemaGetter = e.schema
	for i := 0; i < len(origParent); {
		name := origParent[i]
		node := curSchema.Get(name)
		if node == nil {
			return "", false, nil
		}
		navBase, baseNext, step := walkSchemaNode(node, baseCur, name, origParent, i)
		if !navBase {
			return "", false, nil
		}
		_, commNext, _ := walkSchemaNode(node, commCur, name, origParent, i)
		if baseNext == nil {
			return "", false, nil
		}
		if commNext == nil {
			ancTokens := origParent[:i+step]
			if e.opsDeletedPath(ops, ancTokens) {
				return "", false, nil
			}
			return config.FormatEditPath(ancTokens), true, nil
		}
		nested, ok := node.(schemaGetter)
		if !ok {
			return "", false, nil
		}
		baseCur = baseNext
		commCur = commNext
		curSchema = nested
		i += step
	}
	return "", false, nil
}

// deltaToggleTargetConflicts reports a stale conflict if a path or leaf toggle
// targets a node that existed at session start and was removed concurrently.
func (e *Editor) deltaToggleTargetConflicts(
	committedTree *config.Tree,
	ops []config.StructuralOp,
	reported map[string]bool,
) ([]Conflict, error) {
	var conflicts []Conflict
	for i := range ops {
		op := ops[i]
		target, ok := activationTargetPath(op)
		if !ok {
			continue
		}
		origTarget, err := committedPathOf(e.schema, ops[:i], target)
		if err != nil {
			return nil, err
		}
		if walkPath(e.deltaBaseTree, e.schema, origTarget) == nil {
			continue
		}
		if walkPath(committedTree, e.schema, origTarget) != nil {
			continue
		}
		if e.opsDeletedPath(ops[:i], origTarget) {
			continue
		}
		pathKey := op.SourcePath(e.schema)
		if reported[pathKey] {
			continue
		}
		reported[pathKey] = true
		conflicts = append(conflicts, Conflict{
			Path:          pathKey,
			Type:          ConflictStale,
			MyValue:       op.PendingChange(e.schema).Summary(e.schema),
			OtherValue:    conflictPathRemoved,
			PreviousValue: deltaConflictPresent,
		})
	}
	return conflicts, nil
}

// deltaCreatedEntryConflicts detects when this session creates a new list entry
// (explicitly via CreateEntry or implicitly via SetValue) that was absent at
// session start and another commit concurrently created the same entry with
// differing values.
func (e *Editor) deltaCreatedEntryConflicts(
	committedTree *config.Tree,
	ops []config.StructuralOp,
	entries []config.SessionEntry,
	existing []Conflict,
	reported map[string]bool,
) ([]Conflict, error) {
	seen := make(map[string]bool)
	var candidates []config.EditTokens

	recordListAncestors := func(tokens []string) {
		var curSchema schemaGetter = e.schema
		baseCur := e.deltaBaseTree
		for i := 0; i < len(tokens); {
			name := tokens[i]
			node := curSchema.Get(name)
			if node == nil {
				return
			}
			nav, baseNext, step := walkSchemaNode(node, baseCur, name, tokens, i)
			if !nav {
				return
			}
			if _, isList := node.(*config.ListNode); isList && step > 1 && baseNext == nil {
				entryTokens := config.EditTokens(slices.Clone(tokens[:i+step]))
				key := entryTokens.String()
				if !seen[key] {
					seen[key] = true
					candidates = append(candidates, entryTokens)
				}
			}
			nested, ok := node.(schemaGetter)
			if !ok {
				return
			}
			if baseNext == nil {
				// Continue walking schema to record nested newly created list entries.
				baseCur = config.NewTree()
			} else {
				baseCur = baseNext
			}
			curSchema = nested
			i += step
		}
	}

	for i := range ops {
		if ops[i].Type != config.StructuralOpCreateEntry {
			continue
		}
		tokens, err := config.ParseEditPath(ops[i].SourcePath(e.schema))
		if err != nil {
			return nil, err
		}
		recordListAncestors(tokens)
	}
	for _, se := range entries {
		if len(se.Path) < 2 {
			continue
		}
		if se.Entry.Value == "" && se.Entry.Member == "" {
			continue
		}
		recordListAncestors(se.Path[:len(se.Path)-1])
	}

	var conflicts []Conflict
	for _, entryTokens := range candidates {
		origTokens, err := committedPathOf(e.schema, ops, entryTokens)
		if err != nil {
			return nil, err
		}
		if walkPath(e.deltaBaseTree, e.schema, origTokens) != nil {
			continue
		}
		committedEntry := walkPath(committedTree, e.schema, origTokens)
		if committedEntry == nil {
			continue
		}
		workingEntry := walkPath(e.tree, e.schema, entryTokens)
		if workingEntry != nil && treesEqual(workingEntry, committedEntry) {
			continue
		}
		entryKey := config.FormatEditPath(origTokens)
		if reported[entryKey] {
			continue
		}
		if e.conflictExistsUnderPath(existing, entryKey) {
			continue
		}
		reported[entryKey] = true
		conflicts = append(conflicts, Conflict{
			Path:       entryKey,
			Type:       ConflictStale,
			MyValue:    deltaConflictCreateReq,
			OtherValue: deltaConflictCreated,
		})
	}
	return conflicts, nil
}

func (e *Editor) conflictExistsUnderPath(conflicts []Conflict, prefix string) bool {
	for _, c := range conflicts {
		if c.Path == "" {
			continue
		}
		within, err := config.EditPathHasPrefix(e.schema, c.Path, prefix)
		if err == nil && within {
			return true
		}
	}
	return false
}

// opsDeletedPath reports whether ops contains a structural delete covering
// targetTokens (or an ancestor of targetTokens).
func (e *Editor) opsDeletedPath(ops []config.StructuralOp, targetTokens []string) bool {
	targetPath := config.FormatEditPath(targetTokens)
	for i := range ops {
		op := ops[i]
		// Only structural delete ops remove paths.
		//exhaustive:ignore
		switch op.Type {
		case config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
			deletedPath := op.SourcePath(e.schema)
			within, err := config.EditPathHasPrefix(e.schema, targetPath, deletedPath)
			if err == nil && within {
				return true
			}
		}
	}
	return false
}

// treesEqual reports whether two config.Tree subtrees carry identical active
// state, scalar leaves, leaf-list members (including order and inactive state),
// containers, and list entries. Bounded by finite tree depth.
func treesEqual(a, b *config.Tree) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil {
		return false
	}
	if b == nil {
		return false
	}
	if a.IsInactive() != b.IsInactive() {
		return false
	}

	aVals := a.Values()
	bVals := b.Values()
	if len(aVals) != len(bVals) {
		return false
	}
	slices.Sort(aVals)
	slices.Sort(bVals)
	if !slices.Equal(aVals, bVals) {
		return false
	}
	for _, k := range aVals {
		av, _ := a.Get(k)
		bv, _ := b.Get(k)
		if av != bv {
			return false
		}
		if a.IsLeafInactive(k) != b.IsLeafInactive(k) {
			return false
		}
	}

	aMulti := a.MultiValueNames()
	bMulti := b.MultiValueNames()
	if len(aMulti) != len(bMulti) {
		return false
	}
	slices.Sort(aMulti)
	slices.Sort(bMulti)
	if !slices.Equal(aMulti, bMulti) {
		return false
	}
	for _, k := range aMulti {
		if a.IsLeafInactive(k) != b.IsLeafInactive(k) {
			return false
		}
		if !slices.Equal(a.GetMultiValuesState(k), b.GetMultiValuesState(k)) {
			return false
		}
	}

	aConts := a.ContainerNames()
	bConts := b.ContainerNames()
	if len(aConts) != len(bConts) {
		return false
	}
	slices.Sort(aConts)
	slices.Sort(bConts)
	if !slices.Equal(aConts, bConts) {
		return false
	}
	for _, k := range aConts {
		if !treesEqual(a.GetContainer(k), b.GetContainer(k)) {
			return false
		}
	}

	aLists := a.ListNames()
	bLists := b.ListNames()
	if len(aLists) != len(bLists) {
		return false
	}
	slices.Sort(aLists)
	slices.Sort(bLists)
	if !slices.Equal(aLists, bLists) {
		return false
	}
	for _, name := range aLists {
		aEntries := a.GetListOrdered(name)
		bEntries := b.GetListOrdered(name)
		if len(aEntries) != len(bEntries) {
			return false
		}
		for i := range aEntries {
			if aEntries[i].Key != bEntries[i].Key {
				return false
			}
			if !treesEqual(aEntries[i].Value, bEntries[i].Value) {
				return false
			}
		}
	}
	return true
}
