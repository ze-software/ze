// Design: docs/architecture/storage-backends.md -- fail only the next private marker write.
package storage

import (
	"errors"
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// FailNextRestartWriteForTest replaces one write on this store. Its result
// reports how many bytes reached staging before the injected device error.
func FailNextRestartWriteForTest(t *testing.T, live Storage) func() int {
	t.Helper()
	owned, ok := ownedStore(live)
	require.True(t, ok)
	owned.runtime.Lock()
	defer owned.runtime.Unlock()
	require.NotNil(t, owned.tree)
	require.NoError(t, owned.requireLiveTreeOwner())
	written := 0
	owned.tree.restartWriteAt = func(file *os.File, data []byte, offset int64) (int, error) {
		owned.tree.restartWriteAt = nil
		n, err := file.WriteAt(data[:len(data)/2], offset)
		written = n
		return n, errors.Join(err, syscall.EIO)
	}
	return func() int { return written }
}
