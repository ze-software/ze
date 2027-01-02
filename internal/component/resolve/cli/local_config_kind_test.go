// Related: local_config.go -- LocalConfig, LocalConfigError

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configstorage "github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
)

// TestLocalConfigKind tells the kinds of a found and of a failed ze.conf apart.
//
// VALIDATES: spec-commit-monitored AC-24: the search says whether the store held the
// configuration, whether the store or a file refused, whether the operator named the
// place, and whether this account has no right to read it. A store of this account with a
// wrong mode is one that it can repair.
// PREVENTS: a caller that gives the repair of a file for a store, or stays silent over a
// store that the operator owns.
func TestLocalConfigKind(t *testing.T) {
	const text = "system { host r1; }\n"
	setup := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		t.Setenv("ze.config.dir", dir)
		t.Setenv("ze.config.file", "")
		env.ClearCLI()
		env.ResetCache()
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		return dir
	}
	fill := func(t *testing.T, dir string) {
		t.Helper()
		store, err := configstorage.Create(dir)
		require.NoError(t, err)
		require.NoError(t, store.WriteFile("ze.conf", []byte(text), 0o600))
		require.NoError(t, store.Close())
	}
	failure := func(t *testing.T, err error) *LocalConfigError {
		t.Helper()
		var unreadable *LocalConfigError
		require.ErrorAs(t, err, &unreadable)
		return unreadable
	}

	t.Run("held by the store", func(t *testing.T) {
		dir := setup(t)
		fill(t, dir)
		local, err := ReadLocalConfig(nil)
		require.NoError(t, err)
		assert.Equal(t, LocalConfig{Path: filepath.Join(dir, "ze.conf"), Data: []byte(text), Stored: true}, local)
	})
	t.Run("store of this account with a wrong mode", func(t *testing.T) {
		dir := setup(t)
		fill(t, dir)
		require.NoError(t, os.Chmod(filepath.Join(dir, configstorage.TreeName), 0o755)) //nolint:gosec // the wrong mode is the case
		_, err := ReadLocalConfig(nil)
		unreadable := failure(t, err)
		assert.True(t, unreadable.Stored)
		assert.True(t, unreadable.Named)
		assert.False(t, unreadable.OtherAccount())
	})
	t.Run("file with no read bit", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads a file whatever its mode")
		}
		path := writeTestZeConf(t, setup(t), "ze.conf", text)
		require.NoError(t, os.Chmod(path, 0))
		_, err := ReadLocalConfig(nil)
		unreadable := failure(t, err)
		assert.Equal(t, path, unreadable.Path)
		assert.False(t, unreadable.Stored)
		assert.True(t, unreadable.Named)
		assert.True(t, unreadable.OtherAccount())
	})
	t.Run("store of another account", func(t *testing.T) {
		assert.True(t, (&LocalConfigError{Cause: configstorage.ErrOtherOwner}).OtherAccount())
		assert.False(t, (&LocalConfigError{Cause: configstorage.ErrPermissions}).OtherAccount())
		require.ErrorIs(t, configstorage.ErrOtherOwner, configstorage.ErrPermissions)
	})
	t.Run("default folder that nobody named", func(t *testing.T) {
		// The default folder follows from where the test binary is, so the search runs
		// here as ReadLocalConfig starts it when ze.config.dir is not set.
		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "ze.conf"), 0o700))
		search := localConfigSearch{}
		_, found := search.file(dir, "ze.conf")
		assert.False(t, found)
		assert.False(t, failure(t, search.outcome()).Named)
	})
}
