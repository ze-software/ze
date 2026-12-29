// Design: docs/architecture/config/change-file-structural-ops.md -- a change that does not fit the committed configuration is one kind of question.
// Related: editor_commit_questions.go -- commitQuestions, which collects every question.
// Related: editor_create_entry.go -- structuralOpConflicts, the renames and copies.
// Related: editor_commit.go -- memberOpConflicts, the members of a leaf-list.
// Related: editor_activation_baseline.go -- judges an activation whose target is not there.
// Related: editor_commit_moves.go -- moveConflict, a move of a list entry that does not fit.
// Related: editor_take_out.go -- takeOperations, what a discard takes along.

package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// conflictPathRemoved is the committed side of a conflict over a path that the
// configuration no longer has.
const conflictPathRemoved = "path removed"

// unfittingChanges answers a conflict for each change of merge that does not fit
// the configuration it is applied to: a rename, a copy, a member operation, an
// activation, a deactivation or a move of a list entry. The path of each is the
// one to discard. pending says who has an entry pending that a move lacks.
//
// One change that does not fit can hide the next one, so it looks again without
// what those discards take. Every look but the last takes an operation out, which
// bounds the loop. With an error it answers what it found before. It writes
// nothing. The caller MUST hold guard.
func (e *Editor) unfittingChanges(guard storage.WriteGuard, merge *commitMerge, pending pendingNames) ([]Conflict, error) {
	left := *merge
	var unfitting []Conflict
	for {
		found, err := e.unfittingNow(guard, &left, pending)
		if err != nil {
			return unfitting, err
		}
		before := len(left.ops)
		for i := range found {
			known := slices.ContainsFunc(unfitting, func(there Conflict) bool {
				return there.Path == found[i].Path && there.MyValue == found[i].MyValue
			})
			if known {
				continue // Its discard takes no operation, so this look met it again.
			}
			rule := e.takeOutPath(found[i].Path)
			dropped, err := e.takeOperations(merge.ops, e.session.ID, rule)
			if err != nil {
				return unfitting, fmt.Errorf("commit conflict check: %w", err)
			}
			if len(dropped.kept) == len(merge.ops) {
				// The replay moved the change to an address that no line has.
				var fix textbuf.Buffer
				found[i].Fix = fix.Str(e.sessionCommands().DiscardAll).Str(" drops every change of the session").String()
			}
			rest, err := e.takeOperations(left.ops, e.session.ID, rule)
			if err != nil {
				return unfitting, fmt.Errorf("commit conflict check: %w", err)
			}
			left.ops = rest.kept
			unfitting = append(unfitting, found[i])
		}
		if len(left.ops) == before {
			return unfitting, nil
		}
	}
}

// unfittingNow answers what one look finds. The dry run of the merge comes last,
// because it stops at its first failure and would repeat what the others found.
func (e *Editor) unfittingNow(guard storage.WriteGuard, merge *commitMerge, pending pendingNames) ([]Conflict, error) {
	found, err := structuralOpConflicts(merge.tree, e.schema, merge.ops)
	if err != nil {
		if conflict := e.unfitConflict(err); conflict != nil {
			return []Conflict{*conflict}, nil
		}
		return nil, fmt.Errorf("commit structural changes: %w", err)
	}
	found = append(found, e.memberOpConflicts(merge.tree, merge.ops, merge.entries)...)
	if len(found) != 0 {
		return found, nil
	}

	err = e.dryRun(guard, merge)
	if err == nil {
		return nil, nil
	}
	if conflict := e.unfitConflict(err); conflict != nil {
		return []Conflict{*conflict}, nil
	}
	if unfit, found := errors.AsType[*unfitOperation](err); found {
		if isMove(unfit.op) {
			conflict, err := e.moveConflict(unfit, merge, pending)
			if err != nil {
				return nil, fmt.Errorf("commit conflict check: %w", err)
			}
			return []Conflict{conflict}, nil
		}
		return nil, err // No discard of a path takes it, as an unaddressable deletion.
	}
	return nil, nil //nolint:nilerr // It is about no operation, and the merge that follows reports it.
}

// dryRun applies merge to a copy of its tree, as the commit does.
func (e *Editor) dryRun(guard storage.WriteGuard, merge *commitMerge) error {
	tree := merge.tree.Clone()
	applyEntries := func() error {
		_, err := e.applyCommitEntries(tree, merge.entries)
		return err
	}
	err := e.applyStructuralOpsAroundEntries(tree, merge.ops, &typedChanges{entries: merge.entries, guard: guard}, applyEntries, nil)
	if unfit, found := errors.AsType[*unfitOperation](err); found {
		unfit.tree = tree // It stopped there.
	}
	return err
}

// unfitConflict says in a conflict why the operation of err does not fit. It is
// nil for an error about no operation, and for an operation that no discard of a
// path takes. The caller MUST then treat err itself.
func (e *Editor) unfitConflict(err error) *Conflict {
	unfit, found := errors.AsType[*unfitOperation](err)
	// refuse-by-default: guards unfittingNow -- an error about no operation is no question, and the caller goes on with err itself
	if !found {
		return nil
	}
	// The other kinds make or remove a node, which nothing committed prevents, but
	// for a move of a list entry, which moveConflict judges.
	//exhaustive:ignore
	switch unfit.op.Type {
	case config.StructuralOpRename:
		return renameStaleConflict(unfit.tree, e.schema, unfit.op)
	case config.StructuralOpCopyEntry:
		return copyStaleConflict(unfit.tree, e.schema, unfit.op)
	case config.StructuralOpInsertMember, config.StructuralOpDeactivateMember, config.StructuralOpActivateMember:
		return memberOpStaleConflict(unfit.tree, e.schema, unfit.op)
	case config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
		config.StructuralOpDeactivatePath, config.StructuralOpActivatePath:
		return e.toggleStaleConflict(unfit)
	}
	return nil
}

// copyStaleConflict is renameStaleConflict for a copy. Its path is the new name,
// because a discard of the source would take the settings there too.
func copyStaleConflict(tree *config.Tree, schema *config.Schema, op config.StructuralOp) *Conflict {
	conflict := &Conflict{
		Path:       op.DestinationPath(schema),
		Type:       ConflictStale,
		MyValue:    op.PendingChange(schema).Summary(schema),
		OtherValue: "copy source missing",
	}
	target := walkPath(tree, schema, op.ParentPath)
	if target == nil {
		return conflict
	}
	entries := target.GetList(op.ListName)
	if entries[op.OldKey] != nil && entries[op.NewKey] != nil {
		conflict.OtherValue = "copy destination already exists"
	}
	return conflict
}

// toggleStaleConflict says why an activation or a deactivation found no target.
func (e *Editor) toggleStaleConflict(unfit *unfitOperation) *Conflict {
	change := unfit.op.PendingChange(e.schema)
	conflict := &Conflict{
		Path:       change.Path,
		Type:       ConflictStale,
		MyValue:    change.Summary(e.schema),
		OtherValue: conflictPathRemoved,
	}
	if !errors.Is(unfit.cause, errChangeTextGone) {
		return conflict
	}
	conflict.OtherValue = errChangeTextGone.Error()
	var problem textbuf.Buffer
	problem.Str(conflict.MyValue).Str(" cannot be applied: ")
	if told, found := errors.AsType[*opererr.Error](unfit.cause); found {
		problem.Str(told.Problem()).Str(", because ")
	}
	conflict.Problem = problem.Str(errChangeTextGone.Error()).String()
	return conflict
}
