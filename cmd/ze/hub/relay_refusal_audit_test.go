//go:build ze_web && ze_ssh && ze_rest && ze_grpc && ze_mcp

// Design: docs/architecture/fleet-config.md -- every refused relay command leaves one denied command.relay audit entry.
// Related: refused_line_surfaces_test.go, relay_stream_surfaces_test.go.

package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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
	"github.com/ze-software/ze/internal/component/cli"
	zecli "github.com/ze-software/ze/internal/component/cli/client"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	zeconfigcmd "github.com/ze-software/ze/internal/component/config/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zemcp "github.com/ze-software/ze/internal/component/mcp"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
)

type relayAuditUserAuth struct {
	allowUser    string
	allowAuth    plugin.Authorizer
	denyAuth     plugin.Authorizer
	readOnlyAuth plugin.Authorizer
	readOnlyUser string
}

func (a relayAuditUserAuth) Authenticate(req aaa.AuthRequest) (aaa.AuthResult, error) {
	if req.Password != "synthetic" {
		return aaa.AuthResult{}, nil
	}
	if req.Username == a.allowUser {
		return aaa.AuthResult{Authenticated: true, Authorizer: a.allowAuth}, nil
	}
	if req.Username == a.readOnlyUser {
		return aaa.AuthResult{Authenticated: true, Authorizer: a.readOnlyAuth}, nil
	}
	return aaa.AuthResult{Authenticated: true, Authorizer: a.denyAuth}, nil
}

type relayAuditAllowAllScope struct{}

func (relayAuditAllowAllScope) FleetScopeAuth() (aaa.Authorizer, string, bool) {
	return nil, "audit-reader", true
}

// VALIDATES: spec-fleet-9 AC-8, AC-26, WP8b, WP10: every operator surface and
// endpoint records one denied `command.relay` entry in the hub audit store for
// a refused relay command (run, operate, monitor fleet command) with device
// name, surface, and refusal-kind metadata and zero leakage of inner-line text,
// while misspelled actions, pre-read refusals, operator-declined prompts, and
// denied Tab completions emit zero entries.
func TestRelayRefusedLineAudit(t *testing.T) {
	const (
		deviceName    = "edge-01"
		labelValue    = "site=lon"
		innerSentinel = "show system status sentinel-never-in-audit-94827"
		runLine       = `request fleet command device edge-01 run "` + innerSentinel + `"`
		operateLine   = `request fleet command device edge-01 operate "` + innerSentinel + `"`
		helpLine      = `request fleet command device edge-01 help "` + innerSentinel + `"`
		labelLine     = `request fleet command label ` + labelValue + ` run "` + innerSentinel + `"`
		monitorLine   = `monitor fleet command device edge-01 run "` + innerSentinel + `"`
		allowUser     = "allow-audit-op"
		readOnlyUser  = "ro-audit-op"
	)

	// Managed hub server holding the audit store that ObserveRelayRefusal writes to.
	source, _ := suppliedBootCA(t, "Relay Audit CA")
	hubStore := newTestStore(t)
	root, err := localCAForEarlyPlugins(source, hubStore, nil)
	require.NoError(t, err)

	hubSrv, err := managedhub.NewManagedServer(managedhub.ManagedServerConfig{
		Authority: localCAAuthority(root),
		Store:     storage.CreateMemory(),
		Listeners: []managedhub.ManagedListener{{
			Addr:    "127.0.0.1:0",
			Clients: map[string]string{deviceName: "relay-audit-token-at-least-32-characters"},
		}},
		ReadConfig: func(string) ([]byte, error) { return []byte("/* cfg */"), nil },
	})
	require.NoError(t, err)
	require.NoError(t, hubSrv.Start(t.Context()))
	t.Cleanup(hubSrv.Stop)

	hubServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(hubServer.Stop)
	require.NoError(t, hubServer.StartWithContext(t.Context()))
	disp := hubServer.Dispatcher()

	authStore := authz.NewStore()
	authStore.InstallBuiltinProfiles()
	authStore.AddProfile(authz.Profile{
		Name: "relay-audit-allow",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Allow},
	})
	authStore.AddProfile(authz.Profile{
		Name: "relay-audit-deny",
		Run:  authz.Section{Default: authz.Deny},
		Edit: authz.Section{Default: authz.Deny},
	})
	authStore.AssignProfiles(allowUser, []string{"relay-audit-allow"})
	authStore.AssignProfiles(readOnlyUser, []string{authz.ReadOnlyProfile})
	hubAuth := authz.StoreAuthorizer{Store: authStore}
	disp.SetAuthorizer(hubAuth)

	allowPolicy := refusalTestPolicy{allow: true}
	denyPolicy := refusalTestPolicy{allow: false}
	readOnlyPolicy := hubAuth

	var seenCount int
	drainAudit := func(t *testing.T) []managedhub.FleetAuditEntry {
		t.Helper()
		require.NoError(t, disp.WaitRefusals(t.Context()))
		require.NoError(t, hubSrv.Audit().Flush(t.Context()))
		all := hubSrv.Audit().Query(managedhub.ResolveFleetDeviceScope(relayAuditAllowAllScope{}), managedhub.FleetAuditQuery{})
		if len(all) <= seenCount {
			return nil
		}
		newestCount := len(all) - seenCount
		fresh := make([]managedhub.FleetAuditEntry, newestCount)
		// Query returns newest-first; slice out all[0:newestCount] and reverse to chronological.
		for i := range newestCount {
			fresh[i] = all[newestCount-1-i]
		}
		seenCount = len(all)
		return fresh
	}

	assertDeniedRelayEntry := func(t *testing.T, entries []managedhub.FleetAuditEntry, wantDevice, wantKind, wantPathPrefix string) {
		t.Helper()
		require.Len(t, entries, 1)
		entry := entries[0]
		assert.Equal(t, managedhub.FleetAuditCommandRelay, entry.Type)
		assert.Equal(t, managedhub.FleetAuditOutcomeDenied, entry.Outcome)
		if wantDevice != "" {
			assert.Equal(t, wantDevice, entry.Device)
		}
		if wantKind != "" {
			assert.Equal(t, wantKind, entry.Metadata["refusal-kind"])
		}
		if wantPathPrefix != "" {
			assert.Contains(t, entry.Metadata["command"], wantPathPrefix)
		}
		assert.NotContains(t, entry.Summary, innerSentinel)
		assert.NotContains(t, entry.Device, innerSentinel)
		assert.NotContains(t, entry.Actor, innerSentinel)
		for _, v := range entry.Metadata {
			assert.NotContains(t, v, innerSentinel)
		}
	}
	assertDeniedLabelEntry := func(t *testing.T, entries []managedhub.FleetAuditEntry, wantKind, wantPathPrefix string) {
		t.Helper()
		assertDeniedRelayEntry(t, entries, "", wantKind, wantPathPrefix)
		assert.Empty(t, entries[0].Device)
		assert.Equal(t, labelValue, entries[0].Metadata["label"])
	}

	// Build shared SSH server (reused across SSH exec and ze cli -c).
	sshAuth := relayAuditUserAuth{
		allowUser:    allowUser,
		allowAuth:    allowPolicy,
		denyAuth:     denyPolicy,
		readOnlyUser: readOnlyUser,
		readOnlyAuth: readOnlyPolicy,
	}
	hostKeyFile := filepath.Join(t.TempDir(), "host_key")
	sshSrv, sshErr := zessh.NewServer(zessh.Config{
		Listen:        "127.0.0.1:0",
		HostKeyPath:   hostKeyFile,
		Authenticator: sshAuth,
		Authorizer:    denyPolicy,
		IdleTimeout:   30,
	})
	require.NoError(t, sshErr)
	sshDispatch := serverDispatcher(hubServer, audit.SSH)
	sshSrv.SetExecutorFactory(func(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer) zessh.CommandExecutor {
		return func(input string) (*plugin.RenderedResponse, error) {
			return sshDispatch.Answer(sessionCtx, plugin.CallerIdentity{
				Username:             username,
				RemoteAddr:           remoteAddr,
				Authorizer:           authorizer,
				RendersResidualChain: true,
			}, input)
		}
	})
	sshSrv.SetStreamingExecutorFactory(sshStreamingExecutorFactory(hubServer, disp))
	sshSrv.SetLineResolver(disp.LineResolver())
	sshSrv.SetRefusalReporter(serverRefusalReporter(hubServer, audit.SSH))
	require.NoError(t, sshSrv.Start(t.Context(), nil, nil))
	t.Cleanup(func() { _ = sshSrv.Stop(t.Context()) })

	dialSSHExec := func(user, line string) {
		clientCfg := &gossh.ClientConfig{
			User:            user,
			Auth:            []gossh.AuthMethod{gossh.Password("synthetic")},
			HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // loopback test
		}
		conn, dialErr := gossh.Dial("tcp", sshSrv.Address(), clientCfg)
		require.NoError(t, dialErr)
		defer conn.Close() //nolint:errcheck // test cleanup
		sess, sessErr := conn.NewSession()
		require.NoError(t, sessErr)
		defer sess.Close() //nolint:errcheck // test cleanup
		_, _ = sess.CombinedOutput(line)
	}

	// 1 & 2. SSH exec and `ze cli -c` (SSH exec channel, distinct per-cell usernames).
	for _, surfaceRow := range []struct {
		name string
		user string
	}{
		{name: "ssh exec", user: "deny-ssh-exec"},
		{name: "ze cli -c", user: "deny-ze-cli-c"},
	} {
		t.Run(surfaceRow.name, func(t *testing.T) {
			for _, tc := range []struct {
				col  string
				line string
				cmd  string
			}{
				{col: "run", line: runLine, cmd: "request fleet command device run"},
				{col: "operate", line: operateLine, cmd: "request fleet command device operate"},
				{col: "help", line: helpLine, cmd: "request fleet command device help"},
				{col: "label", line: labelLine, cmd: "request fleet command label run"},
				{col: "monitor", line: monitorLine, cmd: "monitor fleet command device run"},
			} {
				dialSSHExec(surfaceRow.user+"-"+tc.col, tc.line)
				if tc.col == "label" {
					assertDeniedLabelEntry(t, drainAudit(t), "authorization", tc.cmd)
					continue
				}
				assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", tc.cmd)
			}
		})
	}

	// 3. Interactive SSH session (cli.Model + sshMonitorSessionFactory).
	t.Run("interactive ssh session", func(t *testing.T) {
		monFactory := sshMonitorSessionFactory(hubServer, disp)
		sshTUIDispatch := serverDispatcher(hubServer, audit.SSH)
		runInteractive := func(user, line string) {
			if strings.HasPrefix(line, "monitor ") {
				_, _ = monFactory(user, "192.0.2.50:22", denyPolicy)(t.Context(), line)
				return
			}
			m := cli.NewCommandModel(cli.FilesystemAuthorityDaemon)
			m.SetAuditRecorder(nil, audit.SSH, user, "192.0.2.50:22")
			m.SetLineResolver(disp.LineResolver())
			m.SetRefusalReporter(serverRefusalReporter(hubServer, audit.SSH))
			m.SetCommandExecutor(func(input string) (cli.CommandOutput, error) {
				rendered, dErr := sshTUIDispatch.Answer(t.Context(), plugin.CallerIdentity{
					Username: user, RemoteAddr: "192.0.2.50:22",
					Authorizer: denyPolicy, RendersResidualChain: true,
				}, input)
				if rendered == nil {
					return cli.CommandOutput{}, dErr
				}
				return cli.CommandOutput{Text: rendered.Output, TransportComplete: rendered.TransportComplete}, dErr
			})
			m.SetInput(line)
			_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
			if cmd != nil {
				_ = cmd()
			}
		}

		for _, tc := range []struct {
			col  string
			line string
		}{
			{col: "run", line: runLine},
			{col: "operate", line: operateLine},
			{col: "help", line: helpLine},
			{col: "label", line: labelLine},
			{col: "monitor", line: monitorLine},
		} {
			runInteractive("deny-ssh-tui-"+tc.col, tc.line)
			if tc.col == "label" {
				assertDeniedLabelEntry(t, drainAudit(t), "authorization", "request fleet command label run")
				continue
			}
			assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "")
		}
	})

	// 4. AI assistant in interactive SSH session.
	t.Run("ai assistant", func(t *testing.T) {
		execAI := func(user string, auth plugin.Authorizer, approve bool, line string) {
			bridge := &hubAIToolBridge{
				executor: func(l string) (*plugin.RenderedResponse, error) {
					resp, dErr := disp.Dispatch(&plugindispatch.CommandContext{
						Server:               hubServer,
						Username:             user,
						RemoteAddr:           "192.0.2.51:22",
						Surface:              audit.SSH,
						Authorizer:           auth,
						RendersResidualChain: true,
					}, l)
					return &plugin.RenderedResponse{Response: resp}, dErr
				},
				candidate: cli.AICandidateOps{
					ConfirmAction: func(context.Context, string) (bool, error) { return approve, nil },
				},
				aiSess: &aiSessionContext{
					Username:        user,
					RemoteAddr:      "192.0.2.51:22",
					Authorizer:      auth,
					RefusalReporter: serverRefusalReporter(hubServer, audit.SSH),
				},
			}
			_, _ = bridge.Execute(t.Context(), line)
		}

		execAI("deny-ai-run", denyPolicy, true, runLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")

		execAI("deny-ai-op", denyPolicy, true, operateLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device operate")

		execAI("deny-ai-help", denyPolicy, true, helpLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device help")

		execAI("deny-ai-label", denyPolicy, true, labelLine)
		assertDeniedLabelEntry(t, drainAudit(t), "authorization", "request fleet command label run")

		execAI("deny-ai-declined", denyPolicy, false, runLine)
		assert.Empty(t, drainAudit(t))

		execAI("allow-ai-save", allowPolicy, true, runLine+" | save /tmp/nope")
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "line", "request fleet command device run")

		execAI("allow-ai-mon", allowPolicy, true, monitorLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "monitor fleet command device run")
	})

	// 5. Attached console (`ze start --cli`).
	t.Run("attached console", func(t *testing.T) {
		cliAttachedDispatch := serverDispatcher(hubServer, audit.CLI)
		runAttached := func(user, line string) {
			dispatchAttached := func(l string) (cli.CommandOutput, error) {
				rendered, dErr := cliAttachedDispatch.Answer(t.Context(), plugin.CallerIdentity{
					Username: user, RemoteAddr: "local",
					Authorizer: denyPolicy, RendersResidualChain: true,
				}, l)
				if rendered == nil {
					return cli.CommandOutput{}, dErr
				}
				return cli.CommandOutput{Text: rendered.Output, TransportComplete: rendered.TransportComplete}, dErr
			}
			m, mErr := zecli.NewAttachedModel(
				dispatchAttached,
				dispatchAttached,
				nil,
				serverOperationalCommand(hubServer),
				serverRefusalReporter(hubServer, audit.CLI),
			)
			require.NoError(t, mErr)
			defer func() { _ = m.Close() }()
			m.SetLineResolver(disp.LineResolver())
			m.SetInput(line)
			_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
			if cmd != nil {
				_ = cmd()
			}
		}

		runAttached("deny-console-run", runLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")

		runAttached("deny-console-op", operateLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device operate")

		runAttached("deny-console-help", helpLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device help")

		runAttached("deny-console-label", labelLine)
		assertDeniedLabelEntry(t, drainAudit(t), "authorization", "request fleet command label run")

		runAttached("allow-console-mon", monitorLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "monitor fleet command device run")
	})

	// 6 & 7. Web terminal (/cli/terminal) and /cli/stream.
	t.Run("web terminal and stream", func(t *testing.T) {
		reporter := serverRefusalReporter(hubServer, audit.Web)
		dispatchWeb := serverDispatcher(hubServer, audit.Web)
		schema, sErr := zeconfig.YANGSchema()
		require.NoError(t, sErr)
		store, stErr := storage.Create(t.TempDir())
		require.NoError(t, stErr)
		t.Cleanup(func() { _ = store.Close() })
		require.NoError(t, store.WriteFile("ze.conf", []byte("system { host audit-web; }\n"), 0o600))
		mgr := zeweb.NewEditorManager(store, "ze.conf", schema, newEditorFactory(zeconfigcmd.ValidateContent), newEditSessionFactory())
		t.Cleanup(func() { _ = mgr.Close() })
		mgr.SetLineResolver(disp.LineResolver())
		mgr.SetRefusalReporter(reporter)

		views := zeweb.NewCLIViewTransport(serverStreamAdmission(hubServer), nil)
		finiteHandler := zeweb.HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, nil, dispatchWeb, denyPolicy, nil)
		streamHandler := zeweb.HandleCLITerminalStream(mgr, finiteHandler, serverStreamDispatcher(hubServer))
		webSessions := zeweb.NewSessionStore(func() ([]authz.UserConfig, error) { return nil, nil })
		mux := http.NewServeMux()
		mux.Handle("POST /cli/terminal", streamHandler)
		mux.Handle("POST /cli/stream", views.Handler(nil, finiteHandler, serverStreamDispatcher(hubServer)))
		srv := httptest.NewServer(zeweb.AuthMiddlewareWithAudit(webSessions, sshAuth, zeweb.RequireSameOrigin(mux), nil))
		t.Cleanup(srv.Close)

		postWeb := func(path, user, line string) {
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

		postWeb("/cli/terminal", "deny-web-run", runLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")

		postWeb("/cli/terminal", "deny-web-op", operateLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device operate")

		postWeb("/cli/terminal", "deny-web-help", helpLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device help")

		postWeb("/cli/terminal", "deny-web-label", labelLine)
		assertDeniedLabelEntry(t, drainAudit(t), "authorization", "request fleet command label run")

		postWeb("/cli/stream", "deny-webstream-run", runLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")

		postWeb("/cli/stream", "deny-webstream-mon", monitorLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "monitor fleet command device run")
	})

	// 8, 9, 10, 11, 12. REST + gRPC (one answer, stream, Session).
	t.Run("rest and grpc", func(t *testing.T) {
		engine := buildAPIEngine(hubServer)
		apiAuth := func() api.Authentication {
			return api.Authentication{
				Authenticate: func(header, _ string) (api.CallerIdentity, bool) {
					raw, ok := strings.CutPrefix(header, "Bearer ")
					if !ok {
						return api.CallerIdentity{}, false
					}
					user, secret, ok := strings.Cut(raw, ":")
					if !ok || secret != "secret" || user == "" {
						return api.CallerIdentity{}, false
					}
					if user == allowUser {
						return api.CallerIdentity{Username: user, Authorizer: allowPolicy}, true
					}
					return api.CallerIdentity{Username: user, Authorizer: denyPolicy}, true
				},
			}
		}

		restSrv, rErr := rest.NewRESTServer(rest.RESTConfig{
			ListenAddrs:    []string{"127.0.0.1:0"},
			Authentication: apiAuth,
		}, engine, nil, nil)
		require.NoError(t, rErr)
		serveCtx, serveCancel := context.WithCancel(t.Context())
		restErrCh, sErr := restSrv.Start(serveCtx)
		require.NoError(t, sErr)
		t.Cleanup(func() {
			serveCancel()
			stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			require.NoError(t, restSrv.Shutdown(stopCtx))
			for e := range restErrCh {
				require.NoError(t, e)
			}
		})

		grpcSrv, gErr := apigrpc.NewGRPCServer(apigrpc.GRPCConfig{
			ListenAddrs:    []string{"127.0.0.1:0"},
			Authentication: apiAuth,
		}, engine, nil)
		require.NoError(t, gErr)
		grpcErrCh, gsErr := grpcSrv.Start(t.Context())
		require.NoError(t, gsErr)
		t.Cleanup(func() {
			grpcSrv.Stop()
			for e := range grpcErrCh {
				require.NoError(t, e)
			}
		})

		conn, dialErr := grpc.NewClient(grpcSrv.Address(), grpc.WithTransportCredentials(insecure.NewCredentials()))
		require.NoError(t, dialErr)
		t.Cleanup(func() { _ = conn.Close() })
		grpcClient := zepb.NewZeServiceClient(conn)

		restBase := "http://" + restSrv.Address()
		restClient := &http.Client{Timeout: 5 * time.Second}
		callRESTExec := func(user, line string) {
			payload, _ := json.Marshal(map[string]any{"command": line})
			req, rErr := http.NewRequestWithContext(t.Context(), http.MethodPost, restBase+"/api/v1/execute", bytes.NewReader(payload))
			require.NoError(t, rErr)
			req.Header.Set("Authorization", "Bearer "+user+":secret")
			req.Header.Set("Content-Type", "application/json")
			resp, doErr := restClient.Do(req)
			require.NoError(t, doErr)
			_ = resp.Body.Close()
		}
		callRESTStream := func(user, line string) {
			u := fmt.Sprintf("%s/api/v1/execute/stream?command=%s", restBase, url.QueryEscape(line))
			req, rErr := http.NewRequestWithContext(t.Context(), http.MethodGet, u, http.NoBody)
			require.NoError(t, rErr)
			req.Header.Set("Authorization", "Bearer "+user+":secret")
			resp, doErr := restClient.Do(req)
			require.NoError(t, doErr)
			_ = resp.Body.Close()
		}
		grpcCtx := func(user string) context.Context {
			return metadata.NewOutgoingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+user+":secret"))
		}

		// REST one-shot.
		callRESTExec("deny-rest-run", runLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")
		callRESTExec("deny-rest-op", operateLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device operate")
		callRESTExec("deny-rest-help", helpLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device help")
		callRESTExec("deny-rest-label", labelLine)
		assertDeniedLabelEntry(t, drainAudit(t), "authorization", "request fleet command label run")
		callRESTExec(allowUser, monitorLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "monitor fleet command device run")

		// REST stream.
		callRESTStream("deny-reststream-mon", monitorLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "monitor fleet command device run")
		callRESTStream(allowUser, runLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "request fleet command device run")
		callRESTStream(allowUser, helpLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "request fleet command device help")
		callRESTStream(allowUser, labelLine)
		assertDeniedLabelEntry(t, drainAudit(t), "endpoint", "request fleet command label run")

		// gRPC one-shot.
		_, _ = grpcClient.Execute(grpcCtx("deny-grpc-run"), &zepb.CommandRequest{Command: runLine})
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")
		_, _ = grpcClient.Execute(grpcCtx("deny-grpc-op"), &zepb.CommandRequest{Command: operateLine})
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device operate")
		_, _ = grpcClient.Execute(grpcCtx("deny-grpc-help"), &zepb.CommandRequest{Command: helpLine})
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device help")
		_, _ = grpcClient.Execute(grpcCtx("deny-grpc-label"), &zepb.CommandRequest{Command: labelLine})
		assertDeniedLabelEntry(t, drainAudit(t), "authorization", "request fleet command label run")
		_, _ = grpcClient.Execute(grpcCtx(allowUser), &zepb.CommandRequest{Command: monitorLine})
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "monitor fleet command device run")

		// gRPC stream.
		monStream, stErr := grpcClient.Stream(grpcCtx("deny-grpcstream-mon"), &zepb.CommandRequest{Command: monitorLine})
		if stErr == nil {
			_, _ = monStream.Recv()
		}
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "monitor fleet command device run")
		finStream, fErr := grpcClient.Stream(grpcCtx(allowUser), &zepb.CommandRequest{Command: runLine})
		if fErr == nil {
			_, _ = finStream.Recv()
		}
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "request fleet command device run")

		// gRPC Session: openWithDispatcher (endpoint) + OpenSession pre-session refusals.
		for _, tc := range []struct {
			name string
			line string
		}{
			{name: "run", line: runLine},
			{name: "operate", line: operateLine},
			{name: "help", line: helpLine},
			{name: "label", line: labelLine},
			{name: "monitor", line: monitorLine},
		} {
			_, _ = engine.OpenSession(t.Context(), api.CallerIdentity{
				Username: allowUser, Surface: audit.GRPC, Authorizer: allowPolicy,
			}, api.SessionOpenRequest{Command: tc.line}, nil)
			if tc.name == "label" {
				assertDeniedLabelEntry(t, drainAudit(t), "endpoint", "request fleet command label run")
				continue
			}
			assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "")
		}

		// gRPC Session ReadOnly -> authorization.
		_, _ = engine.OpenSession(t.Context(), api.CallerIdentity{
			Username: "deny-session-ro", Surface: audit.GRPC, ReadOnly: true, Authorizer: allowPolicy,
		}, api.SessionOpenRequest{Command: runLine}, nil)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")

		// gRPC Session unreadable commands -> unavailable.
		brokenEngine := api.NewAPIEngine(serverDispatcher(hubServer, audit.GRPC), func() ([]api.CommandMeta, error) {
			return nil, errors.New("commands unreadable")
		}, nil, apiStreamSource(hubServer))
		brokenEngine.SetRefusalReporter(serverRefusalReporter(hubServer, audit.GRPC))
		brokenEngine.SetSessionOpener(apiSessionOpener(hubServer))
		_, _ = brokenEngine.OpenSession(t.Context(), api.CallerIdentity{
			Username: "deny-session-unavail", Surface: audit.GRPC, Authorizer: allowPolicy,
		}, api.SessionOpenRequest{Command: runLine}, nil)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "unavailable", "request fleet command device run")

		// gRPC Session parameter with open quote on `network instance` form -> line.
		niRunLine := "request network instance red fleet command device edge-01 run show"
		_, _ = engine.OpenSession(t.Context(), api.CallerIdentity{
			Username: "deny-session-badparam", Surface: audit.GRPC, Authorizer: allowPolicy,
		}, api.SessionOpenRequest{Command: niRunLine, Params: map[string]string{`bad"key`: "val"}}, nil)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "line", "request fleet command device run")
	})

	// 13. MCP (Streamable).
	t.Run("mcp", func(t *testing.T) {
		reporter := serverRefusalReporter(hubServer, audit.MCP)
		handler, mErr := zemcp.NewStreamable(zemcp.StreamableConfig{
			AuthMode:        zemcp.AuthSecretList,
			Dispatch:        serverDispatcher(hubServer, audit.MCP),
			Commands:        mcpCommandLister(commandMetaSource(hubServer)),
			RefusalReporter: reporter,
			SecretList: []zemcp.SecretListEntry{
				{Name: "deny-mcp-read", Secret: "read-secret", Scopes: []string{zemcp.ScopeRead}},
				{Name: allowUser, Secret: "admin-secret", Scopes: []string{zemcp.ScopeAdmin}},
			},
		})
		require.NoError(t, mErr)
		t.Cleanup(func() { handler.Close() })
		hs := httptest.NewServer(handler)
		t.Cleanup(hs.Close)

		callMCP := func(secret, line string) {
			argsBytes, _ := json.Marshal(map[string]string{"command": line})
			bodyBytes, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "tools/call",
				"params": map[string]any{
					"name":      "ze_execute",
					"arguments": json.RawMessage(argsBytes),
					"_meta": map[string]any{
						"io.modelcontextprotocol/protocolVersion":    zemcp.ProtocolVersion,
						"io.modelcontextprotocol/clientCapabilities": map[string]any{},
					},
				},
			})
			req, rErr := http.NewRequestWithContext(t.Context(), http.MethodPost, hs.URL+zemcp.Endpoint, bytes.NewReader(bodyBytes))
			require.NoError(t, rErr)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("MCP-Protocol-Version", zemcp.ProtocolVersion)
			req.Header.Set("Mcp-Method", "tools/call")
			req.Header.Set("Mcp-Name", "ze_execute")
			req.Header.Set("Authorization", "Bearer "+secret)
			resp, doErr := hs.Client().Do(req)
			require.NoError(t, doErr)
			_ = resp.Body.Close()
		}

		callMCP("read-secret", runLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")

		callMCP("read-secret", operateLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device operate")

		callMCP("read-secret", helpLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device help")

		callMCP("read-secret", labelLine)
		assertDeniedLabelEntry(t, drainAudit(t), "authorization", "request fleet command label run")

		callMCP("admin-secret", monitorLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "endpoint", "monitor fleet command device run")
	})

	// 14. Built-in read-only profile: dispatcher refuses run/operate; monitor
	// class check refuses monitor fleet command.
	t.Run("built-in read-only profile", func(t *testing.T) {
		dialSSHExec(readOnlyUser, runLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device run")

		dialSSHExec(readOnlyUser, operateLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device operate")

		dialSSHExec(readOnlyUser, helpLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "authorization", "request fleet command device help")

		dialSSHExec(readOnlyUser, labelLine)
		assertDeniedLabelEntry(t, drainAudit(t), "authorization", "request fleet command label run")

		dialSSHExec(readOnlyUser, monitorLine)
		assertDeniedRelayEntry(t, drainAudit(t), deviceName, "", "monitor fleet command device run")
	})

	// 15. Zero-entry controls: misspelled action word, AI control char, denied Tab.
	t.Run("zero-entry controls", func(t *testing.T) {
		dialSSHExec("zero-misspelled", `request fleet command device edge-01 rnu "`+innerSentinel+`"`)
		assert.Empty(t, drainAudit(t))

		bridge := &hubAIToolBridge{
			aiSess: &aiSessionContext{
				Username:        "zero-ai-ctrl",
				RemoteAddr:      "192.0.2.52:22",
				Authorizer:      allowPolicy,
				RefusalReporter: serverRefusalReporter(hubServer, audit.SSH),
			},
		}
		_, _ = bridge.Execute(t.Context(), "request fleet command\ndevice edge-01 run")
		assert.Empty(t, drainAudit(t))

		_, _ = disp.Dispatch(&plugindispatch.CommandContext{
			Server:     hubServer,
			Username:   "zero-tab",
			Surface:    audit.SSH,
			Authorizer: denyPolicy,
		}, `system command complete args command "request fleet command device run" partial ""`)
		assert.Empty(t, drainAudit(t))

		for _, tabLine := range []string{
			`system command complete args command "request fleet command device edge-01 run" partial "\"show "`,
			`system command complete args command "request fleet command device edge-01 operate" partial "\"set "`,
			`system command complete args command "request fleet command device edge-01 help" partial "\"show "`,
			`system command complete args command "request fleet command label site=lon run" partial "\"show "`,
		} {
			_, _ = disp.Dispatch(&plugindispatch.CommandContext{
				Server:     hubServer,
				Username:   "zero-tab-policy",
				Surface:    audit.SSH,
				Authorizer: denyPolicy,
			}, tabLine)
			assert.Empty(t, drainAudit(t), tabLine)
		}

		// Hub-refused unknown device on Tab also writes zero audit entries.
		_, _ = disp.Dispatch(&plugindispatch.CommandContext{
			Server:     hubServer,
			Username:   allowUser,
			Surface:    audit.SSH,
			Authorizer: allowPolicy,
		}, `system command complete args command "request fleet command device nosuch run" partial "\"show "`)
		assert.Empty(t, drainAudit(t))
	})
}
