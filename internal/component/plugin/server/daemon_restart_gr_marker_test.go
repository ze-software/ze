// Design: docs/architecture/api/commands.md -- durable BGP restart admission.
package server

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func TestRestartGRMarkerAdmission(t *testing.T) {
	for _, command := range []string{"request restart", "request reboot"} {
		t.Run(command, func(t *testing.T) {
			server, err := NewServer(&ServerConfig{}, &mockReactor{})
			require.NoError(t, err)
			t.Cleanup(server.Stop)
			stops := 0
			server.SetRestartFunc(func() { stops++ })
			server.SetRebootFunc(func() { stops++ })
			install, ok := any(server).(interface {
				SetRestartPreparation(func(context.Context, string) error)
			})
			require.True(t, ok, "the daemon must install the marker writer before admitting a lifecycle command")
			preparations := 0
			fail := true
			install.SetRestartPreparation(func(_ context.Context, restoreDigest string) error {
				require.Empty(t, restoreDigest)
				preparations++
				if fail {
					return errors.New("injected marker sync failure")
				}
				return nil
			})
			d := restartLineDispatcher(t)
			ctx := &plugindispatch.CommandContext{Server: server}
			result, _ := d.Dispatch(ctx, command)
			require.Equal(t, plugin.StatusError, result.Status)
			require.Contains(t, result.Error, "injected marker sync failure")
			result.TransportComplete()
			require.Zero(t, stops)
			require.False(t, server.stopUnderWay())
			require.Equal(t, 1, preparations)

			fail = false
			result, err = d.Dispatch(ctx, command)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, result.Status)
			require.Equal(t, 2, preparations)
			require.Zero(t, stops)
			result.TransportComplete()
			require.Equal(t, 1, stops)
		})
	}
}

func TestRebootWithoutBGP(t *testing.T) {
	server, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	d := restartLineDispatcher(t)
	ctx := &plugindispatch.CommandContext{Server: server}
	refused, err := d.Dispatch(ctx, "request reboot")
	require.Error(t, err)
	require.Equal(t, plugin.StatusError, refused.Status)
	calls := 0
	server.SetRebootFunc(func() { calls++ })
	accepted, err := d.Dispatch(ctx, "request reboot")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, accepted.Status)
	require.Zero(t, calls)
	accepted.TransportComplete()
	accepted.TransportComplete()
	require.Equal(t, 1, calls)
}

func TestAcceptedRestartExcludesCompetingStop(t *testing.T) {
	server, err := NewServer(&ServerConfig{}, &mockReactor{})
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	var preparations, restarts int
	server.SetRestartPreparation(func(context.Context, string) error {
		preparations++
		return nil
	})
	server.SetRestartFunc(func() { restarts++ })
	server.SetRebootFunc(func() { t.Error("another request replaced the accepted restart with a reboot") })
	server.SetShutdownFunc(func() { t.Error("another request shut down peers waiting for restart") })
	dispatch := restartLineDispatcher(t)
	ctx := &plugindispatch.CommandContext{Server: server}
	first, err := dispatch.Dispatch(ctx, "request restart")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, first.Status)
	for _, command := range []string{"request reboot", "request shutdown"} {
		refused, err := dispatch.Dispatch(ctx, command)
		require.Error(t, err)
		require.Equal(t, plugin.StatusError, refused.Status)
		refused.TransportComplete()
	}
	second, err := dispatch.Dispatch(ctx, "request restart")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, second.Status)
	require.Equal(t, 1, preparations)
	require.Zero(t, restarts)
	second.TransportComplete()
	first.TransportComplete()
	require.Equal(t, 1, restarts)
}

func TestRestoreRestartRechecksAfterStaging(t *testing.T) {
	server, err := NewServer(&ServerConfig{}, &mockReactor{})
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	server.SetRestartFunc(func() { t.Error("canceled restore stopped the daemon") })
	server.SetRestartPreparation(func(context.Context, string) error {
		t.Error("cancellation before admission armed the marker")
		return nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	prepare, _, err := server.CaptureRestoreRestart(ctx)
	require.NoError(t, err)
	cancel()
	require.ErrorIs(t, prepare("verified-stage"), context.Canceled)
	require.False(t, server.stopUnderWay())
}

// VALIDATES: a restore that began staging before SetRestartPreparation and
// SetRestartFunc (or SetLifecycleHandlers) upgraded the daemon to GR-aware
// lifecycle handlers invokes the new preparation and the new restart action,
// never pairing the new GR marker with the stale pre-staging stop action.
// PREVENTS: RFC 4724 silent-stop breakage when BGP lifecycle handlers are
// installed after CaptureRestoreRestart begins staging and before prepare runs.
func TestRestoreRestartUsesUpdatedActionAfterStaging(t *testing.T) {
	for _, atomicUpdate := range []bool{false, true} {
		name := "separate-setters"
		if atomicUpdate {
			name = "atomic-lifecycle"
		}
		t.Run(name, func(t *testing.T) {
			server, err := NewServer(&ServerConfig{}, &mockReactor{})
			require.NoError(t, err)
			t.Cleanup(server.Stop)

			staleRestarts, newRestarts, newPreps := 0, 0, 0
			server.SetRestartFunc(func() { staleRestarts++ })
			server.SetRestartPreparation(func(context.Context, string) error {
				t.Error("stale pre-staging preparation ran after replacement")
				return nil
			})

			prepare, complete, err := server.CaptureRestoreRestart(t.Context())
			require.NoError(t, err)

			newPrep := func(_ context.Context, recoveryID string) error {
				require.Equal(t, "verified-stage", recoveryID)
				newPreps++
				return nil
			}
			newRestart := func() { newRestarts++ }
			if atomicUpdate {
				server.SetLifecycleHandlers(newPrep, newRestart, nil)
			} else {
				server.SetRestartPreparation(newPrep)
				server.SetRestartFunc(newRestart)
			}

			require.NoError(t, prepare("verified-stage"))
			require.Equal(t, 1, newPreps)
			require.Zero(t, staleRestarts)
			require.Zero(t, newRestarts)

			complete()
			complete()
			require.Zero(t, staleRestarts, "stale pre-staging restart action must not run")
			require.Equal(t, 1, newRestarts, "updated restart action must run once")
		})
	}
}

// VALIDATES: withdrawing the restart action while a restore is staging causes
// prepare to refuse admission before running restartPreparation.
// PREVENTS: writing a GR marker for a restore whose stop action was withdrawn.
func TestRestoreRestartRefusesWithdrawnActionAfterStaging(t *testing.T) {
	server, err := NewServer(&ServerConfig{}, &mockReactor{})
	require.NoError(t, err)
	t.Cleanup(server.Stop)

	server.SetRestartFunc(func() { t.Error("withdrawn restart action ran") })
	server.SetRestartPreparation(func(context.Context, string) error {
		t.Error("restart preparation ran after restart action was withdrawn")
		return nil
	})

	prepare, complete, err := server.CaptureRestoreRestart(t.Context())
	require.NoError(t, err)

	server.SetRestartFunc(nil)
	require.Error(t, prepare("verified-stage"))
	complete()
	require.False(t, server.stopUnderWay())
}

// VALIDATES: SetCapabilityRestartLifecycle replaces pre-BGP restart and reboot
// actions atomically with the capability-backed preparation under lifecycleMu.
// PREVENTS: a concurrent restart or reboot observing the new GR marker writer
// paired with a stale reactorless stop action.
func TestSetCapabilityRestartLifecycleReplacesStaleActionsAtomically(t *testing.T) {
	for _, command := range []string{"request restart", "request reboot"} {
		t.Run(command, func(t *testing.T) {
			server, err := NewServer(&ServerConfig{}, &mockReactor{})
			require.NoError(t, err)
			t.Cleanup(server.Stop)

			server.SetRestartFunc(func() { t.Error("stale pre-BGP restart action ran") })
			server.SetRebootFunc(func() { t.Error("stale pre-BGP reboot action ran") })

			reserved, prepared, restarts, reboots := 0, 0, 0, 0
			server.SetCapabilityRestartLifecycle(
				func([]plugin.InjectedCapability) { reserved++ },
				func(context.Context, []plugin.InjectedCapability, string) error {
					prepared++
					return nil
				},
				func() { restarts++ },
				func() { reboots++ },
			)
			require.Equal(t, 1, reserved)

			d := restartLineDispatcher(t)
			resp, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{Server: server}, command)
			require.NoError(t, dispatchErr)
			require.Equal(t, plugin.StatusDone, resp.Status)
			require.Equal(t, 1, prepared)
			require.Zero(t, restarts)
			require.Zero(t, reboots)

			resp.TransportComplete()
			if command == "request restart" {
				require.Equal(t, 1, restarts)
				require.Zero(t, reboots)
			} else {
				require.Zero(t, restarts)
				require.Equal(t, 1, reboots)
			}
		})
	}
}

// Goal: only a stop that Ze means to come back from prepares graceful restart, so the
// next start finds no retained routes after any other one.
// Method: dispatch each command that stops the daemon, and count the preparations up to
// the end of its stop. `request restart` is the counterpart that owes one.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-5: `request shutdown` writes no
// retained-routes record. SIGTERM reaches no command: the test over the shipped daemon is
// gr-stop-for-good-keeps-no-record.
// PREVENTS: a router stopped for good whose next start holds routes of that run.
// MUTATION: drop `kind != stopShutdown` from acceptStop. The two stops then prepare.
func TestOnlyRestartPreparesGracefulRestart(t *testing.T) {
	for _, tc := range []struct {
		command      string
		preparations int
	}{
		{command: "request shutdown"},
		{command: "request halt"},
		{command: "request restart", preparations: 1},
	} {
		t.Run(tc.command, func(t *testing.T) {
			server, err := NewServer(&ServerConfig{}, &mockReactor{})
			require.NoError(t, err)
			t.Cleanup(server.Stop)
			stops, preparations := 0, 0
			server.SetShutdownFunc(func() { stops++ })
			server.SetRestartFunc(func() { stops++ })
			server.SetRestartPreparation(func(context.Context, string) error {
				preparations++
				return nil
			})

			resp, err := restartLineDispatcher(t).Dispatch(&plugindispatch.CommandContext{Server: server}, tc.command)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status)
			resp.TransportComplete()
			require.Equal(t, 1, stops, "the command stops the daemon")
			require.Equal(t, tc.preparations, preparations)
		})
	}
}
