// Design: docs/architecture/hub-architecture.md -- edit session identity
// Related: session_factory.go -- the SSH session model factory (//go:build ze_ssh)
// Related: main.go -- attachedConsoleEditor, the `ze start --cli` console
//
// Untagged on purpose: `ze start --cli` reaches config mode in a build with SSH
// compiled out, so the two surfaces share one definition of an edit session.

package hub

import (
	"context"
	"os"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// Session origins. The origin goes into the edit session identity
// ("user@origin%time"). The draft metadata uses it to tell two concurrent
// sessions of one user apart.
const (
	sessionOriginSSH   = "ssh"
	sessionOriginLocal = "local"
)

// newSessionEditor builds the storage-backed editor for one edit session
// starting now, through cli.NewSessionEditor, the one definition of a session
// editor. A reload function, when one is given, becomes the editor's reload
// notifier, and the editor then commits through the daemon's confirmed-commit
// window (confirm_window.go).
func newSessionEditor(store storage.Storage, configPath, username, origin string, reloadFn func() error) (*cli.Editor, error) {
	return cli.NewSessionEditor(cli.SessionEditorSpec{
		Store:         store,
		ConfigPath:    configPath,
		User:          username,
		Origin:        origin,
		Start:         time.Now(),
		Reload:        reloadFn,
		ConfirmWindow: daemonConfirmWindow.Load,
	})
}

// attachedCLIExecutor is the operational executor of the `ze start --cli`
// console: each line goes to dispatch as root on the local console. The
// attached model renders the residual chain itself (cli.CommandExecutor), so
// the line is dispatched as a caller that renders.
// The result is an unnamed func type so that it is assignable both to
// cli.CommandExecutor and to the console's client.CommandFunc.
func attachedCLIExecutor(dispatch plugin.CommandDispatcher) func(string) (cli.CommandOutput, error) {
	return func(command string) (cli.CommandOutput, error) {
		rendered, err := dispatch.JSON(context.Background(), plugin.CallerIdentity{
			Username: "root", RemoteAddr: "local", RendersResidualChain: true,
		}, command)
		if rendered == nil {
			return cli.CommandOutput{}, err
		}
		return cli.CommandOutput{
			Text:              rendered.Output,
			TransportComplete: rendered.TransportComplete,
		}, err
	}
}

// attachedConsoleEditor builds the edit session for the `ze start --cli`
// console, so `configure` reaches config mode there as it does over SSH. It
// returns nil when there is no config to edit, which leaves the command-only
// console and its refusal.
//
// reloadFn is the notifier the SSH sessions get. A `commit` typed at the
// attached console therefore reaches the running daemons.
func attachedConsoleEditor(store storage.Storage, configPath string, reloadFn func() error) *cli.Editor {
	if store == nil || configPath == "" || configPath == "-" {
		return nil
	}
	ed, err := newSessionEditor(store, configPath, attachedConsoleUser(), sessionOriginLocal, reloadFn)
	if err != nil {
		slogutil.Logger("hub.cli").Warn("attached console config mode unavailable", "error", err)
		return nil
	}
	return ed
}

// attachedConsoleUser names the operator whose changes the attached console
// writes. The console authenticates nobody, because an operator starts it at a
// terminal and it dispatches as root. The operating system user is the identity
// available, and the console's history and transcript already carry it.
//
// "unknown" is the fallback for two reasons. ValidateUser refuses an empty
// name, and a name nobody read MUST NOT claim an identity. `ze config edit`
// names the same operator the same way
// (internal/component/config/cli/cmd_edit.go).
func attachedConsoleUser() string {
	if user := os.Getenv("USER"); user != "" {
		return user
	}
	return "unknown"
}
