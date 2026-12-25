package server

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// startReadyCountingPlugin registers one internal plugin whose
// OnAllPluginsReady handler counts its calls, runs it through its startup
// phase on a fresh server, and returns the server and the counter. The
// registry is restored when the test ends.
func startReadyCountingPlugin(t *testing.T, name string) (*Server, *atomic.Int64) {
	t.Helper()
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	ready := &atomic.Int64{}
	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "post-startup hold test plugin",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnAllPluginsReady(func() error {
				ready.Add(1)
				return nil
			})
			if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	return s, ready
}

// TestHeldPostStartupWaitsForItsRelease verifies that a held server completes
// its startup without telling any plugin that all plugins are ready, and tells
// them when the hold is released.
//
// VALIDATES: the post-startup fan-out waits for the owner that starts after
// the plugins. Method: hold, complete startup, read that startup is published
// and the fan-out has not begun, release, and wait for the plugin's handler.
// PREVENTS: a plugin dispatching, from OnAllPluginsReady, the command of an
// engine subsystem that has not started yet and being answered that the
// subsystem is not running (test/l2tp/lns-mru-auth-allow-config.ci).
// MUTATION: removing the owePostStartup guard of signalStartupComplete turns
// the "has not begun" assertion red.
func TestHeldPostStartupWaitsForItsRelease(t *testing.T) {
	s, ready := startReadyCountingPlugin(t, "poststartup-held")

	release, err := s.HoldPostStartup()
	require.NoError(t, err)

	s.signalStartupComplete()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, s.WaitForStartupComplete(ctx),
		"startup must be published without waiting for the release: the engine joins it before it starts its subsystems")
	require.False(t, s.postStartupStarted.Load(), "the fan-out must not begin while it is held")
	require.Equal(t, int64(0), ready.Load(), "no plugin may be told it is ready while the fan-out is held")

	release()

	require.True(t, s.postStartupStarted.Load(), "the release must make the fan-out startup left owed")
	assert.Eventually(t, func() bool { return ready.Load() == 1 }, 5*time.Second, 10*time.Millisecond,
		"the plugin's OnAllPluginsReady must run once the hold is released")
}

// TestHeldPostStartupMakesNoSingleDelivery verifies that the deliveries made to
// one plugin (a restarted plugin, one a reload started) also wait for the
// release.
//
// VALIDATES: sendPostStartupTo makes no delivery while the fan-out is held.
// Method: hold, complete startup, ask for the delivery a reload makes, and
// read that the plugin's one delivery is still unreserved.
// PREVENTS: a plugin restarted or auto-loaded while the subsystems start being
// told it is ready ahead of them, through the side door the fan-out no longer
// uses.
// MUTATION: removing the postStartupHeld check of sendPostStartupTo turns this
// red: the delivery is reserved, so the reservation below is refused.
func TestHeldPostStartupMakesNoSingleDelivery(t *testing.T) {
	const name = "poststartup-held-single"
	s, _ := startReadyCountingPlugin(t, name)

	_, err := s.HoldPostStartup()
	require.NoError(t, err)
	s.signalStartupComplete()

	s.sendPostStartupToNames([]string{name})

	proc := s.procManager.Load().Get(keytest.Default(name))
	require.NotNil(t, proc)
	require.True(t, proc.BeginPostStartupForTest(),
		"the plugin's delivery must still be unreserved: the release makes it, not a single delivery")
}

// TestReleasedPostStartupIsNotMadeOnceStopEntered verifies that a release
// which arrives after Stop entered starts no delivery.
//
// VALIDATES: the release is admitted against Stop. Method: hold, complete
// startup, mark Stop entered, release, and read that the fan-out never began.
// PREVENTS: a delivery goroutine started on the server's WaitGroup after Stop
// began draining it.
// MUTATION: removing the stopEntered guard of postStartupAdmittedLocked turns
// this red.
func TestReleasedPostStartupIsNotMadeOnceStopEntered(t *testing.T) {
	s, err := NewServer(&ServerConfig{}, &mockReactor{})
	require.NoError(t, err)

	release, err := s.HoldPostStartup()
	require.NoError(t, err)
	s.signalStartupComplete()
	s.stopEntered.Store(true)

	release()

	require.False(t, s.postStartupStarted.Load(), "a release after Stop entered must start no delivery")
}

// TestHoldPostStartupRefusesWhatItCannotHonor verifies the two holds the
// server refuses.
//
// VALIDATES: a hold armed while another is armed, and a hold armed after the
// fan-out began, are refused.
// PREVENTS: a second owner believing it holds a fan-out that the first owner's
// release makes, and a hold that arrives too late to hold anything.
func TestHoldPostStartupRefusesWhatItCannotHonor(t *testing.T) {
	t.Run("second hold", func(t *testing.T) {
		s, err := NewServer(&ServerConfig{}, &mockReactor{})
		require.NoError(t, err)
		_, err = s.HoldPostStartup()
		require.NoError(t, err)
		_, err = s.HoldPostStartup()
		require.Error(t, err)
	})

	t.Run("after the fan-out began", func(t *testing.T) {
		s, err := NewServer(&ServerConfig{}, &mockReactor{})
		require.NoError(t, err)
		s.signalStartupComplete()
		require.True(t, s.postStartupStarted.Load(), "an unheld server fans out when startup completes")
		_, err = s.HoldPostStartup()
		require.Error(t, err)
	})
}
