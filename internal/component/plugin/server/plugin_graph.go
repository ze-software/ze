// Design: docs/architecture/api/process-protocol.md -- the graph that orders the start and the stop
// Related: startup.go -- selectedPluginGraph, which makes the nodes from the selected configs
// Related: reload_tx.go -- buildTxInputsWithDeferred, which describes each participant of a commit
// Related: ../registry/plugin_graph.go -- PluginGraph, which resolves the edges of the nodes

package server

import (
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// runsPerInstance reports whether the plugin with this registration name runs
// once for each network instance that uses it. It is the one place that answers
// this question: the graph and each lookup of a dependency ask it.
//
// Nothing records the statement of a plugin before Phase 9 of
// plan/post-release/features/spec-vrf-4e-1-plugin-by-instance.md, so every
// plugin has one process, in the default instance.
func runsPerInstance(_ string) bool { return false }

// implementationOf answers the registration that the plugin of cfg runs, which
// the edges of another registration name, and the edges it declares. A plugin
// with no compiled registration is its own label, and its edges are nil. A
// foreign external program is such a plugin, even beside a compiled-in plugin
// of the same name.
func implementationOf(cfg *plugin.PluginConfig) (string, *registry.StartupDeps) {
	if !cfg.IsCompiled() {
		return cfg.Name, nil
	}
	deps, ok := registry.StartupDepsOf(cfg.CompiledIdentity())
	if !ok {
		return cfg.Name, nil
	}
	return deps.Name, &deps
}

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
