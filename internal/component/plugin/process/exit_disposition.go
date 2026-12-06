// Design: docs/architecture/api/process-protocol.md -- per-incarnation runtime exit disposition
// Related: process.go -- Process lifetime struct holding runtimeExitDisposition

package process

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/plugin"
)

const (
	runtimeExitDispositionUnset uint32 = iota
	runtimeExitDispositionKeep
	runtimeExitDispositionWithdraw
)

// SetExitDisposition records the exit disposition stated by this process
// incarnation at run time ("keep" or "withdraw"). Later statements replace
// earlier ones for this incarnation; an operator-written on-exit leaf still
// overrides it. Safe for concurrent use.
func (p *Process) SetExitDisposition(disposition string) error {
	switch disposition {
	case plugin.OnExitKeep:
		p.runtimeExitDisposition.Store(runtimeExitDispositionKeep)
		return nil
	case plugin.OnExitWithdraw:
		p.runtimeExitDisposition.Store(runtimeExitDispositionWithdraw)
		return nil
	default:
		return fmt.Errorf("set-exit-disposition: disposition %q must be %q or %q",
			disposition, plugin.OnExitKeep, plugin.OnExitWithdraw)
	}
}

// RuntimeExitDisposition returns the latest exit disposition stated by this
// process incarnation at run time ("keep", "withdraw", or "" when unstated).
// Safe for concurrent use.
func (p *Process) RuntimeExitDisposition() string {
	switch p.runtimeExitDisposition.Load() {
	case runtimeExitDispositionUnset:
		return ""
	case runtimeExitDispositionKeep:
		return plugin.OnExitKeep
	case runtimeExitDispositionWithdraw:
		return plugin.OnExitWithdraw
	default:
		panic("BUG: plugin/process: unknown runtime exit disposition")
	}
}

// EffectiveOnExit returns the exit disposition in effect for this process
// incarnation. An operator-written on-exit leaf always wins; otherwise the
// process's latest runtime statement applies; when neither is set, it defaults
// to withdraw. Safe for concurrent use.
func (p *Process) EffectiveOnExit() string {
	if p.config.OnExit != "" {
		return p.config.OnExit
	}
	if runtime := p.RuntimeExitDisposition(); runtime != "" {
		return runtime
	}
	return plugin.OnExitWithdraw
}

// KeepsOnExit reports whether this process incarnation keeps its originated
// routes when it exits. Safe for concurrent use.
func (p *Process) KeepsOnExit() bool {
	return p.EffectiveOnExit() == plugin.OnExitKeep
}
