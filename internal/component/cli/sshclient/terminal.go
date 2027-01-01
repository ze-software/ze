// Design: docs/guide/config-editor.md — live clients use the owning daemon's editor
package sshclient

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"

	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Session request fields shared by the client and the server. The first two
// select an interactive session. EnvCLIRender states, on the exec channel,
// that the client presents the events of the stream it asks for: the daemon
// then applies every pipe operation before the presentation suffix and the
// client applies the suffix (formats, paging, `save`). CLIRenderClient is its
// one value; the server refuses any other. EnvAnswerFrame opts an exec session
// into the stderr answer frame (top/end/wrn/nay): plain SSH clients leave it
// unset and receive only rendered output on stdout and plain warnings or
// errors on stderr. AnswerFrameEnabled is its one value; the server refuses
// any other. EnvCLIWidth carries the width in columns of the screen the client's
// stdout reaches, directly or through a pipe (cliio.ScreenWidth), bounded to
// CLIWidthMin..CLIWidthMax, on one-shot exec channels; a caller with no screen
// leaves it unset so the server keeps unbounded horizontal width unless a PTY
// is attached.
const (
	EnvConfigName      = "ZE_CONFIG_NAME"
	EnvCLIMode         = "ZE_CLI_MODE"
	CLIModeEdit        = "edit"
	CLIModeCommand     = "command"
	EnvCLIRender       = "ZE_CLI_RENDER"
	CLIRenderClient    = "client"
	EnvAnswerFrame     = "ZE_ANSWER_FRAME"
	AnswerFrameEnabled = "1"
	EnvCLIWidth        = "ZE_CLI_WIDTH"
	CLIWidthMin        = 1
	CLIWidthMax        = 10000
)

// stdoutTTYWidth reports the width in columns of the screen stdout reaches, a
// pager's included, and (0, false) when there is none. Tests replace it to verify width forwarding
// without opening a real PTY; tests replacing it MUST NOT call t.Parallel.
var stdoutTTYWidth = cliio.ScreenWidth

// sendCLIWidth sends EnvCLIWidth over an exec session when a screen shows
// stdout. A caller with no screen sends nothing, so its output stays unbounded.
func sendCLIWidth(session *ssh.Session) error {
	width, ok := stdoutTTYWidth()
	// refuse-by-default: guards ExecCommandStream -- stdout with no screen omits ZE_CLI_WIDTH so the server keeps unbounded horizontal width.
	if !ok {
		return nil
	}
	if width < CLIWidthMin {
		return nil
	}
	width = min(width, CLIWidthMax)
	var tb textbuf.Buffer
	return session.Setenv(EnvCLIWidth, tb.Int(int64(width)).String())
}

// InteractiveDialError identifies a failure before an interactive session had
// an authenticated transport. Errors opening or running the PTY follow it.
type InteractiveDialError struct{ cause error }

func (e *InteractiveDialError) Error() string { return e.cause.Error() }
func (e *InteractiveDialError) Unwrap() error { return e.cause }

// RunInteractive runs the daemon's model over a persistent SSH PTY without AI
// forwarding. It delegates to RunInteractiveWithAI with a nil AI config.
func RunInteractive(creds Credentials, configName string, commandMode bool) error {
	return RunInteractiveWithAI(creds, configName, commandMode, nil)
}

// OpenInteractiveTTY opens /dev/tty in blocking read-write mode for an
// interactive terminal session. Caller MUST close the returned file when done.
func OpenInteractiveTTY() (*os.File, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open interactive terminal: %w", err)
	}
	return tty, nil
}

// RunInteractiveWithAI runs the daemon's model over a persistent SSH PTY.
// When aiCfg is non-nil, it registers the reverse SSH AI relay handler before
// sending the non-secret AI session hints (ZE_AI_FORWARD, ZE_AI_PROVIDER,
// ZE_AI_MODEL) and starting the shell. API keys and base URLs are never sent
// to the router.
//
// The daemon owns drafts and command history; this client transports terminal
// bytes and, when enabled, relays HTTP/SSE traffic for the session. It restores
// the terminal and joins all workers before returning.
//
// It announces that this client answers the heartbeats of a monitored commit
// before it opens the session. A heartbeat option with a refused value is the
// error, before anything is dialed. The router draws the screen of this session,
// so a warning about the operator's own settings goes to stderr before it opens.
func RunInteractiveWithAI(creds Credentials, configName string, commandMode bool, aiCfg *AIForwardConfig) error {
	heartbeat, warnings, err := operatorHeartbeatSettings()
	if err != nil {
		return err
	}
	writeHeartbeatWarnings(os.Stderr, warnings) //nolint:errcheck // a broken local setting, or a closed stderr, never keeps the operator out
	connection, err := dialDaemon(creds)
	if err != nil {
		return &InteractiveDialError{cause: err}
	}
	defer connection.Close() //nolint:errcheck // Session error takes precedence.
	if err := announceClient(context.Background(), connection, heartbeat); err != nil {
		return err
	}

	sessionCtx, cancelSession := context.WithCancel(context.Background())
	defer cancelSession()

	if aiCfg != nil {
		cleanupAI, err := RegisterAIRelay(sessionCtx, connection, aiCfg)
		if err != nil {
			return err
		}
		defer func() {
			cancelSession()
			cleanupAI()
		}()
	}

	session, err := connection.NewSession()
	if err != nil {
		return err
	}
	defer session.Close() //nolint:errcheck // Session error takes precedence.
	// The terminal is opened BLOCKING. The ssh session pumps this file with
	// io.Copy, and a non-blocking /dev/tty is not registered with the runtime
	// poller, so EAGAIN reaches the caller instead of parking the goroutine:
	// the stdin pump dies on its first read before a key is pressed, and the
	// stdout pump dies on the first short write at the 1024-byte tty buffer.
	// The session then waits forever for input that can never arrive. Every
	// other user of this descriptor takes the raw fd (term.GetSize,
	// term.MakeRaw, term.Restore) and wants blocking semantics too.
	tty, err := OpenInteractiveTTY()
	if err != nil {
		return err
	}
	defer tty.Close() //nolint:errcheck // Terminal restoration happens first.
	fd := int(tty.Fd())
	width, height, err := term.GetSize(fd)
	if err != nil {
		return err
	}
	if err := session.RequestPty("xterm-256color", height, width, ssh.TerminalModes{ssh.ECHO: 0}); err != nil {
		return err
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, state) //nolint:errcheck // Best effort terminal restoration.
	session.Stdin = tty
	session.Stdout = tty
	// RFC 4254 section 6.4 sends channel environment requests before the shell.
	// These two application fields select the daemon model; they never set the
	// daemon process environment. The SSH library encodes their string framing.
	if configName != "" {
		if filepath.Base(configName) != configName || configName == "." || configName == ".." {
			return fmt.Errorf("invalid config name %q: a basename is required", configName)
		}
		if err := session.Setenv(EnvConfigName, configName); err != nil {
			return err
		}
	}
	mode := CLIModeEdit
	if commandMode {
		mode = CLIModeCommand
	}
	if err := session.Setenv(EnvCLIMode, mode); err != nil {
		return err
	}
	if aiCfg != nil {
		if err := sendAISessionEnv(session, aiCfg); err != nil {
			return err
		}
	}
	session.Stderr = tty
	if err := session.Shell(); err != nil {
		return err
	}
	changes := make(chan os.Signal, 1)
	signal.Notify(changes, syscall.SIGWINCH)
	defer signal.Stop(changes)
	stop := make(chan struct{})
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		// This worker lives exactly as long as this terminal session.
		for {
			select {
			case <-stop:
				return
			case <-changes:
				width, height, err := term.GetSize(fd)
				if err == nil {
					session.WindowChange(height, width) //nolint:errcheck // A disconnected session is reported by Wait.
				}
			}
		}
	}()
	err = session.Wait()
	close(stop)
	<-joined
	return err
}

// sendAISessionEnv sends only the non-secret AI forwarding session hints over
// RFC 4254 section 6.4 env requests. Base URLs and API keys never cross to the
// router.
func sendAISessionEnv(session *ssh.Session, aiCfg *AIForwardConfig) error {
	if err := session.Setenv(EnvAIForward, AIForwardEnabled); err != nil {
		return err
	}
	if err := session.Setenv(EnvAIProvider, aiCfg.Provider); err != nil {
		return err
	}
	return session.Setenv(EnvAIModel, aiCfg.Model)
}
