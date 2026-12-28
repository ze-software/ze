// Design: docs/architecture/hub-architecture.md -- edit session identity
// Related: editor_session.go -- EditSession, the identity a session editor carries
// Related: model_commit_window.go -- SetConfirmWindow, the daemon's window a session commits through

package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// SessionEditorSpec is what one edit session of the daemon's own config is
// built from: the store and config it edits, who edits it from where and
// since when, and what the running daemon hands it.
type SessionEditorSpec struct {
	Store      storage.Storage
	ConfigPath string
	User       string    // validated by NewSessionEditor (ValidateUser)
	Origin     string    // "ssh", "local", ...: stamped into the session id
	Start      time.Time // the session's start: the timestamp of its id
	// Reload accepts a staged candidate in the running daemon. Nil means no
	// daemon: a commit writes the config without the transactional path.
	Reload ReloadNotifier
	// ReloadWithOrigin accepts a staged candidate carrying the committing
	// session's trusted origin. When set, it takes precedence over Reload.
	ReloadWithOrigin ReloadWithOriginNotifier
	// LiveVerify runs non-mutating live plugin verification for `commit verify`.
	LiveVerify LiveVerifyHook
	// ConfirmWindow answers the daemon's confirmed-commit window, read at
	// each commit. It is installed only with Reload: a window reverts through
	// the daemon's reload, so an editor with no daemon has no window.
	ConfirmWindow func() *confirm.Window
}

// NewSessionEditor builds the storage-backed editor for one edit session: it
// validates the user, gives the editor the daemon's validation context and
// the session identity, loads a saved draft, and with a reload installs the
// reload notifier and the daemon's confirmed-commit window.
//
// The notifier routes `commit` through the transactional
// CommitSessionCandidate + NotifyReload path, so a session commit reaches the
// running daemons instead of only writing the config. The SSH session
// factory, the attached console and the editor test harness all build their
// session editors here, so they agree on what a session editor is.
func NewSessionEditor(spec SessionEditorSpec) (*Editor, error) {
	if err := ValidateUser(spec.User); err != nil {
		return nil, fmt.Errorf("invalid username: %w", err)
	}
	ed, err := NewEditorWithStorage(spec.Store, spec.ConfigPath)
	if err != nil {
		return nil, err
	}
	ed.SetValidationContext(config.DaemonValidationContext(spec.Store != nil))
	ed.SetSession(NewEditSessionAt(spec.User, spec.Origin, spec.Start))
	if ed.HasDraft() {
		if err := ed.loadDraftAtOpen(); err != nil {
			return nil, errors.Join(fmt.Errorf("load saved draft for %s: %w", spec.ConfigPath, err), ed.Close())
		}
	}
	if spec.Reload != nil || spec.ReloadWithOrigin != nil {
		if spec.Reload != nil {
			ed.SetReloadNotifier(spec.Reload)
		}
		if spec.ReloadWithOrigin != nil {
			ed.SetReloadWithOriginNotifier(spec.ReloadWithOrigin)
		}
		// The daemon's own config: commits go through its confirmed-commit
		// window, read at each commit.
		ed.SetConfirmWindow(spec.ConfirmWindow)
	}
	if spec.LiveVerify != nil {
		ed.SetLiveVerifyHook(spec.LiveVerify)
	}
	return ed, nil
}
