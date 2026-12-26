// Design: docs/architecture/core-design.md -- Section 19 component boundaries for plugin/stage1.
// Related: stage1_checks.go -- pure Stage 1 check table with zero dependency on plugin/server or bgp.

package stage1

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

// TestStage1DoesNotImportPluginServer guards the package boundary established
// by spec-plugin-server-split Phase 3: internal/component/plugin/stage1 MUST
// NOT import internal/component/plugin/server or internal/component/bgp/*.
//
// VALIDATES: AC-3 import-boundary invariant across every Go file in stage1.
// PREVENTS: re-introducing an import cycle between plugin/stage1 and
// plugin/server or coupling offline declaration validation to the BGP subsystem.
func TestStage1DoesNotImportPluginServer(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	require.NoError(t, err)

	fset := token.NewFileSet()
	checked := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, filepath.Join(".", name), nil, parser.ImportsOnly)
		require.NoError(t, parseErr, "parse imports of %s", name)
		checked++
		for _, imp := range file.Imports {
			path, unquoteErr := strconv.Unquote(imp.Path.Value)
			require.NoError(t, unquoteErr, "unquote import in %s", name)
			if path == "github.com/ze-software/ze/internal/component/plugin/server" {
				t.Errorf("%s imports forbidden package %q", name, path)
			}
			if strings.HasPrefix(path, "github.com/ze-software/ze/internal/component/plugin/server/") {
				t.Errorf("%s imports forbidden package %q", name, path)
			}
			if path == "github.com/ze-software/ze/internal/component/bgp" {
				t.Errorf("%s imports forbidden package %q", name, path)
			}
			if strings.HasPrefix(path, "github.com/ze-software/ze/internal/component/bgp/") {
				t.Errorf("%s imports forbidden package %q", name, path)
			}
		}
	}
	require.Positive(t, checked, "expected at least one Go file in package stage1")
}
