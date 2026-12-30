// Design: docs/architecture/api/process-protocol.md -- tier-ordered startup, and the plugin only an optional dependency loads
// Related: startup_optional.go -- dropOptionalStartup, which takes back the share of a plugin ze starts without
// Related: startup.go -- runPluginStartup, whose phases add and take back shares, and onRunning, which signals one

package server

import (
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// apiShares records, by process label, the boot plugins whose share of the
// reactor's API readiness count is settled. The reactor counts one share per
// boot plugin (the explicit ones when it starts, each auto-loaded phase as it
// begins) and starts its peers once as many readiness signals arrived. Each
// share ends exactly one way: the plugin signals, or the server takes the
// share back because the plugin will never signal. A share settled twice
// releases the peers too early or never: a take-back after the plugin's
// signal leaves the signal counted without its share, and a second take-back
// removes the share of a plugin still owed.
//
// Its zero value is empty and ready. Safe for concurrent use: the handshake
// workers of one tier signal at once.
type apiShares struct {
	mu       sync.Mutex
	settled  map[string]bool
	expected map[string]bool // selected boot process names, including auto-load
}

// settle marks name's share settled, and reports false when it already was.
func (a *apiShares) settle(name string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settled[name] {
		return false
	}
	if a.settled == nil {
		a.settled = make(map[string]bool)
	}
	a.settled[name] = true
	return true
}

// signalAPIReady sends proc's API readiness signal to the reactor. During boot
// the signal settles proc's share, so a plugin whose share was taken back, or
// one that already signaled (a restart while boot still runs), sends none:
// one signal more than the count starts the peers before every plugin is
// ready. After boot the reactor waits on no count, and the signal passes as
// it always did.
func (s *Server) signalAPIReady(proc *process.Process) {
	if s.reactor == nil {
		return
	}
	if s.startupComplete() {
		// A selected process can finish its handshake after the startup
		// timeout. Restrict the record to boot names; reloads add no entries.
		s.apiShares.mu.Lock()
		if s.apiShares.expected[proc.Name()] {
			if s.apiShares.settled == nil {
				s.apiShares.settled = make(map[string]bool)
			}
			s.apiShares.settled[proc.Name()] = true
		}
		s.apiShares.mu.Unlock()
	} else if !s.apiShares.settle(proc.Name()) {
		return
	}
	s.reactor.SignalAPIReady()
}

// takeBackAPIShares takes back from the reactor's count the share of every
// boot plugin in names that has not settled it. A plugin that already
// signaled keeps its share, because its signal is counted, and a share taken
// back once is never taken back again, so a phase that fails after it left a
// plugin out takes back only the rest. It MUST be called only during boot.
func (s *Server) takeBackAPIShares(names []string) {
	if s.reactor == nil {
		return
	}
	count := 0
	for _, name := range names {
		if s.apiShares.settle(name) {
			count++
		}
	}
	if count == 0 {
		return
	}
	s.reactor.AddAPIProcessCount(-count)
}

// pluginConfigNames answers the process label of every config in plugins, in order.
func pluginConfigNames(plugins []plugin.PluginConfig) []string {
	names := make([]string, len(plugins))
	for i := range plugins {
		names[i] = plugins[i].Name
	}
	return names
}

// expect records the members of this boot phase before the phase starts.
// A previously settled share stays settled.
func (a *apiShares) expect(configs []plugin.PluginConfig) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.expected == nil {
		a.expected = make(map[string]bool, len(configs))
	}
	for i := range configs {
		a.expected[configs[i].Name] = true
	}
}

// OutstandingBootPlugins returns selected processes that have neither signaled
// readiness nor been removed from the start. Explicit names are already known
// to the reactor before the server's first startup worker is scheduled.
func (s *Server) OutstandingBootPlugins(explicit []string) []string {
	a := &s.apiShares
	a.mu.Lock()
	defer a.mu.Unlock()
	var names []string
	for name := range a.expected {
		if !a.settled[name] {
			names = append(names, name)
		}
	}
	for _, name := range explicit {
		if !a.expected[name] && !a.settled[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
