// Design: docs/architecture/api/commands.md -- failed GR preparation rejects a staged restore.
package cli

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

func TestFullRestoreGRMarkerAdmission(t *testing.T) {
	owner, dir := fullRestoreOwner(t)
	marker, err := storage.RestartMarkerFor(owner.Borrow())
	require.NoError(t, err)
	require.NoError(t, marker.ReserveRestartMarker())
	now := time.Unix(1800000000, 0)
	expiry := now.Add(time.Minute)
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	restarts := 0
	server.SetRestartFunc(func() { restarts++ })
	install, ok := any(server).(interface {
		SetRestartPreparation(func(context.Context, string) error)
	})
	require.True(t, ok, "the daemon must install marker preparation before lifecycle admission")
	calls := 0
	fail := true
	install.SetRestartPreparation(func(_ context.Context, digest string) error {
		calls++
		require.Len(t, digest, 64, "preparation must bind the verified recovery snapshot")
		if fail {
			return errors.New("injected read-only marker store")
		}
		routesFailure, err := marker.PrepareRestartMarkerTables(now, map[uint32]uint32{networkinstance.DefaultTableID: 60}, nil, digest)
		return errors.Join(err, routesFailure)
	})
	path := dataArtifact(t, "router.conf", "replacement")
	dispatcher := fullRestoreDispatcher(t)
	ctx := &plugindispatch.CommandContext{Server: server, Username: "operator", Sender: zePlugin.OperatorSender()}
	resp, err := dispatcher.Dispatch(ctx, "request data restore path "+path+".absent full")
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusError, resp.Status)
	require.Zero(t, calls, "a rejected source armed a marker")
	resp, err = dispatcher.Dispatch(ctx, "request data restore path "+path+" full")
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "injected read-only marker store")
	resp.TransportComplete()
	require.Zero(t, restarts)
	require.Equal(t, 1, calls)
	retained, err := storage.PendingRecoveryStage(owner.Borrow())
	require.NoError(t, err)
	require.Empty(t, retained, "a failed marker trapped the next restore behind an unaccepted stage")
	current, err := storage.ReadActiveConfig(owner.Borrow(), "ze.conf")
	require.NoError(t, err)
	require.Equal(t, "current", string(current))
	grant, err := marker.ConsumeRestartMarkerTables(now)
	require.NoError(t, err)
	require.True(t, grant.Deadlines[networkinstance.DefaultTableID].IsZero(), "a refused restore armed the live daemon")
	fail = false
	resp, err = dispatcher.Dispatch(ctx, "request data restore path "+path+" full")
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusDone, resp.Status, resp.Error)
	require.Equal(t, 2, calls)
	require.Zero(t, restarts)
	resp.TransportComplete()
	require.Equal(t, 1, restarts)
	closed, err := owner.Close()
	require.NoError(t, err)
	require.NoError(t, closed.Apply())
	restored, err := storage.Open(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, restored.Close()) })
	content, err := storage.ReadActiveConfig(restored, "router.conf")
	require.NoError(t, err)
	require.Equal(t, "replacement", string(content))
	marker, err = storage.RestartMarkerFor(restored)
	require.NoError(t, err)
	grant, err = marker.ConsumeRestartMarkerTables(now)
	require.NoError(t, err)
	require.True(t, expiry.Equal(grant.Deadlines[networkinstance.DefaultTableID]), "the accepted restore lost the local grant")
	grant, err = marker.ConsumeRestartMarkerTables(now)
	require.NoError(t, err)
	require.True(t, grant.Deadlines[networkinstance.DefaultTableID].IsZero(), "the next boot could reuse the grant")
}
