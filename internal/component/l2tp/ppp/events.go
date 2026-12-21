// Design: docs/research/l2tpv2-ze-integration.md -- PPP -> transport event boundary
// Related: auth_events.go -- AuthEvent sum for auth handler channel
// Related: ip_events.go -- IPEvent sum for IP handler channel

package ppp

import (
	"net/netip"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// Event is the sealed sum type emitted on Manager.EventsOut. The transport
// withdraws the network lifetime on EventLCPDown and ends the transport on
// EventSessionDown. EventSessionIPAssigned carries each completed NCP;
// EventSessionUp follows completion of every enabled NCP.
// EventSessionParamsChanged reports an established session whose LCP
// renegotiation reopened every enabled NCP; the transport handles it in place
// and publishes nothing for it.
//
// Implementations are restricted to the types in this file via the
// unexported isPPPEvent method.
type Event interface {
	isPPPEvent()
}

// EventLCPUp is emitted when the LCP FSM reaches the Opened state.
// Carries the peer's receive MRU and the actual acknowledged authentication
// method. On an established session's renegotiated link the method is the one
// the session authenticated with, which it keeps, even when the renegotiated
// Configure-Request named none. Authentication and NCPs run after this point.
type EventLCPUp struct {
	Birth        subscriberid.L2TPBirth `json:",omitzero"`
	SubscriberID string                 `json:",omitempty"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control              SessionControl
	TunnelID             uint16
	SessionID            uint16
	NegotiatedMRU        uint16
	NegotiatedAuthMethod AuthMethod
	// ProxyLCP says what the session did with the LAC's proxy LCP AVPs when
	// it started. Every LCP lifetime of a session carries the same value.
	ProxyLCP ProxyLCPOutcome
}

// ProxyLCPOutcome records how a session's LCP opened with respect to the
// proxy LCP AVPs (RFC 2661 Section 4.4.5) the LAC sent in ICCN. The zero value
// is Unknown, which no session emits: run decides the outcome before LCP can
// open.
type ProxyLCPOutcome uint8

const (
	// ProxyLCPOutcomeUnknown is the zero value; no EventLCPUp carries it.
	ProxyLCPOutcomeUnknown ProxyLCPOutcome = iota
	// ProxyLCPOutcomeNone means the session received no proxy LCP AVP.
	ProxyLCPOutcomeNone
	// ProxyLCPOutcomeAccepted means LCP opened on the LAC's proxied values.
	ProxyLCPOutcomeAccepted
	// ProxyLCPOutcomeRenegotiated means proxy LCP arrived and Ze negotiated
	// LCP itself: the operator chose `proxy-lcp renegotiate`, or the proxy
	// data was partial, malformed or outside the auth and MRU policy.
	ProxyLCPOutcomeRenegotiated
)

// String returns the `proxy-lcp` value `show l2tp session` reports.
func (o ProxyLCPOutcome) String() string {
	switch o {
	case ProxyLCPOutcomeNone:
		return "none"
	case ProxyLCPOutcomeAccepted:
		return "accepted"
	case ProxyLCPOutcomeRenegotiated:
		return "renegotiated"
	case ProxyLCPOutcomeUnknown:
		return "unknown"
	}
	return "unknown"
}

func (EventLCPUp) isPPPEvent() {}

// EventLCPDown reports that LCP left Opened. NetworkPhase identifies a network
// lifetime whose resources the transport must withdraw without ending the
// transport. Its consumer calls Acknowledge after that withdrawal; PPP waits
// before processing replacement authentication or NCP packets.
type EventLCPDown struct {
	Birth            subscriberid.L2TPBirth     `json:",omitzero"`
	SubscriberID     string                     `json:",omitempty"`
	NetworkLifetime  l2tpevents.NetworkLifetime `json:"network-lifetime,omitzero"`
	TerminalCounters l2tpevents.TrafficSample   `json:"terminal-counters,omitzero"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control      SessionControl
	TunnelID     uint16
	SessionID    uint16
	Reason       string
	NetworkPhase bool
	done         chan struct{}
}

func (EventLCPDown) isPPPEvent() {}

// Acknowledged observes the original producer-owned acknowledgment channel.
// It is immutable across event copies and grants no acknowledgment authority.
// The zero event returns nil. This getter never locks or waits.
func (e EventLCPDown) Acknowledged() <-chan struct{} {
	return e.done
}

// Acknowledge releases the PPP session after its network lifetime is withdrawn.
// The single transport consumer owns this acknowledgment.
func (e EventLCPDown) Acknowledge() {
	if e.done != nil {
		close(e.done)
	}
}

// EventSessionUp is emitted when LCP, authentication, and every
// enabled NCP have completed successfully and pppN is configured.
// Spec 6c moves this event from "after auth" to "after NCPs complete"
// so the transport does not declare the session usable until an IP
// address is actually on pppN.
type EventSessionUp struct {
	Birth        subscriberid.L2TPBirth `json:",omitzero"`
	SubscriberID string                 `json:",omitempty"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
	// MTU is the IP MTU configured on pppN for this network lifetime: the
	// LCP transmit limit, lowered to an accepted RADIUS Framed-MTU. Always
	// at least MinIPv4MRU on a published event.
	MTU uint16
}

func (EventSessionUp) isPPPEvent() {}

// EventSessionParamsChanged takes the place of a second EventSessionUp: it
// is emitted when an established session's LCP renegotiation has reopened
// LCP and every enabled NCP and pppN carries the renegotiated parameters
// again. The session it reports is the one EventSessionUp already announced,
// with its identity, addresses and network lifetime kept. It is a PPP driver
// event for the owning transport alone: the transport updates its own session
// record (the pppN MTU) and publishes nothing on the bus, because no
// subscriber-level fact changed. It needs no acknowledgment.
type EventSessionParamsChanged struct {
	Birth        subscriberid.L2TPBirth `json:",omitzero"`
	SubscriberID string                 `json:",omitempty"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
	// MTU is the IP MTU configured on pppN after the renegotiation, under the
	// same rule as EventSessionUp.MTU.
	MTU uint16
}

func (EventSessionParamsChanged) isPPPEvent() {}

// EventSessionIPAssigned is emitted after one NCP (IPCP or IPv6CP)
// has successfully completed negotiation and ze has either programmed
// the pppN interface (IPv4) or noted the negotiated identifier (IPv6).
// The L2TP subsystem reacts by injecting the subscriber route into the
// redistribute path (wired in spec-l2tp-7-subsystem).
// Its single transport consumer calls Acknowledge after synchronous publication,
// including the accounting baseline capture. PPP waits before enabling forwarding.
//
// For family=ipv4: Local and Peer are populated with the 32-bit
// addresses, DNSPrimary / DNSSecondary are optional (may be the zero
// netip.Addr), InterfaceID is zero-valued.
//
// For family=ipv6: InterfaceID holds the 8-byte EUI-64 interface
// identifier negotiated with the peer; Local / Peer / DNSPrimary /
// DNSSecondary are zero-valued. Ze does not assign a /64 via IPv6CP
// (DHCPv6-PD and SLAAC are out of umbrella scope). onNCPOpened (ncp.go)
// does not emit this event at all for family=ipv6 when the peer's
// identifier was never negotiated (session.go:
// peerInterfaceIDNegotiated): there is no identifier to carry.
type EventSessionIPAssigned struct {
	Birth            subscriberid.L2TPBirth     `json:",omitzero"`
	SubscriberID     string                     `json:",omitempty"`
	NetworkLifetime  l2tpevents.NetworkLifetime `json:"network-lifetime,omitzero"`
	BaselineCounters l2tpevents.TrafficSample   `json:"baseline-counters,omitzero"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
	// Username is the accepted authentication request's principal.
	// Explicit no-auth admission leaves it empty.
	Username string
	// FramedRoutes contains the exact authenticated profile for this network.
	// PPPoE announces it from here; L2TP announces the actor's metadata copy
	// of the same Access-Accept. The session installs its IPv4 routes after
	// this assignment, once the interface is up (activateNetwork), and a
	// refused route fails the session.
	FramedRoutes []l2tpevents.FramedRoute `json:",omitempty"`
	Family       AddressFamily
	Local        netip.Addr
	Peer         netip.Addr
	DNSPrimary   netip.Addr
	DNSSecondary netip.Addr
	InterfaceID  [8]byte
	done         chan struct{}
}

func (EventSessionIPAssigned) isPPPEvent() {}

// Acknowledged observes the original producer-owned acknowledgment channel.
// It is immutable across event copies and grants no acknowledgment authority.
// The zero event returns nil. This getter never locks or waits.
func (e EventSessionIPAssigned) Acknowledged() <-chan struct{} {
	return e.done
}

// Acknowledge releases PPP after the assignment's synchronous publication.
// The single transport consumer owns this acknowledgment.
func (e EventSessionIPAssigned) Acknowledge() {
	if e.done != nil {
		close(e.done)
	}
}

// EventSessionIPReleased is emitted when one NCP (IPCP or IPv6CP) leaves
// Opened while LCP stays Opened, after the session withdrew that family from
// pppN: for IPv4 the framed routes and the address, with the IPv4 NP mode set
// to drop; for IPv6 the IPv6 service. The other family is untouched. The
// transport removes the family from what it announces (the redistribution
// feed, the subscriber registry, accounting); a later EventSessionIPAssigned
// for the same family is the reinstall. It needs no acknowledgment: the
// kernel already stopped carrying the family before it was published.
//
// LCP leaving Opened is never a pair of releases: EventLCPDown withdraws the
// whole network lifetime.
type EventSessionIPReleased struct {
	Birth           subscriberid.L2TPBirth     `json:",omitzero"`
	SubscriberID    string                     `json:",omitempty"`
	NetworkLifetime l2tpevents.NetworkLifetime `json:"network-lifetime,omitzero"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
	Family    AddressFamily
}

func (EventSessionIPReleased) isPPPEvent() {}

// EventSessionDown is emitted at most once per session goroutine that
// WAS running: when it exits for any reason (local error,
// Manager.StopSession call, auth/NCP failure), or earlier, when LCP
// reaches Stopped after the peer's Terminate-Request and signals
// This-Layer-Finished while the goroutine keeps answering a new
// Configure-Request until the transport's teardown ends it. The
// transport should send a CDN and release its session state.
//
// Distinct from EventSessionRejected: a SessionDown implies the
// session was at least accepted and a goroutine was spawned.
//
// Reason is human-readable for logs. The transport MUST NOT parse
// reason for control flow -- use the event type to discriminate.
//
// Cause is the machine-readable half of the same fact: the RFC 2866
// Section 5.10 value that is true of this exit, which the transport
// carries to RADIUS accounting as Acct-Terminate-Cause. Every emitter
// sets it; an exit ze cannot attribute names NAS Error rather than
// guessing a more specific cause.
type EventSessionDown struct {
	Birth            subscriberid.L2TPBirth     `json:",omitzero"`
	SubscriberID     string                     `json:",omitempty"`
	NetworkLifetime  l2tpevents.NetworkLifetime `json:"network-lifetime,omitzero"`
	TerminalCounters l2tpevents.TrafficSample   `json:"terminal-counters,omitzero"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
	Reason    string
	Cause     l2tpevents.TerminateCause
	// FramedRoutesRefused is how many framed routes the accepted RADIUS
	// profile held when PPP ended the session because they exceed
	// l2tpevents.FramedRoutesMax. Zero means another reason ended it. The
	// extraction keeps one route past the limit, so the server sent at least
	// this many. No assignment carries a refused profile, so the transport
	// MUST report this count itself (l2tp.ReportFramedRouteRefusal).
	FramedRoutesRefused int `json:"framed-routes-refused,omitempty"`
}

func (EventSessionDown) isPPPEvent() {}

// EventEchoRTT is emitted when an LCP Echo-Reply is received,
// carrying the round-trip time measured from the most recent
// Echo-Request. The L2TP reactor relays this to the EventBus
// for CQM aggregation (spec-l2tp-9-observer).
type EventEchoRTT struct {
	Birth        subscriberid.L2TPBirth `json:",omitzero"`
	SubscriberID string                 `json:",omitempty"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
	RTT       time.Duration
}

func (EventEchoRTT) isPPPEvent() {}

// EventEchoUnsupported is emitted when Ze stops its LCP echo probes because the
// peer Code-Rejected Echo-Request, a Code the peer does not implement. No
// EventEchoRTT follows it, and it comes again after each LCP renegotiation of
// the session. The L2TP reactor tells the CQM observer, which then does not
// count the answers that never come as loss.
type EventEchoUnsupported struct {
	Birth        subscriberid.L2TPBirth `json:",omitzero"`
	SubscriberID string                 `json:",omitempty"`
	// Control identifies this exact admitted worker; numeric fields are labels.
	Control   SessionControl
	TunnelID  uint16
	SessionID uint16
}

func (EventEchoUnsupported) isPPPEvent() {}

// EventSessionRejected is emitted when a StartSession is refused
// before any per-session goroutine starts. The refusal reasons are
// transport bugs or StartSession hygiene problems: missing ownership or
// frame delivery, a duplicate canonical subscriber identity, etc.
//
// The refused request started no PPP worker. If ExistingSession is true,
// the transport MUST leave that key's admitted session intact. Otherwise
// the transport may clear the refused attempt's in-flight tracking and
// release its transport resources without assuming any established PPP
// FSM or authentication state.
//
// Reason is human-readable for logs.
type EventSessionRejected struct {
	Birth        subscriberid.L2TPBirth `json:",omitzero"`
	SubscriberID string                 `json:",omitempty"`
	// Attempt binds the refused transfer; no PPP worker was admitted for it.
	Attempt   SessionAttempt
	TunnelID  uint16
	SessionID uint16
	Reason    string
	// ExistingSession means this incoming key was already admitted when
	// the request was refused. The transport MUST preserve that session.
	// Reusing an owner under a different, inactive key leaves this false.
	ExistingSession bool
}

func (EventSessionRejected) isPPPEvent() {}

// Cancel stops only the worker that published this assignment. It sends no
// success acknowledgment and never targets a transport key's current occupant.
// False means a manually constructed event carries no admitted capability.
func (event EventSessionIPAssigned) Cancel() bool {
	return event.Control.Cancel()
}

// Cancel stops only the worker waiting for this network withdrawal. The exact
// worker and no-success-acknowledgment contract is the assignment contract.
func (event EventLCPDown) Cancel() bool {
	return event.Control.Cancel()
}

// bindEventControl stamps the admitted capability and cached identity at the
// central producer. Call-site literals cannot substitute another admission's
// control or metadata.
func (session *pppSession) bindEventControl(event Event) Event {
	switch value := event.(type) {
	case EventLCPUp:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventLCPDown:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventSessionUp:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventSessionParamsChanged:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventSessionIPAssigned:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventSessionIPReleased:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventSessionDown:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventEchoRTT:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventEchoUnsupported:
		value.Birth = session.l2tpBirth
		value.SubscriberID = session.subscriberID
		value.Control = session.control
		return value
	case EventSessionRejected:
		// A refusal has no admitted worker; preserve its incoming facts.
		return value
	}
	panic("BUG: unregistered PPP lifecycle event")
}
