// Design: docs/architecture/api/process-protocol.md -- failure-policy ignore lifecycle test plugin
// Related: register.go -- compiled-in registration for internal and forked test modes
//
// Package fakelifecycleignore provides a test-only plugin that declares
// failure-policy ignore and serves two commands: a status command reporting its
// generation number and an exit command that ends the current generation
// cleanly. Both internal mode (`internal fake-lifecycle-ignore;`) and forked
// mode (`process separate` or `external { run "ze plugin fake-lifecycle-ignore"; }`)
// execute the same runPlugin entry point and share one generation marker file
// in the test working directory.
package fakelifecycleignore

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// Name is the plugin's registry name.
	Name = "fake-lifecycle-ignore"

	// StatusCommand reports the active generation token.
	StatusCommand = "show test lifecycle-ignore status"

	// ExitCommand ends the current generation after answering the caller.
	ExitCommand = "request test lifecycle-ignore exit"

	generationKey    = "generation"
	generationToken  = "lifecycle-ignore-"
	generationMarker = "fake-lifecycle-ignore.generation"
	messageKey       = "message"

	// exitDelay gives the socket transport time to flush the exit command's
	// response line before the run context cancels and closes the connection.
	exitDelay = 100 * time.Millisecond
)

var (
	errUnknownTestCommand = errors.New("fake-lifecycle-ignore: unknown command")
	markerMu              sync.Mutex
)

// commandDecls names the commands this plugin serves. Both registry.Registration
// in register.go and sdk.Registration in runPlugin call this single function so
// compiled-in metadata and Stage 1 declarations cannot drift.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{Name: StatusCommand},
		{Name: ExitCommand},
	}
}

// nextGeneration appends one byte to the working-directory marker file and
// returns the 1-based generation number. A file carries the count because a
// forked restart starts a new OS process; markerMu serializes in-process runs.
func nextGeneration() (int, error) {
	markerMu.Lock()
	defer markerMu.Unlock()

	previous, err := os.ReadFile(generationMarker)
	if err != nil {
		if !os.IsNotExist(err) {
			return 0, fmt.Errorf("read %s: %w", generationMarker, err)
		}
		previous = nil
	}
	next := len(previous) + 1
	if err := os.WriteFile(generationMarker, append(previous, 'x'), 0o600); err != nil {
		return 0, fmt.Errorf("write %s: %w", generationMarker, err)
	}
	return next, nil
}

// commandHandler serves status and exit requests for one generation. Safe for
// concurrent use.
type commandHandler struct {
	generation func() (int, error)
	trigger    func()
}

func (h *commandHandler) dispatch(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
	switch command {
	case StatusCommand:
		count, err := h.generation()
		if err != nil {
			return rpc.StatusError, nil, err
		}
		var token textbuf.Buffer
		token.Str(generationToken).Int(int64(count))
		return rpc.StatusDone, map[string]any{generationKey: token.String()}, nil
	case ExitCommand:
		count, err := h.generation()
		if err != nil {
			return rpc.StatusError, nil, err
		}
		h.trigger()
		var msg textbuf.Buffer
		msg.Str("lifecycle-ignore generation ").Int(int64(count)).Str(" exiting")
		return rpc.StatusDone, map[string]any{messageKey: msg.String()}, nil
	default:
		return rpc.StatusError, nil, fmt.Errorf("%w: %s", errUnknownTestCommand, command)
	}
}

// runPlugin is the engine-mode entry point for both internal and forked runs.
func runPlugin(conn net.Conn) int {
	p := sdk.NewWithConn(Name, conn)
	defer p.Close() //nolint:errcheck // test plugin teardown

	signaled, cancelSignals := sdk.SignalContext()
	defer cancelSignals()
	ctx, stop := context.WithCancel(signaled)
	defer stop()

	var (
		exitOnce  sync.Once
		timerMu   sync.Mutex
		exitTimer *time.Timer
	)
	defer func() {
		timerMu.Lock()
		if exitTimer != nil {
			exitTimer.Stop()
		}
		timerMu.Unlock()
	}()

	triggerExit := func() {
		exitOnce.Do(func() {
			timerMu.Lock()
			exitTimer = time.AfterFunc(exitDelay, stop)
			timerMu.Unlock()
		})
	}

	handler := &commandHandler{
		generation: sync.OnceValues(nextGeneration),
		trigger:    triggerExit,
	}
	p.OnExecuteCommand(handler.dispatch)

	if err := p.Run(ctx, &sdk.Registration{
		FailurePolicy: sdk.FailureIgnore,
		Commands:      commandDecls(),
	}); err != nil {
		return 1
	}
	return 0
}
