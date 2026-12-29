// Design: docs/architecture/hub-architecture.md -- the work a plugin does before the first plugin phase
// Related: startup.go -- runPluginStartup, the one caller
// Related: stop_hooks.go -- OnStop, which keeps the stop functions
// Related: ../registry/before_start.go -- BeforeStartInput, the hook's input

package server

import (
	"cmp"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/statestore"
)

// runBeforeStart calls Registration.BeforeStart once for each compiled
// registration groups select, in plugin-name order, and keeps the function each
// one returns until the server stops. The caller MUST call it before it starts
// any plugin, and once in the server's life. A server that is stopping calls no
// further hook.
func (s *Server) runBeforeStart(groups ...[]plugin.PluginConfig) {
	hooks := beforeStartRegistrations(groups...)
	if len(hooks) == 0 {
		return
	}
	input := registry.BeforeStartInput{Store: statestore.Store(), EventBus: s}
	if s.reactor != nil {
		input.Config = s.reactor.GetConfigTree()
	}
	for _, reg := range hooks {
		if s.CheckAdmission() != nil {
			return
		}
		stop := reg.BeforeStart(input)
		if stop == nil {
			continue
		}
		if _, err := s.OnStop(func() error {
			stop()
			return nil
		}); err != nil {
			// Stop began while the hook ran and has taken its hooks already.
			stop()
		}
	}
}

// beforeStartRegistrations answers each registration of groups that declares a
// BeforeStart hook, once, in plugin-name order. Two endpoints can run one
// registration, and an external program has none.
func beforeStartRegistrations(groups ...[]plugin.PluginConfig) []*registry.Registration {
	seen := make(map[string]struct{})
	var hooks []*registry.Registration
	for _, group := range groups {
		for i := range group {
			name := group[i].CompiledIdentity()
			if name == "" {
				continue
			}
			if _, known := seen[name]; known {
				continue
			}
			seen[name] = struct{}{}
			reg := registry.LookupWithoutYANG(name)
			if reg == nil {
				continue
			}
			if reg.BeforeStart != nil {
				hooks = append(hooks, reg)
			}
		}
	}
	slices.SortFunc(hooks, func(a, b *registry.Registration) int { return cmp.Compare(a.Name, b.Name) })
	return hooks
}
