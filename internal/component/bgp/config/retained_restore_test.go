// Design: docs/architecture/storage-backends.md -- the retained routes of a restart that also restores a backup
// Related: retained_routes_test.go -- retainedScene, one router over a planned restart
// Related: register.go -- prepareGRMarker

package bgpconfig

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/zefs"
)

// Goal: a router whose operator restores a whole backup keeps forwarding on its BGP
// routes across the restart that applies it.
// Method: the plugin server accepts the restore and prepares its restart, the storage
// owner replaces the database, and BGP's start hook runs over what it left. The case of
// a restore that was accepted and then thrown away shows that the routes come from the
// restore alone.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-8 (a): the routes follow the
// marker to the restored tree and are seeded at the next start.
// PREVENTS: a restore that keeps the restart record and loses the routes, or one that
// carries routes which no start can use.
// MUTATION: in prepareGRMarker, record the routes only when recoveryID is empty. The
// accepted restore then seeds nothing.
func TestAcceptedRestoreSeedsRetainedRoutes(t *testing.T) {
	const kept, restoredKey = "198.51.100.0/24", "meta/test/restored"
	for _, tc := range []struct {
		name   string
		finish func(closed *storage.ClosedRecovery) error
		seeded bool
	}{
		{name: "applied", finish: (*storage.ClosedRecovery).Apply, seeded: true},
		{name: "discarded", finish: (*storage.ClosedRecovery).Discard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			artifact := filepath.Join(t.TempDir(), "backup.zefs")
			backup, err := storage.CreateBlob(artifact, zefs.Spare(0))
			require.NoError(t, err)
			require.NoError(t, backup.WriteKey(restoredKey, []byte("from the backup")))
			require.NoError(t, backup.Close())

			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
			require.NoError(t, err)
			t.Cleanup(srv.Stop)
			scene := newRetainedScene(t)
			tree := retainedTree("60", false)
			scene.insert(t, networkinstance.DefaultTableID, kept, retainedGateway)
			scene.runs(tree)
			owner, err := storage.NewDaemonRecovery(storage.BindConfigSource(scene.store, "router.conf", storage.ConfigSourceStored))
			require.NoError(t, err)

			restarts := 0
			srv.SetRestartFunc(func() { restarts++ })
			srv.SetRestartPreparation(func(_ context.Context, recoveryID string) error {
				return prepareGRMarker(retainedCaps(120), owner.Borrow(), recoveryID)
			})
			prepare, complete, err := srv.CaptureRestoreRestart(t.Context())
			require.NoError(t, err)
			_, err = storage.RecoveryFor(owner.Borrow()).StagePath(t.Context(), artifact, prepare)
			require.NoError(t, err)
			complete()
			require.Equal(t, 1, restarts, "the accepted restore restarts ze")

			closed, err := owner.Close()
			require.NoError(t, err)
			require.NoError(t, tc.finish(closed))
			scene.store, err = storage.Open(scene.dir)
			require.NoError(t, err)
			keys, err := scene.store.ListKeys("")
			require.NoError(t, err)
			require.Equal(t, tc.seeded, slices.Contains(keys, restoredKey), "whether the next start runs on the restored database")

			r, cfg := scene.restart(t, tree)
			assert.Equal(t, tc.seeded, r.RestartStart().RecordValid())
			assert.Equal(t, tc.seeded, !cfg.RestartUntil.IsZero())
			assert.Zero(t, retainedReports())
			stale := scene.stale(t, networkinstance.DefaultTableID)
			if !tc.seeded {
				assert.Empty(t, stale)
				return
			}
			require.Contains(t, stale, kept)
			assert.Equal(t, retainedGateway.NextHop, stale[kept].NextHop)
			assert.NoFileExists(t, filepath.Join(scene.dir, restartRoutesFile), "the start used the record up")
		})
	}
}
