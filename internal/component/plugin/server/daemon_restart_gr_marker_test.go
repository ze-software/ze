// Design: docs/architecture/api/commands.md -- durable BGP restart admission.
package server

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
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
			ctx := &CommandContext{Server: server}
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
	ctx := &CommandContext{Server: server}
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
	ctx := &CommandContext{Server: server}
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
