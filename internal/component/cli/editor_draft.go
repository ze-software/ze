// Design: docs/architecture/config/yang-config-design.md — write-through draft protocol
// Overview: editor.go — config editor (calls write-through from SetValue/DeleteValue)
// Detail: editor_walk.go — schema-aware tree/meta walking
// Detail: editor_commit.go — commit, discard and discard session protocol
// Related: editor_session.go — session identity for concurrent editing
// Related: editor_change_base.go — what a recorded change was typed against

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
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
		return fmt.Errorf("write-through lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)
	shown := e.shownEntries(append(slices.Clone(path), key))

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

	// Read committed value for Previous field, at the path the session's
	// renames started from: the commit check (entryStaleConflicts) reads the
	// committed value there, and the two must name one path.
	previous := ""
	if committedTree != nil {
		original, err := committedPathOf(e.schema, changeOps, metaPath)
		if err != nil {
			return err
		}
		previous = getValueAtPath(committedTree, e.schema, original)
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
		return fmt.Errorf("write-through lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)
	shown := e.shownEntries(path)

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
		return fmt.Errorf("write-through lock: %w", err)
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

	// Read committed value for Previous field, at the path the session's
	// renames started from, as writeThroughSet does.
	metaPath := append(path, key) //nolint:gocritic // intentional new slice
	committedTree, err := e.readCommittedTree(guard)
	if err != nil {
		return err
	}
	original, err := committedPathOf(e.schema, changeOps, metaPath)
	if err != nil {
		return err
	}
	previous := getValueAtPath(committedTree, e.schema, original)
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
		return fmt.Errorf("write-through lock: %w", err)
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
	if err := e.validateRenameLiveConflict(guard, proposedOp.PendingChange(e.schema)); err != nil {
		return err
	}
	changeOps, err = e.recordImplicitCreation(guard, changeMeta, changeOps, proposedOp)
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
	changeOps = config.CoalesceRenameOps(changeOps, nil)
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
		return fmt.Errorf("write-through lock: %w", err)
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
	changeOps, err = e.recordImplicitCreation(guard, changeMeta, changeOps, op)
	if err != nil {
		return fmt.Errorf("copy source creation: %w", err)
	}
	committed, err := e.readCommittedTree(guard)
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
	copied, err := e.copyPendingListEntry(changeTree, changeMeta, committed, changeOps, op, base)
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

	if err := applyStructuralOps(e.tree, e.schema, []config.StructuralOp{op}, false); err != nil {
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
// A copied edit has no previous value, because the committed configuration holds
// nothing at the destination. The exception is a destination that ops, the
// operations recorded before the copy, deleted or renamed away: committed still
// holds it, and that value is the one the commit check compares with. Where
// there is none, base takes its place, never the base of the source.
func (e *Editor) copyPendingListEntry(tree *config.Tree, meta *config.MetaTree, committed *config.Tree, ops []config.StructuralOp, op config.StructuralOp, base config.ChangeBase) ([]config.SessionEntry, error) {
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
	vacated := !e.recordedOpsProduce(committed, ops, reused, destination.String())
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
			entry.Entry.Previous = getValueAtPath(committed, e.schema, original)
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
		return fmt.Errorf("write-through lock: %w", err)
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

	if err := applyStructuralOps(e.tree, e.schema, []config.StructuralOp{op}, false); err != nil {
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
	output := config.SerializeChangeFile(tree, meta, ops, e.schema)
	if err := guard.WriteFile(changePath, []byte(output), 0o600); err != nil {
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
// still remove it.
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
		return nil, nil, nil, fmt.Errorf("change file %s %w: %w", changePath, errChangeFileUnparsable, err)
	}
	return tree, meta, ops, nil
}

// errChangeFileUnparsable marks a change file that was read but does not
// parse. Every edit and commit refuses it; a discard of everything removes it,
// because that discard is the operator's documented way out
// (docs/guide/web-interface.md, "Corrupt change files").
var errChangeFileUnparsable = errors.New("does not parse, pending changes kept in it")

// SaveDraft applies changes from the per-user change file to config.conf.draft.
// It consumes only this session's leaf entries. Structural ops, the leaf
// entries one of its deletions would remove again (assignmentsUnderDelete), and
// every other session's intent stay in the per-user change file until
// publication.
func (e *Editor) SaveDraft() error {
	if e.session == nil {
		return errNoSessionSet
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("save lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock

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

	// Read base (draft if exists, else committed).
	draftPath := DraftPath(e.originalPath)
	baseTree, baseMeta, err := e.readDraftOrConfig(guard, draftPath)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}

	underDelete, err := e.assignmentsUnderDelete(myOps)
	if err != nil {
		return fmt.Errorf("save find assignments under a delete: %w", err)
	}
	replay, err := e.prepareDraftReplay(guard, baseTree, baseMeta, myOps, myEntries)
	if err != nil {
		return fmt.Errorf("save prepare replay: %w", err)
	}
	if len(replay.entries) != 0 {
		myEntries = append(replay.entries, myEntries...)
	}
	// Apply changes to base, the member ops a new member waits for after them.
	applyEntries := func() error {
		for _, se := range myEntries {
			pathParts := se.Path
			if len(pathParts) == 0 {
				continue
			}
			leafName := pathParts[len(pathParts)-1]
			parentPath := pathParts[:len(pathParts)-1]

			// The parent goes into the draft even when the entry deletes its
			// last leaf, or one the committed tree no longer holds: the
			// serializer writes the entry's line at its parent, and without the
			// parent the draft would lose the entry.
			if _, err := e.walkOrCreateIn(baseTree, parentPath); err != nil {
				return fmt.Errorf("save apply %s: %w", se.Path, err)
			}
			if err := e.applySessionEntryToTree(baseTree, parentPath, leafName, se.Entry); err != nil {
				return fmt.Errorf("save apply %s: %w", se.Path, err)
			}

			// Record metadata in draft.
			metaTarget := walkOrCreateMeta(baseMeta, e.schema, parentPath)
			// An earlier save may still name members that this whole
			// replacement superseded in the session's change file.
			if se.Entry.Member == "" && e.isValueOrArrayLeaf(parentPath, leafName) {
				metaTarget.RemoveSessionEntry(leafName, e.session.ID)
			}
			metaTarget.SetEntry(leafName, se.Entry)
		}
		return nil
	}
	if err := e.applyReplayOpsAroundEntries(baseTree, replay.ops, applyEntries, true, nil); err != nil {
		return fmt.Errorf("save %w", err)
	}
	if slices.ContainsFunc(myOps, func(op config.StructuralOp) bool { return op.Type == config.StructuralOpRename }) {
		if _, err := e.pruneCreationMaterializations(guard, changePath, changeOps, changeOps, changeMeta, baseTree, baseMeta); err != nil {
			return fmt.Errorf("save prune superseded creations: %w", err)
		}
	}
	if err := e.positionCreatedEntries(baseTree, replay.positions); err != nil {
		return fmt.Errorf("save position creations: %w", err)
	}

	candidate := config.Serialize(baseTree, e.schema)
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

	if err := e.retainUnderDelete(changeTree, changeMeta, baseTree, baseMeta, underDelete); err != nil {
		return fmt.Errorf("save retain assignments under a delete: %w", err)
	}
	// Write draft, tagging the modifier so CheckDraftChanged can identify the author.
	if err := e.consumeChangeEntriesOf(changeTree, changeMeta, e.session.ID, underDelete); err != nil {
		return fmt.Errorf("save retain other sessions: %w", err)
	}
	guard.SetModifier(e.session.ID)
	draftOutput := config.SerializeSetWithMeta(baseTree, baseMeta, e.schema)
	if err := guard.WriteFile(draftPath, []byte(draftOutput), 0o600); err != nil {
		return fmt.Errorf("save write draft: %w", err)
	}

	if err := e.writeChangeFileRemainder(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return fmt.Errorf("save remaining changes: %w", err)
	}

	// CLI editors show the materialized shared draft. An isolated editor keeps
	// its live candidate; both retain complete metadata for conflict checks.
	e.tree = e.viewScope.draftTree(e.tree, baseTree)
	e.meta = baseMeta
	e.workingContent = e.WorkingContent()
	e.draftMtime = time.Now()
	e.draftSaved = true
	return nil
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
func deletionParentAbsent(schema *config.Schema, op config.StructuralOp, allowAlreadyApplied bool) error {
	if allowAlreadyApplied {
		return nil
	}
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

func applyStructuralOps(tree *config.Tree, schema *config.Schema, ops []config.StructuralOp, allowAlreadyApplied bool) error {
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
				if allowAlreadyApplied && renameAlreadyApplied(target, ops[i].ListName, ops[i].OldKey, ops[i].NewKey) {
					continue
				}
				return err
			}
		case config.StructuralOpDeleteEntry:
			target := walkPath(tree, schema, parentPath)
			if target == nil {
				if err := deletionParentAbsent(schema, ops[i], allowAlreadyApplied); err != nil {
					return err
				}
				continue
			}
			target.RemoveListEntry(ops[i].ListName, ops[i].OldKey)
		case config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
			target := walkPath(tree, schema, parentPath)
			if target == nil {
				if err := deletionParentAbsent(schema, ops[i], allowAlreadyApplied); err != nil {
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
			if err := applyMemberOp(tree, schema, ops[i], allowAlreadyApplied); err != nil {
				return err
			}
		case config.StructuralOpCopyEntry:
			target := walkPath(tree, schema, parentPath)
			if target == nil {
				return fmt.Errorf("path not found: %s", ops[i].ParentPath)
			}
			if err := target.CopyListEntry(ops[i].ListName, ops[i].OldKey, ops[i].NewKey); err != nil {
				if allowAlreadyApplied && copyAlreadyApplied(target, ops[i].ListName, ops[i].OldKey, ops[i].NewKey) {
					continue
				}
				return err
			}
		case config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
			config.StructuralOpDeactivatePath, config.StructuralOpActivatePath:
			if err := applyToggleOp(tree, schema, ops[i], allowAlreadyApplied); err != nil {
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
// The original committed view, with the session's own deletions and moves
// applied, distinguishes that creation from another operator's removal of a
// previously committed ancestor, which remains a strict refusal.
// Committed replay uses strict operation checks; materialized drafts use the
// prepared-plan helper below with their own replay policy.
//
// check, when not nil, sees each op against the tree it is about to apply to,
// and an op it answers false for is skipped. The commit pre-scan
// (memberOpConflicts) replays the commit's order on a copy through it.
func (e *Editor) applyStructuralOpsAroundEntries(tree *config.Tree, ops []config.StructuralOp, applyEntries func() error, check func(*config.Tree, config.StructuralOp) bool) error {
	plan, err := creationReplayPlan(e.schema, ops)
	if err != nil {
		return err
	}
	if err := e.applyReplayOpsAroundEntries(tree, plan.ops, applyEntries, false, check); err != nil {
		return err
	}
	return e.positionCreatedEntries(tree, plan.positions)
}

// applyReplayOpsAroundEntries executes an already prepared plan. Committed
// replay and materialized-draft replay share this ordering, not their inputs.
func (e *Editor) applyReplayOpsAroundEntries(tree *config.Tree, ops []config.StructuralOp, applyEntries func() error, allowAlreadyApplied bool, check func(*config.Tree, config.StructuralOp) bool) error {
	apply := func(op config.StructuralOp) error {
		if check != nil && !check(tree, op) {
			return nil
		}
		if err := applyStructuralOps(tree, e.schema, []config.StructuralOp{op}, allowAlreadyApplied); err != nil {
			return fmt.Errorf("apply structural ops: %w", err)
		}
		return nil
	}
	var held []config.StructuralOp
	heldLists := map[string]bool{}
	heldActivations := map[string]bool{}
	var original *config.Tree
	followed := 0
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
				if original == nil {
					var err error
					original, _, err = parseConfigWithFormat(e.originalContent, e.schema)
					if err != nil {
						return fmt.Errorf("read activation baseline: %w", err)
					}
				}
				// What the session itself removed is no concurrent removal, so
				// the baseline follows its own deletions and moves.
				for ; followed < i; followed++ {
					if !deletesNode(ops[followed]) && !movesEntry(ops[followed]) {
						continue
					}
					if err := applyStructuralOps(original, e.schema, ops[followed:followed+1], true); err != nil {
						continue // It found nothing to act on, so the baseline stays.
					}
				}
				if activationTargetWasNew(tree, original, e.schema, target) {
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

// copyAlreadyApplied reports whether a replayed copy finds both entries in
// place, which is what a draft replay over its own earlier save looks like.
func copyAlreadyApplied(target *config.Tree, listName, sourceKey, targetKey string) bool {
	entries := target.GetList(listName)
	if entries == nil {
		return false
	}
	if entries[sourceKey] == nil {
		return false
	}
	return entries[targetKey] != nil
}

// applyToggleOp applies one leaf or path deactivate/activate op. The desired
// state already reached is success, as for the member toggles: a draft replay
// or a second session asking for the same state changes nothing. A path that
// no longer resolves is an error at commit and skipped on replay.
func applyToggleOp(tree *config.Tree, schema *config.Schema, op config.StructuralOp, allowAlreadyApplied bool) error {
	parentPath := op.ParentPath
	if op.Type == config.StructuralOpDeactivateLeaf || op.Type == config.StructuralOpActivateLeaf {
		target := walkPath(tree, schema, parentPath)
		if target == nil {
			if allowAlreadyApplied {
				return nil
			}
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
		if allowAlreadyApplied {
			return nil
		}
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
// deactivate, already active for activate) is treated as success so draft
// replays and concurrent idempotent sessions do not fail the apply.
func applyMemberOp(tree *config.Tree, schema *config.Schema, op config.StructuralOp, allowAlreadyApplied bool) error {
	parentPath := op.ParentPath
	target := walkPath(tree, schema, parentPath)
	if target == nil {
		if allowAlreadyApplied {
			return nil
		}
		return fmt.Errorf("path not found: %s", op.ParentPath)
	}

	present, inactive := target.MultiValueMemberState(op.ListName, op.NewKey)
	switch op.Type {
	case config.StructuralOpInsertMember:
		if present {
			return nil
		}
		if allowAlreadyApplied &&
			(op.Position == config.InsertBefore || op.Position == config.InsertAfter) {
			// Replay onto a base whose reference member was removed
			// concurrently: keep the member by appending so the draft never
			// loses data. The commit pre-scan (memberOpConflicts) surfaces
			// the lost position to the user as a stale conflict. A
			// deactivated reference still holds its place in the list, so
			// the insert goes beside it, as in the view.
			if refPresent, _ := target.MultiValueMemberState(op.ListName, op.OldKey); !refPresent {
				return target.InsertMultiValue(op.ListName, op.NewKey, config.InsertLast, "")
			}
		}
		return target.InsertMultiValue(op.ListName, op.NewKey, op.Position, op.OldKey)
	case config.StructuralOpDeactivateMember:
		if present && inactive {
			return nil
		}
		if !present {
			if allowAlreadyApplied {
				return nil
			}
			return fmt.Errorf("%q not found in %s", op.NewKey, op.ListName)
		}
		return target.DeactivateMultiValue(op.ListName, op.NewKey)
	case config.StructuralOpActivateMember:
		if present && !inactive {
			return nil
		}
		if !present {
			if allowAlreadyApplied {
				return nil
			}
			return fmt.Errorf("%q not found in %s", op.NewKey, op.ListName)
		}
		return target.ActivateMultiValue(op.ListName, op.NewKey)
	case "", config.StructuralOpRename, config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList,
		config.StructuralOpCreateEntry, config.StructuralOpCopyEntry, config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
		config.StructuralOpDeactivatePath, config.StructuralOpActivatePath:
		return nil
	default:
		panic("BUG: invalid structural member operation")
	}
}

func applyStructuralOpsToMeta(meta *config.MetaTree, schema *config.Schema, ops []config.StructuralOp, allowAlreadyApplied bool, order *config.Tree) ([]config.SessionEntry, error) {
	if meta == nil {
		return nil, nil
	}
	plan, err := planCreations(schema, ops)
	if err != nil {
		return nil, err
	}
	var movedSessions map[string]bool
	nextCreated := 0
	for i := range ops {
		if nextCreated < len(plan.createdRenames) && plan.createdRenames[nextCreated].index == i {
			if err := rebaseCreatedMetadata(meta, schema, ops[i]); err != nil {
				return nil, err
			}
			if movedSessions == nil {
				movedSessions = make(map[string]bool)
			}
			movedSessions[ops[i].SessionKey()] = true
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
				if allowAlreadyApplied && renameMetaAlreadyApplied(target, ops[i].ListName, ops[i].OldKey, ops[i].NewKey) {
					continue
				}
				return nil, err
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
		case "":
			return nil, fmt.Errorf("unsupported structural op %q", ops[i].Type)
		default:
			panic("BUG: invalid structural metadata operation")
		}
	}
	var moved []config.SessionEntry
	for sessionID := range movedSessions {
		moved = append(moved, meta.SessionEntriesOrdered(schema, sessionID, order)...)
	}
	return moved, nil
}

func renameAlreadyApplied(target *config.Tree, listName, oldKey, newKey string) bool {
	entries := target.GetList(listName)
	if entries == nil {
		return false
	}
	if entries[oldKey] != nil {
		return false
	}
	return entries[newKey] != nil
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

// LoadDraft reads the draft file and loads its content into the editor's in-memory tree.
// Called on startup to restore previously saved work. Returns false if no draft exists.
func (e *Editor) LoadDraft() bool {
	draftPath := DraftPath(e.originalPath)
	data, err := e.store.ReadFile(draftPath)
	if err != nil {
		return false
	}
	parser := config.NewSetParser(e.schema)
	tree, meta, err := parser.ParseWithMeta(string(data))
	if err != nil {
		tree, meta, err = parseConfigLenient(string(data), e.schema)
		if err != nil {
			return false
		}
	}
	e.tree = tree
	e.meta = meta
	e.treeValid = true
	e.draftSaved = true

	// Set draftMtime so CheckDraftChanged doesn't false-trigger.
	if fi, statErr := e.store.Stat(draftPath); statErr == nil {
		e.draftMtime = fi.ModTime
	}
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

// liveOverlap is one LIVE conflict together with the other session's pending
// change that causes it, which a forced commit discards (AC-32).
type liveOverlap struct {
	conflict Conflict
	other    config.PendingChange
}

// liveOverlaps pairs each of this session's pending changes with every other
// session's pending change it conflicts with.
func (e *Editor) liveOverlaps() ([]liveOverlap, error) {
	if e.session == nil || e.meta == nil {
		return nil, nil
	}
	myChanges := e.PendingChanges(e.session.ID)
	if len(myChanges) == 0 {
		return nil, nil
	}

	var overlaps []liveOverlap
	for _, sid := range e.ActiveSessions() {
		if sid == e.session.ID {
			continue
		}
		otherUser, _, _ := strings.Cut(sid, "@")
		for _, mine := range myChanges {
			for _, other := range e.PendingChanges(sid) {
				conflict, err := pendingChangesConflict(e.schema, mine, other)
				if err != nil {
					return nil, fmt.Errorf("compare pending owner %s: %w", other.SessionID, err)
				}
				if !conflict {
					continue
				}
				path, err := conflictPath(e.schema, mine, other)
				if err != nil {
					return nil, err
				}
				overlaps = append(overlaps, liveOverlap{
					conflict: Conflict{
						Path:       path,
						Type:       ConflictLive,
						MyValue:    pendingConflictValue(e.schema, mine),
						OtherValue: pendingConflictValue(e.schema, other),
						OtherUser:  otherUser,
					},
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
			return false, nil
		}
		if a.Member != "" || b.Member != "" {
			if a.Member != "" && b.Member != "" {
				// Different members are independent; the same member conflicts
				// only when one session sets it and the other deletes it.
				return a.Member == b.Member && a.Value != b.Value, nil
			}
			return true, nil // A member operation contests a whole-leaf edit.
		}
		return a.Kind != b.Kind || a.Value != b.Value, nil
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

func (e *Editor) validateRenameLiveConflict(guard storage.WriteGuard, proposed config.PendingChange) error {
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

	draftData, err := guard.ReadFile(DraftPath(e.originalPath))
	if err != nil {
		return nil //nolint:nilerr // no draft file means no conflict to detect
	}
	_, draftMeta, parseErr := config.NewSetParser(e.schema).ParseWithMeta(string(draftData))
	if parseErr != nil {
		return nil //nolint:nilerr // unparseable draft means no conflict to detect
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

// readDraftOrConfig reads and parses the draft file, falling back to config.conf.
// Returns the parsed tree and metadata. Uses guard for I/O (called within locked sections).
// If the draft exists but cannot be parsed (corrupt, outdated schema), falls back to
// the committed config so that save is never blocked by a bad draft.
func (e *Editor) readDraftOrConfig(guard storage.WriteGuard, draftPath string) (*config.Tree, *config.MetaTree, error) {
	data, err := guard.ReadFile(draftPath)
	if errors.Is(err, fs.ErrNotExist) {
		// No draft: start from the committed tree, with empty metadata. The
		// session's changes are replayed onto it, the same replay the commit
		// runs. The view already holds those changes, and replaying them onto
		// it applies each twice, which a delete followed by a re-add of the
		// same member does not survive.
		committed, err := e.readCommittedTree(guard)
		if err != nil {
			return nil, nil, fmt.Errorf("save: %w, so there is no base to save onto; fix the file, then save again", err)
		}
		return committed, config.NewMetaTree(), nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read draft %s: %w", draftPath, err)
	}
	// A draft that does not parse holds other sessions' saved changes, so
	// replacing it with this session's tree would drop them.
	tree, meta, err := config.NewSetParser(e.schema).ParseWithMeta(string(data))
	if err != nil {
		return nil, nil, fmt.Errorf("draft %s does not parse: %w", draftPath, err)
	}
	return tree, meta, nil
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
// as a config that holds nothing. Doing so would record a wrong Previous
// value, or judge a committed member absent. The one exception asked for it:
// NewIsolatedCreatingEditor reads a config that does not exist as empty.
func (e *Editor) readCommittedTreeFrom(guard storage.WriteGuard) (*config.Tree, error) {
	data, err := e.readCommitted(guard)
	if err != nil {
		return nil, fmt.Errorf("read committed config %s: %w", e.originalPath, err)
	}
	tree, _, err := parseConfigWithFormat(string(data), e.schema)
	if err != nil {
		return nil, fmt.Errorf("parse committed config %s: %w", e.originalPath, err)
	}
	return tree, nil
}

// ResumeSessionChanges rewrites all entries belonging to oldSessionID to the current session.
// Used when a user reconnects and wants to take over an orphaned session's changes.
// It moves what the old session saved to the draft, and what it left unsaved
// in this account's change file: its assignments and its structural
// operations. A session that never ran `save` has no draft, and an SSH drop
// leaves exactly that, so a missing draft is an empty one here. Which sessions
// an operator may resume is ResumeEarlierSession's question (editor_resume_earlier.go).
func (e *Editor) ResumeSessionChanges(oldSessionID string) error {
	if e.session == nil {
		return errNoSessionSet
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return errResumeLockFailed(oldSessionID, err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock

	draftPath := DraftPath(e.originalPath)
	tree, meta, err := e.readResumeDraft(guard)
	if err != nil {
		return err
	}

	// Find all entries for the old session and rewrite to current session.
	oldEntries := meta.SessionEntries(e.schema, oldSessionID)
	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.readChangeFile(guard, changePath)
	if err != nil {
		return err
	}
	oldOps := filterStructuralOps(changeOps, oldSessionID)
	unsavedEntries := changeMeta.SessionEntriesOrdered(e.schema, oldSessionID, changeTree)
	if len(oldEntries) == 0 && len(oldOps) == 0 && len(unsavedEntries) == 0 {
		return nil // Nothing to resume.
	}
	joined, err := e.recordJoinedBaseline(guard, changePath, []string{e.session.ID, oldSessionID}, meta, changeTree, changeMeta, changeOps)
	if err != nil {
		return fmt.Errorf("write change file: %w", err)
	}
	// Set before the writes below: one that fails can leave the resumed changes
	// with this session, and the editor stays open.
	if e.baseline != baselineRequired {
		e.baseline = baselineRecorded(joined)
	}

	// The unsaved assignments move whole, in their recorded order. Only the
	// owner changes: SetEntry replaces an assignment this session already
	// made to the same leaf, as resumeSessionMetadata does.
	for _, se := range unsavedEntries {
		if len(se.Path) == 0 {
			continue
		}
		leafName := se.Path[len(se.Path)-1]
		entry := se.Entry
		entry.User = e.session.User
		entry.Source = e.session.Origin
		entry.Time = e.session.StartTime
		metaTarget := walkOrCreateMeta(changeMeta, e.schema, se.Path[:len(se.Path)-1])
		metaTarget.RemoveSessionEntry(leafName, oldSessionID)
		metaTarget.SetEntry(leafName, entry)
	}

	for _, se := range oldEntries {
		pathParts := se.Path
		if len(pathParts) == 0 {
			continue
		}
		leafName := pathParts[len(pathParts)-1]
		parentPath := pathParts[:len(pathParts)-1]

		metaTarget := walkOrCreateMeta(meta, e.schema, parentPath)
		metaTarget.RemoveSessionEntry(leafName, oldSessionID)
		entry := se.Entry
		entry.User = e.session.User
		entry.Source = e.session.Origin
		entry.Time = e.session.StartTime
		metaTarget.SetEntry(leafName, entry)
	}

	rewroteOps := false
	for i := range changeOps {
		if changeOps[i].SessionKey() != oldSessionID {
			continue
		}
		changeOps[i].User = e.session.User
		changeOps[i].Source = e.session.Origin
		changeOps[i].Time = e.session.StartTime
		rewroteOps = true
	}
	changeOps = config.CoalesceRenameOps(changeOps, nil)
	changeMeta.DropBaseline(oldSessionID)
	changeMeta.SetBaseline(e.sessionOwner(), joined)

	// Serialize and write updated draft. A session that saved nothing changed
	// no saved ownership, so no draft is written for it, or created.
	if len(oldEntries) > 0 {
		output := config.SerializeSetWithMeta(tree, meta, e.schema)
		if err := guard.WriteFile(draftPath, []byte(output), 0o600); err != nil {
			return fmt.Errorf("write draft: %w", err)
		}
	}
	changeOutput := config.SerializeChangeFile(changeTree, changeMeta, changeOps, e.schema)
	if rewroteOps || strings.TrimSpace(changeOutput) != "" {
		if err := guard.WriteFile(changePath, []byte(changeOutput), 0o600); err != nil {
			return fmt.Errorf("write change file: %w", err)
		}
	} else {
		_ = guard.Remove(changePath)
	}

	// Update in-memory state. Resumed unsaved assignments live in the change
	// file, so the working tree is rebuilt from the draft and that file, as
	// after `discard session`. The same holds when no saved entry moved: the draft
	// read above may be the empty stand-in of a missing one, which is no
	// working tree. Saved ownership alone is the draft just written.
	if len(unsavedEntries) > 0 {
		return e.reloadSessionView(guard)
	}
	if len(oldEntries) == 0 {
		return e.reloadSessionView(guard)
	}
	e.tree = tree
	e.meta = meta
	e.dirty.Store(true)
	return nil
}

// checkDraftChanged checks if the draft file has been modified by another session.
// Uses Storage.Stat for both filesystem (OS mtime) and blob (tracked mtime).
// Returns true if the draft mtime is newer than the last known mtime.
// Also re-reads and re-parses the draft on change to update in-memory state.
func (e *Editor) checkDraftChanged() (changed bool, notification string) {
	if e.session == nil {
		return false, ""
	}

	// A forced commit by another user discarded some of this user's changes
	// (AC-32): say so before anything else, once.
	if notice := e.TakeDiscardNotice(); notice != "" {
		return true, notice
	}

	draftPath := DraftPath(e.originalPath)
	meta, err := e.store.Stat(draftPath)
	if err != nil || meta.ModTime.IsZero() {
		return false, ""
	}

	if e.draftMtime.IsZero() {
		e.draftMtime = meta.ModTime
		return false, ""
	}

	if !meta.ModTime.After(e.draftMtime) {
		return false, ""
	}

	e.draftMtime = meta.ModTime

	// If the current session made the change, silently update mtime and skip notification.
	if meta.ModifiedBy != "" && meta.ModifiedBy == e.session.ID {
		return false, ""
	}

	// Re-read and re-parse the draft to update in-memory state.
	data, readErr := e.store.ReadFile(draftPath)
	if readErr != nil {
		return false, ""
	}
	tree, draftMeta, parseErr := parseConfigWithFormat(string(data), e.schema)
	if parseErr != nil {
		return false, ""
	}
	e.tree = tree
	e.meta = draftMeta

	var tb textbuf.Buffer
	tb.Str("Draft updated by another session")
	if meta.ModifiedBy != "" {
		tb.Str(" (").Str(meta.ModifiedBy).Byte(')')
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
