// Design: docs/architecture/plugin-manager-wiring.md -- a refused subsystem start stops the plugins through the server
// Overview: plugin_stop_order.go -- serverStopsPlugins, the code under test
package hub

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/engine"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// refusingSubsystem is a subsystem that does not start.
type refusingSubsystem struct{ cause error }

func (*refusingSubsystem) Name() string { return "refusing-subsystem" }
func (s *refusingSubsystem) Start(context.Context, ze.EventBus, ze.ConfigProvider) error {
	return s.cause
}
func (*refusingSubsystem) Stop(context.Context) error                      { return nil }
func (*refusingSubsystem) Reload(context.Context, ze.ConfigProvider) error { return nil }

// TestRefusedSubsystemStartIsADaemonStopToThePlugins boots the hub with one
// running plugin and a subsystem that refuses to start. The plugin asks, as its
// engine ends, whether the daemon stops.
//
// VALIDATES: a plugin that ends because the start of the daemon failed reads
// registry.DaemonStopping as true.
// PREVENTS: the engine stopping the plugins behind a server that still answers
// that it runs, so BGP withdraws the GTSM routes and rules that a stop of the
// daemon leaves to the next start.
func TestRefusedSubsystemStartIsADaemonStopToThePlugins(t *testing.T) {
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)
	clearAPIEnv(t)
	withCleanRegistry(t)
	oldDir := env.Get("ze.config.dir")
	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	t.Cleanup(func() { require.NoError(t, env.Set("ze.config.dir", oldDir)) })
	previousServer := registry.GetPluginServer()
	t.Cleanup(func() { registry.SetPluginServer(previousServer) })
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	const name = "hub-stop-order-probe"
	var mu sync.Mutex
	var stoppingAtEnd []bool
	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "records what a plugin reads when its engine ends",
		CLIHandler:  func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			defer func() { _ = p.Close() }()
			// The connection closing is what ends an internal plugin, so the
			// error it leaves is not what this test asks about.
			_ = p.Run(context.Background(), &sdk.Registration{})
			mu.Lock()
			defer mu.Unlock()
			stoppingAtEnd = append(stoppingAtEnd, registry.DaemonStopping())
			return 0
		},
	}))

	oldBNG := bngRegister
	t.Cleanup(func() { bngRegister = oldBNG })
	registered := false
	bngRegister = func(_ *zeconfig.Tree, _ map[string]any, _ string, e *engine.Engine) ([]webPortalService, []serviceNotStarted) {
		require.NoError(t, e.RegisterSubsystem(&refusingSubsystem{cause: errors.New("subsystem start sentinel")}))
		registered = true
		return nil, nil
	}

	config := []byte("bus { endpoint probe { internal " + name + "; } }\n")
	exit := runYANGConfig(newTestStore(t), "-", config, nil, 0, -1,
		false, false, "", false, "", "", false, nil)

	require.True(t, registered, "the start must reach the subsystem that refuses")
	require.Equal(t, 1, exit)
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []bool{true}, stoppingAtEnd, "one run of the plugin, ended by a daemon stop")
}
