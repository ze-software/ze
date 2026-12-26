// Design: docs/architecture/api/commands.md -- a command that holds a session
// Design: docs/architecture/api/ipc_protocol.md -- interactive sessions carry raw streams without answer frames
// Related: ssh.go -- execMiddleware routes registered interactive commands here

package ssh

import (
	"context"
	"errors"
	"io"
	"sync"
	"syscall"
	"time"

	"charm.land/ssh"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	// interactiveReadBufSize bounds each stdin read chunk forwarded to an
	// interactive session, matching rpc.InteractiveChunkMaxBytes.
	interactiveReadBufSize = 16 * 1024

	// interactiveSignalBufSize buffers SSH signal requests so the session
	// request loop does not stall while a signal is forwarded.
	interactiveSignalBufSize = 16

	// interactiveStdinJoinGrace bounds waiting for the stdin relay after
	// sess.Exit closes the channel, preventing a hang when a test session's
	// Read does not unblock on Exit.
	interactiveStdinJoinGrace = 200 * time.Millisecond

	interactiveReasonClientClosed = "client-closed"
)

// InteractiveTerminal describes the PTY requested on an SSH exec channel.
type InteractiveTerminal struct {
	Term string
	Cols int
	Rows int
}

// InteractiveExit describes how a live interactive session ended.
// When Signal is non-empty, the session ended by that signal name.
type InteractiveExit struct {
	ExitStatus int
	Signal     string
	Reason     string
	Err        error
}

// InteractiveStream identifies one output stream of an interactive session.
type InteractiveStream uint8

const (
	InteractiveStreamUnspecified InteractiveStream = iota
	InteractiveStreamPTY
	InteractiveStreamStdout
	InteractiveStreamStderr
)

// String returns the wire name for s.
func (s InteractiveStream) String() string {
	switch s {
	case InteractiveStreamUnspecified:
		return "unspecified"
	case InteractiveStreamPTY:
		return "pty"
	case InteractiveStreamStdout:
		return "stdout"
	case InteractiveStreamStderr:
		return "stderr"
	}
	return "unknown"
}

// InteractiveSession is the SSH-side interface wrapping one live interactive
// command session. Implementations are safe for concurrent use.
type InteractiveSession interface {
	WriteInput(data []byte) error
	CloseInput() error
	Resize(cols, rows int) error
	Signal(sig string) error
	Close(reason string) error
	Wait() InteractiveExit
}

// InteractiveRequest carries the command line and optional PTY for opening an
// interactive session over SSH exec.
type InteractiveRequest struct {
	CommandLine string
	Terminal    *InteractiveTerminal
}

// InteractiveOutputFunc receives ordered output bytes from an interactive
// session. Returning an error signals the session to stop writing output.
type InteractiveOutputFunc func(stream InteractiveStream, data []byte) error

// InteractiveExecutor opens one live interactive session.
type InteractiveExecutor func(ctx context.Context, req InteractiveRequest, out InteractiveOutputFunc) (InteractiveSession, error)

// InteractiveExecutorFactory creates an InteractiveExecutor bound to the
// authenticated SSH session identity and authorizer.
type InteractiveExecutorFactory func(username, remoteAddr string, authorizer plugin.Authorizer) InteractiveExecutor

// InteractiveMatcher reports whether an exec command line names a registered
// interactive command.
type InteractiveMatcher func(commandLine string) bool

// SetInteractiveExecutorFactory sets the factory for interactive command
// sessions. Called by the hub alongside SetStreamingExecutorFactory.
func (s *Server) SetInteractiveExecutorFactory(f InteractiveExecutorFactory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interactiveExecutorFactory = f
}

// SetInteractiveMatcher sets the predicate execMiddleware consults to route
// registered interactive commands before streaming and one-shot dispatch.
func (s *Server) SetInteractiveMatcher(m InteractiveMatcher) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interactiveMatcher = m
}

func (s *Server) isInteractiveCommand(commandLine string) bool {
	s.mu.Lock()
	matcher := s.interactiveMatcher
	s.mu.Unlock()
	// refuse-by-default: guards execMiddleware -- when no matcher is registered, commands follow the streaming and one-shot paths.
	if matcher == nil {
		return false
	}
	return matcher(commandLine)
}

func (s *Server) interactiveExecutorForUser(username, remoteAddr string, authorizer plugin.Authorizer) (InteractiveExecutor, bool) {
	s.mu.Lock()
	factory := s.interactiveExecutorFactory
	s.mu.Unlock()
	if factory == nil {
		return nil, false
	}
	return factory(username, remoteAddr, authorizer), true
}

// hasExecPipeChain reports whether input contains an unquoted pipe separator.
// Piped interactive lines fall through to one-shot dispatch so the derived
// bounded record can be formatted (AC-4).
func hasExecPipeChain(input string) bool {
	_, pipeAt, err := command.ScanExecution(input)
	// refuse-by-default: guards execMiddleware -- malformed command lines fall through to one-shot dispatch so the dispatcher reports the syntax error.
	if err != nil {
		return false
	}
	return pipeAt >= 0
}

// runInteractiveExec runs one registered interactive command over sess. It
// forwards raw PTY/stdout bytes to sess, raw stderr bytes to sess.Stderr()
// without width-framed answer envelopes, and relays stdin, window changes,
// signals, and context cancellation until the session ends.
func (s *Server) runInteractiveExec(sess ssh.Session, cmdLine, username, remoteAddr string, authorizer plugin.Authorizer) {
	exec, ok := s.interactiveExecutorForUser(username, remoteAddr, authorizer)
	if !ok {
		writeExecError(sess, errors.New("interactive sessions not available (daemon still starting)"))
		sess.Exit(1) //nolint:errcheck // best-effort exit status on startup refusal
		return
	}

	ptyReq, winCh, hasPty := sess.Pty()
	var termReq *InteractiveTerminal
	if hasPty {
		termReq = &InteractiveTerminal{
			Term: ptyReq.Term,
			Cols: ptyReq.Window.Width,
			Rows: ptyReq.Window.Height,
		}
	}

	var outMu sync.Mutex
	outputFn := func(stream InteractiveStream, data []byte) error {
		outMu.Lock()
		defer outMu.Unlock()
		switch stream {
		case InteractiveStreamPTY, InteractiveStreamStdout:
			_, err := sess.Write(data)
			return err
		case InteractiveStreamStderr:
			_, err := sess.Stderr().Write(data)
			return err
		case InteractiveStreamUnspecified:
			return errors.New("interactive output stream is unspecified")
		}
		return errors.New("unknown interactive output stream")
	}

	runCtx, cancelRun := context.WithCancel(sess.Context())
	defer cancelRun()

	live, err := exec(runCtx, InteractiveRequest{CommandLine: cmdLine, Terminal: termReq}, outputFn)
	if err != nil {
		writeExecError(sess, err)
		sess.Exit(1) //nolint:errcheck // best-effort exit status on open refusal
		return
	}

	stopRelays := make(chan struct{})
	ctxDone := make(chan struct{})
	go s.watchInteractiveContext(sess.Context(), live, username, stopRelays, ctxDone)

	sigCh := make(chan ssh.Signal, interactiveSignalBufSize)
	sess.Signals(sigCh)
	sigDone := make(chan struct{})
	go s.relayInteractiveSignals(sigCh, live, username, stopRelays, sigDone)

	winchDone := make(chan struct{})
	if hasPty && winCh != nil {
		go s.relayInteractiveWinch(winCh, live, username, stopRelays, winchDone)
	} else {
		close(winchDone)
	}

	stdinDone := make(chan struct{})
	go s.relayInteractiveStdin(sess, live, username, stdinDone)

	exit := live.Wait()

	close(stopRelays)
	sess.Signals(nil)
	<-ctxDone
	<-sigDone
	<-winchDone

	if notice := interactiveEndNotice(exit.Reason); notice != "" {
		outMu.Lock()
		_, _ = io.WriteString(sess.Stderr(), notice) //nolint:errcheck // client may already have disconnected
		outMu.Unlock()
	}

	// Send exit status and close the SSH channel, which unblocks sess.Read.
	sess.Exit(interactiveExitCode(exit)) //nolint:errcheck // client may already have disconnected

	timer := time.NewTimer(interactiveStdinJoinGrace)
	defer timer.Stop()
	select {
	case <-stdinDone:
	case <-timer.C:
	}
}

// watchInteractiveContext closes live when ctx ends before stopRelays closes.
func (s *Server) watchInteractiveContext(ctx context.Context, live InteractiveSession, username string, stopRelays, done chan struct{}) {
	defer close(done)
	select {
	case <-stopRelays:
	case <-ctx.Done():
		if closeErr := live.Close(interactiveReasonClientClosed); closeErr != nil && !errors.Is(closeErr, plugindispatch.ErrSessionClosed) {
			s.logger.Warn("interactive session close on disconnect failed", "code", diagnostic.CodeDoctorInternalDefect, "user", username, "error", closeErr)
		}
	}
}

// relayInteractiveSignals forwards SSH signals until stopRelays or sigCh closes.
func (s *Server) relayInteractiveSignals(sigCh <-chan ssh.Signal, live InteractiveSession, username string, stopRelays, done chan struct{}) {
	defer close(done)
	for {
		select {
		case <-stopRelays:
			return
		case sig, ok := <-sigCh:
			if !ok {
				return
			}
			if sigErr := live.Signal(string(sig)); sigErr != nil && !errors.Is(sigErr, plugindispatch.ErrSessionClosed) {
				s.logger.Warn("interactive session signal forward failed", "code", diagnostic.CodeDoctorInternalDefect, "user", username, "signal", string(sig), "error", sigErr)
			}
		}
	}
}

// relayInteractiveWinch forwards PTY window changes until stopRelays or winCh closes.
func (s *Server) relayInteractiveWinch(winCh <-chan ssh.Window, live InteractiveSession, username string, stopRelays, done chan struct{}) {
	defer close(done)
	for {
		select {
		case <-stopRelays:
			return
		case win, ok := <-winCh:
			if !ok {
				return
			}
			if win.Width <= 0 {
				continue
			}
			if win.Height <= 0 {
				continue
			}
			if resizeErr := live.Resize(win.Width, win.Height); resizeErr != nil && !errors.Is(resizeErr, plugindispatch.ErrSessionClosed) {
				s.logger.Warn("interactive session resize failed", "code", diagnostic.CodeDoctorInternalDefect, "user", username, "cols", win.Width, "rows", win.Height, "error", resizeErr)
			}
		}
	}
}

// relayInteractiveStdin copies SSH channel input to live and sends EOF on io.EOF.
func (s *Server) relayInteractiveStdin(r io.Reader, live InteractiveSession, username string, done chan struct{}) {
	defer close(done)
	buf := make([]byte, interactiveReadBufSize)
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			if writeErr := live.WriteInput(buf[:n]); writeErr != nil {
				if !errors.Is(writeErr, plugindispatch.ErrSessionClosed) {
					s.logger.Warn("interactive session input write failed", "code", diagnostic.CodeDoctorInternalDefect, "user", username, "error", writeErr)
				}
				return
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				if closeErr := live.CloseInput(); closeErr != nil && !errors.Is(closeErr, plugindispatch.ErrSessionClosed) {
					s.logger.Warn("interactive session close input failed", "code", diagnostic.CodeDoctorInternalDefect, "user", username, "error", closeErr)
				}
			}
			return
		}
	}
}

func interactiveEndNotice(reason string) string {
	switch reason {
	case "idle-timeout":
		return "session closed: idle timeout reached (configure container shell idle-timeout)\n"
	case "absolute-timeout":
		return "session closed: absolute timeout reached (configure container shell absolute-timeout)\n"
	case "operator-closed":
		return "session closed by operator\n"
	case "container-stopped":
		return "session closed: container stopped\n"
	case "daemon-stopping":
		return "session closed: daemon stopping\n"
	case "plugin-stopped":
		return "session closed: plugin stopped\n"
	default:
		return ""
	}
}

func interactiveExitCode(exit InteractiveExit) int {
	if exit.Signal != "" {
		if sigNum := interactiveSignalNumber(exit.Signal); sigNum > 0 {
			return 128 + sigNum
		}
		return 1
	}
	if exit.Err != nil && exit.ExitStatus == 0 {
		return 1
	}
	return exit.ExitStatus
}

func interactiveSignalNumber(name string) int {
	switch name {
	case "HUP":
		return int(syscall.SIGHUP)
	case "INT":
		return int(syscall.SIGINT)
	case "QUIT":
		return int(syscall.SIGQUIT)
	case "KILL":
		return int(syscall.SIGKILL)
	case "USR1":
		return int(syscall.SIGUSR1)
	case "USR2":
		return int(syscall.SIGUSR2)
	case "TERM":
		return int(syscall.SIGTERM)
	case "CONT":
		return int(syscall.SIGCONT)
	case "STOP":
		return int(syscall.SIGSTOP)
	case "WINCH":
		return int(syscall.SIGWINCH)
	default:
		return 0
	}
}
