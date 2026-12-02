// Design: docs/architecture/api/process-protocol.md -- published capability declarations.
package server

import (
	"context"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin"
)

// capabilityPublication retains the accepted declarations while a transaction
// temporarily installs a candidate in the OPEN capability injector. lifecycleMu
// orders reservation, restart preparation and terminal request acceptance.
type capabilityPublication struct {
	reserve  func([]plugin.InjectedCapability)
	accepted []plugin.InjectedCapability
}

// SetCapabilityRestartPreparation installs the initial restart policy before
// management commands become available. A callback runs under lifecycleMu and
// must not reenter server lifecycle methods.
func (s *Server) SetCapabilityRestartPreparation(reserve func([]plugin.InjectedCapability), prepare func(context.Context, []plugin.InjectedCapability, string) error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.setCapabilityRestartPreparationLocked(reserve, prepare)
}

// SetCapabilityRestartLifecycle atomically installs the capability-backed
// restart preparation together with the daemon's restart and reboot actions
// under lifecycleMu so a concurrent lifecycle request cannot observe the new
// preparation paired with a stale pre-BGP stop action.
func (s *Server) SetCapabilityRestartLifecycle(
	reserve func([]plugin.InjectedCapability),
	prepare func(context.Context, []plugin.InjectedCapability, string) error,
	restart func(),
	reboot func(),
) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.setCapabilityRestartPreparationLocked(reserve, prepare)
	s.setRestartFuncLocked(restart)
	s.rebootFunc = reboot
}

func (s *Server) setCapabilityRestartPreparationLocked(reserve func([]plugin.InjectedCapability), prepare func(context.Context, []plugin.InjectedCapability, string) error) {
	publication := &s.capabilityPublication
	publication.accepted = s.AllPluginCapabilities()
	publication.reserve = reserve
	reserve(publication.accepted)
	s.restartPreparation = func(ctx context.Context, recoveryID string) error {
		return prepare(ctx, publication.accepted, recoveryID)
	}
}

// publishCapabilities replaces only the named owners. Another endpoint's
// declaration may currently be staged for a transaction that will roll back.
func (s *Server) publishCapabilities(names []string) {
	if len(names) == 0 {
		return
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	publication := &s.capabilityPublication
	if publication.reserve == nil {
		return
	}
	var accepted []plugin.InjectedCapability
	for _, capability := range publication.accepted {
		if !slices.Contains(names, capability.Plugin) {
			accepted = append(accepted, capability)
		}
	}
	for _, capability := range s.AllPluginCapabilities() {
		if slices.Contains(names, capability.Plugin) {
			accepted = append(accepted, capability)
		}
	}
	publication.accepted = accepted
	publication.reserve(accepted)
}
