// Design: docs/architecture/resolve.md -- the search for the client's own ze.conf
// Related: local_config.go -- ReadLocalConfig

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

// TestReadLocalConfig looks for ze.conf where each case puts it.
//
// VALIDATES: the search answers the path and the text it found, ErrNoLocalConfig
// when no place holds one, and the place and the cause when one could not be
// read. A place that cannot be read does not hide a later one that can.
// PREVENTS: a caller that cannot tell "the operator set nothing" from "Ze could
// not look".
func TestReadLocalConfig(t *testing.T) {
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
	explicit := func(t *testing.T, path string) {
		t.Helper()
		t.Setenv("ze.config.file", path)
		env.ResetCache()
	}

	t.Run("in the configuration folder", func(t *testing.T) {
		path := writeTestZeConf(t, setup(t), "ze.conf", text)
		local, err := ReadLocalConfig(nil)
		require.NoError(t, err)
		assert.Equal(t, LocalConfig{Path: path, Data: []byte(text)}, local)
	})
	t.Run("named file", func(t *testing.T) {
		dir := setup(t)
		writeTestZeConf(t, dir, "ze.conf", "system { host other; }\n")
		path := writeTestZeConf(t, t.TempDir(), "laptop.conf", text)
		explicit(t, path)
		local, err := ReadLocalConfig(nil)
		require.NoError(t, err)
		assert.Equal(t, LocalConfig{Path: path, Data: []byte(text)}, local)
	})
	t.Run("none", func(t *testing.T) {
		setup(t)
		_, err := ReadLocalConfig(nil)
		require.ErrorIs(t, err, ErrNoLocalConfig)
	})
	t.Run("no configuration folder", func(t *testing.T) {
		t.Setenv("ze.config.dir", filepath.Join(setup(t), "absent"))
		env.ResetCache()
		_, err := ReadLocalConfig(nil)
		require.ErrorIs(t, err, ErrNoLocalConfig)
	})
	t.Run("named file that does not exist", func(t *testing.T) {
		explicit(t, filepath.Join(setup(t), "laptop.conf"))
		_, err := ReadLocalConfig(nil)
		require.ErrorIs(t, err, ErrNoLocalConfig)
	})
	t.Run("cannot be read", func(t *testing.T) {
		// A folder in its place fails the read for root too.
		path := filepath.Join(setup(t), "ze.conf")
		require.NoError(t, os.Mkdir(path, 0o700))
		_, err := ReadLocalConfig(nil)
		var unreadable *LocalConfigError
		require.ErrorAs(t, err, &unreadable)
		assert.Equal(t, path, unreadable.Path)
		require.ErrorIs(t, err, unreadable.Cause)

		explicit(t, path)
		_, err = ReadLocalConfig(nil)
		require.ErrorAs(t, err, &unreadable)
		assert.Equal(t, path, unreadable.Path)
	})
	t.Run("unusable store beside a readable file", func(t *testing.T) {
		dir := setup(t)
		path := writeTestZeConf(t, dir, "ze.conf", text)
		// A file where the store keeps its folder is no store.
		writeTestZeConf(t, dir, configstorage.TreeName, "not a store")
		local, err := ReadLocalConfig(nil)
		require.NoError(t, err)
		assert.Equal(t, path, local.Path)

		require.NoError(t, os.Remove(path))
		_, err = ReadLocalConfig(nil)
		var unreadable *LocalConfigError
		require.ErrorAs(t, err, &unreadable)
		assert.Equal(t, dir, unreadable.Path)
	})
}
