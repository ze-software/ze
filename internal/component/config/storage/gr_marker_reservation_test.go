// Design: docs/architecture/storage-backends.md -- host-local daemon restart state.
package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// The live writer owns this optional capability. An artifact reader or an
// ordinary stored key does not, and creating the writable tree alone must not
// reserve space for a BGP service which has never been enabled.
// defaultTableMarker drives it for the default table alone, with no retained
// routes: the tests below judge one deadline.
type defaultTableMarker struct{ RestartMarkerStorage }

// PrepareRestartMarker publishes a window of the default table which ends at expiry.
func (m defaultTableMarker) PrepareRestartMarker(expiry time.Time, recoveryID string) error {
	return armTables(m, time.Unix(expiry.Unix()-1, 0), map[uint32]uint32{networkinstance.DefaultTableID: 1}, recoveryID)
}

// ConsumeRestartMarker answers the deadline of the default table, zero when it has none.
func (m defaultTableMarker) ConsumeRestartMarker(now time.Time) (time.Time, error) {
	grant, err := m.ConsumeRestartMarkerTables(now)
	return grant.Deadlines[networkinstance.DefaultTableID], errors.Join(err, grant.RoutesFailure)
}

// armTables publishes per-table windows with no retained routes. No routes
// file is then written, so a failure of one is an error too.
func armTables(marker RestartMarkerStorage, restartAt time.Time, tables map[uint32]uint32, recoveryID string) error {
	routesFailure, err := marker.PrepareRestartMarkerTables(restartAt, tables, nil, recoveryID)
	return errors.Join(err, routesFailure)
}

func restartMarkerOwner(t *testing.T, source Storage) defaultTableMarker {
	t.Helper()
	owner, ok := source.(RestartMarkerStorage)
	require.True(t, ok, "the live storage writer must own durable restart preparation")
	return defaultTableMarker{owner}
}

func TestGRMarkerReservedPublication(t *testing.T) {
	dir := t.TempDir()
	source, err := Create(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, source.Close()) })
	path := filepath.Join(dir, "database.gr-state")
	_, err = os.Stat(path)
	require.ErrorIs(t, err, fs.ErrNotExist)
	marker := restartMarkerOwner(t, source)
	require.NoError(t, marker.ReserveRestartMarker())
	before, err := os.Stat(path)
	require.NoError(t, err)
	stagePath := filepath.Join(dir, restartStageName)
	stageBefore, err := os.Stat(stagePath)
	require.NoError(t, err)
	require.False(t, os.SameFile(before, stageBefore))
	require.Equal(t, fs.FileMode(0o600), before.Mode().Perm())
	require.Positive(t, before.Size())
	require.LessOrEqual(t, before.Size(), int64(128*1024), "the reserve is bounded independently of configuration size")

	now := time.Unix(1800000000, 0)
	expiry := now.Add(time.Minute)
	require.NoError(t, marker.PrepareRestartMarker(expiry, ""))
	after, err := os.Stat(path)
	require.NoError(t, err)
	stageAfter, err := os.Stat(stagePath)
	require.NoError(t, err)
	require.True(t, os.SameFile(stageBefore, after), "publication must install the already allocated staging inode")
	require.True(t, os.SameFile(before, stageAfter), "publication must retain the former inode for the next write")
	require.Equal(t, before.Size(), after.Size(), "publication extended the reservation")
	keys, err := source.ListKeys("")
	require.NoError(t, err)
	require.NotContains(t, keys, "database.gr-state")
	require.NotContains(t, keys, restartStageName)
	require.NotEmpty(t, StoreOwnedPath(dir, path))
	require.NotEmpty(t, StoreOwnedPath(dir, stagePath))
	require.ErrorIs(t, WriteConfigFile(source, path, []byte("configuration")), errors.ErrUnsupported)
	require.ErrorIs(t, WriteConfigFile(source, stagePath, []byte("configuration")), errors.ErrUnsupported)
	require.NoError(t, source.Close())
	source, err = Open(dir)
	require.NoError(t, err)
	marker = restartMarkerOwner(t, source)
	actual, err := marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.Equal(t, expiry.Unix(), actual.Unix())
	actual, err = marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, actual.IsZero(), "an accepted restart authorized two starts")
}

// Corrupt the actual block changed by a successful publication or consume.
// The caller cannot conclude that an older, still-valid armed slot is current.
func TestGRMarkerReservedCrash(t *testing.T) {
	for _, during := range []string{"publication", "consumption"} {
		t.Run(during, func(t *testing.T) {
			dir := t.TempDir()
			source, err := Create(dir)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, source.Close()) })
			marker := restartMarkerOwner(t, source)
			require.NoError(t, marker.ReserveRestartMarker())
			now := time.Unix(1800000000, 0)
			if during == "consumption" {
				require.NoError(t, marker.PrepareRestartMarker(now.Add(time.Minute), ""))
			}
			path := filepath.Join(dir, "database.gr-state")
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			if during == "consumption" {
				_, err = marker.ConsumeRestartMarker(now)
			} else {
				err = marker.PrepareRestartMarker(now.Add(time.Minute), "")
			}
			require.NoError(t, err)
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Len(t, after, len(before))
			require.NotEqual(t, before, after)
			require.NoError(t, source.Close())
			// Restore a single changed byte to its former value. The rest of
			// that record contains the new sequence, payload or checksum.
			for i := range before {
				if after[i] != before[i] {
					after[i] = before[i]
					break
				}
			}
			require.NoError(t, os.WriteFile(path, after, 0o600))
			source, err = Open(dir)
			require.NoError(t, err)
			got, err := restartMarkerOwner(t, source).ConsumeRestartMarker(now)
			require.Error(t, err)
			require.True(t, got.IsZero(), "corrupt storage authorized a restart")
		})
	}
}

func TestGRMarkerFailedSyncKeepsOwnerCold(t *testing.T) {
	source := newTreeStorage(t, t.TempDir())
	marker := restartMarkerOwner(t, source)
	require.NoError(t, marker.ReserveRestartMarker())
	tree := storeOf(t, source).tree
	failure := errors.New("injected restart marker sync failure")
	tree.sync = func(file *os.File) error {
		if filepath.Base(file.Name()) == restartStageName {
			return failure
		}
		return file.Sync()
	}
	t.Cleanup(func() { tree.sync = nil })
	now := time.Unix(1800000000, 0)
	require.ErrorIs(t, marker.PrepareRestartMarker(now.Add(time.Minute), ""), failure)
	tree.sync = nil
	got, _ := marker.ConsumeRestartMarker(now)
	require.True(t, got.IsZero(), "the live owner used the publication it reported failed")
	require.NoError(t, source.WriteKey("file/active/ze.conf", []byte("still serving")))
}
