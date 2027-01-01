// Design: docs/architecture/system-architecture.md — SSH client helper for CLI tools
// Related: ../../config/storage/storage.go: shared credential storage.

// Package client provides SSH client connectivity for ze CLI tools.
// CLI tools connect to the daemon via SSH instead of Unix sockets.
package sshclient

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"

	"github.com/ze-software/ze/internal/component/config/storage"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// envTypeString is the EnvEntry type name for a string-valued variable.
const envTypeString = "string"

var (
	_ = env.MustRegister(env.EnvEntry{Key: "ze.ssh.host", Type: envTypeString, Default: "127.0.0.1", Description: "Override SSH host"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.ssh.port", Type: envTypeString, Default: "2222", Description: "Override SSH port"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.ssh.username", Type: envTypeString, Description: "Override SSH username (default: zefs super-admin)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.ssh.password", Type: envTypeString, Description: "SSH password (zefs stores bcrypt hash)", Secret: true})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.ssh.insecure", Type: "bool", Default: "false", Description: "Skip host key verification for remote SSH (INSECURE)"})
	_ = env.MustRegister(env.EnvEntry{Key: handshakeTimeoutKey, Type: env.TypeDuration, Default: defaultHandshakeTimeout.String(), Description: "Maximum time for SSH key exchange and authentication after the TCP connection opens"})
)

const (
	dialTimeout             = 10 * time.Second
	defaultHandshakeTimeout = 10 * time.Second
	handshakeTimeoutKey     = "ze.ssh.handshake.timeout"
	defaultHost             = "127.0.0.1"
	defaultPort             = "2222"
)

// ConnectTimeout bounds the connection to a daemon given by its address, before a
// command is sent: the TCP connection, then the SSH handshake and login at their
// default limit. A caller that bounds a whole command MUST add it to the time it
// gives the daemon.
const ConnectTimeout = dialTimeout + defaultHandshakeTimeout

func handshakeTimeout() time.Duration {
	if d := env.GetDuration(handshakeTimeoutKey, defaultHandshakeTimeout); d > 0 {
		return d
	}
	return defaultHandshakeTimeout
}

// ServerSoftwareVersion is ze's SSH softwareversion token (RFC 4253 §4.2).
// The ze SSH server announces the identification string "SSH-2.0-" + this
// token (see internal/component/ssh, which passes it to wish.WithVersion).
const ServerSoftwareVersion = "ze"

// ServerVersionBanner is the full RFC 4253 section 4.2 identification string
// that the Ze SSH server announces.
const ServerVersionBanner = "SSH-2.0-" + ServerSoftwareVersion

// Credentials holds SSH connection parameters.
type Credentials struct {
	Host     string
	Port     string
	Username string
	Auth     string // SSH auth credential (read from zefs, never serialized)
}

// ExecCommand connects to the daemon via SSH and runs a command.
// Returns the command output and any error, retaining output on failure.
//
// The two streams are read apart rather than merged. stdout is the answer, and
// stderr carries the answer frame this client opts into via EnvAnswerFrame,
// plus any plain text the daemon wrote for a person (answer.go,
// internal/component/ssh). A merged read would put frame lines inside the
// payload a caller unmarshals.
//
// A failure is reported from stderr, and readAnswerFrame is what reads it, so
// this call and ExecCommandStream report one message from one parser.
func ExecCommand(creds Credentials, command string) (string, error) {
	return execCommandContext(context.Background(), creds, command)
}

// rawPipe is the pipe operator that asks the daemon to answer with the
// dispatcher's JSON rather than a rendering of it.
//
// The exec channel is two things at once: an operator surface, where
// `environment cli format default` decides the rendering, and ze's own RPC
// transport, where a caller parses the answer. This operator is how the second
// caller says which one it is. It is spelled here and nowhere else.
const rawPipe = " | raw"

// RawCommand appends the raw pipe to a command, so the daemon answers with the
// dispatcher's JSON whatever format the operator configured.
//
// A caller that owns its own transport uses this. A caller that does not uses
// ExecCommandRaw below, which is the same request over this package's channel.
func RawCommand(command string) string {
	var tb textbuf.Buffer
	return tb.Str(command).Str(rawPipe).String()
}

// ExecCommandRaw runs a command over the SSH channel and returns the
// dispatcher's JSON, unchanged by the configured display format.
//
// Every in-tree caller that PARSES the answer MUST use this rather than
// ExecCommand. ExecCommand answers what an operator would see, and an operator
// who commits `environment cli format default table` would otherwise hand every
// such caller a table to unmarshal. Each one degrades quietly, so the failure
// is invisible until somebody asks why completion stopped offering peers.
func ExecCommandRaw(creds Credentials, command string) (string, error) {
	return execCommandContext(context.Background(), creds, RawCommand(command))
}

// ExecCommandRawContext is ExecCommandRaw bounded by ctx across TCP connect,
// SSH handshake, authentication, session setup, and command execution.
func ExecCommandRawContext(ctx context.Context, creds Credentials, command string) (string, error) {
	return execCommandContext(ctx, creds, RawCommand(command))
}

// execCommandContext connects to the daemon via SSH and runs command under ctx.
func execCommandContext(ctx context.Context, creds Credentials, command string) (string, error) {
	client, err := dialDaemonContext(ctx, creds)
	if err != nil {
		return "", err
	}
	defer client.Close() //nolint:errcheck // best-effort cleanup

	// Closing the client unblocks NewSession, Setenv, and Output when ctx
	// ends, even when the daemon never answers channel teardown.
	stopOnEnd := context.AfterFunc(ctx, func() {
		client.Close() //nolint:errcheck,gosec // context ended; unblock SSH operation
	})
	defer stopOnEnd()

	session, err := client.NewSession()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("create session: %w", ctxErr)
		}
		return "", fmt.Errorf("create session: %w", err)
	}
	defer session.Close() //nolint:errcheck // best-effort cleanup

	if err := session.Setenv(EnvAnswerFrame, AnswerFrameEnabled); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("request answer framing: %w", ctxErr)
		}
		return "", fmt.Errorf("request answer framing: %w", err)
	}
	if err := sendCLIWidth(session); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("send terminal width: %w", ctxErr)
		}
		return "", fmt.Errorf("send terminal width: %w", err)
	}

	var frame textbuf.Buffer
	session.Stderr = &frame
	output, err := session.Output(command)
	rendered := strings.TrimSpace(string(output))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return rendered, fmt.Errorf("run command: %w", ctxErr)
		}
		answer, text := readAnswerFrame(strings.NewReader(frame.String()))
		if answer.Message != "" {
			return rendered, errors.New(answer.Message)
		}
		if text != "" {
			return rendered, errors.New(trimErrorPrefix(text))
		}
		return rendered, err
	}

	return rendered, nil
}

// errorPrefix is how the daemon's ssh exec handler formats a failure on the
// session's stderr, so that `ssh <host> <command>` reads well on its own.
const errorPrefix = "error: "

// trimErrorPrefix removes the daemon's display prefix from a remote failure.
// The prefix is formatting for a human reading raw ssh output; once the text
// becomes an error value it is data, and every caller that prints it adds its
// own "error: ". Without this the CLI renders "error: error: <msg>".
//
// Unexported: the only caller is ExecCommand above. It was exported without a
// cross-package consumer, which ze-repository-check reports as an unwired export.
func trimErrorPrefix(s string) string {
	return strings.TrimPrefix(s, errorPrefix)
}

// StreamPresentedCommand connects to the daemon via SSH, runs a streaming
// command, and calls callback for each line of its output. An error from
// callback stops the stream. The function blocks until the daemon closes the
// session, callback fails, or ctx ends.
//
// The client presents the events itself: the function sets the session
// rendering key (EnvCLIRender), so the daemon applies every pipe operation of
// command before its presentation suffix and leaves the suffix to the caller.
// The caller MUST apply that suffix to each line (command.PresentStreamSuffix).
//
// Ending ctx is the caller ending the stream (an operator's Ctrl+C): the
// session closes and the function answers ctx's error, which the caller tells
// from a failure with errors.Is(err, context.Canceled).
func StreamPresentedCommand(ctx context.Context, creds Credentials, command string, callback func(line string) error) error {
	client, err := dialDaemon(creds)
	if err != nil {
		return err
	}
	defer client.Close() //nolint:errcheck // best-effort cleanup

	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	defer session.Close() //nolint:errcheck // best-effort cleanup

	if err := session.Setenv(EnvCLIRender, CLIRenderClient); err != nil {
		return fmt.Errorf("state that this client presents the stream: %w", err)
	}

	stdout, err := session.StdoutPipe()
	if err != nil {
		return fmt.Errorf("stdout pipe: %w", err)
	}

	if err := session.Start(command); err != nil {
		return fmt.Errorf("start command: %w", err)
	}
	// Closing the connection unblocks the scan and the Wait below even when
	// the daemon never answers the channel close. The stop releases the
	// registration when the stream ends first.
	stopOnEnd := context.AfterFunc(ctx, func() {
		client.Close() //nolint:errcheck,gosec // the stream is ending; the scan reports it
	})
	defer stopOnEnd()

	scanner := bufio.NewScanner(stdout)
	// A line ends with exactly one newline and never with `\r\n`. This stream
	// carries the daemon's rendering rather than answer lines, so nothing here
	// states a width; what the split function buys is that a carriage return an
	// operator's data holds reaches the caller (rpc.ScanLinesKeepingReturns).
	//
	// It is NOT rpc.ScanAnswerLines. That one measures a line by the fields it
	// states, and a rendering line that happens to open with a kind word states
	// none: it would be framed at a width nothing wrote, and the byte found
	// there would refuse the whole stream.
	scanner.Split(rpc.ScanLinesKeepingReturns)
	for scanner.Scan() {
		if err := callback(scanner.Text()); err != nil {
			return err
		}
	}

	// Wait for session to complete (server closed connection).
	waitErr := session.Wait()
	if ctxErr := ctx.Err(); ctxErr != nil {
		// The caller ended the stream: whatever the closed session
		// reported is the consequence, not a failure.
		return ctxErr
	}
	if scanErr := scanner.Err(); scanErr != nil {
		return scanErr
	}
	return waitErr
}

// interactiveStdinJoinGrace bounds waiting for the piped stdin copy goroutine
// after session.Wait returns, preventing a hang when a non-closeable reader
// blocks on Read after remote exit.
const interactiveStdinJoinGrace = 200 * time.Millisecond

// ExecInteractiveCommand connects to the daemon via SSH and runs command as a
// live interactive session, returning the remote exit status.
//
// When stdin is an *os.File connected to a terminal, it puts the terminal in
// raw mode (restoring it on return), requests a PTY with the terminal's size,
// and forwards SIGWINCH window changes to the remote session. When stdin is
// not a terminal (piped), it runs command over exec without a PTY and closes
// remote stdin when stdin reaches EOF.
func ExecInteractiveCommand(ctx context.Context, creds Credentials, command string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	client, err := dialDaemonContext(ctx, creds)
	if err != nil {
		return 1, err
	}
	defer client.Close() //nolint:errcheck // best-effort cleanup

	stopOnEnd := context.AfterFunc(ctx, func() {
		client.Close() //nolint:errcheck,gosec // context ended; unblock dialed SSH connection
	})
	defer stopOnEnd()

	return ExecInteractiveCommandOnClient(ctx, client, command, stdin, stdout, stderr)
}

// ExecInteractiveCommandOnClient runs command as a live interactive exec session
// over a borrowed *ssh.Client, returning the remote exit status.
//
// Because client is borrowed, canceling ctx closes ONLY the opened secondary
// *ssh.Session and NEVER closes client.
func ExecInteractiveCommandOnClient(ctx context.Context, client *ssh.Client, command string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if client == nil {
		return 1, opererr.New(
			"SSH client connection is missing",
			"cannot run an interactive command without an authenticated SSH connection",
			"ze ssh",
		)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 1, err
	}

	session, err := client.NewSession()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return 1, fmt.Errorf("create session: %w", ctxErr)
		}
		return 1, fmt.Errorf("create session: %w", err)
	}
	defer session.Close() //nolint:errcheck // best-effort cleanup

	// client is borrowed; cancellation must close only this secondary session,
	// never the shared *ssh.Client.
	stopOnEnd := context.AfterFunc(ctx, func() {
		session.Close() //nolint:errcheck,gosec // context ended; unblock secondary exec session only
	})
	defer stopOnEnd()

	session.Stdout = stdout
	session.Stderr = stderr

	termFile, isFile := stdin.(*os.File)
	if isFile && termFile != nil && term.IsTerminal(int(termFile.Fd())) {
		return runInteractiveTTYSession(ctx, session, command, termFile)
	}
	return runInteractivePipedSession(ctx, session, command, stdin)
}

const ttyStdinBufSize = 4096

func runInteractiveTTYSession(ctx context.Context, session *ssh.Session, command string, tty *os.File) (int, error) {
	fd := int(tty.Fd())
	width, height, err := term.GetSize(fd)
	if err != nil {
		return 1, fmt.Errorf("read terminal size: %w", err)
	}
	termType := os.Getenv("TERM")
	if termType == "" {
		termType = "xterm-256color"
	}
	if err := session.RequestPty(termType, height, width, ssh.TerminalModes{}); err != nil {
		return 1, fmt.Errorf("request pty: %w", err)
	}
	stdinPipe, err := session.StdinPipe()
	if err != nil {
		return 1, fmt.Errorf("stdin pipe: %w", err)
	}
	stopR, stopW, err := os.Pipe()
	if err != nil {
		_ = stdinPipe.Close() //nolint:errcheck // best-effort cleanup
		return 1, fmt.Errorf("stdin wakeup pipe: %w", err)
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		_ = stopW.Close()     //nolint:errcheck // best-effort cleanup
		_ = stopR.Close()     //nolint:errcheck // best-effort cleanup
		_ = stdinPipe.Close() //nolint:errcheck // best-effort cleanup
		return 1, fmt.Errorf("set raw terminal: %w", err)
	}
	defer term.Restore(fd, state) //nolint:errcheck // runs last (LIFO), after stdin worker exits

	if err := session.Start(command); err != nil {
		_ = stopW.Close()     //nolint:errcheck // best-effort cleanup
		_ = stopR.Close()     //nolint:errcheck // best-effort cleanup
		_ = stdinPipe.Close() //nolint:errcheck // best-effort cleanup
		return 1, fmt.Errorf("start command: %w", err)
	}

	stdinDone := make(chan struct{})
	go copyInteractiveTTYStdin(tty, stdinPipe, stopR, stdinDone)
	stopTTYStdin := sync.OnceFunc(func() {
		_ = stopW.Close() //nolint:errcheck // wake waitTTYReadableOrStop
		<-stdinDone
		_ = stopR.Close() //nolint:errcheck // worker exited; safe to close read end
	})
	defer stopTTYStdin()

	changes := make(chan os.Signal, 1)
	signal.Notify(changes, syscall.SIGWINCH)
	defer signal.Stop(changes)
	stopWinch := make(chan struct{})
	winchJoined := make(chan struct{})
	go forwardInteractiveWinch(fd, session, changes, stopWinch, winchJoined)

	waitErr := session.Wait()
	close(stopWinch)
	<-winchJoined
	stopTTYStdin()
	return interactiveSessionExitCode(ctx, waitErr)
}

func runInteractivePipedSession(ctx context.Context, session *ssh.Session, command string, stdin io.Reader) (int, error) {
	stdinPipe, err := session.StdinPipe()
	if err != nil {
		return 1, fmt.Errorf("stdin pipe: %w", err)
	}
	if err := session.Start(command); err != nil {
		return 1, fmt.Errorf("start command: %w", err)
	}

	stdinDone := make(chan struct{})
	go copyInteractivePipedStdin(stdin, stdinPipe, stdinDone)

	waitErr := session.Wait()
	timer := time.NewTimer(interactiveStdinJoinGrace)
	defer timer.Stop()
	select {
	case <-stdinDone:
	case <-timer.C:
	}
	return interactiveSessionExitCode(ctx, waitErr)
}

func forwardInteractiveWinch(fd int, session *ssh.Session, changes <-chan os.Signal, stop, done chan struct{}) {
	defer close(done)
	// This worker lives exactly as long as this interactive exec session.
	for {
		select {
		case <-stop:
			return
		case <-changes:
			width, height, err := term.GetSize(fd)
			if err == nil {
				session.WindowChange(height, width) //nolint:errcheck // disconnect is reported by Wait
			}
		}
	}
}

// copyInteractiveTTYStdin relays bytes from tty to stdinPipe until stopR wakes
// or closes, tty reaches EOF, or stdinPipe rejects writes.
//
// Goroutine lifetime: lives solely until stopR's write end closes or I/O ends;
// caller MUST close stopW and wait on done before closing stopR or restoring tty.
func copyInteractiveTTYStdin(tty *os.File, stdinPipe io.WriteCloser, stopR *os.File, done chan struct{}) {
	defer close(done)
	defer stdinPipe.Close() //nolint:errcheck // closing EOF to remote session

	ttyFd := int(tty.Fd())
	stopFd := int(stopR.Fd())
	buf := make([]byte, ttyStdinBufSize)

	for {
		ttyReady, stopped, err := waitTTYReadableOrStop(ttyFd, stopFd)
		if err != nil {
			return
		}
		if stopped {
			return
		}
		if !ttyReady {
			continue
		}
		n, readErr := tty.Read(buf)
		if n > 0 {
			if _, writeErr := stdinPipe.Write(buf[:n]); writeErr != nil {
				return
			}
		}
		if readErr != nil {
			if errors.Is(readErr, syscall.EAGAIN) {
				continue
			}
			return
		}
	}
}

func copyInteractivePipedStdin(stdin io.Reader, stdinPipe io.WriteCloser, done chan struct{}) {
	defer close(done)
	defer stdinPipe.Close() //nolint:errcheck // closing EOF to remote session
	if stdin == nil {
		return
	}
	_, _ = io.Copy(stdinPipe, stdin) //nolint:errcheck // remote exit or broken pipe ends copy
}

func interactiveSessionExitCode(ctx context.Context, waitErr error) (int, error) {
	if waitErr == nil {
		return 0, nil
	}
	if exitErr, ok := errors.AsType[*ssh.ExitError](waitErr); ok {
		return exitErr.ExitStatus(), nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return 1, ctxErr
	}
	return 1, waitErr
}

// ProtocolSession holds an open SSH session for bidirectional protocol communication.
// The caller reads from Stdout and writes to Stdin to speak the plugin protocol.
// Caller MUST call Close when done to release SSH resources.
type ProtocolSession struct {
	Stdin  io.WriteCloser
	Stdout io.Reader
	stderr *boundedText
	sess   *ssh.Session
	client *ssh.Client
}

// protocolRefusalMax bounds what a session keeps of the daemon's stderr. A
// refusal is a few lines.
const protocolRefusalMax = 64 * 1024

// boundedText keeps the first protocolRefusalMax bytes written to it. NOT safe
// for concurrent use.
type boundedText struct{ text []byte }

// Write keeps what fits and reports the whole write, so the sender never fails.
func (b *boundedText) Write(data []byte) (int, error) {
	room := protocolRefusalMax - len(b.text)
	b.text = append(b.text, data[:min(room, len(data))]...)
	return len(data), nil
}

// Refusal closes the session and answers what the daemon wrote on stderr, which
// is why it refused or ended the session, or "" when it gave no reason. The
// caller MUST have finished with Stdin and Stdout.
func (ps *ProtocolSession) Refusal() string {
	ps.Close() //nolint:errcheck,gosec // best-effort cleanup
	ps.Wait()  //nolint:errcheck,gosec // it joins the stderr copy, and the exit status adds nothing to the text
	return strings.TrimSpace(string(ps.stderr.text))
}

// Close terminates the SSH session and underlying connection.
func (ps *ProtocolSession) Close() error {
	ps.sess.Close()   //nolint:errcheck,gosec // best-effort cleanup
	ps.client.Close() //nolint:errcheck,gosec // best-effort cleanup
	return nil
}

// Wait blocks until the remote command exits.
func (ps *ProtocolSession) Wait() error {
	return ps.sess.Wait()
}

// OpenProtocolSession connects to the daemon via SSH and starts a persistent
// bidirectional session with the given command. Returns stdin (write) and
// stdout (read) pipes for speaking the plugin protocol over the SSH channel.
func OpenProtocolSession(creds Credentials, command string) (*ProtocolSession, error) {
	client, err := dialDaemon(creds)
	if err != nil {
		return nil, err
	}

	session, err := client.NewSession()
	if err != nil {
		client.Close() //nolint:errcheck,gosec // cleanup on error
		return nil, fmt.Errorf("create session: %w", err)
	}

	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close() //nolint:errcheck,gosec // cleanup on error
		client.Close()  //nolint:errcheck,gosec // cleanup on error
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}

	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close() //nolint:errcheck,gosec // cleanup on error
		client.Close()  //nolint:errcheck,gosec // cleanup on error
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}

	stderr := &boundedText{}
	session.Stderr = stderr
	if err := session.Start(command); err != nil {
		session.Close() //nolint:errcheck,gosec // cleanup on error
		client.Close()  //nolint:errcheck,gosec // cleanup on error
		return nil, fmt.Errorf("start command: %w", err)
	}

	return &ProtocolSession{
		Stdin:  stdin,
		Stdout: stdout,
		stderr: stderr,
		sess:   session,
		client: client,
	}, nil
}

// ReadCredentials reads the stored super-admin credentials from a config folder.
// Equivalent to ReadCredentialsWithFlags(dbPath, "").
func ReadCredentials(dbPath string) (Credentials, error) {
	return ReadCredentialsWithFlags(dbPath, "")
}

// ReadCredentialsWithFlags reads SSH credentials and lets the caller supply
// a CLI-flag override for the username. Delegates to ReadCredentialsForRemote
// with empty host/port (follows the default pointer).
//
// Username precedence: cliUser > env ze.ssh.username > zefs.
// Password precedence (super-admin): env ze.ssh.password > zefs hash-as-token.
// Password precedence (other user): env ze.ssh.password > TTY prompt > error.
// Host and port: env > zefs default pointer > 127.0.0.1:2222.
func ReadCredentialsWithFlags(dbPath, cliUser string) (Credentials, error) {
	return ReadCredentialsForRemote(dbPath, cliUser, "", "")
}

// ReadCredentialsForRemote reads SSH credentials for a specific host:port.
// When remoteHost/remotePort are empty, the default pointer is followed.
//
// This variant MAY BLOCK on an interactive password prompt (see readCredentials).
// Callers that cannot accept a prompt -- anything running unattended, and shell
// tab completion in particular -- must use a NoPrompt variant instead.
func ReadCredentialsForRemote(dbPath, cliUser, remoteHost, remotePort string) (Credentials, error) {
	return readCredentials(dbPath, cliUser, remoteHost, remotePort, true)
}

// readCredentials resolves SSH credentials from the zefs store, CLI flags, env,
// and built-in defaults.
//
// allowPrompt decides whether resolution may block on an interactive terminal
// prompt for a password. It is a CALLER policy and is deliberately not inferred
// from the tty state alone: tab completion runs with stdin on the operator's
// terminal, so a tty check would say "prompting is fine" and hang the shell.
// When allowPrompt is false and no non-interactive password source exists,
// resolution fails with an error the caller can degrade on.
//
// The store is one source among several, not a precondition. Only its owner
// can read it. Other users can supply their username and password independently
// through flags, the environment, or an interactive prompt.
func readCredentials(dbPath, cliUser, remoteHost, remotePort string, allowPrompt bool) (Credentials, error) {
	store, err := openStoreIfReadable(dbPath)
	if err != nil && !errors.Is(err, errStoreUnavailable) {
		return Credentials{}, err
	}
	if store != nil {
		defer store.Close() //nolint:errcheck // read-only access
	}

	host, port := remoteHost, remotePort
	if host == "" || port == "" {
		h, p, err := resolveHostPort(store)
		if err != nil {
			return Credentials{}, err
		}
		if host == "" {
			host = h
		}
		if port == "" {
			port = p
		}
	}

	// Empty when there is no store, or the store holds no entry for this
	// host/port. Either way the flag and env may still name the user.
	zefsUser, err := storedUsername(store, host, port)
	if err != nil {
		return Credentials{}, err
	}

	username := resolveUsername(cliUser, zefsUser)
	if username == "" {
		return Credentials{}, fmt.Errorf(
			"no credentials for %s:%s: no stored username and none supplied "+
				"(pass --user <name> with ze.ssh.password set, or run ze init)", host, port)
	}

	// Only a stored username can be the super-admin. Without this guard an empty
	// username would compare equal to an empty zefsUser and send resolvePassword
	// down the hash-as-token path with no store to read.
	isSuperAdmin := zefsUser != "" && username == zefsUser

	password, err := resolvePassword(store, username, host, port, isSuperAdmin, allowPrompt)
	if err != nil {
		return Credentials{}, err
	}

	return Credentials{
		Host:     host,
		Port:     port,
		Username: username,
		Auth:     password,
	}, nil
}

// errStoreUnavailable reports that the credential store is simply not available
// to this user -- absent, or owned by someone else. Resolution continues without
// it; it is not a failure on its own.
var errStoreUnavailable = errors.New("credential store unavailable")

// openStoreIfReadable opens the credential store, returning errStoreUnavailable
// when no store path is selected, the store is missing, or this user cannot
// read it. An unselected path MUST NOT be interpreted as the current directory.
//
// Any other failure is returned as-is. A corrupt or truncated store is a real
// problem and must surface as one -- silently downgrading it to "no credentials"
// would turn a loud bug into a confusing authentication failure. That includes
// storage.ErrPermissions: it wraps fs.ErrPermission, but it names an unsafe
// node or mode INSIDE the store, with the repair, and the operator must see it.
// Only a bare fs.ErrPermission says this user lacks access.
func openStoreIfReadable(dbPath string) (storage.Storage, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("%w: no local credential store path was selected", errStoreUnavailable)
	}
	store, err := storage.OpenReadOnly(dbPath, dbPath)
	switch {
	case err == nil:
		return store, nil
	case errors.Is(err, storage.ErrPermissions):
		return nil, fmt.Errorf("open database: %w", err)
	case errors.Is(err, storage.ErrNoStore), errors.Is(err, fs.ErrPermission):
		return nil, fmt.Errorf("%w: %s", errStoreUnavailable, dbPath)
	default:
		return nil, fmt.Errorf("open database: %w", err)
	}
}

// storedUsername returns the super-admin username recorded for host:port, or ""
// when there is no store or no entry for that target.
func storedUsername(store storage.Storage, host, port string) (string, error) {
	if store == nil {
		return "", nil
	}
	user, err := readKey(store, zefs.KeySSHUsername.Key(host, port))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return user, err
}

// resolveUsername picks a username from the CLI flag, env, or zefs in order.
// Comparison is exact (case- and whitespace-sensitive) to match SSH server
// semantics: `--user "admin "` (trailing space) is a different user than the
// zefs `admin` and will exercise the non-super-admin password path.
func resolveUsername(cliUser, zefsUser string) string {
	if cliUser != "" {
		return cliUser
	}
	if v := env.Get("ze.ssh.username"); v != "" {
		return v
	}
	return zefsUser
}

// resolvePassword returns the SSH credential to send. Super-admin can fall
// back to the zefs hash-as-token; other users must supply a real password
// (env or interactive prompt) because only their bcrypt hash lives in YANG.
//
// allowPrompt is the caller's policy on blocking for input; see readCredentials.
// A false value turns the prompt into an error, which is what lets unattended
// callers degrade instead of hanging.
func resolvePassword(store storage.Storage, username, host, port string, isSuperAdmin, allowPrompt bool) (string, error) {
	if v := env.Get("ze.ssh.password"); v != "" {
		return v, nil
	}
	if isSuperAdmin {
		return readKey(store, zefs.KeySSHPassword.Key(host, port))
	}
	if allowPrompt && isStdinTTY() {
		return passwordPrompter(username)
	}
	return "", fmt.Errorf("no password source for user %q (set ze.ssh.password or run interactively)", username)
}

// isStdinTTY and passwordPrompter are the two seams that let tests drive the
// prompt decision without a real terminal.
//
// They are package-level vars that only tests ever assign, so a test that
// replaces one MUST NOT call t.Parallel: parallel tests in this package would
// race on the assignment, and the race is silent (a stale func value, not a
// crash). Use stubPromptPolicy in client_test.go, which swaps both and restores
// them via t.Cleanup. Nothing in production writes to either.

// isStdinTTY reports whether stdin is a terminal.
var isStdinTTY = func() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

// passwordPrompter indirects promptPassword so tests can assert whether the
// prompt path was taken.
var passwordPrompter = promptPassword

// promptPassword reads a password from the terminal without echo.
func promptPassword(username string) (string, error) {
	fmt.Fprintf(os.Stderr, "password for %s: ", username)
	pw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	return string(pw), nil
}

// resolveHostPort picks host and port from env, zefs default pointer, or built-in defaults.
// Env overrides are treated as a pair: setting either env var bypasses the default pointer
// entirely (the unset var gets the built-in default, not the pointer's value).
func resolveHostPort(store storage.Storage) (string, string, error) {
	envHost := env.Get("ze.ssh.host")
	envPort := env.Get("ze.ssh.port")
	if envHost != "" || envPort != "" {
		if envHost == "" {
			envHost = defaultHost
		}
		if envPort == "" {
			envPort = defaultPort
		}
		return envHost, envPort, nil
	}
	if store == nil {
		return defaultHost, defaultPort, nil
	}
	dflt, err := readKey(store, zefs.KeySSHDefault.Pattern)
	if errors.Is(err, fs.ErrNotExist) {
		return defaultHost, defaultPort, nil
	}
	if err != nil {
		return "", "", err
	}
	parts := strings.SplitN(dflt, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid stored SSH default %q", dflt)
	}
	return parts[0], parts[1], nil
}

func readKey(store storage.Storage, key string) (string, error) {
	data, err := store.ReadFile(key)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", key, err)
	}
	return string(data), nil
}

// hostKeyCallback retains local trust and explicit insecure opt-in. Every
// other target uses the operator's OpenSSH known_hosts trust file.
func hostKeyCallback(target string) (ssh.HostKeyCallback, error) {
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		host = target
	}
	switch host {
	case "127.0.0.1", "::1", "localhost":
		return ssh.InsecureIgnoreHostKey(), nil //nolint:gosec // ze owns the host; localhost resolution trusted
	default:
		if env.IsEnabled("ze.ssh.insecure") {
			return ssh.InsecureIgnoreHostKey(), nil //nolint:gosec // explicit opt-in via ze.ssh.insecure
		}
		return knownHostKeyCallback(target)
	}
}

// ResolveStoreDir uses the daemon's config-path, environment, and default precedence.
func ResolveStoreDir(configPath string) string {
	return resolve.StoreDir(configPath)
}

// LoadCredentialsNoPrompt reads the credentials LoadCredentialsWithFlags reads
// with no username override, for callers that must never block on input,
// however interactive the terminal happens to look.
//
// Shell tab completion is the motivating case: it runs with stdin attached to
// the operator's terminal, so the tty check in resolvePassword would happily
// prompt and freeze the shell mid-completion. Resolution here fails with
// "no password source" instead, letting the caller degrade quietly.
func LoadCredentialsNoPrompt() (Credentials, error) {
	return ReadCredentialsNoPrompt(ResolveStoreDir(""))
}

// ReadCredentialsNoPrompt is LoadCredentialsNoPrompt over the store in the
// config folder dbPath rather than the default one. A local command acting on
// a store the operator named with --path reaches the daemon that owns that
// store, so it reads that store's credentials and address, never the default
// store's.
func ReadCredentialsNoPrompt(dbPath string) (Credentials, error) {
	return readCredentials(dbPath, "", "", "", false)
}

// DaemonAddress answers the host and port this client dials to reach the
// daemon, resolved as LoadCredentialsWithFlags resolves them (the ze.ssh.host and
// ze.ssh.port env pair, then the store's default pointer, then the built-in
// default), without reading any credential. A caller that must tell "no
// daemon listens" from "this account cannot log in" probes this address
// before it loads credentials (ProbeDaemon): the local ze doctor does.
func DaemonAddress() (host, port string, err error) {
	return DaemonAddressOf(ResolveStoreDir(""))
}

// DaemonAddressOf is DaemonAddress over the store in the config folder dbPath,
// for the same reason ReadCredentialsNoPrompt takes one.
func DaemonAddressOf(dbPath string) (host, port string, err error) {
	store, err := openStoreIfReadable(dbPath)
	if err != nil && !errors.Is(err, errStoreUnavailable) {
		return "", "", err
	}
	if store != nil {
		defer store.Close() //nolint:errcheck // read-only access
	}
	return resolveHostPort(store)
}

// daemonProbeTimeout bounds the TCP connect that tells "no daemon listens"
// from "this account cannot log in". A listener on the same host answers a
// connect at once; the bound is for an address that drops the SYN.
const daemonProbeTimeout = 2 * time.Second

// ProbeDaemon connects to the daemon's SSH listener at address (host:port) and
// closes the connection at once: a refused or timed-out connect means no
// daemon listens there. It reads no credential and logs in to nothing, so a
// caller runs it before it loads credentials and gives each failure its own
// fix.
func ProbeDaemon(address string) error {
	host, _, splitErr := net.SplitHostPort(address)
	if splitErr != nil {
		host = address
	}
	var subCmd textbuf.Buffer
	subCmd.Str("cli --host ").Str(host)
	cleanupDNS, dnsErr := resolvecli.EnsureOfflineDNS(resolvecli.OfflineDNSOptions{
		OfflineCommand:        subCmd.String(),
		OfflineAddressCommand: "ze cli --host 192.0.2.1",
	})
	if dnsErr != nil {
		return dnsErr
	}
	defer cleanupDNS()

	ctx, cancel := context.WithTimeout(context.Background(), daemonProbeTimeout)
	defer cancel()

	dialer := &network.RealDialer{Timeout: daemonProbeTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	conn.Close() //nolint:errcheck // the probe only needed the connect to succeed
	return nil
}

// LoadCredentialsWithFlags reads SSH credentials from the default zefs
// database, applying a CLI-flag username override when non-empty.
// See ReadCredentialsWithFlags for the full precedence rules.
func LoadCredentialsWithFlags(cliUser string) (Credentials, error) {
	dbPath := ResolveStoreDir("")
	return ReadCredentialsWithFlags(dbPath, cliUser)
}

// LoadCredentialsForRemote reads SSH credentials for a specific remote
// host:port, using the optional default store and explicit credentials. A
// standalone executable needs no installation prefix for --remote login.
func LoadCredentialsForRemote(cliUser, host, port string) (Credentials, error) {
	dbPath := ResolveStoreDir("")
	return ReadCredentialsForRemote(dbPath, cliUser, host, port)
}
