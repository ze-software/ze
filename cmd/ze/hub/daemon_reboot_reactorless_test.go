// Design: docs/architecture/hub-architecture.md -- hub stop orchestration.
// Related: daemon_restart_exit_test.go -- the same reactorless boot for restart and shutdown.
package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestReactorlessDaemonRebootReachesHostReboot runs the actual boot and
// teardown of a daemon whose config holds no `bgp` block, dispatches
// `request reboot` through the gRPC construction seam, and replaces only the
// host reboot call.
//
// VALIDATES: on a daemon without BGP, `request reboot` is accepted, the daemon
// stops gracefully (the plugin server has entered its stop when the host
// reboot is called, and the drain carried kind restart with cause reboot),
// the host reboot is called exactly once, and the exit status is 0, not the
// in-place restart status 75.
// PREVENTS: a reactorless daemon answering "reboot not available" because only
// the BGP post-start hook (infraSetup) installed the reboot action.
// MUTATION: remove the SetRebootFunc call from runYANGConfig's no-`bgp` branch
// and the dispatch answers "reboot not available".
func TestReactorlessDaemonRebootReachesHostReboot(t *testing.T) {
	resetAAABundleForTest(t)
	clearAPIEnv(t)
	stopRestartCause.Store(nil)
	rebootRequested.Store(false)
	originalRebootHost := rebootHost
	originalREST, originalGRPC := restBuild, grpcBuild
	t.Cleanup(func() {
		rebootHost = originalRebootHost
		restBuild, grpcBuild = originalREST, originalGRPC
		stopRestartCause.Store(nil)
		rebootRequested.Store(false)
	})
	originalDir := env.Get("ze.config.dir")
	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	t.Cleanup(func() { require.NoError(t, env.Set("ze.config.dir", originalDir)) })

	var server *pluginserver.Server
	rebootCalls := 0
	var drainAtReboot rpc.DrainInput
	var admissionAtReboot error
	// The real reboot(2) would reboot a test host running as root.
	rebootHost = func() error {
		rebootCalls++
		drainAtReboot = stopDrainInput()
		admissionAtReboot = server.CheckAdmission()
		return nil
	}

	restBuild = nil
	dispatched := false
	grpcBuild = func(in *apiBuildInputs, _ *apiShared) (apiServerHandle, error) {
		server = in.Server
		response, err := serverDispatcher(in.Server, audit.GRPC)(t.Context(),
			plugin.CallerIdentity{Username: "admin", Authorizer: authz.StoreAuthorizer{
				Store: daemonRebootPolicy(),
			}}, "request reboot")
		require.NoError(t, err, "request reboot on a daemon without bgp")
		require.NotNil(t, response)
		require.Equal(t, plugin.StatusDone, response.Status,
			"request reboot on a daemon without bgp answered %q", response.Error)
		dispatched = true
		response.TransportComplete()
		return apiServerHandle{}, nil
	}
	// Enable the always-on gRPC seam via env vars rather than a ze_grpc-gated
	// YANG block so this test runs identically under -tags ze_core.
	require.NoError(t, env.Set("ze.api-server.grpc.enabled", "1"))
	require.NoError(t, env.Set("ze.api-server.grpc.listen", "127.0.0.1:0"))
	// The boot guard starts no API listener without a credential.
	require.NoError(t, env.Set("ze.api-server.token", "shared-token"))

	exit := runYANGConfig(newTestStore(t), "-", []byte("environment {}\n"), nil, 0, -1,
		false, false, "", false, "", "", false, nil)

	require.True(t, dispatched, "boot must reach the lifecycle command before judging its exit")
	assert.Equal(t, 0, exit, "a reboot is not an in-place restart")
	assert.True(t, rebootRequested.Load(), "request reboot must ask for the host reboot")
	require.Equal(t, 1, rebootCalls, "the host reboot after teardown")
	assert.Equal(t, rpc.DrainInput{Kind: rpc.DrainKindRestart, RestartCause: rpc.DrainRestartReboot},
		drainAtReboot, "the drain kind and cause of the stop before the host reboot")
	assert.Error(t, admissionAtReboot, "the plugin server must have stopped before the host reboot")
}

// daemonRebootPolicy allows the administrator `request reboot` and nothing
// else that changes state.
func daemonRebootPolicy() *authz.Store {
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "admin", Run: authz.Section{Default: authz.Allow},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{{Number: 10, Action: authz.Allow, Match: "request reboot"}},
		},
	})
	store.AssignProfiles("admin", []string{"admin"})
	return store
}
