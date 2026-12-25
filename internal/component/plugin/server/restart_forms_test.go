// Design: docs/architecture/api/process-protocol.md -- the restart of one plugin
// Related: reload_tx.go -- restartPluginReplacementMode and restartReplacementOf

package server

import (
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// The methods below are short forms of the restart for the tests of this
// package. Production calls the two functions they call.

// restartPlugin restarts the plugin of key and answers only the failure.
func (s *Server) restartPlugin(key instancekey.Key) error {
	_, err := s.restartPluginReplacement(key)
	return err
}

// restartPluginReplacement restarts the plugin of key, as a reload does.
func (s *Server) restartPluginReplacement(key instancekey.Key) (*process.Process, error) {
	return s.restartPluginReplacementMode(key, false)
}

// restartPluginReplacementReenabled restarts the plugin of key, as the restart
// command of an operator does.
func (s *Server) restartPluginReplacementReenabled(key instancekey.Key) (*process.Process, error) {
	return s.restartPluginReplacementMode(key, true)
}

// restartPluginWithin restarts the plugin of key with a handshake bound of the
// test, and answers only the failure.
func (s *Server) restartPluginWithin(key instancekey.Key, handshake handshakeScope) error {
	_, err := s.restartReplacementOf(key, handshake, false)
	return err
}

// holder answers the active controller of the plugin of key, or nil. The caller
// MUST hold set.mu.
func (set *restartControllerSet) holder(key instancekey.Key) *restartController {
	return set.active[key]
}

// owed reports whether a stopped process of key still owes its cleanup.
func (r *lateCleanupRecord) owed(key instancekey.Key) bool {
	stillOwed, _ := r.owedWithTransition(key)
	return stillOwed
}
