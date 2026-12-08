// Design: docs/architecture/testing/ci-format.md -- the daemon an editor test simulates
// Related: runner.go -- every model of a test is built and wired against one headlessDaemon
// Related: fixture.go -- fixture=commit publishes through this daemon's window

package testing

import (
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The values of the options that declare the simulated daemon.
const (
	optionReload        = "reload"
	optionConfirmWindow = "confirm-window"
	reloadModeSuccess   = "success"
	reloadModeFail      = "fail"
)

// headlessDaemon is the running daemon one .et test simulates for its
// editors: the reload that accepts a staged candidate (option=reload) and the
// confirmed-commit window session commits run through
// (option=confirm-window). One value serves every model of the test, the
// initial one, each session= and each restart=, as one daemon serves every
// SSH session. NOT safe for concurrent use; the window's own worker is.
type headlessDaemon struct {
	store      storage.Storage
	configPath string
	reload     cli.ReloadNotifier // nil: no daemon, commits are standalone
	window     *confirm.Window    // nil: no confirmed-commit window
}

// newHeadlessDaemon builds the daemon the options declare. reloadMode is the
// value of option=reload:mode= ("" when the option is absent); withWindow is
// whether option=confirm-window is present. The caller MUST call stop, after
// closing every model.
func newHeadlessDaemon(store storage.Storage, configPath, reloadMode string, withWindow bool) (*headlessDaemon, error) {
	d := &headlessDaemon{store: store, configPath: configPath}
	switch reloadMode {
	case "":
	case reloadModeSuccess:
		d.reload = d.accept
	case reloadModeFail:
		d.reload = func() error { return errDaemonNotReachable }
	default:
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("option=reload:mode=").Str(reloadMode).
			Str(" is not a reload mode: write option=reload:mode=success or option=reload:mode=fail").String())
	}
	if !withWindow {
		return d, nil
	}
	if d.reload == nil {
		return nil, errors.New("option=confirm-window needs a daemon to revert through: " +
			"add option=reload:mode=success")
	}
	if configPath == "" {
		return nil, errNoConfigFileSpecifiedUseOption
	}
	// The window reverts through the running daemon's own function: the
	// rollback is staged through the store's machine entry and accepted by
	// this daemon's reload, and a reload that fails clears the candidate it
	// left. Only the unwind differs: the hub reports a failed clearing as an
	// unwind step, this daemon joins it to the refusal.
	revert := confirm.StagedReloadRevert(store, configPath, d.reload, func(refusal, cleanup error) error {
		return errors.Join(refusal, cleanup)
	})
	d.window = confirm.NewWindow(revert, confirm.NewStoreRecorder(store, configPath))
	return d, nil
}

// accept is the reload of option=reload:mode=success: the daemon applied the
// staged candidate and promotes it, as promoteConfigCandidate does for a
// config the store holds (cmd/ze/hub/config_source.go). The active pointer,
// the rollback pointer and file/active/<config> then hold the commit.
func (d *headlessDaemon) accept() error {
	return storage.PromoteCandidate(d.store, d.configPath)
}

// confirmWindow is the getter a session editor reads its window through, nil
// when the test declares none.
func (d *headlessDaemon) confirmWindow() func() *confirm.Window {
	if d.window == nil {
		return nil
	}
	window := d.window
	return func() *confirm.Window { return window }
}

// sessionSpec is the production session editor this daemon hands identity.
func (d *headlessDaemon) sessionSpec(identity sessionIdentity) cli.SessionEditorSpec {
	return cli.SessionEditorSpec{
		Store:         d.store,
		ConfigPath:    d.configPath,
		User:          identity.user,
		Origin:        identity.origin,
		Start:         identity.start,
		Reload:        d.reload,
		ConfirmWindow: d.confirmWindow(),
	}
}

// stop ends the window's worker. A nil daemon and a daemon with no window
// stop nothing.
func (d *headlessDaemon) stop() {
	if d == nil {
		return
	}
	if d.window == nil {
		return
	}
	d.window.Stop()
}

// sessionIdentity is who a harness session editor edits as, from where, and
// since when: the three facts its session id is made of. A restart keeps it,
// so the restarted editor is the same session reattaching.
type sessionIdentity struct {
	user   string
	origin string
	start  time.Time
}
