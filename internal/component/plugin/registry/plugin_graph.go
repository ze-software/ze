// Design: docs/architecture/api/process-protocol.md -- the graph that orders the start and the stop
// Related: registry.go -- StartupDepsOf, which gives the edges, and TopologicalGraphTiers, which orders the graph

package registry

import "slices"

// GraphNode is one selected process, as PluginGraph reads it.
type GraphNode struct {
	// Name is the unique configured process name of this endpoint.
	Name string
	// Implementation is the name that a registration edge uses for this
	// process: its registration, or its label when it has none.
	Implementation string
	// Edges is nil for a process with no compiled registration, which declares
	// its edges itself at Stage 1.
	Edges *StartupDeps
}

// PluginGraph resolves the registration edges of nodes (Dependencies,
// OptionalDependencies, and StartAfter) to every selected process whose
// Implementation matches the dependency name. An edge to an implementation
// with no selected process produces no edge. Duplicate edges to the same
// target are collapsed so Kahn's in-degree count stays exact. The input slice
// is not mutated. Safe for concurrent use.
func PluginGraph(nodes []GraphNode) map[string][]string {
	graph := make(map[string][]string, len(nodes))
	rows := make(map[string]*StartupDeps, len(nodes))
	implementers := make(map[string][]string, len(nodes))
	for i := range nodes {
		node := &nodes[i]
		graph[node.Name] = nil
		if node.Edges != nil {
			rows[node.Name] = node.Edges
		}
		implementers[node.Implementation] = append(implementers[node.Implementation], node.Name)
	}
	for source, deps := range rows {
		for _, edges := range [3][]string{deps.Dependencies, deps.OptionalDependencies, deps.StartAfter} {
			for _, dependency := range edges {
				for _, target := range implementers[dependency] {
					if !slices.Contains(graph[source], target) {
						graph[source] = append(graph[source], target)
					}
				}
			}
		}
	}
	return graph
}
