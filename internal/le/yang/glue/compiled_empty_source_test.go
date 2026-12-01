// Design: docs/architecture/config/yang-config-design.md -- reject invalid built-in YANG.

package yangglue

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeneratorRefusesEmptyYANGSource(t *testing.T) {
	root := compiledFixture(t)
	write(t, root, compiledHostSource, "// no YANG module here\n")

	report, err := WriteCompiled(root)
	require.ErrorContains(t, err, compiledHostSource+": YANG source declares no module or submodule")
	require.Empty(t, report.Written)
	require.NoFileExists(t, filepath.Join(root, compiledHostGo))
	require.NoFileExists(t, filepath.Join(root, compiledManifestPath))
}
