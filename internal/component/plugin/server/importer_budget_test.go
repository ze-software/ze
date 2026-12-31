// Design: docs/architecture/core-design.md -- Section 19 component boundaries for plugin/server.
// Related: ../dispatch/no_server_import_test.go -- dispatch package zero-import guard.

package server

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	pluginServerImportPath  = "github.com/ze-software/ze/internal/component/plugin/server"
	pluginServerBudgetLimit = 35
)

// TestPluginServerExternalImporterBudget guards the AC-4 fan-in budget after
// extracting managed/hub, plugin/busgraph, plugin/stage1, and plugin/dispatch:
// at most 35 production packages outside internal/component/plugin/server,
// internal/component/plugin/all, and internal/le may import plugin/server.
//
// VALIDATES: AC-4 production external importer count stays at or below 35.
// PREVENTS: command-only or offline packages regressing back to importing the
// live plugin/server package instead of plugin/dispatch, plugin/stage1,
// plugin/busgraph, or managed/hub.
func TestPluginServerExternalImporterBudget(t *testing.T) {
	t.Parallel()

	repoRoot := findRepoRootForBudget(t)
	fset := token.NewFileSet()
	importers := make(map[string]bool)
	checked := 0

	err := filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(repoRoot, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if skipBudgetDir(rel, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		if strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		checked++
		file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			return parseErr
		}
		for _, imp := range file.Imports {
			impPath, unquoteErr := strconv.Unquote(imp.Path.Value)
			if unquoteErr != nil {
				return unquoteErr
			}
			if impPath == pluginServerImportPath {
				pkgDir := filepath.ToSlash(filepath.Dir(rel))
				importers[pkgDir] = true
				break
			}
		}
		return nil
	})
	require.NoError(t, err)
	require.Positive(t, checked, "expected production Go files in repository")

	sorted := make([]string, 0, len(importers))
	for pkg := range importers {
		sorted = append(sorted, pkg)
	}
	slices.Sort(sorted)

	if len(sorted) > pluginServerBudgetLimit {
		t.Errorf("production packages importing %s = %d, exceeds AC-4 budget %d:\n  %s",
			pluginServerImportPath, len(sorted), pluginServerBudgetLimit, strings.Join(sorted, "\n  "))
	}
}

func findRepoRootForBudget(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate go.mod above %s", dir)
		}
		dir = parent
	}
}

func skipBudgetDir(rel, name string) bool {
	if name == "testdata" {
		return true
	}
	switch rel {
	case ".git", "tmp", "vendor", "third_party", "cache", "bin", "backups",
		"internal/component/plugin/server",
		"internal/component/plugin/all",
		"internal/le":
		return true
	}
	return false
}
