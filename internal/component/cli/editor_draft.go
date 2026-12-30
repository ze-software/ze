// Design: docs/architecture/config/yang-config-design.md — write-through draft protocol
// Overview: editor.go — config editor (calls write-through from SetValue/DeleteValue)
// Detail: editor_walk.go — schema-aware tree/meta walking
// Detail: editor_commit.go — commit, discard and discard session protocol
// Related: editor_session.go — session identity for concurrent editing
// Related: editor_change_base.go — what a recorded change was typed against
// Related: editor_saved_draft.go — the one reader and the one writer of the shared draft
// Related: editor_draft_rebuild.go — computes the content of the draft for a save

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errNewKeyMustDifferFromCurrent = errors.New("new key must differ from current key")

var draftLogger = slogutil.LoggerWithDesc("cli.editor.draft", "Config editor draft persistence")

// ConflictType is a type alias of contract.ConflictType.
type ConflictType = contract.ConflictType

// Conflict kinds use the authoritative contract constants.
const (
	ConflictLive  = contract.ConflictLive
	ConflictStale = contract.ConflictStale
)

// Conflict describes a single conflict detected during commit.
// Conflict is a type alias of contract.Conflict.
type Conflict = contract.Conflict

// CommitResult holds the outcome of a CommitSession attempt.
// CommitResult is a type alias of contract.CommitResult.
type CommitResult = contract.CommitResult

// writeThroughSet implements the write-through protocol for set commands.
// Writes to the per-user change file (not shared draft). The change file
// contains only changed entries (sparse tree), not a full config dump.
// stored is the $9$ text value was decoded from (Editor.decodeSecretValue),
// kept on the change tree and the in-memory tree so both print it back; an
// empty stored records nothing.
func (e *Editor) writeThroughSet(path []string, key, value, stored string) error {
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)
	leafPath := append(slices.Clone(path), key)
	shown, made := e.shownEntries(leafPath), e.entryToMake(leafPath)

	// Validate the path against the schema before mutating anything.
	// Use a temporary tree to check walkOrCreateIn succeeds.
	if _, walkErr := e.walkOrCreateIn(e.probeTree(), path); walkErr != nil {
		return fmt.Errorf("write-through set path: %w", walkErr)
	}

	// Read change file (sparse tree of this user's changes).
	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}

	base, err := e.settingBase(path, key, "", shown, changeMeta, changeOps)
	if err != nil {
		return err
	}
	changeOps, err = e.recordBeforeCreation(guard, changeMeta, changeOps, made)
	if err != nil {
		return err
	}

	committedTree, err := e.readCommittedTree(guard)
	if err != nil {
		return err
	}

	// A whole bracket leaf-list replaces this session's member changes to it.
	var replacedEntry func(config.MetaEntry) bool
	if e.bracketLeafList(path, key) != nil || e.isValueOrArrayLeaf(path, key) {
		value, changeOps, replacedEntry, err = e.replaceSessionMembers(changeMeta, changeOps, committedTree, path, key, value)
		if err != nil {
			return err
		}
	}

	// Apply the set to the change tree.
	changeTarget, err := e.walkOrCreateChange(changeTree, path)
	if err != nil {
		return fmt.Errorf("write-through set change path: %w", err)
	}
	e.storeLeaf(changeTarget, path, key, value)
	keepStoredSecret(changeTarget, key, stored)

	// Build the YANG path for metadata recording.
	metaPath := append(path, key) //nolint:gocritic // intentional new slice

	previous, err := e.openedValue(changeOps, metaPath)
	if err != nil {
		return err
	}

	// Record metadata in change file.
	entry := config.MetaEntry{
		User:     e.session.User,
		Source:   e.session.Origin,
		Time:     e.session.StartTime,
		Previous: previous,
		Value:    value,
	}
	if previous == "" {
		entry.Base = base
	}
	changeMetaTarget := walkOrCreateMeta(changeMeta, e.schema, path)
	changeMetaTarget.SetEntry(key, entry)

	// Serialize and write change file.
	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	// Update in-memory tree directly (base + own changes).
	target, _ := e.walkOrCreateIn(e.tree, path)
	e.storeLeaf(target, path, key, value)
	keepStoredSecret(target, key, stored)
	metaTarget := walkOrCreateMeta(e.meta, e.schema, path)
	if replacedEntry != nil {
		metaTarget.RemoveSessionMemberEntries(key, e.session.ID, replacedEntry)
	}
	metaTarget.SetEntry(key, entry)

	e.dirty.Store(true)
	e.draftSaved = false // New edit after save means unsaved changes
	return nil
}

// writeThroughCreate implements the write-through protocol for creating empty list entries.
// It ensures the path exists in both the change file and in-memory tree without setting any leaf.
func (e *Editor) writeThroughCreate(path []string) error {
	if walkPath(e.tree, e.schema, path) != nil {
		return nil // Existing entries have no creation intent to record.
	}
	canonical, err := config.CanonicalEditPath(e.schema, path)
	if err != nil {
		return fmt.Errorf("write-through create address: %w", err)
	}
	path = canonical
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)
	shown, made := e.shownEntries(path), e.entryToMake(append(slices.Clone(path), ""))

	// Validate the path against the schema.
	if _, walkErr := e.walkOrCreateIn(e.probeTree(), path); walkErr != nil {
		if _, refused := valueRefusal(walkErr); refused {
			return walkErr
		}
		return fmt.Errorf("write-through create path: %w", walkErr)
	}

	// Read change file.
	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}

	base, err := e.changeBase(path, shown, changeMeta, changeOps)
	if err != nil {
		return err
	}
	changeOps, err = e.recordBeforeCreation(guard, changeMeta, changeOps, made)
	if err != nil {
		return err
	}

	// Create the path in the change tree (no leaf set).
	if _, walkErr := e.walkOrCreateChange(changeTree, path); walkErr != nil {
		return fmt.Errorf("write-through create change path: %w", walkErr)
	}
	// A tree path alone has no session owner. SaveDraft and commit replay only
	// metadata and structural operations, so a leafless entry needs its own
	// creation intent even though the set writer can already preserve it.
	changeOps = append(changeOps, config.StructuralOp{
		Type:       config.StructuralOpCreateEntry,
		User:       e.session.User,
		Source:     e.session.Origin,
		Time:       e.session.StartTime,
		ParentPath: path[:len(path)-1],
		ListName:   path[len(path)-1],
		Base:       base,
	})

	// Serialize and write change file.
	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	// Update in-memory tree.
	if _, walkErr := e.walkOrCreateIn(e.tree, path); walkErr != nil {
		return fmt.Errorf("write-through create in-memory: %w", walkErr)
	}

	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// writeThroughDelete implements the write-through protocol for delete commands.
// Writes to the per-user change file (not shared draft).
func (e *Editor) writeThroughDelete(path []string, key string) error {
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)

	// Verify path exists in in-memory tree before mutating.
	target := walkPath(e.tree, e.schema, path)
	if target == nil {
		return errPathNotFound
	}

	// Read change file.
	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}

	metaPath := append(path, key) //nolint:gocritic // intentional new slice
	// Only its error counts here: no edit is recorded over a committed config
	// that does not read or parse.
	if _, err := e.readCommittedTree(guard); err != nil {
		return err
	}
	previous, err := e.openedValue(changeOps, metaPath)
	if err != nil {
		return err
	}
	base, err := e.settingBase(path, key, "", e.shownEntries(metaPath), changeMeta, changeOps)
	if err != nil {
		return err
	}

	// Create the parent path in the change tree so the serializer can navigate
	// to the metadata node. The leaf itself is NOT set (it's a delete), and a
	// value this session set earlier goes: left in the change tree, it would
	// be written as a set beside the delete and replayed in its place.
	changeTarget, walkErr := e.walkOrCreateChange(changeTree, path)
	if walkErr != nil {
		return fmt.Errorf("write-through delete change path: %w", walkErr)
	}
	changeTarget.Delete(key)
	// A whole delete supersedes this session's earlier member edits.
	// Leaving them beside it can replay an addition after the delete.
	changeOps = dropSessionMemberOps(changeOps, e.session.ID, path, key, func(config.StructuralOp) bool { return true })

	// Record delete metadata in change file. The serializer emits "delete" lines
	// for metadata entries without corresponding tree values.
	entry := config.MetaEntry{
		User:     e.session.User,
		Source:   e.session.Origin,
		Time:     e.session.StartTime,
		Previous: previous,
	}
	if previous == "" {
		entry.Base = base
	}
	changeMetaTarget := walkOrCreateMeta(changeMeta, e.schema, path)
	changeMetaTarget.RemoveSessionEntry(key, e.session.ID)
	changeMetaTarget.SetEntry(key, entry)

	// Serialize and write change file.
	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	// Update in-memory tree.
	target.Delete(key)
	metaTarget := walkOrCreateMeta(e.meta, e.schema, path)
	metaTarget.RemoveSessionEntry(key, e.session.ID)
	metaTarget.SetEntry(key, entry)

	e.dirty.Store(true)
	e.draftSaved = false // New edit after save means unsaved changes
	return nil
}

// writeThroughRename records a structural rename in the per-user change file
// and immediately rebases any pending subtree edits onto the new key. A source
// only `set` created gets its creation record first (recordImplicitCreation).
func (e *Editor) writeThroughRename(parentPath []string, listName, oldKey, newKey string) error {
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)

	if oldKey == newKey {
		return errNewKeyMustDifferFromCurrent
	}

	working := e.tree.Clone()
	var validateTarget *config.Tree
	if len(parentPath) == 0 {
		validateTarget = working
	} else {
		validateTarget = walkPath(working, e.schema, parentPath)
	}
	if validateTarget == nil {
		return errPathNotFound
	}
	if err := validateTarget.RenameListEntry(listName, oldKey, newKey); err != nil {
		return err
	}

	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}
	proposedOp := config.StructuralOp{
		Type:       config.StructuralOpRename,
		User:       e.session.User,
		Source:     e.session.Origin,
		Time:       e.session.StartTime,
		ParentPath: parentPath,
		ListName:   listName,
		OldKey:     oldKey,
		NewKey:     newKey,
	}
	saved, savedKnown := e.readSavedDraftForEdit(guard)
	// This also refuses a rename of an entry in which another session of the
	// same account has a setting, saved or not. The moves of whole entries below
	// therefore take only settings of this session along.
	if err := e.validateRenameLiveConflict(guard, saved.meta, proposedOp.PendingChange(e.schema)); err != nil {
		return err
	}
	changeOps, err = e.recordNamedCreations(guard, changeMeta, changeOps, proposedOp)
	if err != nil {
		return fmt.Errorf("rename source creation: %w", err)
	}

	var changeTarget *config.Tree
	if len(parentPath) == 0 {
		changeTarget = changeTree
	} else {
		changeTarget = walkPath(changeTree, e.schema, parentPath)
	}
	if changeTarget != nil {
		if err := renameTreeListEntry(changeTarget, listName, oldKey, newKey); err != nil {
			return err
		}
	}

	changeMetaTarget := walkMetaReadOnly(changeMeta, e.schema, parentPath)
	if changeMetaTarget != nil {
		if err := changeMetaTarget.RenameListEntry(listName, oldKey, newKey); err != nil {
			return err
		}
	}

	changeOps = append(changeOps, proposedOp)
	// A saved rename stays as it is. When nobody can tell which are saved, they
	// all stay: two renames say what the joined one would.
	if savedKnown {
		changeOps = config.CoalesceRenameOps(changeOps, saved.record.Held)
	}
	if err := rebaseSessionMemberOps(e.schema, changeOps, proposedOp); err != nil {
		return err
	}

	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	var target *config.Tree
	if len(parentPath) == 0 {
		target = e.tree
	} else {
		target = walkPath(e.tree, e.schema, parentPath)
	}
	if target == nil {
		return errPathNotFound
	}
	if err := target.RenameListEntry(listName, oldKey, newKey); err != nil {
		return err
	}

	metaTarget := walkMetaReadOnly(e.meta, e.schema, parentPath)
	if metaTarget != nil {
		if err := metaTarget.RenameListEntry(listName, oldKey, newKey); err != nil {
			return err
		}
	}

	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// writeThroughCopy records a list-entry copy as one copy-entry structural op
// in the per-user change file and copies the entry in the in-memory tree. The
// copy is proved on a clone first, so a missing source or an existing
// destination refuses before anything is written.
//
// The commit applies the copy-entry op to the committed source before this
// session's leaf edits, so a source only `set` created gets its creation record
// first (recordImplicitCreation). Snapshot the source's session-owned edits from the
// working metadata, which includes both saved and unsaved edits, into the
// destination's change-file intent.
func (e *Editor) writeThroughCopy(parentPath []string, listName, sourceKey, targetKey string) error {
	probe := walkPath(e.tree.Clone(), e.schema, parentPath)
	if probe == nil {
		return errPathNotFound
	}
	if err := probe.CopyListEntry(listName, sourceKey, targetKey); err != nil {
		return err
	}

	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)

	op := config.StructuralOp{
		Type:       config.StructuralOpCopyEntry,
		User:       e.session.User,
		Source:     e.session.Origin,
		Time:       e.session.StartTime,
		ParentPath: parentPath,
		ListName:   listName,
		OldKey:     sourceKey,
		NewKey:     targetKey,
	}
	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}
	changeOps, err = e.recordNamedCreations(guard, changeMeta, changeOps, op)
	if err != nil {
		return fmt.Errorf("copy source creation: %w", err)
	}
	// Only its error counts here, as in writeThroughDelete.
	if _, err := e.readCommittedTree(guard); err != nil {
		return err
	}
	opened, err := e.openedText()
	if err != nil {
		return err
	}
	// The copied entry is new, so a copied change can be typed only against
	// the entries around it.
	destination, err := structuralEntryTokens(e.schema, op, targetKey)
	if err != nil {
		return err
	}
	base, err := e.changeBase(destination, e.shownEntries(destination), changeMeta, changeOps)
	if err != nil {
		return err
	}
	copied, err := e.copyPendingListEntry(changeTree, changeMeta, opened.tree, changeOps, op, base)
	if err != nil {
		return err
	}
	copiedMembers, err := copySessionMemberOps(e.schema, changeOps, op, base)
	if err != nil {
		return err
	}
	changeOps = append(changeOps, op)
	changeOps = append(changeOps, copiedMembers...)
	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	if err := applyStructuralOps(e.tree, e.schema, []config.StructuralOp{op}); err != nil {
		return fmt.Errorf("write-through apply: %w", err)
	}
	for _, entry := range copied {
		parent := walkOrCreateMeta(e.meta, e.schema, entry.Path[:len(entry.Path)-1])
		parent.SetEntry(entry.Path[len(entry.Path)-1], entry.Entry)
	}
	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// copyPendingListEntry snapshots only this session's source edits. Saved edits
// live in e.meta rather than the change file, and an unrelated owner's metadata
// must not acquire a second address merely because this session made a copy.
// A copied edit has no previous value, because opened, the committed text behind
// the view (openedText), holds nothing at the destination. The exception is a
// destination that ops, the operations recorded before the copy, deleted or
// renamed away: opened still holds it, and that value is the one the commit
// check compares with. Where there is none, base takes its place, never the base
// of the source.
func (e *Editor) copyPendingListEntry(tree *config.Tree, meta *config.MetaTree, opened *config.Tree, ops []config.StructuralOp, op config.StructuralOp, base config.ChangeBase) ([]config.SessionEntry, error) {
	source, err := structuralEntryTokens(e.schema, op, op.OldKey)
	if err != nil {
		return nil, err
	}
	destination, err := structuralEntryTokens(e.schema, op, op.NewKey)
	if err != nil {
		return nil, err
	}
	reused := op
	reused.OldKey = op.NewKey
	vacated := !e.recordedOpsProduce(opened, ops, reused, destination.String())
	var copied []config.SessionEntry
	for _, entry := range e.meta.SessionEntriesOrdered(e.schema, e.session.ID, e.tree) {
		path, err := config.RebaseEditTokens(e.schema, entry.Path, source, destination)
		if err != nil {
			return nil, err
		}
		if slices.Equal(path, entry.Path) {
			continue
		}
		entry.Path = path
		entry.Entry.Previous = ""
		if vacated {
			original, err := committedPathOf(e.schema, ops, path)
			if err != nil {
				return nil, err
			}
			entry.Entry.Previous = getValueAtPath(opened, e.schema, original)
		}
		entry.Entry.Base = config.ChangeBase{}
		if entry.Entry.Previous == "" {
			entry.Entry.Base = base
		}
		parentPath := path[:len(path)-1]
		leaf := path[len(path)-1]
		if _, err := e.walkOrCreateIn(tree, parentPath); err != nil {
			return nil, err
		}
		if err := e.applySessionEntryToTree(tree, parentPath, leaf, entry.Entry); err != nil {
			return nil, err
		}
		walkOrCreateMeta(meta, e.schema, parentPath).SetEntry(leaf, entry.Entry)
		copied = append(copied, entry)
	}
	return copied, nil
}

// writeThroughToggle records a leaf or path deactivate/activate as one
// structural op. The caller MUST have checked the current state (path found,
// not already in the asked state), so the sentinel errors stay the caller's.
func (e *Editor) writeThroughToggle(opType config.StructuralOpType, parentPath []string, name string) error {
	return e.writeThroughStructuralOp(config.StructuralOp{
		Type:       opType,
		ParentPath: parentPath,
		ListName:   name,
	})
}

// writeThroughPathToggle records a container or list-entry deactivate or
// activate. The root is not a node an operator can toggle, so an empty path
// is refused rather than indexed.
func (e *Editor) writeThroughPathToggle(opType config.StructuralOpType, path []string) error {
	if len(path) == 0 {
		return fmt.Errorf("%w: the root cannot be deactivated or activated", ErrPathNotFound)
	}
	return e.writeThroughToggle(opType, path[:len(path)-1], path[len(path)-1])
}

// writeThroughStructuralOp stamps op with the session identity, appends it to
// the per-user change file under the store lock, and then applies it to the
// in-memory tree through the same applyStructuralOps that SaveDraft and the
// commit use, so what the operator sees is what the commit will apply.
func (e *Editor) writeThroughStructuralOp(op config.StructuralOp) error {
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)

	op.User = e.session.User
	op.Source = e.session.Origin
	op.Time = e.session.StartTime

	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}
	changeOps = append(changeOps, op)
	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	if err := applyStructuralOps(e.tree, e.schema, []config.StructuralOp{op}); err != nil {
		return fmt.Errorf("write-through apply: %w", err)
	}
	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// openChangeFile answers the session's change file, parsed. During a load it
// answers the load's staged copy, read and parsed once; the step edits it in
// place and records it with writeChangeFile.
func (e *Editor) openChangeFile(guard storage.WriteGuard, changePath string) (*config.Tree, *config.MetaTree, []config.StructuralOp, error) {
	if e.loadStage != nil {
		return e.loadStage.changeFile(e, changePath)
	}
	return e.readChangeFile(guard, changePath)
}

// writeChangeFile serializes and writes the change file a write-through step
// edited. During a load it records the edit in the stage instead, and the load
// writes the file once (loadStage.flush).
func (e *Editor) writeChangeFile(guard storage.WriteGuard, changePath string, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) error {
	e.markBaseline(meta)
	if e.loadStage != nil {
		return e.loadStage.record(changePath, tree, meta, ops)
	}
	output, err := changeFileText(tree, meta, ops, e.schema, changeEditFix)
	if err != nil {
		return err
	}
	if err := guard.WriteFile(changePath, output, 0o600); err != nil {
		return fmt.Errorf("write-through write: %w", err)
	}
	return nil
}

// readChangeFile restores a per-user candidate, deferring leaf-value checks
// until validation so an edit can correct a refused value. Syntax, paths and
// list keys remain checked.
// A change file that does not exist holds no pending change, so it answers
// empty collections. Any other read failure, and a file that does not parse,
// is an error naming the file: the file holds the user's pending changes, so
// reading it as empty would let a commit answer success with nothing applied
// and let the next edit overwrite it. The file is left in place. A file that
// does not parse wraps errChangeFileUnparsable, so a discard of everything can
// still clear it.
func (e *Editor) readChangeFile(guard storage.WriteGuard, changePath string) (*config.Tree, *config.MetaTree, []config.StructuralOp, error) {
	data, err := guard.ReadFile(changePath)
	if errors.Is(err, fs.ErrNotExist) {
		return config.NewTree(), config.NewMetaTree(), nil, nil
	}
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read change file %s: %w", changePath, err)
	}
	tree, meta, ops, err := config.ParseCandidateChangeFile(string(data), e.schema)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("change file %s %w: %w. To drop them, that user runs discard all", changePath, errChangeFileUnparsable, newUnreadText(data, err))
	}
	return tree, meta, ops, nil
}

// errChangeFileUnparsable marks a change file that was read but does not
// parse. Every edit and commit refuses it. A discard of everything is the
// operator's documented way out (docs/guide/web-interface.md, "Corrupt change
// files"): it keeps only what other sessions of the account saved (savedChanges).
var errChangeFileUnparsable = errors.New("does not parse, pending changes kept in it")

// SaveDraft adds this session's changes to the shared draft. It moves the
// session's leaves out of the per-user change file, and gives the draft a copy
// of its structural operations, which stay in the change file until
// publication. The content of the draft is then computed again from the
// committed configuration and everything saved (rebuildDraft), so a save never
// applies a change over a tree that has it. Every other session's changes stay
// in the change file.
func (e *Editor) SaveDraft() error {
	if e.session == nil {
		return errNoSessionSet
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("save lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock

	state, err := e.settle(guard)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}
	if state == noteRunning {
		return refuseWhileCommitRuns("")
	}

	// Read the change file.
	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.readChangeFile(guard, changePath)
	if err != nil {
		return err
	}

	// Replay MUST follow the candidate's recorded list order, including entries
	// created implicitly by set, whose change file has no create-entry op.
	myEntries := changeMeta.SessionEntriesOrdered(e.schema, e.session.ID, e.tree)
	myOps := filterStructuralOps(changeOps, e.session.ID)
	if len(myEntries) == 0 && len(myOps) == 0 {
		return nil // Nothing to save.
	}

	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}
	saved = e.withoutDone(guard, saved)
	committed, err := e.readCommittedTree(guard)
	//nolint:errorlint // Only sessionLinesRefusal, which says all of it, comes unwrapped. A wrapped one is of a value, and needs the words below.
	if refusal, ok := err.(*opererr.Error); ok {
		return refusal
	}
	if err != nil {
		return fmt.Errorf("save: %w, so there is no base to save onto; fix the file, then save again", err)
	}
	saved.record.FollowOwners(changeOps)
	e.dropMeantSettings(saved, saved.record.NewOperations(e.session.ID, changeOps))
	if err := e.saveOperations(saved, changeOps, e.session.ID); err != nil {
		return fmt.Errorf("save: %w", err)
	}
	for _, entry := range myEntries {
		e.saveLeaf(saved.meta, entry)
	}
	baseline := changeMeta.Baseline(e.session.ID)
	saved.record.SetBaseline(e.sessionOwner(), baseline)

	content := draftRebuild{committed: committed, saved: saved, session: e.session.ID, candidate: e.tree}
	rebuilt, err := e.rebuildDraft(content)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}
	// A save answers for its own changes only: another session's saved mistake
	// is refused when that session commits.
	content.alone, content.unfinished = true, true
	own, err := e.rebuildDraft(content)
	if err != nil {
		return fmt.Errorf("save check: %w", err)
	}

	candidate := config.Serialize(own, e.schema)
	if e.preCommitValidate == nil {
		// The candidate reader defers leaf constraints so an edit can repair
		// them. A caller with no semantic validator still owes the ordinary
		// parser's refusal before a save consumes the per-user change file.
		if _, err := config.NewParser(e.schema).Parse(candidate); err != nil {
			return fmt.Errorf("validation: %w", err)
		}
	}
	if e.preCommitValidate != nil {
		if err := e.preCommitValidate(candidate); err != nil {
			return fmt.Errorf("validation: %w", err)
		}
	}

	if err := e.consumeSessionChangeEntries(changeTree, changeMeta); err != nil {
		return fmt.Errorf("save retain other sessions: %w", err)
	}
	// Only publication and a discard end what the changes were made over.
	changeMeta.SetBaseline(e.sessionOwner(), baseline)
	// Write draft, tagging the modifier so CheckDraftChanged can identify the author.
	guard.SetModifier(e.session.ID)
	saved.tree = rebuilt
	if err := e.writeSavedDraft(guard, saved); err != nil {
		return fmt.Errorf("save: %w", err)
	}

	// A failure here leaves the leaves in both files. The next save finds the
	// operations held, and each leaf replaces itself, so it changes nothing.
	if err := e.writeChangeFileRemainder(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return fmt.Errorf("save remaining changes: %w", err)
	}

	// CLI editors show the materialized shared draft. An isolated editor keeps
	// its live candidate; both retain complete metadata for conflict checks.
	shown := saved
	if !e.viewScope.isolatesSession() {
		shown = e.withOtherLogins(committed, saved, changeTree, changeMeta, changeOps)
	}
	e.tree = e.viewScope.draftTree(e.tree, shown.tree)
	e.meta = shown.meta
	e.shownHeld = slices.Clone(shown.record.Held)
	e.workingContent = e.WorkingContent()
	e.sawDraft(true, time.Now())
	e.draftSaved = true
	return nil
}

// withOtherLogins answers saved, the draft as SaveDraft wrote it, with what the
// other logins of the account have not saved. tree, meta and ops are the change
// file the save left, which holds nothing unsaved of this session. saved is not
// changed. The save is done by now, so changes that cannot be shown refuse
// nothing: the view is saved without them, and SaveNotice tells the operator.
func (e *Editor) withOtherLogins(committed *config.Tree, saved savedDraft, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) savedDraft {
	e.loginsUnshown = nil // Of an earlier save: that login can have saved or discarded since.
	other := slices.ContainsFunc(ops, func(op config.StructuralOp) bool { return op.SessionKey() != e.session.ID })
	if !other && len(meta.AllSessions()) == 0 {
		return saved
	}
	shown := saved.clone()
	err := e.addUnsaved(&shown, tree, meta, ops, e.session.ID)
	if err == nil {
		shown.tree, err = e.rebuildDraft(draftRebuild{
			committed: committed, saved: shown, session: e.session.ID, candidate: e.tree,
		})
	}
	if err != nil {
		e.loginsUnshown = err
		return saved
	}
	return shown
}

// sawDraft records which saved draft the view shows, for checkDraftChanged. at
// is when that draft was written, or when it was read.
func (e *Editor) sawDraft(present bool, at time.Time) {
	e.draftThere = present
	if present {
		e.draftMtime = at
	}
}

func renameTreeListEntry(target *config.Tree, listName, oldKey, newKey string) error {
	entries := target.GetList(listName)
	if entries == nil || entries[oldKey] == nil {
		return nil
	}
	return target.RenameListEntry(listName, oldKey, newKey)
}

// deletionParentAbsent judges a deletion whose parent the tree does not hold.
// What it removes is then already absent, which is its whole effect: a session
// that created an entry's parent, deleted the entry and kept the parent replays
// the deletion before its assignments rebuild that parent. Strict replay still
// refuses a parent the schema cannot address, since such a record names
// nothing a commit could ever remove.
func deletionParentAbsent(schema *config.Schema, op config.StructuralOp) error {
	if _, err := config.CanonicalEditPath(schema, op.ParentPath); err != nil {
		return fmt.Errorf("path not found: %s: %w", op.ParentPath, err)
	}
	return nil
}

func filterStructuralOps(ops []config.StructuralOp, sessionID string) []config.StructuralOp {
	if sessionID == "" {
		return append([]config.StructuralOp(nil), ops...)
	}
	filtered := make([]config.StructuralOp, 0, len(ops))
	for i := range ops {
		if ops[i].SessionKey() == sessionID {
			filtered = append(filtered, ops[i])
		}
	}
	return filtered
}

// applyStructuralOps applies ops to tree in order and stops at the first that
// does not fit. A caller that only follows entries on a tree of its own passes
// one op at a time and goes on after an error, which leaves that op without
// effect.
func applyStructuralOps(tree *config.Tree, schema *config.Schema, ops []config.StructuralOp) error {
	for i := range ops {
		parentPath := ops[i].ParentPath
		switch ops[i].Type {
		case config.StructuralOpCreateEntry:
			path, err := config.ParseEditPath(ops[i].SourcePath(schema))
			if err != nil {
				return err
			}
			if _, err := walkOrCreateTree(tree, schema, path); err != nil {
				return err
			}
		case config.StructuralOpRename:
			target := walkPath(tree, schema, parentPath)
			if target == nil {
				return fmt.Errorf("path not found: %s", ops[i].ParentPath)
			}
			if err := target.RenameListEntry(ops[i].ListName, ops[i].OldKey, ops[i].NewKey); err != nil {
				return err
			}
		case config.StructuralOpDeleteEntry:
			target := walkPath(tree, schema, parentPath)
			if target == nil {
				if err := deletionParentAbsent(schema, ops[i]); err != nil {
					return err
				}
				continue
			}
			target.RemoveListEntry(ops[i].ListName, ops[i].OldKey)
		case config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
			target := walkPath(tree, schema, parentPath)
			if target == nil {
				if err := deletionParentAbsent(schema, ops[i]); err != nil {
					return err
				}
				continue
			}
			if ops[i].Type == config.StructuralOpDeleteList {
				target.DeleteList(ops[i].ListName)
			} else {
				target.DeleteContainer(ops[i].ListName)
			}
		case config.StructuralOpInsertMember, config.StructuralOpDeactivateMember, config.StructuralOpActivateMember:
			if err := applyMemberOp(tree, schema, ops[i]); err != nil {
				return err
			}
		case config.StructuralOpCopyEntry:
			target := walkPath(tree, schema, parentPath)
			if target == nil {
				return fmt.Errorf("path not found: %s", ops[i].ParentPath)
			}
			if err := target.CopyListEntry(ops[i].ListName, ops[i].OldKey, ops[i].NewKey); err != nil {
				return err
			}
		case config.StructuralOpInsertEntry:
			target := walkPath(tree, schema, parentPath)
			if target == nil {
				return fmt.Errorf("path not found: %s", ops[i].ParentPath)
			}
			if err := target.InsertListEntry(ops[i].ListName, ops[i].OldKey, ops[i].Position, ops[i].NewKey); err != nil {
				return err
			}
		case config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
			config.StructuralOpDeactivatePath, config.StructuralOpActivatePath:
			if err := applyToggleOp(tree, schema, ops[i]); err != nil {
				return err
			}
		case "":
			return fmt.Errorf("unsupported structural op %q", ops[i].Type)
		default:
			panic("BUG: invalid structural operation")
		}
	}
	return nil
}

// applyStructuralOpsAroundEntries applies a session's structural ops, and its
// entries through applyEntries, to tree in the one order that lets each find
// what it names. Every op goes first, as a rename or a delete reshapes the
// paths the entries name, except a member op memberOpWaitsForEntries holds
// back, and every later member op on the same list: those are applied after
// the entries, in recorded order. An activation of a genuinely new target
// also waits for its assignment, keeping subsequent activations in order.
// The committed text behind the view, and those that typed says its settings
// were made over, distinguish that creation from another operator's removal of
// a previously committed ancestor, which remains a strict refusal
// (activationBaselines). typed is nil when the changes carry no marks, and in
// the pre-scan, which the commit follows with its own run.
// The entries that this makes then get the order the operator saw
// (orderMadeEntries), because the ops ran before the settings whatever was typed
// first. A move is no part of that: entryOrder gives the lists that hold one their
// order.
// Every operation is checked strictly. A draft and a view are computed by
// rebuildDraft instead, which leaves out what does not fit.
//
// check, when not nil, sees each op against the tree it is about to apply to,
// and an op it answers false for is skipped. The commit pre-scan
// (memberOpConflicts) replays the commit's order on a copy through it.
func (e *Editor) applyStructuralOpsAroundEntries(tree *config.Tree, ops []config.StructuralOp, typed *typedChanges, applyEntries func() error, check func(*config.Tree, config.StructuralOp) bool) error {
	plan, err := creationReplayPlan(e.schema, ops, filledIn(e.schema, tree))
	if err != nil {
		return err
	}
	order, err := newEntryOrder(e.schema, tree, ops)
	if err != nil {
		return err
	}
	committed := map[*config.Tree]bool{}
	noteEntries(tree, committed)
	if err := e.applyPlanAroundEntries(tree, plan.ops, typed, applyEntries, check); err != nil {
		return err
	}
	if err := e.orderMadeEntries(tree, committed, order); err != nil {
		return err
	}
	if err := e.placeMoved(tree, order); err != nil {
		return err
	}
	return e.runWaitingMoves(tree, order, func(op *config.StructuralOp, err error) error {
		return &unfitOperation{op: *op, cause: fmt.Errorf("apply structural ops: %w", err)}
	})
}

// applyPlanAroundEntries runs the planned ops of applyStructuralOpsAroundEntries.
func (e *Editor) applyPlanAroundEntries(tree *config.Tree, ops []config.StructuralOp, typed *typedChanges, applyEntries func() error, check func(*config.Tree, config.StructuralOp) bool) error {
	apply := func(op config.StructuralOp) error {
		if check != nil && !check(tree, op) {
			return nil
		}
		if err := applyStructuralOps(tree, e.schema, []config.StructuralOp{op}); err != nil {
			return &unfitOperation{op: op, cause: fmt.Errorf("apply structural ops: %w", err)}
		}
		return nil
	}
	var held []config.StructuralOp
	heldLists := map[string]bool{}
	heldActivations := map[string]bool{}
	baselines := e.activationBaselines(ops, typed)
	for i := range ops {
		// Once one member op on a list waits, every later one on that list
		// waits too, so the list's ops keep the order the operator typed.
		targetAddress := ops[i].ParentPath.String() + "\x00" + ops[i].ListName
		if isMemberOp(ops[i]) && heldLists[targetAddress] {
			held = append(held, ops[i])
			continue
		}
		if memberOpWaitsForEntries(tree, e.schema, ops[i]) {
			heldLists[targetAddress] = true
			held = append(held, ops[i])
			continue
		}
		if target, activation := activationTargetPath(ops[i]); activation {
			if heldActivations[targetAddress] {
				held = append(held, ops[i])
				continue
			}
			if walkPath(tree, e.schema, target) == nil {
				created, err := baselines.targetIsNew(tree, target, i)
				if err != nil {
					return err
				}
				if created {
					heldActivations[targetAddress] = true
					held = append(held, ops[i])
					continue
				}
			}
		}
		if err := apply(ops[i]); err != nil {
			return err
		}
	}
	if err := applyEntries(); err != nil {
		return err
	}
	for i := range held {
		if err := apply(held[i]); err != nil {
			return err
		}
	}
	return nil
}

// activationTargetPath names the tree node an activation needs before it can
// apply. A leaf marker needs its parent; a path marker needs that path itself.
func activationTargetPath(op config.StructuralOp) ([]string, bool) {
	//exhaustive:ignore
	switch op.Type {
	case config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf:
		return op.ParentPath, true
	case config.StructuralOpDeactivatePath, config.StructuralOpActivatePath:
		return append(slices.Clip(op.ParentPath), op.ListName), true
	}
	return nil, false
}

// activationTargetWasNew judges the first missing semantic ancestor through the
// same navigator as the editor. A node present in the original committed view
// MUST NOT be recreated after a concurrent removal. A node absent there may
// wait for an assignment; the strict apply after entries still refuses it if
// no assignment materializes it. List addresses are consumed as complete keys.
func activationTargetWasNew(tree, original *config.Tree, schema *config.Schema, path []string) bool {
	current, before := tree, original
	var parent schemaGetter = schema
	for index := 0; index < len(path); {
		name := path[index]
		node := parent.Get(name)
		if node == nil {
			return false
		}
		navigable, next, step := walkSchemaNode(node, current, name, path, index)
		if !navigable {
			return false
		}
		_, previous, _ := walkSchemaNode(node, before, name, path, index)
		if next == nil {
			return previous == nil
		}
		if previous == nil {
			return true
		}
		nested, ok := node.(schemaGetter)
		if !ok {
			return false
		}
		parent, current, before = nested, next, previous
		index += step
	}
	return false
}

// memberOpWaitsForEntries reports whether a member op must wait for the
// session's entries. A deactivate or an activate waits when its member is not
// in tree yet: one of the session's own entries adds it (`set address [ a b ]`,
// then `deactivate address b`). It cannot wait for every entry, as a member
// the session deactivated and then deleted must be deactivated before the
// delete entry removes it. An insert waits when its member is already in tree,
// where it would do nothing now: the member is there only until the session's
// delete entry removes it (`delete address a`, then `insert address a before
// b`), and after the entries the insert puts it back where the operator asked.
// A positional insert also waits when its reference is not in tree yet. Any
// other op falls through this predicate; activation has a separate check.
func memberOpWaitsForEntries(tree *config.Tree, schema *config.Schema, op config.StructuralOp) bool {
	// Only the three member ops can name a member an entry adds.
	//exhaustive:ignore
	switch op.Type {
	case config.StructuralOpDeactivateMember, config.StructuralOpActivateMember:
		target := walkPath(tree, schema, op.ParentPath)
		if target == nil {
			return true
		}
		present, _ := target.MultiValueMemberState(op.ListName, op.NewKey)
		return !present
	case config.StructuralOpInsertMember:
		target := walkPath(tree, schema, op.ParentPath)
		if target == nil {
			return true
		}
		if present, _ := target.MultiValueMemberState(op.ListName, op.NewKey); present {
			return true
		}
		if op.Position != config.InsertBefore && op.Position != config.InsertAfter {
			return false
		}
		present, _ := target.MultiValueMemberState(op.ListName, op.OldKey)
		return !present
	}
	return false
}

// applyToggleOp applies one leaf or path deactivate/activate op. The desired
// state already reached is success, as for the member toggles: a second session
// asking for the same state changes nothing. A path that does not resolve is an
// error, which refuses a commit and leaves the op out of a draft.
func applyToggleOp(tree *config.Tree, schema *config.Schema, op config.StructuralOp) error {
	parentPath := op.ParentPath
	if op.Type == config.StructuralOpDeactivateLeaf || op.Type == config.StructuralOpActivateLeaf {
		target := walkPath(tree, schema, parentPath)
		if target == nil {
			return fmt.Errorf("%w: %s", ErrPathNotFound, op.ParentPath)
		}
		if op.Type == config.StructuralOpDeactivateLeaf {
			target.SetLeafInactive(op.ListName, true)
		} else {
			target.ClearLeafInactive(op.ListName)
		}
		return nil
	}
	path := append(slices.Clip(parentPath), op.ListName)
	target := walkPath(tree, schema, path)
	if target == nil {
		return fmt.Errorf("%w: %s", ErrPathNotFound, op.SourcePath(schema))
	}
	inactive := op.Type == config.StructuralOpDeactivatePath
	target.SetInactive(inactive)
	// A value alias can coexist with the presence block. The saved path
	// operation MUST cover both just as the direct activation does.
	if parent := presenceFlagParent(tree, schema, path); parent != nil {
		parent.SetLeafInactive(op.ListName, inactive)
	}
	return nil
}

// applyMemberOp applies one leaf-list member structural op. Desired state
// already reached (member present for insert, already inactive for
// deactivate, already active for activate) is treated as success, so two
// sessions that ask for the same state do not fail the apply.
func applyMemberOp(tree *config.Tree, schema *config.Schema, op config.StructuralOp) error {
	parentPath := op.ParentPath
	target := walkPath(tree, schema, parentPath)
	if target == nil {
		return fmt.Errorf("path not found: %s", op.ParentPath)
	}

	present, inactive := target.MultiValueMemberState(op.ListName, op.NewKey)
	switch op.Type {
	case config.StructuralOpInsertMember:
		if present {
			return nil
		}
		return target.InsertMultiValue(op.ListName, op.NewKey, op.Position, op.OldKey)
	case config.StructuralOpDeactivateMember:
		if present && inactive {
			return nil
		}
		if !present {
			return fmt.Errorf("%q not found in %s", op.NewKey, op.ListName)
		}
		return target.DeactivateMultiValue(op.ListName, op.NewKey)
	case config.StructuralOpActivateMember:
		if present && !inactive {
			return nil
		}
		if !present {
			return fmt.Errorf("%q not found in %s", op.NewKey, op.ListName)
		}
		return target.ActivateMultiValue(op.ListName, op.NewKey)
	case "", config.StructuralOpRename, config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList,
		config.StructuralOpCreateEntry, config.StructuralOpCopyEntry, config.StructuralOpInsertEntry,
		config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
		config.StructuralOpDeactivatePath, config.StructuralOpActivatePath:
		return nil
	default:
		panic("BUG: invalid structural member operation")
	}
}

// applyStructuralOpsToMeta moves and removes, in the metadata of the committed
// configuration, what a commit moves and removes in its tree. A rename whose
// new name is there without the old one is done already. meta MUST NOT be nil.
func applyStructuralOpsToMeta(meta *config.MetaTree, schema *config.Schema, ops []config.StructuralOp) error {
	plan, err := planCreations(schema, ops, nil)
	if err != nil {
		return err
	}
	nextCreated := 0
	for i := range ops {
		if nextCreated < len(plan.createdRenames) && plan.createdRenames[nextCreated].index == i {
			if err := rebaseCreatedMetadata(meta, schema, ops[i]); err != nil {
				return err
			}
			nextCreated++
			continue
		}
		parentPath := ops[i].ParentPath
		switch ops[i].Type {
		case config.StructuralOpRename:
			target := walkMetaReadOnly(meta, schema, parentPath)
			if target == nil {
				continue
			}
			if err := target.RenameListEntry(ops[i].ListName, ops[i].OldKey, ops[i].NewKey); err != nil {
				if renameMetaAlreadyApplied(target, ops[i].ListName, ops[i].OldKey, ops[i].NewKey) {
					continue
				}
				return err
			}
		case config.StructuralOpDeleteEntry:
			target := walkMetaReadOnly(meta, schema, parentPath)
			if target == nil {
				continue
			}
			target.DeleteMetaListEntry(ops[i].ListName, ops[i].OldKey)
		case config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
			target := walkMetaReadOnly(meta, schema, parentPath)
			if target == nil {
				continue
			}
			target.DeleteMetaContainer(ops[i].ListName)
		case config.StructuralOpInsertMember, config.StructuralOpDeactivateMember, config.StructuralOpActivateMember,
			config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
			config.StructuralOpDeactivatePath, config.StructuralOpActivatePath:
			// Member ops reorder or toggle values inside one leaf, and the
			// leaf and path toggles set a marker; the metadata tree
			// structure is unaffected.
			continue
		case config.StructuralOpCreateEntry, config.StructuralOpCopyEntry:
			// Creation and copy carry no leaf metadata: the structural op is
			// the attributed change, retained in the per-user change file.
			continue
		case config.StructuralOpInsertEntry:
			continue // The metadata tree holds no order.
		case "":
			return fmt.Errorf("unsupported structural op %q", ops[i].Type)
		default:
			panic("BUG: invalid structural metadata operation")
		}
	}
	return nil
}

func renameMetaAlreadyApplied(target *config.MetaTree, listName, oldKey, newKey string) bool {
	listMeta := target.GetContainer(listName)
	if listMeta == nil {
		return false
	}
	if listMeta.GetListEntry(oldKey) != nil {
		return false
	}
	return listMeta.GetListEntry(newKey) != nil
}

// LoadDraft shows what is saved, with what this account has not saved yet
// (showPending). It answers false when nothing was ever saved, and when the
// view cannot be computed: the view then stays as it is, and DraftNotice says
// why.
func (e *Editor) LoadDraft() bool {
	draftPath := DraftPath(e.originalPath)
	// The time comes before the read: a save between the two is then reported
	// by the next checkDraftChanged, never missed.
	stored, statErr := e.store.Stat(draftPath)
	e.sawDraft(statErr == nil, stored.ModTime)
	shown, err := e.showSavedDraft(false)
	e.draftProblem = err
	if err != nil {
		draftLogger.Warn("saved draft not loaded; the session shows the configuration without it",
			"code", diagnostic.CodeDoctorStoreIntegrity, "path", draftPath, "error", err)
		return false
	}
	if !shown {
		return false
	}
	e.treeValid = true
	e.draftSaved = true
	return true
}

// detectConflicts scans pending changes from other sessions and reports live overlaps.
func (e *Editor) detectConflicts() ([]Conflict, error) {
	overlaps, err := e.liveOverlaps()
	if err != nil {
		return nil, err
	}
	return overlapConflicts(overlaps), nil
}

// liveOverlap is one LIVE conflict together with the two pending changes that
// cause it: that of this session, and the other session's, which a forced
// commit discards (AC-32).
type liveOverlap struct {
	conflict Conflict
	mine     config.PendingChange
	other    config.PendingChange
}

// liveOverlaps pairs each of this session's pending changes with every other
// session's pending change it conflicts with, as this editor last saw them. A
// commit reads the stored files instead (commitQuestions).
func (e *Editor) liveOverlaps() ([]liveOverlap, error) {
	if e.session == nil || e.meta == nil {
		return nil, nil
	}
	myChanges := e.PendingChanges(e.session.ID)
	if len(myChanges) == 0 {
		return nil, nil
	}

	others := slices.DeleteFunc(e.PendingChanges(""), func(change config.PendingChange) bool {
		return change.SessionID == "" || change.SessionID == e.session.ID
	})
	var ops []config.StructuralOp
	if e.store != nil {
		// Without the file, as in pendingChanges, what is in memory counts alone.
		if _, stored, err := e.readChangeFileContent(e.store, ChangePath(e.originalPath, e.session.User)); err == nil {
			ops = filterStructuralOps(stored, e.session.ID)
		}
	}
	return overlapsBetween(e.schema, myChanges, ops, others)
}

// overlapsBetween pairs each change of mine with every change of others that it
// conflicts with, one session of others after the other. A deletion whose entry
// mine set again meets nothing in that entry (setAgain). ops is the operations
// among mine, in the order typed.
func overlapsBetween(schema *config.Schema, mine []config.PendingChange, ops []config.StructuralOp, others []config.PendingChange) ([]liveOverlap, error) {
	setAgain := setAgain{schema: schema, mine: mine, ops: ops, known: make(map[string]bool)}
	sessions := make([]string, 0, len(others))
	for i := range others {
		sessions = append(sessions, others[i].SessionID)
	}
	slices.Sort(sessions)

	var overlaps []liveOverlap
	for _, session := range slices.Compact(sessions) {
		for _, own := range mine {
			for _, other := range others {
				if other.SessionID != session {
					continue
				}
				conflict, err := pendingChangesConflict(schema, own, other)
				if err != nil {
					return nil, fmt.Errorf("compare pending owner %s: %w", session, err)
				}
				if !conflict {
					continue
				}
				again, err := setAgain.around(own, other)
				if err != nil {
					return nil, fmt.Errorf("compare pending owner %s: %w", session, err)
				}
				if again {
					continue
				}
				path, err := conflictPath(schema, own, other)
				if err != nil {
					return nil, err
				}
				overlaps = append(overlaps, liveOverlap{
					conflict: Conflict{
						Path:       path,
						Type:       ConflictLive,
						MyValue:    pendingConflictValue(schema, own),
						OtherValue: pendingConflictValue(schema, other),
						OtherUser:  sessionUser(session),
					},
					mine:  own,
					other: other,
				})
			}
		}
	}
	return overlaps, nil
}

// overlapConflicts is the conflict report of a set of live overlaps.
func overlapConflicts(overlaps []liveOverlap) []Conflict {
	if len(overlaps) == 0 {
		return nil
	}
	conflicts := make([]Conflict, 0, len(overlaps))
	for i := range overlaps {
		conflicts = append(conflicts, overlaps[i].conflict)
	}
	return conflicts
}

func pendingChangesConflict(schema *config.Schema, a, b config.PendingChange) (bool, error) {
	if entryCreation(a) || entryCreation(b) {
		return creationChangesConflict(schema, a, b)
	}
	if !isEntryMove(a.Kind) && !isEntryMove(b.Kind) {
		if a.Path != b.Path {
			below, err := belowDeletion(schema, a, b)
			if err != nil {
				return false, err
			}
			if below {
				return true, nil
			}
			return belowDeletion(schema, b, a)
		}
		if a.Member != "" || b.Member != "" {
			if a.Member != "" && b.Member != "" {
				// Different members are independent; the same member conflicts
				// only when one session sets it and the other deletes it.
				return a.Member == b.Member && a.Value != b.Value, nil
			}
			return true, nil // A member operation contests a whole-leaf edit.
		}
		if a.Kind == config.PendingChangeInsert && togglesNode(b.Kind) {
			return false, nil // Its place and its state are apart.
		}
		if b.Kind == config.PendingChangeInsert && togglesNode(a.Kind) {
			return false, nil
		}
		return a.Kind != b.Kind || a.Value != b.Value, nil
	}
	if a.Kind == config.PendingChangeInsert {
		return insertMeetsEntryMove(schema, a, b)
	}
	if b.Kind == config.PendingChangeInsert {
		return insertMeetsEntryMove(schema, b, a)
	}
	for _, aPath := range a.ConflictPaths() {
		for _, bPath := range b.ConflictPaths() {
			overlaps, err := pathOverlaps(schema, aPath, bPath)
			if err != nil {
				return false, err
			}
			if overlaps {
				return true, nil
			}
		}
	}
	return false, nil
}

func togglesNode(kind config.PendingChangeKind) bool {
	return kind == config.PendingChangeDeactivate || kind == config.PendingChangeActivate
}

// insertMeetsEntryMove reports whether insert, the move of a list entry, and move, a
// rename or a copy, cannot both have their effect. A place is in no copy, so a copy
// of the moved entry itself is the same wherever that stands. The order inside the
// source is in the copy, so a move in there meets it. What is renamed or copied
// inside the moved entry goes along with it.
func insertMeetsEntryMove(schema *config.Schema, insert, move config.PendingChange) (bool, error) {
	placed, err := config.ResolveEditPath(schema, insert.Path)
	if err != nil {
		return false, err
	}
	source, err := config.ResolveEditPath(schema, move.OldPath)
	if err != nil {
		return false, err
	}
	destination, err := config.ResolveEditPath(schema, move.NewPath)
	if err != nil {
		return false, err
	}
	if placed.HasPrefix(destination) {
		return true, nil
	}
	if move.Kind == config.PendingChangeCopy && placed.Equal(source) {
		return false, nil
	}
	return placed.HasPrefix(source), nil
}

// belowDeletion reports whether change is about something inside the node that
// deletion removes. The node itself is not inside.
func belowDeletion(schema *config.Schema, deletion, change config.PendingChange) (bool, error) {
	if deletion.Kind != config.PendingChangeDelete {
		return false, nil
	}
	if deletion.Member != "" {
		return false, nil
	}
	node, unaddressable := config.ResolveEditPath(schema, deletion.Path)
	// refuse-by-default: guards pendingChangesConflict -- an earlier build could record a deletion that names no node, and it removes nothing (refuseUnaddressable)
	if unaddressable != nil {
		return false, nil //nolint:nilerr // It removes nothing, so nothing is inside it.
	}
	path, err := config.ResolveEditPath(schema, change.Path)
	if err != nil {
		return false, err
	}
	if path.Equal(node) {
		return false, nil
	}
	return path.HasPrefix(node), nil
}

// validateRenameLiveConflict refuses a rename that meets a pending change of
// another session, saved in the draft or not. draftMeta MUST be the ownership
// of the shared draft as read under guard.
func (e *Editor) validateRenameLiveConflict(guard storage.WriteGuard, draftMeta *config.MetaTree, proposed config.PendingChange) error {
	if e.session == nil {
		return nil
	}
	seen := make(map[string]bool)
	for _, other := range e.pendingChanges(guard, "") {
		if other.SessionID == "" || other.SessionID == e.session.ID {
			continue
		}
		seen[pendingChangeKey(other)] = true
		conflict, err := pendingChangesConflict(e.schema, proposed, other)
		if err != nil {
			return fmt.Errorf("compare pending owner %s: %w", other.SessionID, err)
		}
		if !conflict {
			continue
		}
		path, err := conflictPath(e.schema, proposed, other)
		if err != nil {
			return err
		}
		return fmt.Errorf("pending change conflict with %s at %s", other.SessionID, path)
	}

	for _, sid := range draftMeta.AllSessions() {
		if sid == e.session.ID {
			continue
		}
		for _, entry := range draftMeta.SessionEntries(e.schema, sid) {
			other := config.PendingChangeFromSessionEntry(entry)
			if seen[pendingChangeKey(other)] {
				continue
			}
			conflict, err := pendingChangesConflict(e.schema, proposed, other)
			if err != nil {
				return fmt.Errorf("compare pending owner %s: %w", other.SessionID, err)
			}
			if !conflict {
				continue
			}
			path, err := conflictPath(e.schema, proposed, other)
			if err != nil {
				return err
			}
			return fmt.Errorf("pending change conflict with %s at %s", sid, path)
		}
	}
	return nil
}

func conflictPath(schema *config.Schema, a, b config.PendingChange) (string, error) {
	for _, aPath := range a.ConflictPaths() {
		for _, bPath := range b.ConflictPaths() {
			overlaps, err := pathOverlaps(schema, aPath, bPath)
			if err != nil {
				return "", err
			}
			if overlaps {
				if len(aPath) >= len(bPath) {
					return aPath, nil
				}
				return bPath, nil
			}
		}
	}
	if a.Path != "" {
		return a.Path, nil
	}
	return a.NewPath, nil
}

// pendingConflictValue answers the text a conflict report may publish for one
// side of the overlap. Both sides read it, so the value another user typed
// reaches this operator's terminal through OtherValue, and the schema is what
// keeps a credential out of both.
func pendingConflictValue(schema *config.Schema, change config.PendingChange) string {
	if isEntryMove(change.Kind) {
		return change.Summary(schema)
	}
	if change.Kind == config.PendingChangeInsert {
		return change.Summary(schema) // Its value is a place, which is no value of a leaf.
	}
	path, err := config.ParseEditPath(change.Path)
	if err != nil {
		return "invalid pending-change path: " + err.Error()
	}
	return config.DisplayValueAtPath(schema, path, change.Value)
}

// isEntryMove reports whether a pending change takes a list entry from one
// path to another (rename, copy), so it conflicts by path overlap on both.
func isEntryMove(kind config.PendingChangeKind) bool {
	return kind == config.PendingChangeRename || kind == config.PendingChangeCopy
}

func pathOverlaps(schema *config.Schema, a, b string) (bool, error) {
	if a == "" || b == "" {
		return a == b, nil
	}
	first, err := config.ResolveEditPath(schema, a)
	if err != nil {
		return false, err
	}
	second, err := config.ResolveEditPath(schema, b)
	if err != nil {
		return false, err
	}
	return first.HasPrefix(second) || second.HasPrefix(first), nil
}

// readCommittedTree reads and parses config.conf under lock.
// Re-reads each time to capture external commits between write-through calls.
// A load holds the lock for all its steps, so no commit lands between them,
// and it reads the file once (loadStage.committedTree).
// A committed config that does not read or parse is an error (see
// readCommittedTreeFrom).
func (e *Editor) readCommittedTree(guard storage.WriteGuard) (*config.Tree, error) {
	if e.loadStage != nil {
		return e.loadStage.committedTree(e)
	}
	return e.readCommittedTreeFrom(guard)
}

// readCommittedTreeFrom reads and parses the committed config through guard.
// A config that does not read or parse is an error, never an empty answer:
// an open session editor always has a committed config (NewEditorWithStorage
// refuses one that does not read or parse), so no caller may take its absence
// as a config that holds nothing. Doing so would record an edit over a config
// nobody can read, or judge a committed member absent. The one exception asked for it:
// NewIsolatedCreatingEditor reads a config that does not exist as empty.
func (e *Editor) readCommittedTreeFrom(guard storage.WriteGuard) (*config.Tree, error) {
	data, err := e.readCommitted(guard)
	if err != nil {
		return nil, fmt.Errorf("read committed config %s: %w", e.originalPath, err)
	}
	tree, _, err := parseConfigWithFormat(string(data), e.schema)
	if err != nil {
		if refusal := e.sessionLinesRefusal(string(data)); refusal != nil {
			return nil, refusal
		}
		return nil, fmt.Errorf("parse committed config %s: %w", e.originalPath, err)
	}
	return tree, nil
}

// checkDraftChanged checks if the draft file has been modified by another session.
// Uses Storage.Stat for both filesystem (OS mtime) and blob (tracked mtime).
// Returns true if the draft mtime is newer than the last known mtime.
// On a change it also rebuilds the view (showPending). The notification is empty
// when this session wrote the draft itself.
func (e *Editor) checkDraftChanged() (changed bool, notification string) {
	if e.session == nil {
		return false, ""
	}

	// A forced commit by another user discarded some of this user's changes
	// (AC-32), or a resume replaced some: say so before anything else, once.
	if notice := e.TakeDiscardNotice(); notice != "" {
		return true, StatusLine(notice)
	}

	draftPath := DraftPath(e.originalPath)
	meta, err := e.store.Stat(draftPath)
	if errors.Is(err, fs.ErrNotExist) {
		if !e.draftThere {
			return false, ""
		}
		// The last saved change was discarded or committed.
		e.sawDraft(false, time.Time{})
		unreadable := IsUnreadableDraft(e.draftProblem)
		changed, notification = e.showChangedDraft(true, "")
		if unreadable && e.draftProblem == nil {
			return changed, draftRemovedNotice
		}
		return changed, notification
	}
	if err != nil || meta.ModTime.IsZero() {
		return false, ""
	}

	if e.draftThere && !meta.ModTime.After(e.draftMtime) {
		return false, ""
	}

	e.sawDraft(true, meta.ModTime)

	changed, notification = e.showChangedDraft(false, meta.ModifiedBy)
	if meta.ModifiedBy != e.session.ID {
		return changed, notification
	}
	if e.draftProblem != nil {
		return changed, notification
	}
	// The commit of this session wrote it for the others, and then showed the
	// configuration alone. What they saved is on the screen again, and is no news.
	return changed, ""
}

// draftRemovedNotice is for a session that is open while another one removes a
// draft that nobody could read. Its saved settings are gone too.
const draftRemovedNotice = "The saved draft could not be read, and another session removed it. Settings that you had saved are gone: set them again"

// showChangedDraft shows what is saved now beside what this account has not
// saved, and answers the notice for the operator. removed says that no draft is
// left. author is the session that wrote the draft, when the storage knows it. A
// failure leaves the view as it is, and the operator is told once.
func (e *Editor) showChangedDraft(removed bool, author string) (changed bool, notification string) {
	shown, err := e.showSavedDraft(removed)
	e.draftProblem = err
	if err != nil {
		return true, draftProblemStatus(err)
	}
	if !shown {
		return false, "" // Removed since the Stat, so the next look reports it.
	}

	var tb textbuf.Buffer
	tb.Str("Draft updated by another session")
	if author != "" {
		tb.Str(" (").Str(author).Byte(')')
	}
	return true, tb.String()
}

// parseConfigWithFormat reads config content using format auto-detection.
// Returns the tree and any existing metadata (nil for hierarchical format).
func parseConfigWithFormat(content string, schema *config.Schema) (*config.Tree, *config.MetaTree, error) {
	format := config.DetectFormat(content)

	switch format {
	case config.FormatSetMeta:
		return config.NewSetParser(schema).ParseWithMeta(content)
	case config.FormatSet:
		tree, err := config.NewSetParser(schema).Parse(content)
		return tree, config.NewMetaTree(), err
	case config.FormatHierarchical:
		tree, err := config.NewParser(schema).Parse(content)
		return tree, config.NewMetaTree(), err
	default:
		panic("BUG: invalid detected config format")
	}
}

// parseConfigLenient retries parsing with unknown fields skipped.
// Used when strict parsing fails so the editor can still show a tree view.
func parseConfigLenient(content string, schema *config.Schema) (*config.Tree, *config.MetaTree, error) {
	tree, meta, _, err := parseSkippingUnknown(content, schema)
	return tree, meta, err
}

// parseSkippingUnknown is parseConfigLenient, also answering each field it
// skipped. Only the set formats skip one: the hierarchical parser refuses it.
func parseSkippingUnknown(content string, schema *config.Schema) (*config.Tree, *config.MetaTree, []*config.LineError, error) {
	format := config.DetectFormat(content)

	switch format {
	case config.FormatSetMeta:
		sp := config.NewSetParser(schema)
		sp.SetPreMigration(true)
		tree, meta, err := sp.ParseWithMeta(content)
		return tree, meta, sp.UnknownFields(), err
	case config.FormatSet:
		sp := config.NewSetParser(schema)
		sp.SetPreMigration(true)
		tree, err := sp.Parse(content)
		return tree, config.NewMetaTree(), sp.UnknownFields(), err
	case config.FormatHierarchical:
		tree, err := config.NewParser(schema).Parse(content)
		return tree, config.NewMetaTree(), nil, err
	default:
		panic("BUG: invalid detected config format")
	}
}
