// Design: docs/architecture/storage-backends.md -- command admission through durable BGP preparation.
package storage_test

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/config" // install the daemon's BGP restart policy
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	storagecli "github.com/ze-software/ze/internal/component/config/storage/cli"
	_ "github.com/ze-software/ze/internal/component/config/storage/yang" // request data backup and restore
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/server"
	_ "github.com/ze-software/ze/internal/core/ipc/yang" // request restart and reboot
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: lifecycle commands reach the real marker writer and can be retried after EIO.
// PREVENTS: a refused response stopping the daemon, retaining a restore, or arming the next start.
func TestRestartMarkerStagingWriteFailureThroughDispatch(t *testing.T) {
	for _, operation := range []string{"restart", "reboot", "restore"} {
		t.Run(operation, func(t *testing.T) {
			dir := t.TempDir()
			live, err := storage.Create(dir)
			require.NoError(t, err)
			configPath := filepath.Join(dir, "ze.conf")
			_, err = storage.RestoreConfig(live, configPath, []byte("original"))
			require.NoError(t, err)
			owner, err := storage.NewDaemonRecovery(storage.BindConfigSource(live, configPath, storage.ConfigSourceStored))
			require.NoError(t, err)
			t.Cleanup(func() {
				storagecli.InstallDataRPC(nil)
				if owner.Borrow() != nil {
					closed, err := owner.Close()
					require.NoError(t, err)
					require.NoError(t, closed.Discard())
				}
			})
			storagecli.InstallDataRPC(&storagecli.DataRPCTarget{Store: owner.Borrow(), ConfigPath: configPath})
			srv, err := server.NewServer(&server.ServerConfig{}, nil)
			require.NoError(t, err)
			t.Cleanup(srv.Stop)
			var actions []string
			srv.SetRestartFunc(func() { actions = append(actions, "restart") })
			srv.SetRebootFunc(func() { actions = append(actions, "reboot") })
			// This is the accepted GR declaration the BGP plugin supplies.
			// Both callbacks use the actual registered BGP policy and live store.
			caps := []plugin.InjectedCapability{{Plugin: "gr", Code: 64, Value: []byte{0, 120}}}
			infra.ReserveGRMarker(caps, owner.Borrow())
			srv.SetRestartPreparation(func(_ context.Context, id string) error {
				return infra.PrepareGRMarker(caps, owner.Borrow(), id)
			})
			line := "request " + operation
			wantAction, wantConfig := operation, "original"
			if operation == "restore" {
				artifactPath := filepath.Join(t.TempDir(), "restore.zefs")
				artifact, err := storage.CreateBlob(artifactPath, zefs.Spare(0))
				require.NoError(t, err)
				_, err = storage.RestoreConfig(artifact, "ze.conf", []byte("replacement"))
				require.NoError(t, err)
				require.NoError(t, artifact.Close())
				line = "request data restore path " + artifactPath + " full"
				wantAction, wantConfig = "restart", "replacement"
			}
			ctx := &plugindispatch.CommandContext{Server: srv, Username: "operator", Sender: plugin.OperatorSender()}
			written := storage.FailNextRestartWriteForTest(t, owner.Borrow())
			refused, dispatchErr := srv.Dispatcher().Dispatch(ctx, line)
			// The data RPC returns an operator error response directly. The
			// system RPCs retain the underlying cause in their Go error too.
			if operation == "restore" {
				require.NoError(t, dispatchErr)
			} else {
				require.ErrorIs(t, dispatchErr, syscall.EIO)
			}
			require.NotNil(t, refused)
			require.Equal(t, plugin.StatusError, refused.Status)
			require.Contains(t, refused.Error, syscall.EIO.Error())
			require.Positive(t, written(), "the dispatch must reach a partial write on the staging inode")
			refused.TransportComplete()
			require.Empty(t, actions)
			stage, err := storage.PendingRecoveryStage(owner.Borrow())
			require.NoError(t, err)
			require.Empty(t, stage)
			marker, err := storage.RestartMarkerFor(live)
			require.NoError(t, err)
			grant, err := marker.ConsumeRestartMarkerTables(time.Now())
			require.NoError(t, err)
			require.True(t, grant.Deadlines[networkinstance.DefaultTableID].IsZero())

			// Read the running configuration through a second dispatched
			// operation after completion of the refusal.
			probePath := filepath.Join(t.TempDir(), "still-serving.zefs")
			probe, err := srv.Dispatcher().Dispatch(ctx, "request data backup path "+probePath)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, probe.Status, probe.Error)
			probe.TransportComplete()
			copied, err := storage.ReadRestoreSource(probePath, "ze.conf", "ze.conf")
			require.NoError(t, err)
			require.Equal(t, "original", string(copied.Data))

			before := time.Now()
			accepted, err := srv.Dispatcher().Dispatch(ctx, line)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, accepted.Status, accepted.Error)
			require.Empty(t, actions, "teardown must wait for response delivery")
			accepted.TransportComplete()
			accepted.TransportComplete()
			require.Equal(t, []string{wantAction}, actions)
			storagecli.InstallDataRPC(nil)
			closed, err := owner.Close()
			require.NoError(t, err)
			require.NoError(t, closed.Apply())
			reopened, err := storage.Open(dir)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, reopened.Close()) })
			active, err := storage.ReadActiveConfig(reopened, "ze.conf")
			require.NoError(t, err)
			require.Equal(t, wantConfig, string(active))
			marker, err = storage.RestartMarkerFor(reopened)
			require.NoError(t, err)
			grant, err = marker.ConsumeRestartMarkerTables(before)
			require.NoError(t, err)
			require.GreaterOrEqual(t, grant.Deadlines[networkinstance.DefaultTableID].Unix(), before.Unix()+120, "the stored grant must reflect the declared GR window")
			grant, err = marker.ConsumeRestartMarkerTables(before)
			require.NoError(t, err)
			require.True(t, grant.Deadlines[networkinstance.DefaultTableID].IsZero(), "a second startup claimed the accepted restart")
		})
	}
}
