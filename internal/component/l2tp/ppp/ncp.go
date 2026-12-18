// Design: docs/research/l2tpv2-ze-integration.md -- NCP coordinator
// RFC: standards/rfc/short/rfc1661.md -- RFC 1661 Section 5.4 (Configure-Reject), Section 6 (Configuration Option Length and Data handling)
// Related: ip_events.go -- EventIPRequest + ipResponseMsg (handler boundary)
// Related: session.go -- pppSession NCP state fields
// Related: session_run.go -- runAuthPhase hands off to runNCPPhase
// Related: ipcp.go -- IPCP option codec
// Related: ipv6cp.go -- IPv6CP option codec + interface-id generator
// Related: ppp_fsm.go -- RFC 1661 §4 FSM reused by every NCP

package ppp

import (
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
)

// defaultIPTimeout bounds the time between emitting EventIPRequest and
// observing both (a) the handler's IPResponse and (b) the FSM reaching
// Opened. Spec-l2tp-6c-ncp AC-17 mandates a default.
const defaultIPTimeout = 30 * time.Second

// runNCPPhase settles every enabled NCP's initial negotiation, programs the pppN
// interface for opened IPv4, and emits EventSessionIPAssigned per opened family.
// A normally terminated NCP leaves independent network protocols available.
// Returns true once every enabled NCP is settled and at least one is Opened,
// so the caller's EventSessionUp always carries a network protocol. Returns
// false on failure, stop, or an LCP interruption, and when the no-NCP bound
// (ncp_bound.go) expires with no enabled NCP Opened, which fails a session not
// yet established with NAS Error and sends no LCP Terminate-Request, and
// closes an established session's renegotiated link (closeIdleLink, Idle
// Timeout). The caller MUST resume the session loop for a nonterminal LCP
// transition. An established session's renegotiated phase asks the handlers
// for no address: it reopens on the kept ones (renegotiateNCP).
//
// AC-15: when both NCPs are disabled the session reaches EventSessionUp
// immediately after this helper returns true (logged as a config
// observation, not a crash). Such a session enables no NCP, so the no-NCP
// bound and the Opened requirement do not apply to it.
//
// Deviation from AC-2 (spec text): AC-2 states the initial IPCP
// CONFREQ carries IP-Address=0.0.0.0, which matches LAC-client
// behavior. In LNS role ze assigns addresses, so ze emits
// EventIPRequest on NCP start and the FIRST CONFREQ already carries
// the assigned local address. The Deviations section of the spec
// records this choice.
func (s *pppSession) runNCPPhase() bool {
	lcpState := s.currentState()
	// RFC 1661 Section 3.5: "Advancement from the Authentication phase to
	// the Network-Layer Protocol phase MUST NOT occur until authentication
	// has completed." The caller MUST finish authentication before entering
	// here; resetNCP MUST clear this permission when LCP goes down.
	s.ncpStarted = true
	ipcpEnabled := !s.disableIPCP
	ipv6cpEnabled := !s.disableIPv6CP
	// A RADIUS Framed-MTU below 1280 sets pppN below the IPv6 minimum
	// (framedMTUBelowIPv6). Checked before the link MRU so the operator reads
	// the cause that applies, which the profile fixes and the peer does not.
	if ipv6cpEnabled {
		if s.framedMTUBelowIPv6() {
			s.reportFramedMTUBlocksIPv6()
			ipv6cpEnabled = false
			if !ipcpEnabled {
				s.fail("IPv6CP cannot start with a RADIUS Framed-MTU below 1280 and IPCP is disabled; send a Framed-MTU of at least 1280 in the subscriber's RADIUS profile")
				return false
			}
		}
	}
	// RFC 5072 Section 2: "PPP links supporting IPv6 MUST allow the
	// information field to be at least as large as the minimum link MTU
	// size required for IPv6 [2]."
	if ipv6cpEnabled && !s.ipv6MRUSupported() {
		// Keep the independent IPv4 NCP usable without claiming IPv6
		// service over a smaller negotiated link.
		s.logger.Warn("ppp: IPv6CP disabled because the negotiated MRU is below 1280; configure the peer MRU to at least 1280 for IPv6 service",
			"peer-mru", s.negotiatedMRU, "local-mru", s.localMRU, "session-mru", s.maxMRU)
		ipv6cpEnabled = false
		if !ipcpEnabled {
			s.fail("IPv6CP cannot start with negotiated MRU below 1280 and IPCP is disabled; configure the peer MRU to at least 1280")
			return false
		}
	}

	if !ipcpEnabled && !ipv6cpEnabled {
		s.logger.Warn("ppp: both NCPs disabled, skipping NCP phase")
		return true
	}

	// The phase starts with no enabled NCP Opened, so the no-NCP bound starts
	// with it. RFC 1661 Section 3.7
	s.armNoNCPBound()

	if ipcpEnabled {
		// An established session's renegotiated IPCP reopens on the
		// addresses it holds (renegotiateNCP kept them): asking the handler
		// again would allocate a second address for the same session.
		if !s.keptIPv4Addresses() {
			if !s.requestIPCPAddresses() {
				return false
			}
		}
		s.logger.Info("ppp: IPCP addresses obtained, starting NCP FSM")
		if !s.startNCP(AddressFamilyIPv4) {
			return false
		}
		s.logger.Info("ppp: IPCP FSM started, entering loop", "state", s.ipcpState.String())
	}
	if ipv6cpEnabled {
		ok, declined := true, false
		// The renegotiated IPv6CP of an established session reopens on its
		// kept interface identifiers, like IPCP above.
		if !s.keptIPv6InterfaceID() {
			ok, declined = s.requestIPv6CPInterfaceID()
		}
		if !ok {
			return false
		}
		if declined {
			// The handler has no IPv6 for this session (e.g. an
			// IPv4-only pool). Drop IPv6CP and continue with IPv4 only;
			// an independent NCP must not tear down a good session.
			s.disableIPv6CP = true
			ipv6cpEnabled = false
			if !ipcpEnabled {
				// A pool-declined family counts as never enabled, so this
				// session enables no NCP: it is outside the no-NCP bound and
				// the Opened requirement, and comes up at once, as a session
				// with both NCPs disabled by configuration does.
				s.cancelNoNCPBound()
				return true
			}
		} else if !s.startNCP(AddressFamilyIPv6) {
			return false
		}
	}

	timeout := s.noNCPTimeout()
	timer := time.NewTimer(timeout)
	timer.Stop()
	var convergence <-chan time.Time
	defer timer.Stop()

	for {
		if s.currentState() != lcpState {
			return false
		}
		opened := s.anyNCPOpened()
		// EventSessionUp needs a network protocol: a phase whose families
		// all finished with none Opened waits for a reopen, within the
		// no-NCP bound, rather than coming up with nothing to carry.
		if opened {
			if s.ncpsComplete(ipcpEnabled, ipv6cpEnabled) {
				return true
			}
		}
		if s.ncpInitialNegotiationPending(ipcpEnabled, ipv6cpEnabled) {
			if convergence == nil {
				// A new Configure lifetime gets a fresh overall bound.
				// Replies within it MUST NOT restart that bound.
				timer.Reset(timeout)
				convergence = timer.C
			}
		} else {
			// Termination grace belongs to the family Restart timers.
			// Nil disables this select arm until Configure resumes.
			timer.Stop()
			convergence = nil
		}
		// The convergence bound runs beside an Opened NCP only. While no
		// enabled NCP is Opened the no-NCP bound alone limits the phase;
		// the convergence timer keeps its arm time for when one opens.
		convergenceExpiry := convergence
		if !opened {
			convergenceExpiry = nil
		}
		select {
		case <-s.stopCh:
			s.sendEvent(EventSessionDown{
				TunnelID:  s.tunnelID,
				SessionID: s.sessionID,
				Reason:    "driver stopped during NCP phase",
				Cause:     l2tpevents.TerminateCauseNASRequest,
			})
			return false
		case <-s.sessStop:
			s.sendEvent(EventSessionDown{
				TunnelID:  s.tunnelID,
				SessionID: s.sessionID,
				Reason:    "session stopped during NCP phase",
				Cause:     l2tpevents.TerminateCauseNASRequest,
			})
			return false
		case <-convergenceExpiry:
			var tb textbuf.Buffer
			s.fail(tb.Str("ncp: timeout after ").Str(timeout.String()).String())
			return false
		case <-s.noNCPBoundChannel():
			if s.sessionUpSent {
				// An established session's renegotiated NCP phase opened
				// nothing: the session was up, so it ends as after
				// session-up, with an LCP Terminate-Request and Idle
				// Timeout. RFC 1661 Section 3.7
				s.closeIdleLink()
				return false
			}
			// No enabled NCP Opened for one no-NCP bound in the NCP phase:
			// the session never came up, so it fails as a negotiation
			// timeout, with no LCP Terminate-Request.
			var tb textbuf.Buffer
			s.fail(tb.Str("ncp: timeout after ").Str(timeout.String()).Str(" with no NCP opened").String())
			return false
		case <-s.ncpRestartChannel(AddressFamilyIPv4):
			if s.handleNCPRestartTimeout(AddressFamilyIPv4) {
				return false
			}
		case <-s.ncpRestartChannel(AddressFamilyIPv6):
			if s.handleNCPRestartTimeout(AddressFamilyIPv6) {
				return false
			}
		case frame, ok := <-s.framesIn:
			if !ok {
				s.sendEvent(EventSessionDown{
					TunnelID:  s.tunnelID,
					SessionID: s.sessionID,
					Reason:    "chan fd closed during NCP phase",
					Cause:     l2tpevents.TerminateCauseNASError,
				})
				return false
			}
			s.logger.Debug("ppp: NCP loop got frame", "len", len(frame))
			term := s.handleFrame(frame)
			putFrameBuf(frame)
			if term {
				return false
			}
		}
	}
}

// ncpsComplete reports whether every enabled NCP has opened or terminated its
// negotiation. An independent NCP's normal closure must not strand an opened
// family in the initial convergence wait and later terminate the whole link.
func (s *pppSession) ncpsComplete(ipcpEnabled, ipv6cpEnabled bool) bool {
	if ipcpEnabled && !s.ncpSettled(AddressFamilyIPv4) {
		return false
	}
	if ipv6cpEnabled && !s.ncpSettled(AddressFamilyIPv6) {
		return false
	}
	return true
}

// ncpSettled reports whether one enabled NCP has opened or finished. An NCP
// the peer Protocol-Rejected sits in Starting, which ncpNegotiationSettled
// cannot tell from an NCP not yet started, so the rejection record decides
// for it: the NCP will send nothing more until LCP renegotiates.
func (s *pppSession) ncpSettled(family AddressFamily) bool {
	if *s.ncpProtocolRejected(family) {
		return true
	}
	return ncpNegotiationSettled(s.ncpState(family))
}

func ncpNegotiationSettled(state LCPState) bool {
	return state == LCPStateOpened || state == LCPStateClosed || state == LCPStateStopped
}

// ncpProtocolRejected answers the record that the peer Protocol-Rejected the
// family's NCP in this LCP lifetime (stopRejectedNCP sets it, resetNCP
// clears it).
func (s *pppSession) ncpProtocolRejected(family AddressFamily) *bool {
	switch family {
	case AddressFamilyIPv4:
		return &s.ipcpProtocolRejected
	case AddressFamilyIPv6:
		return &s.ipv6cpProtocolRejected
	default:
		panic("BUG: unknown NCP address family")
	}
}

// stopRejectedNCP raises the RFC 1661 Down event on the NCP of family, which
// the peer named in a Protocol-Reject received in LCP Opened, and records the
// rejection for the NCP-phase settle. It reports whether the session must end,
// which only a failed withdrawal from Opened causes.
//
// RFC 1661 Section 4.3: "The RXJ+ event arises when the rejected value is
// acceptable, such as a Code-Reject of an extended code, or a Protocol-Reject
// of a NCP.  These are within the scope of normal operation.  The
// implementation MUST stop sending the offending packet type."
//
// LCP itself keeps RXJ+, which leaves Opened unchanged; the stop is the named
// NCP's. RFC 1661 is silent on which event that NCP takes, so Ze follows pppd
// v2.5.5, whose ipcp_protrej and ipv6cp_protrej call fsm_lowerdown, the Down
// event: from Opened the tld withdrawal (withdrawNCPFamily, the family
// release) then Starting; from Stopping, Req-Sent, Ack-Rcvd and Ack-Sent
// Starting with the Restart timer canceled (applyNCPTransition stops it in
// every state whose timer does not run); from Stopped tls then Starting; from
// Closed and Closing Initial. Starting and Initial take no receive event, so
// no packet of the protocol leaves until LCP renegotiates.
//
// An NCP already in Initial or Starting has nothing to stop: the Down event
// leaves it unchanged, as pppd's fsm_lowerdown does in those states, and the
// rejection is not recorded, so an NCP Ze has not started yet still starts.
func (s *pppSession) stopRejectedNCP(family AddressFamily) bool {
	current := s.ncpState(family)
	transition := LCPDoTransition(current, LCPEventDown)
	if transition.NewState == current && len(transition.Actions) == 0 {
		s.logger.Debug("ppp: Protocol-Reject names an NCP that is not running, nothing to stop",
			"family", family.String(), "state", current.String())
		return false
	}
	// The record precedes the transition: a tld whose withdrawal fails ends
	// the session, and the record then reads true for whatever observes it.
	*s.ncpProtocolRejected(family) = true
	s.logger.Info("ppp: peer Protocol-Rejected the NCP, stopped until LCP renegotiates",
		"family", family.String(), "state", current.String())
	return s.applyNCPTransition(family, current, transition, LCPPacket{})
}

// requestIPCPAddresses emits EventIPRequest for IPv4 and waits for the
// handler's IPResponse, storing local/peer/DNS into per-session state.
// Returns false on reject, timeout, or stop.
func (s *pppSession) requestIPCPAddresses() bool {
	req := EventIPRequest{
		TunnelID:  s.tunnelID,
		SessionID: s.sessionID,
		Family:    AddressFamilyIPv4,
	}
	msg, ok := s.awaitIPDecision(req, AddressFamilyIPv4)
	if !ok {
		return false
	}
	if !msg.accept {
		var tb textbuf.Buffer
		s.fail(tb.Str("ipcp: handler rejected: ").Str(msg.reason).String())
		return false
	}
	if !msg.local.Is4() {
		s.fail("ipcp: handler response missing IPv4 addresses")
		return false
	}
	if !msg.peerNegotiated && !msg.peer.Is4() {
		s.fail("ipcp: handler response missing IPv4 addresses")
		return false
	}
	s.localIPv4 = msg.local
	s.peerIPv4Selectable = msg.peerNegotiated
	if msg.peerNegotiated {
		// RFC 2865 Section 5.8: peer selects its own IPv4 address via IPCP;
		// keep peerIPv4 unset until an IPCP Configure-Request is accepted for
		// Configure-Ack.
		s.peerIPv4 = netip.Addr{}
		s.checkPeerIPv4 = msg.checkPeerIPv4
		s.admitPeerIPv4 = msg.admitPeerIPv4
		s.releasePeerIPv4 = msg.releasePeerIPv4
	} else {
		s.peerIPv4 = msg.peer
		s.checkPeerIPv4 = nil
		s.admitPeerIPv4 = nil
		s.releasePeerIPv4 = nil
	}
	s.dnsPrimary = msg.dnsPrimary
	s.dnsSecondary = msg.dnsSecondary
	return true
}

// requestIPv6CPInterfaceID generates a local 8-byte identifier (crypto/
// rand), emits EventIPRequest for IPv6, and honors a non-zero
// PeerInterfaceID override from the handler.
//
// Returns (ok, declined):
//   - ok=false: hard failure (interface-id generation, IP-decision
//     timeout, or stop); the caller tears the session down.
//   - declined=true: the handler has no IPv6 to offer this session (e.g.
//     an IPv4-only pool). IPv6CP is an independent NCP (RFC 5072; RFC
//     1661 §2 runs each Network-Layer Protocol separately), so the
//     caller drops IPv6CP and keeps an otherwise-good IPv4 session
//     rather than failing the whole session.
func (s *pppSession) requestIPv6CPInterfaceID() (ok, declined bool) {
	id, err := generateIPv6CPInterfaceID()
	if err != nil {
		var tb textbuf.Buffer
		s.fail(tb.Str("ipv6cp: interface-id generation: ").Err(err).String())
		return false, false
	}
	s.localInterfaceID = id
	req := EventIPRequest{
		TunnelID:  s.tunnelID,
		SessionID: s.sessionID,
		Family:    AddressFamilyIPv6,
	}
	msg, ok := s.awaitIPDecision(req, AddressFamilyIPv6)
	if !ok {
		return false, false
	}
	if !msg.accept {
		s.logger.Info("ppp: IPv6CP declined by handler, continuing IPv4-only",
			"reason", msg.reason)
		return true, true
	}
	if msg.hasPeerInterface {
		// The address handler is asserting the peer's identifier, not
		// IPv6CP negotiating it, but it is an equally trustworthy
		// origin for the value (session.go: peerInterfaceIDNegotiated).
		s.peerInterfaceID = msg.peerInterfaceID
		s.peerInterfaceIDNegotiated = true
	}
	return true, false
}

// awaitIPDecision emits req on ipEventsOut and waits for a matching-
// family response on its own channel, bounded by s.ipTimeout. Driver.IPResponse
// rejects another family before it can consume this request's answer slot.
func (s *pppSession) awaitIPDecision(req EventIPRequest, family AddressFamily) (ipResponseMsg, bool) {
	req.SubscriberID = s.subscriberID
	req.Control = s.control
	req.Family = family
	req.pending = newIPRequest(s.control, s.subscriberID, family)
	s.ipRequest = req.pending
	defer func() {
		req.pending.retire()
		if s.ipRequest == req.pending {
			s.ipRequest = nil
		}
	}()
	select {
	case s.ipEventsOut <- req:
	case <-s.stopCh:
		return ipResponseMsg{}, false
	case <-s.sessStop:
		return ipResponseMsg{}, false
	}
	timeout := s.ipTimeout
	if timeout <= 0 {
		timeout = defaultIPTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case decision := <-req.pending.answers:
			if decision.family != family {
				s.logger.Warn("ppp: IP response for wrong family dropped",
					"want", family.String(), "got", decision.family.String())
				continue
			}
			return decision, true
		case <-s.stopCh:
			return ipResponseMsg{}, false
		case <-s.sessStop:
			return ipResponseMsg{}, false
		case <-timer.C:
			var tb textbuf.Buffer
			s.fail(tb.Str(family.String()).Str(": ip-response timeout after ").Str(timeout.String()).String())
			return ipResponseMsg{}, false
		}
	}
}

// startNCP drives the NCP FSM from Closed to ReqSent (synthetic Open)
// and sends the first CONFREQ.
func (s *pppSession) startNCP(family AddressFamily) bool {
	tr := LCPDoTransition(LCPStateClosed, LCPEventOpen)
	return !s.applyNCPTransition(family, LCPStateClosed, tr, LCPPacket{})
}

// setNCPState writes the per-family FSM state back into the session. It is
// the one NCP state edge, so the no-NCP bound follows it (trackNoNCPBound).
func (s *pppSession) setNCPState(family AddressFamily, st LCPState) {
	wasOpened := s.anyNCPOpened()
	switch family {
	case AddressFamilyIPv4:
		s.ipcpState = st
	case AddressFamilyIPv6:
		s.ipv6cpState = st
	default:
		panic("BUG: unknown NCP address family")
	}
	s.trackNoNCPBound(wasOpened)
}

// ncpState reads the per-family FSM state.
func (s *pppSession) ncpState(family AddressFamily) LCPState {
	switch family {
	case AddressFamilyIPv4:
		return s.ipcpState
	case AddressFamilyIPv6:
		return s.ipv6cpState
	default:
		panic("BUG: unknown NCP address family")
	}
}

// nextNCPIdentifier bumps the per-family identifier counter and
// returns the new value. RFC 1661 §5.1 requires a distinct Identifier
// per outgoing Configure-Request.
func (s *pppSession) nextNCPIdentifier(family AddressFamily) uint8 {
	switch family {
	case AddressFamilyIPv4:
		s.ipcpIdentifier++
		return s.ipcpIdentifier
	case AddressFamilyIPv6:
		s.ipv6cpIdentifier++
		return s.ipv6cpIdentifier
	default:
		panic("BUG: unknown NCP address family")
	}
}

// ncpProto returns the PPP protocol value for a family.
func ncpProto(family AddressFamily) uint16 {
	switch family {
	case AddressFamilyIPv4:
		return ProtoIPCP
	case AddressFamilyIPv6:
		return ProtoIPv6CP
	default:
		panic("BUG: unknown NCP address family")
	}
}

// handleIPCPPacket advances the IPCP FSM for one received packet.
// RFC 1332 §3 reuses the LCP transition table; only the option codec
// and the Protocol field differ.
func (s *pppSession) handleIPCPPacket(pkt LCPPacket) bool {
	s.logger.Debug("ppp: IPCP rx", "code", LCPCodeName(pkt.Code), "id", pkt.Identifier, "len", len(pkt.Data))
	return s.handleNCPPacket(AddressFamilyIPv4, pkt, isKnownIPCPOption,
		s.evalIPCPRequest, s.absorbIPCPNak, s.absorbIPCPReject)
}

// handleIPv6CPPacket advances the IPv6CP FSM for one received packet.
// RFC 5072 §4 reuses the LCP transition table.
func (s *pppSession) handleIPv6CPPacket(pkt LCPPacket) bool {
	return s.handleNCPPacket(AddressFamilyIPv6, pkt, isKnownIPv6CPOption,
		s.evalIPv6CPRequest, s.absorbIPv6CPNak, s.absorbIPv6CPReject)
}

// ncpRequestVerdict is what a received Configure-Request earns. A bool
// carries only the first two: RFC 1661 Section 6 has a third answer
// for a packet whose options do not fit inside it, and that answer is
// no answer at all.
type ncpRequestVerdict uint8

const (
	// ncpRequestAcceptable feeds the FSM an RCR+, which Acks.
	ncpRequestAcceptable ncpRequestVerdict = iota
	// ncpRequestUnacceptable feeds the FSM an RCR-, which Naks or Rejects.
	ncpRequestUnacceptable
	// ncpRequestDiscard feeds the FSM nothing: the packet is invalid and
	// is dropped without a reply and without a state change.
	ncpRequestDiscard
)

// ncpReplyVerdict is what a received Configure-Nak or Configure-Reject earned.
//
// A bool carries two of the three answers and no more, which is how a parse
// failure came to be reported as a peer rejection of a mandatory option: the
// same true meant "the peer refused something ze must have" and "ze could not
// read the packet", and the second tore the session down under the first
// one's error message.
type ncpReplyVerdict uint8

const (
	// ncpReplyAbsorbed: the packet is valid, so the FSM receives RCN.
	ncpReplyAbsorbed ncpReplyVerdict = iota
	// ncpReplyDiscard: the packet is invalid. RFC 1661 Section 4.3 says of
	// the RCN event: "An out of sequence or otherwise invalid packet is
	// silently discarded." No reply, no state change, no teardown.
	ncpReplyDiscard
	// ncpReplyFatal: the packet is valid and rejects an option the family
	// cannot run without, so the session ends.
	ncpReplyFatal
)

// validNCPReply correlates replies before their options can change NCP state.
// RFC 1661 Section 5.2: "On reception of a Configure-Ack, the Identifier
// field MUST match that of the last transmitted Configure-Request.
// Additionally, the Configuration Options in a Configure-Ack MUST exactly
// match those of the last transmitted Configure-Request. Invalid packets
// are silently discarded." Sections 5.3 and 5.4 require the same Identifier
// match for Nak and Reject. ValidateLCPReply also checks Reject subsets;
// its Nak option rules are LCP-specific, so NCP Naks use their family parser.
func (s *pppSession) validNCPReply(family AddressFamily, pkt LCPPacket) bool {
	var requestID uint8
	var requestData []byte
	switch family {
	case AddressFamilyIPv4:
		if !s.lastIPCPRequestSent {
			return false
		}
		requestID = s.lastIPCPRequestID
		requestData = s.lastIPCPRequest[:s.lastIPCPRequestLen]
	case AddressFamilyIPv6:
		if !s.lastIPv6CPRequestSent {
			return false
		}
		requestID = s.lastIPv6CPRequestID
		requestData = s.lastIPv6CPRequest[:s.lastIPv6CPRequestLen]
	default:
		panic("BUG: unknown NCP address family")
	}
	// RFC 1661 Section 5.3: "On reception of a Configure-Nak, the
	// Identifier field MUST match that of the last transmitted
	// Configure-Request. Invalid packets are silently discarded."
	if pkt.Code == LCPConfigureNak {
		return pkt.Identifier == requestID
	}
	return ValidateLCPReply(pkt, requestID, requestData)
}

// handleNCPPacket is the family-generic FSM driver. known and the three
// callbacks encode the per-family option semantics (which option Types the
// family recognizes, which Reqs are acceptable, which Nak suggestions to
// absorb, which Rejects are fatal).
// absorbReject returns ncpReplyFatal to tear the session down (spec AC-16).
func (s *pppSession) handleNCPPacket(
	family AddressFamily,
	pkt LCPPacket,
	known func(uint8) bool,
	evalRequest func(LCPPacket) ncpRequestVerdict,
	absorbNak func(LCPPacket) ncpReplyVerdict,
	absorbReject func(LCPPacket) ncpReplyVerdict,
) bool {
	cur := s.ncpState(family)

	// RFC 1661 Section 6: "When the Data field is indicated by the Length
	// to extend beyond the end of the Information field, the entire packet
	// is silently discarded without affecting the automaton."
	//
	// The sentence sits under the Data field of the Configuration Option
	// format and names no Code, where the Configure-Nak sentence one
	// paragraph above it is scoped to "received in a Configure-Request". So
	// it binds every packet whose Data field carries Configuration Options,
	// not the request alone. RFC 1332 Section 3 and RFC 5072 Section 4 both
	// adopt that option format, so it binds IPCP and IPv6CP as it binds LCP.
	//
	// The Configure-Request is held to it by evalRequest below, which has to
	// tell the fault apart from an unacceptable value to pick its verdict.
	// The three reply codes need no verdict, so they are held to it here.
	switch pkt.Code {
	case LCPConfigureAck, LCPConfigureNak, LCPConfigureReject:
		if !s.validNCPReply(family, pkt) {
			return false
		}
		if scanNCPOptions(pkt.Data, known) == ncpOptionsTruncated {
			s.logger.Debug("ppp: NCP reply silently discarded, options do not fit the packet",
				"family", family.String(),
				"state", cur.String(),
				"code", LCPCodeName(pkt.Code),
				"id", pkt.Identifier,
				"len", len(pkt.Data))
			return false
		}
	}

	optsBad := false
	if pkt.Code == LCPConfigureRequest {
		switch evalRequest(pkt) {
		case ncpRequestDiscard:
			// RFC 1661 Section 6: "When the Data field is indicated by
			// the Length to extend beyond the end of the Information
			// field, the entire packet is silently discarded without
			// affecting the automaton."
			//
			// The silence is owed twice. Any reply to a packet an
			// off-path sender can forge makes ze a reflector, and this
			// packet is one no conforming peer emits.
			s.logger.Debug("ppp: NCP Configure-Request silently discarded",
				"family", family.String(),
				"state", cur.String(),
				"id", pkt.Identifier,
				"len", len(pkt.Data))
			return false
		case ncpRequestUnacceptable:
			optsBad = true
		case ncpRequestAcceptable:
		default:
			panic("BUG: unknown NCP request verdict")
		}
	}

	// RFC 1661 Section 5.3 says of a received Configure-Nak, and Section 5.4
	// of a received Configure-Reject: "Invalid packets are silently
	// discarded." RFC 1661 Section 4.3 says the same of the event both raise:
	// "An out of sequence or otherwise invalid packet is silently discarded."
	//
	// So a Nak or a Reject whose option list does not parse is dropped here,
	// before codeToEvent sees it. Until this branch existed the Reject half
	// reported the parse failure as a peer rejection of a mandatory option and
	// tore the session down, and the Nak half applied nothing but still fed
	// the FSM RCN, which restarts the negotiation from a packet the RFC says
	// never happened.
	if pkt.Code == LCPConfigureNak || pkt.Code == LCPConfigureReject {
		absorb := absorbNak
		if pkt.Code == LCPConfigureReject {
			absorb = absorbReject
		}
		switch absorb(pkt) {
		case ncpReplyDiscard:
			s.logger.Debug("ppp: NCP reply silently discarded, its options do not parse",
				"family", family.String(),
				"state", cur.String(),
				"code", LCPCodeName(pkt.Code),
				"id", pkt.Identifier,
				"len", len(pkt.Data))
			return false
		case ncpReplyFatal:
			var tb textbuf.Buffer
			s.fail(tb.Str(family.String()).Str(": peer Configure-Reject of mandatory option").String())
			return true
		case ncpReplyAbsorbed:
		default:
			panic("BUG: unknown NCP reply verdict")
		}
	}

	// RFC 1332 Section 2.
	ev := ncpCodeToEvent(pkt, optsBad)
	tr := LCPDoTransition(cur, ev)
	s.refusedPeerIPv4 = netip.Addr{}
	if family == AddressFamilyIPv4 && pkt.Code == LCPConfigureRequest &&
		s.peerIPv4Selectable && transitionHasAction(tr, LCPActSCA) {
		proposed, ok := validateNegotiatedPeerIPv4Options(pkt.Data, s.localIPv4)
		if !ok || (s.admitPeerIPv4 != nil && !s.admitPeerIPv4(proposed)) {
			s.refusedPeerIPv4 = proposed
			tr = LCPDoTransition(cur, LCPEventRCRMinus)
		} else {
			s.peerIPv4 = proposed
		}
	}
	if tr.NewState == cur && len(tr.Actions) == 0 {
		s.refusedPeerIPv4 = netip.Addr{}
		s.logger.Debug("ppp: NCP no-op transition",
			"family", family.String(),
			"state", cur.String(),
			"code", LCPCodeName(pkt.Code))
		return false
	}

	stop := s.applyNCPTransition(family, cur, tr, pkt)
	s.refusedPeerIPv4 = netip.Addr{}
	return stop
}

// ncpCodeToEvent maps the Code of a received IPCP or IPv6CP packet to the
// automaton event it raises.
//
// RFC 1332 Section 2: "Only Codes 1 through 7 (Configure-Request,
// Configure-Ack, Configure-Nak, Configure-Reject, Terminate-Request,
// Terminate-Ack and Code-Reject) are used.  Other Codes should be treated as
// unrecognized and should result in Code-Rejects."
//
// RFC 5072 Section 3 says the same of IPv6CP. codeToEvent serves LCP, which
// also owns Codes 8 to 11 (Protocol-Reject, Echo-Request, Echo-Reply and
// Discard-Request), so an NCP packet carrying one of those Codes is RUC here
// before codeToEvent can read it as an LCP maintenance packet. The RUC edge
// is scj, which sendNCPCodeReject answers on the NCP's own protocol.
func ncpCodeToEvent(pkt LCPPacket, optsBad bool) lCPEvent {
	if pkt.Code > LCPCodeReject {
		return LCPEventRUC
	}
	if pkt.Code == LCPCodeReject {
		// RFC 1661 Section 4.3
		return ncpCodeRejectEvent(pkt)
	}
	return codeToEvent(pkt, optsBad)
}

// ncpCodeRejectEvent decides whether a Code-Reject received on IPCP or IPv6CP
// is RXJ+ or RXJ-, from the Code of the packet it rejects (the Code-Reject
// layout is above lcpCodeRejectEvent; pkt.Data[0] is the rejected Code).
//
// RFC 1661 Section 4.3: "The RXJ- event arises when the rejected value is
// catastrophic, such as a Code-Reject of Configure-Request, or a
// Protocol-Reject of LCP!  This event communicates an unrecoverable error
// that terminates the connection."
//
// An NCP uses Codes 1 to 7 alone (RFC 1332 Section 2, quoted above
// ncpCodeToEvent) and sends no other, so a Code-Reject of any of them takes
// away a Code the NCP cannot run without: RXJ-, which stops this NCP and
// leaves LCP and the other NCP running. A Code-Reject of any other Code
// rejects one this NCP never sent, an extended Code with nothing to stop:
// RXJ+. One too short to carry the rejected Code stays RXJ+, as before.
func ncpCodeRejectEvent(pkt LCPPacket) lCPEvent {
	if len(pkt.Data) <= rejectedCodeOffset {
		return LCPEventRXJPlus
	}
	// The rejected Code comes from the wire, an open set: every value not
	// named here is one the NCP never sent, and is RXJ+.
	switch pkt.Data[rejectedCodeOffset] {
	case LCPConfigureRequest, LCPConfigureAck, LCPConfigureNak, LCPConfigureReject,
		LCPTerminateRequest, LCPTerminateAck, LCPCodeReject:
		return LCPEventRXJMinus
	}
	return LCPEventRXJPlus
}

// evalIPCPRequest judges the peer's IPCP Configure-Request.
//
// In normal LNS role Ze assigns the peer's IP-Address, accepting only
// s.peerIPv4 and Nak'ing anything else with s.peerIPv4. When RADIUS returned
// Framed-IP-Address == 0xFFFFFFFF (s.peerIPv4Selectable), RFC 2865 Section 5.8
// lets the peer select its own usable unicast IPv4 address distinct from
// s.localIPv4.
func (s *pppSession) evalIPCPRequest(pkt LCPPacket) ncpRequestVerdict {
	switch scanNCPOptions(pkt.Data, isKnownIPCPOption) {
	case ncpOptionsTruncated:
		// RFC 1661 Section 6: "When the Data field is indicated by the
		// Length to extend beyond the end of the Information field, the
		// entire packet is silently discarded without affecting the
		// automaton."
		return ncpRequestDiscard
	case ncpOptionsUnknownType, ncpOptionsBadLength:
		return ncpRequestUnacceptable
	case ncpOptionsOK:
	default:
		panic("BUG: unknown NCP option scan result")
	}
	opts, err := ParseIPCPOptions(pkt.Data)
	if err != nil {
		// The list frames cleanly, so the fault is one recognized
		// option's own Length or payload width. RFC 1661 Section 6:
		// "If a negotiable Configuration Option is received in a
		// Configure-Request, but with an invalid or unrecognized
		// Length, a Configure-Nak SHOULD be transmitted which includes
		// the desired Configuration Option with an appropriate Length
		// and Data."
		return ncpRequestUnacceptable
	}
	if s.peerIPv4Selectable {
		// RFC 2865 Section 5.8: "The value 0xFFFFFFFF indicates that the NAS
		// Should allow the user to select an address (e.g. Negotiated)."
		// Pure read-only check here; atomic reservation happens in
		// handleNCPPacket only when the FSM transition carries LCPActSCA.
		proposed, ok := validateNegotiatedPeerIPv4Options(pkt.Data, s.localIPv4)
		if !ok {
			return ncpRequestUnacceptable
		}
		if s.checkPeerIPv4 != nil && !s.checkPeerIPv4(proposed) {
			return ncpRequestUnacceptable
		}
	} else if opts.HasIPAddress && opts.IPAddress != s.peerIPv4 {
		return ncpRequestUnacceptable
	}
	// DNS options in peer's CR: peer is requesting DNS values. Accept
	// if they match our configured values. Otherwise the request is
	// unacceptable, and buildNakOrReject answers it: a Nak carrying
	// the server Ze holds, or a Configure-Reject of the option when the
	// session holds no server for that slot.
	if opts.HasPrimary && opts.PrimaryDNS != s.dnsPrimary {
		return ncpRequestUnacceptable
	}
	if opts.HasSecondary && opts.SecondaryDNS != s.dnsSecondary {
		return ncpRequestUnacceptable
	}
	return ncpRequestAcceptable
}

// transitionHasAction reports whether tr includes target among its actions.
func transitionHasAction(tr lCPTransition, target LCPAction) bool {
	return slices.Contains(tr.Actions, target)
}

// validateNegotiatedPeerIPv4Options walks an IPCP Configure-Request option
// list and verifies that at least one IP-Address option is present, every
// IP-Address option carries a usable unicast IPv4 address distinct from local,
// and duplicate IP-Address options do not propose conflicting addresses.
func validateNegotiatedPeerIPv4Options(data []byte, local netip.Addr) (netip.Addr, bool) {
	var first netip.Addr
	var seen bool
	i := 0
	for i < len(data) {
		if len(data)-i < 2 {
			return netip.Addr{}, false
		}
		l := int(data[i+1])
		if l < 2 {
			return netip.Addr{}, false
		}
		if i+l > len(data) {
			return netip.Addr{}, false
		}
		if data[i] == IPCPOptIPAddress {
			addr, err := parseIPCPv4Option(l, data[i+2:i+l])
			if err != nil {
				return netip.Addr{}, false
			}
			if !isValidNegotiatedPeerIPv4(addr, local) {
				return netip.Addr{}, false
			}
			if seen && addr != first {
				return netip.Addr{}, false
			}
			first = addr
			seen = true
		}
		i += l
	}
	if !seen {
		return netip.Addr{}, false
	}
	return first, true
}

var limitedBroadcastIPv4 = netip.AddrFrom4([4]byte{255, 255, 255, 255})

// isValidNegotiatedPeerIPv4 reports whether addr is a usable unicast IPv4
// address distinct from local for a peer-negotiated IPCP session.
func isValidNegotiatedPeerIPv4(addr, local netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	if !addr.Is4() {
		return false
	}
	if addr.IsUnspecified() {
		return false
	}
	if addr.IsLoopback() {
		return false
	}
	if addr.IsMulticast() {
		return false
	}
	if addr.IsLinkLocalUnicast() {
		return false
	}
	// RFC 919: 255.255.255.255 is limited broadcast.
	if addr == limitedBroadcastIPv4 {
		return false
	}
	if addr == local {
		return false
	}
	return true
}

// absorbIPCPNak applies peer's Nak suggestions to per-session state so
// the next CONFREQ reflects them.
func (s *pppSession) absorbIPCPNak(pkt LCPPacket) ncpReplyVerdict {
	opts, err := ParseIPCPOptions(pkt.Data)
	if err != nil {
		return ncpReplyDiscard
	}
	if opts.HasIPAddress {
		s.localIPv4 = opts.IPAddress
	}
	if opts.HasPrimary {
		s.dnsPrimary = opts.PrimaryDNS
	}
	if opts.HasSecondary {
		s.dnsSecondary = opts.SecondaryDNS
	}
	return ncpReplyAbsorbed
}

// absorbIPCPReject returns ncpReplyFatal if the peer rejected IP-Address
// (mandatory per AC-16). DNS rejects are absorbed by clearing the
// option from future CONFREQs.
//
// A Reject whose options do not parse is ncpReplyDiscard, never fatal. RFC
// 1661 Section 5.4: "the Configuration Options in a Configure-Reject MUST be a
// proper subset of those in the last transmitted Configure-Request. Invalid
// packets are silently discarded." An option list ze cannot read is not a
// subset of the one ze sent, so the packet is invalid, and a packet the RFC
// discards cannot also be the peer refusing IP-Address.
func (s *pppSession) absorbIPCPReject(pkt LCPPacket) ncpReplyVerdict {
	opts, err := ParseIPCPOptions(pkt.Data)
	if err != nil {
		return ncpReplyDiscard
	}
	if opts.HasIPAddress {
		return ncpReplyFatal
	}
	if opts.HasPrimary {
		s.dnsPrimary = netip.Addr{}
	}
	if opts.HasSecondary {
		s.dnsSecondary = netip.Addr{}
	}
	return ncpReplyAbsorbed
}

// evalIPv6CPRequest judges the peer's IPv6CP Configure-Request against
// each of the comparison outcomes RFC 5072 Section 4.1 defines for the
// Interface-Identifier option.
//
// RFC 5072 Section 4: "IPV6CP uses the same Configuration Option
// format defined for LCP", so the RFC 1661 Section 6 framing rules
// bind this path exactly as they bind evalIPCPRequest.
func (s *pppSession) evalIPv6CPRequest(pkt LCPPacket) ncpRequestVerdict {
	switch scanNCPOptions(pkt.Data, isKnownIPv6CPOption) {
	case ncpOptionsTruncated:
		// RFC 1661 Section 6: "When the Data field is indicated by the
		// Length to extend beyond the end of the Information field, the
		// entire packet is silently discarded without affecting the
		// automaton."
		return ncpRequestDiscard
	case ncpOptionsUnknownType, ncpOptionsBadLength:
		return ncpRequestUnacceptable
	case ncpOptionsOK:
	default:
		panic("BUG: unknown NCP option scan result")
	}
	opts, err := parseIPv6CPOptions(pkt.Data)
	if err != nil {
		// RFC 1661 Section 6: "If a negotiable Configuration Option is
		// received in a Configure-Request, but with an invalid or
		// unrecognized Length, a Configure-Nak SHOULD be transmitted
		// which includes the desired Configuration Option with an
		// appropriate Length and Data." A second Interface-Identifier
		// option reaches here too: RFC 5072 Section 4.1's "exactly one
		// instance" rule (parseIPv6CPOptions, ipv6cp.go) makes a
		// duplicate as malformed as a bad Length.
		return ncpRequestUnacceptable
	}

	if !opts.HasInterfaceID {
		// RFC 5072 Section 4.1: "If negotiation of the interface
		// identifier is required, and the peer did not provide the
		// option in its Configure-Request, the option SHOULD be
		// appended to a Configure-Nak. ... If the next Configure-
		// Request does not include this option, the peer MUST NOT
		// send another Configure-Nak with this option included. It
		// should assume that the peer's implementation does not
		// support this option." Naked once; Acked from then on so a
		// peer that never sends the option converges instead of being
		// asked forever.
		if s.ipv6cpMissingIdentifierNaked {
			return ncpRequestAcceptable
		}
		s.ipv6cpMissingIdentifierNaked = true
		return ncpRequestUnacceptable
	}

	if !isValidIPv6CPInterfaceID(opts.InterfaceID) {
		// RFC 5072 Section 4.1: "If the two interface identifiers are
		// different but the received interface identifier is zero, a
		// Configure-Nak is sent with a non-zero interface-identifier
		// value suggested for use by the remote peer." and: "If the
		// two interface identifiers are equal to zero, the interface
		// identifier's negotiation MUST be terminated by transmitting
		// the Configure-Reject with the interface-identifier value
		// set to zero." Both land here as unacceptable;
		// buildNakOrReject (below) tells the equal-zero shape apart
		// from the rest to choose Reject over Nak.
		return ncpRequestUnacceptable
	}

	if opts.InterfaceID == s.localInterfaceID {
		// RFC 5072 Section 4.1: "If the two interface identifiers are
		// equal and are not zero, Configure-Nak MUST be sent
		// specifying a different non-zero interface-identifier value
		// suggested for use by the remote peer."
		return ncpRequestUnacceptable
	}

	// RFC 5072 Section 4.1: "If the two interface identifiers are
	// different and the received interface identifier is not zero,
	// the interface identifier MUST be acknowledged, i.e., a
	// Configure-Ack is sent with the requested interface identifier,
	// meaning that the responding peer agrees with the interface
	// identifier requested."
	s.peerInterfaceID = opts.InterfaceID
	s.peerInterfaceIDNegotiated = true
	return ncpRequestAcceptable
}

// absorbIPv6CPNak applies peer's Nak-suggested Interface-Identifier.
func (s *pppSession) absorbIPv6CPNak(pkt LCPPacket) ncpReplyVerdict {
	opts, err := parseIPv6CPOptions(pkt.Data)
	if err != nil {
		return ncpReplyDiscard
	}
	if opts.HasInterfaceID && isValidIPv6CPInterfaceID(opts.InterfaceID) {
		s.localInterfaceID = opts.InterfaceID
	}
	return ncpReplyAbsorbed
}

// absorbIPv6CPReject: Interface-Identifier is mandatory; peer rejecting
// it is fatal. A Reject ze cannot parse is discarded, for the reason
// absorbIPCPReject states.
func (s *pppSession) absorbIPv6CPReject(pkt LCPPacket) ncpReplyVerdict {
	opts, err := parseIPv6CPOptions(pkt.Data)
	if err != nil {
		return ncpReplyDiscard
	}
	if opts.HasInterfaceID {
		return ncpReplyFatal
	}
	return ncpReplyAbsorbed
}

// performNCPAction translates one FSM action into wire I/O on the
// chan fd for the given family. keepPeerIPv4 is true when the same transition
// also emits LCPActSCA for an already-admitted peer-negotiated IPv4 address
// (for example, IPCP renegotiation while Opened), so LCPActTLD withdraws the
// old kernel assignment without releasing the replacement reservation.
func (s *pppSession) performNCPAction(family AddressFamily, act LCPAction, current LCPPacket, keepPeerIPv4 bool) bool {
	switch act {
	case LCPActSCR:
		s.spendNCPRestartCount(family)
		return s.sendNCPConfigureRequest(family)
	case LCPActSCA:
		return s.sendNCPConfigureAck(family, current)
	case LCPActSCN:
		return s.sendNCPConfigureNakOrReject(family, current)
	case LCPActSTR:
		s.spendNCPRestartCount(family)
		return s.sendNCPTerminateRequest(family)
	case LCPActSTA:
		return s.sendNCPTerminateAck(family, current)
	case LCPActSCJ:
		return s.sendNCPCodeReject(family, current)
	// refuse-by-default: guards pppSession.applyNCPTransition -- NCP never maps maintenance codes to RXR
	case LCPActSER:
		// ser is the Opened edge of RXR, and ncpCodeToEvent never raises
		// RXR: an NCP Code 9 to 11 is RUC (RFC 1332 Section 2, RFC 5072
		// Section 3). No NCP Echo-Reply exists to send.
		return true
	case LCPActTLD:
		if err := s.withdrawNCPFamily(family); err != nil {
			var tb textbuf.Buffer
			s.fail(tb.Str(family.String()).Str(" cleanup before NCP restart: ").Err(err).String())
			return false
		}
		// RFC 1661 Section 4.4, This-Layer-Down: the transport learns the
		// family left Opened only after the kernel stopped carrying it.
		s.publishNCPRelease(family)
		if family == AddressFamilyIPv4 && s.peerIPv4Selectable && !keepPeerIPv4 {
			s.peerIPv4 = netip.Addr{}
			if s.releasePeerIPv4 != nil {
				s.releasePeerIPv4()
			}
		}
		return true
	case LCPActZRC:
		s.ncpRestart(family).count = 0
		s.armNCPRestartTimer(family)
		return true
	case LCPActIRC, LCPActTLU, LCPActTLS, LCPActTLF:
		return true
	default:
		panic("BUG: unknown NCP action")
	}
}

// sendNCPConfigureRequest encodes a CONFREQ for the given family using
// the per-session negotiated state and sends it. Increments the
// per-family identifier.
func (s *pppSession) sendNCPConfigureRequest(family AddressFamily) bool {
	id := s.nextNCPIdentifier(family)
	buf := getFrameBuf()
	defer putFrameBuf(buf)
	off := WriteFrame(buf, 0, ncpProto(family), nil)
	dataOff := off + lcpHeaderLen
	dataLen := s.writeNCPOptions(family, buf, dataOff)
	off += WriteLCPPacket(buf, off, LCPConfigureRequest, id, buf[dataOff:dataOff+dataLen])
	if !s.writeFrame(buf[:off]) {
		return false
	}
	// Cache the bytes actually sent; a Nak can change the address fields
	// before a delayed Ack arrives. Fixed bounds match writeNCPOptions.
	switch family {
	case AddressFamilyIPv4:
		copy(s.lastIPCPRequest[:dataLen], buf[dataOff:dataOff+dataLen])
		s.lastIPCPRequestLen = dataLen
		s.lastIPCPRequestID = id
		s.lastIPCPRequestSent = true
	case AddressFamilyIPv6:
		copy(s.lastIPv6CPRequest[:dataLen], buf[dataOff:dataOff+dataLen])
		s.lastIPv6CPRequestLen = dataLen
		s.lastIPv6CPRequestID = id
		s.lastIPv6CPRequestSent = true
	default:
		panic("BUG: unknown NCP address family")
	}
	return true
}

// writeNCPOptions serializes the family's outbound options into buf at
// off and returns bytes written.
func (s *pppSession) writeNCPOptions(family AddressFamily, buf []byte, off int) int {
	switch family {
	case AddressFamilyIPv4:
		// RFC 1332: ConfReq carries only our own IP-Address.
		// DNS is communicated via Nak to the peer's ConfReq (RFC 1877).
		opts := IPCPOptions{
			IPAddress:    s.localIPv4,
			HasIPAddress: s.localIPv4.IsValid(),
		}
		return WriteIPCPOptions(buf, off, opts)
	case AddressFamilyIPv6:
		opts := iPv6CPOptions{
			InterfaceID:    s.localInterfaceID,
			HasInterfaceID: true,
		}
		return writeIPv6CPOptions(buf, off, opts)
	default:
		panic("BUG: unknown NCP address family")
	}
}

// sendNCPConfigureAck echoes the peer's Configure-Request option Data
// back verbatim.
func (s *pppSession) sendNCPConfigureAck(family AddressFamily, req LCPPacket) bool {
	limit := s.transmitMRU()
	if lcpHeaderLen+len(req.Data) > int(limit) {
		var reason textbuf.Buffer
		s.fail(reason.Str(family.String()).Str(" Configure-Ack id ").Uint8(req.Identifier).
			Str(" length ").Int(int64(lcpHeaderLen + len(req.Data))).
			Str(" exceeds session transmit MRU ").Uint16(limit).String())
		return false
	}
	buf := getFrameBuf()
	defer putFrameBuf(buf)
	off := WriteFrame(buf, 0, ncpProto(family), nil)
	off += WriteLCPPacket(buf, off, LCPConfigureAck, req.Identifier, req.Data)
	return s.writeFrame(buf[:off])
}

// sendNCPConfigureNakOrReject inspects the peer's Request and replies
// Nak (when we can suggest a better value) or Reject (for unknown
// option types, and for an IPCP DNS option Ze holds no server for).
func (s *pppSession) sendNCPConfigureNakOrReject(family AddressFamily, req LCPPacket) bool {
	buf := getFrameBuf()
	defer putFrameBuf(buf)
	off := WriteFrame(buf, 0, ncpProto(family), nil)
	dataOff := off + lcpHeaderLen
	code, dataLen := s.buildNakOrReject(family, req, buf, dataOff)
	// The whole unacceptable option set must fit; never cut an option or
	// silently claim that an unreturned option was accepted.
	limit := s.transmitMRU()
	if lcpHeaderLen+dataLen > int(limit) {
		var reason textbuf.Buffer
		s.fail(reason.Str(family.String()).Str(" ").Str(LCPCodeName(code)).Str(" id ").Uint8(req.Identifier).
			Str(" length ").Int(int64(lcpHeaderLen + dataLen)).
			Str(" exceeds session transmit MRU ").Uint16(limit).String())
		return false
	}
	off += WriteLCPPacket(buf, off, code, req.Identifier, buf[dataOff:dataOff+dataLen])
	return s.writeFrame(buf[:off])
}

// buildNakOrReject picks Nak vs Reject and fills the response Data.
// Returns (code, dataLen).
func (s *pppSession) buildNakOrReject(family AddressFamily, req LCPPacket, buf []byte, off int) (uint8, int) {
	switch family {
	case AddressFamilyIPv4:
		// RFC 1661 Section 5.4: "If some Configuration Options received
		// in a Configure-Request are not recognizable or are not
		// acceptable for negotiation (as configured by a network
		// administrator), then the implementation MUST transmit a
		// Configure-Reject."
		//
		// Only an unrecognized Type earns that. An invalid Length is
		// Section 6's case and falls through to the Nak below.
		if scanNCPOptions(req.Data, isKnownIPCPOption) == ncpOptionsUnknownType {
			dataLen := copyUnknownOptions(req.Data, isKnownIPCPOption, buf, off)
			return LCPConfigureReject, dataLen
		}
		// RFC 1877 Section 1.1: "By default, no primary DNS address is
		// provided." Section 1.3: "By default, no secondary DNS address
		// is provided." A DNS option Ze holds no server for has no value
		// a Nak could carry, and a Nak that leaves it out answers
		// nothing: the peer repeats the same Configure-Request until its
		// retries run out. So it is refused instead. The same holds for an
		// unusable peer IP-Address when RADIUS authorized peer selection
		// (RFC 2865 Section 5.8) and Ze holds no pool address to suggest.
		//
		// RFC 1661 Section 5.4: "If some Configuration Options received
		// in a Configure-Request are not recognizable or are not
		// acceptable for negotiation (as configured by a network
		// administrator), then the implementation MUST transmit a
		// Configure-Reject.  The Options field is filled with only the
		// unacceptable Configuration Options from the
		// Configure-Request." pppd's ipcp_reqci answers the same way
		// (CONFREJ when ao->dnsaddr[d] is zero or hisaddr is zero), and the
		// Reject outranks any Nak the rest of the request would draw.
		if dataLen := s.copyRejectedIPCPOptions(req.Data, buf, off); dataLen > 0 {
			return LCPConfigureReject, dataLen
		}
		// RFC 1661 Section 6: "If a negotiable Configuration Option is
		// received in a Configure-Request, but with an invalid or
		// unrecognized Length, a Configure-Nak SHOULD be transmitted
		// which includes the desired Configuration Option with an
		// appropriate Length and Data." The Nak below carries ze's
		// assigned address and DNS servers, each at its own correct
		// Length, which is that desired option set.
		nak := IPCPOptions{
			IPAddress:    s.peerIPv4,
			HasIPAddress: s.peerIPv4.IsValid(),
			PrimaryDNS:   s.dnsPrimary,
			HasPrimary:   s.dnsPrimary.IsValid(),
			SecondaryDNS: s.dnsSecondary,
			HasSecondary: s.dnsSecondary.IsValid(),
		}
		if s.peerIPv4Selectable {
			// RFC 1332 Section 3.3: "If negotiation about the remote
			// IP-address is required, and the peer did not provide the
			// option in its Configure-Request, the option SHOULD be
			// appended to a Configure-Nak.  The value of the IP-address
			// given must be acceptable as the remote IP-address, or
			// indicate a request that the peer provide the information."
			opts, err := ParseIPCPOptions(req.Data)
			if err != nil || !opts.HasIPAddress {
				nak.IPAddress = netip.IPv4Unspecified()
				nak.HasIPAddress = true
			} else {
				nak.IPAddress = netip.Addr{}
				nak.HasIPAddress = false
			}
		}
		return LCPConfigureNak, WriteIPCPOptions(buf, off, nak)
	case AddressFamilyIPv6:
		// RFC 1661 Section 5.4: "If some Configuration Options received
		// in a Configure-Request are not recognizable or are not
		// acceptable for negotiation (as configured by a network
		// administrator), then the implementation MUST transmit a
		// Configure-Reject."
		if scanNCPOptions(req.Data, isKnownIPv6CPOption) == ncpOptionsUnknownType {
			dataLen := copyUnknownOptions(req.Data, isKnownIPv6CPOption, buf, off)
			return LCPConfigureReject, dataLen
		}
		// RFC 5072 Section 4.1: "If the two interface identifiers are
		// equal to zero, the interface identifier's negotiation MUST
		// be terminated by transmitting the Configure-Reject with the
		// interface-identifier value set to zero." s.localInterfaceID
		// is drawn from generateIPv6CPInterfaceID, which never yields
		// zero, so this fires only when the peer's own request already
		// carries zero and Ze's stored local identifier is also zero
		// (a defensive case: see the doc comment on
		// pppSession.localInterfaceID for how it is normally seeded).
		// RFC 1661 Section 5.4: a Configure-Reject's options "MUST NOT
		// be reordered or modified in any way", so req.Data -- already
		// known (the unknown-type check above passed) to hold exactly
		// this one option -- is echoed verbatim rather than rebuilt.
		if reqOpts, err := parseIPv6CPOptions(req.Data); err == nil &&
			reqOpts.HasInterfaceID &&
			reqOpts.InterfaceID == zeroInterfaceID &&
			s.localInterfaceID == zeroInterfaceID {
			return LCPConfigureReject, copy(buf[off:], req.Data)
		}
		// RFC 1661 Section 6: "If a negotiable Configuration Option is
		// received in a Configure-Request, but with an invalid or
		// unrecognized Length, a Configure-Nak SHOULD be transmitted
		// which includes the desired Configuration Option with an
		// appropriate Length and Data."
		//
		// RFC 5072 Section 4.1: "If the two interface identifiers are
		// different but the received interface identifier is zero, a
		// Configure-Nak is sent with a non-zero interface-identifier
		// value suggested for use by the remote peer." s.peerInterfaceID
		// is the value that just failed evalIPv6CPRequest's checks --
		// zero, or equal to s.localInterfaceID, or stale from a prior
		// negotiation -- so it is never what this Nak proposes.
		// suggestIPv6CPInterfaceID (ipv6cp.go) draws the replacement:
		// non-zero, distinct from s.localInterfaceID, "u" bit clear, and
		// valid by the same isValidIPv6CPInterfaceID receive applies
		// (AC-9).
		suggestion, err := suggestIPv6CPInterfaceID(s.localInterfaceID)
		if err != nil {
			// RFC 5072 Section 4.1: "If the two interface identifiers
			// are equal to zero, the interface identifier's
			// negotiation MUST be terminated by transmitting the
			// Configure-Reject with the interface-identifier value
			// set to zero. In this case, a unique interface
			// identifier cannot be negotiated." A
			// suggestIPv6CPInterfaceID failure (the RNG exhausted
			// every retry) IS that case: ze cannot produce ANY
			// identifier it could stand behind, so this returns the
			// RFC's own terminal state for "no unique identifier is
			// negotiable" rather than inventing a new one -- and,
			// unlike the equal-zero branch above, builds the option
			// fresh (zeroInterfaceID) instead of echoing req.Data,
			// because req.Data here can hold a missing, colliding, or
			// otherwise non-zero option that RFC 1661 Section 5.4's
			// "MUST NOT be reordered or modified" duty was never about.
			// A stale or zero fallback here would transmit the exact
			// packet AC-9 and this RFC forbid: a Configure-Nak (or a
			// Nak-shaped value) ze's own isValidIPv6CPInterfaceID
			// would refuse on receive.
			s.logger.Warn("ipv6cp: failed to draw a Nak suggestion, terminating identifier negotiation with a Configure-Reject",
				"error", err, "reason", reasonSuggestionDrawFailed)
			countIdentifierRefusal(reasonSuggestionDrawFailed)
			reject := iPv6CPOptions{InterfaceID: zeroInterfaceID, HasInterfaceID: true}
			return LCPConfigureReject, writeIPv6CPOptions(buf, off, reject)
		}
		nak := iPv6CPOptions{
			InterfaceID:    suggestion,
			HasInterfaceID: true,
		}
		return LCPConfigureNak, writeIPv6CPOptions(buf, off, nak)
	default:
		panic("BUG: unknown NCP address family")
	}
}

// ncpOptionScan is the verdict of one walk over the option list of a
// received Configure-Request.
//
// RFC 1661 Section 6 answers three malformed shapes three different
// ways -- Configure-Reject an unrecognized Type, Configure-Nak an
// invalid Length, discard the whole packet when an option is not
// contained in it -- so a bool cannot carry the answer. A bool also
// has to spend one of its two values on "I could not parse this",
// which every caller reads as "every option was recognized"
// (ai/rules/principles.md: a value that is silently wrong must not be
// reachable).
type ncpOptionScan uint8

const (
	// ncpOptionsOK: the list walks cleanly and every Type is known.
	ncpOptionsOK ncpOptionScan = iota
	// ncpOptionsUnknownType: the list walks cleanly and carries at
	// least one Type this NCP does not recognize.
	ncpOptionsUnknownType
	// ncpOptionsBadLength: an option declares a Length smaller than the
	// two octets its own Type and Length fields occupy.
	ncpOptionsBadLength
	// ncpOptionsTruncated: an option is not contained in the packet --
	// its Data runs past the end, or its header does not fit.
	ncpOptionsTruncated
)

// scanNCPOptions classifies the option list of a received NCP
// Configure-Request. buf is the LCP Data field, which ParseLCPPacket
// has already cut to the packet's own Length field, so "past the end
// of buf" is "past the end of the Information field".
//
// One walker serves both NCPs: RFC 1332 Section 3 says "IPCP uses the
// same Configuration Option format defined for LCP", and RFC 5072
// Section 4 says the same for IPV6CP. Only the known() predicate
// differs.
//
// Truncation outranks an unrecognized Type. The packet is invalid as a
// whole, and RFC 1661 Section 6 discards it instead of answering it,
// so the walk completes its framing checks before it reports a Type it
// does not know.
//
// An unrecognized Type in turn outranks an invalid Length, because RFC
// 1661 Section 5.4 says the implementation "MUST transmit a
// Configure-Reject" for it while Section 6 only says an invalid Length
// SHOULD draw a Configure-Nak. The walk stops at the invalid Length
// either way: a Length below the header cannot advance the walk, so an
// unrecognized Type after the fault is one this scan never sees.
func scanNCPOptions(buf []byte, known func(uint8) bool) ncpOptionScan {
	unknown := false
	off := 0
	for off < len(buf) {
		// RFC 1661 Section 6: "When the Data field is indicated by the
		// Length to extend beyond the end of the Information field, the
		// entire packet is silently discarded without affecting the
		// automaton." One remaining octet cannot hold the Type and the
		// Length, so the option's own Length field lies past that end.
		if len(buf)-off < 2 {
			return ncpOptionsTruncated
		}
		optLen := int(buf[off+1])
		// RFC 1661 Section 6: "The Length field is one octet, and
		// indicates the length of this Configuration Option including
		// the Type, Length and Data fields." A Length below 2 counts
		// fewer octets than the option's own header holds.
		if optLen < 2 {
			// RFC 1661 Section 5.4: "If some Configuration Options
			// received in a Configure-Request are not recognizable or
			// are not acceptable for negotiation (as configured by a
			// network administrator), then the implementation MUST
			// transmit a Configure-Reject." A Type already read and not
			// recognized owes that Reject, and the MUST outranks the
			// Nak Section 6 asks for here.
			if unknown {
				return ncpOptionsUnknownType
			}
			return ncpOptionsBadLength
		}
		// RFC 1661 Section 6: "When the Data field is indicated by the
		// Length to extend beyond the end of the Information field, the
		// entire packet is silently discarded without affecting the
		// automaton."
		if off+optLen > len(buf) {
			return ncpOptionsTruncated
		}
		if !known(buf[off]) {
			unknown = true
		}
		off += optLen
	}
	if unknown {
		return ncpOptionsUnknownType
	}
	return ncpOptionsOK
}

// copyUnknownOptions walks src and copies every option whose type is
// not known (predicate returns false) into buf at off. Used to build
// the Data field of a Configure-Reject per RFC 1661 §5.4.
//
// The unknown-type callers reach this only after scanNCPOptions has
// answered ncpOptionsUnknownType for the same src. buildNakOrReject's
// unserved-DNS call (predicate ipcpOptionServed) also runs on a list
// scanNCPOptions answered ncpOptionsBadLength for, so the framing
// guards below stop the walk at the first option whose Length is
// invalid and keep it inside src.
func copyUnknownOptions(src []byte, known func(uint8) bool, buf []byte, off int) int {
	start := off
	i := 0
	for i < len(src) {
		if len(src)-i < 2 {
			break
		}
		l := int(src[i+1])
		if l < 2 || i+l > len(src) {
			break
		}
		if !known(src[i]) {
			n := copy(buf[off:], src[i:i+l])
			off += n
		}
		i += l
	}
	return off - start
}

// copyRejectedIPCPOptions walks src and copies each option Ze cannot negotiate
// into buf at off for a Configure-Reject (RFC 1661 Section 5.4): unserved DNS
// options (RFC 1877 Sections 1.1 and 1.3), and in peer-selected IPv4 mode
// (RFC 2865 Section 5.8) any IP-Address option carrying an unusable address or
// wrong length because Ze holds no pool address to offer in a Configure-Nak.
func (s *pppSession) copyRejectedIPCPOptions(src, buf []byte, off int) int {
	start := off
	var firstValidIP netip.Addr
	var hasValidIP bool
	i := 0
	for i < len(src) {
		if len(src)-i < 2 {
			break
		}
		l := int(src[i+1])
		if l < 2 {
			break
		}
		if i+l > len(src) {
			break
		}
		optType := src[i]
		reject := !s.ipcpOptionServed(optType)
		if !reject && s.peerIPv4Selectable && optType == IPCPOptIPAddress {
			addr, err := parseIPCPv4Option(l, src[i+2:i+l])
			switch {
			case err != nil:
				reject = true
			case !isValidNegotiatedPeerIPv4(addr, s.localIPv4):
				reject = true
			case s.refusedPeerIPv4.IsValid() && addr == s.refusedPeerIPv4:
				reject = true
			case s.checkPeerIPv4 != nil && !s.checkPeerIPv4(addr):
				reject = true
			case hasValidIP && addr != firstValidIP:
				reject = true
			default:
				firstValidIP = addr
				hasValidIP = true
			}
		}
		if reject {
			off += copy(buf[off:], src[i:i+l])
		}
		i += l
	}
	return off - start
}

// ipcpOptionServed is the predicate that picks the DNS options of a peer's
// IPCP Configure-Request Ze holds no server for: it answers false for
// Primary-DNS when the session has no primary server and for Secondary-DNS
// when it has no secondary one, and true for every other option. The two DNS
// slots are judged apart because RFC 1877 Section 1 negotiates them
// independently: "Primary and secondary addresses are negotiated
// independently."
func (s *pppSession) ipcpOptionServed(t uint8) bool {
	if t == IPCPOptPrimaryDNS {
		return s.dnsPrimary.IsValid()
	}
	if t == IPCPOptSecondaryDNS {
		return s.dnsSecondary.IsValid()
	}
	return true
}

// isKnownIPv6CPOption is the scanNCPOptions predicate for IPv6CP.
func isKnownIPv6CPOption(t uint8) bool {
	return t == IPv6CPOptInterfaceID
}

// sendNCPTerminateRequest sends an NCP Terminate-Request.
func (s *pppSession) sendNCPTerminateRequest(family AddressFamily) bool {
	id := s.nextNCPIdentifier(family)
	buf := getFrameBuf()
	defer putFrameBuf(buf)
	off := WriteFrame(buf, 0, ncpProto(family), nil)
	off += WriteLCPPacket(buf, off, LCPTerminateRequest, id, nil)
	return s.writeFrame(buf[:off])
}

// sendNCPTerminateAck sends an NCP Terminate-Ack for the peer's Req.
func (s *pppSession) sendNCPTerminateAck(family AddressFamily, req LCPPacket) bool {
	buf := getFrameBuf()
	defer putFrameBuf(buf)
	off := WriteFrame(buf, 0, ncpProto(family), nil)
	off += WriteLCPPacket(buf, off, LCPTerminateAck, req.Identifier, nil)
	return s.writeFrame(buf[:off])
}

// sendNCPCodeReject replies with a Code-Reject on the family's NCP, in
// the format writeCodeReject (session_run.go) writes for LCP.
//
// RFC 1332 Section 2: "Other Codes should be treated as unrecognized and
// should result in Code-Rejects." RFC 5072 Section 3 says the same of
// IPv6CP.
func (s *pppSession) sendNCPCodeReject(family AddressFamily, req LCPPacket) bool {
	// RFC 1661 Section 5.6: "The Identifier field MUST be changed for each
	// Code-Reject sent."
	return s.writeCodeReject(ncpProto(family), s.nextNCPCodeRejectID(family), req)
}

// nextNCPCodeRejectID bumps the family's Code-Reject Identifier counter
// and returns the new value, so each Code-Reject an NCP sends carries an
// Identifier its last one did not.
func (s *pppSession) nextNCPCodeRejectID(family AddressFamily) uint8 {
	switch family {
	case AddressFamilyIPv4:
		s.ipcpCodeRejectID++
		return s.ipcpCodeRejectID
	case AddressFamilyIPv6:
		s.ipv6cpCodeRejectID++
		return s.ipv6cpCodeRejectID
	default:
		panic("BUG: unknown NCP address family")
	}
}

// onNCPOpened runs per-family post-Opened side effects. IPv4 programs
// pppN with its assigned address and peer route. Both publish and await
// EventSessionIPAssigned, except IPv6 skips it when peerInterfaceID was
// never negotiated (session.go: peerInterfaceIDNegotiated): the event
// exists to carry the peer's identifier, and there is none to carry.
// The accepted profile's Framed-Routes and the IPv6 service (its addresses,
// then the Framed-IPv6-Routes) follow the assignment, once the interface is
// up: activateNetwork for the first lifetime, reconcileNCPFamily for an NCP
// that opens on a connected channel.
func (s *pppSession) onNCPOpened(family AddressFamily) bool {
	switch family {
	case AddressFamilyIPv4:
		var tb textbuf.Buffer
		if !s.peerIPv4.Is4() {
			s.fail("ipcp: opened without a negotiated peer IPv4 address")
			return false
		}
		local := netip.PrefixFrom(s.localIPv4, 32)
		peer := netip.PrefixFrom(s.peerIPv4, 32)
		// refuse-by-default: guards pppSession.handleNCPPacket -- false ends NCP after fail publishes the address-installation error; no IP assignment is published.
		if err := s.installNCPIPv4(local, peer); err != nil {
			s.fail(tb.Reset().Str("iface AddAddressP2P: ").Err(err).String())
			return false
		}
		// RFC 2865 Section 5.22: an over-limit profile is refused before the
		// assignment announces it; installNCPFramedRoutesIPv4Locked checks
		// the same limit again where the routes reach the data plane.
		// refuse-by-default: guards pppSession.handleNCPPacket -- false ends NCP after fail publishes the limit error; no IP assignment is published.
		if err := s.checkFramedRoutesLimit(); err != nil {
			s.fail(tb.Reset().Err(errFramedRouteIPv4Refused).Str(": ").Err(err).String())
			return false
		}
		if !s.sendIPAssigned(EventSessionIPAssigned{
			TunnelID:     s.tunnelID,
			SessionID:    s.sessionID,
			Username:     s.authenticatedUsername,
			Family:       AddressFamilyIPv4,
			Local:        s.localIPv4,
			Peer:         s.peerIPv4,
			DNSPrimary:   s.dnsPrimary,
			DNSSecondary: s.dnsSecondary,
		}) {
			return false
		}
		s.ipv4AssignmentPublished = true
		return s.reconcileOpenedNCP(family)
	case AddressFamilyIPv6:
		// RFC 5072 Section 2: "PPP links supporting IPv6 MUST allow the
		// information field to be at least as large as the minimum link MTU
		// size required for IPv6 [2]."
		if !s.ipv6MRUSupported() {
			return true
		}
		if !s.peerInterfaceIDNegotiated {
			// ai/rules/principles.md: a zero peerInterfaceID must never
			// reach an event as if it were the peer's address. Fail
			// closed: no event, session stays up IPv4-only.
			s.logger.Warn("ppp: IPv6CP opened without a negotiated peer interface identifier, not publishing an address",
				"tunnel_id", s.tunnelID, "session_id", s.sessionID, "reason", reasonEventUnnegotiated)
			countIdentifierRefusal(reasonEventUnnegotiated)
			return true
		}
		// RFC 3162 Section 2.5: an over-limit profile is refused before the
		// assignment announces it, as for IPv4, so the transport learns of it
		// once, from EventSessionDown; afterLCPOpenIPv6Service checks the same
		// limit again where the routes reach the data plane.
		// refuse-by-default: guards pppSession.handleNCPPacket -- false ends NCP after fail publishes the limit error; no IP assignment is published.
		if err := s.checkFramedRoutesLimit(); err != nil {
			var tb textbuf.Buffer
			s.fail(tb.Err(errFramedRouteRefused).Str(": ").Err(err).String())
			return false
		}
		if !s.sendIPAssigned(EventSessionIPAssigned{
			TunnelID:    s.tunnelID,
			SessionID:   s.sessionID,
			Username:    s.authenticatedUsername,
			Family:      AddressFamilyIPv6,
			InterfaceID: s.peerInterfaceID,
		}) {
			return false
		}
		s.ipv6AssignmentPublished = true
		return s.reconcileOpenedNCP(family)
	default:
		panic("BUG: unknown NCP address family")
	}
}

// reconcileOpenedNCP runs only after this family's assignment acknowledgment.
// The session's sole frame-dispatch loop waits inside sendIPAssigned, so another
// family cannot stage an unacknowledged assignment during this reconciliation.
// Initial activation remains in afterLCPOpen, after all NCPs have completed.
func (s *pppSession) reconcileOpenedNCP(family AddressFamily) bool {
	// The native stage MUST release its gate before fail can publish Down.
	ready, err := s.reconcileNCPFamily(family)
	if err != nil {
		var tb textbuf.Buffer
		s.fail(tb.Str("NCP forwarding reconciliation: ").Err(err).String())
		return false
	}
	return ready
}

// reconcileNCPFamily confines native work to an exception-safe owner stage.
// Its caller MUST handle an error only after this method returns. A provider
// panic propagates with the gate released; this is not worker panic recovery.
func (s *pppSession) reconcileNCPFamily(family AddressFamily) (bool, error) {
	s.nativeReleaseMu.Lock()
	defer s.nativeReleaseMu.Unlock()
	s.mu.Lock()
	stopped := s.filesClosed
	if s.sessionDownSent {
		stopped = true
	}
	connected := s.channelConnected
	s.mu.Unlock()
	select {
	case <-s.stopCh:
		stopped = true
	case <-s.sessStop:
		stopped = true
	default:
	}
	if stopped {
		return false, nil
	}
	if !connected {
		return true, nil
	}
	if family == AddressFamilyIPv6 {
		// RFC 3162 Section 2.5: a refused Framed-IPv6-Route fails the
		// session through reconcileOpenedNCP, after this gate is released.
		if err := s.afterLCPOpenIPv6Service(); err != nil {
			return false, err
		}
		return true, nil
	}
	// RFC 2865 Section 5.22: a connected channel means activateNetwork has
	// brought the interface up, so the routes install now, before the
	// connect re-enables forwarding. A refused route fails the session
	// through reconcileOpenedNCP, after this gate is released.
	if err := s.installNCPFramedRoutesIPv4Locked(); err != nil {
		return false, err
	}
	err := s.dataplane.Connect()
	if err != nil {
		return false, err
	}
	return true, nil
}

// sendIPAssigned waits for the transport to publish the assignment and capture
// its accounting baseline before NCP completion can enable forwarding. A
// claimed initial L2TP accounting owner must also approve that exact network
// within the existing IP timeout; an ACK alone does not authorize forwarding.
func (s *pppSession) sendIPAssigned(ev EventSessionIPAssigned) bool {
	select {
	case <-s.stopCh:
		return false
	case <-s.sessStop:
		return false
	default:
	}
	lifetime, baseline, err := s.prepareNetworkCounters()
	if err != nil {
		s.fail("PPP accounting baseline lifetime could not be established: " + err.Error())
		return false
	}
	ev.NetworkLifetime = lifetime
	ev.BaselineCounters = baseline
	ev.FramedRoutes = slices.Clone(s.authenticatedFramedRoutes)
	admission, err := s.prepareAuthNetworkAssignment(lifetime, baseline)
	if err != nil {
		s.fail(opererr.Wrap(err,
			"Subscriber accounting could not bind the assigned network",
			"Forwarding remains disabled because the original authentication ended or changed",
			"show doctor",
		).Error())
		return false
	}
	assigned := false
	defer func() {
		if assigned {
			return
		}
		if admission.binding != nil {
			admission.binding.finish(false)
		}
	}()
	timeout := s.ipTimeout
	if timeout <= 0 {
		timeout = defaultIPTimeout
	}
	approval, deadline, err := admission.armAssignmentApproval(timeout)
	// refuse-by-default: guards pppSession.onNCPOpened -- false stops NCP activation when auth admission already ended.
	if err != nil {
		return false
	}
	var expires <-chan time.Time
	if approval != nil {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		expires = timer.C
	}
	ev.done = make(chan struct{})
	ev.Birth = s.l2tpBirth
	ev.SubscriberID = s.subscriberID
	ev.Control = s.control
	select {
	case s.eventsOut <- ev:
	case <-s.stopCh:
		return false
	case <-s.sessStop:
		return false
	case <-expires:
		return s.authAssignmentTimedOut(admission)
	}
	select {
	case <-ev.done:
	case <-s.stopCh:
		return false
	case <-s.sessStop:
		return false
	case <-expires:
		return s.authAssignmentTimedOut(admission)
	}
	if approval != nil {
		select {
		case <-approval:
		case <-s.stopCh:
			return false
		case <-s.sessStop:
			return false
		case <-expires:
			return s.authAssignmentTimedOut(admission)
		}
		// Select may choose a ready ACK/approval after its timer became ready.
		// The same monotonic deadline also fences the final binding transition.
		if !time.Now().Before(deadline) {
			return s.authAssignmentTimedOut(admission)
		}
	}
	// A ready ACK and approval cannot override an already observed stop.
	select {
	case <-s.stopCh:
		return false
	case <-s.sessStop:
		return false
	default:
	}
	if admission.binding == nil {
		return true
	}
	assigned = admission.binding.finish(true)
	if assigned {
		return true
	}
	if approval != nil {
		if !time.Now().Before(deadline) {
			return s.authAssignmentTimedOut(admission)
		}
	}
	return false
}

// resetNCP ends the NCP lifetime when LCP leaves Opened. It MUST tear down
// resources before clearing the addresses and FSM state teardown reads.
// RFC 1661 Section 4.4, This-Layer-Down: "This action indicates to the upper
// layers that the automaton is leaving the Opened state.".
func (s *pppSession) resetNCP() bool {
	// A same-worker next LCP auth round must not inherit this reservation.
	// This metadata-only completion precedes any native gate or publication.
	s.abortAuthAdmission()
	s.stopNCPRestartTimers()
	// LCP leaving Opened ends the no-NCP bound; the next NCP phase arms a new
	// one at its start.
	s.cancelNoNCPBound()
	s.ncpStarted = false
	s.authenticatedUsername = ""
	s.authenticatedFramedRoutes = nil
	s.authenticatedFramedMTU = 0
	// refuse-by-default: guards pppSession.performAction -- false stops LCP TLD after fail publishes the NCP cleanup error before LCP restart.
	if err := s.resetNetwork(); err != nil {
		var tb textbuf.Buffer
		s.fail(tb.Str("NCP cleanup before LCP restart: ").Err(err).String())
		return false
	}
	s.ipcpState = LCPStateInitial
	s.ipv6cpState = LCPStateInitial
	s.lastIPCPRequestSent = false
	s.lastIPv6CPRequestSent = false
	if s.peerIPv4Selectable && s.releasePeerIPv4 != nil {
		s.releasePeerIPv4()
	}
	s.localIPv4 = netip.Addr{}
	s.peerIPv4 = netip.Addr{}
	s.peerIPv4Selectable = false
	s.checkPeerIPv4 = nil
	s.admitPeerIPv4 = nil
	s.releasePeerIPv4 = nil
	s.refusedPeerIPv4 = netip.Addr{}
	s.dnsPrimary = netip.Addr{}
	s.dnsSecondary = netip.Addr{}
	s.localInterfaceID = [8]byte{}
	s.peerInterfaceID = [8]byte{}
	s.peerInterfaceIDNegotiated = false
	s.ipv6cpMissingIdentifierNaked = false
	// LCP down ends the network lifetime through EventLCPDown, which
	// withdraws every family at once, so no per-family release follows.
	s.ipv4AssignmentPublished = false
	s.ipv6AssignmentPublished = false
	// A Protocol-Reject binds the LCP lifetime it arrived in: the next one
	// starts both NCPs from Initial and offers them again.
	s.ipcpProtocolRejected = false
	s.ipv6cpProtocolRejected = false
	return true
}

// renegotiateNCP is This-Layer-Down for an established session's LCP
// renegotiation (lcpRenegotiationEdge). It restarts both NCPs as resetNCP does
// and keeps the subscriber session above PPP: the authenticated identity and
// profile, the assigned admission binding, the address reservation, the DNS
// servers, the interface identifiers and the network lifetime with its
// unfinished counter receipt. Each family that was Opened is taken down the
// way an Opened NCP renegotiation takes it (its resources withdrawn, then its
// release published on the kept network lifetime), so its reopen publishes
// the assignment again through sendIPAssigned's acknowledged gate. No
// EventLCPDown is sent. A renegotiation that ends the session instead ends the
// kept lifetime at session-down, as any teardown does.
//
// RFC 1661 Section 3.4: "Any non-LCP packets received during this phase MUST
// be silently discarded."
// RFC 1661 Section 3.6: "Once PPP has finished the previous phases, each
// network-layer protocol (such as IP, IPX, or AppleTalk) MUST be separately
// configured by the appropriate Network Control Protocol (NCP)."
func (s *pppSession) renegotiateNCP() bool {
	s.stopNCPRestartTimers()
	// LCP leaving Opened ends the no-NCP bound; the renegotiated NCP phase
	// arms a new one at its start.
	s.cancelNoNCPBound()
	// RFC 1661 Section 3.4: no NCP packet is dispatched until LCP and any
	// periodic re-authentication finish again.
	s.ncpStarted = false
	// refuse-by-default: guards pppSession.performAction -- false stops LCP TLD after fail publishes the NCP cleanup error before LCP restart.
	if err := s.resetRenegotiatedNetwork(); err != nil {
		var tb textbuf.Buffer
		s.fail(tb.Str("NCP cleanup before LCP renegotiation: ").Err(err).String())
		return false
	}
	// RFC 1661 Section 4.4, This-Layer-Down: each family left Opened, and
	// the transport learns it only after the kernel stopped carrying it.
	s.publishNCPRelease(AddressFamilyIPv6)
	s.publishNCPRelease(AddressFamilyIPv4)
	s.ipcpState = LCPStateInitial
	s.ipv6cpState = LCPStateInitial
	s.lastIPCPRequestSent = false
	s.lastIPv6CPRequestSent = false
	s.refusedPeerIPv4 = netip.Addr{}
	s.ipv6cpMissingIdentifierNaked = false
	// A Protocol-Reject binds the LCP lifetime it arrived in: the next one
	// starts both NCPs from Initial and offers them again.
	s.ipcpProtocolRejected = false
	s.ipv6cpProtocolRejected = false
	return true
}

// keptIPv4Addresses reports whether IPCP reopens on addresses an earlier NCP
// phase of this established session obtained, which renegotiateNCP kept.
func (s *pppSession) keptIPv4Addresses() bool {
	if !s.sessionUpSent {
		return false
	}
	return s.localIPv4.IsValid()
}

// keptIPv6InterfaceID reports whether IPv6CP reopens on the local interface
// identifier an earlier NCP phase of this established session generated.
func (s *pppSession) keptIPv6InterfaceID() bool {
	if !s.sessionUpSent {
		return false
	}
	return s.localInterfaceID != [8]byte{}
}

// withdrawNCPFamily releases only this family's resources. Resource witnesses
// survive a failed withdrawal even if negotiation has already changed its
// proposal or FSM state. A removal error prohibits reuse of that lifetime.
// installNCPIPv4 serializes the native add and its receipt with terminal
// sampling and Close. It MUST release the gate before assignment publication.
// A successful late add still records its receipt even if cancellation arrived
// during I/O, so the same gated final cleanup can withdraw that exact address.
func (s *pppSession) installNCPIPv4(local, peer netip.Prefix) error {
	s.nativeReleaseMu.Lock()
	defer s.nativeReleaseMu.Unlock()
	s.mu.Lock()
	closed := s.filesClosed
	s.mu.Unlock()
	if closed {
		return ErrSessionNotFound
	}
	select {
	case <-s.stopCh:
		return ErrSessionNotFound
	case <-s.sessStop:
		return ErrSessionNotFound
	default:
	}
	if err := s.dataplane.AddAddressP2P(local, peer); err != nil {
		return err
	}
	s.installedIPv4 = local
	return nil
}

// The family-only TLD MUST use the same owner gate as activation and Close,
// but MUST NOT seal the independent family's network/counter receipt.
func (s *pppSession) withdrawNCPFamily(family AddressFamily) error {
	s.nativeReleaseMu.Lock()
	defer s.nativeReleaseMu.Unlock()
	s.mu.Lock()
	closed := s.filesClosed
	s.mu.Unlock()
	if closed {
		return ErrSessionNotFound
	}
	return s.withdrawNCPFamilyLocked(family)
}

// Caller MUST hold nativeReleaseMu; native I/O holds no metadata mutex.
func (s *pppSession) withdrawNCPFamilyLocked(family AddressFamily) error {
	switch family {
	case AddressFamilyIPv4:
		// The framed routes go first: they resolve through this address,
		// and a failed route removal keeps the address for the retry.
		if err := s.withdrawNCPFramedRoutesIPv4(); err != nil {
			return err
		}
		if !s.installedIPv4.IsValid() {
			return nil
		}
		if err := s.dataplane.RemoveAddress(s.installedIPv4); err != nil {
			return err
		}
		s.installedIPv4 = netip.Prefix{}
		return nil
	case AddressFamilyIPv6:
		return s.stopIPv6Service()
	default:
		panic("BUG: unknown NCP address family")
	}
}

// publishNCPRelease tells the transport that one family's NCP left Opened,
// after withdrawNCPFamily removed it from pppN. It runs only on the session
// goroutine, from the TLD of that family's automaton or from an established
// session's LCP renegotiation (renegotiateNCP), which keeps the network
// lifetime; never from any other LCP down, which ends the whole network
// lifetime through EventLCPDown instead.
//
// RFC 1661 Section 4.4, This-Layer-Down (tld): "This action indicates to the
// upper layers that the automaton is leaving the Opened state."
func (s *pppSession) publishNCPRelease(family AddressFamily) {
	published := s.assignmentPublished(family)
	// Guard: a family whose assignment this LCP lifetime never published,
	// or already released, holds nothing in the transport to release.
	if !*published {
		return
	}
	lifetime, assigned := s.assignedNetworkLifetime()
	if !assigned {
		// A published assignment always began a network lifetime
		// (sendIPAssigned), and only the session's terminal capture ends
		// one; a TLD after that capture has no transport to tell.
		*published = false
		s.logger.Warn("ppp: NCP release found no network lifetime for a published assignment, not publishing",
			"code", diagnostic.CodeDoctorInternalDefect, "fix", "ze show doctor",
			"tunnel_id", s.tunnelID, "session_id", s.sessionID, "family", family.String())
		return
	}
	*published = false
	s.sendEvent(EventSessionIPReleased{
		TunnelID:        s.tunnelID,
		SessionID:       s.sessionID,
		NetworkLifetime: lifetime,
		Family:          family,
	})
}

// assignmentPublished answers the guard that records whether this LCP
// lifetime holds a published, unreleased assignment of the family.
func (s *pppSession) assignmentPublished(family AddressFamily) *bool {
	switch family {
	case AddressFamilyIPv4:
		return &s.ipv4AssignmentPublished
	case AddressFamilyIPv6:
		return &s.ipv6AssignmentPublished
	default:
		panic("BUG: unknown NCP address family")
	}
}

// assignedNetworkLifetime answers the network lifetime the published
// assignments of this LCP lifetime carried, and false when none was published.
func (s *pppSession) assignedNetworkLifetime() (l2tpevents.NetworkLifetime, bool) {
	s.networkCounterMu.Lock()
	defer s.networkCounterMu.Unlock()
	if s.networkCurrent == nil {
		return l2tpevents.NetworkLifetime{}, false
	}
	return s.networkCurrent.lifetime, true
}

// teardownNCPResources releases both families on LCP down or session exit.
// Each owner is retried independently, including after an earlier failed TLD.
// Caller MUST hold nativeReleaseMu; final callers MUST sample after joining
// writers and disconnecting, before entering this withdrawal stage.
func (s *pppSession) teardownNCPResources() error {
	ipv6Err := s.withdrawNCPFamilyLocked(AddressFamilyIPv6)
	ipv4Err := s.withdrawNCPFamilyLocked(AddressFamilyIPv4)
	return errors.Join(ipv6Err, ipv4Err)
}
