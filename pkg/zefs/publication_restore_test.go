// Design: docs/architecture/zefs-format.md -- full rename and its directory durability barrier.
// Related: store.go -- atomicWrite and recoverRenamed.

package zefs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: a post-rename error retries the directory barrier for the observed inode.
// PREVENTS: reporting a definite rejection based on old in-process bytes after rename.
func TestAtomicPublicationRechecksRenamedImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.zefs")
	store, err := Create(path, Spare(0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	const key = "meta/test/record"
	require.NoError(t, store.WriteFile(key, []byte("old"), 0))
	before, err := os.Stat(path)
	require.NoError(t, err)
	barrierFault := errors.New("interrupt the containing directory barrier")
	attempts := 0
	store.publishDirSync = func(dir *os.File) error {
		attempts++
		installed, err := os.Stat(path)
		require.NoError(t, err)
		assert.False(t, os.SameFile(before, installed), "the canonical name already holds a separate inode")
		if attempts == 1 {
			return barrierFault
		}
		return dir.Sync()
	}

	held, err := store.Lock()
	require.NoError(t, err)
	require.NoError(t, held.WriteFile(key, []byte("new"), 0))
	require.NoError(t, held.ReleaseAtomic())
	assert.Equal(t, 2, attempts)
	current, err := store.ReadFile(key)
	require.NoError(t, err)
	assert.Equal(t, "new", string(current))
}

// VALIDATES: an unconfirmed directory barrier fences the writer.
// PREVENTS: later writes recovering from a stale in-memory predecessor.
func TestAtomicPublicationFencesUnconfirmedDirectoryBarrier(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.zefs")
	store, err := Create(path, Spare(0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	const key = "meta/test/record"
	require.NoError(t, store.WriteFile(key, []byte("old"), 0))
	barrierFault := errors.New("the containing directory cannot be synchronized")
	store.publishDirSync = func(*os.File) error { return barrierFault }

	held, err := store.Lock()
	require.NoError(t, err)
	require.NoError(t, held.WriteFile(key, []byte("new"), 0))
	err = held.ReleaseAtomic()
	require.ErrorIs(t, err, ErrAtomicPublicationUncertain)
	require.ErrorIs(t, err, barrierFault)
	_, err = store.Lock()
	require.ErrorIs(t, err, ErrAtomicPublicationUncertain)
	_, err = store.ReadDir(".")
	require.ErrorIs(t, err, ErrAtomicPublicationUncertain)
	var export bytes.Buffer
	require.ErrorIs(t, store.Export(&export), ErrAtomicPublicationUncertain)
	assert.Zero(t, export.Len())

	installed, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, installed.Close()) })
	value, err := installed.ReadFile(key)
	require.NoError(t, err)
	assert.Equal(t, "new", string(value), "selection is read from the installed inode")
}

// VALIDATES: the receipt checks the inode currently at the published name.
// PREVENTS: accepting a successful fsync of a directory that names another image.
func TestAtomicPublicationRefusesChangedBackingInode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.zefs")
	store, err := Create(path, Spare(0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	const key = "meta/test/record"
	replacementPath := filepath.Join(dir, "replacement.zefs")
	replacement, err := Create(replacementPath, Spare(0))
	require.NoError(t, err)
	require.NoError(t, replacement.WriteFile(key, []byte("external"), 0))
	require.NoError(t, replacement.Close())
	attempts := 0
	store.publishDirSync = func(*os.File) error {
		attempts++
		require.NoError(t, os.Rename(replacementPath, path))
		return errors.New("the published name changed before the directory barrier")
	}

	held, err := store.Lock()
	require.NoError(t, err)
	require.NoError(t, held.WriteFile(key, []byte("candidate"), 0))
	err = held.ReleaseAtomic()
	require.ErrorIs(t, err, ErrAtomicPublicationUncertain)
	assert.Equal(t, 1, attempts, "Ze must not confirm the replacement inode")

	installed, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, installed.Close()) })
	value, err := installed.ReadFile(key)
	require.NoError(t, err)
	assert.Equal(t, "external", string(value))
}

// VALIDATES: a full publication refuses an image its own reader cannot open.
// PREVENTS: replacing the last usable artifact with an oversized restore batch.
func TestAtomicPublicationRefusesOversizedImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.zefs")
	store, err := Create(path, Spare(0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	const key = "meta/test/record"
	require.NoError(t, store.WriteFile(key, []byte("old"), 0))
	predecessor, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, predecessor.Close()) })
	before, err := predecessor.Stat()
	require.NoError(t, err)
	image, err := os.ReadFile(path)
	require.NoError(t, err)
	store.publishDirSync = func(*os.File) error {
		return errors.New("an oversized candidate reached publication")
	}

	held, err := store.Lock()
	require.NoError(t, err)
	require.NoError(t, held.WriteFile(key, []byte("new"), 0))
	const extra = "meta/test/pending"
	require.NoError(t, held.WriteFile(extra, []byte("pending"), 0))
	// Only sizing metadata changes. Padding to the encoded extent requires
	// neither a maximum-size value nor a sparse test artifact.
	slot := store.slots[key]
	slot.data.capacity = maxImportSize
	store.slots[key] = slot
	err = held.ReleaseAtomic()
	require.ErrorContains(t, err, "artifact limit")

	current, err := os.Stat(path)
	require.NoError(t, err)
	assert.True(t, os.SameFile(before, current))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, image, data)
	data, err = store.ReadFile(key)
	require.NoError(t, err)
	assert.Equal(t, "old", string(data))
	assert.False(t, store.Has(extra), "the discarded key must leave the in-memory store too")
}
