// Design: docs/architecture/config/yang-config-design.md -- invalid built-in YANG fails generation.

package compiler_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// TestDefaultLoaderReportsEveryRegisteredFailure exercises the build-time
// entry that now rejects invalid built-in YANG. Keep reading after the
// malformed module so the later module's missing import is reported too.
func TestDefaultLoaderReportsEveryRegisteredFailure(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte(`module example.test/glue

go 1.26
`), 0o600))
	schemaDir := filepath.Join(root, "internal", "plugins", "probe", "yang")
	require.NoError(t, os.MkdirAll(schemaDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(schemaDir, "ze-probe-broken.yang"), []byte(`module ze-probe-broken {
    namespace "urn:ze:probe-broken";
    prefix broken;
    leaf {
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(schemaDir, "ze-probe-late.yang"), []byte(`module ze-probe-late {
    namespace "urn:ze:probe-late";
    prefix late;
    import ze-probe-absent { prefix absent; }
    leaf late { type absent:missing; }
}`), 0o600))

	report, err := yangglue.WriteCompiled(root)
	require.ErrorContains(t, err, "ze-probe-broken.yang")
	require.ErrorContains(t, err, "ze-probe-absent")
	require.Empty(t, report.Written)
	require.NoFileExists(t, filepath.Join(schemaDir, "compiled.go"))
	require.NoFileExists(t, filepath.Join(schemaDir, "register.go"))
	require.NoFileExists(t, filepath.Join(root, "internal", "component", "config", "yang", "compiled-sources.json"))
}
