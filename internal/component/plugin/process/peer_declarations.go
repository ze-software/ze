// Design: docs/architecture/api/process-protocol.md -- exact replacement output admission.
package process

import (
	"errors"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
)

// HoldPeerDeclarations MUST run before a replacement's handshake publishes its
// bridge. Ordinary initial processes need no hold: peers start only after the
// whole startup declaration set has been reconciled. Safe for concurrent use.
func (p *Process) HoldPeerDeclarations() {
	p.peerDeclarationsPending.Store(true)
}

// RequirePeerDeclarations refuses output while this exact replacement awaits
// reconciliation. Setup-only calls remain available. Safe for concurrent use.
func (p *Process) RequirePeerDeclarations() error {
	if p == nil {
		return errors.New("output caller process is missing; use the authenticated process connection")
	}
	if p.peerDeclarationsPending.Load() {
		return errors.New("runtime peer declarations are awaiting reconciliation; wait for the configuration transaction to finish before sending routes")
	}
	return nil
}

// AdmitPeerDeclarations releases a held replacement exactly once. The server
// MUST reconcile and confirm its current manager identity first. True owns the
// one post-startup delivery; a duplicate admission does nothing. Safe for
// concurrent use.
func (p *Process) AdmitPeerDeclarations() bool {
	return p.peerDeclarationsPending.CompareAndSwap(true, false)
}

// RoutingActivationHeld reports whether this replacement's joined
// generation-ready work has yet to succeed, so nothing may activate its
// routing. Safe for concurrent use.
func (p *Process) RoutingActivationHeld() bool {
	return p.routingActivationHeld.Load()
}

// AdmitRoutingActivation MUST follow the joined generation-ready success, and
// MUST run before the replacement's admission reads whether boot routing
// activation has begun. A boot pass that found the hold set then leaves a
// process whose admission is sure to see that boot has begun. The runtime
// restoration hold cannot answer this: it ends after that read, so a pass that
// skipped on it could leave a process nobody activates. Safe for concurrent
// use.
func (p *Process) AdmitRoutingActivation() {
	p.routingActivationHeld.Store(false)
}

// BeginRoutingActivation reserves this process's one whole-process
// routing-activate delivery and reports whether the caller owns it. Boot
// activation and a replacement's own admission can both reach a process that
// restarts while boot activates the routing plugins; the one that loses MUST
// NOT send. It refuses every caller while the activation is held. Safe for
// concurrent use.
func (p *Process) BeginRoutingActivation() bool {
	_, ok := p.BeginRoutingActivationInstances(nil)
	return ok
}

// BeginRoutingActivationInstances reserves routing-activate delivery for the
// given network-instance bucket (empty means whole-process / default) and
// returns the subset of instances newly claimed by this caller plus whether
// the caller owns a send. Once whole-process activation is claimed, every
// subsequent call returns (nil, false). For non-empty buckets, distinct
// network instances may activate independently on one multi-VRF process (for
// example eBGP VRFs at rib distance ebgp and iBGP VRFs at rib distance ibgp),
// while duplicate instances are never activated twice. Refuses every caller
// while RoutingActivationHeld is true. Safe for concurrent use.
func (p *Process) BeginRoutingActivationInstances(networkInstances []string) ([]string, bool) {
	if p.RoutingActivationHeld() {
		return nil, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.RoutingActivationHeld() {
		return nil, false
	}
	if len(networkInstances) == 0 {
		if p.routingActivationAll {
			return nil, false
		}
		if len(p.routingActivatedInstances) > 0 {
			return nil, false
		}
		p.routingActivationAll = true
		return nil, true
	}
	if p.routingActivationAll {
		return nil, false
	}
	if p.routingActivatedInstances == nil {
		p.routingActivatedInstances = make(map[string]struct{}, len(networkInstances))
	}
	var claimed []string
	for _, inst := range networkInstances {
		if _, already := p.routingActivatedInstances[inst]; already {
			continue
		}
		p.routingActivatedInstances[inst] = struct{}{}
		claimed = append(claimed, inst)
	}
	if len(claimed) == 0 {
		return nil, false
	}
	return claimed, true
}

// HoldRuntimeRestoration MUST run before a replacement exposes its runtime
// bridge. It holds the routing activation too. AdmitRoutingActivation MUST end
// that part only after the exact joined generation-ready work succeeds, and
// CompleteRuntimeRestoration MUST end the rest only after the routing
// activation has answered. A failed/stopped lifetime remains held.
// Initial startup owns its phase's join and needs no replacement hold.
// Safe for concurrent use.
func (p *Process) HoldRuntimeRestoration() {
	p.routingActivationHeld.Store(true)
	p.runtimeRestorationPending.Store(true)
}

// CompleteRuntimeRestoration MUST follow HoldRuntimeRestoration and the joined
// generation-ready success for this exact current replacement. Failure stops
// the lifetime instead; it MUST NOT clear this hold. Safe for concurrent use.
func (p *Process) CompleteRuntimeRestoration() {
	p.runtimeRestorationPending.Store(false)
}

// HoldOpenPolicy MUST run before the handshake of a process that starts while
// sessions can be up. Such a process missed the OPENs of those sessions, and an
// OPEN validator's filters judge a route by what an OPEN said. AdmitOpenPolicy
// ends the hold. Safe for concurrent use.
func (p *Process) HoldOpenPolicy() {
	p.openPolicyHeld.Store(true)
}

// AdmitOpenPolicy MUST follow the last OPEN of the running sessions that this
// process was told, or the finding that there was none to tell. A second call
// does nothing. Safe for concurrent use.
func (p *Process) AdmitOpenPolicy() {
	p.openPolicyHeld.Store(false)
}

// OpenPolicyHeld reports whether the process validates OPENs and was not yet
// told those of the sessions that were up before it. Its filters MUST NOT judge
// a route until then. A process that validates no OPEN is never held. Safe for
// concurrent use.
func (p *Process) OpenPolicyHeld() bool {
	if !p.openPolicyHeld.Load() {
		return false
	}
	reg := p.Registration()
	return reg != nil && reg.WantsValidateOpen
}

// RequireRuntimeRestoration MUST be checked after the owner joined its work.
// A nil startup cause alone is not success: the hold must also be complete.
// The caller MUST independently confirm this exact lifetime is current,
// running and admitted. Safe for concurrent use.
func (p *Process) RequireRuntimeRestoration() error {
	if p == nil {
		return errors.New("runtime restoration has no replacement process")
	}
	if err := p.StartupError(); err != nil {
		return err
	}
	if p.runtimeRestorationPending.Load() {
		return errors.New("runtime restoration has not completed")
	}
	return nil
}

// BeginPostStartupForTest reserves the callback on the current connection. The
// server must check output admission before making this reservation.
func (p *Process) BeginPostStartupForTest() bool {
	return p.BeginPostStartupOn(p.Conn())
}

// BeginPostStartupOn reserves exactly one delivery for this connection.
func (p *Process) BeginPostStartupOn(conn *ipc.PluginConn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.runtimeRestorationPending.Load() {
		return false
	}
	if p.conn != conn {
		return false
	}
	if p.postStartupStarted && p.postStartupConn == conn {
		return false
	}
	p.postStartupStarted = true
	p.postStartupConn = conn
	return true
}

// SetPostStartupOn records an outcome only while this connection owns it.
// A stopped process keeps its terminal diagnostic. A successor's outcome
// belongs to its own connection, including while its delivery is pending.
func (p *Process) SetPostStartupOn(conn *ipc.PluginConn, outcome PostStartupOutcome, err error) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil && p.conn != conn {
		return false
	}
	if p.postStartupStarted && p.postStartupConn != conn {
		return false
	}
	p.setPostStartup(outcome, err)
	return true
}
