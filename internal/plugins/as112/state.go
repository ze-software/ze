// Design: docs/architecture/dns/as112.md -- as112 published state (atomic snapshot)

package as112

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// as112State is the immutable snapshot the engine publishes on each config
// generation. The server and the show handler read it without locking;
// reload swaps the pointer atomically so a query never sees a torn state.
type as112State struct {
	cfg    as112Config
	access *sourceaccess.Policy
	serial uint32
}

var stateP atomic.Pointer[as112State]

// buildState builds a published snapshot: the validated config, its compiled
// source access policy, and the SOA serial.
func buildState(cfg as112Config, serial uint32) *as112State {
	pol := cfg.Access.policy
	// refuse-by-default: guards answerQuery -- parseAS112 always sets Access.policy; only in-package tests constructing bare as112Config literals omit it, where AS112's default is open with on-box exceptions
	if pol == nil {
		pol = as112OpenPolicy
	}
	return &as112State{cfg: cfg, access: pol, serial: serial}
}

func loadState() *as112State { return stateP.Load() }

func storeState(s *as112State) { stateP.Store(s) }
