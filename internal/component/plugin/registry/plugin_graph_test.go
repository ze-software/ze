// Design: docs/architecture/api/process-protocol.md -- single-name plugin startup and stop graph ordering
// Related: plugin_graph.go -- PluginGraph, GraphNode
// Related: registry.go -- TopologicalGraphTiers, ErrCircularDependency

package registry

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPluginGraphSingleNameOrdering verifies that PluginGraph resolves
// Dependencies, OptionalDependencies, and StartAfter across aliased
// implementations by single plugin name, collapses duplicate edges, ignores
// unselected targets and nil Edges, and surfaces dependency cycles through
// TopologicalGraphTiers.
//
// VALIDATES: spec-vrf-4e-0 AC-1 -- single-name PluginGraph orders startup and
// rollback tiers deterministically without composite instance keys.
// PREVENTS: broken alias resolution, duplicate-edge in-degree stalls, or
// missed dependency cycles after removing per-instance graph nodes.
func TestPluginGraphSingleNameOrdering(t *testing.T) {
	t.Parallel()

	const implRIB = "bgp-rib"

	t.Run("aliased implementations and all three edge kinds", func(t *testing.T) {
		t.Parallel()

		nodes := []GraphNode{
			{Name: "external-tool", Implementation: "external-tool", Edges: nil},
			{Name: "rib-b", Implementation: implRIB, Edges: &StartupDeps{}},
			{Name: "rib-a", Implementation: implRIB, Edges: &StartupDeps{}},
			{
				Name:           "mid",
				Implementation: "mid",
				Edges: &StartupDeps{
					OptionalDependencies: []string{implRIB, "not-selected"},
				},
			},
			{
				Name:           "top",
				Implementation: "top",
				Edges: &StartupDeps{
					Dependencies: []string{implRIB},
					StartAfter:   []string{"mid", implRIB},
				},
			},
		}

		graph := PluginGraph(nodes)
		assert.Len(t, graph, 5)
		assert.Empty(t, graph["external-tool"])
		assert.Empty(t, graph["rib-a"])
		assert.Empty(t, graph["rib-b"])
		assert.ElementsMatch(t, []string{"rib-a", "rib-b"}, graph["mid"])
		// Duplicate implRIB edges across Dependencies and StartAfter collapse to one entry per implementer.
		assert.ElementsMatch(t, []string{"rib-a", "rib-b", "mid"}, graph["top"])

		tiers, err := TopologicalGraphTiers(graph)
		require.NoError(t, err)
		assert.Equal(t, [][]string{
			{"external-tool", "rib-a", "rib-b"},
			{"mid"},
			{"top"},
		}, tiers)
	})

	t.Run("cycle detection", func(t *testing.T) {
		t.Parallel()

		nodes := []GraphNode{
			{
				Name:           "cycle-a",
				Implementation: "impl-a",
				Edges:          &StartupDeps{Dependencies: []string{"impl-b"}},
			},
			{
				Name:           "cycle-b",
				Implementation: "impl-b",
				Edges:          &StartupDeps{StartAfter: []string{"impl-a"}},
			},
		}

		graph := PluginGraph(nodes)
		tiers, err := TopologicalGraphTiers(graph)
		require.ErrorIs(t, err, ErrCircularDependency)
		assert.Nil(t, tiers)
	})
}
