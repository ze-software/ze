// Design: docs/architecture/api/process-protocol.md -- candidate Stage 1 grants.
// Related: startup_removal.go -- the exact Configure lifetime owns this candidate scope.
package server

import (
	"slices"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
)

// validateDisseminationForProcess uses the candidate owned by this exact
// Configure attempt, never an active graph with different filters. A process
// outside a Configure attempt is judged against the active graph, as a runtime
// restart is.
func (s *Server) validateDisseminationForProcess(proc *process.Process) error {
	selected, scoped := s.pluginConfigureConfig(proc)
	if !scoped {
		return s.ValidateDisseminationBindings()
	}
	if selected.tree == nil {
		return s.ValidateDisseminationBindings()
	}
	if selected.dissemination == nil {
		return s.ValidateDisseminationBindings()
	}
	processes := s.disseminationProcesses()
	for _, declaration := range processes {
		for _, role := range declaration.Declarations {
			if _, found := selected.dissemination.PeersByNS[role.Namespace]; !found {
				return opererr.New("Cannot validate grants for process "+declaration.Name+" in namespace "+role.Namespace+".",
					"The namespace has no configuration resolver, so Ze cannot safely start this dissemination role.", "ze show plugin declarations")
			}
		}
	}
	namespaces := make([]string, 0, len(selected.dissemination.PeersByNS))
	for ns := range selected.dissemination.PeersByNS {
		namespaces = append(namespaces, ns)
	}
	slices.Sort(namespaces)
	for _, ns := range namespaces {
		graph, err := s.disseminationGraphForPeers(ns, selected.dissemination.PeersByNS[ns], selected.dissemination.BusCfg, selected.initialBoot)
		if err != nil {
			return err
		}
		if err := graph.ValidateDisseminationBindings(processes); err != nil {
			return err
		}
	}
	return nil
}
