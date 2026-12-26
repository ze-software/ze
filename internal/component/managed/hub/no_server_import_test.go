// Design: docs/architecture/fleet-config.md -- boundary guard keeping managed/hub free of plugin/server imports.

package hub

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestManagedHubDoesNotImportPluginServer verifies that no Go file in
// internal/component/managed/hub imports internal/component/plugin/server.
//
// VALIDATES: AC-1 -- managed/hub has zero import dependency on plugin/server.
// PREVENTS: managed/hub regressing into a circular or coupled import on plugin/server.
func TestManagedHubDoesNotImportPluginServer(t *testing.T) {
	t.Parallel()

	const forbiddenImport = "github.com/ze-software/ze/internal/component/plugin/server"

	entries, err := os.ReadDir(".")
	require.NoError(t, err)

	fset := token.NewFileSet()
	parsed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, filepath.Join(".", entry.Name()), nil, parser.ImportsOnly)
		require.NoError(t, parseErr, "parse imports of %s", entry.Name())
		parsed++
		for _, imp := range file.Imports {
			path, unquoteErr := strconv.Unquote(imp.Path.Value)
			require.NoError(t, unquoteErr)
			require.NotEqual(t, forbiddenImport, path,
				"%s must not import %s", entry.Name(), forbiddenImport)
		}
	}
	require.Greater(t, parsed, 0, "expected Go files in internal/component/managed/hub")
}
