// Design: docs/architecture/config/change-file-structural-ops.md -- an editor over a configuration that does not exist
// Overview: editor.go -- the constructors every other caller uses
// Related: editor_commit.go -- the commits that check the baseline under the config lock
// Detail: editor_baseline_record.go -- the baseline kept with the pending changes
// Related: editor_view.go -- the isolated view this editor has

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	// ErrConfigCreated refuses a commit prepared while the configuration did
	// not exist, once somebody else created it. The candidate is kept.
	// RefreshCommittedView accepts the new file as the one to commit over.
	ErrConfigCreated = errors.New("another commit created the configuration after you started your changes")
	// ErrConfigRemoved refuses a commit prepared over a configuration that was
	// removed since. The candidate is kept. After RefreshCommittedView the
	// next commit creates the configuration again.
	ErrConfigRemoved = errors.New("the configuration was removed after you started your changes")
	// ErrConfigMixed refuses the commit of changes that a resume joined from
	// sessions with different baselines: some were made while the
	// configuration did not exist, others over an existing one. It refuses
	// whether the configuration exists now or not. The candidate is kept.
	// RefreshCommittedView accepts the configuration as it is now.
	ErrConfigMixed = errors.New("your changes were started over different states of the configuration")
	// errCreationNeedsSession refuses every write of an editor with no session
	// (Save, StageCandidate, CommitDelta, StageDeltaCandidate and a direct
	// Rollback): they check no baseline under the config lock.
	errCreationNeedsSession = errors.New("an editor that may create its configuration needs a session to write it")
)

// startOverFix is the way out of these refusals an operator has in every
// editor. A discard of everything accepts the configuration as it is now.
const startOverFix = "Note your changes from show | compare, run discard all, then make them again and commit"

// committedBaseline says whether the configuration existed when the operator
// last took it as the one to commit over: when the pending changes were
// started, after a commit, after a discard of the last change (its own, or a
// forced commit's that a notice showed), and at RefreshCommittedView.
// It is kept with the pending changes, so a reopened editor has it too
// (editor_baseline_record.go).
type committedBaseline uint8

const (
	// baselineRequired is the zero value, and the editor of every caller that
	// did not ask to create: a missing configuration is a read error.
	baselineRequired committedBaseline = iota
	// baselinePresent: the configuration existed.
	baselinePresent
	// baselineAbsent: it did not, so the next commit creates it.
	baselineAbsent
	// baselineMixed: a resume joined changes made over no configuration with
	// changes made over an existing one. No state of the configuration
	// matches it, so every commit of pending changes is refused.
	baselineMixed
)

// baselineOf answers the baseline that matches the configuration as it is, for
// an editor that may create.
func baselineOf(present bool) committedBaseline {
	if present {
		return baselinePresent
	}
	return baselineAbsent
}

// NewIsolatedCreatingEditor is NewIsolatedEditorWithStorage for a caller that
// may create the configuration. When configPath holds none, the editor opens
// with an empty baseline, and its first commit creates the file with its
// version and its history entry. Opening and editing write only the editor's
// own records (the change file and the draft), never the configuration.
//
// A commit is refused with ErrConfigCreated or ErrConfigRemoved when the
// configuration appeared or went away since the pending changes were started,
// even a forced commit, and also after the editor was closed and reopened. It
// is refused with ErrConfigMixed when a resume joined changes started over
// both states. The candidate is kept. An active pointer whose version does not
// resolve is damage, not absence, and still refuses to open.
//
// The caller MUST assign SetSession and finish ResumeSession before publishing
// the editor, as for NewIsolatedEditorWithStorage.
func NewIsolatedCreatingEditor(store storage.Storage, configPath string) (*Editor, error) {
	if store == nil {
		return nil, fmt.Errorf("config editor: %w; run ze init", storage.ErrNoStore)
	}
	data, err := storage.ReadActiveConfig(store, configPath)
	present := err == nil
	if err != nil && !configAbsent(err) {
		return nil, fmt.Errorf("cannot read config file: %w", err)
	}
	editor, err := newEditor(store, configPath, string(data), true)
	if err != nil {
		return nil, err
	}
	editor.viewScope = editorViewIsolated
	editor.baseline = baselineOf(present)
	return editor, nil
}

// configAbsent reports whether a committed read failed because the store holds
// no such configuration. An active pointer to a missing version also carries
// fs.ErrNotExist, but a configuration was there: it is never absence.
func configAbsent(err error) bool {
	if errors.Is(err, storage.ErrActiveUnresolved) {
		return false
	}
	return errors.Is(err, fs.ErrNotExist)
}

// readCommittedState reads the committed configuration through guard and
// reports whether there is one. Only an editor that may create answers false:
// every other editor gets the read error. The caller MUST hold guard while it
// uses the answer.
func (e *Editor) readCommittedState(guard storage.WriteGuard) (data []byte, present bool, err error) {
	data, err = storage.ReadActiveConfigWithGuard(e.store, guard, e.originalPath)
	if err == nil {
		return data, true, nil
	}
	if e.baseline == baselineRequired {
		return nil, false, err
	}
	if !configAbsent(err) {
		return nil, false, err
	}
	return nil, false, nil
}

// readCommitted is readCommittedState for a reader that treats an absent
// configuration as an empty one: the view, the review and the replays. A
// commit MUST use readCommittedForCommit instead.
func (e *Editor) readCommitted(guard storage.WriteGuard) ([]byte, error) {
	data, _, err := e.readCommittedState(guard)
	return data, err
}

// readCommittedForCommit reads the configuration a commit is about to replace,
// and refuses when it was created or removed since the operator last took it
// as the baseline, or when the pending changes have no single baseline
// (baselineMixed). A session with nothing pending has nothing prepared over
// the old one, so it takes the configuration as it is, and its commit applies
// nothing. The caller MUST hold guard until the commit is written, so that
// nothing creates or removes the file between this check and the write.
func (e *Editor) readCommittedForCommit(guard storage.WriteGuard) ([]byte, error) {
	data, present, err := e.readCommittedState(guard)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	if e.baseline == baselineRequired {
		return data, nil
	}
	if e.baseline == baselineOf(present) {
		return data, nil
	}
	_, meta, ops, err := e.readChangeFile(guard, ChangePath(e.originalPath, e.session.User))
	if err != nil {
		return nil, err
	}
	pending, err := e.sessionPending(guard, meta, ops)
	if err != nil {
		return nil, err
	}
	if !pending {
		return data, e.acceptCommittedView(guard)
	}
	if e.baseline == baselineMixed {
		return nil, e.baselineRefusal(ErrConfigMixed,
			" cannot take your changes together, so your commit was not applied.",
			"You made some of them when it did not exist and others when it did. They are kept")
	}
	if present {
		return nil, e.baselineRefusal(ErrConfigCreated,
			" was created while you were editing it, so your commit was not applied.",
			"Your changes were prepared when it did not exist, and they are kept")
	}
	return nil, e.baselineRefusal(ErrConfigRemoved,
		" was removed while you were editing it, so your commit was not applied.",
		"Your changes were prepared over the removed configuration, and they are kept")
}

func (e *Editor) baselineRefusal(cause error, problem, why string) error {
	var tb textbuf.Buffer
	return opererr.Wrap(cause, tb.Str("Configuration ").Str(e.originalPath).Str(problem).String(), why, startOverFix)
}

// checkCommitBaseline refuses early, before a commit saves the draft over a
// file the operator has not seen. A refusal writes nothing, and the commit
// repeats the check under the lock it writes with.
func (e *Editor) checkCommitBaseline() error {
	if e.baseline == baselineRequired {
		return nil
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("commit lock: %w", err)
	}
	if _, err := e.readCommittedForCommit(guard); err != nil {
		guard.Release() //nolint:errcheck // The refusal is the answer
		return err
	}
	// A session with nothing pending may have dropped its baseline line.
	if err := guard.Release(); err != nil {
		return fmt.Errorf("commit unlock: %w", err)
	}
	return nil
}

// refuseEmptyCreation refuses a first commit that would create a file with no
// configuration in it, such as a leaf set and then deleted. An empty file is
// not the same as no file: a managed device would leave its template for it.
func (e *Editor) refuseEmptyCreation(content string) error {
	if e.baseline != baselineAbsent {
		return nil
	}
	if strings.TrimSpace(content) != "" {
		return nil
	}
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str("Configuration ").Str(e.originalPath).Str(" was not created, because your changes leave it empty.").String(),
		"The first commit creates the configuration, and an empty one would take the place of having none",
		"discard all")
}

// markCommitted records that the configuration exists now, after this
// editor's own commit was published.
func (e *Editor) markCommitted() {
	if e.baseline == baselineAbsent {
		e.baseline = baselinePresent
	}
}

// acceptCommittedView rebuilds the view (reloadSessionView) and takes the
// configuration as it is now, present or absent, as the one the next commit is
// made over, in the store too. Only a step where the operator starts over,
// accepts the file or has nothing pending may call it; other rebuilds keep the
// baseline, so the commit still refuses. The caller MUST hold guard.
func (e *Editor) acceptCommittedView(guard storage.WriteGuard) error {
	if err := e.reloadSessionView(guard); err != nil {
		return err
	}
	if e.baseline == baselineRequired {
		return nil
	}
	_, present, err := e.readCommittedState(guard)
	if err != nil {
		return fmt.Errorf("reload read config: %w", err)
	}
	return e.takeBaseline(guard, present)
}
