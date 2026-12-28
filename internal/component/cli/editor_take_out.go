// Design: docs/architecture/config/change-file-structural-ops.md -- a discard and a forced commit take changes out of the record.
// Related: editor_commit.go -- DiscardSessionPath and DiscardOtherSession.
// Related: editor_overridden.go -- takes the overridden changes from their owners.
// Related: editor_session_cleanup.go -- a commit takes out what it published.
// Related: editor_draft_rebuild.go -- rebuildDraft computes the draft from what is left.
// Related: editor_commit_joined.go -- dropSpentSettings, the joined lines that a discard ends.
// Related: editor_implicit_create.go -- dropIdleSources, the creations that nothing needs any more.

package cli

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// takeOutRule says which changes of a session go. Both questions are asked of
// the change file and of the draft, because after a write that failed the two
// do not hold the same changes.
type takeOutRule struct {
	operation func(op *config.StructuralOp) (bool, error)
	setting   func(entry *config.SessionEntry) (bool, error)
}

// takenOut says what takeOut and takeOutSession found.
type takenOut struct {
	draft bool // The draft lost something, so it has to be settled (settleDraft).
	file  bool // The change file lost something.
	moved bool // A rename or a copy went.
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
			return config.EditPathHasPrefix(e.schema, entry.Path.String(), prefix)
		},
	}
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
	record := files.saved.record
	record.FollowOwners(files.ops)
	owned := func(op config.StructuralOp) bool { return op.SessionKey() == session }
	moves := func(op config.StructuralOp) bool { return owned(op) && movesEntry(op) }
	taken := takenOut{
		draft: files.saved.meta.HasSession(session),
		file:  files.filed(session),
		moved: slices.ContainsFunc(record.Held, moves) || slices.ContainsFunc(files.ops, moves),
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
	held, err := e.takeOperations(record.Held, session, rule)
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
	saved, err := e.takeSettings(files.saved.meta, session, held.names, rule)
	if err != nil {
		return takenOut{}, err
	}
	taken := takenOut{
		draft: len(saved) != 0 || len(held.kept) != len(record.Held),
		file:  len(unsaved) != 0 || len(filed.kept) != len(files.ops),
		moved: filed.moved || held.moved,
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
	if slices.ContainsFunc(idle, movesEntry) {
		taken.moved = true
	}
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
	moved bool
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
		result.moved = true
		if ops[i].OldKey == ops[i].NewKey {
			continue // It made no name.
		}
		name, stands, err := e.takeAlong(ops, i, take)
		if err != nil {
			return takenOperations{}, err
		}
		if stands {
			result.names = append(result.names, name)
		}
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
func (e *Editor) takeAlong(ops []config.StructuralOp, made int, take []bool) (at config.EditPath, stands bool, err error) {
	name := ops[made].DestinationPath(e.schema)
	at, err = config.ResolveEditPath(e.schema, name)
	if err != nil {
		return at, false, err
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
			return at, false, nil
		}
		if ops[i].Type != config.StructuralOpRename {
			continue
		}
		if ops[i].OldKey == ops[i].NewKey {
			continue
		}
		if take[i] {
			return at, false, nil
		}
		// An entry above it was renamed, and that rename stays.
		name, err = config.RebaseEditPath(e.schema, name, ops[i].SourcePath(e.schema), ops[i].DestinationPath(e.schema))
		if err != nil {
			return at, false, err
		}
		if at, err = config.ResolveEditPath(e.schema, name); err != nil {
			return at, false, err
		}
	}
	return at, true, nil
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
	data, err := e.readCommitted(guard)
	if err != nil {
		return fmt.Errorf("read config %s: %w", e.originalPath, err)
	}
	// Lines that this build does not know refuse a save and a commit. They must
	// not keep anybody from discarding.
	committed, _, err := parseEditingConfig(string(data), e.schema)
	if err != nil {
		return fmt.Errorf("parse config %s: %w", e.originalPath, err)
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

// writeDiscard stores what a discard left in files. The draft goes first: when
// the change file then fails, the operations are still pending there, and the
// same discard finishes it. The caller MUST hold guard.
func (e *Editor) writeDiscard(guard storage.WriteGuard, files *resumeFiles, taken takenOut) error {
	if taken.moved {
		if err := e.readColleagueFiles(guard, files.path); err != nil {
			return err
		}
	}
	if e.dropSpentSettings(files) {
		taken.draft = true
	}
	if taken.draft {
		if err := e.settleDraft(guard, files.saved); err != nil {
			return fmt.Errorf("discard saved changes: %w", discardSavedFailure(err))
		}
	}
	if err := e.writeChangeFileRemainder(guard, files.path, files.tree, files.meta, files.ops); err != nil {
		return fmt.Errorf("discard remaining changes: %w", err)
	}
	return nil
}

// readColleagueFiles reads the change file of every account but the one that
// the file own belongs to, and answers the first failure. A discard of a rename
// or a copy asks it: a colleague can have a change at the name that goes, and a
// file nobody can read does not say.
func (e *Editor) readColleagueFiles(guard storage.WriteGuard, own string) error {
	files, err := guard.List(filepath.Dir(e.originalPath))
	if err != nil {
		return fmt.Errorf("list the changes of other users before a renamed or copied entry is discarded: %w", err)
	}
	user := changeUser(e.originalPath, own)
	for _, path := range e.selectChangeFiles(files) {
		if changeUser(e.originalPath, path) == user {
			continue
		}
		if _, _, _, err := e.readChangeFile(guard, path); err != nil {
			return fmt.Errorf("discard: %w", err)
		}
	}
	return nil
}
