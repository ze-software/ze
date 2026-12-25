// Design: docs/architecture/api/process-protocol.md -- the graph that orders the start and the stop
// Related: registry.go -- StartupDepsOf, which gives the edges, and GraphTiers, which orders the graph

package registry

import (
	"slices"

	"github.com/ze-software/ze/internal/core/instancekey"
)

// GraphNode is one selected process, as PluginGraph reads it.
type GraphNode struct {
	Key instancekey.Key
	// Implementation is the name that a registration edge uses for this
	// process: its registration, or its label when it has none.
	Implementation string
	// Edges is nil for a process with no compiled registration, which declares
	// its edges itself at Stage 1.
	Edges *StartupDeps
	// PerInstance says that the plugin runs once for each network instance. The
	// default instance then has a copy, and it serves no other instance.
	PerInstance bool
}

// serves reports whether target is the process that a plugin in scope waits
// for. A plugin that runs once for each instance serves its own instance only.
// A plugin with one shared process serves every instance.
func (target *GraphNode) serves(scope instancekey.Scope) bool {
	if !target.PerInstance {
		return true
	}
	return target.Key.Scope() == scope
}

// PluginGraph resolves the registration edges of nodes to the processes that
// serve the instance of each source. An edge to a plugin that runs once for
// each instance, and has no copy in the instance of the source, is no edge: the
// copy of the default instance never stands in for the missing one. A shared
// source is in the default instance, so it waits for the default copy only. The
// nodes are not changed. Safe for concurrent use.
func PluginGraph(nodes []GraphNode) map[instancekey.Key][]instancekey.Key {
	graph := make(map[instancekey.Key][]instancekey.Key, len(nodes))
	rows := make(map[instancekey.Key]*StartupDeps, len(nodes))
	implementers := make(map[string][]*GraphNode, len(nodes))
	for i := range nodes {
		node := &nodes[i]
		graph[node.Key] = nil
		if node.Edges != nil {
			rows[node.Key] = node.Edges
		}
		implementers[node.Implementation] = append(implementers[node.Implementation], node)
	}
	for source, deps := range rows {
		for _, edges := range [3][]string{deps.Dependencies, deps.OptionalDependencies, deps.StartAfter} {
			for _, dependency := range edges {
				for _, target := range implementers[dependency] {
					if !target.serves(source.Scope()) {
						continue
					}
					if !slices.Contains(graph[source], target.Key) {
						graph[source] = append(graph[source], target.Key)
					}
				}
			}
		}
	}
	return graph
}
