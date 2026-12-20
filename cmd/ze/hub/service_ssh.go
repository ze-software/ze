// Design: docs/architecture/hub-architecture.md -- infrastructure server setup
// Related: session_factory.go -- builds the session model factory this file wires in
//
// The ssh side of the compile-out seam (see ssh_infra.go): the build + post-
// start wiring implementations that touch internal/component/ssh. Compiled only
// under //go:build ze_ssh; absent the tag this file is not built, the seam vars
// stay nil (register_ssh.go is also gated), and the ssh server is dropped.

//go:build ze_ssh

package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	"github.com/ze-software/ze/internal/core/audit"
	coreenv "github.com/ze-software/ze/internal/core/env"
)

var (
	errNoCommandProvided      = errors.New("no command provided")
	errStatusErrorNoMessage   = errors.New("command reported status=error")
	errInteractiveUnavailable = errors.New("interactive sessions not available (daemon still starting)")
)

const (
	cliInteractiveReadBufSize = 16 * 1024
	cliInteractiveJoinGrace   = 200 * time.Millisecond
)

// sshMissingSessionPolicy denies every command. Its zero value is valid and
// prevents an absent authenticated policy from selecting daemon fallback rights.
type sshMissingSessionPolicy struct{}

func (sshMissingSessionPolicy) Authorize(string, string, string, bool) bool { return false }

func sshSessionPolicy(authorizer plugin.Authorizer) plugin.Authorizer {
	if authorizer == nil {
		return sshMissingSessionPolicy{}
	}
	return authorizer
}

// sshStreamingExecutorFactory is the exec-channel stream executor of the
// daemon's SSH server: execMiddleware hands it the line as typed, its pipe
// chain included, and the rendering the session stated. It reads the line as
// Dispatch reads a one-shot line (Dispatcher.ReadStreamLine), so a view word
// or a default-selector value is its pipe stage, then accounts and authorizes
// the line as read, chain
// tokens included (the dispatcher reads them through
// command.TypedLineTokens); a line the read refuses is accounted as typed and
// refused before authorization, as Dispatch refuses it. It then looks the stream up
// from that same line through the one lookup, which hands the handler the
// operations the monitor declares and runs the residual chain over each event
// (pluginserver.GetStreamingHandlerRendered). With the client's rendering key
// the daemon still applies every operation before the presentation suffix.
func sshStreamingExecutorFactory(apiServer *pluginserver.Server, d *pluginserver.Dispatcher) zessh.StreamingExecutorFactory {
	return func(username, remoteAddr string, authorizer plugin.Authorizer) zessh.StreamingExecutor {
		return func(ctx context.Context, w io.Writer, request zessh.StreamRequest) error {
			stream, err := admitSSHStream(d, sshStreamCaller(ctx, apiServer, username, remoteAddr, authorizer), request)
			if err != nil {
				return err
			}
			defer stream.end()
			return stream.handler(ctx, apiServer, w, username, stream.args)
		}
	}
}

// sshStreamCaller is the command context an SSH session's stream line is
// accounted and authorized under: the session's own identity and the policy
// its authentication bound, as its normal commands are.
func sshStreamCaller(ctx context.Context, apiServer *pluginserver.Server, username, remoteAddr string, authorizer plugin.Authorizer) *pluginserver.CommandContext {
	return &pluginserver.CommandContext{
		Server:         apiServer,
		RequestContext: ctx,
		Username:       username,
		RemoteAddr:     remoteAddr,
		// An SSH session is an operator, authenticated as Username above.
		Authorizer: sshSessionPolicy(authorizer),
		Sender:     plugin.OperatorSender(),
	}
}

// sshAdmittedStream is a stream line an SSH session admitted: read once,
// accounted, authorized and looked up (admitSSHStream). The caller runs
// handler with args, and MUST call end once, after the handler returned, to
// close the accounting interval the admission opened.
type sshAdmittedStream struct {
	line    command.StreamLine
	handler pluginserver.StreamingHandler
	args    command.ValidatedArgs
	end     func()
}

// admitSSHStream is the admission every SSH stream shares, the exec channel's
// (sshStreamingExecutorFactory) and the interactive session's
// (sshMonitorSessionFactory): it reads the line once, as Dispatch reads a
// one-shot line, accounts and authorizes the line as read, and looks the
// handler up from that same line (pluginserver.GetStreamingHandlerRendered).
// A line it refuses is the error, its accounting interval already closed, and
// no handler runs.
func admitSSHStream(d *pluginserver.Dispatcher, cmdCtx *pluginserver.CommandContext, request zessh.StreamRequest) (*sshAdmittedStream, error) {
	input := request.Line
	if input == "" {
		return nil, errNoCommandProvided
	}
	// The line is read once, as Dispatch reads a one-shot line; the line
	// accounted, authorized and run is that line as read.
	line, readErr := d.ReadStreamLine(input, request.Rendering)
	accounted := input
	if readErr == nil {
		accounted = line.Text()
	}
	// RFC 8907 Section 8.3 requires a record for every command, including a
	// command that the read, authorization or lookup refuses; a refused read
	// is accounted as typed.
	end := d.BeginAccounting(cmdCtx, accounted)
	if readErr != nil {
		end()
		return nil, readErr
	}
	// Streaming commands are currently monitor-style read-only commands. They
	// still must pass through the same AAA authorizer/accountant as normal SSH
	// commands; future write-capable streaming commands need explicit registry
	// metadata instead of this read-only default.
	if !d.IsAuthorized(cmdCtx, accounted, true) {
		end()
		return nil, pluginserver.ErrUnauthorized
	}
	// Route R8: the arguments are judged against the model's leaves before
	// the stream starts, and the handler runs on the judged tokens only.
	handler, validated, argErr := pluginserver.GetStreamingHandlerRendered(&line)
	if argErr != nil {
		end()
		return nil, argErr
	}
	if handler == nil {
		end()
		return nil, fmt.Errorf("unknown streaming command: %q", input)
	}
	return &sshAdmittedStream{line: line, handler: handler, args: validated, end: end}, nil
}

// sshBuildImpl builds, wires, and starts the single unified hub-owned SSH
// server from generic infra inputs and returns it as the opaque sshServer
// handle (nil on config/start error). All executors, streaming, monitor,
// line resolver, plugin protocol, session model, and lazy login warnings are
// wired BEFORE Start opens the listening socket.
func sshBuildImpl(in *sshBuildInputs) sshServer {
	log := in.Log
	configDir := in.ConfigDir
	if configDir == "" {
		configDir = coreenv.Get("ze.config.dir")
	}

	cfg := zessh.Config{
		Listen:        in.Config.Listen,
		ListenAddrs:   in.Config.ListenAddrs,
		HostKeyPath:   in.Config.HostKeyPath,
		HostCertPath:  in.Config.HostCertPath,
		IdleTimeout:   in.Config.IdleTimeout,
		MaxSessions:   in.Config.MaxSessions,
		Users:         in.Users,
		UsersFunc:     in.UsersFunc,
		Authenticator: in.Authenticator,
		Authorizer:    in.Authorizer,
		AuditRecorder: in.Recorder,
		ConfigDir:     configDir,
		Storage:       in.Storage,
		ConfigPath:    in.ConfigPath,
		SourceAccess:  in.SourceAccess,
	}

	srv, sshErr := zessh.NewServer(cfg)
	if sshErr != nil {
		log.Warn("SSH server config error", "error", sshErr)
		return nil
	}
	if err := registerSSHConfigUpload(srv, in.ConfigOwner, in.Recorder); err != nil {
		panic("BUG: SSH configuration upload registration failed: " + err.Error())
	}
	if reg := registry.GetMetricsRegistry(); reg != nil {
		zessh.SetPanicMetrics(reg)
	}

	sessionParams := infra.HookParams{
		ConfigDir:  configDir,
		ConfigPath: in.ConfigPath,
		Store:      in.Storage,
		APIServer:  func() *pluginserver.Server { return in.APIServer },
	}
	var reloadFn func() error
	if in.ConfigOwner != nil {
		sessionParams.RunningConfig = in.ConfigOwner.runningConfig
		reloadFn = func() error {
			return in.ConfigOwner.Reload(context.Background())
		}
	}
	baseModelFactory := buildSessionModelFactory(srv, sessionParams, in.Recorder, reloadFn)
	srv.SetSessionModelFactory(wrapSessionModelWithInteractive(baseModelFactory, func() *pluginserver.Server { return in.APIServer }))
	wireSSHServer(srv, in.APIServer, in.Callbacks)

	if startErr := srv.Start(context.Background(), nil, nil); startErr != nil {
		log.Warn("SSH server failed to start", "error", startErr)
		return nil
	}
	log.Info("SSH server listening", "address", srv.Address())
	if in.EphemeralFile != "" {
		if writeErr := os.WriteFile(in.EphemeralFile, []byte(srv.Address()), 0o600); writeErr != nil {
			log.Warn("failed to write ephemeral SSH address", "error", writeErr)
		}
	}
	return srv
}

// wireSSHServer wires command executors, streaming, monitor, line resolver,
// ad-hoc plugin protocol, and lazy reactor login warnings onto sshSrv using
// apiServer and its shared dispatcher. Safe to call when apiServer is nil
// (unit tests exercising construction without a dispatcher).
func wireSSHServer(sshSrv *zessh.Server, apiServer *pluginserver.Server, callbacks *hubReactorCallbacks) {
	if sshSrv == nil {
		return
	}
	if apiServer == nil {
		return
	}
	d := apiServer.Dispatcher()
	if d == nil {
		return
	}

	sshSrv.SetExecutorFactory(func(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer) zessh.CommandExecutor {
		return func(input string) (*plugin.RenderedResponse, error) {
			ctx := &pluginserver.CommandContext{
				Server:         apiServer,
				RequestContext: sessionCtx,
				Username:       username,
				RemoteAddr:     remoteAddr,
				// An SSH session is an operator, authenticated as Username above.
				Authorizer: sshSessionPolicy(authorizer),
				Sender:     plugin.OperatorSender(),
				// Every caller of a zessh.CommandExecutor renders the
				// residual chain itself (zessh.CommandExecutor).
				RendersResidualChain: true,
			}
			resp, err := d.Dispatch(ctx, input)
			if err != nil {
				return &plugin.RenderedResponse{Response: resp}, err
			}
			if resp == nil {
				return &plugin.RenderedResponse{}, nil
			}
			if _, generated := plugin.RecordRows(resp); generated {
				// A row generator is walked once, and the SSH exec channel
				// walks it as it renders. Flattening it here would consume the
				// rows the answer is made of and leave the channel writing an
				// answer of none.
				return &plugin.RenderedResponse{Response: resp}, responseExecErr(resp, "")
			}
			formatted := callbacks.FormatResponseData(resp.Data)
			return &plugin.RenderedResponse{Output: formatted, Response: resp}, responseExecErr(resp, formatted)
		}
	})
	sshSrv.SetStreamingExecutorFactory(sshStreamingExecutorFactory(apiServer, d))
	sshSrv.SetInteractiveMatcher(sshInteractiveMatcher(apiServer))
	sshSrv.SetInteractiveExecutorFactory(sshInteractiveExecutorFactory(apiServer))
	// The exec formatter and every session model read a line with the
	// resolver of the dispatcher that runs it.
	sshSrv.SetLineResolver(d.LineResolver())
	// An interactive session's monitor runs the typed command's own streaming
	// handler through the admission the exec stream uses.
	sshSrv.SetMonitorFactory(sshMonitorSessionFactory(apiServer, d))
	sshSrv.SetPluginProtocolFunc(func(ctx context.Context, reader io.ReadCloser, writer io.WriteCloser) error {
		return apiServer.HandleAdHocPluginSession(reader, writer)
	})
	sshSrv.SetLoginWarnings(func() []contract.LoginWarning {
		bw := callbacks.CollectLoginWarnings(apiServer.Reactor())
		warnings := make([]contract.LoginWarning, len(bw))
		for i, w := range bw {
			warnings[i] = contract.LoginWarning{Message: w.Message, Command: w.Command}
		}
		return warnings
	})
}

// responseExecErr maps a dispatched Response's Status to the error
// CommandExecutor must return, so ssh.go's exec middleware maps the SSH
// session to the correct exit code. Many handlers deliberately return
// Status:StatusError with a nil Go error -- an operational failure encoded
// in the Response, not a Go error (e.g. as112's handleAS112Health returns
// {"healthy":false} with Status:StatusError, no Go error, when a health
// query legitimately fails). Without this mapping, d.Dispatch's nil error
// made the executor always return (formatted, nil), so a real `ze cli -c
// "..."` invocation over SSH always exited 0 regardless of Status -- silently
// breaking any script (a BGP healthcheck probe, in particular) that relies on
// the process exit code to detect an operational failure.
//
// A plugin's completed answer states its own outcome, so its error is the one
// the console and the web read (plugin.ResponseJSON), for an answer that
// stopped or refused rows beside good ones too. formatted is never that error:
// a session shows the answer above it.
func responseExecErr(resp *plugin.Response, formatted string) error {
	if _, completed := resp.RecordAnswerMetadata(); completed {
		_, failure := plugin.ResponseJSON(resp, nil)
		return failure
	}
	if resp.Status != plugin.StatusError {
		return nil
	}
	if resp.Error != "" {
		return errors.New(resp.Error)
	}
	if formatted != "" {
		return errors.New(formatted)
	}
	return errStatusErrorNoMessage
}

// sshInteractiveMatcher checks both static and Stage 1 dynamic interactive
// commands registered on apiServer.Sessions().
func sshInteractiveMatcher(apiServer *pluginserver.Server) zessh.InteractiveMatcher {
	return func(input string) bool {
		if sessions := apiServer.Sessions(); sessions != nil {
			return sessions.IsInteractiveCommand(input)
		}
		return pluginserver.IsInteractiveCommand(input)
	}
}

func sshInteractiveCaller(ctx context.Context, apiServer *pluginserver.Server, username, remoteAddr string, authorizer plugin.Authorizer) *pluginserver.CommandContext {
	return &pluginserver.CommandContext{
		Server:         apiServer,
		RequestContext: ctx,
		Username:       username,
		RemoteAddr:     remoteAddr,
		Surface:        audit.SSH,
		Authorizer:     sshSessionPolicy(authorizer),
		Sender:         plugin.OperatorSender(),
	}
}

func sshInteractiveStreamFromServer(stream pluginserver.InteractiveStream) zessh.InteractiveStream {
	switch stream {
	case pluginserver.InteractiveStreamPTY:
		return zessh.InteractiveStreamPTY
	case pluginserver.InteractiveStreamStdout:
		return zessh.InteractiveStreamStdout
	case pluginserver.InteractiveStreamStderr:
		return zessh.InteractiveStreamStderr
	case pluginserver.InteractiveStreamUnspecified:
		return zessh.InteractiveStreamUnspecified
	}
	return zessh.InteractiveStreamUnspecified
}

// sshInteractiveSessionAdapter adapts pluginserver.InteractiveSession to
// zessh.InteractiveSession so internal/component/ssh stays decoupled from
// plugin/server session types.
type sshInteractiveSessionAdapter struct {
	sess *pluginserver.InteractiveSession
}

func (a *sshInteractiveSessionAdapter) WriteInput(data []byte) error {
	return a.sess.WriteInput(data)
}

func (a *sshInteractiveSessionAdapter) CloseInput() error {
	return a.sess.CloseInput()
}

func (a *sshInteractiveSessionAdapter) Resize(cols, rows int) error {
	return a.sess.Resize(cols, rows)
}

func (a *sshInteractiveSessionAdapter) Signal(sig string) error {
	parsed, err := pluginserver.ParseInteractiveSignal(sig)
	if err != nil {
		return err
	}
	return a.sess.Signal(parsed)
}

func (a *sshInteractiveSessionAdapter) Close(reason string) error {
	parsed, err := pluginserver.ParseInteractiveEndReason(reason)
	if err != nil {
		parsed = pluginserver.InteractiveEndClientClosed
	}
	return a.sess.Close(parsed)
}

func (a *sshInteractiveSessionAdapter) Wait() zessh.InteractiveExit {
	exit := a.sess.Wait()
	out := zessh.InteractiveExit{
		ExitStatus: exit.ExitStatus,
		Reason:     exit.Reason.String(),
		Err:        exit.Err,
	}
	if exit.Signal != pluginserver.InteractiveSignalUnspecified {
		out.Signal = exit.Signal.String()
	}
	return out
}

func sshInteractiveExecutorFactory(apiServer *pluginserver.Server) zessh.InteractiveExecutorFactory {
	return func(username, remoteAddr string, authorizer plugin.Authorizer) zessh.InteractiveExecutor {
		return func(ctx context.Context, req zessh.InteractiveRequest, out zessh.InteractiveOutputFunc) (zessh.InteractiveSession, error) {
			sessions := apiServer.Sessions()
			if sessions == nil {
				return nil, errInteractiveUnavailable
			}
			cmdCtx := sshInteractiveCaller(ctx, apiServer, username, remoteAddr, authorizer)
			openOpts := pluginserver.InteractiveOpenOptions{
				CommandLine: req.CommandLine,
				Output: func(stream pluginserver.InteractiveStream, data []byte) error {
					return out(sshInteractiveStreamFromServer(stream), data)
				},
			}
			if req.Terminal != nil {
				openOpts.Terminal = &pluginserver.InteractiveTerminal{
					Term: req.Terminal.Term,
					Cols: req.Terminal.Cols,
					Rows: req.Terminal.Rows,
				}
			}
			sess, err := sessions.Open(cmdCtx, openOpts)
			if err != nil {
				return nil, err
			}
			return &sshInteractiveSessionAdapter{sess: sess}, nil
		}
	}
}

// wrapSessionModelWithInteractive wires cli.Model.SetInteractiveRunner onto
// models produced by base so interactive commands typed at the ze cli prompt
// release and restore the terminal through pluginServer.Sessions().
func wrapSessionModelWithInteractive(base zessh.SessionModelFactory, apiServerFn func() *pluginserver.Server) zessh.SessionModelFactory {
	return func(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer, request zessh.SessionRequest) (tea.Model, error) {
		model, err := base(sessionCtx, username, remoteAddr, authorizer, request)
		if err != nil {
			return nil, err
		}
		m, ok := model.(cli.Model)
		// refuse-by-default: guards sshBuildImpl -- non-cli.Model tea models keep their existing behavior without interactive hand-off.
		if !ok {
			return model, nil
		}
		m.SetInteractiveRunner(
			func(input string) bool {
				srv := apiServerFn()
				if srv == nil {
					return pluginserver.IsInteractiveCommand(input)
				}
				return sshInteractiveMatcher(srv)(input)
			},
			func(ctx context.Context, commandLine string, cols, rows int, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
				srv := apiServerFn()
				if srv == nil {
					return 1, errInteractiveUnavailable
				}
				return runCLIInteractiveSession(ctx, srv, username, remoteAddr, authorizer, commandLine, cols, rows, stdin, stdout, stderr)
			},
		)
		return m, nil
	}
}

type inputDiverter interface {
	DivertInput(writeFn func([]byte) error, eofFn func() error) func()
}

func cliInteractiveEndNotice(reason pluginserver.InteractiveEndReason) string {
	switch reason {
	case pluginserver.InteractiveEndIdleTimeout:
		return "session closed: idle timeout reached (configure container shell idle-timeout)\n"
	case pluginserver.InteractiveEndAbsoluteTimeout:
		return "session closed: absolute timeout reached (configure container shell absolute-timeout)\n"
	case pluginserver.InteractiveEndOperatorClosed:
		return "session closed by operator\n"
	case pluginserver.InteractiveEndContainerStopped:
		return "session closed: container stopped\n"
	case pluginserver.InteractiveEndDaemonStopping:
		return "session closed: daemon stopping\n"
	case pluginserver.InteractiveEndPluginStopped:
		return "session closed: plugin stopped\n"
	case pluginserver.InteractiveEndUnspecified,
		pluginserver.InteractiveEndExited,
		pluginserver.InteractiveEndSignaled,
		pluginserver.InteractiveEndClientClosed,
		pluginserver.InteractiveEndError:
		return ""
	default:
		return ""
	}
}

func runCLIInteractiveSession(
	ctx context.Context,
	apiServer *pluginserver.Server,
	username, remoteAddr string,
	authorizer plugin.Authorizer,
	commandLine string,
	cols, rows int,
	stdin io.Reader,
	stdout, stderr io.Writer,
) (int, error) {
	sessions := apiServer.Sessions()
	if sessions == nil {
		return 1, errInteractiveUnavailable
	}
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	var outMu sync.Mutex
	outputFn := func(stream pluginserver.InteractiveStream, data []byte) error {
		outMu.Lock()
		defer outMu.Unlock()
		switch stream {
		case pluginserver.InteractiveStreamPTY, pluginserver.InteractiveStreamStdout:
			if stdout == nil {
				return nil
			}
			_, err := stdout.Write(data)
			return err
		case pluginserver.InteractiveStreamStderr:
			if stderr == nil {
				return nil
			}
			_, err := stderr.Write(data)
			return err
		case pluginserver.InteractiveStreamUnspecified:
			return errors.New("interactive output stream is unspecified")
		}
		return errors.New("unknown interactive output stream")
	}

	cmdCtx := sshInteractiveCaller(ctx, apiServer, username, remoteAddr, authorizer)
	sess, err := sessions.Open(cmdCtx, pluginserver.InteractiveOpenOptions{
		CommandLine: commandLine,
		Terminal: &pluginserver.InteractiveTerminal{
			Term: "xterm-256color",
			Cols: cols,
			Rows: rows,
		},
		Output: outputFn,
	})
	if err != nil {
		return 1, err
	}

	stopRelays := make(chan struct{})
	ctxDone := make(chan struct{})
	go watchCLIInteractiveContext(ctx, sess, stopRelays, ctxDone)

	var (
		restoreInput func()
		stdinDone    chan struct{}
	)
	if div, ok := stdin.(inputDiverter); ok {
		restoreInput = div.DivertInput(sess.WriteInput, sess.CloseInput)
	} else {
		stdinDone = make(chan struct{})
		go relayCLIInteractiveStdin(stdin, sess, stdinDone)
	}

	exit := sess.Wait()
	close(stopRelays)
	<-ctxDone

	if restoreInput != nil {
		restoreInput()
	} else {
		timer := time.NewTimer(cliInteractiveJoinGrace)
		defer timer.Stop()
		select {
		case <-stdinDone:
		case <-timer.C:
		}
	}

	if notice := cliInteractiveEndNotice(exit.Reason); notice != "" && stderr != nil {
		outMu.Lock()
		_, _ = io.WriteString(stderr, notice) //nolint:errcheck // best-effort close notice
		outMu.Unlock()
	}

	if exit.Signal != pluginserver.InteractiveSignalUnspecified {
		if sigNum := cliInteractiveSignalNumber(exit.Signal); sigNum > 0 {
			return 128 + sigNum, exit.Err
		}
		return 1, exit.Err
	}
	if exit.Err != nil && exit.ExitStatus == 0 {
		return 1, exit.Err
	}
	return exit.ExitStatus, nil
}

func cliInteractiveSignalNumber(sig pluginserver.InteractiveSignal) int {
	switch sig {
	case pluginserver.InteractiveSignalHUP:
		return int(syscall.SIGHUP)
	case pluginserver.InteractiveSignalINT:
		return int(syscall.SIGINT)
	case pluginserver.InteractiveSignalQUIT:
		return int(syscall.SIGQUIT)
	case pluginserver.InteractiveSignalKILL:
		return int(syscall.SIGKILL)
	case pluginserver.InteractiveSignalUSR1:
		return int(syscall.SIGUSR1)
	case pluginserver.InteractiveSignalUSR2:
		return int(syscall.SIGUSR2)
	case pluginserver.InteractiveSignalTERM:
		return int(syscall.SIGTERM)
	case pluginserver.InteractiveSignalCONT:
		return int(syscall.SIGCONT)
	case pluginserver.InteractiveSignalSTOP:
		return int(syscall.SIGSTOP)
	case pluginserver.InteractiveSignalWINCH:
		return int(syscall.SIGWINCH)
	case pluginserver.InteractiveSignalUnspecified:
		return 0
	}
	return 0
}

func watchCLIInteractiveContext(ctx context.Context, sess *pluginserver.InteractiveSession, stopRelays, done chan struct{}) {
	defer close(done)
	select {
	case <-stopRelays:
	case <-ctx.Done():
		_ = sess.Close(pluginserver.InteractiveEndClientClosed) //nolint:errcheck // best-effort close on disconnect
	}
}

func relayCLIInteractiveStdin(r io.Reader, sess *pluginserver.InteractiveSession, done chan struct{}) {
	defer close(done)
	if r == nil {
		_ = sess.CloseInput() //nolint:errcheck // session may already be closing
		return
	}
	buf := make([]byte, cliInteractiveReadBufSize)
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			if writeErr := sess.WriteInput(buf[:n]); writeErr != nil {
				return
			}
		}
		if readErr != nil {
			if errors.Is(readErr, os.ErrDeadlineExceeded) {
				return
			}
			if errors.Is(readErr, io.EOF) {
				_ = sess.CloseInput() //nolint:errcheck // session may already be closing
			}
			return
		}
	}
}
