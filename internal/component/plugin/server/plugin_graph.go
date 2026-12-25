// Design: docs/architecture/api/process-protocol.md -- the graph that orders the start and the stop
// Related: startup.go -- selectedPluginGraph, which makes the nodes from the selected configs

package server

import (
	"slices"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// graphNode is one selected process, as the graph of the start and of the stop
// reads it.
type graphNode struct {
	key instancekey.Key
	// implementation is the name that a registration edge uses for this
	// process: its registration, or its label when it has none.
	implementation string
	// edges is nil for a process with no compiled registration, which declares
	// its edges itself at Stage 1.
	edges *registry.StartupDeps
	// perInstance says that the plugin runs once for each network instance. The
	// default instance then has a copy, and it serves no other instance.
	perInstance bool
}

// serves reports whether target is the process that a plugin in scope waits
// for. A plugin that runs once for each instance serves its own instance only.
// A plugin with one shared process serves every instance.
func (target *graphNode) serves(scope instancekey.Scope) bool {
	if !target.perInstance {
		return true
	}
	return target.key.Scope() == scope
}

// runsPerInstance reports whether the plugin with this registration name runs
// once for each network instance that uses it. It is the one place that answers
// this question: the graph and each lookup of a dependency ask it.
//
// Nothing records the statement of a plugin before Phase 9 of
// plan/post-release/features/spec-vrf-4e-1-plugin-by-instance.md, so every
// plugin has one process, in the default instance.
func runsPerInstance(_ string) bool { return false }

// servingKey is the key of the process of the plugin name that serves scope. A
// plugin that runs once for each network instance (perInstance) serves scope
// with the copy of scope, and the default copy never stands in for it. Any
// other plugin has one process, in the default instance, for every instance.
func servingKey(scope instancekey.Scope, name string, perInstance func(string) bool) instancekey.Key {
	if perInstance(name) {
		return plugin.KeyIn(scope, name)
	}
	return plugin.DefaultKey(name)
}

// pluginGraph resolves the registration edges of nodes to the processes that
// serve the instance of each source. An edge to a plugin that runs once for
// each instance, and has no copy in the instance of the source, is no edge: the
// copy of the default instance never stands in for the missing one. A shared
// source is in the default instance, so it waits for the default copy only.
func pluginGraph(nodes []graphNode) map[instancekey.Key][]instancekey.Key {
	graph := make(map[instancekey.Key][]instancekey.Key, len(nodes))
	rows := make(map[instancekey.Key]*registry.StartupDeps, len(nodes))
	implementers := make(map[string][]*graphNode, len(nodes))
	for i := range nodes {
		node := &nodes[i]
		graph[node.key] = nil
		if node.edges != nil {
			rows[node.key] = node.edges
		}
		implementers[node.implementation] = append(implementers[node.implementation], node)
	}
	for source, deps := range rows {
		for _, edges := range [3][]string{deps.Dependencies, deps.OptionalDependencies, deps.StartAfter} {
			for _, dependency := range edges {
				for _, target := range implementers[dependency] {
					if !target.serves(source.Scope()) {
						continue
					}
					if !slices.Contains(graph[source], target.key) {
						graph[source] = append(graph[source], target.key)
					}
				}
			}
		}
	}
	return graph
}

// pluginTiers orders graph, the plugins of one tier by instance and by name
// (instancekey.Key.Compare). Inside one instance that is the order of the names.
func pluginTiers(graph map[instancekey.Key][]instancekey.Key) ([][]instancekey.Key, error) {
	return registry.GraphTiers(graph, instancekey.Key.Compare)
}

// keysOfConfigs answers the key of each config, in order.
func keysOfConfigs(configs []plugin.PluginConfig) []instancekey.Key {
	keys := make([]instancekey.Key, 0, len(configs))
	for i := range configs {
		keys = append(keys, plugin.ConfigKey(&configs[i]))
	}
	return keys
}

// keyNames answers the name of each key, in order, for a line that a person
// reads.
func keyNames(keys []instancekey.Key) []string {
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		names = append(names, key.Name())
	}
	return names
}

// tierNames is keyNames for each tier.
func tierNames(tiers [][]instancekey.Key) [][]string {
	names := make([][]string, 0, len(tiers))
	for _, tier := range tiers {
		names = append(names, keyNames(tier))
	}
	return names
}
