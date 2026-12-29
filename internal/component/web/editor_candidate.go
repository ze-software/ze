// Design: docs/architecture/web-interface.md -- changing a candidate from a page outside the editor
// Related: editor.go -- EditorManager, whose session lock every method here holds
// Related: rbac.go -- CallerMayEdit, which a page asks before it calls these methods

package web

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// CandidateView is what the function a page gives to EditCandidate or DropPending
// decides on. It MUST NOT keep or change either tree.
type CandidateView struct {
	// Committed is the committed configuration as it is now, deactivated entries
	// included. The candidate can have been started over an older one.
	Committed *config.Tree
	// Candidate is the user's working tree.
	Candidate *config.Tree
	// Pending holds the user's pending changes.
	Pending []contract.PendingChange
}

// PendingCount answers how many changes username has pending. It opens the
// user's editor first, so changes stored before a restart or an eviction are
// counted. An editor that cannot open, and a saved draft that cannot be read,
// are operator errors and never a count.
func (m *EditorManager) PendingCount(username string) (int, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return 0, m.sessionRefusal(err)
	}

	us.mu.Lock()
	unread := us.draftUnread
	us.mu.Unlock()
	if unread != nil {
		return 0, m.sessionRefusal(unread)
	}

	return m.ChangeCount(username), nil
}

// EditCandidate applies the edits plan answers to username's candidate, in
// their order and all or nothing (contract.Editor.ApplyEdits). plan reads the
// view, and the edits land under the same hold of the session lock, so no other
// request of the user comes between. An error of plan is answered as it is, and
// after any error nothing is changed.
//
// An editor with nothing pending first takes in what others committed since it
// opened. One with pending changes keeps the configuration they were started
// over, so plan can meet a candidate without a newer entry.
//
// plan MUST NOT call the manager for the same user: the lock is not reentrant.
// The caller MUST have asked CallerMayEdit. Safe for concurrent use.
func (m *EditorManager) EditCandidate(username string, plan func(view *CandidateView) ([]contract.Edit, error)) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return m.sessionRefusal(err)
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	if us.draftUnread != nil {
		return m.sessionRefusal(us.draftUnread)
	}
	if !editorHasPendingChanges(us.editor) {
		if err := us.editor.RefreshCommittedView(); err != nil {
			return m.sessionRefusal(err)
		}
	}

	view, err := m.candidateView(us.editor)
	if err != nil {
		return err
	}
	edits, err := plan(view)
	if err != nil {
		return err
	}

	for i := range edits {
		if edits[i].Delete {
			continue
		}
		if err := m.judgeValue(edits[i].Path, edits[i].Leaf, edits[i].Value); err != nil {
			return err
		}
	}

	return us.editor.ApplyEdits(edits)
}

// DropPending discards username's pending changes at or under each path choose
// answers, as `discard <path>` does, and keeps the rest. choose reads the view,
// and the discard happens under the same hold of the session lock, so a change
// made meanwhile is never dropped unseen. An error of choose is answered as it
// is, with nothing dropped. When a discard fails, the paths before it stay
// dropped.
//
// An empty path would drop every pending change, so it panics. choose MUST NOT
// call the manager for the same user. The caller MUST have asked CallerMayEdit.
// Safe for concurrent use.
func (m *EditorManager) DropPending(username string, choose func(view *CandidateView) ([][]string, error)) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return m.sessionRefusal(err)
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	if us.draftUnread != nil {
		return m.sessionRefusal(us.draftUnread)
	}
	view, err := m.candidateView(us.editor)
	if err != nil {
		return err
	}
	paths, err := choose(view)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(paths, func(path []string) bool { return len(path) == 0 }) {
		panic("BUG: DropPending was given an empty path, which names every pending change")
	}
	for _, path := range paths {
		if err := us.editor.DiscardSessionPath(path); err != nil {
			return m.dropRefusal(path, err)
		}
	}

	return nil
}

// candidateView reads what a page decides on. The caller MUST hold the session
// lock of editor until it has acted on the answer.
func (m *EditorManager) candidateView(editor contract.Editor) (*CandidateView, error) {
	candidate, _ := editor.Tree().(*config.Tree)
	if candidate == nil {
		return nil, m.sessionRefusal(errors.New("configuration editor has no configuration tree"))
	}
	// The text the editor reads and its commit compares with. The loader's own
	// parse drops the deactivated entries, which an edit can be about.
	text, err := storage.ReadActiveConfig(m.store, m.configPath)
	if err != nil {
		return nil, committedUnread(err)
	}
	committed, err := parseConfigContent(string(text), m.schema)
	if err != nil {
		return nil, committedUnread(err)
	}

	return &CandidateView{
		Committed: committed, Candidate: candidate, Pending: editor.PendingChanges(editor.SessionID()),
	}, nil
}

// committedUnread is the refusal of an edit or a drop while nobody can tell what
// is committed.
func committedUnread(cause error) error {
	return opererr.Wrap(cause, "The committed configuration cannot be read.",
		"Your changes cannot be compared with it, so none was made or dropped", "ze show doctor")
}

// dropRefusal is the refusal of a discard that failed at path. An operator
// error of the editor already says what to do.
func (m *EditorManager) dropRefusal(path []string, cause error) error {
	if refusal, ok := errors.AsType[*opererr.Error](cause); ok {
		return refusal
	}

	return opererr.Wrap(cause, "Your pending changes under "+config.FormatEditPath(path)+" could not be dropped.",
		"The configuration store refused the change, so they still wait for your commit",
		"open "+m.address("/config/commit/")+" to see what is pending, then discard the changes you do not want")
}
