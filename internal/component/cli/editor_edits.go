// Design: docs/architecture/config/change-file-structural-ops.md -- several edits recorded as one
// Related: editor_load.go -- loadStage, the staged change file that the edits share with a load
// Related: editor_commands.go -- SetValue and DeleteByPath, which record each edit

package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// ApplyEdits applies edits in their order, all or nothing. Each is recorded as
// SetValue or DeleteByPath records it alone: the same session, account, time and
// conflict marks. The change file and the committed configuration are read once,
// and the change file is written once, however many edits there are.
//
// When an edit is refused or the write fails, the candidate is what it was, and
// the error is the one the edit alone would have answered. The editor MUST have
// a session. Not safe for concurrent use: the caller holds the editor.
func (e *Editor) ApplyEdits(edits []contract.Edit) error {
	if e.session == nil {
		return errNoSessionSet
	}
	if !e.treeValid {
		return errors.New("apply edits: the configuration did not parse, so there is no tree to edit")
	}
	if len(edits) == 0 {
		return nil
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("write-through lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)
	// Before the stage exists: it refuses the writes that settling makes.
	if err := e.settleForEdit(guard); err != nil {
		return err
	}

	tree := e.tree.Clone()
	var meta *config.MetaTree
	if e.meta != nil {
		meta = e.meta.Clone()
	}
	dirty, draftSaved := e.dirty.Load(), e.draftSaved

	if err := e.stageEdits(guard, edits); err != nil {
		e.tree, e.meta, e.draftSaved = tree, meta, draftSaved
		e.dirty.Store(dirty)

		return err
	}

	return nil
}

// stageEdits applies edits to one parsed copy of the change file, then writes it.
// The caller MUST hold guard, and MUST put the candidate back after an error.
func (e *Editor) stageEdits(guard storage.WriteGuard, edits []contract.Edit) error {
	stage := &loadStage{guard: guard, changePath: ChangePath(e.originalPath, e.session.User)}
	e.loadStage = stage
	defer func() { e.loadStage = nil }()

	for i := range edits {
		// The editor appends to a path, so it gets one without spare room.
		path := slices.Clip(edits[i].Path)
		var err error
		if edits[i].Delete {
			err = e.DeleteByPath(path)
		} else {
			err = e.SetValue(path, edits[i].Leaf, edits[i].Value)
		}
		if err != nil {
			return err
		}
	}

	return stage.flush(e.schema)
}
