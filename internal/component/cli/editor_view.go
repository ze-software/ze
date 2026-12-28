// Design: docs/architecture/config/change-file-structural-ops.md -- shared and isolated views.
// Related: editor_draft.go -- saving keeps the constructor's visible-view policy.
// Related: editor_draft_rebuild.go -- rebuildDraft computes what the view shows.
// Related: editor_commit.go -- reloadSessionView, the rebuild after a discard.
// Related: editor_pending_snapshot.go -- reads what is pending without a view.

package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// editorViewScope is an immutable constructor choice, not a session lifecycle.
// Both possible values are valid. Zero keeps the shared draft view, including
// for existing partial Editor values. NewIsolatedEditorWithStorage chooses the
// private candidate before returning it; callers cannot change the scope.
type editorViewScope bool

const (
	editorViewShared   editorViewScope = false
	editorViewIsolated editorViewScope = true
)

func (scope editorViewScope) isolatesSession() bool {
	return bool(scope)
}

// draftTree selects the visible result of saving into the shared draft.
func (scope editorViewScope) draftTree(current, shared *config.Tree) *config.Tree {
	if scope.isolatesSession() {
		return current
	}
	return shared
}

// workingViewMetadata leaves shared CLI annotations intact. Only the isolated
// candidate omits other owners' pending values from serialized candidate text.
// Callers MUST have an active session and nonnil metadata.
func (e *Editor) workingViewMetadata() *config.MetaTree {
	return e.visibleMetadata(e.meta)
}

// visibleMetadata is workingViewMetadata for meta, the metadata of a view that
// is not the one on the screen.
func (e *Editor) visibleMetadata(meta *config.MetaTree) *config.MetaTree {
	if e.viewScope.isolatesSession() {
		return e.ownMetadata(meta)
	}
	return meta
}

// errViewNotRebuilt marks a view that the changes which are saved or pending
// could not be put into. They all stay in their files.
var errViewNotRebuilt = errors.New("the pending changes cannot be shown")

// pendingView is what an account has pending, with the configuration behind it,
// as read under one guard. Build it with readPending.
type pendingView struct {
	text      string // The committed text.
	committed *config.Tree
	authors   *config.MetaTree // Who committed each line of text.
	unknown   []unknownLine    // The lines of text that committed leaves out.
	// saved is the shared draft with what the account has not saved added, as if
	// each of its sessions saved now.
	saved savedDraft
	// changes and operations are the account's change file, without what is
	// pending for nobody.
	changes    *config.MetaTree
	operations []config.StructuralOp
}

// readPending reads what user has pending over saved, which it changes. session
// is the one whose value shows where two sessions of user set one leaf. With no
// user, only what is saved counts. The view leaves out what is pending for nobody: the
// changes of a published commit that waits for its cleanup, which are in the
// committed text already, and those that a forced commit took.
func (e *Editor) readPending(guard storage.WriteGuard, saved savedDraft, user, session string) (pendingView, error) {
	data, err := e.readCommitted(guard)
	if err != nil {
		return pendingView{}, fmt.Errorf("read config %s: %w", e.originalPath, err)
	}
	taken := e.takenBy(guard, saved)
	view := pendingView{text: string(data), saved: e.withoutTaken(saved, taken), changes: config.NewMetaTree()}
	view.committed, view.authors, view.unknown, err = parseEditingLines(view.text, e.schema)
	if err != nil {
		return pendingView{}, fmt.Errorf("parse config %s: %w", e.originalPath, err)
	}
	if user == "" {
		return view, nil
	}
	tree, changes, operations, err := e.readChangeFile(guard, ChangePath(e.originalPath, user))
	if err != nil {
		return pendingView{}, err
	}
	for _, owner := range taken.sessions {
		if err := e.consumeChangeEntriesOf(tree, changes, owner); err != nil {
			return pendingView{}, fmt.Errorf("%w: %w", errViewNotRebuilt, err)
		}
		changes.DropBaseline(owner)
	}
	operations = slices.DeleteFunc(operations, func(op config.StructuralOp) bool {
		return slices.Contains(taken.sessions, op.SessionKey())
	})
	operations, dropped := e.dropChanges(taken.keys, tree, changes, operations)
	if err := e.rebuildDropped(tree, changes, dropped); err != nil {
		return pendingView{}, fmt.Errorf("%w: %w", errViewNotRebuilt, err)
	}
	view.changes, view.operations = changes, operations
	if err := e.addUnsaved(&view.saved, tree, changes, operations, session); err != nil {
		return pendingView{}, fmt.Errorf("%w: %w", errViewNotRebuilt, err)
	}
	return view, nil
}

// owners answers who set each leaf of the view. The call MUST follow the
// rebuild: it can add the authors of the committed lines, which own nothing
// pending. They are left out over a saved draft, which names none, and when an
// operation moved or removed an entry, because they are not moved with it.
func (view *pendingView) owners() *config.MetaTree {
	if view.saved.present {
		return view.saved.meta
	}
	if slices.ContainsFunc(view.saved.record.Held, func(op config.StructuralOp) bool { return deletesNode(op) || movesEntry(op) }) {
		return view.saved.meta
	}
	copyNonSessionMeta(view.saved.meta, view.authors)
	return view.saved.meta
}

// showPending rebuilds the view as a save computes the draft: from the
// committed configuration, everything saved, and what user has not saved. It
// also makes that configuration the text behind the screen, which the next
// change is typed against. An error leaves the view as it was.
func (e *Editor) showPending(guard storage.WriteGuard, saved savedDraft, user string) (pendingView, error) {
	session := ""
	if e.session != nil {
		session = e.session.ID
	}
	view, err := e.readPending(guard, saved, user, session)
	if err != nil {
		return pendingView{}, err
	}
	if err := e.showView(&view, session); err != nil {
		return pendingView{}, err
	}
	return view, nil
}

// showView computes the tree of view and shows it. An error leaves the view of
// the editor as it was.
func (e *Editor) showView(view *pendingView, session string) error {
	tree, err := e.rebuildDraft(draftRebuild{
		committed: view.committed, saved: view.saved,
		session: session, candidate: e.tree, alone: e.viewScope.isolatesSession(),
	})
	if err != nil {
		return fmt.Errorf("%w: %w", errViewNotRebuilt, err)
	}
	e.originalContent = view.text
	e.unknownLines = view.unknown
	e.tree = tree
	e.meta = view.owners()
	e.shownHeld = slices.Clone(view.saved.record.Held)
	return nil
}

// showSavedDraft rebuilds the view when there is a saved draft, and reports
// whether it did. With removed set it also does so when there is none: the draft
// that the view still shows is gone. A change file that does not parse does not
// hide what is saved: the operator needs the editor to discard it, and every
// edit, save and commit names it.
func (e *Editor) showSavedDraft(removed bool) (shown bool, err error) {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return false, fmt.Errorf("lock %s to read what is saved: %w", e.originalPath, err)
	}
	defer guard.Release() //nolint:errcheck // Nothing was written under it.
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return false, err
	}
	if !saved.present && !removed {
		return false, nil
	}
	user := ""
	if e.session != nil {
		user = e.session.User
	}
	_, err = e.showPending(guard, saved, user)
	if errors.Is(err, errChangeFileUnparsable) {
		draftLogger.Warn("changes that are not saved are not shown; the session shows what is saved without them",
			"code", diagnostic.CodeDoctorStoreIntegrity, "user", user, "error", err)
		_, err = e.showPending(guard, saved, "")
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
