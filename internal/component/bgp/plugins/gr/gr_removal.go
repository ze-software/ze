// Design: docs/architecture/core-design.md — graceful restart peer-removal cleanup
// Overview: gr.go — GR plugin entry point and state-event dispatch
// Related: gr_state.go — grStateManager.removePeer clears timers + state
//
// Peer-removal handling. The GR plugin has no dedicated peer-removal callback:
// it learns a peer was deconfigured from a SessionStateDown carrying reason
// rpc.ReasonPeerRemoved, emitted unconditionally by the reactor's removePeer.
// This file turns that signal into terminal cleanup so a deconfigured peer does
// not retain routes and does not leak its per-peer ze_gr_* Prometheus series
// (the reactor cleans its own metrics; plugin metrics were previously orphaned).

package gr

import "slices"

// onPeerRemoved releases all GR/LLGR state for a peer removed from configuration
// and deletes its per-peer Prometheus series. Its immutable owner cannot
// borrow a same-address successor's capability; no tombstone history is kept.
func (gp *grPlugin) onPeerRemoved(source grPeer) {
	inst := normalizeGRInstance(source.networkInstance)
	peerAddr := source.peer()
	gp.mu.Lock()
	st := gp.stateForInstanceLocked(inst)
	var mgr *grStateManager
	if st != nil {
		mgr = st.state
		delete(st.peerCaps, source.owner)
		delete(st.peerLLGRCaps, source.owner)
		delete(st.sentLLGRFamilies, source.owner)
		delete(st.earlierRetained, source.owner)
		delete(st.endedRetention, source.owner)
		delete(st.owedRemovals, source.owner)
		delete(st.openDecodeFailures, source.owner)
		delete(st.configuredPeers, source.owner)
		for key := range st.openDecodeWarned {
			if key.owner == source.owner {
				delete(st.openDecodeWarned, key)
			}
		}
	}
	gp.capabilityOmissions = slices.DeleteFunc(gp.capabilityOmissions, func(o grCapabilityOmission) bool {
		return o.networkInstance == inst && o.peer == peerAddr
	})
	gp.mu.Unlock()
	gp.staleAdvertising.forgetMember(inst, source.owner)

	if mgr != nil {
		mgr.removePeer(source) // stop restart/LLST timers, drop GR/LLGR state
	}

	if m := grMetricsPtr.Load(); m != nil {
		metricInst := metricInstanceLabel(inst)
		m.staleRoutes.Delete(source.peer(), metricInst)
		m.timerExpired.Delete(source.peer(), metricInst)
	}
	logger().Debug("gr: peer removed, released GR state and per-peer metrics", "network-instance", inst, "peer", source)
}
