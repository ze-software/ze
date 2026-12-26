// Design: docs/architecture/api/process-protocol.md -- the graph that orders the start and the stop
// Related: startup.go -- selectedPluginGraph, which makes the nodes from the selected configs
// Related: ../registry/plugin_graph.go -- PluginGraph, which resolves the edges of the nodes

package server

import (
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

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
