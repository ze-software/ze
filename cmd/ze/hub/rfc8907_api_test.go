package hub

import (
	"context"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/authz"
	cmd "github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opid"
)

// VALIDATES: successful API local authentication binds the generation-scoped
// zefs recovery profile before strict command authorization runs.
func TestBuildAPIAuthenticationBindsRecoveryProfiles(t *testing.T) {
	const username = "api-recovery-user"
	aaa.SetAcceptedLocalUsers([]aaa.UserCredential{{Name: username, UserGeneration: 1}})
	t.Cleanup(func() {
		aaa.SetAcceptedLocalUsers(nil)
	})

	hash, err := bcrypt.GenerateFromPassword([]byte("recovery-pass"), bcrypt.MinCost)
	require.NoError(t, err)
	users := []authz.UserConfig{{
		Name:           username,
		Hash:           string(hash),
		Profiles:       []string{aaa.ReservedRecoveryProfile},
		UserGeneration: 1,
	}}
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "unrelated",
		Run:  authz.Section{Default: authz.Deny},
		Edit: authz.Section{Default: authz.Deny},
	})
	authentication := buildAPIAuthentication(users, "", authz.StoreAuthorizer{Store: store})
	caller, ok := authentication.Authenticate("Bearer "+username+":recovery-pass", "rest")
	require.True(t, ok)
	assert.Equal(t, username, caller.Username)
	assert.True(t, caller.Authorizer.Authorize(username, "", "show version", true))
}

func TestAPIRequestCarriesAuthenticatedAuthorizationGeneration(t *testing.T) {
	oldAuthorizer := &apiStreamTestAuthorizer{allow: true}
	authentication := buildAPIAuthentication(nil, "old-token", oldAuthorizer)
	caller, ok := authentication.Authenticate("Bearer old-token", "rest")
	require.True(t, ok)

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	newAuthorizer := &apiStreamTestAuthorizer{allow: false}
	server.Dispatcher().SetAuthorizer(newAuthorizer)
	const command = "test generation command"
	if err := server.Dispatcher().Register(command, func(_ *plugindispatch.CommandContext, _ cmd.ValidatedArgs) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"result":"ok"}`)), nil
	}, command); err != nil {
		t.Fatal(err)
	}

	response, err := serverDispatcher(server, "")(t.Context(), caller, command)
	require.NoError(t, err)
	require.NotNil(t, response)
	assert.Equal(t, plugin.StatusDone, response.Status)
	assert.Equal(t, command, oldAuthorizer.command)
	assert.Empty(t, newAuthorizer.command, "publication between authentication and dispatch must not switch policy generations")
}

// VALIDATES: REST/gRPC request-carried authorization still invokes the
// selected TACACS-style bundle authorizer, whose denial is authoritative.
// PREVENTS: accepted-generation local policy bypassing remote command denial.
func TestAPIRequestTACACSDenialOverridesAcceptedLocalAllow(t *testing.T) {
	resetAAABundleForTest(t)
	remote := &apiExternalFallbackAuthorizer{allow: false}
	swapAAABundle(&aaa.Bundle{Authorizer: remote}, nil)

	authentication := buildAPIAuthentication(
		nil,
		"api-token",
		acceptedLocalGenerationAuthorizer{store: nil},
	)
	caller, ok := authentication.Authenticate("Bearer api-token", "rest")
	require.True(t, ok)
	caller.RemoteAddr = "198.51.100.23:4444"

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	const command = "test tacacs denied api command"
	ran := false
	if err := server.Dispatcher().Register(command, func(_ *plugindispatch.CommandContext, _ cmd.ValidatedArgs) (*plugin.Response, error) {
		ran = true
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"result":"unexpected"}`)), nil
	}, command); err != nil {
		t.Fatal(err)
	}

	result, err := buildAPIEngine(server).Execute(t.Context(), &api.ExecuteRequest{
		Caller:  caller,
		Command: command,
	})

	require.ErrorIs(t, err, api.ErrUnauthorized)
	require.NotNil(t, result)
	assert.False(t, ran, "remote denial must stop API command execution")
	assert.Equal(t, 1, remote.calls)
	assert.Equal(t, aaa.ReservedSharedAPIUsername, remote.username)
	assert.Equal(t, caller.RemoteAddr, remote.remoteAddr)
	assert.Equal(t, command, remote.command)
	require.NotNil(t, remote.localFallback)
	assert.True(t, remote.localFallback.Authorize(caller.Username, caller.RemoteAddr, command, false),
		"the accepted local no-RBAC fallback is permissive, so only the remote denial can block execution")
}

// VALIDATES: web handlers can carry their session authorizer in request context.
// PREVENTS: web command dispatch falling back to mutable username-scoped policy.
func TestServerDispatcherUsesContextAuthorizer(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	newAuthorizer := &apiStreamTestAuthorizer{allow: false}
	server.Dispatcher().SetAuthorizer(newAuthorizer)
	const command = "test web session generation"
	if err := server.Dispatcher().Register(command, func(_ *plugindispatch.CommandContext, _ cmd.ValidatedArgs) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"result":"ok"}`)), nil
	}, command); err != nil {
		t.Fatal(err)
	}

	sessionAuthorizer := &apiStreamTestAuthorizer{allow: true}
	ctx := plugin.WithCallerAuthorizer(t.Context(), sessionAuthorizer)
	response, err := serverDispatcher(server, "web")(ctx, plugin.CallerIdentity{Username: "same-user"}, command)
	require.NoError(t, err)
	require.NotNil(t, response)
	assert.Equal(t, command, sessionAuthorizer.command)
	assert.Empty(t, newAuthorizer.command)
}

// VALIDATES: the shared API engine translates a denial from the real command
// dispatcher into api.ErrUnauthorized for REST and gRPC status mapping.
// PREVENTS: dispatcher RBAC returning a canonical denial response with no Go
// error while the transport renders that response with HTTP/RPC success.
func TestBuildAPIEngineTranslatesDispatcherAuthorizationDenial(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const command = "test api denied"
	ran := false
	if err := server.Dispatcher().Register(command, func(_ *plugindispatch.CommandContext, _ cmd.ValidatedArgs) (*plugin.Response, error) {
		ran = true
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{"result": "should not run"}), nil
	}, command); err != nil {
		t.Fatal(err)
	}
	authorizer := &apiStreamTestAuthorizer{allow: false}
	server.Dispatcher().SetAuthorizer(authorizer)

	engine := buildAPIEngine(server)
	result, err := engine.Execute(t.Context(), &api.ExecuteRequest{
		Caller: api.CallerIdentity{
			Username:   "alice",
			RemoteAddr: "198.51.100.10:4444",
		},
		Command: command,
	})

	require.ErrorIs(t, err, api.ErrUnauthorized)
	require.NotNil(t, result)
	assert.Equal(t, api.StatusError, result.Status)
	assert.False(t, ran, "authorization denial must stop dispatch")
	assert.Equal(t, "alice", authorizer.username)
	assert.Equal(t, "198.51.100.10:4444", authorizer.remoteAddr)
	assert.Equal(t, command, authorizer.command)
	assert.False(t, authorizer.readOnly)
}

// VALIDATES: a canonical dispatcher denial response with a nil Go error maps
// to api.ErrUnauthorized at the shared API boundary.
// PREVENTS: nested dispatcher paths returning HTTP/RPC success for denied
// commands after preserving only the response envelope.
func TestAPIDispatchErrorTranslatesNilErrorDenialResponse(t *testing.T) {
	const command = "show config dump"
	denied := &plugin.Response{
		Status: plugin.StatusError,
		Error:  plugin.UnauthorizedMessage + ": " + command,
	}

	assert.ErrorIs(t, apiDispatchError(denied, nil, command), api.ErrUnauthorized)
	assert.NoError(t, apiDispatchError(&plugin.Response{
		Status: plugin.StatusDone,
		Error:  denied.Error,
	}, nil, command), "a successful response must not be reclassified")
	assert.NoError(t, apiDispatchError(denied, nil, "show version"),
		"a denial for a different command must not be reclassified")
	assert.NoError(t, apiDispatchError(&plugin.Response{
		Status: plugin.StatusError,
		Error:  "unrelated failure",
	}, nil, command), "an ordinary error response must not be reclassified")
}

// VALIDATES: API execute wiring preserves request context values, cancellation, op ID, and remote address into dispatcher context.
// PREVENTS: REST/gRPC metadata reaching APIEngine but being dropped before Dispatcher.Dispatch().
func TestAPIExecutorPropagatesRequestContextAndRemoteAddr(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	type ctxKey struct{}

	requestCtx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "trace-id"))
	defer cancel()

	var seen *plugindispatch.CommandContext
	var liveBeforeCancel bool
	var canceledInHandler bool
	if err := server.Dispatcher().Register("test api", func(ctx *plugindispatch.CommandContext, _ cmd.ValidatedArgs) (*plugin.Response, error) {
		seen = ctx
		liveBeforeCancel = ctx.Context().Err() == nil
		cancel()
		select {
		case <-ctx.Context().Done():
			canceledInHandler = true
		default:
		}
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"result": "ok"}}, nil
	}, "test api"); err != nil {
		t.Fatal(err)
	}

	exec := serverDispatcher(server, "")

	// exec.JSON dispatches then flattens the typed response to the JSON string
	// text surfaces render -- the same path the two old hub adapters produced.
	output, err := exec.JSON(requestCtx, api.CallerIdentity{
		Username:   "alice",
		RemoteAddr: "198.51.100.10:4444",
	}, "test api")
	require.NoError(t, err)
	assert.Equal(t, `{"result":"ok"}`, output.Output)
	output.TransportComplete()

	require.NotNil(t, seen)
	assert.Equal(t, "alice", seen.Username)
	assert.Equal(t, "198.51.100.10:4444", seen.RemoteAddr)
	assert.Equal(t, "trace-id", seen.Context().Value(ctxKey{}))
	assert.NotEmpty(t, opid.From(seen.Context()))
	assert.True(t, liveBeforeCancel, "request context must be live before cancel")
	assert.True(t, canceledInHandler, "request context cancellation must propagate into the handler")
}

// VALIDATES: serverDispatcher does NOT pin a text surface's dispatch to the
// never-canceled context.Background() or context.TODO(); those dispatches
// inherit the server context (which cancels on daemon shutdown), while a
// genuine per-request context (REST/gRPC) carries its values and cancels with
// the request.
// PREVENTS: in-flight web/mcp/lg/ssh/cli commands surviving daemon shutdown
// because Background never cancels (regression from the envelope unification).
func TestServerDispatcherContextThreading(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	require.NoError(t, server.Start())
	t.Cleanup(server.Stop)

	type probe struct {
		started          chan struct{}
		finished         chan struct{}
		liveBeforeCancel bool
		opID             string
		cancelErr        error
	}

	var mu sync.Mutex
	var current *probe
	if err := server.Dispatcher().Register("test ctx wait", func(ctx *plugindispatch.CommandContext, _ cmd.ValidatedArgs) (*plugin.Response, error) {
		mu.Lock()
		p := current
		mu.Unlock()
		hctx := ctx.Context()
		p.liveBeforeCancel = hctx.Err() == nil
		p.opID = opid.From(hctx)
		close(p.started)
		<-hctx.Done()
		p.cancelErr = hctx.Err()
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "test ctx wait"); err != nil {
		t.Fatal(err)
	}

	type ctxKey struct{}
	var reqSeen *plugindispatch.CommandContext
	var reqLiveBeforeCancel bool
	var reqCancelErr error
	reqCtx, cancelReq := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "trace"))
	defer cancelReq()
	if err := server.Dispatcher().Register("test ctx req", func(ctx *plugindispatch.CommandContext, _ cmd.ValidatedArgs) (*plugin.Response, error) {
		reqSeen = ctx
		hctx := ctx.Context()
		reqLiveBeforeCancel = hctx.Err() == nil
		cancelReq()
		<-hctx.Done()
		reqCancelErr = hctx.Err()
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "test ctx req"); err != nil {
		t.Fatal(err)
	}

	d := serverDispatcher(server, "web")

	var wg sync.WaitGroup
	t.Cleanup(func() {
		server.Stop()
		wg.Wait()
	})

	startWait := func(ctx context.Context) *probe {
		p := &probe{
			started:  make(chan struct{}),
			finished: make(chan struct{}),
		}
		mu.Lock()
		current = p
		mu.Unlock()
		wg.Go(func() {
			defer close(p.finished)
			_, _ = d(ctx, plugin.CallerIdentity{}, "test ctx wait")
		})
		select {
		case <-p.started:
		case <-time.After(2 * time.Second):
			t.Fatal("in-flight dispatch did not start")
		}
		return p
	}

	// Text surface: passes Background -> dispatch inherits the server context
	// (enriched with an op ID) and cancels when the server stops.
	bgProbe := startWait(context.Background())
	assert.NotEmpty(t, bgProbe.opID)
	assert.True(t, bgProbe.liveBeforeCancel, "context.Background() dispatch must be live while running")

	// context.TODO() is the other never-canceling placeholder and must be
	// treated identically (server-context fallback, not a pinned request ctx).
	todoProbe := startWait(context.TODO())
	assert.NotEmpty(t, todoProbe.opID)
	assert.True(t, todoProbe.liveBeforeCancel, "context.TODO() dispatch must be live while running")

	// API surface: a real per-request context carries its values and cancels
	// independently when the request's cancel fires.
	_, err = d(reqCtx, plugin.CallerIdentity{}, "test ctx req")
	require.NoError(t, err)
	require.NotNil(t, reqSeen)
	assert.Equal(t, "trace", reqSeen.Context().Value(ctxKey{}))
	assert.NotEmpty(t, opid.From(reqSeen.Context()))
	assert.True(t, reqLiveBeforeCancel, "request context must be live before cancel")
	assert.ErrorIs(t, reqCancelErr, context.Canceled, "a genuine per-request context must cancel with the request")

	select {
	case <-bgProbe.finished:
		t.Fatal("request cancellation must not cancel context.Background() server-bound dispatch")
	default:
	}
	select {
	case <-todoProbe.finished:
		t.Fatal("request cancellation must not cancel context.TODO() server-bound dispatch")
	default:
	}

	server.Stop()
	for name, p := range map[string]*probe{"Background": bgProbe, "TODO": todoProbe} {
		select {
		case <-p.finished:
		case <-time.After(2 * time.Second):
			t.Fatalf("context.%s() dispatch did not cancel when server stopped", name)
		}
		assert.ErrorIs(t, p.cancelErr, context.Canceled, "context.%s() dispatch must cancel when server stops", name)
	}
}

// VALIDATES: API streaming uses pluginserver streaming handlers with caller metadata and accounting.
// PREVENTS: REST/gRPC Stream staying disconnected from the production monitor path.
// RFC requirement: RFC8907-8.3-4 positive -- an accepted API stream records one accounting START and a matching STOP around handler execution.
func TestAPIStreamSourceRunsStreamingHandler(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const command = "test api stream source lines"
	withModelFreeText(t, command)
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(command) })
	var seen struct {
		server   plugindispatch.Runtime
		username string
		args     []string
	}
	plugindispatch.RegisterStreamingHandler(command, plugindispatch.OneShotSample, func(_ context.Context, srv plugindispatch.Runtime, w io.Writer, username string, args cmd.ValidatedArgs) error {
		seen.server = srv
		seen.username = username
		seen.args = args.Tokens()
		if _, writeErr := fmt.Fprintln(w, "first"); writeErr != nil { //nolint:errcheck // output
			return writeErr
		}
		_, writeErr := fmt.Fprintln(w, "second") //nolint:errcheck // output
		return writeErr
	})

	acct := &apiStreamTestAccountant{}
	server.Dispatcher().SetAccountingHook(acct)

	stream := apiStreamSource(server)
	ch, cancel, err := stream(context.Background(), api.CallerIdentity{
		Username:   "alice",
		RemoteAddr: "198.51.100.10:4444",
	}, command+" arg")
	require.NoError(t, err)
	defer cancel()

	var lines []string
	for line := range ch {
		lines = append(lines, line)
	}
	assert.Equal(t, []string{"first", "second"}, lines)
	assert.Same(t, server, seen.server)
	assert.Equal(t, "alice", seen.username)
	assert.Equal(t, []string{"arg"}, seen.args)
	assert.Equal(t, []string{command + " arg"}, acct.starts)
	assert.Equal(t, []string{command + " arg"}, acct.stops)
}

// VALIDATES: API streaming returns handler startup errors before opening the stream.
// PREVENTS: malformed monitor requests becoming silent empty streams.
func TestAPIStreamSourceReturnsHandlerStartupError(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const command = "test api stream source error"
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(command) })
	plugindispatch.RegisterStreamingHandler(command, plugindispatch.OneShotSample, func(context.Context, plugindispatch.Runtime, io.Writer, string, cmd.ValidatedArgs) error {
		return fmt.Errorf("bad stream arguments")
	})

	stream := apiStreamSource(server)
	_, _, err = stream(context.Background(), api.CallerIdentity{Username: "alice"}, command)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bad stream arguments")
}

// VALIDATES: API streaming uses dispatcher authorization with read-only semantics and caller origin.
// PREVENTS: API stream endpoints bypassing command authorization.
// RFC requirement: RFC8907-8.3-4 negative -- a denied API stream is still accounted, although its handler is never called.
func TestAPIStreamSourceAuthorizesReadOnly(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const command = "test api stream source auth"
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(command) })
	ran := false
	plugindispatch.RegisterStreamingHandler(command, plugindispatch.OneShotSample, func(context.Context, plugindispatch.Runtime, io.Writer, string, cmd.ValidatedArgs) error {
		ran = true
		return nil
	})

	auth := &apiStreamTestAuthorizer{allow: false}
	server.Dispatcher().SetAuthorizer(auth)
	acct := &apiStreamTestAccountant{}
	server.Dispatcher().SetAccountingHook(acct)

	stream := apiStreamSource(server)
	_, _, err = stream(context.Background(), api.CallerIdentity{
		Username:   "alice",
		RemoteAddr: "198.51.100.10:4444",
	}, command)
	assert.ErrorIs(t, err, api.ErrUnauthorized)
	assert.False(t, ran)
	assert.Equal(t, "alice", auth.username)
	assert.Equal(t, "198.51.100.10:4444", auth.remoteAddr)
	assert.Equal(t, command, auth.command)
	assert.True(t, auth.readOnly)
	assert.Equal(t, []string{command}, acct.starts)
	assert.Equal(t, []string{command}, acct.stops)
}

// An unknown streaming command is an entered command and must remain in the audit.
func TestAPIStreamSourceAccountsUnknownCommand(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	acct := &apiStreamTestAccountant{}
	server.Dispatcher().SetAccountingHook(acct)
	const command = "test nonexistent accounted stream"
	_, _, err = apiStreamSource(server)(context.Background(), api.CallerIdentity{Username: "alice"}, command)
	require.Error(t, err)
	assert.Equal(t, []string{command}, acct.starts)
	assert.Equal(t, []string{command}, acct.stops)
}

// VALIDATES: API streaming propagates context cancellation to the handler.
// PREVENTS: leaked streaming goroutines when the client disconnects.
func TestAPIStreamSourceCancelStopsHandler(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const command = "test api stream source cancel"
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(command) })
	handlerDone := make(chan struct{})
	plugindispatch.RegisterStreamingHandler(command, plugindispatch.OneShotSample, func(ctx context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ cmd.ValidatedArgs) error {
		defer close(handlerDone)
		if _, writeErr := fmt.Fprintln(w, "started"); writeErr != nil { //nolint:errcheck // output
			return writeErr
		}
		<-ctx.Done()
		return ctx.Err()
	})

	stream := apiStreamSource(server)
	ch, cancel, err := stream(context.Background(), api.CallerIdentity{Username: "alice"}, command)
	require.NoError(t, err)

	line := <-ch
	assert.Equal(t, "started", line)

	cancel()
	<-handlerDone

	remaining := 0
	for range ch {
		remaining++
	}
	_ = remaining
}

// VALIDATES: Line writer buffers partial writes and emits complete lines.
// PREVENTS: split writes (e.g. from small bufio flushes) producing truncated SSE events.
func TestAPIStreamLineWriterPartialWrites(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const command = "test api stream source partial"
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(command) })
	plugindispatch.RegisterStreamingHandler(command, plugindispatch.OneShotSample, func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ cmd.ValidatedArgs) error {
		// Write "hello world\n" across three Write calls.
		if _, writeErr := w.Write([]byte("hel")); writeErr != nil {
			return writeErr
		}
		if _, writeErr := w.Write([]byte("lo wor")); writeErr != nil {
			return writeErr
		}
		_, writeErr := w.Write([]byte("ld\n"))
		return writeErr
	})

	stream := apiStreamSource(server)
	ch, cancel, err := stream(context.Background(), api.CallerIdentity{Username: "alice"}, command)
	require.NoError(t, err)
	defer cancel()

	var lines []string
	for line := range ch {
		lines = append(lines, line)
	}
	assert.Equal(t, []string{"hello world"}, lines)
}

// VALIDATES: Line writer flushes buffered content without trailing newline on close.
// PREVENTS: last line of handler output silently dropped.
func TestAPIStreamLineWriterFlushesOnClose(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const command = "test api stream source notail"
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(command) })
	plugindispatch.RegisterStreamingHandler(command, plugindispatch.OneShotSample, func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ cmd.ValidatedArgs) error {
		if _, writeErr := fmt.Fprintln(w, "line one"); writeErr != nil { //nolint:errcheck // output
			return writeErr
		}
		_, writeErr := w.Write([]byte("no newline"))
		return writeErr
	})

	stream := apiStreamSource(server)
	ch, cancel, err := stream(context.Background(), api.CallerIdentity{Username: "alice"}, command)
	require.NoError(t, err)
	defer cancel()

	var lines []string
	for line := range ch {
		lines = append(lines, line)
	}
	assert.Equal(t, []string{"line one", "no newline"}, lines)
}

// VALIDATES: Panic in streaming handler is recovered and reported as an operator error without exposing internal panic text.
// PREVENTS: process crash from a misbehaving streaming handler.
func TestAPIStreamSourceRecoversPanic(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const command = "test api stream source panic"
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(command) })
	plugindispatch.RegisterStreamingHandler(command, plugindispatch.OneShotSample, func(context.Context, plugindispatch.Runtime, io.Writer, string, cmd.ValidatedArgs) error {
		panic("handler exploded")
	})

	stream := apiStreamSource(server)
	_, _, err = stream(context.Background(), api.CallerIdentity{Username: "alice"}, command)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "monitor failed inside Ze: "+command)
	assert.NotContains(t, err.Error(), "handler exploded")
}

type apiStreamTestAuthorizer struct {
	allow      bool
	username   string
	remoteAddr string
	command    string
	readOnly   bool
}

func (a *apiStreamTestAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	a.username = username
	a.remoteAddr = remoteAddr
	a.command = command
	a.readOnly = isReadOnly
	return a.allow
}

type apiExternalFallbackAuthorizer struct {
	allow         bool
	calls         int
	username      string
	remoteAddr    string
	command       string
	localFallback aaa.Authorizer
}

func (a *apiExternalFallbackAuthorizer) BindLocalFallback(local aaa.Authorizer) aaa.Authorizer {
	a.localFallback = local
	return a
}

func (a *apiExternalFallbackAuthorizer) Authorize(username, remoteAddr, command string, _ bool) bool {
	a.calls++
	a.username = username
	a.remoteAddr = remoteAddr
	a.command = command
	return a.allow
}

type apiStreamTestAccountant struct {
	starts []string
	stops  []string
}

func (a *apiStreamTestAccountant) CommandStart(_, _, command string) string {
	a.starts = append(a.starts, command)
	return "task-1"
}

func (a *apiStreamTestAccountant) CommandStop(_, _, _, command string) {
	a.stops = append(a.stops, command)
}

// TestConfigValidationHookRunsFullValidation verifies API commits reject normal
// config validation errors before saving, not only plugin verifier errors.
//
// VALIDATES: API pre-save validation uses ze config validation semantics.
// PREVENTS: invalid non-plugin config being persisted before reload fails.
// The fixture uses an always-on config root (interface), not bgp: BGP is
// compile-out-able (//go:build ze_bgp) and this test also runs in the bare
// ze_core pass, where a bgp{} block is correctly rejected as an unknown keyword
// -- which would make the test pass for the wrong reason, proving only that
// parsing failed rather than that validation ran.
func TestConfigValidationHookRunsFullValidation(t *testing.T) {
	hook := configValidationHook("test.conf")
	const good = `interface { ethernet eth0 { unit 0 { ipv4 { address [ 192.0.2.1/24 ]; } } } }`
	const bad = `interface { ethernet eth0 { unit 0 { ipv4 { address [ not-an-address ]; } } } }`
	err := hook(good, bad)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config validation failed")
	assert.Contains(t, err.Error(), "address")
}

// TestAPICommandListerCarriesBothLeafTexts: a parameter's summary and its
// explanation each reach the REST and gRPC command list as their own field,
// so a client that renders one text is never handed the other in its place.
//
// VALIDATES: AC-2 and AC-6 of spec-both-help-texts-reach-every-surface at the
// API boundary.
// PREVENTS: `Description: p.Description` being dropped from apiCommandLister
// with every test still green; the hub test over buildParamMeta stops one copy
// short of this lister.
func TestAPICommandListerCarriesBothLeafTexts(t *testing.T) {
	src := func() ([]commandMeta, error) {
		return []commandMeta{{
			Name:        "show sockets",
			ShortHelp:   "List the open sockets.",
			Description: "One row for each socket the daemon holds open.",
			ReadOnly:    true,
			Params: []commandParam{
				{Name: "port", Type: "uint16", ShortHelp: "The TCP port to list.", Description: "Only the sockets bound to this port are listed.", Required: true},
				{Name: "label", Type: "string", ShortHelp: "A label to match."},
			},
		}}, nil
	}

	metas, err := apiCommandLister(src)()
	require.NoError(t, err)
	require.Len(t, metas, 1)
	assert.Equal(t, "show sockets", metas[0].Name)
	assert.Equal(t, "List the open sockets.", metas[0].ShortHelp)
	assert.Equal(t, "One row for each socket the daemon holds open.", metas[0].Description)
	assert.True(t, metas[0].ReadOnly)
	require.Len(t, metas[0].Params, 2)

	port := metas[0].Params[0]
	assert.Equal(t, "port", port.Name)
	assert.Equal(t, "uint16", port.Type)
	assert.True(t, port.Required)
	assert.Equal(t, "The TCP port to list.", port.ShortHelp)
	assert.Equal(t, "Only the sockets bound to this port are listed.", port.Description)

	label := metas[0].Params[1]
	assert.Equal(t, "A label to match.", label.ShortHelp)
	assert.Equal(t, "", label.Description, "a leaf that declares no explanation publishes none")

	empty, err := apiCommandLister(func() ([]commandMeta, error) { return nil, nil })()
	require.NoError(t, err)
	assert.Nil(t, empty)
}
