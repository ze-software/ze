// Design: docs/guide/l2tp.md -- reactor setters used by Reload
// Related: reactor.go -- owns the fields these setters mutate
// Related: subsystem_reload.go -- sole caller

package l2tp

import (
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/pkg/ze"
)

// cannotAnswerChallenge reports whether an SCCRQ with a Challenge asks for a new tunnel
// while Ze has no secret. An SCCRQ that already opened its tunnel is a duplicate, which
// that tunnel acknowledges, also after a reload removed the secret (RFC 2661 Section
// 5.8).
func (r *l2tpReactor) cannotAnswerChallenge(from netip.AddrPort, peerTID uint16) bool {
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	if r.params.Defaults.SharedSecret != "" {
		return false
	}
	_, opened := r.tunnelsByPeer[peerKey{addr: from, tid: peerTID}]
	return !opened
}

// setSharedSecret updates the per-reactor tunnel-default shared secret.
// Only affects new tunnels (the FSM reads the secret at SCCRQ time).
// Caller MUST NOT hold tunnelsMu; this method acquires it because
// params.Defaults is consulted from the reactor goroutine.
func (r *l2tpReactor) setSharedSecret(secret string) {
	r.tunnelsMu.Lock()
	r.params.Defaults.SharedSecret = secret
	r.tunnelsMu.Unlock()
}

// setConfiguredListen records the endpoint a reload declares for this
// reactor's listener. The socket stays bound to its start address until ze
// restarts; handleDial reads the value to name that restart as the fix.
func (r *l2tpReactor) setConfiguredListen(addr netip.AddrPort) {
	r.tunnelsMu.Lock()
	r.params.ConfiguredListen = addr
	r.tunnelsMu.Unlock()
}

// setHelloInterval updates the per-reactor hello interval. New tunnels
// schedule their first HELLO based on this value; live tunnels keep
// their originally-scheduled interval.
func (r *l2tpReactor) setHelloInterval(d time.Duration) {
	r.tunnelsMu.Lock()
	r.params.HelloInterval = d
	r.tunnelsMu.Unlock()
}

// setHelloRetries updates the per-reactor dead-peer detection threshold:
// the number of consecutive unanswered HELLO keepalive intervals tolerated
// before an Established tunnel's peer is declared dead. Effective detection
// time is HelloRetries * HelloInterval. Zero disables dead-peer detection.
// Read by handleTick on the reactor goroutine; mutated here under tunnelsMu.
func (r *l2tpReactor) setHelloRetries(n uint8) {
	r.tunnelsMu.Lock()
	r.params.HelloRetries = n
	r.tunnelsMu.Unlock()
}

// setMaxRetransmit updates the retransmission budget a new tunnel's
// reliable-delivery engine starts with. Established tunnels keep the
// budget they were created with. Read under tunnelsMu by the two tunnel
// constructors (locateTunnelLocked, handleDial).
func (r *l2tpReactor) setMaxRetransmit(n int) {
	r.tunnelsMu.Lock()
	r.params.Defaults.MaxRetransmit = n
	r.tunnelsMu.Unlock()
}

// RFC 2661 Section 5.8: "If no peer response is detected after several
// retransmissions, (a recommended default is 5, but SHOULD be
// configurable), the tunnel and all sessions within MUST be cleared."
//
// reliableConfig is the reliable-delivery configuration of a tunnel the
// reactor creates now, carrying the operator's retransmit budget. Caller
// MUST hold tunnelsMu.
func (r *l2tpReactor) reliableConfig() ReliableConfig {
	return ReliableConfig{
		MaxRetransmit: r.params.Defaults.MaxRetransmit,
		RecvWindow:    r.params.Defaults.RecvWindow,
	}
}

// setMaxTunnels updates the per-reactor tunnel admission cap. Affects
// the next SCCRQ admission check; existing tunnels are untouched.
func (r *l2tpReactor) setMaxTunnels(n uint16) {
	r.tunnelsMu.Lock()
	r.params.MaxTunnels = n
	r.tunnelsMu.Unlock()
}

// setMaxSessions updates the per-reactor session admission cap. Affects
// ICRQ/OCRQ admission on new sessions; existing sessions are untouched.
func (r *l2tpReactor) setMaxSessions(n uint16) {
	r.tunnelsMu.Lock()
	r.params.MaxSessions = n
	r.tunnelsMu.Unlock()
}

// setPPPPolicy publishes an immutable policy for new sessions. Callers MUST NOT
// mutate allow after publication; existing sessions retain the previous slice.
func (r *l2tpReactor) setPPPPolicy(mru uint16, allow []ppp.AuthMethod, method ppp.AuthMethod, required bool) {
	r.tunnelsMu.Lock()
	r.params.MRU = mru
	r.params.AuthAllow = allow
	r.params.AuthMethod = method
	r.params.AuthRequired = required
	r.tunnelsMu.Unlock()
}

// setProxyLCPPolicy publishes the `l2tp proxy-lcp` policy for new sessions;
// a session already handed to the PPP driver keeps the policy it started with.
func (r *l2tpReactor) setProxyLCPPolicy(policy ProxyLCPPolicy) {
	r.tunnelsMu.Lock()
	r.params.ProxyLCP = policy
	r.tunnelsMu.Unlock()
}

func (r *l2tpReactor) setAuthTimeout(d time.Duration) {
	r.tunnelsMu.Lock()
	r.params.AuthTimeout = d
	r.tunnelsMu.Unlock()
}

// setLCPConfig replaces the snapshot used by the next admitted session.
// Caller MUST NOT hold tunnelsMu; existing sessions retain their own copies.
func (r *l2tpReactor) setLCPConfig(c ppp.LCPConfig) {
	r.tunnelsMu.Lock()
	r.params.LCP = c
	r.tunnelsMu.Unlock()
}

func (r *l2tpReactor) setReauthInterval(d time.Duration) {
	r.tunnelsMu.Lock()
	r.params.ReauthInterval = d
	r.tunnelsMu.Unlock()
}

func (r *l2tpReactor) setEnableIPCP(enabled bool) {
	r.tunnelsMu.Lock()
	r.params.EnableIPCP = enabled
	r.tunnelsMu.Unlock()
}

func (r *l2tpReactor) setEnableIPv6CP(enabled bool) {
	r.tunnelsMu.Lock()
	r.params.EnableIPv6CP = enabled
	r.tunnelsMu.Unlock()
}

func (r *l2tpReactor) setNCPTimeout(d time.Duration) {
	r.tunnelsMu.Lock()
	r.params.NCPTimeout = d
	r.tunnelsMu.Unlock()
}

// SetEventBus installs the EventBus for emitting (l2tp, session-down)
// events. MUST be called before Start().
func (r *l2tpReactor) SetEventBus(bus ze.EventBus) {
	r.eventBus = bus
}
