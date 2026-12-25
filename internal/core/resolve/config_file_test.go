// Design: docs/architecture/config/environment.md -- ze.config.file and --config-file precedence

package resolve

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: AC-6 -- DefaultConfig honors --config-file (CLI) over
// ze.config.file (OS env) over store meta/instance/name over ze.conf; relative
// paths resolve inside StoreDir("") / DefaultConfigDir() and absolute paths
// are used as written.
// PREVENTS: ze.config.file being ignored in favor of meta/instance/name or
// OS env beating --config-file.
func TestDefaultConfigFileEnvAndCLIOverride(t *testing.T) {
	store := fakeStore{
		data: map[string][]byte{
			zefs.KeyInstanceName.Pattern: []byte("edge-01\n"),
		},
	}

	dir := t.TempDir()
	t.Cleanup(func() {
		env.ClearCLI()
		env.ResetCache()
	})

	t.Setenv("ZE_CONFIG_DIR", dir)
	t.Setenv("ZE_CONFIG_FILE", "custom.conf")
	env.ClearCLI()
	env.ResetCache()

	// OS env relative path resolves inside DefaultConfigDir().
	got, err := DefaultConfig(store)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "custom.conf"), got)

	// CLI relative path overrides OS env.
	env.SetCLI(paths.ConfigFileKey, "cli.conf")
	got, err = DefaultConfig(store)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "cli.conf"), got)

	// CLI absolute path is used as written regardless of ze.config.dir.
	absPath := filepath.Join(t.TempDir(), "edge.conf")
	env.SetCLI(paths.ConfigFileKey, absPath)
	got, err = DefaultConfig(store)
	require.NoError(t, err)
	assert.Equal(t, absPath, got)

	// Clearing CLI falls back to OS env.
	env.ClearCLI()
	got, err = DefaultConfig(store)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "custom.conf"), got)

	// Unsetting OS env falls back to meta/instance/name, then ze.conf.
	t.Setenv("ZE_CONFIG_FILE", "")
	env.ResetCache()
	got, err = DefaultConfig(store)
	require.NoError(t, err)
	assert.Equal(t, "edge-01.conf", got)

	got, err = DefaultConfig(nil)
	require.NoError(t, err)
	assert.Equal(t, DefaultConfigName, got)
}
