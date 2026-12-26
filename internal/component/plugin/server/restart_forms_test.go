// Design: docs/architecture/api/process-protocol.md -- the restart of one plugin
// Related: reload_tx.go -- restartPluginReplacementMode and restartReplacementOf

package server

import (
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// The methods below are short forms of the restart for the tests of this
// package. Production calls the two functions they call.

// restartPlugin restarts the plugin named name and answers only the failure.
func (s *Server) restartPlugin(name string) error {
	_, err := s.restartPluginReplacement(name)
	return err
}

// restartPluginReplacement restarts the plugin named name, as a reload does.
func (s *Server) restartPluginReplacement(name string) (*process.Process, error) {
	return s.restartPluginReplacementMode(name, false)
}

// restartPluginReplacementReenabled restarts the plugin named name, as the
// restart command of an operator does.
func (s *Server) restartPluginReplacementReenabled(name string) (*process.Process, error) {
	return s.restartPluginReplacementMode(name, true)
}

// restartPluginWithin restarts the plugin named name with a handshake bound of
// the test, and answers only the failure.
func (s *Server) restartPluginWithin(name string, handshake handshakeScope) error {
	_, err := s.restartReplacementOf(name, handshake, false)
	return err
}

// holder answers the active controller of the plugin named name, or nil. The
// caller MUST hold set.mu.
func (set *restartControllerSet) holder(name string) *restartController {
	return set.active[name]
}

// owed reports whether a stopped process named name still owes its cleanup.
func (r *lateCleanupRecord) owed(name string) bool {
	stillOwed, _ := r.owedWithTransition(name)
	return stillOwed
}
