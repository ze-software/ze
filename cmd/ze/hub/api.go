// Design: docs/architecture/api/architecture.md -- API server startup
// Overview: main.go -- hub CLI entry point

package hub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	zecommand "github.com/ze-software/ze/internal/component/command"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	zeconfigcmd "github.com/ze-software/ze/internal/component/config/cli"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
)

var errServerNotReady = errors.New("server not ready")

// API non-loopback classification is now handled by the shared boot-time guard
// (network.ListenAddrIsLoopback + mgmt_guard.go filterMgmtListener), which the API
// server's listener declaration in runYANGConfig feeds. The former
// apiHasNonLoopback helper was folded into that single classifier so exactly
// one non-loopback rule exists across every management surface.

func configValidationHook(configPath string) api.ConfigValidationHook {
	return configValidationHookWithStore(true, configPath)
}

func configValidationHookWithStore(hasStore bool, configPath string) api.ConfigValidationHook {
	vctx := zeconfig.DaemonValidationContext(hasStore)
	return func(previous, candidate string) error {
		if err := zeconfigcmd.ValidateContentWithContext(candidate, configPath, vctx); err != nil {
			return err
		}
		return zeconfig.VerifyPluginConfigContentTransition(previous, candidate)
	}
}

// buildAPIShared builds the API engine, config session manager, and
// authenticator shared by the REST and gRPC transports. It uses only the parent
// internal/component/api package and other always-on helpers, so it stays
// always-on; the gated transport builders (service_rest.go / service_grpc.go)
// construct their own server from the returned shared state. Starts the session
// cleanup goroutine when the plugin server has a lifecycle context. Unit-level
// builders can use an unstarted server, which has no cleanup lifetime yet.
func buildAPIShared(in *apiBuildInputs) *apiShared {
	engine := buildAPIEngine(in.Server)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		ed, err := cli.NewEditorWithStorage(in.Store, in.ConfigPath)
		if err != nil {
			return nil, fmt.Errorf("create editor: %w", err)
		}
		return ed, nil
	})
	sessions.SetValidationHook(configValidationHookWithStore(in.Store != nil, in.ConfigPath))
	sessions.SetCommitHook(in.ReloadHook)
	if in.ReloadOriginHook != nil {
		sessions.SetCommitOriginHook(in.ReloadOriginHook)
	}
	if in.VerifyHook != nil {
		sessions.SetVerifyHook(in.VerifyHook)
	}
	sessions.SetConfirmWindow(daemonConfirmWindow.Load)
	if ctx := in.Server.Context(); ctx != nil {
		go sessions.RunCleanup(ctx)
	}
	return &apiShared{
		Engine:         engine,
		Sessions:       sessions,
		Authentication: in.Authentication,
	}
}

// buildAPIAuthentication assembles one immutable accepted API credential
// generation. Per-user credentials take precedence over the shared token, and
// the authorizer returned with a successful identity is the policy from this
// same generation.
func buildAPIAuthentication(users []authz.UserConfig, token string, authorizer aaa.Authorizer) api.Authentication {
	switch {
	case len(users) > 0:
		local := aaa.WithProfileAuthorizer(&authz.LocalAuthenticator{Users: users}, authorizer)
		return api.Authentication{
			Authenticate: func(header, service string) (api.CallerIdentity, bool) {
				raw, ok := strings.CutPrefix(header, "Bearer ")
				if !ok {
					return api.CallerIdentity{}, false
				}
				username, password, ok := strings.Cut(raw, ":")
				if !ok || username == "" {
					return api.CallerIdentity{}, false
				}
				result, err := local.Authenticate(authz.AuthRequest{
					Username: username,
					Password: password,
					Service:  service,
				})
				if err != nil || !result.Authenticated {
					return api.CallerIdentity{}, false
				}
				return api.CallerIdentity{Username: username, Authorizer: result.Authorizer}, true
			},
		}
	case token != "":
		expected := sha256.Sum256([]byte("Bearer " + token))
		return api.Authentication{
			Authenticate: func(header, _ string) (api.CallerIdentity, bool) {
				got := sha256.Sum256([]byte(header))
				if subtle.ConstantTimeCompare(got[:], expected[:]) != 1 {
					return api.CallerIdentity{}, false
				}
				return api.CallerIdentity{
					Username:   aaa.ReservedSharedAPIUsername,
					Authorizer: authorizer,
				}, true
			},
		}
	default:
		// No credential to check: this generation refuses every request, and the
		// boot guard opens no API listener over it.
		return api.Authentication{}
	}
}

// buildAPIEngine creates the shared API engine wired to the plugin server.
// The executor is the unified serverDispatcher: the API engine consumes the
// same command dispatcher every surface shares, and the REST/gRPC transports
// set the audit surface per request via CallerIdentity.Surface (the "" fixed
// default here is never used because the transports always set it).
//
// Dispatcher authorization is the source of truth for command RBAC. Translate
// both its denial sentinel and its exact denial response to the API sentinel at
// this boundary so REST and gRPC return their permission-denied status instead
// of rendering a denied dispatcher response as HTTP/RPC success.
func buildAPIEngine(server *pluginserver.Server) *api.APIEngine {
	dispatch := serverDispatcher(server, "")
	exec := func(ctx context.Context, caller plugin.CallerIdentity, command string) (*plugin.Response, error) {
		resp, err := dispatch(ctx, caller, command)
		return resp, apiDispatchError(resp, err, command)
	}
	engine := api.NewAPIEngine(exec, apiCommandLister(commandMetaSource(server)), nil, apiStreamSource(server))
	engine.SetSessionOpener(apiSessionOpener(server))
	engine.SetRefusalReporter(serverRefusalReporter(server, ""))
	return engine
}

// apiSessionOpener adapts pluginserver.Server.Sessions() to api.SessionOpener
// so gRPC Session RPCs reuse the shared interactive session route.
func apiSessionOpener(s *pluginserver.Server) api.SessionOpener {
	return func(
		ctx context.Context,
		caller api.CallerIdentity,
		commandLine string,
		term *api.SessionTerminal,
		output api.SessionOutputFunc,
	) (api.SessionHandle, error) {
		if s == nil {
			return nil, errServerNotReady
		}
		sessions := s.Sessions()
		if sessions == nil {
			return nil, errServerNotReady
		}
		surface := caller.Surface
		if surface == "" {
			surface = audit.GRPC
		}
		var interactiveTerm *plugindispatch.InteractiveTerminal
		if term != nil {
			interactiveTerm = &plugindispatch.InteractiveTerminal{
				Term: term.Term,
				Cols: term.Cols,
				Rows: term.Rows,
			}
		}
		var outFn plugindispatch.InteractiveOutputFunc
		if output != nil {
			outFn = func(stream plugindispatch.InteractiveStream, data []byte) error {
				return output(stream.String(), data)
			}
		}
		cmdCtx := &plugindispatch.CommandContext{
			Server:         runtimeOf(s),
			RequestContext: ctx,
			Username:       caller.Username,
			RemoteAddr:     caller.RemoteAddr,
			Surface:        surface,
			Authorizer:     caller.Authorizer,
			// An API client opening a session is an operator, matching apiStreamSource.
			Sender: plugin.OperatorSender(),
		}
		sess, err := sessions.Open(cmdCtx, plugindispatch.InteractiveOpenOptions{
			CommandLine: commandLine,
			Terminal:    interactiveTerm,
			Output:      outFn,
		})
		if errors.Is(err, plugindispatch.ErrUnauthorized) {
			return nil, api.ErrUnauthorized
		}
		if err != nil {
			return nil, err
		}
		return &apiSessionHandle{session: sess}, nil
	}
}

type apiSessionHandle struct {
	session *plugindispatch.InteractiveSession
}

func (h *apiSessionHandle) ID() string { return h.session.ID() }

func (h *apiSessionHandle) Limits() api.SessionLimits {
	limits := h.session.Limits()
	return api.SessionLimits{
		IdleTimeout:     limits.IdleTimeout,
		AbsoluteTimeout: limits.AbsoluteTimeout,
	}
}

func (h *apiSessionHandle) WriteInput(data []byte) error { return h.session.WriteInput(data) }
func (h *apiSessionHandle) CloseInput() error            { return h.session.CloseInput() }
func (h *apiSessionHandle) Resize(cols, rows int) error  { return h.session.Resize(cols, rows) }

func (h *apiSessionHandle) Signal(sig string) error {
	parsed, err := plugindispatch.ParseInteractiveSignal(sig)
	if err != nil {
		return err
	}
	return h.session.Signal(parsed)
}

func (h *apiSessionHandle) Close(reason string) error {
	if reason == "" {
		return h.session.Close(plugindispatch.InteractiveEndClientClosed)
	}
	parsed, err := plugindispatch.ParseInteractiveEndReason(reason)
	if err != nil {
		return err
	}
	return h.session.Close(parsed)
}

func (h *apiSessionHandle) Wait() api.SessionExit {
	exit := h.session.Wait()
	out := api.SessionExit{
		Reason: exit.Reason.String(),
		Err:    exit.Err,
	}
	if exit.Signal != plugindispatch.InteractiveSignalUnspecified {
		out.Signal = exit.Signal.String()
	} else if exit.Reason == plugindispatch.InteractiveEndExited {
		out.ExitStatus = exit.ExitStatus
		out.HasExitStatus = true
	}
	return out
}

// apiDispatchError maps only the command dispatcher's canonical authorization
// denial. Some dispatcher paths carry ErrUnauthorized, while nested handlers
// can preserve the exact error response but return a nil Go error.
func apiDispatchError(resp *plugin.Response, err error, command string) error {
	if errors.Is(err, plugindispatch.ErrUnauthorized) {
		return api.ErrUnauthorized
	}
	if resp == nil || resp.Status != plugin.StatusError {
		return err
	}
	deniedCommand, denied := strings.CutPrefix(resp.Error, plugin.UnauthorizedMessage+": ")
	if denied && deniedCommand == command {
		return api.ErrUnauthorized
	}
	return err
}

const (
	apiStreamBuffer     = 64
	apiStreamMaxLineLen = 1 << 20 // 1 MiB
)

// apiStreamSource adapts pluginserver streaming handlers to the API engine.
func apiStreamSource(s *pluginserver.Server) api.StreamSource {
	return func(ctx context.Context, caller api.CallerIdentity, command string) (<-chan string, func(), error) {
		if s == nil {
			return nil, nil, errServerNotReady
		}
		d := s.Dispatcher()
		if d == nil {
			return nil, nil, errServerNotReady
		}

		cmdCtx := &plugindispatch.CommandContext{
			Server:         runtimeOf(s),
			RequestContext: ctx,
			Username:       caller.Username,
			RemoteAddr:     caller.RemoteAddr,
			Surface:        caller.Surface,
			Authorizer:     caller.Authorizer,
			// An API client streaming a monitor command is an operator, and AAA
			// checks that operator against Username above (main_servers.go says
			// the same for the command path).
			Sender: plugin.OperatorSender(),
		}
		// The line is read once, as Dispatch reads a one-shot line
		// (Dispatcher.ReadStreamLine); the line accounted, authorized and run
		// is that line as read, and a line the read refuses is accounted as
		// typed and refused before authorization.
		line, readErr := d.ReadStreamLine(command, zecommand.StreamRenderingEngine)
		accounted := command
		if readErr == nil {
			accounted = line.Text()
		}
		// RFC 8907 Section 8.3: account for "every command entered,
		// irrespective of how the commands were authorized."
		stopAccounting := d.BeginAccounting(cmdCtx, accounted)
		if readErr != nil {
			stopAccounting()
			d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalLine)
			return nil, nil, readErr
		}
		// Streaming commands are monitor-style read-only commands today.
		// If write-capable streams are added, the registry must carry metadata.
		if !d.IsAuthorized(cmdCtx, accounted, true) {
			stopAccounting()
			d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalAuthorization)
			return nil, nil, api.ErrUnauthorized
		}
		handler, validated, argErr := plugindispatch.GetStreamingHandlerRendered(&line)
		if argErr != nil {
			stopAccounting()
			d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalLine)
			return nil, nil, argErr
		}
		if handler == nil {
			stopAccounting()
			d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalEndpoint)
			return nil, nil, fmt.Errorf("unknown streaming command: %q", command)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			stopAccounting()
			d.ReportRefusedLine(cmdCtx, accounted, plugindispatch.RefusalUnavailable)
			return nil, nil, ctxErr
		}

		streamCtx, cancel := context.WithCancel(plugin.WithCallerAuthorizer(ctx, caller.Authorizer))
		ch := make(chan string, apiStreamBuffer)
		done := make(chan struct{})
		writer := newAPIStreamLineWriter(streamCtx, ch)
		// The transport MUST keep the source's borrowers through producer and
		// accounting cleanup, including when cancellation precedes readiness.
		stop := func() {
			cancel()
			<-done
		}

		go func() {
			defer close(done)
			defer close(ch)
			defer stopAccounting()
			err := containStream(taskAPIStream, line.Command(), func() error {
				return handler(streamCtx, runtimeOf(s), writer, caller.Username, validated)
			})
			writer.close(err)
		}()

		select {
		case <-writer.ready():
			if err := writer.startError(); err != nil {
				stop()
				return nil, nil, err
			}
			return ch, stop, nil
		case <-ctx.Done():
			stop()
			return nil, nil, ctx.Err()
		}
	}
}

type apiStreamLineWriter struct {
	ctx context.Context
	ch  chan<- string

	readyCh chan struct{}
	mu      sync.Mutex
	started bool
	err     error

	buf []byte
}

func newAPIStreamLineWriter(ctx context.Context, ch chan<- string) *apiStreamLineWriter {
	return &apiStreamLineWriter{
		ctx:     ctx,
		ch:      ch,
		readyCh: make(chan struct{}),
	}
}

func (w *apiStreamLineWriter) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		idx := bytes.IndexByte(p, '\n')
		if idx < 0 {
			w.buf = append(w.buf, p...)
			if len(w.buf) > apiStreamMaxLineLen {
				w.buf = nil
				return total, fmt.Errorf("streaming line exceeds %d bytes", apiStreamMaxLineLen)
			}
			return total, nil
		}

		// Build line string without merging into w.buf so a send
		// failure leaves w.buf intact for correct retry semantics.
		var line string
		if len(w.buf) > 0 {
			line = string(w.buf) + string(p[:idx])
		} else {
			line = string(p[:idx])
		}
		if n := len(line); n > 0 && line[n-1] == '\r' {
			line = line[:n-1]
		}
		if err := w.send(line); err != nil {
			return total - len(p), err
		}
		w.buf = nil
		p = p[idx+1:]
	}
	return total, nil
}

func (w *apiStreamLineWriter) ready() <-chan struct{} {
	return w.readyCh
}

func (w *apiStreamLineWriter) startError() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

func (w *apiStreamLineWriter) close(err error) {
	if err == nil && len(w.buf) > 0 {
		err = w.send(string(w.buf))
		w.buf = nil
	}
	w.markReady(err)
}

func (w *apiStreamLineWriter) send(line string) error {
	select {
	case w.ch <- line:
		w.markReady(nil)
		return nil
	case <-w.ctx.Done():
		return w.ctx.Err()
	}
}

func (w *apiStreamLineWriter) markReady(err error) {
	var closeReady bool
	w.mu.Lock()
	if !w.started {
		w.started = true
		w.err = err
		closeReady = true
	}
	w.mu.Unlock()
	if closeReady {
		close(w.readyCh)
	}
}

// apiCommandLister creates a CommandSource from the neutral, always-on command
// metadata source (commandMetaSource, command_meta.go). The same source backs
// the MCP command lister (service_mcp.go) when ze_mcp is compiled in; sharing
// the neutral type -- not a zemcp type -- is what lets the API command lister
// stay always-on while MCP is compiled out. The source is a parameter, as it
// is for mcpCommandLister, so a test can hand it one command and read what
// the REST and gRPC listers publish for it.
func apiCommandLister(src func() ([]commandMeta, error)) api.CommandSource {
	return func() ([]api.CommandMeta, error) {
		cmds, err := src()
		if err != nil {
			return nil, err
		}
		if cmds == nil {
			return nil, nil
		}
		infos := make([]api.CommandMeta, len(cmds))
		for i, cmd := range cmds {
			infos[i] = api.CommandMeta{
				Name:        cmd.Name,
				ShortHelp:   cmd.ShortHelp,
				Description: cmd.Description,
				ReadOnly:    cmd.ReadOnly,
				ArgDefs:     slices.Clone(cmd.ArgDefs),
			}
			for _, p := range cmd.Params {
				infos[i].Params = append(infos[i].Params, api.ParamMeta{
					Name:           p.Name,
					Type:           p.Type,
					ShortHelp:      p.ShortHelp,
					Description:    p.Description,
					Required:       p.Required,
					Anchor:         p.Anchor,
					Flag:           p.Flag,
					PositionalOnly: p.PositionalOnly,
				})
			}
		}
		return infos, nil
	}
}
