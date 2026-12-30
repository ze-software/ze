// Design: docs/architecture/config/change-file-structural-ops.md -- session review.
// Related: editor_pending_snapshot.go -- durable discard audit without recovery.
package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// PendingReview renders only this session's intent against the current
// committed configuration. The caller MUST serialize access to the editor.
// Reading review does not rebuild its candidate or change conflict metadata.
func (e *Editor) PendingReview(path []string) (string, error) {
	return e.renderPending(path, e.pendingReviewChanges)
}

// pendingAudit is PendingReview for the audit rows, which read it through Diff.
// It also names a change that only gives a plain list another order. The review
// leaves that out, because the order has no meaning there, but the commit writes
// it and the discard drops it, so a row without it would say that nothing was
// pending.
func (e *Editor) pendingAudit() (string, error) {
	return e.renderPending(nil, func(guard storage.WriteGuard, scope []string) ([]contract.PendingChange, error) {
		return e.readPendingReview(guard, scope, true)
	})
}

// renderPending reads the pending changes of this session with read, under one
// guard, and renders them masked.
func (e *Editor) renderPending(path []string, read func(storage.WriteGuard, []string) ([]contract.PendingChange, error)) (string, error) {
	if e.session == nil {
		return "", errNoSessionSet
	}
	if e.store == nil {
		return "", e.pendingReviewFailure(storage.ErrNoStore)
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return "", e.pendingReviewFailure(err)
	}
	changes, readErr := read(guard, path)
	releaseErr := guard.Release()
	if err := errors.Join(readErr, releaseErr); err != nil {
		return "", e.pendingReviewFailure(err)
	}
	return RenderPendingChanges(e.schema, changes)
}

// unreviewedChanges lists what this session has pending when PendingReview cannot,
// for the audit rows that read Diff. The screen MUST NOT answer in its place: it
// also has what colleagues saved, which would then read as changes of this
// session. An unreadable change file hides only what was not saved, and the text
// says so. The caller MUST have an active session and a store.
func (e *Editor) unreviewedChanges() string {
	notListed := func(err error) string {
		var why textbuf.Buffer
		return why.Str("the changes cannot be listed: ").Err(err).String()
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return notListed(err)
	}
	defer guard.Release() //nolint:errcheck // Nothing was written.

	files := resumeFiles{path: ChangePath(e.originalPath, e.session.User)}
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	damaged := errors.Is(err, errChangeFileUnparsable)
	if damaged {
		files.tree, files.meta, files.ops, err = config.NewTree(), config.NewMetaTree(), nil, nil
	}
	if err != nil {
		return notListed(err)
	}
	files.saved, err = e.readSavedDraft(guard)
	if err != nil {
		return notListed(err)
	}

	var changes []fileChange
	taken := e.takenBy(guard, files.saved)
	if !slices.Contains(taken.sessions, e.session.ID) {
		changes = slices.DeleteFunc(e.changesOfSession(&files, e.session.ID), func(change fileChange) bool {
			return slices.Contains(taken.keys, change.key)
		})
	}
	listed := e.listLosses(changes)
	if !damaged {
		return listed
	}
	var text textbuf.Buffer
	if listed != "" {
		text.Str(listed).Byte('\n')
	}
	return text.Str(files.path).Str(" could not be read, so the changes in it that were not saved are not listed").String()
}

// pendingReviewFailure explains a review that could not read the committed
// configuration or the session's files, a storage problem that the Check
// command of the session finds. A failure that already carries its own advice
// (pendingRecordFailure) keeps it, so an unreadable record never reaches the
// operator as a storage problem.
func (e *Editor) pendingReviewFailure(err error) error {
	if _, ok := errors.AsType[*opererr.Error](err); ok {
		return err
	}
	return opererr.Wrap(err,
		"Your pending configuration changes could not be compared with the committed configuration.",
		"Your edits remain pending; repair the reported configuration or storage problem, then run show | compare again",
		e.sessionCommands().Check)
}

// pendingRecordFailure explains a pending change whose record review cannot
// read back: an address that does not decode or resolve in the schema, or a
// kind it does not know. No storage check finds such a record, and the record
// cannot be repaired in place; `discard all` removes it, with the session's
// other pending changes.
func pendingRecordFailure(cause error) error {
	return opererr.Wrap(cause,
		"One of your pending changes is recorded in a form that cannot be read back, so show | compare cannot display your pending changes.",
		"Only discarding removes that record, and it removes your other pending changes too (run show first to note them, then set them again); what is wrong with the record",
		"discard all")
}

// pendingReviewChanges answers the changes that the review shows.
func (e *Editor) pendingReviewChanges(guard storage.WriteGuard, scope []string) ([]contract.PendingChange, error) {
	return e.readPendingReview(guard, scope, false)
}

// readPendingReview reads committed content and the session's saved and
// unsaved ownership under one guard. Metadata and operations bound every loop.
// Previous is replaced on presentation copies only; commit retains its original
// conflict baseline in both the metadata tree and the durable change file.
// plainOrder also answers the changes that only give a plain list another order.
func (e *Editor) readPendingReview(guard storage.WriteGuard, scope []string, plainOrder bool) ([]contract.PendingChange, error) {
	if slices.Contains(e.publishedSessions(guard), e.session.ID) {
		return nil, nil // They are the committed configuration, and wait for their cleanup.
	}
	data, err := e.readCommitted(guard)
	if err != nil {
		return nil, fmt.Errorf("read committed configuration: %w", err)
	}
	// As the view reads it: a line this build does not know hides no change.
	committed, _, err := parseEditingConfig(string(data), e.schema)
	if err != nil {
		return nil, fmt.Errorf("parse committed configuration: %w", err)
	}
	_, meta, ops, err := e.readChangeFile(guard, ChangePath(e.originalPath, e.session.User))
	if err != nil {
		return nil, err
	}
	taken := e.takenNow(guard)
	ops = filterStructuralOps(ops, e.session.ID)
	changes := e.pendingSessionChanges(meta, ops, e.session.ID, taken)
	ops = e.operationsLeft(taken, ops)
	reordered, err := e.unchangedPlainListReorders(committed, ops, changes)
	if err != nil {
		return nil, err
	}
	var review []contract.PendingChange
	for _, change := range changes {
		selected, err := pendingReviewAtPath(e.schema, change, scope)
		if err != nil {
			return nil, err
		}
		if !selected {
			continue
		}
		elided, err := isPlainListReorderChange(e.schema, change, reordered)
		if err != nil {
			return nil, err
		}
		if elided && !plainOrder {
			continue
		}
		toggleElided, err := e.isUnchangedToggleChange(committed, ops, change)
		if err != nil {
			return nil, err
		}
		if toggleElided {
			continue
		}
		if change.Member == "" {
			// Only assignment kinds carry a previous scalar value. Structural
			// intent remains one row even when its current target is absent.
			switch change.Kind {
			case config.PendingChangeSet, config.PendingChangeDelete:
				path, err := config.ParseEditPath(change.Path)
				if err != nil {
					return nil, err
				}
				original, err := committedPathOf(e.schema, ops, path)
				if err != nil {
					return nil, err
				}
				change.Previous = getValueAtPath(committed, e.schema, original)
			case config.PendingChangeRename, config.PendingChangeCopy, config.PendingChangeInsert, config.PendingChangeDeactivate, config.PendingChangeActivate:
			}
		}
		review = append(review, contract.PendingChange{
			User: change.User, Kind: contract.PendingChangeKind(change.Kind),
			Path: change.Path, Previous: change.Previous, Value: change.Value,
			OldPath: change.OldPath, NewPath: change.NewPath, Member: change.Member,
		})
	}
	return review, nil
}

// unchangedPlainListReorders finds plain (non-user-ordered) list entries that
// this session deleted and recreated with semantically identical content against
// committed. Commit still replays the pending records to preserve the recorded
// list order, while semantic comparison reports no diff.
func (e *Editor) unchangedPlainListReorders(committed *config.Tree, ops []config.StructuralOp, changes []config.PendingChange) ([]config.EditPath, error) {
	if !e.treeValid {
		return nil, nil
	}
	if e.tree == nil {
		return nil, nil
	}
	if committed == nil {
		return nil, nil
	}
	var reordered []config.EditPath
	for _, change := range changes {
		if change.Kind != config.PendingChangeDelete {
			continue
		}
		if change.Member != "" {
			continue
		}
		path, err := config.ParseEditPath(change.Path)
		if err != nil {
			return nil, err
		}
		original, err := committedPathOf(e.schema, ops, path)
		if err != nil {
			return nil, err
		}
		if !slices.Equal(original, path) {
			continue
		}
		workingEntry, workingNode := e.walkPathWithSchemaFrom(e.tree, path)
		if workingEntry == nil {
			continue
		}
		listNode, ok := workingNode.(*config.ListNode)
		if !ok {
			continue
		}
		if listNode.UserOrdered {
			continue
		}
		committedEntry, _ := e.walkPathWithSchemaFrom(committed, original)
		if committedEntry == nil {
			continue
		}
		if !config.SubtreesEqual(workingEntry, committedEntry, listNode) {
			continue
		}
		resolved, err := config.ResolveEditPath(e.schema, change.Path)
		if err != nil {
			return nil, err
		}
		reordered = append(reordered, resolved)
	}
	return reordered, nil
}

func isPlainListReorderChange(schema *config.Schema, change config.PendingChange, reordered []config.EditPath) (bool, error) {
	if change.Kind == config.PendingChangeInsert {
		// The order of a list that is not `ordered-by user` has no meaning.
		path, err := config.ParseEditPath(change.Path)
		if err != nil {
			return false, err
		}
		entry, ok, err := config.WalkListEntryPath(schema, path)
		if err != nil {
			return false, err
		}
		return ok && !entry.Node.UserOrdered, nil
	}
	if len(reordered) == 0 {
		return false, nil
	}
	switch change.Kind {
	case config.PendingChangeDelete, config.PendingChangeSet:
	case config.PendingChangeRename, config.PendingChangeDeactivate, config.PendingChangeActivate, config.PendingChangeCopy, config.PendingChangeInsert:
		return false, nil
	default:
		return false, nil
	}
	resolved, err := config.ResolveEditPath(schema, change.Path)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(reordered, resolved.HasPrefix), nil
}

// toggleActivation names the effective activation state of a path, leaf, or
// leaf-list member in a configuration tree. Zero is Unknown (cannot inspect).
type toggleActivation uint8

const (
	toggleActivationUnknown toggleActivation = iota
	toggleActivationAbsent
	toggleActivationActive
	toggleActivationInactive
	toggleActivationMixed
)

// isUnchangedToggleChange reports whether a PendingChangeDeactivate or
// PendingChangeActivate row produces no net activation difference against its
// baseline, or was reversed by a later toggle of the same target in e.tree.
// Recorded structural ops remain untouched in the change file for replay and
// commit.
func (e *Editor) isUnchangedToggleChange(committed *config.Tree, ops []config.StructuralOp, change config.PendingChange) (bool, error) {
	// Only activation toggles can cancel out against committed or working state.
	//exhaustive:ignore
	switch change.Kind {
	case config.PendingChangeDeactivate, config.PendingChangeActivate:
	default:
		return false, nil
	}
	if !e.treeValid {
		return false, nil
	}
	if e.tree == nil {
		return false, nil
	}
	if committed == nil {
		return false, nil
	}
	path, err := config.ParseEditPath(change.Path)
	if err != nil {
		return false, err
	}
	if len(path) == 0 {
		return false, nil
	}
	path, err = config.CanonicalEditPath(e.schema, path)
	if err != nil {
		return false, err
	}
	matched := 0
	for i := range ops {
		if !toggleOpMatchesChange(e.schema, ops[i], change) {
			continue
		}
		matched++
		unchanged, err := e.isUnchangedToggleOp(committed, ops, i, path, change)
		if err != nil {
			return false, err
		}
		if !unchanged {
			return false, nil
		}
	}
	return matched > 0, nil
}

// isUnchangedToggleOp judges one matching structural toggle op at ops[idx] by
// projecting its target forward through later renames to inspect e.tree and
// walking ops[:idx] backward to find its baseline activation.
func (e *Editor) isUnchangedToggleOp(committed *config.Tree, ops []config.StructuralOp, idx int, path []string, change config.PendingChange) (bool, error) {
	pathAtIdx := path
	if change.Member != "" {
		var err error
		pathAtIdx, err = undoRenamesAfter(e.schema, ops[idx+1:], path)
		if err != nil {
			return false, err
		}
	}
	workingPath, alive, err := forwardWorkingTogglePath(e.schema, ops[idx+1:], pathAtIdx)
	if err != nil {
		return false, err
	}
	if !alive {
		return false, nil
	}
	working := e.toggleActivationAt(e.tree, workingPath, change.Member)
	if working == toggleActivationUnknown {
		return false, nil
	}
	if working == toggleActivationAbsent {
		return false, nil
	}
	if working == toggleActivationMixed {
		return false, nil
	}
	if toggleContradictsWorking(working, change.Kind) {
		return true, nil
	}
	base, err := e.toggleBaselineActivation(committed, ops, idx, pathAtIdx, change.Member)
	if err != nil {
		return false, err
	}
	if base == toggleActivationUnknown {
		return false, nil
	}
	return working == base, nil
}

func toggleOpMatchesChange(schema *config.Schema, op config.StructuralOp, change config.PendingChange) bool {
	// Only activation toggle ops produce PendingChangeDeactivate or PendingChangeActivate.
	//exhaustive:ignore
	switch op.Type {
	case config.StructuralOpDeactivatePath, config.StructuralOpActivatePath,
		config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
		config.StructuralOpDeactivateMember, config.StructuralOpActivateMember:
	default:
		return false
	}
	candidate := op.PendingChange(schema)
	if candidate.Kind != change.Kind {
		return false
	}
	if candidate.Path != change.Path {
		return false
	}
	return candidate.Member == change.Member
}

// toggleContradictsWorking reports whether working is already fully in the
// opposite activation state from kind, meaning an earlier toggle row was
// superseded by a later toggle on the same target.
func toggleContradictsWorking(working toggleActivation, kind config.PendingChangeKind) bool {
	if kind == config.PendingChangeDeactivate {
		return working == toggleActivationActive
	}
	return working == toggleActivationInactive
}

// toggleActivationAt reads the effective activation of a path, leaf, or
// leaf-list member in tree.
func (e *Editor) toggleActivationAt(tree *config.Tree, path []string, member string) toggleActivation {
	if tree == nil {
		return toggleActivationUnknown
	}
	if e.schema == nil {
		return toggleActivationUnknown
	}
	if len(path) == 0 {
		return toggleActivationUnknown
	}
	node := e.schema.LookupTokenPath(path)
	if node == nil {
		return toggleActivationUnknown
	}
	if member != "" {
		parent := walkPath(tree, e.schema, path[:len(path)-1])
		if parent == nil {
			return toggleActivationAbsent
		}
		present, inactive := parent.MultiValueMemberState(path[len(path)-1], member)
		if !present {
			return toggleActivationAbsent
		}
		if inactive {
			return toggleActivationInactive
		}
		return toggleActivationActive
	}
	if target := walkPath(tree, e.schema, path); target != nil {
		blockInactive := target.IsInactive()
		if flagParent := presenceFlagParent(tree, e.schema, path); flagParent != nil {
			if blockInactive != flagParent.IsLeafInactive(path[len(path)-1]) {
				return toggleActivationMixed
			}
		}
		if blockInactive {
			return toggleActivationInactive
		}
		return toggleActivationActive
	}
	parent := walkPath(tree, e.schema, path[:len(path)-1])
	if parent == nil {
		return toggleActivationAbsent
	}
	leafName := path[len(path)-1]
	switch node.Kind() {
	case config.NodeLeaf:
		if parent.IsLeafInactive(leafName) {
			return toggleActivationInactive
		}
		return toggleActivationActive
	case config.NodeContainer:
		container, ok := node.(*config.ContainerNode)
		if !ok {
			return toggleActivationUnknown
		}
		if !container.Presence {
			return toggleActivationAbsent
		}
		if parent.IsLeafInactive(leafName) {
			return toggleActivationInactive
		}
		if _, present := parent.Get(leafName); present {
			return toggleActivationActive
		}
		return toggleActivationAbsent
	case config.NodeList:
		return toggleActivationAbsent
	case config.NodeFreeform, config.NodeFlex, config.NodeInlineList:
		return toggleActivationUnknown
	default:
		return toggleActivationUnknown
	}
}

// forwardWorkingTogglePath projects a toggle op's address at ops[idx] forward
// through subsequent renames so it names the same entity in e.tree. Returns
// alive=false when a subsequent structural deletion removes path or an ancestor.
func forwardWorkingTogglePath(schema *config.Schema, laterOps []config.StructuralOp, path []string) ([]string, bool, error) {
	current := path
	for i := range laterOps {
		op := &laterOps[i]
		// Only renames relocate the target and structural deletions remove it.
		//exhaustive:ignore
		switch op.Type {
		case config.StructuralOpRename:
			source, err := structuralEntryTokens(schema, *op, op.OldKey)
			if err != nil {
				return nil, false, err
			}
			target, err := structuralEntryTokens(schema, *op, op.NewKey)
			if err != nil {
				return nil, false, err
			}
			current, err = config.RebaseEditTokens(schema, current, source, target)
			if err != nil {
				return nil, false, err
			}
		case config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
			removed, err := structuralOpCoversPath(schema, *op, current)
			if err != nil {
				return nil, false, err
			}
			if removed {
				return nil, false, nil
			}
		}
	}
	return current, true, nil
}

// undoRenamesAfter maps a session-view member op path back across renames that
// happened after the op was recorded (rebaseSessionMemberOps rewrites member
// ops in place on rename).
func undoRenamesAfter(schema *config.Schema, laterOps []config.StructuralOp, path []string) ([]string, error) {
	current := path
	for i := range slices.Backward(laterOps) {
		op := &laterOps[i]
		if op.Type != config.StructuralOpRename {
			continue
		}
		target, err := structuralEntryTokens(schema, *op, op.NewKey)
		if err != nil {
			return nil, err
		}
		source, err := structuralEntryTokens(schema, *op, op.OldKey)
		if err != nil {
			return nil, err
		}
		current, err = config.RebaseEditTokens(schema, current, target, source)
		if err != nil {
			return nil, err
		}
	}
	return current, nil
}

// toggleBaselineActivation determines the target's activation before this
// session's toggles on the current entity began. It walks ops[:idx] backward
// through renames and copies: crossing a copy-entry op lets any earlier toggle
// on the copy's source fix the copied entry's initial activation, while a prior
// creation or deletion means the target started active rather than inheriting
// committed state.
func (e *Editor) toggleBaselineActivation(committed *config.Tree, ops []config.StructuralOp, idx int, pathAtIdx []string, member string) (toggleActivation, error) {
	curPath := pathAtIdx
	crossedCopy := false
	for i := idx - 1; i >= 0; i-- {
		op := &ops[i]
		switch op.Type {
		case config.StructuralOpRename:
			target, err := structuralEntryTokens(e.schema, *op, op.NewKey)
			if err != nil {
				return toggleActivationUnknown, err
			}
			source, err := structuralEntryTokens(e.schema, *op, op.OldKey)
			if err != nil {
				return toggleActivationUnknown, err
			}
			curPath, err = config.RebaseEditTokens(e.schema, curPath, target, source)
			if err != nil {
				return toggleActivationUnknown, err
			}
		case config.StructuralOpCopyEntry:
			target, err := structuralEntryTokens(e.schema, *op, op.NewKey)
			if err != nil {
				return toggleActivationUnknown, err
			}
			source, err := structuralEntryTokens(e.schema, *op, op.OldKey)
			if err != nil {
				return toggleActivationUnknown, err
			}
			rebased, err := config.RebaseEditTokens(e.schema, curPath, target, source)
			if err != nil {
				return toggleActivationUnknown, err
			}
			if !slices.Equal(rebased, curPath) {
				curPath = rebased
				crossedCopy = true
			}
		case config.StructuralOpCreateEntry, config.StructuralOpDeleteEntry,
			config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
			covered, err := structuralOpCoversPath(e.schema, *op, curPath)
			if err != nil {
				return toggleActivationUnknown, err
			}
			if covered {
				return toggleActivationActive, nil
			}
		case config.StructuralOpDeactivatePath, config.StructuralOpActivatePath,
			config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
			config.StructuralOpDeactivateMember, config.StructuralOpActivateMember:
			if !crossedCopy {
				continue
			}
			desired, matched, err := toggleOpActivationForTarget(e.schema, ops, i, curPath, member)
			if err != nil {
				return toggleActivationUnknown, err
			}
			if matched {
				return desired, nil
			}
		case config.StructuralOpInsertMember, config.StructuralOpInsertEntry:
		case "":
			return toggleActivationUnknown, fmt.Errorf("unsupported structural op %q", op.Type)
		default:
			// StructuralOpType is an open change-file token; refuse an unrecognized op type.
			return toggleActivationUnknown, fmt.Errorf("unsupported structural op %q", op.Type)
		}
	}
	base := e.toggleActivationAt(committed, curPath, member)
	if base == toggleActivationAbsent {
		return toggleActivationActive, nil
	}
	return base, nil
}

// toggleOpActivationForTarget reports whether ops[idx] toggles the exact target
// (curPath, member) and returns the activation it establishes.
func toggleOpActivationForTarget(schema *config.Schema, ops []config.StructuralOp, idx int, curPath []string, member string) (toggleActivation, bool, error) {
	op := ops[idx]
	var desired toggleActivation
	// Only activation toggle ops reach this helper from toggleBaselineActivation.
	//exhaustive:ignore
	switch op.Type {
	case config.StructuralOpDeactivatePath, config.StructuralOpDeactivateLeaf, config.StructuralOpDeactivateMember:
		desired = toggleActivationInactive
	case config.StructuralOpActivatePath, config.StructuralOpActivateLeaf, config.StructuralOpActivateMember:
		desired = toggleActivationActive
	default:
		return toggleActivationUnknown, false, fmt.Errorf("unsupported toggle op %q", op.Type)
	}
	candidate := op.PendingChange(schema)
	if candidate.Member != member {
		return toggleActivationUnknown, false, nil
	}
	opTokens, err := config.ParseEditPath(candidate.Path)
	if err != nil {
		return toggleActivationUnknown, false, err
	}
	if candidate.Member != "" {
		opTokens, err = undoRenamesAfter(schema, ops[idx+1:], opTokens)
		if err != nil {
			return toggleActivationUnknown, false, err
		}
	}
	canonOp, err := config.CanonicalEditPath(schema, opTokens)
	if err != nil {
		return toggleActivationUnknown, false, err
	}
	if !slices.Equal(canonOp, curPath) {
		return toggleActivationUnknown, false, nil
	}
	return desired, true, nil
}

// structuralOpCoversPath reports whether a deletion or creation op targets path
// or one of its ancestors.
func structuralOpCoversPath(schema *config.Schema, op config.StructuralOp, path []string) (bool, error) {
	if op.Type == config.StructuralOpDeleteList {
		canonPath, err := config.CanonicalEditPath(schema, path)
		if err != nil {
			return false, err
		}
		parent := []string(op.ParentPath)
		if len(parent) > 0 {
			parent, err = config.CanonicalEditPath(schema, parent)
			if err != nil {
				return false, err
			}
		}
		if len(canonPath) <= len(parent) {
			return false, nil
		}
		if !slices.Equal(canonPath[:len(parent)], parent) {
			return false, nil
		}
		return canonPath[len(parent)] == op.ListName, nil
	}
	return config.EditPathHasPrefix(schema, config.FormatEditPath(path), op.SourcePath(schema))
}

func pendingReviewAtPath(schema *config.Schema, change config.PendingChange, scope []string) (bool, error) {
	if len(scope) == 0 {
		return true, nil
	}
	for _, path := range change.ConflictPaths() {
		overlaps, err := pathOverlaps(schema, path, config.FormatEditPath(scope))
		if err != nil {
			return false, err
		}
		if overlaps {
			return true, nil
		}
	}
	return false, nil
}

// RenderPendingChanges is the single masked path-qualified renderer for SSH
// session review, browser review and discard audit. Callers MUST supply editor
// records, preserving their typed kinds, path quoting, member and ordering.
// Raw records are validated here; an invalid record returns an operator error
// without including its values or any partial review.
func RenderPendingChanges(schema *config.Schema, changes []contract.PendingChange) (string, error) {
	var b textbuf.Buffer
	for _, change := range changes {
		path, err := pendingReviewAddress(schema, change.Path)
		if err != nil {
			return "", err
		}
		previous := config.DisplayValueAtPath(schema, path, change.Previous)
		value := config.DisplayValueAtPath(schema, path, change.Value)
		switch change.Kind {
		case contract.PendingChangeRename:
			if _, err := pendingReviewAddress(schema, change.OldPath); err != nil {
				return "", err
			}
			if _, err := pendingReviewAddress(schema, change.NewPath); err != nil {
				return "", err
			}
			b.Str("~ rename ").Str(change.OldPath).Str(" to ").Str(change.NewPath).Byte('\n')
		case contract.PendingChangeCopy:
			if _, err := pendingReviewAddress(schema, change.OldPath); err != nil {
				return "", err
			}
			if _, err := pendingReviewAddress(schema, change.NewPath); err != nil {
				return "", err
			}
			b.Str("+ copy ").Str(change.OldPath).Str(" to ").Str(change.NewPath).Byte('\n')
		case contract.PendingChangeInsert:
			b.Str("~ insert ").Str(change.Path).Byte(' ').Str(change.Value).Byte('\n')
		case contract.PendingChangeDelete:
			b.Str("- ").Str(change.Path).Byte(' ')
			if change.Member == "" {
				b.Str(previous)
			} else {
				b.Str(config.DisplayValueAtPath(schema, path, change.Member))
			}
			b.Byte('\n')
		case contract.PendingChangeDeactivate:
			writePendingMemberDiff(&b, schema, "~ deactivate ", change, path)
		case contract.PendingChangeActivate:
			writePendingMemberDiff(&b, schema, "~ activate ", change, path)
		case contract.PendingChangeSet:
			if change.Previous != "" {
				b.Str("- ").Str(change.Path).Byte(' ').Str(previous).Byte('\n')
			}
			b.Str("+ ").Str(change.Path).Byte(' ').Str(value).Byte('\n')
		default:
			// PendingChange is an open adapter record, not a validated enum.
			return "", pendingRecordFailure(errors.New("unrecognized pending change kind"))
		}
	}
	return b.String(), nil
}

// pendingReviewAddress validates raw adapter addresses before schema masking.
// Errors omit the raw address because an invalid record can carry secret data.
func pendingReviewAddress(schema *config.Schema, address string) ([]string, error) {
	path, err := config.ParseEditPath(address)
	if err != nil {
		return nil, pendingRecordFailure(errors.New("pending change address cannot be decoded"))
	}
	if len(path) == 0 {
		return nil, pendingRecordFailure(errors.New("pending change address is empty"))
	}
	path, err = config.CanonicalEditPath(schema, path)
	if err != nil {
		return nil, pendingRecordFailure(errors.New("pending change address cannot be resolved"))
	}
	return path, nil
}

func writePendingMemberDiff(b *textbuf.Buffer, schema *config.Schema, verb string, change contract.PendingChange, path []string) {
	b.Str(verb).Str(change.Path)
	if change.Member != "" {
		b.Byte(' ').Str(config.DisplayValueAtPath(schema, path, change.Member))
	}
	b.Byte('\n')
}
