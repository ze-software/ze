// Design: docs/architecture/config/yang-config-design.md -- generated schema registration and linking.

package all

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// VALIDATES: The process schema exposes every generated module registered by
// the actual daemon composition, with its main and included source records.
// PREVENTS: A selected schema or the source shown by its consumers disappearing
// during linking.
func TestLinkedSchemaHoldsEveryLinkedModule(t *testing.T) {
	linked, err := configyang.DefaultLoader()
	require.NoError(t, err)

	registered := configyang.RegisteredCompiledModules()
	want := make([]string, 0, len(registered))
	for _, declaration := range registered {
		want = append(want, declaration.Name)
		module, found := linked.Module(declaration.Name)
		require.True(t, found, "missing registered module %s", declaration.Name)
		require.Equal(t, declaration.Namespace, module.Namespace, declaration.Name)
		require.True(t, slices.Equal(declaration.Sources, module.Sources),
			"linked source table differs for %s", declaration.Name)

		require.NotEmpty(t, declaration.Sources, declaration.Name)
		main := declaration.Sources[0]
		require.Equal(t, declaration.Name, main.Name)
		require.NotEmpty(t, main.Text, declaration.Name)
		source, found := linked.ModuleSource(declaration.Name)
		require.True(t, found, "no main source for %s", declaration.Name)
		require.True(t, main == source, "linked main source differs for %s", declaration.Name)
	}
	require.Contains(t, want, "ze-types")
	require.Contains(t, want, "ze-extensions")
	require.Contains(t, want, "ze-system-conf")
	slices.Sort(want)

	// The participant module is synthesized by the linker from registered
	// targets and has no generated registration of its own.
	got := slices.DeleteFunc(linked.ModuleNames(), func(name string) bool { return name == "ze-bus-participants" })
	require.Equal(t, want, got)
}

// TestInheritExtensionHasNoUsers verifies that no command node in the live
// merged YANG command tree uses ze:inherit "none", while ze-extensions still
// defines the extension itself.
//
// VALIDATES: ze:inherit "none" has zero active callers across all loaded -cmd modules.
// PREVENTS: Reintroducing uninherited siblings beside an ancestor selector leaf.
func TestInheritExtensionHasNoUsers(t *testing.T) {
	linked, err := configyang.DefaultLoader()
	require.NoError(t, err)

	source, found := linked.ModuleSource("ze-extensions")
	require.True(t, found, "ze-extensions module must be linked")
	require.Contains(t, source.Text, "extension inherit {", "ze:inherit extension must stay defined in ze-extensions.yang")

	tree := configyang.BuildCommandTree(linked)
	visited := 0
	walkCommandNodes(tree, "", func(path string, node *command.Node) {
		visited++
		assert.Equal(t, command.ArgInheritAncestors, node.Inherit,
			"command node %q must not declare ze:inherit \"none\"", path)
	})
	require.Greater(t, visited, 50, "command tree walk must visit the full live command tree")
}

// TestNoActionCommandOwnsLimitOrExtensive verifies that display narrowing pipes
// (`limit`, `extensive`) are never registered on action commands.
//
// VALIDATES: Every action command (request, create, delete, update, clear, send, set)
// owns neither `limit` nor `extensive` in the live pipe-filter registry.
// PREVENTS: Display-only pipe narrowing leaking onto state-mutating action commands.
func TestNoActionCommandOwnsLimitOrExtensive(t *testing.T) {
	linked, err := configyang.DefaultLoader()
	require.NoError(t, err)

	actionVerbs := map[string]bool{
		"request": true,
		"create":  true,
		"delete":  true,
		"update":  true,
		"clear":   true,
		"send":    true,
		"set":     true,
	}

	tree := configyang.BuildCommandTree(linked)
	actionCommands := 0
	walkCommandNodes(tree, "", func(path string, node *command.Node) {
		if node.WireMethod == "" {
			return
		}
		verb, _, _ := strings.Cut(path, " ")
		if !actionVerbs[verb] {
			return
		}
		actionCommands++
		for _, filter := range command.PipeFiltersForCommand(path) {
			assert.NotEqual(t, "limit", filter.Name,
				"action command %q must not declare display pipe `limit`", path)
			assert.NotEqual(t, "extensive", filter.Name,
				"action command %q must not declare display pipe `extensive`", path)
		}
	})
	require.Greater(t, actionCommands, 20, "live tree must contain action commands so this check is not vacuous")
}

// walkCommandNodes traverses a YANG-built command tree. Depth is bounded by the
// static embedded command modules.
func walkCommandNodes(node *command.Node, prefix string, visit func(path string, node *command.Node)) {
	if node == nil {
		return
	}
	for name, child := range node.Children {
		path := name
		if prefix != "" {
			path = prefix + " " + name
		}
		visit(path, child)
		walkCommandNodes(child, path, visit)
	}
}
