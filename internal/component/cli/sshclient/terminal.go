// Design: docs/guide/config-editor.md — live clients use the owning daemon's editor
package sshclient

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"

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
// any other. EnvCLIWidth carries the client's stdout terminal width in columns
// (CLIWidthMin..CLIWidthMax) on one-shot exec channels when stdout is a TTY;
// non-TTY callers leave it unset so the server keeps unbounded horizontal width
// unless a PTY is attached.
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

// stdoutTTYWidth reports the stdout terminal width in columns when stdout is a
// TTY, and (0, false) otherwise. Tests replace it to verify width forwarding
// without opening a real PTY; tests replacing it MUST NOT call t.Parallel.
var stdoutTTYWidth = func() (int, bool) {
	fd := int(os.Stdout.Fd())
	if !term.IsTerminal(fd) {
		return 0, false
	}
	width, _, err := term.GetSize(fd)
	if err != nil {
		return 0, false
	}
	if width < CLIWidthMin {
		return 0, false
	}
	return width, true
}

// sendCLIWidth sends EnvCLIWidth over an exec session when stdout is a TTY.
// Non-TTY callers send nothing so redirected output stays unbounded.
func sendCLIWidth(session *ssh.Session) error {
	width, ok := stdoutTTYWidth()
	// refuse-by-default: guards ExecCommandStream -- non-TTY stdout omits ZE_CLI_WIDTH so the server keeps unbounded horizontal width.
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

// RunInteractive runs the daemon's model over a persistent SSH PTY. The daemon
// owns drafts and command history; this client only transports terminal bytes.
// It restores the terminal and joins its resize worker before returning.
func RunInteractive(creds Credentials, configName string, commandMode bool) error {
	connection, err := dialDaemon(creds)
	if err != nil {
		return &InteractiveDialError{cause: err}
	}
	defer connection.Close() //nolint:errcheck // Session error takes precedence.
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
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open interactive terminal: %w", err)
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
