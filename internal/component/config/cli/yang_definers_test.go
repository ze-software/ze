// Design: docs/architecture/config/yang-config-design.md -- ownership of shared config nodes.
// Related: all_import_test.go -- the generated plugin composition root.

package cli_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// TestCompiledInSetHasOneDefinerPerConfigNode reads the resolved entries
// before schema lowering. The CLI test binary links the
// generated plugin composition root and runs with the same feature tags as
// the daemon.
// VALIDATES: Each registered config root has one declaring module and
// reaches the shipped config schema.
// PREVENTS: Compiled-in YANG modules redefining a config root in silence.
func TestCompiledInSetHasOneDefinerPerConfigNode(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)

	owners := map[string][]string{}
	for _, module := range resolved.ConfModuleNames() {
		root := resolved.ModuleRoot(module)
		require.True(t, root.Valid(), "resolved config module %s has no entry", module)
		for child := range root.Children() {
			name := child.Node().Name
			owners[name] = append(owners[name], module)
		}
	}
	require.NotEmpty(t, owners, "the composition root registered no config nodes")
	for _, name := range slices.Sorted(maps.Keys(owners)) {
		assert.Len(t, owners[name], 1, "config root %q has definers %v", name, owners[name])
	}

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, name := range slices.Sorted(maps.Keys(owners)) {
		_, err := schema.LookupDeclared(name)
		assert.NoError(t, err, "config root %q must reach the shipped schema", name)
	}
}
