// Tests for the wait of an instance drain for a drain caller that is not
// registered yet (drain.go awaitInstanceDrainCallers).

package server

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: an instance drain that begins while a running plugin's supervisor
// has not yet registered its drain caller waits for that caller, and the round
// then holds the plugin.
// PREVENTS: a reload right after a plugin start that removes a network instance
// and tears it down with no drain and no log line.
// Method: a real plugin is started, its caller is taken out of the set to give
// the state between the phase's success and the supervisor's first statement,
// and it is put back while BeginInstanceDrain runs.
func TestInstanceDrainWaitsForLateCaller(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "drain-late"
	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "late drain caller test plugin",
		CLIHandler:  func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
			p.OnDrain(func(context.Context, rpc.DrainInput) error { return nil })
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig: []string{"network/instance/*/ospf"},
				DrainBudget: 2,
			}); err != nil {
				return 1
			}
			return 0
		},
	}))

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	proc := s.procManager.Load().Get(name)
	require.NotNil(t, proc)
	require.Eventually(t, func() bool { return drainCallerOf(s, proc) != nil }, failureWait, 10*time.Millisecond,
		"a generation that declared a DrainBudget has no drain caller")
	caller := drainCallerOf(s, proc)
	s.removeDrainCaller(proc)

	rounds := make(chan *DrainRound, 1)
	go func() { rounds <- s.BeginInstanceDrain(t.Context(), []string{"blue"}) }()
	select {
	case round := <-rounds:
		t.Fatalf("the drain did not wait for the late caller: its round holds %d plugins", round.Plugins())
	case <-time.After(50 * time.Millisecond):
	}

	s.addDrainCaller(proc, caller)
	select {
	case round := <-rounds:
		assert.Equal(t, 1, round.Plugins(), "the round must hold the plugin whose caller came late")
	case <-time.After(failureWait):
		t.Fatal("the drain still waits after the caller was registered")
	}
}
