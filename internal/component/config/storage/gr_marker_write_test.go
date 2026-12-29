// Design: docs/architecture/storage-backends.md -- host-local restart reservation.
package storage

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// VALIDATES: A staging write failure leaves restart preparation safe to retry.
// PREVENTS: An incomplete marker from granting a restart or blocking a later one.
func TestGRMarkerFailedWriteRecovers(t *testing.T) {
	dir := t.TempDir()
	source := newTreeStorage(t, dir)
	owner, err := RestartMarkerFor(source)
	require.NoError(t, err)
	marker := defaultTableMarker{owner}
	require.NoError(t, marker.ReserveRestartMarker())

	tree := storeOf(t, source).tree
	tree.restartWriteAt = func(file *os.File, data []byte, offset int64) (int, error) {
		// Leave an incomplete record in staging, then let the recovery write run.
		tree.restartWriteAt = nil
		n, err := file.WriteAt(data[:len(data)/2], offset)
		if err != nil {
			return n, err
		}
		return n, syscall.EIO
	}

	now := time.Unix(1800000000, 0)
	require.ErrorIs(t, marker.PrepareRestartMarker(now.Add(time.Minute), ""), syscall.EIO)
	got, err := marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, got.IsZero(), "a failed preparation authorized a restart")
	require.NoError(t, source.WriteKey("file/active/ze.conf", []byte("still serving")))

	expiry := now.Add(2 * time.Minute)
	require.NoError(t, marker.PrepareRestartMarker(expiry, ""))
	got, err = marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.Equal(t, expiry, got)

	require.NoError(t, source.Close())
	reopened, err := Open(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	owner, err = RestartMarkerFor(reopened)
	require.NoError(t, err)
	marker = defaultTableMarker{owner}
	got, err = marker.ConsumeRestartMarker(now)
	require.NoError(t, err)
	require.True(t, got.IsZero(), "the retried preparation authorized another start")
}
