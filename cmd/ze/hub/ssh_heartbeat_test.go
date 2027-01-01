// Design: docs/architecture/ssh/README.md -- where the router's heartbeat values come from

//go:build ze_ssh

package hub

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: AC-8: the heartbeat values are those of the configuration that the
// daemon runs now. A reload changes them with no restart, the variable of the path
// overrides them, and a value that no configuration sets is the default.
// PREVENTS: values that stay those of the start of the SSH server.
//
// MUTATION: read owner.runningConfig() once, outside the function that
// routerHeartbeat answers, and every case after the first fails.
func TestRouterHeartbeatFollowsReload(t *testing.T) {
	// Registered before t.Setenv, so it runs after the variable is restored.
	t.Cleanup(env.ResetCache)
	const key = "ze.system.ssh.heartbeat.loss-limit"
	load := func(t *testing.T, text string) map[string]any {
		t.Helper()
		env.ResetCache()
		result, err := zeconfig.LoadReloadConfig(text, "test.conf", nil, nil)
		require.NoError(t, err)
		return result.Tree.ToMap()
	}
	coordinator := zePlugin.NewCoordinator(load(t, ""))
	timing := routerHeartbeat(&configMutationOwner{runningConfig: coordinator.GetConfigTree})
	requireTiming := func(t *testing.T, interval time.Duration, lossLimit uint8) {
		t.Helper()
		got, err := timing()
		require.NoError(t, err)
		assert.Equal(t, interval, got.Interval())
		assert.Equal(t, lossLimit, got.LossLimit())
	}
	requireTiming(t, time.Second, 3)

	const both = "system { ssh { heartbeat { interval 2; loss-limit 10; } } }"
	coordinator.SetConfigTree(load(t, both))
	requireTiming(t, 2*time.Second, 10)

	coordinator.SetConfigTree(load(t, "system { ssh { heartbeat { interval 4; } } }"))
	requireTiming(t, 4*time.Second, 3)

	t.Setenv(key, "20")
	coordinator.SetConfigTree(load(t, both))
	requireTiming(t, 2*time.Second, 20)
}

// VALIDATES: a router that holds no running configuration, or a value that no load
// accepts, answers an error.
// PREVENTS: a monitored commit that is judged by made-up values.
func TestRouterHeartbeatSaysWhenItCannotTell(t *testing.T) {
	_, err := routerHeartbeat(nil)()
	require.Error(t, err)
	_, err = routerHeartbeat(&configMutationOwner{})()
	require.Error(t, err)
	for _, value := range []any{"0", "61", "soon", 3} {
		running := map[string]any{"system": map[string]any{"ssh": map[string]any{"heartbeat": map[string]any{"interval": value}}}}
		_, err = routerHeartbeat(&configMutationOwner{runningConfig: func() map[string]any { return running }})()
		assert.Error(t, err, "%v", value)
	}
}

// VALIDATES: AC-6, and the wiring: `commit monitored` typed in a `ze cli` session
// reaches the monitored session of its own SSH connection, which refuses a client
// on the router itself. Nothing is committed.
// PREVENTS: an editor that gets no monitored session, which refuses every client
// with "this session has no heartbeat".
func TestMonitoredCommitReachesTheSSHSession(t *testing.T) {
	f := newCLISubsystemTestFixture(t)
	session := f.openSession(t, "admin")
	_, err := session.Hello(t.Context(), protocol.HelloRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		Mode:            sshclient.CLIModeEdit,
	})
	require.NoError(t, err)
	entered, err := session.ConfigEnter(t.Context(), protocol.ConfigEnterRequest{})
	require.NoError(t, err)
	edited, err := session.ConfigExec(t.Context(), protocol.ConfigExecRequest{
		Line:       "set system host monitored-host",
		Generation: entered.Generation,
	})
	require.NoError(t, err)
	require.Nil(t, edited.Error)

	refused, err := session.ConfigExec(t.Context(), protocol.ConfigExecRequest{
		Line:       "commit monitored 60",
		Generation: edited.Generation,
	})
	require.NoError(t, err)
	require.NotNil(t, refused.Error)
	assert.Contains(t, refused.Error.Problem, "comes from the router itself")
	assert.Equal(t, "commit confirmed <seconds>", refused.Error.Fix)

	stored, err := f.store.ReadFile(f.configPath)
	require.NoError(t, err)
	assert.NotContains(t, string(stored), "monitored-host")
	assert.Empty(t, f.commitOrigins())
}
