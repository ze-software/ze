// Design: docs/architecture/web-interface.md -- explicit corrupt-change recovery.
// Design: docs/architecture/config/change-file-structural-ops.md -- what is saved comes back from the draft.
// Related: editor_draft.go -- normal readers refuse unreadable change files.
// Related: editor_commit.go -- DiscardSessionPath, the way out in an editor.
package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// CorruptChangeFile binds explicit recovery to the inspected bytes and account.
// It holds no storage guard or raw content between requests. Its zero value is
// invalid; only InspectCorruptChangeFile constructs a usable recovery.
// Safe for concurrent use while the borrowed store and schema remain available.
type CorruptChangeFile struct {
	store       storage.Storage
	schema      *config.Schema
	configPath  string
	user        string
	changePath  string
	fingerprint [sha256.Size]byte
	// draftUnread is set when nobody can read the saved draft either.
	draftUnread bool
}

// ChangeRecoveryOutcome says what became of the unreadable file. It is uncertain
// when a storage failure hides that.
type ChangeRecoveryOutcome uint8

const (
	ChangeRecoveryUnspecified ChangeRecoveryOutcome = iota
	ChangeRecoveryKept
	// ChangeRecoveryRemoved: the account has no saved change that needs a line in
	// the file, or the draft that would say so cannot be read (DraftUnread).
	ChangeRecoveryRemoved
	// ChangeRecoveryRewritten: the file holds what the saved draft lists for the
	// account, and nothing else.
	ChangeRecoveryRewritten
	ChangeRecoveryUncertain
)

// IsCorruptChangeFile distinguishes unreadable pending syntax from a storage
// failure or an invalid leaf value. It also recognizes wrapped editor errors.
func IsCorruptChangeFile(err error) bool {
	return errors.Is(err, errChangeFileUnparsable)
}

// InspectCorruptChangeFile reads without opening an editor or changing custody.
// Only syntax/path corruption qualifies: invalid candidate leaf values remain
// editable through the ordinary editor. The caller MUST authorize recovery.
func InspectCorruptChangeFile(store storage.Storage, configPath string, schema *config.Schema, username string) (*CorruptChangeFile, error) {
	if err := ValidateUser(username); err != nil {
		return nil, changeRecoveryFailure(err)
	}
	if store == nil {
		return nil, changeRecoveryFailure(storage.ErrNoStore)
	}
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return nil, changeRecoveryFailure(err)
	}
	path := ChangePath(configPath, username)
	data, readErr := guard.ReadFile(path)
	var recovery *CorruptChangeFile
	if readErr == nil {
		if _, _, _, parseErr := config.ParseCandidateChangeFile(string(data), schema); parseErr == nil {
			readErr = errors.New("this account's pending change file is readable; use normal review and discard")
		} else {
			recovery = &CorruptChangeFile{store: store, schema: schema, configPath: configPath,
				user: username, changePath: path, fingerprint: sha256.Sum256(data)}
			_, recovery.draftUnread, readErr = recovery.readDraft(recovery.editor(), guard)
		}
	}
	if err := errors.Join(readErr, guard.Release()); err != nil {
		return nil, changeRecoveryFailure(err)
	}
	return recovery, nil
}

// Fingerprint identifies the bytes the operator must confirm. It contains no
// file content, even when that content holds an unparseable secret assignment.
func (c *CorruptChangeFile) Fingerprint() string {
	return hex.EncodeToString(c.fingerprint[:])
}

// DraftUnread reports whether the saved draft could not be read either. Nothing
// that the account saved can then be put back into its change file, and the
// caller MUST NOT say that it was.
func (c *CorruptChangeFile) DraftUnread() bool { return c.draftUnread }

// editor answers an editor with no session and no view, for the functions that
// read the draft and write a change file.
func (c *CorruptChangeFile) editor() *Editor {
	return &Editor{store: c.store, schema: c.schema, originalPath: c.configPath}
}

// readDraft reads the saved draft. unread is true when it is there and nobody can
// read it; saved is then empty. A store that does not answer is an error.
func (c *CorruptChangeFile) readDraft(editor *Editor, guard storage.WriteGuard) (saved savedDraft, unread bool, err error) {
	saved, err = editor.readSavedDraft(guard)
	if err == nil {
		return saved, false, nil
	}
	if errors.Is(err, errDraftUnreadable) {
		return emptySavedDraft(), true, nil
	}
	return emptySavedDraft(), false, err
}

// Discard drops the unsaved changes of the account with the inspected file. What
// the saved draft lists for the account is written back in its place
// (savedChanges), and with nothing to write the file is removed. It rechecks the
// file and the draft under one guard. The draft and the committed config are
// untouched.
// The caller MUST authorize the account and verify explicit confirmation first.
// Callers MUST account for a cleared file even with an error, and MUST refresh or
// block a cached candidate after every outcome but ChangeRecoveryKept.
func (c *CorruptChangeFile) Discard() (ChangeRecoveryOutcome, error) {
	if c == nil {
		return ChangeRecoveryKept, changeRecoveryFailure(errors.New("no unreadable change file was inspected"))
	}
	if c.store == nil {
		return ChangeRecoveryKept, changeRecoveryFailure(errors.New("no unreadable change file was inspected"))
	}
	guard, err := c.store.AcquireLock(c.configPath)
	if err != nil {
		return ChangeRecoveryKept, changeRecoveryFailure(err)
	}
	outcome, discardErr := c.discardGuarded(guard)
	err = errors.Join(discardErr, guard.Release())
	if outcome == ChangeRecoveryKept {
		return outcome, changeRecoveryFailure(err)
	}
	if err == nil {
		return outcome, nil
	}
	if outcome == ChangeRecoveryUncertain {
		return outcome, opererr.Wrap(err,
			"Recovery could not confirm whether your unreadable pending change file was cleared.",
			"A storage error prevented checking the result; the saved draft file and running configuration were not changed",
			c.editor().sessionCommands().Check)
	}
	if outcome == ChangeRecoveryRewritten {
		return outcome, opererr.Wrap(err,
			"Your unreadable pending change file was written again from your saved changes, but storage reported an error.",
			"The changes that were not saved are gone. The saved draft file and running configuration were preserved; check storage before editing again",
			c.editor().sessionCommands().Check)
	}
	return outcome, opererr.Wrap(err,
		"Your unreadable pending change file was removed, but storage reported an error.",
		"The saved draft file and running configuration were preserved; check storage before editing again",
		c.editor().sessionCommands().Check)
}

func (c *CorruptChangeFile) discardGuarded(guard storage.WriteGuard) (ChangeRecoveryOutcome, error) {
	data, err := guard.ReadFile(c.changePath)
	if err != nil {
		return ChangeRecoveryKept, err
	}
	if sha256.Sum256(data) != c.fingerprint {
		return ChangeRecoveryKept, errors.New("the pending change file changed after inspection; review recovery again")
	}
	if _, _, _, err := config.ParseCandidateChangeFile(string(data), c.schema); err == nil {
		return ChangeRecoveryKept, errors.New("the pending change file is now readable; use normal review and discard")
	}
	editor := c.editor()
	saved, unread, err := c.readDraft(editor, guard)
	if err != nil {
		return ChangeRecoveryKept, err
	}
	if unread != c.draftUnread {
		return ChangeRecoveryKept, errors.New("the saved draft changed after inspection; review recovery again")
	}
	meta, ops, err := editor.savedChanges(saved, c.user)
	if err != nil {
		return ChangeRecoveryKept, err
	}
	// The settings that are saved are in the draft alone, so the tree is empty.
	tree := config.NewTree()
	err = editor.writeChangeFileRemainder(guard, c.changePath, tree, meta, ops)
	if changeFileEmpty(meta, ops) {
		if err != nil {
			return c.removalOutcome(guard, err)
		}
		return ChangeRecoveryRemoved, nil
	}
	if err != nil {
		return c.rewriteOutcome(guard, config.SerializeChangeFile(tree, meta, ops, c.schema), err)
	}
	return ChangeRecoveryRewritten, nil
}

// removalOutcome answers what a removal that failed with cause left. A tree store
// can unlink successfully then fail its durability barrier, so the file is read
// back under the same guard before it is said to be kept.
func (c *CorruptChangeFile) removalOutcome(guard storage.WriteGuard, cause error) (ChangeRecoveryOutcome, error) {
	_, readErr := guard.ReadFile(c.changePath)
	if readErr == nil {
		return ChangeRecoveryKept, fmt.Errorf("remove unreadable pending changes: %w", cause)
	}
	if errors.Is(readErr, fs.ErrNotExist) {
		return ChangeRecoveryRemoved, cause
	}
	return ChangeRecoveryUncertain, errors.Join(cause, readErr)
}

// rewriteOutcome is removalOutcome for a file that had to hold content.
func (c *CorruptChangeFile) rewriteOutcome(guard storage.WriteGuard, content string, cause error) (ChangeRecoveryOutcome, error) {
	data, readErr := guard.ReadFile(c.changePath)
	if readErr != nil {
		return ChangeRecoveryUncertain, errors.Join(cause, readErr)
	}
	if string(data) == content {
		return ChangeRecoveryRewritten, cause
	}
	if sha256.Sum256(data) == c.fingerprint {
		return ChangeRecoveryKept, fmt.Errorf("write the saved changes in place of the unreadable ones: %w", cause)
	}
	return ChangeRecoveryUncertain, cause
}

// savedChanges answers what the change file of user holds when nothing in it is
// unsaved, for a file that nobody can read: the saved operations of each session,
// and the new-config or mixed-config line of each that has saved changes. The
// saved settings are in the draft alone. What is pending for nobody stays out, or
// it would come back: the changes of a published commit, and those that a forced
// commit took. saved is not changed.
func (e *Editor) savedChanges(saved savedDraft, user string) (*config.MetaTree, []config.StructuralOp, error) {
	left := e.withoutTaken(saved, e.takenBy(nil, saved))
	meta := config.NewMetaTree()
	for _, session := range left.record.BaselineSessions() {
		if sessionUser(session) != user {
			continue
		}
		if !left.holds(session) {
			continue
		}
		owner, err := ownerOf(session)
		if err != nil {
			return nil, nil, err
		}
		meta.SetBaseline(owner, left.record.Baseline(session))
	}
	var ops []config.StructuralOp
	for i := range left.record.Held {
		if left.record.Held[i].User == user {
			ops = append(ops, left.record.Held[i])
		}
	}
	return meta, ops, nil
}

func changeRecoveryFailure(cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"Your unreadable pending changes could not be discarded.",
		"Recovery kept the file; only an unchanged, unreadable change file can be discarded here",
		"Open /config/recover")
}
