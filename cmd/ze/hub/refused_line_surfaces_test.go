//go:build ze_web && ze_ssh && ze_rest && ze_grpc && ze_mcp

// Design: docs/architecture/api/commands.md -- every surface reports a refused resolved command once.
// Related: internal/component/plugin/dispatch/line_callers_test.go -- declared caller table.

package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	zecli "github.com/ze-software/ze/internal/component/cli/client"
	"github.com/ze-software/ze/internal/component/command"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	zeconfigcmd "github.com/ze-software/ze/internal/component/config/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	zemcp "github.com/ze-software/ze/internal/component/mcp"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
)

type recordedRefusalObs struct {
	mu      sync.Mutex
	entries []plugindispatch.RefusedCommand
}

func (r *recordedRefusalObs) observe(c plugindispatch.RefusedCommand) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, c)
}

func (r *recordedRefusalObs) drain(t *testing.T, disp *plugindispatch.Dispatcher) []plugindispatch.RefusedCommand {
	t.Helper()
	require.NoError(t, disp.WaitRefusals(t.Context()))
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]plugindispatch.RefusedCommand, len(r.entries))
	copy(out, r.entries)
	r.entries = r.entries[:0]
	return out
}

type refusalTestPolicy struct {
	allow bool
}

func (p refusalTestPolicy) Authorize(_, _, _ string, _ bool) bool { return p.allow }

type refusalTestAuth struct {
	allowUser string
	denyUser  string
}

func (a refusalTestAuth) Authenticate(req aaa.AuthRequest) (aaa.AuthResult, error) {
	if req.Password != "synthetic" {
		return aaa.AuthResult{}, nil
	}
	switch req.Username {
	case a.allowUser:
		return aaa.AuthResult{Authenticated: true, Authorizer: refusalTestPolicy{allow: true}}, nil
	case a.denyUser:
		return aaa.AuthResult{Authenticated: true, Authorizer: refusalTestPolicy{allow: false}}, nil
	default:
		return aaa.AuthResult{}, nil
	}
}

// VALIDATES: spec-fleet-9 AC-8 and WP3c (non-CLI surfaces): every surface that
// resolves a command and refuses it before handing it to a handler, streaming
// handler, or session reports that refusal once with the declared RefusalKind,
// while lines refused before reading, operator-withdrawn prompts, and Tab
// completions produce zero observer calls.
func TestRefusedLineSurfaces(t *testing.T) {
	const (
		finiteCmd  = "show test refusal-surface"
		actionCmd  = "request test refusal-op"
		monitorCmd = "monitor test refusal-surface"
		allowUser  = "allow-user"
		denyUser   = "deny-user"
	)

	hubServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(hubServer.Stop)
	require.NoError(t, hubServer.StartWithContext(t.Context()))
	disp := hubServer.Dispatcher()

	obs := &recordedRefusalObs{}
	require.NoError(t, disp.RegisterWithOptions(finiteCmd,
		func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"ok": true}), nil
		}, "test finite refusal surface", plugindispatch.RegisterOptions{
			ReadOnly:       true,
			ObserveRefusal: obs.observe,
		}))
	require.NoError(t, disp.RegisterWithOptions(actionCmd,
		func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"ok": true}), nil
		}, "test action refusal surface", plugindispatch.RegisterOptions{
			ReadOnly:       false,
			ObserveRefusal: obs.observe,
		}))
	require.NoError(t, disp.RegisterWithOptions(monitorCmd,
		plugindispatch.StreamingOnlyRPC, "test monitor refusal surface", plugindispatch.RegisterOptions{
			ReadOnly:       true,
			ObserveRefusal: obs.observe,
		}))
	plugindispatch.RegisterStreamingHandler(monitorCmd, plugindispatch.OneShotStreamingOnly,
		func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
			_, writeErr := io.WriteString(w, "ok\n")
			return writeErr
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(monitorCmd) })

	// Attach observer temporarily onto `show ping` and `show bgp peer` so real web
	// tool page and related-tool overlay handlers can be tested end-to-end.
	for _, builtinName := range []string{"show ping", "show bgp peer"} {
		reg := disp.Lookup(builtinName)
		require.NotNil(t, reg, builtinName)
		prevObs := reg.ObserveRefusal
		reg.ObserveRefusal = obs.observe
		t.Cleanup(func() { reg.ObserveRefusal = prevObs })
	}

	disp.SetAuthorizer(refusalTestPolicy{allow: false})
	allowPolicy := refusalTestPolicy{allow: true}
	denyPolicy := refusalTestPolicy{allow: false}

	// 1. SSH exec (unavailable without executor, pipe error, policy, monitor).
	t.Run("ssh exec", func(t *testing.T) {
		noExecSrv, sErr := zessh.NewServer(zessh.Config{
			Listen:        "127.0.0.1:0",
			HostKeyPath:   filepath.Join(t.TempDir(), "host_key"),
			Authenticator: refusalTestAuth{allowUser: allowUser, denyUser: denyUser},
		})
		require.NoError(t, sErr)
		noExecSrv.SetRefusalReporter(serverRefusalReporter(hubServer, audit.SSH))
		require.NoError(t, noExecSrv.Start(t.Context(), nil, nil))
		t.Cleanup(func() { _ = noExecSrv.Stop(t.Context()) })

		dialRun := func(addr, user, line string) {
			c, dErr := gossh.Dial("tcp", addr, &gossh.ClientConfig{
				User:            user,
				Auth:            []gossh.AuthMethod{gossh.Password("synthetic")},
				HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // test key
			})
			require.NoError(t, dErr)
			defer func() { _ = c.Close() }()
			sess, nErr := c.NewSession()
			require.NoError(t, nErr)
			defer func() { _ = sess.Close() }() //nolint:errcheck // cleanup
			require.Error(t, sess.Run(line))
		}

		dialRun(noExecSrv.Address(), allowUser, finiteCmd)
		got := obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, finiteCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Full SSH server with factories wired.
		sshSrv, sErr := zessh.NewServer(zessh.Config{
			Listen:        "127.0.0.1:0",
			HostKeyPath:   filepath.Join(t.TempDir(), "host_key"),
			Authenticator: refusalTestAuth{allowUser: allowUser, denyUser: denyUser},
		})
		require.NoError(t, sErr)
		sshSrv.SetLineResolver(disp.LineResolver())
		sshSrv.SetRefusalReporter(serverRefusalReporter(hubServer, audit.SSH))
		dispatchFn := serverDispatcher(hubServer, audit.SSH)
		sshSrv.SetExecutorFactory(func(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer) zessh.CommandExecutor {
			return func(input string) (*plugin.RenderedResponse, error) {
				return dispatchFn.Answer(sessionCtx, plugin.CallerIdentity{
					Username: username, RemoteAddr: remoteAddr, Authorizer: authorizer, RendersResidualChain: true,
				}, input)
			}
		})
		sshSrv.SetStreamingExecutorFactory(sshStreamingExecutorFactory(hubServer, disp))
		require.NoError(t, sshSrv.Start(t.Context(), nil, nil))
		t.Cleanup(func() { _ = sshSrv.Stop(t.Context()) })

		dialRun(sshSrv.Address(), allowUser, finiteCmd+" | unknownpipe")
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)

		dialRun(sshSrv.Address(), denyUser, finiteCmd)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		dialRun(sshSrv.Address(), denyUser, monitorCmd)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, monitorCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		dialRun(sshSrv.Address(), allowUser, monitorCmd+" | unknownpipe")
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)
	})

	// 2. Interactive SSH session monitor + AI live view refusal.
	t.Run("ssh interactive", func(t *testing.T) {
		monFactory := sshMonitorSessionFactory(hubServer, disp)

		_, mErr := monFactory(denyUser, "192.0.2.20:22", denyPolicy)(t.Context(), monitorCmd)
		require.Error(t, mErr)
		got := obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		unwritableSave := filepath.Join(t.TempDir(), "missing-dir", "out")
		_, pErr := monFactory(allowUser, "192.0.2.20:22", allowPolicy)(t.Context(), monitorCmd+" | save "+unwritableSave)
		require.Error(t, pErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)

		caller := sshStreamCaller(t.Context(), hubServer, denyUser, "192.0.2.20:22", denyPolicy)
		_, liveErr := admitSSHAILiveView(disp, caller, denyUser, "192.0.2.20:22", denyPolicy, finiteCmd, finiteCmd)
		require.Error(t, liveErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)
	})

	// 3. AI assistant tool bridge (hubAIToolBridge.Execute).
	t.Run("ai assistant", func(t *testing.T) {
		reporter := serverRefusalReporter(hubServer, audit.SSH)
		execFor := func(auth plugin.Authorizer) func(string) (*plugin.RenderedResponse, error) {
			dispatchFn := serverDispatcher(hubServer, audit.SSH)
			return func(line string) (*plugin.RenderedResponse, error) {
				resp, dErr := dispatchFn(t.Context(), plugin.CallerIdentity{
					Username: allowUser, RemoteAddr: "192.0.2.30:22", Authorizer: auth,
				}, line)
				return &plugin.RenderedResponse{Response: resp}, dErr
			}
		}

		bridge := &hubAIToolBridge{
			executor: execFor(allowPolicy),
			aiSess: &aiSessionContext{
				Username:        allowUser,
				RemoteAddr:      "192.0.2.30:22",
				Authorizer:      allowPolicy,
				RefusalReporter: reporter,
			},
		}

		_, err := bridge.Execute(t.Context(), monitorCmd)
		require.Error(t, err)
		got := obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, monitorCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalEndpoint, got[0].Kind)

		tooManyPipes := finiteCmd + strings.Repeat(" | count", 17)
		for _, line := range []string{
			finiteCmd + " | save /tmp/nope",
			finiteCmd + " | log",
			finiteCmd + " | ",
			tooManyPipes,
		} {
			_, err = bridge.Execute(t.Context(), line)
			require.Error(t, err, line)
			got = obs.drain(t, disp)
			require.Len(t, got, 1, line)
			assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind, line)
		}

		// Missing confirmation prompt -> unavailable.
		_, err = bridge.Execute(t.Context(), actionCmd)
		require.Error(t, err)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, actionCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Operator declines ("no") or prompt errors -> 0 reports (withdrawn).
		bridge.candidate.ConfirmAction = func(context.Context, string) (bool, error) { return false, nil }
		_, err = bridge.Execute(t.Context(), actionCmd)
		require.Error(t, err)
		assert.Empty(t, obs.drain(t, disp))

		bridge.candidate.ConfirmAction = func(context.Context, string) (bool, error) { return false, errors.New("eof") }
		_, err = bridge.Execute(t.Context(), actionCmd)
		require.Error(t, err)
		assert.Empty(t, obs.drain(t, disp))

		// Control character -> refused before reading -> 0 reports.
		_, err = bridge.Execute(t.Context(), "show\ntest refusal-surface")
		require.Error(t, err)
		assert.Empty(t, obs.drain(t, disp))

		// Missing executor -> unavailable (1 report).
		nilExecBridge := &hubAIToolBridge{aiSess: bridge.aiSess}
		_, err = nilExecBridge.Execute(t.Context(), finiteCmd)
		require.Error(t, err)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Approved action denied by policy -> exactly 1 report (from dispatcher).
		deniedBridge := &hubAIToolBridge{
			executor:  execFor(denyPolicy),
			candidate: cli.AICandidateOps{ConfirmAction: func(context.Context, string) (bool, error) { return true, nil }},
			aiSess:    bridge.aiSess,
		}
		_, err = deniedBridge.Execute(t.Context(), actionCmd)
		require.Error(t, err)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)
	})

	// 4. Web terminal, /cli/stream, web tool page, and related-tool overlay.
	t.Run("web surfaces", func(t *testing.T) {
		reporter := serverRefusalReporter(hubServer, audit.Web)
		dispatchFn := serverDispatcher(hubServer, audit.Web)

		schema, sErr := zeconfig.YANGSchema()
		require.NoError(t, sErr)
		store, stErr := storage.Create(t.TempDir())
		require.NoError(t, stErr)
		t.Cleanup(func() { _ = store.Close() })
		require.NoError(t, store.WriteFile("ze.conf", []byte("system { host refusal-test; }\n"), 0o600))

		mgr := zeweb.NewEditorManager(store, "ze.conf", schema, newEditorFactory(zeconfigcmd.ValidateContent), newEditSessionFactory())
		t.Cleanup(func() { _ = mgr.Close() })
		mgr.SetLineResolver(disp.LineResolver())
		mgr.SetRefusalReporter(reporter)

		views := zeweb.NewCLIViewTransport(serverStreamAdmission(hubServer), nil)
		finiteHandler := zeweb.HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, nil, dispatchFn, denyPolicy, nil)
		streamHandler := zeweb.HandleCLITerminalStream(mgr, finiteHandler, serverStreamDispatcher(hubServer))
		webSessions := zeweb.NewSessionStore(func() ([]authz.UserConfig, error) { return nil, nil })
		mux := http.NewServeMux()
		mux.Handle("POST /cli/stream", views.Handler(nil, finiteHandler, serverStreamDispatcher(hubServer)))
		mux.Handle("POST /cli/terminal", streamHandler)
		srv := httptest.NewServer(zeweb.AuthMiddlewareWithAudit(webSessions, refusalTestAuth{
			allowUser: allowUser,
			denyUser:  denyUser,
		}, zeweb.RequireSameOrigin(mux), nil))
		t.Cleanup(srv.Close)

		postCLI := func(path, user, line string) {
			form := url.Values{"command": {line}, "mode": {"operational"}}
			req, rErr := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, strings.NewReader(form.Encode()))
			require.NoError(t, rErr)
			req.SetBasicAuth(user, "synthetic")
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", srv.URL)
			resp, doErr := srv.Client().Do(req)
			require.NoError(t, doErr)
			_ = resp.Body.Close()
		}

		// Finite line on /cli/terminal with bad pipe -> RefusalLine (1 report).
		postCLI("/cli/terminal", allowUser, finiteCmd+" | unknownpipe")
		got := obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)

		// Finite line sent to /cli/stream -> dispatched through finite handler -> 1 report from dispatcher.
		postCLI("/cli/stream", denyUser, finiteCmd)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		// Monitor denied on /cli/stream -> RefusalAuthorization (1 report).
		postCLI("/cli/stream", denyUser, monitorCmd)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		// Monitor bad pipe on /cli/stream -> RefusalLine (1 report).
		postCLI("/cli/stream", allowUser, monitorCmd+" | unknownpipe")
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)

		// Bad editor manager (unavailable session) + nil dispatcher.
		closedStore, cErr := storage.Create(t.TempDir())
		require.NoError(t, cErr)
		require.NoError(t, closedStore.Close())
		brokenMgr := zeweb.NewEditorManager(closedStore, "ze.conf", schema, newEditorFactory(zeconfigcmd.ValidateContent), newEditSessionFactory())
		t.Cleanup(func() { _ = brokenMgr.Close() })
		brokenMgr.SetRefusalReporter(reporter)
		brokenTerm := zeweb.HandleCLITerminalWithDispatchAuthorizerAndAudit(brokenMgr, schema, nil, dispatchFn, allowPolicy, nil)
		brokenMux := http.NewServeMux()
		brokenMux.Handle("POST /cli/broken", brokenTerm)
		brokenSrv := httptest.NewServer(zeweb.AuthMiddlewareWithAudit(webSessions, refusalTestAuth{allowUser: allowUser}, zeweb.RequireSameOrigin(brokenMux), nil))
		t.Cleanup(brokenSrv.Close)
		bReq, rErr := http.NewRequestWithContext(t.Context(), http.MethodPost, brokenSrv.URL+"/cli/broken",
			strings.NewReader(url.Values{"command": {finiteCmd}, "mode": {"operational"}}.Encode()))
		require.NoError(t, rErr)
		bReq.SetBasicAuth(allowUser, "synthetic")
		bReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		bReq.Header.Set("Origin", brokenSrv.URL)
		bResp, doErr := brokenSrv.Client().Do(bReq)
		require.NoError(t, doErr)
		_ = bResp.Body.Close()
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Nil dispatcher on terminal -> RefusalUnavailable (1 report).
		nilTerm := zeweb.HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, nil, nil, allowPolicy, nil)
		nilMux := http.NewServeMux()
		nilMux.Handle("POST /cli/nildisp", nilTerm)
		nilSrv := httptest.NewServer(zeweb.AuthMiddlewareWithAudit(webSessions, refusalTestAuth{allowUser: allowUser}, zeweb.RequireSameOrigin(nilMux), nil))
		t.Cleanup(nilSrv.Close)
		nReq, rErr := http.NewRequestWithContext(t.Context(), http.MethodPost, nilSrv.URL+"/cli/nildisp",
			strings.NewReader(url.Values{"command": {finiteCmd}, "mode": {"operational"}}.Encode()))
		require.NoError(t, rErr)
		nReq.SetBasicAuth(allowUser, "synthetic")
		nReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		nReq.Header.Set("Origin", nilSrv.URL)
		nResp, doErr := nilSrv.Client().Do(nReq)
		require.NoError(t, doErr)
		_ = nResp.Body.Close()
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Web tool page (`show ping`) with nil dispatcher -> RefusalUnavailable.
		renderer, rendErr := zeweb.NewRenderer()
		require.NoError(t, rendErr)
		wbHandler := zeweb.HandleWorkbench(renderer, schema, zeconfig.NewTree(), mgr, false)
		wbReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/show/tools/ping",
			strings.NewReader(url.Values{"destination": {"192.0.2.1"}}.Encode()))
		wbReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		wbMux := http.NewServeMux()
		wbMux.Handle("/show/tools/ping", wbHandler)
		wbSrv := httptest.NewServer(zeweb.AuthMiddlewareWithAudit(webSessions, refusalTestAuth{allowUser: allowUser}, zeweb.RequireSameOrigin(wbMux), nil))
		t.Cleanup(wbSrv.Close)
		toolReq, rErr := http.NewRequestWithContext(t.Context(), http.MethodPost, wbSrv.URL+"/show/tools/ping",
			strings.NewReader(url.Values{"destination": {"192.0.2.1"}}.Encode()))
		require.NoError(t, rErr)
		toolReq.SetBasicAuth(allowUser, "synthetic")
		toolReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		toolReq.Header.Set("Origin", wbSrv.URL)
		toolResp, doErr := wbSrv.Client().Do(toolReq)
		require.NoError(t, doErr)
		_ = toolResp.Body.Close()
		_ = wbReq
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, "show ping", got[0].Path)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Related-tool overlay (`HandleRelatedToolRun`, `show bgp peer`) with nil dispatcher -> RefusalUnavailable.
		tree := zeconfig.NewTree()
		peerNode := zeconfig.NewTree()
		connNode := zeconfig.NewTree()
		remoteNode := zeconfig.NewTree()
		remoteNode.Set("ip", "10.0.0.1")
		connNode.SetContainer("remote", remoteNode)
		peerNode.SetContainer("connection", connNode)
		tree.GetOrCreateContainer("bgp").AddListEntry("peer", "thomas", peerNode)
		ovMux := http.NewServeMux()
		ovMux.Handle("POST /related/run", zeweb.HandleRelatedToolRun(renderer, schema, tree, mgr, nil))
		ovSrv := httptest.NewServer(zeweb.AuthMiddlewareWithAudit(webSessions, refusalTestAuth{allowUser: allowUser}, zeweb.RequireSameOrigin(ovMux), nil))
		t.Cleanup(ovSrv.Close)
		ovReq, rErr := http.NewRequestWithContext(t.Context(), http.MethodPost, ovSrv.URL+"/related/run",
			strings.NewReader(url.Values{"tool_id": {"peer-detail"}, "context_path": {"bgp/peer/thomas"}}.Encode()))
		require.NoError(t, rErr)
		ovReq.SetBasicAuth(allowUser, "synthetic")
		ovReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		ovReq.Header.Set("Origin", ovSrv.URL)
		ovResp, doErr := ovSrv.Client().Do(ovReq)
		require.NoError(t, doErr)
		_ = ovResp.Body.Close()
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, "show bgp peer", got[0].Path)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)
	})

	// 5. REST / gRPC / APIEngine (Execute, Stream, apiStreamSource, OpenSession).
	t.Run("api engine", func(t *testing.T) {
		reporter := serverRefusalReporter(hubServer, audit.REST)
		engine := buildAPIEngine(hubServer)

		// Execute: ReadOnly surface on non-read-only command -> RefusalAuthorization.
		_, rErr := engine.Execute(t.Context(), &api.ExecuteRequest{
			Command: actionCmd,
			Caller:  api.CallerIdentity{Username: allowUser, Surface: audit.REST, ReadOnly: true, Authorizer: allowPolicy},
		})
		require.Error(t, rErr)
		got := obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		// Execute: bad pipe -> RefusalLine (1 report).
		_, rErr = engine.Execute(t.Context(), &api.ExecuteRequest{
			Command: finiteCmd + " | unknownpipe",
			Caller:  api.CallerIdentity{Username: allowUser, Surface: audit.REST, Authorizer: allowPolicy},
		})
		require.Error(t, rErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)

		// Execute: monitor on one-shot endpoint -> RefusalEndpoint (from dispatcher, 1 report).
		_, rErr = engine.Execute(t.Context(), &api.ExecuteRequest{
			Command: monitorCmd,
			Caller:  api.CallerIdentity{Username: allowUser, Surface: audit.REST, Authorizer: allowPolicy},
		})
		require.Error(t, rErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalEndpoint, got[0].Kind)

		// Execute: failing CommandSource -> RefusalUnavailable (1 report).
		brokenCmdEngine := api.NewAPIEngine(serverDispatcher(hubServer, audit.REST), func() ([]api.CommandMeta, error) {
			return nil, errors.New("commands unreadable")
		}, nil, apiStreamSource(hubServer))
		brokenCmdEngine.SetRefusalReporter(reporter)
		_, rErr = brokenCmdEngine.Execute(t.Context(), &api.ExecuteRequest{
			Command: finiteCmd,
			Caller:  api.CallerIdentity{Username: allowUser, Surface: audit.REST, Authorizer: allowPolicy},
		})
		require.Error(t, rErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Stream: finite line handed to apiStreamSource -> RefusalEndpoint.
		_, _, sErr := engine.Stream(t.Context(), &api.StreamRequest{
			Command: finiteCmd,
			Caller:  api.CallerIdentity{Username: allowUser, Surface: audit.GRPC, Authorizer: allowPolicy},
		})
		require.Error(t, sErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalEndpoint, got[0].Kind)

		// Stream: denied monitor -> RefusalAuthorization.
		_, _, sErr = engine.Stream(t.Context(), &api.StreamRequest{
			Command: monitorCmd,
			Caller:  api.CallerIdentity{Username: denyUser, Surface: audit.REST, Authorizer: denyPolicy},
		})
		require.Error(t, sErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		// Stream: nil StreamSource -> RefusalUnavailable.
		noStreamEngine := api.NewAPIEngine(nil, apiCommandLister(commandMetaSource(hubServer)), nil, nil)
		noStreamEngine.SetRefusalReporter(reporter)
		_, _, sErr = noStreamEngine.Stream(t.Context(), &api.StreamRequest{
			Command: monitorCmd,
			Caller:  api.CallerIdentity{Username: allowUser, Surface: audit.REST},
		})
		require.Error(t, sErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// OpenSession: ReadOnly -> RefusalAuthorization; command lister error -> Unavailable;
		// bad param -> Line; finite or monitor reaching openWithDispatcher -> Endpoint.
		_, oErr := engine.OpenSession(t.Context(), api.CallerIdentity{
			Username: allowUser, Surface: audit.GRPC, ReadOnly: true, Authorizer: allowPolicy,
		}, api.SessionOpenRequest{Command: finiteCmd}, nil)
		require.Error(t, oErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		brokenCmdEngine.SetSessionOpener(apiSessionOpener(hubServer))
		_, oErr = brokenCmdEngine.OpenSession(t.Context(), api.CallerIdentity{
			Username: allowUser, Surface: audit.GRPC, Authorizer: allowPolicy,
		}, api.SessionOpenRequest{Command: finiteCmd}, nil)
		require.Error(t, oErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		_, oErr = engine.OpenSession(t.Context(), api.CallerIdentity{
			Username: allowUser, Surface: audit.GRPC, Authorizer: allowPolicy,
		}, api.SessionOpenRequest{Command: finiteCmd, Params: map[string]string{"bad": "val with space"}}, nil)
		require.Error(t, oErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)

		_, oErr = engine.OpenSession(t.Context(), api.CallerIdentity{
			Username: allowUser, Surface: audit.GRPC, Authorizer: allowPolicy,
		}, api.SessionOpenRequest{Command: finiteCmd}, nil)
		require.Error(t, oErr)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalEndpoint, got[0].Kind)
	})

	// 6. MCP Streamable HTTP (scope denial, lister error, nil dispatcher, monitor endpoint).
	t.Run("mcp", func(t *testing.T) {
		reporter := serverRefusalReporter(hubServer, audit.MCP)
		callMCP := func(hs *httptest.Server, bearer, toolName, argsJSON string) {
			paramsMap := map[string]any{
				"name":      toolName,
				"arguments": json.RawMessage(argsJSON),
				"_meta": map[string]any{
					"io.modelcontextprotocol/protocolVersion":    zemcp.ProtocolVersion,
					"io.modelcontextprotocol/clientCapabilities": map[string]any{},
				},
			}
			bodyBytes, jErr := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "tools/call",
				"params":  paramsMap,
			})
			require.NoError(t, jErr)
			req, rErr := http.NewRequestWithContext(t.Context(), http.MethodPost, hs.URL+zemcp.Endpoint, bytes.NewReader(bodyBytes))
			require.NoError(t, rErr)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("MCP-Protocol-Version", zemcp.ProtocolVersion)
			req.Header.Set("Mcp-Method", "tools/call")
			req.Header.Set("Mcp-Name", toolName)
			req.Header.Set("Authorization", "Bearer "+bearer)
			resp, doErr := hs.Client().Do(req)
			require.NoError(t, doErr)
			_ = resp.Body.Close()
		}

		dispatchMCP := serverDispatcher(hubServer, audit.MCP)
		handler, mErr := zemcp.NewStreamable(zemcp.StreamableConfig{
			AuthMode:        zemcp.AuthSecretList,
			Dispatch:        dispatchMCP,
			Commands:        mcpCommandLister(commandMetaSource(hubServer)),
			RefusalReporter: reporter,
			SecretList: []zemcp.SecretListEntry{
				{Name: "mcp-read", Secret: "read-secret", Scopes: []string{zemcp.ScopeRead}},
				{Name: "mcp-admin", Secret: "admin-secret", Scopes: []string{zemcp.ScopeAdmin}},
			},
		})
		require.NoError(t, mErr)
		t.Cleanup(func() { handler.Close() })
		hs := httptest.NewServer(handler)
		t.Cleanup(hs.Close)

		// Insufficient scope on actionCmd via ze_execute -> RefusalAuthorization.
		callMCP(hs, "read-secret", "ze_execute", `{"command":"`+actionCmd+`"}`)
		got := obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, actionCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		// Monitor command via ze_execute -> RefusalEndpoint (from dispatcher, since policy fails or StreamingOnly).
		disp.SetAuthorizer(allowPolicy)
		t.Cleanup(func() { disp.SetAuthorizer(denyPolicy) })
		callMCP(hs, "admin-secret", "ze_execute", `{"command":"`+monitorCmd+`"}`)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, monitorCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalEndpoint, got[0].Kind)

		// Unreadable Commands metadata on Streamable -> RefusalUnavailable.
		brokenHandler, mErr := zemcp.NewStreamable(zemcp.StreamableConfig{
			AuthMode:        zemcp.AuthSecretList,
			Dispatch:        dispatchMCP,
			Commands:        func() ([]zemcp.CommandInfo, error) { return nil, errors.New("meta unreadable") },
			RefusalReporter: reporter,
			SecretList: []zemcp.SecretListEntry{
				{Name: "mcp-read", Secret: "read-secret", Scopes: []string{zemcp.ScopeRead}},
			},
		})
		require.NoError(t, mErr)
		t.Cleanup(func() { brokenHandler.Close() })
		bhs := httptest.NewServer(brokenHandler)
		t.Cleanup(bhs.Close)
		callMCP(bhs, "read-secret", "ze_execute", `{"command":"`+finiteCmd+`"}`)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Nil dispatcher on Streamable -> RefusalUnavailable.
		nilDispHandler, mErr := zemcp.NewStreamable(zemcp.StreamableConfig{
			AuthMode:        zemcp.AuthSecretList,
			Commands:        mcpCommandLister(commandMetaSource(hubServer)),
			RefusalReporter: reporter,
			SecretList: []zemcp.SecretListEntry{
				{Name: "mcp-admin", Secret: "admin-secret", Scopes: []string{zemcp.ScopeAdmin}},
			},
		})
		require.NoError(t, mErr)
		t.Cleanup(func() { nilDispHandler.Close() })
		nhs := httptest.NewServer(nilDispHandler)
		t.Cleanup(nhs.Close)
		callMCP(nhs, "admin-secret", "ze_execute", `{"command":"`+finiteCmd+`"}`)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)
	})

	// 7. Interactive SSH cli.Model, attached console (zecli.NewAttachedModel),
	// and standalone config-edit model (no refusal callback).
	t.Run("interactive ssh model and attached console", func(t *testing.T) {
		reporter := serverRefusalReporter(hubServer, audit.SSH)

		// Interactive SSH cli.Model (daemon authority).
		m := cli.NewCommandModel(cli.FilesystemAuthorityDaemon)
		m.SetAuditRecorder(nil, audit.SSH, denyUser, "192.0.2.40:22")
		m.SetLineResolver(disp.LineResolver())
		m.SetRefusalReporter(reporter)
		m.SetMonitorFactory(sshMonitorSessionFactory(hubServer, disp)(denyUser, "192.0.2.40:22", denyPolicy))
		m.SetCommandExecutor(func(string) (cli.CommandOutput, error) {
			return cli.CommandOutput{}, errors.New("not reached")
		})

		runModelCmd := func(model cli.Model, line string) cli.Model {
			model.SetInput(line)
			next, cmd := model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
			if updated, ok := next.(cli.Model); ok {
				model = updated
			}
			if cmd != nil {
				if msg := cmd(); msg != nil {
					next2, _ := model.Update(msg)
					if updated2, ok := next2.(cli.Model); ok {
						model = updated2
					}
				}
			}
			return model
		}

		// Pipe error on finite command -> 1 report (RefusalLine).
		m = runModelCmd(m, finiteCmd+" | unknownpipe")
		got := obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, finiteCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)

		// Refused monitor via sshMonitorSessionFactory -> 1 report (NOT 2).
		m = runModelCmd(m, monitorCmd)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, monitorCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		// Nil command executor on operational command -> 1 report (RefusalUnavailable).
		noExecModel := cli.NewCommandModel(cli.FilesystemAuthorityDaemon)
		noExecModel.SetAuditRecorder(nil, audit.SSH, denyUser, "192.0.2.41:22")
		noExecModel.SetLineResolver(disp.LineResolver())
		noExecModel.SetRefusalReporter(reporter)
		_ = runModelCmd(noExecModel, finiteCmd)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalUnavailable, got[0].Kind)

		// Attached console (`ze start --cli`): reports refused pipes, denied
		// commands via dispatcher, and monitors (`endpoint`) with no factory.
		cliDispatch := serverDispatcher(hubServer, audit.CLI)
		attachedDispatch := func(line string) (cli.CommandOutput, error) {
			rendered, dErr := cliDispatch.Answer(t.Context(), plugin.CallerIdentity{
				Username: "root", RemoteAddr: "local", Authorizer: denyPolicy, RendersResidualChain: true,
			}, line)
			if rendered == nil {
				return cli.CommandOutput{}, dErr
			}
			return cli.CommandOutput{Text: rendered.Output, TransportComplete: rendered.TransportComplete}, dErr
		}
		attached, aErr := zecli.NewAttachedModel(
			attachedDispatch,
			attachedDispatch,
			nil,
			serverOperationalCommand(hubServer),
			serverRefusalReporter(hubServer, audit.CLI),
		)
		require.NoError(t, aErr)
		t.Cleanup(func() { _ = attached.Close() })
		attached.SetLineResolver(disp.LineResolver())

		attached = runModelCmd(attached, finiteCmd+" | unknownpipe")
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalLine, got[0].Kind)

		attached = runModelCmd(attached, finiteCmd)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, plugindispatch.RefusalAuthorization, got[0].Kind)

		attached = runModelCmd(attached, monitorCmd)
		got = obs.drain(t, disp)
		require.Len(t, got, 1)
		assert.Equal(t, monitorCmd, got[0].Path)
		assert.Equal(t, plugindispatch.RefusalEndpoint, got[0].Kind)

		// Standalone `ze config edit` model (no SetRefusalReporter) answers as before with 0 reports.
		standalone := cli.NewCommandModel(cli.FilesystemAuthorityOperatorLocal)
		standalone.SetCommandExecutor(func(string) (cli.CommandOutput, error) {
			return cli.CommandOutput{}, errors.New("ssh failed")
		})
		standalone = runModelCmd(standalone, finiteCmd+" | unknownpipe")
		_ = runModelCmd(standalone, monitorCmd)
		assert.Empty(t, obs.drain(t, disp))
	})

	// 8. system command complete args never triggers refusal observer.
	t.Run("tab completion emits zero reports", func(t *testing.T) {
		_, cErr := disp.Dispatch(&plugindispatch.CommandContext{
			Server:     hubServer,
			Username:   denyUser,
			Surface:    audit.SSH,
			Authorizer: denyPolicy,
		}, `system command complete args command "`+finiteCmd+`" partial ""`)
		_ = cErr
		assert.Empty(t, obs.drain(t, disp))
	})
}
