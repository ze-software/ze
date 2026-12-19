//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier

package kernelcap

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: only a readable running configuration proves a built-in option.
// PREVENTS: refusing a working vendor kernel because it hides /proc/config.gz.
func TestBuiltInOptionProbe(t *testing.T) {
	dir := t.TempDir()
	withProcRoot(t, dir)
	const symbol = "CONFIG_IP_MULTIPLE_TABLES"
	require.Equal(t, StateUnknown, probeOption(symbol).State)
	path := filepath.Join(dir, "config.gz")
	writeGzipFile(t, path, "CONFIG_INET=y\n# CONFIG_IP_MULTIPLE_TABLES is not set\n")
	require.Equal(t, StateAbsent, probeOption(symbol).State)
	writeGzipFile(t, path, "CONFIG_IP_MULTIPLE_TABLES=y\n")
	require.Equal(t, StatePresent, probeOption(symbol).State)
}
