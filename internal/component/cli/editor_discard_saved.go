// Design: docs/architecture/config/change-file-structural-ops.md -- saved discard ownership.
// Related: editor_commit.go -- guarded discard before consuming change records.
// Related: editor_discard_path.go -- complete committed leaf restoration.
// Related: editor_saved_delete.go -- committed restoration of a deleted node.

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

// discardSavedSessionPath removes the saved ownership of sessionID before its
// change records disappear, and answers whether the draft held any under
// prefix: false means it wrote nothing. The caller MUST hold the configuration
// guard. Whole and path discard select that one session, preserving the other
// owners of the same account; `discard session` names another session.
// ops are the operations of that session's change file. A saved delete removed
// its node from the draft, so discarding the delete puts the committed node back.
// A saved rename or copy of a committed entry left the new name in the draft, so
// discarding it removes that name and puts the old one back.
// All loops are bounded by the parsed draft's saved entries and by ops.
func (e *Editor) discardSavedSessionPath(guard storage.WriteGuard, sessionID, prefix string, ops []config.StructuralOp) (bool, error) {
	path := DraftPath(e.originalPath)
	data, err := guard.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // Unsaved intent has no shared draft to clean up.
	}
	if err != nil {
		return false, discardSavedFailure(err)
	}
	tree, meta, err := config.NewSetParser(e.schema).ParseWithMeta(string(data))
	if err != nil {
		return false, discardSavedFailure(err)
	}
	affected := make(map[string]config.EditTokens)
	for _, session := range meta.AllSessions() {
		if session != sessionID {
			continue
		}
		for _, entry := range meta.SessionEntries(e.schema, session) {
			if prefix != "" {
				within, err := config.EditPathHasPrefix(e.schema, entry.Path.String(), prefix)
				if err != nil {
					return false, discardSavedFailure(err)
				}
				if !within {
					continue
				}
			}
			parts := entry.Path
			parent := walkMetaReadOnly(meta, e.schema, parts[:len(parts)-1])
			parent.RemoveSessionEntry(parts[len(parts)-1], session)
			affected[parts.String()] = parts
		}
	}
	reshapes := slices.ContainsFunc(ops, func(op config.StructuralOp) bool {
		return op.SessionKey() == sessionID && (deletesNode(op) || movesEntry(op))
	})
	if len(affected) == 0 && !reshapes {
		return false, nil
	}
	committedData, err := storage.ReadActiveConfigWithGuard(e.store, guard, e.originalPath)
	if err != nil {
		return false, discardSavedFailure(err)
	}
	committed, _, err := parseEditingConfig(string(committedData), e.schema)
	if err != nil {
		return false, discardSavedFailure(err)
	}
	restored, err := e.restoreDeletedNodes(tree, committed, meta, ops, sessionID, prefix)
	if err != nil {
		return false, discardSavedFailure(err)
	}
	if len(affected) == 0 && len(restored) == 0 {
		return false, nil
	}
	for _, parts := range affected {
		complete, err := e.underAny(parts, restored)
		if err != nil {
			return false, discardSavedFailure(err)
		}
		if complete {
			continue // The whole committed node is back, this leaf with it.
		}
		parent := parts[:len(parts)-1]
		leaf := parts[len(parts)-1]
		target, err := e.walkOrCreateIn(tree, parent)
		if err != nil {
			return false, discardSavedFailure(err)
		}
		target.RestoreValue(leaf, walkPath(committed, e.schema, parent))
		// A contested leaf keeps the other owners' actual values as well as
		// their unchanged metadata, in the same precedence as the saved draft.
		if remaining := walkMetaReadOnly(meta, e.schema, parent); remaining != nil {
			for _, kept := range remaining.GetAllEntries(leaf) {
				if err := e.applySessionEntryToTree(tree, parent, leaf, kept); err != nil {
					return false, discardSavedFailure(err)
				}
			}
		}
	}
	content := config.SerializeSetWithMeta(tree, meta, e.schema)
	if err := guard.WriteFile(path, []byte(content), 0o600); err != nil {
		return false, discardSavedFailure(fmt.Errorf("write saved draft %s: %w", path, err))
	}
	return true, nil
}

// discardSavedFailure retains the cause while giving every editing surface
// the same storage check and retry instructions before intent is consumed.
func discardSavedFailure(cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"Your saved configuration changes could not be discarded.",
		"The running configuration is unchanged. Keep the pending files; repair the reported storage or configuration error, then retry Discard all in the browser or discard all in the editor",
		"run show doctor")
}
