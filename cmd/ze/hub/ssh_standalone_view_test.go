//go:build ze_ssh && ze_web && ze_bgp

// Design: docs/architecture/api/commands.md -- standalone SSH live-view admission

package hub

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: AC-46, the standalone session admits a live view as its user.
// PREVENTS: a missing dispatcher refusing every user, a missing session
// policy granting a probe, or the fix enabling a generic monitor factory.
// METHOD: type one line through the standalone factory with both profiles
// and with no policy. Count probe starts and inspect the accounting identity.
func TestStandaloneSSHLiveViewAdmission(t *testing.T) {
	const line = "monitor ping 192.0.2.1 | log"
	const remote = "192.0.2.25:1234"
	installMonitorProfiles(t, "monitor ping")
	for _, tc := range []struct {
		name, user string
		policy     plugin.Authorizer
		allowed    bool
	}{
		{"profile denies", "alice", liveAAABundleAuthorizer{}, false},
		{"missing policy", "bob", nil, false},
		{"profile allows", "bob", liveAAABundleAuthorizer{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, accounting := startedMonitorServer(t)
			srv, err := zessh.NewServer(zessh.Config{HostKeyPath: filepath.Join(t.TempDir(), "host-key")})
			require.NoError(t, err)
			srv.SetLineResolver(server.Dispatcher().LineResolver())
			factory := buildSessionModelFactory(srv, infra.HookParams{
				APIServer: func() *pluginserver.Server { return server },
			}, nil, nil)
			_, generic := srv.MonitorFactoryForUser(tc.user, remote, tc.policy)
			require.False(t, generic)
			created, err := factory(t.Context(), tc.user, remote, tc.policy, zessh.SessionRequest{})
			require.NoError(t, err)
			model, ok := created.(cli.Model)
			require.True(t, ok)
			t.Cleanup(func() { assert.NoError(t, model.Close()) })
			probes := 0
			model.SetViewFactory(cli.ViewKeyPing, cli.PingFactory(func(context.Context, string, time.Duration, time.Duration, int, int) (<-chan map[string]any, context.CancelFunc, error) {
				probes++
				return make(chan map[string]any), func() {}, nil
			}))
			model = typeSessionLine(t, &model, line)
			require.Equal(t, []string{tc.user + "|" + remote + "|" + line}, accounting.starts)
			if tc.allowed {
				require.NoError(t, model.Error())
				assert.Equal(t, 1, probes)
				assert.Empty(t, accounting.stops)
				return
			}
			require.EqualError(t, model.Error(), plugin.UnauthorizedMessage)
			assert.Zero(t, probes)
			assert.Len(t, accounting.stops, 1)
		})
	}
}

type standaloneCompletionPolicy struct{}

func (standaloneCompletionPolicy) Authorize(username, _, _ string, _ bool) bool {
	return username == "operator"
}

// TestStandaloneSSHCompletesRuntimeArguments verifies that the standalone
// (no-bgp) SSH session factory wires APIServer into the session completer so
// Tab offers runtime argument candidates from the daemon's plugin server under
// the caller's authorization policy.
//
// VALIDATES: standalone SSH runtime argument completion parity with BGP-backed SSH.
// PREVENTS: no-bgp daemons omitting WithArgCompletion on interactive SSH sessions.
func TestStandaloneSSHCompletesRuntimeArguments(t *testing.T) {
	const cmdName = "show standalone completion"
	publishFixtureCommands(t, "standalone-completion", []rpc.CommandDecl{{Name: cmdName}}, nil)
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)

	engineEnd, pluginEnd := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	workerDone := make(chan error, 1)
	t.Cleanup(func() {
		_ = mux.Close()       //nolint:errcheck // test-owned mux teardown
		_ = pluginEnd.Close() //nolint:errcheck // test-owned peer teardown
		require.NoError(t, <-workerDone)
	})
	proc := process.NewProcess(plugin.PluginConfig{Name: "standalone-completion"})
	proc.SetConn(ipc.NewMuxPluginConn(mux))
	proc.SetRunning(true)
	go func() {
		conn := rpc.NewConn(pluginEnd, pluginEnd)
		req, readErr := conn.ReadRequest(t.Context())
		if readErr != nil {
			workerDone <- readErr
			return
		}
		workerDone <- rpc.WriteDocumentAnswer(conn.AnswerWriter(t.Context()), req.ID, rpc.AnswerTail{}, []byte(`{"completions":[{"value":"alpha","short-help":"Live standalone value"}]}`))
	}()
	registered := server.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdName, Completable: true}})
	require.True(t, registered[0].OK, registered[0].Error)

	srv, err := zessh.NewServer(zessh.Config{HostKeyPath: filepath.Join(t.TempDir(), "host-key")})
	require.NoError(t, err)
	wireSSHServer(srv, server, nil)
	factory := buildSessionModelFactory(srv, infra.HookParams{
		APIServer: func() *pluginserver.Server { return server },
	}, nil, nil)

	created, err := factory(t.Context(), "operator", "192.0.2.25:1234", standaloneCompletionPolicy{}, zessh.SessionRequest{})
	require.NoError(t, err)
	model, ok := created.(cli.Model)
	require.True(t, ok)
	t.Cleanup(func() { require.NoError(t, model.Close()) })

	model.SetInput(cmdName + " ")
	model.UpdateCompletions()
	assert.True(t, hasSSHCompletion(model.Completions()), "standalone SSH session must offer live runtime argument candidates (status=%q completions=%+v)", model.StatusMessage(), model.Completions())

	deniedCreated, err := factory(t.Context(), "reader", "192.0.2.25:1234", standaloneCompletionPolicy{}, zessh.SessionRequest{})
	require.NoError(t, err)
	deniedModel, ok := deniedCreated.(cli.Model)
	require.True(t, ok)
	t.Cleanup(func() { require.NoError(t, deniedModel.Close()) })

	deniedModel.SetInput(cmdName + " ")
	deniedModel.UpdateCompletions()
	assert.False(t, hasSSHCompletion(deniedModel.Completions()))
	assert.Contains(t, deniedModel.StatusMessage(), plugin.UnauthorizedMessage)
}
