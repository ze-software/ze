// Design: docs/architecture/diagnostics/production-diagnostics.md -- bounded handler execution and hung-handler tracking
// Related: ../dispatch/command_timeout.go -- HungHandlerRecord, HungHandlerTracker, and bounded dispatch

package server

import (
	"time"

	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/watchdog"
)

const txLockStallThreshold = 45 * time.Second

// HungHandlers returns the newest-first ring of timed-out builtin command
// handlers (up to 16 entries). Always returns a non-nil slice and acquires
// only the leaf hungHandlers.mu lock.
func (s *Server) HungHandlers() []dispatch.HungHandlerRecord {
	if s == nil {
		return []dispatch.HungHandlerRecord{}
	}
	return s.dispatcher.HungHandlers()
}

// HungHandlerCount returns the number of timed-out builtin command handlers
// that are still blocked and have not returned yet. Lock-free atomic read.
func (s *Server) HungHandlerCount() int {
	if s == nil {
		return 0
	}
	return s.dispatcher.HungHandlerCount()
}

func (s *Server) setTxLockStallThreshold(d time.Duration) {
	s.txLockStallOverride.Store(int64(d))
}

func (s *Server) txLockStallLimit() time.Duration {
	if override := time.Duration(s.txLockStallOverride.Load()); override > 0 {
		return override
	}
	return txLockStallThreshold
}

func (s *Server) txLockWatchdogProbe() (bool, string, time.Duration) {
	held := s.txLockHoldDuration(time.Now())
	limit := s.txLockStallLimit()
	if held > limit {
		var tb textbuf.Buffer
		tb.Str("config transaction lock held for ").Str(held.Round(time.Millisecond).String())
		return true, tb.String(), held
	}
	return false, "", 0
}

func (s *Server) hungHandlerWatchdogProbe() (bool, string, time.Duration) {
	active := s.HungHandlerCount()
	if active > 0 {
		var tb textbuf.Buffer
		tb.Int(int64(active)).Str(" hung command handler(s) active")
		return true, tb.String(), 0
	}
	return false, "", 0
}

func (s *Server) registerWatchdogProbes() []func() {
	return []func(){
		watchdog.RegisterProbe("config-tx-lock", s.txLockWatchdogProbe),
		watchdog.RegisterProbe("command-handlers", s.hungHandlerWatchdogProbe),
	}
}
