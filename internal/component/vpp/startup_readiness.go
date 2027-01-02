// Design: docs/research/vpp-deployment-reference.md -- runtime startup readiness
// Related: vpp.go -- one manager owns each readiness lifetime

package vpp

import vppevents "github.com/ze-software/ze/internal/core/vpp/events"

// notifyStartup sends the one-shot startup readiness or fatal failure signal.
// Its caller MUST configure a capacity-one receipt before starting Run and MUST
// NOT replace it while Run is active. Clearing it before sending makes both
// setup failure and readiness one-shot.
func (m *VPPManager) notifyStartup(failure error) {
	if failure == nil {
		m.sendStartupSignal(startupReady{})
		return
	}
	m.sendStartupSignal(startupFailed{err: failure})
}

// notifyStartupRetry sends the one-shot startup failure signal when the manager
// has entered its background retry loop and stays alive retrying.
func (m *VPPManager) notifyStartupRetry(failure error) {
	if failure == nil {
		panic("BUG: vpp: startup retry notified with nil error")
	}
	m.sendStartupSignal(startupRetrying{err: failure})
}

func (m *VPPManager) sendStartupSignal(sig startupSignal) {
	if m.startup == nil {
		return
	}
	receipt := m.startup
	m.startup = nil
	receipt <- sig
}

// declareLoss emits vpp/lost with its cause and outside-unit flag before
// retiring readiness (which emits vpp/disconnected). Shutdown and planned
// replacement call retireReadiness directly and never emit vpp/lost.
func (m *VPPManager) declareLoss(cause string, outsideUnit bool) {
	m.emitEventPayload(vppevents.EventLost, vppevents.LostPayload{
		Cause:       cause,
		OutsideUnit: outsideUnit,
	})
	m.retireReadiness()
}

// retireReadiness ends only the readiness this manager actually published.
// Cancellation and replacement take this same path as a failed connection;
// an initial candidate which never became ready emits no disconnected event.
func (m *VPPManager) retireReadiness() {
	if !m.ready {
		return
	}
	m.ready = false
	m.emitEvent(vppevents.EventDisconnected)
}
