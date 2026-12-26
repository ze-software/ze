// Design: docs/architecture/api/process-protocol.md -- Stage 1 ordering declarations refuse dependency cycles.
// Related: ../server/stage1_cycle.go -- Server.refuseStage1DependencyCycle drives this pure graph helper.
// Related: stage1_checks.go -- the Stage 1 table's inline dependencies entry.
// Related: ../../bgp/server/events.go -- sortByReverseDependencyTier resolves the same graph for state delivery.

package stage1

import (
	"slices"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ExternalStage1NodePrefix namespaces foreign external programs away from
// compiled registry names so an external program never shares a graph node
// with a same-named compiled-in plugin.
const ExternalStage1NodePrefix = "external "

// SelectedEdgeGraph holds the selected plugins' ordering edges for one Stage 1
// cycle check. Compiled-in plugins are keyed by their registration identity;
// foreign external programs are keyed under ExternalStage1NodePrefix plus
// their endpoint name.
type SelectedEdgeGraph struct {
	declared    map[string][3][]string // nodeID -> [dependencies, optional-dependencies, start-after]
	implements  map[string][]string    // target name (endpoint, alias, or registration name) -> nodeIDs
	displayName map[string]string      // nodeID -> operator-facing plugin name
}

// NewSelectedEdgeGraph returns an empty SelectedEdgeGraph ready for population.
func NewSelectedEdgeGraph() *SelectedEdgeGraph {
	return &SelectedEdgeGraph{
		declared:    make(map[string][3][]string),
		implements:  make(map[string][]string),
		displayName: make(map[string]string),
	}
}

// AddCompiled records a compiled-in plugin node and its static start-order edges.
func (g *SelectedEdgeGraph) AddCompiled(regName string) {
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

// AddImplementor maps an alias or endpoint name to nodeID without duplicates.
func (g *SelectedEdgeGraph) AddImplementor(alias, nodeID string) {
	if alias == "" {
		return
	}
	if slices.Contains(g.implements[alias], nodeID) {
		return
	}
	g.implements[alias] = append(g.implements[alias], nodeID)
}

// AddExternal records a foreign external program node and its declared edges.
func (g *SelectedEdgeGraph) AddExternal(procName string, reg *plugin.PluginRegistration) {
	if procName == "" {
		return
	}
	nodeID := ExternalStage1NodePrefix + procName
	g.displayName[nodeID] = procName
	g.AddImplementor(procName, nodeID)
	if reg != nil {
		if reg.Name != "" {
			g.AddImplementor(reg.Name, nodeID)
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

// AddConfig records either a compiled-in or external plugin configuration entry.
func (g *SelectedEdgeGraph) AddConfig(cfg plugin.PluginConfig, lookup func(string) *plugin.PluginRegistration) {
	if cfg.IsCompiled() {
		id := cfg.CompiledIdentity()
		g.AddCompiled(id)
		if cfg.Name != "" && cfg.Name != id {
			g.AddImplementor(cfg.Name, id)
		}
		return
	}
	var accepted *plugin.PluginRegistration
	if lookup != nil {
		accepted = lookup(cfg.Name)
	}
	g.AddExternal(cfg.Name, accepted)
}

// MergeCandidateEdges merges candidate's ordering edges onto an existing nodeID.
func (g *SelectedEdgeGraph) MergeCandidateEdges(nodeID string, candidate *plugin.PluginRegistration) {
	g.declared[nodeID] = MergeEdges(g.declared[nodeID], candidate)
}

// DisplayName returns the operator-facing plugin name recorded for nodeID.
func (g *SelectedEdgeGraph) DisplayName(nodeID string) string {
	return g.displayName[nodeID]
}

// Resolve builds the adjacency map passed to registry.TopologicalGraphTiers.
// An edge targeting a plugin that is not selected resolves to nothing and is
// left out, matching TopologicalGraphTiers' inert-target rule.
func (g *SelectedEdgeGraph) Resolve() map[string][]string {
	deps := make(map[string][]string, len(g.declared))
	for nodeID, edges := range g.declared {
		deps[nodeID] = nil
		for _, list := range edges {
			for _, dep := range list {
				targets := g.ResolveTargets(nodeID, dep)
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

// ResolveTargets resolves one target name dep from sourceNode to selected nodeIDs.
func (g *SelectedEdgeGraph) ResolveTargets(sourceNode, dep string) []string {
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

// HasOrderingEdges reports whether reg declares any dependency or start-after edge.
func HasOrderingEdges(reg *plugin.PluginRegistration) bool {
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

// MergeEdges appends declared edges from reg onto base without duplicating names.
func MergeEdges(base [3][]string, reg *plugin.PluginRegistration) [3][]string {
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

// PathReaches reports whether goal is reachable from start in deps using a
// visited-bounded breadth-first walk (at most len(deps) nodes visited).
func PathReaches(deps map[string][]string, start, goal string) bool {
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

// DependencyCycleError builds the operator error for a Stage 1 declaration
// that closes a dependency cycle, wrapping registry.ErrCircularDependency so
// errors.Is matches the error class.
func DependencyCycleError(pluginName, otherPlugin, edgeKind, edgeTarget string) *opererr.Error {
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
