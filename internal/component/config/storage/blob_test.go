package storage

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenBlobRefusesCorruptionWithoutSelfHealing(t *testing.T) {
	for _, content := range [][]byte{nil, []byte("not a blob")} {
		dir := t.TempDir()
		path := filepath.Join(dir, "database.zefs")
		require.NoError(t, os.WriteFile(path, content, 0o600))
		for _, writable := range []bool{false, true} {
			s, err := OpenBlob(path, writable)
			if s != nil {
				require.NoError(t, s.Close())
			}
			require.Error(t, err)
			got, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			assert.Equal(t, string(content), string(got))
			aside, globErr := filepath.Glob(path + ".replaced-*")
			require.NoError(t, globErr)
			assert.Empty(t, aside, "open must not rename corrupt artifacts")
		}
	}
}

func TestBlobArtifactPersistenceAndBasenameMapping(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seed.zefs")
	s, err := CreateBlob(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	require.NoError(t, s.WriteFile("/etc/ze/router.conf", []byte("persisted"), 0))
	require.NoError(t, s.Close())
	reader, err := OpenBlob(path, false)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reader.Close()) })
	got, err := reader.ReadFile("/another/folder/router.conf")
	require.NoError(t, err)
	assert.Equal(t, "persisted", string(got))
	keys, err := reader.List("/etc/ze")
	require.NoError(t, err)
	assert.Equal(t, []string{"file/active/router.conf"}, keys)
	_, err = CreateBlob(path)
	require.Error(t, err, "explicit create must not overwrite an existing artifact")
}

// PREVENTS: a failed forced publication from removing the previous backup.
func TestCreateBlobPopulatedKeepsBackupWhenPublicationFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.zefs")
	const configName = "router.conf"
	const previous = "previous configuration"
	backup, err := CreateBlob(path)
	require.NoError(t, err)
	require.NoError(t, backup.WriteFile(configName, []byte(previous), 0))
	require.NoError(t, backup.Close())
	original, err := os.ReadFile(path)
	require.NoError(t, err)

	_, err = CreateBlobPopulated(path, func(stage Storage) error {
		require.NoError(t, stage.WriteFile(configName, []byte("replacement configuration"), 0))
		stages, globErr := filepath.Glob(filepath.Join(filepath.Dir(path), ".ze-blob-*"))
		require.NoError(t, globErr)
		require.Len(t, stages, 1)
		// Remove the seeded file so its final publication cannot succeed.
		require.NoError(t, os.Remove(stages[0]))
		return nil
	}, true)
	require.ErrorIs(t, err, os.ErrNotExist)

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, original, after)
	backup, err = OpenBlob(path, false)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, backup.Close()) })
	config, err := backup.ReadFile(configName)
	require.NoError(t, err)
	require.Equal(t, previous, string(config))
	archives, err := filepath.Glob(path + ".replaced-*")
	require.NoError(t, err)
	require.Empty(t, archives)
}

// VALIDATES: replacement installs the seeded image and retains the previous bytes in the
// archive and in a descriptor opened before publication.
func TestCreateBlobPopulatedPreservesPreviousBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "artifact.zefs")
	const key = "meta/example"
	const oldValue = "previous value"
	const newValue = "replacement value"
	backup, err := CreateBlobPopulated(path, func(seed Storage) error {
		return seed.WriteKey(key, []byte(oldValue))
	}, false)
	require.NoError(t, err)
	require.NoError(t, backup.Close())
	original, err := os.ReadFile(path)
	require.NoError(t, err)
	previous, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, previous.Close()) })

	backup, err = CreateBlobPopulated(path, func(seed Storage) error {
		return seed.WriteKey(key, []byte(newValue))
	}, true)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, backup.Close()) })
	value, err := backup.ReadKey(key)
	require.NoError(t, err)
	require.Equal(t, newValue, string(value))
	archives, err := filepath.Glob(path + ".replaced-*")
	require.NoError(t, err)
	require.Len(t, archives, 1)
	archived, err := os.ReadFile(archives[0])
	require.NoError(t, err)
	require.Equal(t, original, archived)
	held, err := io.ReadAll(previous)
	require.NoError(t, err)
	require.Equal(t, original, held)
}

func TestCreateBlobDoesNotImportLooseFiles(t *testing.T) {
	dir := t.TempDir()
	loose := filepath.Join(dir, "router.conf")
	require.NoError(t, os.WriteFile(loose, []byte("loose config"), 0o600))
	s := newBlobStorageAt(t, dir)
	assert.False(t, s.Exists("router.conf"))
	keys, err := s.ListKeys("")
	require.NoError(t, err)
	assert.Empty(t, keys)
	got, err := os.ReadFile(loose)
	require.NoError(t, err)
	assert.Equal(t, "loose config", string(got))
}
