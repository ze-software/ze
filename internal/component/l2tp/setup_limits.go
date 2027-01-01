// Design: docs/architecture/wire/l2tp.md -- L2TP control plane
// Related: reactor.go -- admission of an SCCRQ, the tunnel tick
// Related: session_retirement.go -- tunnelSlotsFullLocked, the max-tunnels admission

package l2tp

import (
	"net/netip"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
)

const (
	// halfOpenGrace is how long a tunnel that a peer opened keeps its max-tunnels
	// slot against a new one while its setup runs. A setup is one round trip, and
	// its SCCRQ needs no login and can carry any source address.
	halfOpenGrace = time.Second

	// halfOpenPerSource is how many tunnels that never came up one address may hold,
	// the closed ones in retention included. Several LACs can share one address.
	halfOpenPerSource = 256

	// tunnelSetupMax is how long the setup of a tunnel may take. A peer that
	// acknowledges the SCCRP and never sends the SCCCN leaves nothing to
	// retransmit, so no retransmission ends it.
	tunnelSetupMax = time.Minute

	// sessionSetupMax is how long a call may wait for its ICCN or OCCN. It covers a
	// telephone that rings at the far end of an outgoing call.
	sessionSetupMax = 2 * time.Minute

	// l2tpV3WarnInterval is the least time between two lines about L2TPv3 messages.
	l2tpV3WarnInterval = time.Minute
)

// trackHalfOpenLocked records a tunnel that a peer opened and that has not come up.
// The caller holds tunnelsMu.
func (r *l2tpReactor) trackHalfOpenLocked(t *L2TPTunnel) {
	if r.halfOpenBySource == nil {
		r.halfOpenBySource = make(map[netip.Addr]int)
	}
	t.halfOpenEntry = r.halfOpen.PushBack(t)
	t.halfOpenCounted = true
	r.halfOpenBySource[t.peerIndexKey.addr.Addr()]++
}

// untrackHalfOpenLocked forgets a tunnel that came up or was discarded. It does
// nothing for one that is not tracked. The caller holds tunnelsMu.
func (r *l2tpReactor) untrackHalfOpenLocked(t *L2TPTunnel) {
	if t.halfOpenEntry != nil {
		r.halfOpen.Remove(t.halfOpenEntry)
		t.halfOpenEntry = nil
	}
	if !t.halfOpenCounted {
		return
	}
	t.halfOpenCounted = false
	source := t.peerIndexKey.addr.Addr()
	r.halfOpenBySource[source]--
	if r.halfOpenBySource[source] == 0 {
		delete(r.halfOpenBySource, source)
	}
}

// evictHalfOpenLocked discards the oldest tunnel whose setup runs, when a peer opened
// it and it is older than halfOpenGrace, and reports whether it did. Such a tunnel
// never carried a session, so its discard owes no teardown and no session-down.
//
// A tunnel that closed before it came up is left alone: RFC 2661 Section 5.8 has its
// state kept for the whole retransmission interval. halfOpenPerSource bounds those.
// The caller holds tunnelsMu.
func (r *l2tpReactor) evictHalfOpenLocked() bool {
	for oldest := r.halfOpen.Front(); oldest != nil; oldest = r.halfOpen.Front() {
		tunnel, ok := oldest.Value.(*L2TPTunnel)
		if !ok {
			panic("BUG: the half-open list holds something that is no tunnel")
		}
		if tunnel.state == L2TPTunnelClosed {
			r.halfOpen.Remove(oldest)
			tunnel.halfOpenEntry = nil
			continue
		}
		if r.params.Clock().Sub(tunnel.createdAt) < halfOpenGrace {
			return false
		}
		r.discardTunnelLocked(tunnel, "setup not finished and max-tunnels reached")
		return true
	}
	return false
}

// waitConnectSince is when the session began to wait for its ICCN or OCCN: at its
// creation for an incoming call, and at the OCRP for an outgoing one.
func (s *L2TPSession) waitConnectSince() time.Time {
	if s.repliedAt.IsZero() {
		return s.createdAt
	}
	return s.repliedAt
}

// sourceFullLocked reports whether source already holds halfOpenPerSource tunnels that
// never came up. The oldest one whose setup runs makes way first, once it is older
// than halfOpenGrace: an SCCRQ can carry the address of somebody else, who must not
// stay locked out. The caller holds tunnelsMu.
func (r *l2tpReactor) sourceFullLocked(source netip.Addr) bool {
	if r.halfOpenBySource[source] < halfOpenPerSource {
		return false
	}
	now := r.params.Clock()
	for entry := r.halfOpen.Front(); entry != nil; entry = entry.Next() {
		tunnel, ok := entry.Value.(*L2TPTunnel)
		if !ok {
			panic("BUG: the half-open list holds something that is no tunnel")
		}
		if now.Sub(tunnel.createdAt) < halfOpenGrace {
			return true
		}
		if tunnel.peerIndexKey.addr.Addr() != source {
			continue
		}
		if tunnel.state == L2TPTunnelClosed {
			continue
		}
		r.discardTunnelLocked(tunnel, "setup not finished and its address holds too many")
		return false
	}
	return true
}

// setupIsSilent reports whether the setup waits for the peer with nothing left to
// retransmit. While a message is unacknowledged, max-retransmit decides when the
// tunnel ends (RFC 2661 Section 5.8).
func (t *L2TPTunnel) setupIsSilent() bool {
	if !t.inSetup() {
		return false
	}
	return t.engine.Outstanding() == 0
}

// endStalledTunnelLocked clears a control connection whose setup took longer than
// tunnelSetupMax and waits in silence, and returns the StopCCN. The caller holds tunnelsMu.
func (r *l2tpReactor) endStalledTunnelLocked(t *L2TPTunnel, now time.Time) []sendRequest {
	if !t.setupIsSilent() {
		return nil
	}
	if now.Sub(t.createdAt) < tunnelSetupMax {
		return nil
	}
	r.logger.Info("l2tp: tunnel not established in time; cleared",
		"local-tid", t.localTID, "peer", t.peerAddr.String(), "limit", tunnelSetupMax.String())
	return t.teardownStopCCN(now, ResultCodeValue{Result: resultGeneralError}, l2tpevents.TerminateCauseLostCarrier)
}

// armSetupCheck makes the tunnel's tick look at s when its setup time ends.
func (t *L2TPTunnel) armSetupCheck(s *L2TPSession) {
	if s.state != L2TPSessionWaitConnect {
		return
	}
	ends := s.waitConnectSince().Add(sessionSetupMax)
	if t.setupCheckAt.IsZero() || ends.Before(t.setupCheckAt) {
		t.setupCheckAt = ends
	}
}

// endStalledSetupsLocked ends each call that waited sessionSetupMax for its ICCN or
// OCCN, and returns the CDN messages. It walks the sessions only when the time of
// the oldest one came. The caller holds tunnelsMu.
func (r *l2tpReactor) endStalledSetupsLocked(t *L2TPTunnel, now time.Time) []sendRequest {
	if t.setupCheckAt.IsZero() {
		return nil
	}
	if now.Before(t.setupCheckAt) {
		return nil
	}
	t.setupCheckAt = time.Time{}
	var stalled []*L2TPSession
	for _, session := range t.sessions {
		if session.state == L2TPSessionWaitConnect && now.Sub(session.waitConnectSince()) >= sessionSetupMax {
			stalled = append(stalled, session)
			continue
		}
		t.armSetupCheck(session)
	}
	var outbound []sendRequest
	for _, session := range stalled {
		r.logger.Info("l2tp: call not connected in time; ended",
			"local-tid", t.localTID, "local-sid", session.localSID, "limit", sessionSetupMax.String())
		outbound = append(outbound, t.teardownSession(session, cdnResultGeneralError, l2tpevents.TerminateCauseLostCarrier, now, r.logger)...)
	}
	return outbound
}

// tunnelDeadlineLocked is when the tunnel's next tick is due: the engine's, the HELLO
// check of an established tunnel, the end of a setup time, or the end of a closed
// tunnel's retention, whichever is first. Zero means that none is. The caller holds
// tunnelsMu.
func (r *l2tpReactor) tunnelDeadlineLocked(t *L2TPTunnel, now time.Time) time.Time {
	deadline := t.engine.NextDeadline()
	if t.state == L2TPTunnelClosed {
		return earlier(deadline, t.engine.RetentionEnd())
	}
	if t.setupIsSilent() {
		return earlier(deadline, t.createdAt.Add(tunnelSetupMax))
	}
	if t.state != L2TPTunnelEstablished {
		return deadline
	}
	if r.params.HelloInterval > 0 {
		deadline = earlier(deadline, now.Add(r.params.HelloInterval))
	}
	return earlier(deadline, t.setupCheckAt)
}

// earlier answers the first of two times, where a zero one is no time.
func earlier(a, b time.Time) time.Time {
	if b.IsZero() {
		return a
	}
	if a.IsZero() {
		return b
	}
	if b.Before(a) {
		return b
	}
	return a
}

// warnL2TPv3Due reports whether an L2TPv3 message may log its line now. Only the
// reactor goroutine calls it.
func (r *l2tpReactor) warnL2TPv3Due() bool {
	now := r.params.Clock()
	if !r.l2tpV3WarnedAt.IsZero() && now.Sub(r.l2tpV3WarnedAt) < l2tpV3WarnInterval {
		return false
	}
	r.l2tpV3WarnedAt = now
	return true
}
