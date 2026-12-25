// Design: docs/architecture/api/process-protocol.md -- Stage 1 ordering declarations refuse dependency cycles
// Related: startup.go -- onRegistration runs refuseStage1DependencyCycle under startupRegistrationMu
// Related: stage1_checks.go -- the Stage 1 table's inline dependencies entry
// Related: ../../bgp/server/events.go -- sortByReverseDependencyTier resolves the same graph for state delivery

package server

import (
	"slices"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// externalStage1NodePrefix namespaces foreign external programs away from
// compiled registry names so an external program never shares a graph node
// with a same-named compiled-in plugin.
const externalStage1NodePrefix = "external "

// selectedEdgeGraph holds the selected plugins' ordering edges for one Stage 1
// cycle check. Compiled-in plugins are keyed by their registration identity;
// foreign external programs are keyed under externalStage1NodePrefix plus
// their endpoint name.
type selectedEdgeGraph struct {
	declared    map[string][3][]string // nodeID -> [dependencies, optional-dependencies, start-after]
	implements  map[string][]string    // target name (endpoint, alias, or registration name) -> nodeIDs
	displayName map[string]string      // nodeID -> operator-facing plugin name
}

type declaredEdgeList struct {
	kind  string
	names []string
}

func newSelectedEdgeGraph() *selectedEdgeGraph {
	return &selectedEdgeGraph{
		declared:    make(map[string][3][]string),
		implements:  make(map[string][]string),
		displayName: make(map[string]string),
	}
}

func (g *selectedEdgeGraph) addCompiled(regName string) {
	if regName == "" {
		return
	}
	if _, exists := g.declared[regName]; exists {
		return
	}
	// An unregistered name orders by no compiled edge.
	edges, _ := registry.StartOrderEdges(regName)
	g.declared[regName] = edges
	g.displayName[regName] = regName
}

func (g *selectedEdgeGraph) addImplementor(alias, nodeID string) {
	if alias == "" {
		return
	}
	if slices.Contains(g.implements[alias], nodeID) {
		return
	}
	g.implements[alias] = append(g.implements[alias], nodeID)
}

func (g *selectedEdgeGraph) addExternal(procName string, reg *plugin.PluginRegistration) {
	if procName == "" {
		return
	}
	nodeID := externalStage1NodePrefix + procName
	g.displayName[nodeID] = procName
	g.addImplementor(procName, nodeID)
	if reg != nil {
		if reg.Name != "" {
			g.addImplementor(reg.Name, nodeID)
		}
		g.declared[nodeID] = [3][]string{
			slices.Clone(reg.Dependencies),
			slices.Clone(reg.OptionalDependencies),
			slices.Clone(reg.StartAfter),
		}
		return
	}
	if _, exists := g.declared[nodeID]; !exists {
		g.declared[nodeID] = [3][]string{}
	}
}

func (g *selectedEdgeGraph) addConfig(cfg plugin.PluginConfig, lookup func(string) *plugin.PluginRegistration) {
	if cfg.IsCompiled() {
		id := cfg.CompiledIdentity()
		g.addCompiled(id)
		if cfg.Name != "" && cfg.Name != id {
			g.addImplementor(cfg.Name, id)
		}
		return
	}
	var accepted *plugin.PluginRegistration
	if lookup != nil {
		accepted = lookup(cfg.Name)
	}
	g.addExternal(cfg.Name, accepted)
}

// resolve builds the adjacency map passed to registry.TopologicalGraphTiers.
// An edge targeting a plugin that is not selected resolves to nothing and is
// left out, matching TopologicalGraphTiers' inert-target rule.
func (g *selectedEdgeGraph) resolve() map[string][]string {
	deps := make(map[string][]string, len(g.declared))
	for nodeID, edges := range g.declared {
		deps[nodeID] = nil
		for _, list := range edges {
			for _, dep := range list {
				targets := g.resolveTargets(nodeID, dep)
				for _, target := range targets {
					if !slices.Contains(deps[nodeID], target) {
						deps[nodeID] = append(deps[nodeID], target)
					}
				}
			}
		}
	}
	return deps
}

func (g *selectedEdgeGraph) resolveTargets(sourceNode, dep string) []string {
	var targets []string
	_, matchedCompiled := g.declared[dep]
	if matchedCompiled {
		targets = append(targets, dep)
	}
	for _, target := range g.implements[dep] {
		if _, selected := g.declared[target]; !selected {
			continue
		}
		if target == sourceNode && matchedCompiled {
			// A foreign external named after a compiled plugin targeting that
			// compiled name depends on the compiled plugin, not on itself.
			continue
		}
		targets = append(targets, target)
	}
	return targets
}

// hasOrderingEdges reports whether reg declares any dependency or start-after edge.
func hasOrderingEdges(reg *plugin.PluginRegistration) bool {
	if reg == nil {
		return false
	}
	if len(reg.Dependencies) > 0 {
		return true
	}
	if len(reg.OptionalDependencies) > 0 {
		return true
	}
	return len(reg.StartAfter) > 0
}

// mergeEdges appends declared edges from reg onto base without duplicating names.
func mergeEdges(base [3][]string, reg *plugin.PluginRegistration) [3][]string {
	additions := [3][]string{reg.Dependencies, reg.OptionalDependencies, reg.StartAfter}
	var merged [3][]string
	for i := range base {
		merged[i] = slices.Clone(base[i])
		for _, dep := range additions[i] {
			if !slices.Contains(merged[i], dep) {
				merged[i] = append(merged[i], dep)
			}
		}
	}
	return merged
}

// refuseStage1DependencyCycle refuses a Stage 1 declaration whose declared
// dependencies, optional-dependencies, or start-after edges close a dependency
// cycle with the plugins selected by this daemon. Edges targeting plugins that
// are not selected are inert and accepted.
//
// Callers MUST hold startupRegistrationMu so concurrent Stage 1 registrations
// in the same tier are serialized against s.registry.
func (s *Server) refuseStage1DependencyCycle(proc *process.Process, candidate *plugin.PluginRegistration) error {
	if !hasOrderingEdges(candidate) {
		return nil
	}

	var lookup func(string) *plugin.PluginRegistration
	if s.registry != nil {
		lookup = s.registry.LookupRegistration
	}

	graph := newSelectedEdgeGraph()
	if s.config != nil {
		for _, cfg := range s.config.Plugins {
			graph.addConfig(cfg, lookup)
		}
	}
	// Every loaded copy of a plugin adds the same registration edges.
	s.loadedPluginsMu.Lock()
	for key := range s.loadedPlugins {
		if registry.Has(key.Name()) {
			graph.addCompiled(key.Name())
		}
	}
	s.loadedPluginsMu.Unlock()
	if pm := s.procManager.Load(); pm != nil {
		for _, p := range pm.AllProcesses() {
			if p != nil {
				graph.addConfig(p.Config(), lookup)
			}
		}
	}

	cfg := proc.Config()
	var selfID string
	if cfg.IsCompiled() {
		selfID = cfg.CompiledIdentity()
		graph.addCompiled(selfID)
		if cfg.Name != "" && cfg.Name != selfID {
			graph.addImplementor(cfg.Name, selfID)
		}
		graph.declared[selfID] = mergeEdges(graph.declared[selfID], candidate)
	} else {
		selfID = externalStage1NodePrefix + cfg.Name
		graph.addExternal(cfg.Name, candidate)
	}

	deps := graph.resolve()
	if _, err := registry.TopologicalGraphTiers(deps); err == nil {
		return nil
	}

	// Identify the exact declared edge of candidate that closes a cycle back to
	// selfID so the operator error names both plugins, the edge, and the fix.
	edgeLists := [3]declaredEdgeList{
		{kind: "dependencies", names: candidate.Dependencies},
		{kind: "optional-dependencies", names: candidate.OptionalDependencies},
		{kind: "start-after", names: candidate.StartAfter},
	}
	for _, list := range edgeLists {
		for _, dep := range list.names {
			targets := graph.resolveTargets(selfID, dep)
			for _, target := range targets {
				if !pathReaches(deps, target, selfID) {
					continue
				}
				otherName := graph.displayName[target]
				if otherName == "" {
					otherName = dep
				}
				return stage1DependencyCycleError(cfg.Name, otherName, list.kind, dep)
			}
		}
	}
	return stage1DependencyCycleError(cfg.Name, cfg.Name, "dependencies", cfg.Name)
}

// pathReaches reports whether goal is reachable from start in deps using a
// visited-bounded breadth-first walk (at most len(deps) nodes visited).
func pathReaches(deps map[string][]string, start, goal string) bool {
	if start == goal {
		return true
	}
	visited := make(map[string]bool, len(deps))
	visited[start] = true
	queue := []string{start}
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		for _, next := range deps[curr] {
			if next == goal {
				return true
			}
			if visited[next] {
				continue
			}
			visited[next] = true
			queue = append(queue, next)
		}
	}
	return false
}

// stage1DependencyCycleError builds the operator error for a Stage 1
// declaration that closes a dependency cycle, wrapping
// registry.ErrCircularDependency so errors.Is matches the error class.
func stage1DependencyCycleError(pluginName, otherPlugin, edgeKind, edgeTarget string) *opererr.Error {
	var what textbuf.Buffer
	what.Str(`plugin "`).Str(pluginName).Str(`" declares `).Str(edgeKind).
		Str(` "`).Str(edgeTarget).Str(`", which closes a dependency cycle with "`).
		Str(otherPlugin).Byte('"')

	var why textbuf.Buffer
	why.Str(`ze cannot deliver startup and peer-state events in dependency order when "`).
		Str(pluginName).Str(`" and "`).Str(otherPlugin).
		Str(`" depend on each other in a cycle, so ze refuses to start "`).
		Str(pluginName).Byte('"')

	var fix textbuf.Buffer
	fix.Str(`remove "`).Str(edgeTarget).Str(`" from "`).Str(pluginName).
		Str(`"'s `).Str(edgeKind).Str(` declaration, then restart ze`)

	return opererr.Wrap(registry.ErrCircularDependency, what.String(), why.String(), fix.String())
}
