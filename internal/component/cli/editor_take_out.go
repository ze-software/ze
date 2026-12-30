// Design: docs/architecture/config/change-file-structural-ops.md -- a discard and a forced commit take changes out of the record.
// Related: editor_commit.go -- DiscardPending.
// Related: editor_discard_question.go -- askDiscard, what the discard would take from others.
// Related: editor_overridden.go -- takes the overridden changes from their owners.
// Related: editor_session_cleanup.go -- a commit takes out what it published.
// Related: editor_draft_rebuild.go -- rebuildDraft computes the draft from what is left.
// Related: editor_commit_joined.go -- dropSpentSettings, the joined lines that a discard ends.
// Related: editor_implicit_create.go -- dropIdleSources, the creations that nothing needs any more.

package cli

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// takeOutRule says which changes of a session go. Both questions are asked of
// the change file and of the draft, because after a write that failed the two
// do not hold the same changes. savedRule asks them of the draft.
type takeOutRule struct {
	operation func(op *config.StructuralOp) (bool, error)
	setting   func(entry *config.SessionEntry) (bool, error)
	// screen says that the rule names an address as the owner of the changes sees
	// it, with the renames that are not saved. Any other rule names a saved change
	// at the address it has in the draft.
	screen bool
}

// takenOut says what takeOut and takeOutSession found.
type takenOut struct {
	draft bool // The draft lost something, so it has to be settled (settleDraft).
	file  bool // The change file lost something.
}

// addressable reports whether the schema can address what op names. The log
// names an operation that it cannot.
func (e *Editor) addressable(op *config.StructuralOp) bool {
	return refuseUnaddressable(e.schema, op) == nil
}

// takeOutPath takes what lies at or under prefix. A deletion that the schema
// cannot address lies under no path: it stays, and the log names it.
func (e *Editor) takeOutPath(prefix string) takeOutRule {
	return takeOutRule{
		operation: func(op *config.StructuralOp) (bool, error) {
			if !e.addressable(op) {
				return false, nil
			}
			return structuralOpUnderDiscard(e.schema, *op, prefix)
		},
		setting: func(entry *config.SessionEntry) (bool, error) {
			path := entry.Path
			if entry.Entry.Member != "" {
				// The address of a member ends with the member. A whole list has none,
				// so the path of one of its members does not take it.
				path = append(slices.Clone(path), entry.Entry.Member)
			}
			return config.EditPathHasPrefix(e.schema, path.String(), prefix)
		},
		screen: true,
	}
}

// savedRule answers rule for the changes in the draft, which stand there at the
// names of the last save. files is as it was before anything went, and filed is
// what rule took of its operations. Nothing is moved in the draft: that would save
// a rename which its owner did not save.
//
// A saved setting is looked for where it stands once the discard is done, so a
// rename that goes leaves it at its old name. A member operation is in the change
// file too, where a rename rewrites its address (rebaseSessionMemberOps). It goes
// from the draft when its line there goes, or it would show and never be committed.
func (e *Editor) savedRule(files *resumeFiles, session string, rule takeOutRule, filed takenOperations) takeOutRule {
	typed := files.saved.record.NewOperations(session, files.ops)
	kept := files.saved.record.NewOperations(session, filed.kept)
	return takeOutRule{
		operation: func(op *config.StructuralOp) (bool, error) {
			if !isMemberOp(*op) {
				return rule.operation(op)
			}
			if !rule.screen {
				take, err := rule.operation(op)
				if err != nil {
					return false, err
				}
				if take {
					return true, nil
				}
			}
			_, deleted, err := e.carried(op.ParentPath, kept)
			if err != nil {
				return false, err
			}
			if deleted {
				return false, nil // The screen has it no more, and the next save takes it.
			}
			path, deleted, err := e.carried(op.ParentPath, typed)
			if err != nil {
				return false, err
			}
			if deleted {
				return true, nil // The deletion took its line from the change file, and goes now.
			}
			now := *op
			now.ParentPath = path
			take, err := rule.operation(&now)
			if err != nil {
				return false, err
			}
			if take {
				return true, nil
			}
			return e.underAny(path, filed.names)
		},
		setting: func(entry *config.SessionEntry) (bool, error) {
			if !rule.screen {
				return rule.setting(entry)
			}
			path, deleted, err := e.carried(entry.Path, kept)
			if err != nil {
				return false, err
			}
			if deleted {
				return false, nil // As for a member operation.
			}
			now := *entry
			now.Path = path
			return rule.setting(&now)
		},
	}
}

// carried answers where ops, operations of one session that are not saved, put
// what that session saved at path. deleted says that one of them deletes it.
func (e *Editor) carried(path config.EditTokens, ops []config.StructuralOp) (now config.EditTokens, deleted bool, err error) {
	for i := range ops {
		if !e.takesAway(&ops[i], path) {
			continue
		}
		if deletesNode(ops[i]) {
			return path, true, nil
		}
		source, err := structuralEntryTokens(e.schema, ops[i], ops[i].OldKey)
		if err != nil {
			return nil, false, err
		}
		destination, err := structuralEntryTokens(e.schema, ops[i], ops[i].NewKey)
		if err != nil {
			return nil, false, err
		}
		if path, err = config.RebaseEditTokens(e.schema, path, source, destination); err != nil {
			return nil, false, err
		}
	}
	return path, false, nil
}

// takeOutOverridden takes the changes that owned names. It sets found for each
// of them that takeOut meets.
func (e *Editor) takeOutOverridden(owned []liveOverlap, found []bool) (takeOutRule, error) {
	paths := make([]config.EditTokens, len(owned))
	for i := range owned {
		tokens, err := config.ParseEditPath(owned[i].other.Path)
		if err != nil {
			return takeOutRule{}, err
		}
		paths[i] = tokens
	}
	return takeOutRule{
		operation: func(op *config.StructuralOp) (bool, error) {
			key := pendingChangeKey(op.PendingChange(e.schema))
			take := false
			for i := range owned {
				if pendingChangeKey(owned[i].other) == key {
					take, found[i] = true, true
				}
			}
			return take, nil
		},
		setting: func(entry *config.SessionEntry) (bool, error) {
			take := false
			for i := range owned {
				other := &owned[i].other
				if other.SessionID != entry.Entry.SessionKey() {
					continue
				}
				if other.Member == entry.Entry.Member && slices.Equal(paths[i], entry.Path) {
					take, found[i] = true, true
				}
			}
			return take, nil
		},
	}, nil
}

// takeOutSession takes everything session has out of files, in memory. The
// caller MUST write files afterward, as after takeOut.
func (e *Editor) takeOutSession(files *resumeFiles, session string) (takenOut, error) {
	files.saved.record.FollowOwners(files.ops)
	owned := func(op config.StructuralOp) bool { return op.SessionKey() == session }
	taken := takenOut{
		draft: files.saved.meta.HasSession(session),
		file:  files.filed(session),
	}
	files.saved.meta.RemoveSession(session)
	if files.saved.dropRecordOf(session) {
		taken.draft = true
	}
	if err := e.consumeChangeEntriesOf(files.tree, files.meta, session); err != nil {
		return takenOut{}, err
	}
	files.meta.DropBaseline(session)
	files.ops = slices.DeleteFunc(slices.Clone(files.ops), owned)
	return taken, nil
}

// takeOut takes what rule names of session out of files, in memory. With a
// rename or a copy go the settings and the operations of the session at the name
// it made, and with the last change below an entry goes the creation that only
// served it. The caller MUST hold guard, and MUST write files afterward: the
// draft with settleDraft, and the change file.
func (e *Editor) takeOut(guard storage.WriteGuard, files *resumeFiles, session string, rule takeOutRule) (takenOut, error) {
	record := files.saved.record
	record.FollowOwners(files.ops)
	filed, err := e.takeOperations(files.ops, session, rule)
	if err != nil {
		return takenOut{}, err
	}
	ofSaved := e.savedRule(files, session, rule, filed)
	held, err := e.takeOperations(record.Held, session, ofSaved)
	if err != nil {
		return takenOut{}, err
	}
	unsaved, err := e.takeSettings(files.meta, session, filed.names, rule)
	if err != nil {
		return takenOut{}, err
	}
	for _, path := range unsaved {
		if err := e.rebuildLeaf(files.tree, files.meta, path); err != nil {
			return takenOut{}, err
		}
	}
	saved, err := e.takeSettings(files.saved.meta, session, held.names, ofSaved)
	if err != nil {
		return takenOut{}, err
	}
	taken := takenOut{
		draft: len(saved) != 0 || len(held.kept) != len(record.Held),
		file:  len(unsaved) != 0 || len(filed.kept) != len(files.ops),
	}
	record.Held, files.ops = held.kept, filed.kept
	kept, idle, err := e.dropIdleSources(guard, files.saved, files.meta, files.ops, session)
	if err != nil {
		return takenOut{}, fmt.Errorf("drop emptied entries: %w", err)
	}
	if len(idle) == 0 {
		return taken, nil
	}
	files.ops, taken.file = kept, true
	if record.DropHeld(idle) {
		taken.draft = true
	}
	return taken, nil
}

// takenOperations is one list of operations after a rule was applied to it.
type takenOperations struct {
	kept []config.StructuralOp
	// names are the addresses that the renames and copies which went had made,
	// and that nothing took away afterward.
	names []config.EditPath
}

// takeOperations answers ops without those of session that rule names, and
// without those at a name that one of them made. ops is not changed.
func (e *Editor) takeOperations(ops []config.StructuralOp, session string, rule takeOutRule) (takenOperations, error) {
	take := make([]bool, len(ops))
	for i := range ops {
		if ops[i].SessionKey() != session {
			continue
		}
		var err error
		if take[i], err = rule.operation(&ops[i]); err != nil {
			return takenOperations{}, err
		}
	}
	var result takenOperations
	for i := range ops {
		if !take[i] {
			continue
		}
		if !movesEntry(ops[i]) {
			continue
		}
		if ops[i].OldKey == ops[i].NewKey {
			continue // It made no name.
		}
		name, stands, err := e.takeAlong(ops, i, take)
		if err != nil {
			return takenOperations{}, err
		}
		if !stands {
			continue
		}
		address, err := config.ResolveEditPath(e.schema, name)
		if err != nil {
			return takenOperations{}, err
		}
		result.names = append(result.names, address)
	}
	for i := range ops {
		if take[i] {
			continue
		}
		// A rename gives the member operations typed before it the new name, so
		// one at a name that went can stand in front of the rename.
		if ops[i].SessionKey() == session && isMemberOp(ops[i]) {
			under, err := e.underAny(ops[i].ParentPath, result.names)
			if err != nil {
				return takenOperations{}, err
			}
			if under {
				continue
			}
		}
		result.kept = append(result.kept, ops[i])
	}
	return result, nil
}

// takeAlong marks in take the operations after ops[made], a rename or a copy,
// that act on the entry it made. A marked one that makes a name in turn is
// followed by its own call. It answers where the entry is at the end. stands is
// false when a deletion or a rename took it away: what the session set at the
// name after that is another entry, and stays.
func (e *Editor) takeAlong(ops []config.StructuralOp, made int, take []bool) (name string, stands bool, err error) {
	name = ops[made].DestinationPath(e.schema)
	at, err := config.ResolveEditPath(e.schema, name)
	if err != nil {
		return name, false, err
	}
	for i := made + 1; i < len(ops); i++ {
		if ops[i].SessionKey() != ops[made].SessionKey() {
			continue
		}
		source, err := config.ResolveEditPath(e.schema, ops[i].SourcePath(e.schema))
		if err != nil {
			continue // It names no node, so nothing of this entry.
		}
		if source.HasPrefix(at) {
			take[i] = true
		}
		if !at.HasPrefix(source) {
			continue
		}
		if deletesNode(ops[i]) {
			return name, false, nil
		}
		if ops[i].Type != config.StructuralOpRename {
			continue
		}
		if ops[i].OldKey == ops[i].NewKey {
			continue
		}
		if take[i] {
			return name, false, nil
		}
		// An entry above it was renamed, and that rename stays.
		name, err = config.RebaseEditPath(e.schema, name, ops[i].SourcePath(e.schema), ops[i].DestinationPath(e.schema))
		if err != nil {
			return name, false, err
		}
		if at, err = config.ResolveEditPath(e.schema, name); err != nil {
			return name, false, err
		}
	}
	return name, true, nil
}

// takeSettings removes from meta the settings of session that rule names, and
// those at or under names. It answers their paths.
func (e *Editor) takeSettings(meta *config.MetaTree, session string, names []config.EditPath, rule takeOutRule) ([]config.EditTokens, error) {
	var paths []config.EditTokens
	entries := meta.SessionEntries(e.schema, session)
	for i := range entries {
		take, err := rule.setting(&entries[i])
		if err != nil {
			return nil, err
		}
		if !take {
			if take, err = e.underAny(entries[i].Path, names); err != nil {
				return nil, err
			}
		}
		if !take {
			continue
		}
		e.dropSetting(meta, &entries[i])
		paths = append(paths, entries[i].Path)
	}
	return paths, nil
}

// dropSetting removes one change from meta. The other changes of the leaf keep
// their order, because the last of them is the value that shows.
func (e *Editor) dropSetting(meta *config.MetaTree, dropped *config.SessionEntry) {
	last := len(dropped.Path) - 1
	target := walkMetaReadOnly(meta, e.schema, dropped.Path[:last])
	if target == nil {
		return
	}
	name, session := dropped.Path[last], dropped.Entry.SessionKey()
	changes := slices.Clone(target.GetAllEntries(name))
	target.RemoveEntry(name)
	for i := range changes {
		if changes[i].SessionKey() == session && changes[i].Member == dropped.Entry.Member {
			continue
		}
		target.SetEntry(name, changes[i])
	}
}

// settleDraft stores the draft after changes left its record: its settings are
// computed again from the committed configuration and what is still saved. With
// nothing left that anybody needs, the draft is removed. The caller MUST hold
// guard.
func (e *Editor) settleDraft(guard storage.WriteGuard, saved savedDraft) error {
	saved.dropIdleNotes()
	if saved.idle() {
		if err := e.removeSavedDraft(guard); err != nil {
			return err
		}
		e.draftThere = false // This session's own removal is no news to it.
		return nil
	}
	saved = e.withoutDone(guard, saved)
	committed, err := e.committedAsIs(guard)
	if err != nil {
		return err
	}
	saved.tree, err = e.rebuildDraft(draftRebuild{
		committed: committed, saved: saved, session: e.session.ID, candidate: e.tree,
	})
	if err != nil {
		return err
	}
	// checkDraftChanged tells this session's own write from a colleague's by it.
	guard.SetModifier(e.session.ID)
	return e.writeSavedDraft(guard, saved)
}

// committedAsIs answers the committed configuration, also one with lines that
// this build does not know. Those refuse a save and a commit, and they must not
// keep anybody from discarding.
func (e *Editor) committedAsIs(guard storage.WriteGuard) (*config.Tree, error) {
	data, err := e.readCommitted(guard)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", e.originalPath, err)
	}
	committed, _, err := parseEditingConfig(string(data), e.schema)
	if err != nil {
		return nil, fmt.Errorf("parse config %s: %w", e.originalPath, err)
	}
	return committed, nil
}

// writeDiscard stores what a discard left in files. lines are what a confirmed
// one takes from others (askDiscard). warning says what of that is not finished.
// The caller MUST hold guard.
//
// The draft goes first, with lines in it. From then on the changes that they hold
// are pending for nobody, and a stop leaves them for the next command of their
// owner. When the change file then fails, the operations are still pending there,
// and the same discard finishes it. The files of the others go last.
func (e *Editor) writeDiscard(guard storage.WriteGuard, files *resumeFiles, taken takenOut, lines []config.OverriddenChange) (warning string, err error) {
	if e.dropSpentSettings(files) {
		taken.draft = true
	}
	if len(lines) != 0 {
		record := files.saved.record
		record.Overridden = slices.Concat(record.Overridden, lines)
		taken.draft = true
	}
	if taken.draft {
		if err := e.settleDraft(guard, files.saved); err != nil {
			return "", fmt.Errorf("discard saved changes: %w", e.discardSavedFailure(err))
		}
	}
	if err := e.writeChangeFileRemainder(guard, files.path, files.tree, files.meta, files.ops); err != nil {
		return "", fmt.Errorf("discard remaining changes: %w", err)
	}
	if len(lines) == 0 {
		return "", nil
	}
	return e.takeDiscarded(guard, files, lines), nil
}
