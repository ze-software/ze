//go:build ze_web && ze_ssh && ze_rest && ze_grpc

// Design: docs/architecture/api/commands.md -- every stream surface carries caller authorizer.
// Related: server_stream.go, service_ssh.go, ssh_monitor_session.go, api.go.

package hub

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	apigrpc "github.com/ze-software/ze/internal/component/api/grpc"
	"github.com/ze-software/ze/internal/component/api/rest"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/managed"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/metrics"
)

type surfaceUserAuthenticator struct {
	allowUser string
	allowAuth plugin.Authorizer
	denyUser  string
	denyAuth  plugin.Authorizer
}

func (a surfaceUserAuthenticator) Authenticate(req aaa.AuthRequest) (aaa.AuthResult, error) {
	if req.Password != "synthetic" {
		return aaa.AuthResult{}, nil
	}
	switch req.Username {
	case a.allowUser:
		return aaa.AuthResult{Authenticated: true, Authorizer: a.allowAuth}, nil
	case a.denyUser:
		return aaa.AuthResult{Authenticated: true, Authorizer: a.denyAuth}, nil
	default:
		if req.Username == "global-op" && a.allowAuth != nil {
			return aaa.AuthResult{Authenticated: true, Authorizer: a.allowAuth}, nil
		}
		return aaa.AuthResult{}, nil
	}
}

// VALIDATES: spec-fleet-9 AC-23 and WP10: all five stream surfaces (web terminal
// /cli/stream, SSH exec, interactive SSH monitor session, REST stream, and gRPC
// stream) place the accepted session CallerAuthorizer onto the handler context.
// An allowed caller receives live relayed monitor events from the device; a
// caller whose profile passes command admission on `monitor fleet command` but
// lacks relay read class on the target device is refused on the hub with zero
// device invocations; a context with no authorizer fails closed.
//
// MUTATION: omit plugin.WithCallerAuthorizer on any stream surface dispatch site
// in server_stream.go, service_ssh.go, ssh_monitor_session.go, or api.go; that
// surface fails the allowed caller check with missing stream caller authorizer.
func TestRelayMonitorSurfaces(t *testing.T) {
	const (
		deviceName  = "edge-01"
		clientToken = "relay-stream-surfaces-token-at-least-32-chars"
		devMonCmd   = "monitor test relay-surfaces"
		monitorLine = `monitor fleet command device edge-01 run "monitor test relay-surfaces"`
		allowUser   = "allow-op"
		denyUser    = "deny-op"
	)

	// Start a managed hub server with CA trust root.
	source, _ := suppliedBootCA(t, "Stream Surfaces CA")
	hubStore := newTestStore(t)
	root, err := localCAForEarlyPlugins(source, hubStore, nil)
	require.NoError(t, err)

	hubSrv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: localCAAuthority(root),
		Listeners: []managedhub.ManagedListener{{
			Addr:    "127.0.0.1:0",
			Clients: map[string]string{deviceName: clientToken},
		}},
		ReadConfig: func(string) ([]byte, error) { return []byte("/* cfg */"), nil },
	})
	require.NoError(t, err)
	require.NoError(t, hubSrv.Start(t.Context()))
	t.Cleanup(hubSrv.Stop)

	// Device-side plugin server with a registered test monitor streaming handler.
	deviceServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(deviceServer.Stop)
	require.NoError(t, deviceServer.StartWithContext(t.Context()))
	deviceDisp := deviceServer.Dispatcher()

	var deviceHits atomic.Int32
	plugindispatch.RegisterStreamingHandler(devMonCmd, plugindispatch.OneShotStreamingOnly,
		func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
			deviceHits.Add(1)
			_, writeErr := io.WriteString(w, "surface-event-1\n")
			return writeErr
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(devMonCmd) })

	// Connect real managed client session to hubSrv granting built-in admin.
	clientStore := newTestStore(t)
	require.NoError(t, clientStore.WriteFile("ze.conf", []byte("/* cfg */"), 0o600))
	deviceGrant := managed.ResolveRelayGrant([]plugin.HubClientConfig{{
		Name:         deviceName,
		RelayProfile: "admin",
	}}, []string{"admin"})
	deviceAdminAuth := authz.StoreAuthorizer{Store: nil}

	clientCtx, clientCancel := context.WithCancel(t.Context())
	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		managed.RunManagedClient(clientCtx, &managed.ClientConfig{
			Name:          deviceName,
			Server:        hubSrv.Addrs()[0].String(),
			SourceAddress: "auto",
			Token:         clientToken,
			TLSInsecure:   true,
			Baseline:      managed.NewBaselineAccess(clientStore),
			Handler:       &managed.Handler{Validate: func([]byte) error { return nil }},
			RelayPool:     managed.NewRelayPool(),
			RelayGrant:    func() managed.RelayGrant { return deviceGrant },
			OnSessionFailure: func(f managed.HubSessionFailure) {
				t.Logf("managed client session failure (%v): %s", f.Step, f.Error)
			},
			CommitOver: func(data []byte, check func([]byte) error) error {
				active, _ := clientStore.ReadFile("ze.conf")
				if checkErr := check(active); checkErr != nil {
					return checkErr
				}
				return clientStore.WriteFile("ze.conf", data, 0o600)
			},
			Relay: managed.RelayDaemon{
				Dispatcher: func() *plugindispatch.Dispatcher { return deviceDisp },
				Dispatch: func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
					return deviceDisp.Dispatch(&plugindispatch.CommandContext{
						RequestContext: ctx,
						Username:       caller.Username,
						RemoteAddr:     caller.RemoteAddr,
						Surface:        caller.Surface,
						Authorizer:     caller.Authorizer,
					}, line)
				},
				Stream:          serverStreamDispatcher(deviceServer),
				LocalAuthorizer: func() aaa.Authorizer { return deviceAdminAuth },
			},
		})
	}()
	t.Cleanup(func() {
		clientCancel()
		select {
		case <-clientDone:
		case <-time.After(5 * time.Second):
			t.Error("managed client did not stop before cleanup")
		}
	})

	require.Eventually(t, func() bool {
		rec, devErr := managedhub.ManagedDeviceByName(deviceName)
		return devErr == nil && rec.Connected && rec.Relay.Grant == managedhub.ManagedRelayGranted
	}, 5*time.Second, 20*time.Millisecond, "managed client did not advertise relay grant")

	// Hub-side plugin server with RBAC enabled (HasAuthorizer() == true).
	hubServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(hubServer.Stop)
	require.NoError(t, hubServer.StartWithContext(t.Context()))

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "surface-global",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Allow},
	})
	store.AddProfile(authz.Profile{
		Name: "surface-allow-edge01",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "monitor fleet command"},
				{Number: 20, Action: authz.Allow, Match: "show fleet device | limit name edge-01"},
			},
		},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "request fleet command device edge-01 run"},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "surface-deny-edge01",
		// Command authorization (Run) passes monitor fleet command so execution reaches
		// handleMonitorFleetCommandDeviceRun, where AuthorizeFleetRelayClass must deny edge-01.
		Run: authz.Section{Default: authz.Allow},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "request fleet command device edge-02 run"},
			},
		},
	})
	store.AssignProfiles("global-op", []string{"surface-global"})
	store.AssignProfiles(allowUser, []string{"surface-allow-edge01"})
	store.AssignProfiles(denyUser, []string{"surface-deny-edge01"})
	hubAuth := authz.StoreAuthorizer{Store: store}
	hubServer.Dispatcher().SetAuthorizer(hubAuth)
	require.True(t, hubServer.Dispatcher().HasAuthorizer())

	allowAuth := hubAuth
	denyAuth := hubAuth

	// 1. Web terminal (/cli/stream).
	t.Run("web terminal", func(t *testing.T) {
		views := zeweb.NewCLIViewTransport(serverStreamAdmission(hubServer), nil)
		mux := http.NewServeMux()
		mux.Handle("POST /cli/stream", views.Handler(nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("monitor reached finite command handler")
		}), serverStreamDispatcher(hubServer)))
		webSessions := zeweb.NewSessionStore(func() ([]authz.UserConfig, error) { return nil, nil })
		webHandler := zeweb.AuthMiddlewareWithAudit(webSessions, surfaceUserAuthenticator{
			allowUser: allowUser,
			allowAuth: allowAuth,
			denyUser:  denyUser,
			denyAuth:  denyAuth,
		}, zeweb.RequireSameOrigin(mux), nil)
		srv := httptest.NewServer(webHandler)
		t.Cleanup(srv.Close)

		postStream := func(user string) (int, string) {
			form := url.Values{"command": {monitorLine}, "mode": {"operational"}}
			req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/cli/stream", strings.NewReader(form.Encode()))
			require.NoError(t, reqErr)
			req.SetBasicAuth(user, "synthetic")
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", srv.URL)
			resp, doErr := srv.Client().Do(req)
			require.NoError(t, doErr)
			defer func() { _ = resp.Body.Close() }() //nolint:errcheck // test cleanup
			body, readErr := io.ReadAll(resp.Body)
			require.NoError(t, readErr)
			return resp.StatusCode, string(body)
		}

		deviceHits.Store(0)
		code, body := postStream(allowUser)
		require.Equal(t, http.StatusOK, code, "body: %s", body)
		assert.Contains(t, body, "surface-event-1")
		assert.Equal(t, int32(1), deviceHits.Load())

		deviceHits.Store(0)
		code, body = postStream(denyUser)
		assert.NotEqual(t, http.StatusOK, code, "denied caller got HTTP 200: %s", body)
		assert.NotContains(t, body, "surface-event-1")
		assert.Zero(t, deviceHits.Load(), "denied web caller reached device")

		deviceHits.Store(0)
		var out bytes.Buffer
		handled, noAuthErr := serverStreamDispatcher(hubServer)(t.Context(), plugin.CallerIdentity{
			Username:   "anon",
			RemoteAddr: "127.0.0.1:1234",
		}, monitorLine, &out)
		assert.True(t, handled)
		require.ErrorIs(t, noAuthErr, plugin.ErrStreamUnauthorized)
		assert.Zero(t, deviceHits.Load(), "no-authorizer web call reached device")
	})

	// 2. SSH exec (sshStreamingExecutorFactory).
	t.Run("ssh exec", func(t *testing.T) {
		execFactory := sshStreamingExecutorFactory(hubServer, hubServer.Dispatcher())
		var out bytes.Buffer

		deviceHits.Store(0)
		require.NoError(t, execFactory(allowUser, "192.0.2.10:2222", allowAuth)(t.Context(), &out, zessh.StreamRequest{
			Line:      monitorLine,
			Rendering: command.StreamRenderingTerminal,
		}))
		assert.Equal(t, "surface-event-1\n", out.String())
		assert.Equal(t, int32(1), deviceHits.Load())

		out.Reset()
		deviceHits.Store(0)
		denyErr := execFactory(denyUser, "192.0.2.10:2222", denyAuth)(t.Context(), &out, zessh.StreamRequest{
			Line:      monitorLine,
			Rendering: command.StreamRenderingTerminal,
		})
		require.Error(t, denyErr)
		assert.Empty(t, out.String())
		assert.Zero(t, deviceHits.Load(), "denied ssh exec caller reached device")

		out.Reset()
		deviceHits.Store(0)
		nilErr := execFactory(allowUser, "192.0.2.10:2222", nil)(t.Context(), &out, zessh.StreamRequest{
			Line:      monitorLine,
			Rendering: command.StreamRenderingTerminal,
		})
		require.ErrorIs(t, nilErr, plugindispatch.ErrUnauthorized)
		assert.Zero(t, deviceHits.Load(), "nil-authorizer ssh exec caller reached device")
	})

	// 3. Interactive SSH session (sshMonitorSessionFactory / handlerMonitorSession.run).
	t.Run("ssh interactive", func(t *testing.T) {
		monFactory := sshMonitorSessionFactory(hubServer, hubServer.Dispatcher())

		deviceHits.Store(0)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		sess, openErr := monFactory(allowUser, "192.0.2.11:2222", allowAuth)(ctx, monitorLine)
		require.NoError(t, openErr)
		first, ok := <-sess.EventChan
		require.True(t, ok, "interactive monitor ended before emitting event")
		assert.Equal(t, "surface-event-1", first)
		cancel()
		for range sess.EventChan {
		}
		assert.Equal(t, int32(1), deviceHits.Load())

		deviceHits.Store(0)
		denyCtx, denyCancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer denyCancel()
		denySess, openErr := monFactory(denyUser, "192.0.2.11:2222", denyAuth)(denyCtx, monitorLine)
		require.NoError(t, openErr)
		var lines []string
		for line := range denySess.EventChan {
			lines = append(lines, line)
		}
		require.NotEmpty(t, lines, "denied interactive monitor produced no error line")
		assert.True(t, strings.HasPrefix(lines[0], "error: "), "got %v", lines)
		assert.Zero(t, deviceHits.Load(), "denied interactive caller reached device")

		deviceHits.Store(0)
		_, nilOpenErr := monFactory(allowUser, "192.0.2.11:2222", nil)(t.Context(), monitorLine)
		require.ErrorIs(t, nilOpenErr, plugindispatch.ErrUnauthorized)
		assert.Zero(t, deviceHits.Load(), "nil-authorizer interactive caller reached device")
	})

	apiAuth := func() api.Authentication {
		return api.Authentication{
			Authenticate: func(header, _ string) (api.CallerIdentity, bool) {
				raw, ok := strings.CutPrefix(header, "Bearer ")
				if !ok {
					return api.CallerIdentity{}, false
				}
				switch raw {
				case allowUser + ":secret":
					return api.CallerIdentity{Username: allowUser, Authorizer: allowAuth}, true
				case denyUser + ":secret":
					return api.CallerIdentity{Username: denyUser, Authorizer: denyAuth}, true
				default:
					return api.CallerIdentity{}, false
				}
			},
		}
	}

	// 4. REST stream.
	t.Run("rest stream", func(t *testing.T) {
		engine := buildAPIEngine(hubServer)
		restSrv, rErr := rest.NewRESTServer(rest.RESTConfig{
			ListenAddrs:    []string{"127.0.0.1:0"},
			Authentication: apiAuth,
		}, engine, nil, nil)
		require.NoError(t, rErr)
		serveCtx, serveCancel := context.WithCancel(t.Context())
		errCh, sErr := restSrv.Start(serveCtx)
		require.NoError(t, sErr)
		t.Cleanup(func() {
			serveCancel()
			stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			require.NoError(t, restSrv.Shutdown(stopCtx))
			for e := range errCh {
				require.NoError(t, e)
			}
		})

		base := "http://" + restSrv.Address()
		callStream := func(token string) (int, string) {
			u := fmt.Sprintf("%s/api/v1/execute/stream?command=%s", base, url.QueryEscape(monitorLine))
			req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, u, http.NoBody)
			require.NoError(t, reqErr)
			req.Header.Set("Authorization", "Bearer "+token)
			resp, doErr := (&http.Client{Timeout: 5 * time.Second}).Do(req)
			require.NoError(t, doErr)
			defer func() { _ = resp.Body.Close() }() //nolint:errcheck // test cleanup
			var out strings.Builder
			scanner := bufio.NewScanner(resp.Body)
			for scanner.Scan() {
				out.WriteString(scanner.Text())
				out.WriteByte('\n')
			}
			return resp.StatusCode, out.String()
		}

		deviceHits.Store(0)
		code, body := callStream(allowUser + ":secret")
		require.Equal(t, http.StatusOK, code, "body: %s", body)
		assert.Contains(t, body, "data: surface-event-1")
		assert.Equal(t, int32(1), deviceHits.Load())

		deviceHits.Store(0)
		code, body = callStream(denyUser + ":secret")
		assert.NotEqual(t, http.StatusOK, code, "denied REST stream got HTTP 200: %s", body)
		assert.Zero(t, deviceHits.Load(), "denied REST caller reached device")

		deviceHits.Store(0)
		_, _, noAuthErr := apiStreamSource(hubServer)(t.Context(), api.CallerIdentity{
			Username: allowUser,
			Surface:  audit.REST,
		}, monitorLine)
		require.Error(t, noAuthErr)
		assert.Contains(t, noAuthErr.Error(), "no caller authorizer")
		assert.Zero(t, deviceHits.Load(), "no-authorizer REST call reached device")
	})

	// 5. gRPC stream.
	t.Run("grpc stream", func(t *testing.T) {
		engine := buildAPIEngine(hubServer)
		grpcSrv, gErr := apigrpc.NewGRPCServer(apigrpc.GRPCConfig{
			ListenAddrs:    []string{"127.0.0.1:0"},
			Authentication: apiAuth,
		}, engine, nil)
		require.NoError(t, gErr)
		errCh, sErr := grpcSrv.Start(t.Context())
		require.NoError(t, sErr)
		t.Cleanup(func() {
			grpcSrv.Stop()
			for e := range errCh {
				require.NoError(t, e)
			}
		})

		conn, dErr := grpc.NewClient(grpcSrv.Address(), grpc.WithTransportCredentials(insecure.NewCredentials()))
		require.NoError(t, dErr)
		t.Cleanup(func() { _ = conn.Close() })
		client := zepb.NewZeServiceClient(conn)

		deviceHits.Store(0)
		allowCtx := metadata.NewOutgoingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+allowUser+":secret"))
		allowStream, stErr := client.Stream(allowCtx, &zepb.CommandRequest{Command: monitorLine})
		require.NoError(t, stErr)
		first, recvErr := allowStream.Recv()
		require.NoError(t, recvErr)
		assert.Equal(t, "surface-event-1", string(first.GetData()))
		assert.Equal(t, int32(1), deviceHits.Load())

		deviceHits.Store(0)
		denyCtx := metadata.NewOutgoingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+denyUser+":secret"))
		denyStream, stErr := client.Stream(denyCtx, &zepb.CommandRequest{Command: monitorLine})
		if stErr == nil {
			_, stErr = denyStream.Recv()
		}
		require.Error(t, stErr)
		assert.Zero(t, deviceHits.Load(), "denied gRPC caller reached device")
	})

	// 6. Panic containment across all 5 stream surfaces (WP11, AC-24).
	t.Run("panic containment", func(t *testing.T) {
		testStreamSurfacePanicContainment(t, hubServer, hubAuth)
	})
}

func testStreamSurfacePanicContainment(t *testing.T, hubServer *pluginserver.Server, globalAuth plugin.Authorizer) {
	t.Helper()
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	reg := metrics.NewPrometheusRegistry()
	setStreamPanicMetrics(reg)
	zessh.SetPanicMetrics(reg)

	acc := &webStreamAccounting{}
	hubServer.Dispatcher().SetAccountingHook(acc)
	t.Cleanup(func() { hubServer.Dispatcher().SetAccountingHook(nil) })

	const (
		globalUser  = "global-op"
		panicSecret = "secret-stream-panic-text-never-exposed"
		panicCmd    = "monitor test surface-panic"
		okCmd       = "monitor test surface-ok"
	)
	plugindispatch.RegisterStreamingHandler(panicCmd, plugindispatch.OneShotStreamingOnly,
		func(context.Context, plugindispatch.Runtime, io.Writer, string, command.ValidatedArgs) error {
			panic(panicSecret)
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(panicCmd) })

	plugindispatch.RegisterStreamingHandler(okCmd, plugindispatch.OneShotStreamingOnly,
		func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
			_, err := io.WriteString(w, "ok-after-panic\n")
			return err
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(okCmd) })

	snapshotCrashes := func() map[string]bool {
		out := make(map[string]bool)
		for _, c := range crashlog.ListCrashes() {
			out[c.Name] = true
		}
		return out
	}
	assertNewCrashContains := func(before map[string]bool) {
		t.Helper()
		var added []crashlog.CrashSummary
		for _, c := range crashlog.ListCrashes() {
			if !before[c.Name] {
				added = append(added, c)
			}
		}
		require.Len(t, added, 1, "expected exactly 1 new crash record")
		assert.Equal(t, crashlog.KindRecovered, added[0].Kind)
		assert.Contains(t, crashlog.ReadCrash(added[0].Name), panicSecret)
	}
	streamPanicCount := func(task string) uint64 {
		c, declared := streamPanics().guard.Panics(task)
		require.True(t, declared)
		return c
	}
	scrapeMetrics := func() string {
		rec := httptest.NewRecorder()
		reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		return rec.Body.String()
	}

	// Web terminal (/cli/stream) -> stream / web.
	t.Run("web terminal", func(t *testing.T) {
		views := zeweb.NewCLIViewTransport(serverStreamAdmission(hubServer), nil)
		mux := http.NewServeMux()
		mux.Handle("POST /cli/stream", views.Handler(nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("monitor reached finite command handler")
		}), serverStreamDispatcher(hubServer)))
		webSessions := zeweb.NewSessionStore(func() ([]authz.UserConfig, error) { return nil, nil })
		srv := httptest.NewServer(zeweb.AuthMiddlewareWithAudit(webSessions, surfaceUserAuthenticator{
			allowUser: globalUser,
			allowAuth: globalAuth,
		}, zeweb.RequireSameOrigin(mux), nil))
		t.Cleanup(srv.Close)

		post := func(line string) (int, string) {
			form := url.Values{"command": {line}, "mode": {"operational"}}
			req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/cli/stream", strings.NewReader(form.Encode()))
			require.NoError(t, reqErr)
			req.SetBasicAuth(globalUser, "synthetic")
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", srv.URL)
			resp, doErr := srv.Client().Do(req)
			require.NoError(t, doErr)
			defer func() { _ = resp.Body.Close() }() //nolint:errcheck // test cleanup
			body, readErr := io.ReadAll(resp.Body)
			require.NoError(t, readErr)
			return resp.StatusCode, string(body)
		}

		beforeCount := streamPanicCount(taskWebStream)
		beforeCrashes := snapshotCrashes()
		beforeStops := len(acc.stops)

		code, body := post(panicCmd)
		assert.NotEqual(t, http.StatusOK, code)
		assert.NotContains(t, body, panicSecret)
		assert.Contains(t, body, "ze show crashes | limit name ")
		assert.Equal(t, beforeCount+1, streamPanicCount(taskWebStream))
		assertNewCrashContains(beforeCrashes)
		assert.Len(t, acc.starts, len(acc.stops))
		assert.Equal(t, beforeStops+1, len(acc.stops))
		assert.Contains(t, scrapeMetrics(), `ze_task_panics_total{component="stream",task="web"}`)

		okCode, okBody := post(okCmd)
		require.Equal(t, http.StatusOK, okCode, okBody)
		assert.Equal(t, "ok-after-panic\n", okBody)
	})

	// SSH exec -> ssh / session.
	t.Run("ssh exec", func(t *testing.T) {
		sshSrv, err := zessh.NewServer(zessh.Config{
			Listen:      "127.0.0.1:0",
			HostKeyPath: filepath.Join(t.TempDir(), "test_host_key"),
			Authenticator: surfaceUserAuthenticator{
				allowUser: globalUser,
				allowAuth: globalAuth,
			},
		})
		require.NoError(t, err)
		sshSrv.SetLineResolver(hubServer.Dispatcher().LineResolver())
		sshSrv.SetStreamingExecutorFactory(sshStreamingExecutorFactory(hubServer, hubServer.Dispatcher()))
		require.NoError(t, sshSrv.Start(t.Context(), nil, nil))
		t.Cleanup(func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			require.NoError(t, sshSrv.Stop(stopCtx))
		})

		client, err := gossh.Dial("tcp", sshSrv.Address(), &gossh.ClientConfig{
			User:            globalUser,
			Auth:            []gossh.AuthMethod{gossh.Password("synthetic")},
			HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // test host key generated per run
			Timeout:         5 * time.Second,
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Close() })

		runSSH := func(line string) (string, string, error) {
			sess, sErr := client.NewSession()
			require.NoError(t, sErr)
			defer func() { _ = sess.Close() }() //nolint:errcheck // test cleanup
			var outBuf, errBuf bytes.Buffer
			sess.Stdout = &outBuf
			sess.Stderr = &errBuf
			rErr := sess.Run(line)
			return outBuf.String(), errBuf.String(), rErr
		}

		beforeCrashes := snapshotCrashes()
		beforeStops := len(acc.stops)

		outText, errText, runErr := runSSH(panicCmd)
		require.Error(t, runErr)
		assert.NotContains(t, outText+errText, panicSecret)
		assert.Contains(t, errText, "ze show crashes | limit name ")
		assertNewCrashContains(beforeCrashes)
		assert.Len(t, acc.starts, len(acc.stops))
		assert.Equal(t, beforeStops+1, len(acc.stops))
		assert.Contains(t, scrapeMetrics(), `ze_task_panics_total{component="ssh",task="session"}`)

		okOut, _, okErr := runSSH(okCmd)
		require.NoError(t, okErr)
		assert.Equal(t, "ok-after-panic\n", okOut)
	})

	// Interactive SSH session -> stream / ssh-interactive (and aborts | save).
	t.Run("ssh interactive", func(t *testing.T) {
		monFactory := sshMonitorSessionFactory(hubServer, hubServer.Dispatcher())
		savePath := filepath.Join(t.TempDir(), "abandoned-save.txt")
		beforeCount := streamPanicCount(taskSSHInteractiveStream)
		beforeCrashes := snapshotCrashes()
		beforeStops := len(acc.stops)

		sess, openErr := monFactory(globalUser, "192.0.2.12:2222", globalAuth)(t.Context(), panicCmd+" | save "+savePath)
		require.NoError(t, openErr)
		var lines []string
		for line := range sess.EventChan {
			lines = append(lines, line)
		}
		require.NotEmpty(t, lines)
		assert.True(t, strings.HasPrefix(lines[0], "error: "), "got %v", lines)
		assert.NotContains(t, strings.Join(lines, "\n"), panicSecret)
		assert.Contains(t, strings.Join(lines, "\n"), "ze show crashes | limit name ")
		assert.NoFileExists(t, savePath)
		assert.Equal(t, beforeCount+1, streamPanicCount(taskSSHInteractiveStream))
		assertNewCrashContains(beforeCrashes)
		assert.Len(t, acc.starts, len(acc.stops))
		assert.Equal(t, beforeStops+1, len(acc.stops))
		assert.Contains(t, scrapeMetrics(), `ze_task_panics_total{component="stream",task="ssh-interactive"}`)

		okCtx, okCancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer okCancel()
		okSess, err := monFactory(globalUser, "192.0.2.12:2222", globalAuth)(okCtx, okCmd)
		require.NoError(t, err)
		first, ok := <-okSess.EventChan
		require.True(t, ok)
		assert.Equal(t, "ok-after-panic", first)
		okCancel()
		for range okSess.EventChan {
		}
	})

	globalAPIAuth := func() api.Authentication {
		return api.Authentication{
			Authenticate: func(header, _ string) (api.CallerIdentity, bool) {
				if header == "Bearer "+globalUser+":secret" {
					return api.CallerIdentity{Username: globalUser, Authorizer: globalAuth}, true
				}
				return api.CallerIdentity{}, false
			},
		}
	}

	// REST stream -> stream / api.
	t.Run("rest stream", func(t *testing.T) {
		restSrv, err := rest.NewRESTServer(rest.RESTConfig{
			ListenAddrs:    []string{"127.0.0.1:0"},
			Authentication: globalAPIAuth,
		}, buildAPIEngine(hubServer), nil, nil)
		require.NoError(t, err)
		serveCtx, serveCancel := context.WithCancel(t.Context())
		errCh, err := restSrv.Start(serveCtx)
		require.NoError(t, err)
		t.Cleanup(func() {
			serveCancel()
			stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			require.NoError(t, restSrv.Shutdown(stopCtx))
			for e := range errCh {
				require.NoError(t, e)
			}
		})

		call := func(line string) (int, string) {
			u := fmt.Sprintf("http://%s/api/v1/execute/stream?command=%s", restSrv.Address(), url.QueryEscape(line))
			req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, u, http.NoBody)
			require.NoError(t, reqErr)
			req.Header.Set("Authorization", "Bearer "+globalUser+":secret")
			resp, doErr := (&http.Client{Timeout: 5 * time.Second}).Do(req)
			require.NoError(t, doErr)
			defer func() { _ = resp.Body.Close() }() //nolint:errcheck // test cleanup
			body, readErr := io.ReadAll(resp.Body)
			require.NoError(t, readErr)
			return resp.StatusCode, string(body)
		}

		beforeCount := streamPanicCount(taskAPIStream)
		beforeCrashes := snapshotCrashes()
		beforeStops := len(acc.stops)

		code, body := call(panicCmd)
		assert.NotEqual(t, http.StatusOK, code)
		assert.NotContains(t, body, panicSecret)
		assert.Contains(t, body, "ze show crashes | limit name ")
		assert.Equal(t, beforeCount+1, streamPanicCount(taskAPIStream))
		assertNewCrashContains(beforeCrashes)
		assert.Len(t, acc.starts, len(acc.stops))
		assert.Equal(t, beforeStops+1, len(acc.stops))
		assert.Contains(t, scrapeMetrics(), `ze_task_panics_total{component="stream",task="api"}`)

		okCode, okBody := call(okCmd)
		require.Equal(t, http.StatusOK, okCode, okBody)
		assert.Contains(t, okBody, "data: ok-after-panic")
	})

	// gRPC stream -> stream / api.
	t.Run("grpc stream", func(t *testing.T) {
		grpcSrv, err := apigrpc.NewGRPCServer(apigrpc.GRPCConfig{
			ListenAddrs:    []string{"127.0.0.1:0"},
			Authentication: globalAPIAuth,
		}, buildAPIEngine(hubServer), nil)
		require.NoError(t, err)
		errCh, err := grpcSrv.Start(t.Context())
		require.NoError(t, err)
		t.Cleanup(func() {
			grpcSrv.Stop()
			for e := range errCh {
				require.NoError(t, e)
			}
		})

		conn, err := grpc.NewClient(grpcSrv.Address(), grpc.WithTransportCredentials(insecure.NewCredentials()))
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		client := zepb.NewZeServiceClient(conn)

		beforeCount := streamPanicCount(taskAPIStream)
		beforeCrashes := snapshotCrashes()
		beforeStops := len(acc.stops)

		ctx := metadata.NewOutgoingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+globalUser+":secret"))
		stream, stErr := client.Stream(ctx, &zepb.CommandRequest{Command: panicCmd})
		if stErr == nil {
			_, stErr = stream.Recv()
		}
		require.Error(t, stErr)
		assert.NotContains(t, stErr.Error(), panicSecret)
		assert.Contains(t, stErr.Error(), "ze show crashes | limit name ")
		assert.Equal(t, beforeCount+1, streamPanicCount(taskAPIStream))
		assertNewCrashContains(beforeCrashes)
		assert.Len(t, acc.starts, len(acc.stops))
		assert.Equal(t, beforeStops+1, len(acc.stops))

		okStream, okErr := client.Stream(ctx, &zepb.CommandRequest{Command: okCmd})
		require.NoError(t, okErr)
		first, recvErr := okStream.Recv()
		require.NoError(t, recvErr)
		assert.Equal(t, "ok-after-panic", string(first.GetData()))
	})
}
