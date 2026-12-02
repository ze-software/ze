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

// VALIDATES: a post-rename directory barrier error checks the installed inode
// and fences the handle without retrying Sync on a fresh descriptor.
// PREVENTS: clearing an EIO renameSyncError via Linux errseq_t reporting 0 on a
// newly opened directory fd, or reporting a rejection from old in-process bytes.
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
		// Simulate Linux errseq_t returning 0 on a freshly opened fd after EIO.
		return dir.Sync()
	}

	held, err := store.Lock()
	require.NoError(t, err)
	require.NoError(t, held.WriteFile(key, []byte("new"), 0))
	err = held.ReleaseAtomic()
	require.ErrorIs(t, err, ErrAtomicPublicationUncertain)
	require.ErrorIs(t, err, barrierFault)
	assert.Equal(t, 1, attempts, "directory sync must not be retried on a fresh descriptor")
	_, err = store.ReadFile(key)
	require.ErrorIs(t, err, ErrAtomicPublicationUncertain)

	reopened, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	current, err := reopened.ReadFile(key)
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

// VALIDATES: A pre-rename write failure during Import restores the previous
// in-memory store state rather than installing the unpersisted import payload.
// PREVENTS: In-memory store diverging from on-disk data when Import fails before rename.
func TestImportPreRenameFailurePreservesPreviousState(t *testing.T) {
	dir := t.TempDir()
	realPath := filepath.Join(dir, "real.zefs")
	initial, err := Create(realPath, Spare(0))
	require.NoError(t, err)
	const sharedKey = "meta/test/record"
	const oldOnlyKey = "meta/test/only-old"
	const newOnlyKey = "meta/test/only-new"
	require.NoError(t, initial.WriteFile(sharedKey, []byte("old"), 0))
	require.NoError(t, initial.WriteFile(oldOnlyKey, []byte("keep"), 0))
	require.NoError(t, initial.Close())

	linkPath := filepath.Join(dir, "link.zefs")
	require.NoError(t, os.Symlink(realPath, linkPath))
	store, err := Open(linkPath, Spare(0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	srcPath := filepath.Join(t.TempDir(), "import.zefs")
	src, err := Create(srcPath, Spare(0))
	require.NoError(t, err)
	require.NoError(t, src.WriteFile(sharedKey, []byte("imported"), 0))
	require.NoError(t, src.WriteFile(newOnlyKey, []byte("drop"), 0))
	var payload bytes.Buffer
	require.NoError(t, src.Export(&payload))
	require.NoError(t, src.Close())

	// Replace the symlink publication name with a directory so readBacking
	// still reads the resolved alias target while atomicWrite's Rename onto
	// linkPath fails deterministically with EISDIR even when running as root.
	require.NoError(t, os.Remove(linkPath))
	require.NoError(t, os.Mkdir(linkPath, 0o700))

	err = store.Import(bytes.NewReader(payload.Bytes()))
	require.Error(t, err, "Rename onto a directory must fail before publication")

	got, err := store.ReadFile(sharedKey)
	require.NoError(t, err)
	assert.Equal(t, "old", string(got), "failed Import must restore the previous value")
	gotOld, err := store.ReadFile(oldOnlyKey)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(gotOld), "failed Import must retain previous-only keys")
	assert.False(t, store.Has(newOnlyKey), "failed Import must not install unpersisted import keys")

	reopened, err := Open(realPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	onDisk, err := reopened.ReadFile(sharedKey)
	require.NoError(t, err)
	assert.Equal(t, "old", string(onDisk))
}
