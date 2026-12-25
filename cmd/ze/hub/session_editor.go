// Design: docs/architecture/hub-architecture.md -- edit session identity
// Related: session_factory.go -- the SSH session model factory (//go:build ze_ssh)
// Related: view_factory.go -- cliExecutor, the SSH and web session executor
// Related: main.go -- attachedConsoleEditor, the `ze start --cli` console
//
// Untagged on purpose: `ze start --cli` reaches config mode in a build with SSH
// compiled out, so the two surfaces share one definition of an edit session.

package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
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
	return newSessionEditorWithHooks(store, configPath, username, origin, reloadFn, nil, nil)
}

func newSessionEditorWithHooks(
	store storage.Storage,
	configPath, username, origin string,
	reloadFn func() error,
	reloadWithOrigin cli.ReloadWithOriginNotifier,
	liveVerify cli.LiveVerifyHook,
) (*cli.Editor, error) {
	return cli.NewSessionEditor(cli.SessionEditorSpec{
		Store:            store,
		ConfigPath:       configPath,
		User:             username,
		Origin:           origin,
		Start:            time.Now(),
		Reload:           reloadFn,
		ReloadWithOrigin: reloadWithOrigin,
		LiveVerify:       liveVerify,
		ConfirmWindow:    daemonConfirmWindow.Load,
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
		return sessionOutput(rendered, err), err
	}
}

// sessionOutput is what a session model is given of one dispatched command:
// its warnings, its answer, and the action that follows the write. err is the
// failure of that command, and nil when it succeeded.
func sessionOutput(rendered *plugin.RenderedResponse, err error) cli.CommandOutput {
	if rendered == nil {
		return cli.CommandOutput{}
	}
	output := cli.CommandOutput{
		Text:              rendered.Output,
		Warning:           rendered.Response.WarningText(),
		TransportComplete: rendered.TransportComplete,
	}
	if err == nil {
		return output
	}
	text, encodeErr := failedAnswerText(rendered, err)
	if encodeErr != nil {
		lines := append(slices.Clone(rendered.Response.Warnings), encodeErr.Error())
		output.Warning = strings.Join(lines, "\n")
	}
	output.Text = text
	return output
}

// failedAnswerText is the answer a failed command completed, as JSON for the
// model to render, and empty when it completed none. Other data beside a
// failure is a detail for another surface, such as the HTTP status of a refused
// artifact operation (plugin.Response.KeepAnswerBesideError). An answer that
// cannot be encoded is an error, so the session says that one is missing.
func failedAnswerText(rendered *plugin.RenderedResponse, err error) (string, error) {
	if _, completed := rendered.Response.RecordAnswerMetadata(); completed {
		return rendered.Output, nil
	}
	if !rendered.Response.AnswersBesideError(err) {
		return "", nil
	}
	if _, generated := plugin.RecordRows(rendered.Response); generated {
		// A refused command wrote no rows, and a generator is walked once.
		return "", nil
	}
	if rendered.Response.Data == nil {
		return "", nil
	}
	encoded, encodeErr := json.Marshal(rendered.Response.Data)
	if encodeErr != nil {
		return "", fmt.Errorf("the answer of the failed command could not be encoded: %w", encodeErr)
	}
	return string(encoded), nil
}

// attachedConsoleEditor builds the edit session for the `ze start --cli`
// console, so `configure` reaches config mode there as it does over SSH. It
// returns nil when there is no config to edit, which leaves the command-only
// console and its refusal.
//
// reloadFn is the notifier the SSH sessions get. A `commit` typed at the
// attached console therefore reaches the running daemons.
func attachedConsoleEditor(store storage.Storage, configPath string, reloadFn func() error) *cli.Editor {
	return attachedConsoleEditorWithHooks(store, configPath, reloadFn, nil, nil)
}

func attachedConsoleEditorWithHooks(
	store storage.Storage,
	configPath string,
	reloadFn func() error,
	reloadWithOrigin func(sourceaccess.CommitOrigin) error,
	liveVerify liveVerifyFunc,
) *cli.Editor {
	if store == nil || configPath == "" || configPath == "-" {
		return nil
	}
	ed, err := newSessionEditorWithHooks(store, configPath, attachedConsoleUser(), sessionOriginLocal, reloadFn, reloadWithOrigin, cli.LiveVerifyHook(liveVerify))
	if err != nil {
		slogutil.Logger("cli").Warn("attached console config mode unavailable", "code", codeDoctorServiceNotStarted, "error", err)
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
