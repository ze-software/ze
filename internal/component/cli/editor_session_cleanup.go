// Design: docs/architecture/config/change-file-structural-ops.md -- session-owned consumption.
// Related: editor_draft.go -- saving moves only the current session's leaves.
// Related: editor_commit.go -- accepted publication consumes its structural ops too.

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// sessionCleanupWarning reports a cleanup that failed after the publication.
// The operator has nothing to repair or to review: the note of the commit is
// still in the draft, so the next command settles it (settle).
func (e *Editor) sessionCleanupWarning(err error) *opererr.Error {
	return opererr.Wrap(err,
		"commit applied, but its session cleanup failed",
		"the configuration is in use, and the next command that changes something in this session finishes the cleanup. "+
			"What could not be written",
		e.sessionCommands().Save)
}

// consumeSessionChangeEntries removes every leaf of the current session from a
// parsed sparse change file (consumeChangeEntriesOf).
func (e *Editor) consumeSessionChangeEntries(tree *config.Tree, meta *config.MetaTree) error {
	return e.consumeChangeEntriesOf(tree, meta, e.session.ID)
}

// consumeChangeEntriesOf removes the leaves of sessionID from a parsed sparse
// change file. Rebuild each affected leaf from its surviving metadata using
// the normal entry producer: another session can own another value or member
// at that same path. The caller MUST hold the config guard.
// Loops are bounded by the parsed change file's entries and members.
func (e *Editor) consumeChangeEntriesOf(tree *config.Tree, meta *config.MetaTree, sessionID string) error {
	entries := meta.SessionEntriesOrdered(e.schema, sessionID, tree)
	meta.RemoveSession(sessionID)
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		key := entry.Path.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := e.rebuildLeaf(tree, meta, entry.Path); err != nil {
			return err
		}
	}
	return nil
}

// rebuildLeaf computes one leaf of a parsed sparse change file from the changes
// that meta still holds for it. A secret keeps the text it was stored with while
// its value stays the same.
func (e *Editor) rebuildLeaf(tree *config.Tree, meta *config.MetaTree, path config.EditTokens) error {
	leaf := path[len(path)-1]
	parent := path[:len(path)-1]
	target, err := e.walkOrCreateIn(tree, parent)
	if err != nil {
		return err
	}
	value, _ := target.Get(leaf)
	stored, hasStored := target.StoredSecret(leaf)
	target.Delete(leaf)
	for _, kept := range e.leafEntries(meta, path) {
		if err := e.applySessionEntryToTree(tree, parent, leaf, kept); err != nil {
			return err
		}
	}
	// refuse-by-default: guards Editor.putUnsaved -- a leaf with no stored secret text has none to put back
	if !hasStored {
		return nil
	}
	if rebuilt, set := target.Get(leaf); set && rebuilt == value {
		target.SetStoredSecret(leaf, stored)
	}
	return nil
}

// writeChangeFileRemainder publishes an already-parsed residual under the
// caller's config guard. Structural ops remain authoritative even with no
// leaf metadata; a file is absent only when neither kind of intent remains,
// nor a new-config or mixed-config line.
func (e *Editor) writeChangeFileRemainder(guard storage.WriteGuard, path string, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) error {
	if changeFileEmpty(meta, ops) {
		err := guard.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	content, err := changeFileText(tree, meta, ops, e.schema, "discard all")
	if err != nil {
		return err
	}
	return guard.WriteFile(path, content, 0o600)
}

// changeFileText answers the text of a change file, and refuses one that the next
// command could not read back: stored, it would lock its account out of everything
// that is pending. fix is what the operator does about it. Every writer of the
// change file MUST take its text from here, before it writes.
//
// The refusal gives the line and repeats nothing of the parser, which quotes the
// value that it cannot read, and that can be a secret (newUnreadText).
func changeFileText(tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp, schema *config.Schema, fix string) ([]byte, error) {
	content := []byte(config.SerializeChangeFile(tree, meta, ops, schema))
	if _, _, _, err := config.ParseCandidateChangeFile(string(content), schema); err != nil {
		return nil, opererr.Wrap(newUnreadText(content, err), "a pending change cannot be stored",
			"Ze could not read it back, so the file of your pending changes was left as it was", fix)
	}
	return content, nil
}

// changeEditFix is the fix of an edit that changeFileText refuses. Nothing is
// pending of it, so there is nothing to discard.
const changeEditFix = "give the setting another value, then type the command again"

// cleanupSessionFiles takes the changes of session, whose commit was published,
// out of the change file of its account and then out of the draft. The caller
// MUST hold guard. An error is a warning on a commit that applied, never a
// reason to take the commit back.
//
// The draft goes last, and only after the change file: its note is what tells
// the next command that these changes are published, so it has to outlive them.
// What the commit took from others stays listed in the draft for their owners.
func (e *Editor) cleanupSessionFiles(guard storage.WriteGuard, session string) error {
	if err := e.cleanupSessionChanges(guard, session); err != nil {
		return err
	}
	return e.cleanupSessionDraft(guard, session)
}

func (e *Editor) cleanupSessionDraft(guard storage.WriteGuard, session string) error {
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return err
	}
	if !saved.present {
		return nil
	}
	owned := saved.meta.HasSession(session)
	saved.meta.RemoveSession(session)
	if saved.dropRecordOf(session) {
		owned = true
	}
	if !owned && !saved.idle() {
		return nil
	}
	// A draft that nobody has anything in goes: a confirmed revert would reload
	// the committed change from it. Another session keeps the draft for its
	// settings, or for its operations alone, on the new committed text.
	return e.settleDraft(guard, saved)
}

func (e *Editor) cleanupSessionChanges(guard storage.WriteGuard, session string) error {
	path := ChangePath(e.originalPath, sessionUser(session))
	tree, meta, ops, err := e.readChangeFile(guard, path)
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(ops), func(op config.StructuralOp) bool {
		return op.SessionKey() == session
	})
	held := meta.HasSession(session)
	if meta.Baseline(session) != config.ChangeBaselineExisting {
		held = true
	}
	if !held {
		if len(kept) == len(ops) {
			return nil
		}
	}
	if err := e.consumeChangeEntriesOf(tree, meta, session); err != nil {
		return err
	}
	if err := e.writeChangeFileRemainder(guard, path, tree, meta, kept); err != nil {
		return fmt.Errorf("write remaining changes %s: %w", path, err)
	}
	return nil
}
