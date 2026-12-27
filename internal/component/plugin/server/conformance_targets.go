// Design: docs/plugin-development/testing.md -- daemon-owned accepted external plugin targets
// Related: server.go -- Server lifecycle and Stop cleanup
// Related: stop_hooks.go -- admission and stop-hook coordination

package server

import (
	"strings"

	"github.com/ze-software/ze/internal/component/plugin"
)

// SetAcceptedExternalPlugins publishes the external bus endpoints accepted in
// this server's running configuration generation. Only targets published here
// after durable acceptance may be started by `request plugin conformance`.
// Safe for concurrent use.
func (s *Server) SetAcceptedExternalPlugins(targets []plugin.PluginConfig) {
	if s == nil {
		return
	}
	next := make(map[string]plugin.PluginConfig, len(targets))
	for i := range targets {
		target := &targets[i]
		if target.Name == "" {
			continue
		}
		if strings.TrimSpace(target.Run) == "" {
			continue
		}
		next[target.Name] = *target
	}
	s.acceptedExternal.set(next)
}

// clearAcceptedExternalPlugins drops every accepted external target on Stop so
// a stopped server retains no execution authority.
func (s *Server) clearAcceptedExternalPlugins() {
	if s == nil {
		return
	}
	s.acceptedExternal.clear()
}

// AcceptedExternalPlugin looks up name in this server's accepted external
// endpoint table. A nil or stopped server admits nothing.
// Safe for concurrent use.
func (s *Server) AcceptedExternalPlugin(name string) (plugin.PluginConfig, bool) {
	if s == nil {
		return plugin.PluginConfig{}, false
	}
	if s.stopEntered.Load() {
		return plugin.PluginConfig{}, false
	}
	return s.acceptedExternal.get(name)
}

// AcceptedExternalPluginNames returns the sorted names of external endpoints
// currently accepted by this server. Safe for concurrent use.
func (s *Server) AcceptedExternalPluginNames() []string {
	if s == nil {
		return nil
	}
	if s.stopEntered.Load() {
		return nil
	}
	return s.acceptedExternal.names()
}
