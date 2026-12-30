// Design: docs/architecture/api/process-protocol.md -- Stage 1 ordering declarations refuse dependency cycles.
// Related: startup.go -- onRegistration runs refuseStage1DependencyCycle under startupRegistrationMu.
// Related: ../stage1/stage1_cycle.go -- pure selected-edge graph builder and cycle path helpers.
// Related: ../../bgp/server/events.go -- sortByReverseDependencyTier resolves the same graph for state delivery.

package server

import (
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
)

type declaredEdgeList struct {
	kind  string
	names []string
}

// refuseStage1DependencyCycle refuses a Stage 1 declaration whose declared
// dependencies, optional-dependencies, or start-after edges close a dependency
// cycle with the plugins selected by this daemon. Edges targeting plugins that
// are not selected are inert and accepted.
//
// Callers MUST hold startupRegistrationMu so concurrent Stage 1 registrations
// in the same tier are serialized against s.registry.
func (s *Server) refuseStage1DependencyCycle(proc *process.Process, candidate *plugin.PluginRegistration) error {
	if !stage1.HasOrderingEdges(candidate) {
		return nil
	}

	var lookup func(string) *plugin.PluginRegistration
	if s.registry != nil {
		lookup = s.registry.LookupRegistration
	}

	graph := stage1.NewSelectedEdgeGraph()
	if s.config != nil {
		for i := range s.config.Plugins {
			graph.AddConfig(s.config.Plugins[i], lookup)
		}
	}
	s.loadedPluginsMu.Lock()
	for name := range s.loadedPlugins {
		if registry.Has(name) {
			graph.AddCompiled(name)
		}
	}
	s.loadedPluginsMu.Unlock()
	if pm := s.procManager.Load(); pm != nil {
		for _, p := range pm.AllProcesses() {
			if p != nil {
				graph.AddConfig(p.Config(), lookup)
			}
		}
	}

	cfg := proc.Config()
	var selfID string
	if cfg.IsCompiled() {
		selfID = cfg.CompiledIdentity()
		graph.AddCompiled(selfID)
		if cfg.Name != "" && cfg.Name != selfID {
			graph.AddImplementor(cfg.Name, selfID)
		}
		graph.MergeCandidateEdges(selfID, candidate)
	} else {
		selfID = stage1.ExternalStage1NodePrefix + cfg.Name
		graph.AddExternal(cfg.Name, candidate)
	}

	deps := graph.Resolve()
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
			targets := graph.ResolveTargets(selfID, dep)
			for _, target := range targets {
				if !stage1.PathReaches(deps, target, selfID) {
					continue
				}
				otherName := graph.DisplayName(target)
				if otherName == "" {
					otherName = dep
				}
				return stage1.DependencyCycleError(cfg.Name, otherName, list.kind, dep)
			}
		}
	}
	return stage1.DependencyCycleError(cfg.Name, cfg.Name, "dependencies", cfg.Name)
}
