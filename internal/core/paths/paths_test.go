package paths_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/paths"
)

// VALIDATES: binary in standard system dirs resolves to /etc/ze.
// PREVENTS: wrong config dir for system-installed binaries.
func TestConfigDir_SystemBinaries(t *testing.T) {
	systemDirs := []string{
		"/bin",
		"/sbin",
		"/usr/bin",
		"/usr/sbin",
		"/usr/local/bin",
		"/usr/local/sbin",
	}
	for _, dir := range systemDirs {
		t.Run(dir, func(t *testing.T) {
			assert.Equal(t, "/etc/ze", paths.ConfigDirFromBinary(dir+"/ze"))
		})
	}
}

// VALIDATES: binary in ./bin resolves to ./etc/ze (relative).
// PREVENTS: wrong config dir for development/local builds.
func TestConfigDir_LocalBin(t *testing.T) {
	assert.Equal(t, "etc/ze", paths.ConfigDirFromBinary("bin/ze"))
	assert.Equal(t, "etc/ze", paths.ConfigDirFromBinary("./bin/ze"))
}

// VALIDATES: binary in /opt/<app>/bin resolves to /opt/<app>/etc/ze.
// PREVENTS: wrong config dir for /opt-style installs.
func TestConfigDir_OptPrefix(t *testing.T) {
	assert.Equal(t, "/opt/myapp/etc/ze", paths.ConfigDirFromBinary("/opt/myapp/bin/ze"))
	assert.Equal(t, "/opt/ze/etc/ze", paths.ConfigDirFromBinary("/opt/ze/bin/ze"))
}

// VALIDATES: binary in arbitrary prefix/<bin-like>/ze resolves relative to prefix.
// PREVENTS: only /opt handled, other prefixes ignored.
func TestConfigDir_ArbitraryPrefix(t *testing.T) {
	assert.Equal(t, "/home/user/app/etc/ze", paths.ConfigDirFromBinary("/home/user/app/bin/ze"))
	assert.Equal(t, "/srv/ze/etc/ze", paths.ConfigDirFromBinary("/srv/ze/sbin/ze"))
}

// VALIDATES: binary in gokrazy /user dir resolves to /perm/ze.
// PREVENTS: "cannot determine database location" on gokrazy appliances.
func TestConfigDir_Gokrazy(t *testing.T) {
	assert.Equal(t, "/perm/ze", paths.ConfigDirFromBinary("/user/ze"))
}

// VALIDATES: binary in unknown directory returns empty string.
// PREVENTS: guessing a config dir for unrecognized layouts.
func TestConfigDir_UnknownLocation(t *testing.T) {
	assert.Equal(t, "", paths.ConfigDirFromBinary("/tmp/ze"))
	assert.Equal(t, "", paths.ConfigDirFromBinary("/ze"))
	assert.Equal(t, "", paths.ConfigDirFromBinary("ze"))
}

// setConfigDirEnv sets ze.config.dir for the duration of the test.
func setConfigDirEnv(t *testing.T, value string) {
	t.Helper()
	orig := env.Get("ze.config.dir")
	t.Cleanup(func() { _ = env.Set("ze.config.dir", orig) })
	require.NoError(t, env.Set("ze.config.dir", value))
}

// VALIDATES: ze.config.dir overrides binary-relative resolution.
// PREVENTS: `ze data check` opening <prefix>/etc/ze/database while `ze init`
// writes $ZE_CONFIG_DIR/database. The override is registered in this package
// but DefaultConfigDir never read it, so `ze data` resolved a store nobody wrote.
func TestDefaultConfigDir_EnvOverride(t *testing.T) {
	setConfigDirEnv(t, "/custom/config")
	assert.Equal(t, "/custom/config", paths.DefaultConfigDir())
}

// VALIDATES: an unset ze.config.dir still falls back to the binary location.
// PREVENTS: the env override breaking system-installed and gokrazy layouts.
func TestDefaultConfigDir_EnvUnsetFallsBackToBinary(t *testing.T) {
	setConfigDirEnv(t, "")

	exe, err := os.Executable()
	require.NoError(t, err)
	resolved, err := filepath.EvalSymlinks(exe)
	require.NoError(t, err)

	assert.Equal(t, paths.ConfigDirFromBinary(resolved), paths.DefaultConfigDir())
}

// TestDataDirFromBinary proves each row of the data directory table: the
// data directory sits beside the config directory of the same binary, under
// var/lib/ze, and an unknown layout answers "" so the caller must name one.
//
// Method: the table's binary locations, against the directory each answers.
func TestDataDirFromBinary(t *testing.T) {
	rows := []struct {
		binary string
		want   string
	}{
		{"/user/ze", "/perm/var/lib/ze"},
		{"/usr/bin/ze", "/var/lib/ze"},
		{"/bin/ze", "/var/lib/ze"},
		{"/usr/local/sbin/ze", "/var/lib/ze"},
		{"/opt/myapp/bin/ze", "/opt/myapp/var/lib/ze"},
		{"bin/ze", "var/lib/ze"},
		{"./bin/ze", "var/lib/ze"},
		{"/tmp/ze", ""},
		{"ze", ""},
	}
	for _, row := range rows {
		t.Run(row.binary, func(t *testing.T) {
			assert.Equal(t, row.want, paths.DataDirFromBinary(row.binary))
		})
	}
}

// TestDefaultDataDirHonorsOverride proves ze.data.dir wins over the binary's
// location, as ze.config.dir does for the config directory.
func TestDefaultDataDirHonorsOverride(t *testing.T) {
	orig := env.Get("ze.data.dir")
	t.Cleanup(func() { _ = env.Set("ze.data.dir", orig) })
	require.NoError(t, env.Set("ze.data.dir", "/custom/data"))
	assert.Equal(t, "/custom/data", paths.DefaultDataDir())
}

// VALIDATES: spec-release-build AC-45. A ze binary sitting inside a versioned
// install directory (<prefix>/lib/ze/<release>/ze) resolves the same config and
// data directories as a launcher at <prefix>/bin/ze, while invalid release
// directory names remain unclassified.
// PREVENTS: config or data directories moving or disappearing once ze runs from
// a version directory instead of <prefix>/bin/ze.
func TestClassifyBinaryVersionDirectory(t *testing.T) {
	rows := []struct {
		binary     string
		wantConfig string
		wantData   string
	}{
		{
			binary:     "/usr/lib/ze/26.11.28/ze",
			wantConfig: "/etc/ze",
			wantData:   "/var/lib/ze",
		},
		{
			binary:     "/usr/local/lib/ze/26.11.28/ze",
			wantConfig: "/etc/ze",
			wantData:   "/var/lib/ze",
		},
		{
			binary:     "/usr/local/lib/ze/26.11.28.1/ze",
			wantConfig: "/etc/ze",
			wantData:   "/var/lib/ze",
		},
		{
			binary:     "/opt/ze/lib/ze/26.11.28/ze",
			wantConfig: "/opt/ze/etc/ze",
			wantData:   "/opt/ze/var/lib/ze",
		},
		{
			binary:     "/lib/ze/26.11.28/ze",
			wantConfig: "/etc/ze",
			wantData:   "/var/lib/ze",
		},
		{
			binary:     "lib/ze/26.11.28/ze",
			wantConfig: "etc/ze",
			wantData:   "var/lib/ze",
		},
		{
			binary:     "/usr/lib/ze/2026.11.28/ze",
			wantConfig: "",
			wantData:   "",
		},
		{
			binary:     "/usr/lib/ze/not-a-release/ze",
			wantConfig: "",
			wantData:   "",
		},
	}

	for _, row := range rows {
		t.Run(row.binary, func(t *testing.T) {
			assert.Equal(t, row.wantConfig, paths.ConfigDirFromBinary(row.binary))
			assert.Equal(t, row.wantData, paths.DataDirFromBinary(row.binary))
		})
	}
}

// VALIDATES: spec-release-build AC-20. A ze binary started from a Homebrew
// Cellar path (either <brew>/Cellar/ze/<ver>/bin/ze or
// <brew>/Cellar/ze/<ver>/lib/ze/<release>/ze) resolves its config directory to
// <brew>/etc/ze and its data directory to <brew>/var/lib/ze rather than inside
// the versioned Cellar keg, while ze.config.dir still overrides DefaultConfigDir.
// PREVENTS: Homebrew upgrades wiping the operator's config stored inside the
// Cellar version directory.
func TestConfigDirFromBinaryHomebrewCellar(t *testing.T) {
	rows := []struct {
		binary     string
		wantConfig string
		wantData   string
	}{
		{
			binary:     "/opt/homebrew/Cellar/ze/26.11.28/bin/ze",
			wantConfig: "/opt/homebrew/etc/ze",
			wantData:   "/opt/homebrew/var/lib/ze",
		},
		{
			binary:     "/opt/homebrew/Cellar/ze/26.11.28/lib/ze/26.11.28/ze",
			wantConfig: "/opt/homebrew/etc/ze",
			wantData:   "/opt/homebrew/var/lib/ze",
		},
		{
			binary:     "/usr/local/Cellar/ze/26.11.28/bin/ze",
			wantConfig: "/usr/local/etc/ze",
			wantData:   "/usr/local/var/lib/ze",
		},
		{
			binary:     "/usr/local/Cellar/ze/26.11.28.1/lib/ze/26.11.28.1/ze",
			wantConfig: "/usr/local/etc/ze",
			wantData:   "/usr/local/var/lib/ze",
		},
		{
			binary:     "/home/linuxbrew/.linuxbrew/Cellar/ze/26.11.28/lib/ze/26.11.28/ze",
			wantConfig: "/home/linuxbrew/.linuxbrew/etc/ze",
			wantData:   "/home/linuxbrew/.linuxbrew/var/lib/ze",
		},
	}

	for _, row := range rows {
		t.Run(row.binary, func(t *testing.T) {
			assert.Equal(t, row.wantConfig, paths.ConfigDirFromBinary(row.binary))
			assert.Equal(t, row.wantData, paths.DataDirFromBinary(row.binary))
		})
	}

	setConfigDirEnv(t, "/custom/brew/override")
	assert.Equal(t, "/custom/brew/override", paths.DefaultConfigDir())
}
