// Design: docs/architecture/plugin/plugin-system.md -- a declared config path that crosses the list of network instances
// Related: declared_root.go -- DeclaredRootPaths and instanceView, the producers these tests drive
// Related: graph.go -- addPluginRegistryEdges

package config

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: the graph of a config has a section for the block of each network
// instance, inside "network", with an edge from its owner, and no section with
// the declared text. The paths a tree holds for a root are the same ones.
// PREVENTS: a graph whose edge ends at "section/network/instance/*/static",
// which is no part of the config.
// MUTATION: remove the crossesList branch from addPluginRegistryEdges and the
// declared text is back. Drop the addEdge of EdgeContains there and red is alone.
func TestNestedRootInConfigTools(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	registry.Reset()
	require.NoError(t, registry.Register(registry.Registration{
		Name: "static-like", Description: "test plugin", ConfigRoots: []string{"static", instanceStaticRoot},
		RunEngine: func(net.Conn) int { return 0 }, CLIHandler: func([]string) int { return 0 },
	}))
	tree := instanceTree(map[string]any{
		"red":   map[string]any{"table": "1001", "static": map[string]any{"route": "a"}},
		"blue":  map[string]any{"table": "1002", "static": map[string]any{"route": "b"}},
		"empty": map[string]any{"table": "1003"},
	})
	red, blue := "network/instance/red/static", "network/instance/blue/static"
	require.Equal(t, []string{blue, red}, DeclaredRootPaths(tree, instanceStaticRoot))
	require.Empty(t, DeclaredRootPaths(tree, "static"))
	require.Equal(t, []string{"network"}, DeclaredRootPaths(tree, "network"))

	parsed, err := TreeFromPluginMap(tree)
	require.NoError(t, err)
	graph := BuildGraph(parsed, graphTestSchema(t))
	for _, path := range []string{red, blue} {
		require.NotNil(t, findNode(graph, "section/"+path))
		require.True(t, hasEdge(graph, "plugin/static-like", "section/"+path, EdgeConfigRoot))
		require.True(t, hasEdge(graph, "section/network", "section/"+path, EdgeContains))
	}
	require.False(t, hasEdge(graph, "plugin/static-like", "section/"+instanceStaticRoot, EdgeConfigRoot))
	require.Nil(t, findNode(graph, "section/network/instance/empty/static"))
}

// VALIDATES: the references of the block of one instance are resolved against a
// tree with that instance alone, and with every other section, and the tree of
// the caller keeps both instances.
// PREVENTS: the section of red with the resolved values of blue.
// MUTATION: return visible from instanceView and blue is in the view of red.
// Write into network in place of its clone and the last check fails.
func TestInstanceViewHasOneInstance(t *testing.T) {
	tree := instanceTree(map[string]any{
		"red":  map[string]any{"table": "1001", "static": map[string]any{"route": "a"}},
		"blue": map[string]any{"table": "1002", "static": map[string]any{"route": "b"}},
	})
	tree["policy"] = map[string]any{"group": "g"}
	entries, err := DeclaredRootEntries(nil, tree, []string{"policy", instanceStaticRoot})
	require.NoError(t, err)
	require.Len(t, entries, 3)

	view, err := entries[2].instanceView(tree)
	require.NoError(t, err)
	require.Equal(t, "red", entries[2].NetworkInstance)
	require.Equal(t, []string{"network/instance/red/static"}, DeclaredRootPaths(view, instanceStaticRoot))
	require.Equal(t, tree["policy"], view["policy"])
	whole, err := entries[0].instanceView(tree)
	require.NoError(t, err)
	require.Len(t, DeclaredRootPaths(whole, instanceStaticRoot), 2)
	require.Len(t, DeclaredRootPaths(tree, instanceStaticRoot), 2)
}
