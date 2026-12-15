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
	"time"

	"github.com/ze-software/ze/internal/component/config/infra"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	coreenv "github.com/ze-software/ze/internal/core/env"
)

var errNoCommandProvided = errors.New("no command provided")
var errStatusErrorNoMessage = errors.New("command reported status=error")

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

// standaloneSSHExecutorFactory is the exec-channel executor of the standalone
// SSH server (sshBuildStandaloneImpl): each session's lines go to dispatch
// under the session's own identity.
func standaloneSSHExecutorFactory(dispatch plugin.CommandDispatcher) zessh.CommandExecutorFactory {
	return func(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer) zessh.CommandExecutor {
		return func(input string) (*plugin.RenderedResponse, error) {
			// Answer rather than JSON: the exec channel renders a row
			// generator itself, and Records is walked once. Every caller of
			// a zessh.CommandExecutor renders the residual chain itself.
			return dispatch.Answer(sessionCtx, plugin.CallerIdentity{
				Username: username, RemoteAddr: remoteAddr, Authorizer: sshSessionPolicy(authorizer),
				RendersResidualChain: true,
			}, input)
		}
	}
}

// sshBuildImpl builds and starts the ssh server from generic infra inputs and
// returns it as the opaque sshServer handle (nil on config/start error).
func sshBuildImpl(in *sshBuildInputs) sshServer {
	log := in.Log
	params := in.Params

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
		SourceAccess:  in.SourceAccess,
	}
	cfg.ConfigDir = params.ConfigDir
	if cfg.ConfigDir == "" {
		cfg.ConfigDir = coreenv.Get("ze.config.dir")
	}
	cfg.Storage = params.Store
	cfg.ConfigPath = params.ConfigPath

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
	if startErr := srv.Start(context.Background(), nil, nil); startErr != nil {
		log.Warn("SSH server failed to start", "error", startErr)
		return nil
	}
	log.Info("SSH server listening", "address", srv.Address())
	params.RunningConfig = in.ConfigOwner.runningConfig
	srv.SetSessionModelFactory(buildSessionModelFactory(srv, params, in.Recorder, func() error {
		return in.ConfigOwner.Reload(context.Background())
	}))
	if in.EphemeralFile != "" {
		if writeErr := os.WriteFile(in.EphemeralFile, []byte(srv.Address()), 0o600); writeErr != nil {
			log.Warn("failed to write ephemeral SSH address", "error", writeErr)
		}
	}
	return srv
}

// sshWireImpl wires command executors, monitor and plugin-protocol handlers
// onto a built ssh server. Called from the reactor post-start
// callback in infraSetup (after authorization/accounting are configured).
func sshWireImpl(handle sshServer, in *sshWireInputs) {
	sshSrv, ok := handle.(*zessh.Server)
	if !ok || sshSrv == nil {
		return
	}
	r := in.Reactor
	params := in.Params
	d := r.Dispatcher()
	apiServer := params.APIServer()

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
			formatted := params.FormatResponseData(resp.Data)
			return &plugin.RenderedResponse{Output: formatted, Response: resp}, responseExecErr(resp, formatted)
		}
	})
	sshSrv.SetStreamingExecutorFactory(sshStreamingExecutorFactory(apiServer, d))
	// The exec formatter and every session model read a line with the
	// resolver of the dispatcher that runs it.
	sshSrv.SetLineResolver(d.LineResolver())
	// An interactive session's monitor runs the typed command's own streaming
	// handler through the admission the exec stream uses.
	sshSrv.SetMonitorFactory(sshMonitorSessionFactory(apiServer, d))
	sshSrv.SetPluginProtocolFunc(func(ctx context.Context, reader io.ReadCloser, writer io.WriteCloser) error {
		return apiServer.HandleAdHocPluginSession(reader, writer)
	})
	rl := apiServer.Reactor()
	sshSrv.SetLoginWarnings(func() []contract.LoginWarning {
		bw := params.CollectLoginWarnings(rl)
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
func responseExecErr(resp *plugin.Response, formatted string) error {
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

// standaloneSSHSessionFactory wires the plugin server into the standalone
// (no-bgp) SSH session model for live-view admission, operational command
// recognition, and runtime argument completion. This server does not install
// a generic monitor or streaming executor.
func standaloneSSHSessionFactory(srv *zessh.Server, in *sshStandaloneInputs) zessh.SessionModelFactory {
	server := in.APIServer
	if server != nil {
		srv.SetLineResolver(server.Dispatcher().LineResolver())
	}
	return buildSessionModelFactory(srv, infra.HookParams{
		RunningConfig: in.ConfigOwner.runningConfig,
		ConfigPath:    in.ConfigPath,
		Store:         in.Storage,
		APIServer:     func() *pluginserver.Server { return server },
	}, in.Recorder, func() error {
		return in.ConfigOwner.Reload(context.Background())
	})
}

// sshBuildStandaloneImpl builds, wires (session model + dispatch executor), and
// starts the ssh server for the no-bgp{} startup path, returning a shutdown
// func (nil if ssh did not start). The caller (main.go) builds the AAA bundle
// always-on and passes the resolved authenticator.
func sshBuildStandaloneImpl(in *sshStandaloneInputs) func() {
	log := in.Log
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
		ConfigDir:     in.ConfigDir,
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

	srv.SetSessionModelFactory(standaloneSSHSessionFactory(srv, in))
	srv.SetExecutorFactory(standaloneSSHExecutorFactory(in.Dispatch))

	if startErr := srv.Start(context.Background(), nil, nil); startErr != nil {
		log.Warn("SSH server failed to start", "error", startErr)
		return nil
	}
	if in.Migrator != nil {
		in.Migrator.setSSH(srv)
	}
	log.Info("SSH server listening", "address", srv.Address())
	if in.EphemeralFile != "" {
		if writeErr := os.WriteFile(in.EphemeralFile, []byte(srv.Address()), 0o600); writeErr != nil {
			log.Warn("failed to write ephemeral SSH address", "error", writeErr)
		}
	}
	return func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutdownCancel()
		_ = srv.Stop(shutdownCtx)
	}
}
