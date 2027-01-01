// Design: docs/research/l2tpv2-implementation-guide.md -- S9 tunnel FSM + S4 AVP handling
// RFC: standards/rfc/short/rfc2661.md -- RFC 2661 Sections 4.4.1, 4.4.2, 4.4.3, 5.1.1, 5.5, 5.7, 6.1, 6.4, 6.5
// Related: tunnel.go -- L2TPTunnel value and state enum
// Detail: session_fsm.go -- session-scoped message handlers dispatched from handleMessage

package l2tp

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
)

// TunnelDefaults carries the local-side values stamped into outbound
// control messages. Phase 3 hardcodes most of them; phase 7 will route
// these through YANG.
type TunnelDefaults struct {
	HostName string
	// FramingCapabilities is the 32-bit mask of RFC 2661 S4.4.3. The RFC
	// draws the low two bits as |A|S|, so S (synchronous framing) is bit 0
	// and A (asynchronous framing) is bit 1.
	FramingCapabilities uint32
	BearerCapabilities  uint32
	RecvWindow          uint16
	// MaxRetransmit is the retransmission budget of each new tunnel's
	// reliable-delivery engine, from the `l2tp max-retransmit` leaf. Zero
	// means DefaultMaxRetransmit (newReliableEngine applies it).
	MaxRetransmit int
	// SharedSecret is the CHAP-MD5 tunnel authentication secret (RFC 2661
	// S5.1.1). Empty disables our end of authentication; when a peer sends a
	// Challenge AVP while SharedSecret is empty, we reject the tunnel with
	// StopCCN Result Code 4. Non-empty enables Challenge verification on
	// SCCCN (we compute Challenge Response for SCCRP with CHAP_ID=2 and
	// verify the peer's response for SCCCN with CHAP_ID=3).
	SharedSecret string
}

// sendRequest is one outbound datagram produced during Process. The
// reactor enqueues these, releases tunnelsMu, and then calls listener.
// Send for each -- avoiding holding the tunnel-map lock across a
// kernel-visible UDP write (which may block when the TX queue is full).
type sendRequest struct {
	to    netip.AddrPort
	bytes []byte
}

// enqueuedSend turns the bytes ReliableEngine.Enqueue returned into the
// datagrams to send now. Enqueue answers nil bytes with a nil error when the
// peer's receive window is full: the message is queued, and NewSends carries
// it once an acknowledgement opens the window. Nothing goes out now, so the
// answer is no datagram, never an empty one.
func (t *L2TPTunnel) enqueuedSend(wire []byte) []sendRequest {
	if wire == nil {
		return nil
	}
	return []sendRequest{{to: t.peerAddr, bytes: wire}}
}

// Process ingests one already-parsed header + its AVP body for this
// tunnel. It hands the message to the reliable engine for sequencing,
// dispatches each in-order delivery through the FSM, and collects every
// outbound datagram (SCCRP, window-opened sends, ZLB ACK) into a slice
// the reactor will send AFTER releasing the tunnel-map lock.
//
// sccrq carries the pre-validated SCCRQ AVP contents when this packet
// is the initial SCCRQ for the tunnel; handleSCCRQ consumes it without
// re-parsing. For any other message (or retransmitted SCCRQ that the
// engine dedupes) sccrq is nil.
//
// The caller (reactor) holds tunnelsMu for the whole call; the returned
// bytes are heap-owned (engine.Enqueue return values and explicit
// clones of ZLB output) so they stay valid after the lock releases.
func (t *L2TPTunnel) Process(hdr MessageHeader, payload []byte, now time.Time, defaults TunnelDefaults, sccrq *sccrqInfo) []sendRequest {
	var out []sendRequest
	res := t.engine.OnReceive(hdr, payload, now)
	if len(res.Delivered) > 0 {
		// Update lastActivity only when the engine delivers at least
		// one new message. Duplicates and out-of-window packets do not
		// count as peer activity (a peer replaying old Ns values must
		// not prevent the HELLO timeout from firing).
		t.lastActivity = now
	}
	if len(res.Delivered) > 0 || res.Acked > 0 {
		// Dead-peer detection liveness signal. Unlike lastActivity, this
		// also fires on a bare acknowledgement (Nr advance) of one of our
		// outstanding messages, INCLUDING a ZLB ACK of a HELLO. An
		// idle-but-alive peer that only ZLB-ACKs our keepalives refreshes
		// lastLiveness, so handleTick does not falsely declare it dead.
		t.lastLiveness = now
	}
	// RFC 2661 Section 5.8: "Each subsequent message is sent with the next increment of the sequence number."
	// OnReceive assigned these packets' Ns before the handlers create replies.
	for _, wire := range res.NewSends {
		out = append(out, sendRequest{to: t.peerAddr, bytes: wire})
	}
	for _, d := range res.Delivered {
		out = append(out, t.handleMessage(d, now, defaults, sccrq)...)
		// Only the FIRST delivery can be the SCCRQ we validated at
		// reactor level; subsequent deliveries (gap-fill) are a later
		// phase's concern and should not consume the pre-parsed info.
		sccrq = nil
	}
	if t.engine.NeedsZLB() {
		zlbBuf := GetBuf()
		defer PutBuf(zlbBuf)
		n := t.engine.BuildZLB(*zlbBuf, 0)
		// Clone the ZLB bytes because the caller needs them after we
		// release the pool buffer. ~12 bytes; trivial allocation.
		out = append(out, sendRequest{to: t.peerAddr, bytes: bytes.Clone((*zlbBuf)[:n])})
	}
	return out
}

// handleMessage dispatches one delivered message to the matching FSM
// transition. Phase 4 implements SCCRQ and SCCCN; other message types
// are logged and dropped for phase 5 to wire. Returns the outbound
// datagrams produced by the handler.
func (t *L2TPTunnel) handleMessage(entry RecvEntry, now time.Time, defaults TunnelDefaults, sccrq *sccrqInfo) []sendRequest {
	if entry.Malformed {
		// RFC 2661 Section 7.1: "Examples of a malformed control message
		// include one that has an invalid value in its header, contains an
		// AVP that is formatted incorrectly or whose value is out of range,
		// or a message that is missing a required AVP", and "Receipt of an
		// invalid or unrecoverable malformed control message should be
		// logged appropriately and the control connection cleared to ensure
		// recovery to a known state."
		//
		// The clearing is a StopCCN, as it is everywhere else in this FSM.
		// Result Code 2 delegates the detail to the Error Code, and 3 is the
		// code whose sentence covers a header ze cannot read: "One of the
		// field values was out of range or reserved field was non-zero"
		// (Section 4.4.2).
		t.logger.Warn("l2tp: malformed control message; clearing the control connection",
			"reason", detailNoMessageType, "ns", entry.Ns, reportFieldSessionID, entry.SessionID)
		return t.teardownStopCCN(now, ResultCodeValue{
			Result:         resultProtocolError,
			ErrorPresent:   true,
			Error:          errorValueOutOfRange,
			Message:        detailNoMessageType,
			MessagePresent: true,
		}, l2tpevents.TerminateCauseNASError)
	}
	msgType := MessageType(entry.MessageType)
	if msgType == MsgSCCRQ {
		// The reactor revealed and parsed the SCCRQ body before the tunnel
		// existed; handleSCCRQ reads that result.
		return t.handleSCCRQ(now, defaults, sccrq)
	}
	// RFC 2661 Section 4.3: every handler below parses the body with its
	// hidden AVPs revealed under this tunnel's shared secret.
	// The message reached a tunnel the peer opened, so its one line is not
	// rate-limited, unlike the TunnelID=0 SCCRQ (reactor.revealSCCRQ).
	revealed, left := revealHiddenAVPs(entry.Payload, t.sharedSecret(defaults))
	left.log(t.logger, t.peerAddr)
	entry.Payload = revealed
	if msgType == MsgSCCRP {
		return t.handleSCCRP(now, defaults, entry.Payload)
	}
	if msgType == MsgSCCCN {
		return t.handleSCCCN(now, defaults, entry.Payload)
	}
	if msgType == MsgStopCCN {
		return t.handleStopCCN(now, entry.Payload)
	}
	if msgType == MsgHello {
		return t.handleHello(now, entry.Payload)
	}
	// Session-scoped messages: ICRQ, ICRP, ICCN, OCRQ, OCRP, OCCN, CDN, WEN, SLI.
	// Dispatched to session_fsm.go handlers via dispatchToSession.
	if msgType == MsgICRQ || msgType == MsgICRP || msgType == MsgICCN ||
		msgType == MsgOCRQ || msgType == MsgOCRP || msgType == MsgOCCN ||
		msgType == MsgCDN || msgType == MsgWEN || msgType == MsgSLI {
		return t.dispatchToSession(msgType, entry.SessionID, entry.Payload, now, t.logger)
	}
	// RFC 2661 Section 4.4.1: "Thus, if the M-bit is set within the Message
	// Type AVP and the Message Type is unknown to the implementation, the
	// tunnel MUST be cleared." The Message Type AVP is the unknown
	// mandatory AVP, so the StopCCN carries Error Code 8, whose sentence in
	// Section 4.4.2 is "Session or tunnel was shutdown due to receipt of an
	// unknown AVP with the M-bit set".
	if entry.MessageTypeMandatory {
		t.logger.Warn("l2tp: unknown mandatory message type; clearing the control connection",
			"type", uint16(msgType), "ns", entry.Ns, reportFieldSessionID, entry.SessionID)
		return t.teardownStopCCN(now, ResultCodeValue{
			Result:         resultProtocolError,
			ErrorPresent:   true,
			Error:          errorUnknownMandatoryAVP,
			Message:        detailUnknownMessageType,
			MessagePresent: true,
		}, l2tpevents.TerminateCauseNASError)
	}
	// With the M-bit clear the same section leaves the message to be
	// ignored, as Section 4.1 does for any unrecognized optional AVP.
	t.logger.Debug("l2tp: unsupported message type ignored", "type", uint16(msgType))
	return nil
}

// handleSCCRQ is the idle -> wait-ctl-conn transition. The reactor has
// already validated the SCCRQ body (via parseSCCRQ) and hands us the
// pre-parsed info, so this function cannot fail on malformed AVPs.
// Engine dedup guarantees this runs at most once per tunnel.
//
// Challenge flow (RFC 2661 S5.1.1; the Challenge and Challenge Response
// AVPs are defined in S4.4.3):
//   - shared secret configured: we ALWAYS generate our own 16-byte
//     random Challenge and store it on the tunnel; SCCCN MUST carry a
//     valid Challenge Response or we tear down with RC=4. If the peer
//     also sent a Challenge AVP we additionally emit the peer's
//     CHAP-MD5 Response in SCCRP so it can authenticate us too. This
//     matches operator intent: if SharedSecret is set the operator
//     wants authentication; a peer cannot bypass it by omitting its
//     Challenge AVP.
//   - peer Challenge present + no shared secret: we cannot authenticate,
//     reject with StopCCN Result Code 4 (Not Authorized).
//   - no shared secret + peer Challenge absent: SCCRP is emitted without
//     auth AVPs; SCCCN is accepted unconditionally.
//
// Tie breaker: the parsed value (if present) is stored on the tunnel for
// the reactor to consult if a second SCCRQ collides with this one.
func (t *L2TPTunnel) handleSCCRQ(now time.Time, defaults TunnelDefaults, sccrq *sccrqInfo) []sendRequest {
	if t.state == L2TPTunnelWaitCtlConn {
		// RFC 2661 Section 7.2.1: "wait-ctl-conn  Receive SCCRP, SCCRQ
		// Send StopCCN, Clean up  idle".
		return t.clearImproperSequence(now, MsgSCCRQ)
	}
	if t.state == L2TPTunnelEstablished {
		// RFC 2661 Section 7.2.1: "established  Receive SCCRQ, SCCRP,
		// SCCCN  Send StopCCN Clean up  idle".
		return t.clearImproperSequence(now, MsgSCCRQ)
	}
	if t.state != L2TPTunnelIdle {
		// wait-ctl-reply: a colliding SCCRQ is the tie-breaker case the
		// reactor resolves before dispatch (locateTunnelLocked). closed:
		// the connection is already cleared.
		t.logger.Debug("l2tp: SCCRQ on non-idle tunnel ignored", "state", t.state.String())
		return nil
	}
	if sccrq == nil {
		// The engine delivered an SCCRQ without pre-parsed info. The
		// reactor validates every TunnelID=0 SCCRQ before creating the
		// tunnel, so this path is unreachable under the current
		// dispatch. Refuse loudly rather than silently establishing a
		// tunnel from unvalidated bytes.
		t.logger.Warn("l2tp: SCCRQ delivered without pre-parsed info; refusing")
		return nil
	}
	// The Protocol Version is judged by parseSCCRQ, which runs before the
	// reactor allocates a tunnel (errSCCRQProtocolVersionUnsupported,
	// errors.go). Nothing reaching this function can carry a version ze does
	// not speak, so no second test is written here: a guard that cannot fire
	// reads as a live check and is the shape ai/rules/no-layering.md refuses.
	//
	t.peerHostName = sccrq.HostName
	t.peerFraming = sccrq.FramingCapabilities
	t.peerBearer = sccrq.BearerCapabilities
	t.peerRecvWindow = sccrq.RecvWindow
	if sccrq.TieBreakerPresent {
		t.tieBreaker = sccrq.TieBreakerValue
	}

	var peerResponse []byte
	if sccrq.ChallengePresent {
		if defaults.SharedSecret == "" {
			t.logger.Warn("l2tp: SCCRQ Challenge AVP present but shared-secret is unset; sending StopCCN RC=4")
			return t.teardownStopCCN(now, ResultCodeValue{Result: resultNotAuthorized}, l2tpevents.TerminateCauseNASError)
		}
		resp := ChallengeResponse(ChapIDSCCRP, []byte(defaults.SharedSecret), sccrq.ChallengeValue)
		peerResponse = resp[:]
	}
	// Whenever the operator configured a SharedSecret, we authenticate
	// the peer regardless of whether it sent us a Challenge. Otherwise a
	// peer could bypass auth by simply omitting its Challenge AVP.
	if defaults.SharedSecret != "" {
		ours := make([]byte, 16)
		if _, err := rand.Read(ours); err != nil {
			t.logger.Warn("l2tp: unable to read random Challenge; sending StopCCN RC=4", "error", err.Error())
			return t.teardownStopCCN(now, ResultCodeValue{Result: resultNotAuthorized}, l2tpevents.TerminateCauseNASError)
		}
		t.ourChallenge = ours
	}

	bodyBuf := GetBuf()
	defer PutBuf(bodyBuf)
	n := writeSCCRPBody(*bodyBuf, t.localTID, defaults, t.ourChallenge, peerResponse)

	wire, err := t.engine.Enqueue(0, (*bodyBuf)[:n], now, false)
	if err != nil {
		t.logger.Warn("l2tp: SCCRP enqueue failed; tunnel stays idle", "error", err.Error())
		return nil
	}
	t.transition(L2TPTunnelWaitCtlConn, "SCCRQ received")
	t.logger.Info("l2tp: SCCRP sent; tunnel now wait-ctl-conn",
		"peer-host", strconv.Quote(sccrq.HostName),
		"peer-tid", t.remoteTID,
		"peer-framing", fmt.Sprintf("0x%08x", sccrq.FramingCapabilities),
		"challenge", t.ourChallenge != nil)
	return t.enqueuedSend(wire)
}

// handleSCCCN is the wait-ctl-conn -> established transition. The payload
// is the already-in-order SCCCN body handed up by the engine. Returns the
// outbound datagrams produced (StopCCN RC=4 on auth failure; empty on
// success because the engine's NeedsZLB path schedules the ACK).
//
// Engine dedup makes this safe for duplicate SCCCNs: the engine delivers
// the message once and retransmits are ACKed from the engine's retention.
// A second SCCCN with a different Ns on an established tunnel is
// delivered; the state check below clears the control connection.
func (t *L2TPTunnel) handleSCCCN(now time.Time, defaults TunnelDefaults, payload []byte) []sendRequest {
	if t.state == L2TPTunnelWaitCtlReply || t.state == L2TPTunnelEstablished {
		// RFC 2661 Section 7.2.1: "wait-ctl-reply  Receive SCCCN  Send
		// StopCCN Clean up  idle" and "established  Receive SCCRQ, SCCRP,
		// SCCCN  Send StopCCN Clean up  idle". Section 7.1 counts a message
		// "received in the wrong order" as invalid, and its receipt "should
		// be logged appropriately and the control connection cleared".
		t.logger.Warn("l2tp: SCCCN received out of order; clearing the control connection",
			"state", t.state.String())
		return t.teardownStopCCN(now, ResultCodeValue{Result: resultGeneralError}, l2tpevents.TerminateCauseNASError)
	}
	if t.state != L2TPTunnelWaitCtlConn {
		// Idle has no connection to clear ("idle  Receive SCCCN  Clean up
		// idle"), and a closed tunnel is already cleared.
		t.logger.Debug("l2tp: SCCCN on idle or closed tunnel ignored", "state", t.state.String())
		return nil
	}
	scccn, err := parseSCCCN(payload)
	if err != nil {
		t.logger.Warn("l2tp: malformed SCCCN; sending StopCCN RC=4", "error", err.Error())
		return t.teardownStopCCN(now, ResultCodeValue{Result: resultNotAuthorized}, l2tpevents.TerminateCauseNASError)
	}
	if t.ourChallenge != nil {
		if !scccn.ChallengeResponsePresent {
			t.logger.Warn("l2tp: SCCCN missing Challenge Response; sending StopCCN RC=4")
			return t.teardownStopCCN(now, ResultCodeValue{Result: resultNotAuthorized}, l2tpevents.TerminateCauseNASError)
		}
		if !VerifyChallengeResponse(ChapIDSCCCN, []byte(defaults.SharedSecret), t.ourChallenge, scccn.ChallengeResponseValue) {
			t.logger.Warn("l2tp: SCCCN Challenge Response did not verify; sending StopCCN RC=4")
			return t.teardownStopCCN(now, ResultCodeValue{Result: resultNotAuthorized}, l2tpevents.TerminateCauseNASError)
		}
	}
	t.transition(L2TPTunnelEstablished, "SCCCN received")
	// Seed the dead-peer liveness clock at establishment so detection is
	// measured from a known point even if the establishing exchange did not
	// flow through the liveness update above (defensive; Process normally
	// sets it when the SCCCN is delivered).
	t.lastLiveness = now
	// Release the challenge now that verification succeeded. No consumer
	// reads it past established; keeping it would be a 16-byte leak per
	// tunnel for the tunnel's lifetime.
	t.ourChallenge = nil
	t.logger.Info("l2tp: tunnel now established",
		"peer-host", strconv.Quote(t.peerHostName),
		"peer-tid", t.remoteTID)
	return nil
}

// clearImproperSequence answers a control connection message received in a
// state whose RFC 2661 Section 7.2.1 row says "Send StopCCN, Clean up": it
// logs a warning naming the message and the state, sends StopCCN with Result
// Code 1, and clears every session.
//
// RFC 2661 Section 7.1: "Receipt of an invalid or unrecoverable malformed
// control message should be logged appropriately and the control connection
// cleared to ensure recovery to a known state." An invalid message includes
// "a control message that is received in an improper sequence".
func (t *L2TPTunnel) clearImproperSequence(now time.Time, msgType MessageType) []sendRequest {
	t.logger.Warn("l2tp: control message received in an improper sequence; clearing the control connection",
		"message-type", uint16(msgType), "state", t.state.String())
	return t.teardownStopCCN(now, ResultCodeValue{Result: resultGeneralError}, l2tpevents.TerminateCauseNASError)
}

// teardownStopCCN encodes a StopCCN with the given Result Code into a
// pooled buffer, pushes it through the engine, transitions the tunnel to
// closed, and returns the resulting outbound datagram. Called from FSM
// handlers that decide to tear the tunnel down (bad Challenge Response,
// malformed SCCCN, etc.). The Result Code AVP is RFC 2661 S4.4.2; the
// StopCCN message itself is S6.4.
//
// resultCode is what the peer is told. cause is what accounting is told about
// every session the tunnel carried, and each caller names the one true of it:
// an operator clear names Admin Reset, the keepalive and retransmit timeouts
// name Lost Carrier, and a message ze refused names NAS Error.
func (t *L2TPTunnel) teardownStopCCN(now time.Time, rc ResultCodeValue, cause l2tpevents.TerminateCause) []sendRequest {
	resultCode := rc.Result
	// Clear all sessions before closing the tunnel. Same as handleStopCCN
	// (peer-initiated) per RFC 2661 S6.4. Phase 5: this also queues
	// kernel teardown events and one session-down per session.
	cleared := t.clearSessions(cause)
	if len(cleared) > 0 {
		t.logger.Info("l2tp: teardownStopCCN clearing sessions", "count", len(cleared))
	}

	bodyBuf := GetBuf()
	defer PutBuf(bodyBuf)
	n := writeStopCCNBody(*bodyBuf, t.localTID, rc)

	wire, err := t.engine.Enqueue(0, (*bodyBuf)[:n], now, true)
	if err != nil {
		t.logger.Warn("l2tp: StopCCN enqueue failed", "error", err.Error())
		t.transition(L2TPTunnelClosed, "StopCCN enqueue failed")
		t.engine.Close(now)
		t.resolvePendingCall(callOutcome{err: errCallTunnelSetupFailed, resultCode: resultCode})
		return nil
	}
	t.transition(L2TPTunnelClosed, "StopCCN sent")
	t.engine.Close(now)
	// AC-4: a call still waiting on this tunnel (never placed on a session,
	// because the tunnel never established) fails now. RC=4 (Not Authorized)
	// is reported as an auth failure; every other code as a setup failure.
	failErr := errCallTunnelSetupFailed
	if resultCode == resultNotAuthorized {
		failErr = errCallTunnelAuthFailed
	}
	t.resolvePendingCall(callOutcome{err: failErr, resultCode: resultCode})
	t.logger.Info("l2tp: StopCCN sent; tunnel closed", "result-code", resultCode)
	return t.enqueuedSend(wire)
}

// sccrqInfo collects the fields parseSCCRQ pulls out of the AVP stream.
type sccrqInfo struct {
	MessageType         MessageType
	ProtocolVersion     uint16
	FramingCapabilities uint32
	BearerCapabilities  uint32
	HostName            string
	AssignedTunnelID    uint16
	RecvWindow          uint16
	ChallengePresent    bool
	ChallengeValue      []byte
	TieBreakerPresent   bool
	TieBreakerValue     []byte
}

// parseSCCRQ walks the AVP stream of an SCCRQ body and collects the
// fields the FSM needs. Message Type AVP MUST be first per RFC 2661
// S4.4.1, and every AVP S6.1 makes mandatory MUST be present. Vendor-ID
// != 0 with M=1 aborts the parse (RFC: unrecognized mandatory AVP =>
// tear down).
//
// A failure of one of the S6.1 AVPs is returned as an *sccrqRejection, which
// the reactor answers with a StopCCN (errors.go). Every other failure keeps
// its silent drop.
//
// Presence is tracked in its own flag for each AVP, never inferred from the
// parsed value: 0 is a legal Framing Capabilities (a peer that supports
// neither synchronous nor asynchronous framing) and a legal Protocol Version
// field, so a zero would read as an AVP that arrived.
func parseSCCRQ(payload []byte) (sccrqInfo, error) {
	var info sccrqInfo
	var (
		protocolVersionSeen  bool
		hostNameSeen         bool
		framingSeen          bool
		assignedTunnelIDSeen bool
	)
	iter := NewAVPIterator(payload)
	first := true
	for {
		vendorID, attrType, flags, value, ok := iter.Next()
		if !ok {
			if err := iter.Err(); err != nil {
				return sccrqInfo{}, err
			}
			break
		}
		if flags&FlagUnrecognized != 0 {
			if flags&FlagMandatory == 0 {
				continue
			}
			// A reserved bit is "an invalid value in its header" (Error
			// Code 3); an undefined IETF Attribute Type is an unknown AVP
			// with the M-bit set (Error Code 8).
			if flags&FlagReserved != 0 {
				return sccrqInfo{}, errSCCRQMandatoryReservedBits
			}
			return sccrqInfo{}, errSCCRQUnknownMandatoryAVP
		}
		if skip, err := skipHiddenAVP("SCCRQ", attrType, flags); err != nil {
			// The reactor answers this one with StopCCN rather than drop it.
			return sccrqInfo{}, errSCCRQHiddenNotRevealed
		} else if skip {
			continue
		}
		if vendorID != 0 {
			if flags&FlagMandatory != 0 {
				// RFC 2661 Section 4.2: "Receipt of an unknown AVP that has
				// the M-bit set is catastrophic to the session or tunnel it
				// is associated with." Section 7.2.1 makes the answer a
				// StopCCN, and Section 4.4.2 Error Code 8 names this cause.
				return sccrqInfo{}, errSCCRQUnknownMandatoryVendorAVP
			}
			continue
		}
		if first {
			// RFC 2661 Section 4.4.1: "The Message Type AVP MUST be the first
			// AVP in a message, immediately following the control message
			// header."
			if attrType != AVPMessageType {
				return sccrqInfo{}, errSCCRQMessageTypeNotFirst
			}
			mt, rerr := readAVPUint16(value)
			if rerr != nil {
				return sccrqInfo{}, errSCCRQMessageTypeLength
			}
			info.MessageType = MessageType(mt)
			if info.MessageType != MsgSCCRQ {
				return sccrqInfo{}, fmt.Errorf("l2tp: expected SCCRQ (1), got %d", info.MessageType)
			}
			first = false
			continue
		}
		// Vendor ID = 0, well-formed header. Capture the fields we care
		// about; ignore everything else (RFC: unrecognized non-mandatory
		// AVPs are silently skipped).
		if attrType == AVPProtocolVersion {
			// RFC 2661 Section 4.4.3 draws the Protocol Version AVP as one Ver
			// octet followed by one Rev octet, so any other length is an AVP
			// "formatted incorrectly" in the sense of Section 7.1.
			if len(value) != 2 {
				return sccrqInfo{}, errSCCRQProtocolVersionLength
			}
			info.ProtocolVersion = binary.BigEndian.Uint16(value)
			protocolVersionSeen = true
			continue
		}
		if attrType == AVPFramingCapabilities {
			// The read error is not discarded: a 3-octet Framing Capabilities
			// AVP would otherwise leave the field 0, and 0 is a legal mask,
			// so the tunnel would establish on a value no peer sent.
			v, rerr := readAVPUint32(value)
			if rerr != nil {
				return sccrqInfo{}, errSCCRQFramingLength
			}
			info.FramingCapabilities = v
			framingSeen = true
			continue
		}
		if attrType == AVPBearerCapabilities {
			v, rerr := readAVPUint32(value)
			if rerr == nil {
				info.BearerCapabilities = v
			}
			continue
		}
		if attrType == AVPHostName {
			// RFC 2661 Section 4.4.3: "The Host Name is of arbitrary length,
			// but MUST be at least 1 octet."
			if len(value) == 0 {
				return sccrqInfo{}, errSCCRQHostNameEmpty
			}
			info.HostName = string(value)
			hostNameSeen = true
			continue
		}
		if attrType == AVPAssignedTunnelID {
			v, rerr := readAVPUint16(value)
			if rerr != nil {
				return sccrqInfo{}, errSCCRQAssignedTunnelIDLen
			}
			// RFC 2661 Section 4.4.3: "The Assigned Tunnel ID is a 2 octet
			// non-zero unsigned integer."
			if v == 0 {
				return sccrqInfo{}, errZeroAssignedTunnelID
			}
			info.AssignedTunnelID = v
			assignedTunnelIDSeen = true
			continue
		}
		if attrType == AVPReceiveWindowSize {
			v, rerr := readAVPUint16(value)
			if rerr == nil {
				info.RecvWindow = v
			}
			continue
		}
		if attrType == AVPChallenge {
			// RFC 2661 S4.4.3: "The Challenge is one or more octets of
			// random data", so a zero-length Challenge is illegal. An
			// empty Challenge AVP would make the peer's Response trivially
			// forgeable (MD5(chapID||secret)) and would fire the
			// ChallengeResponse panic guard in auth.go. Reject at the
			// edge so no tunnel state is allocated for the offender.
			if len(value) == 0 {
				return sccrqInfo{}, errors.New("l2tp: Challenge AVP must carry at least one octet (RFC 2661 S4.4.3)")
			}
			info.ChallengePresent = true
			info.ChallengeValue = append([]byte(nil), value...)
			continue
		}
		if attrType == AVPTieBreaker {
			// RFC 2661 S4.4.3: Tie Breaker is a fixed 8-byte value. Wrong
			// lengths would distort byte-wise comparison (a 1-byte value
			// always compares lower than any 8-byte value) and let a
			// misbehaving peer win every collision by underrunning.
			if len(value) != 8 {
				return sccrqInfo{}, fmt.Errorf("l2tp: Tie Breaker AVP must be 8 bytes (RFC 2661 S4.4.3), got %d", len(value))
			}
			info.TieBreakerPresent = true
			info.TieBreakerValue = append([]byte(nil), value...)
			continue
		}
		// Anything else (Firmware Revision, Vendor Name, etc.) is
		// optional and ignored for phase-3 purposes.
	}
	// RFC 2661 Section 6.1: "The following AVPs MUST be present in the SCCRQ:
	// Message Type AVP, Protocol Version, Host Name, Framing Capabilities,
	// Assigned Tunnel ID." The order below is the RFC's own. `first` is still
	// set when no AVP carried a Message Type, an empty body included.
	if first {
		return sccrqInfo{}, errSCCRQNoMessageType
	}
	if !protocolVersionSeen {
		return sccrqInfo{}, errSCCRQNoProtocolVersion
	}
	// Present and readable is not the same as acceptable. RFC 2661 Section
	// 4.4.3 fixes the value at version 1 revision 0, and Section 4.4.2 gives
	// any other value its own Result Code rather than the general one, so the
	// version is judged here beside the AVPs that must be present and never
	// after a tunnel exists.
	if info.ProtocolVersion != protocolVersionSupported {
		return sccrqInfo{}, errSCCRQProtocolVersionUnsupported
	}
	if !hostNameSeen {
		return sccrqInfo{}, errSCCRQNoHostName
	}
	if !framingSeen {
		return sccrqInfo{}, errSCCRQNoFramingCapabilities
	}
	if !assignedTunnelIDSeen {
		return sccrqInfo{}, errSCCRQNoAssignedTunnelID
	}
	return info, nil
}

// writeSCCRPBody writes the AVP body of an SCCRP into buf starting at
// offset 0 and returns the byte length written. When ourChallenge is
// non-nil, a Challenge AVP carrying our 16-byte random value is appended;
// when peerResponse is non-nil, a Challenge Response AVP carrying the
// peer's expected response is appended. Both are mandatory (M=1) AVPs
// per RFC 2661 S4.4.3. Caller supplies a pooled buffer; no `append` or
// `make`.
//
// Uses `off += Write*` because ze's L2TP wire helpers return bytes
// written, NOT new offset. Mixing `=` for one and `+=` for another
// corrupts the buffer silently.
func writeSCCRPBody(buf []byte, localTID uint16, d TunnelDefaults, ourChallenge, peerResponse []byte) int {
	off := 0
	off += WriteAVPUint16(buf, off, true, AVPMessageType, uint16(MsgSCCRP))
	// Protocol Version AVP carries 2 bytes: ver=1, rev=0 -> 0x01 0x00.
	off += WriteAVPBytes(buf, off, true, 0, AVPProtocolVersion, protocolVersionValue[:])
	off += WriteAVPUint32(buf, off, true, AVPFramingCapabilities, d.FramingCapabilities)
	off += WriteAVPUint32(buf, off, true, AVPBearerCapabilities, d.BearerCapabilities)
	off += WriteAVPString(buf, off, true, AVPHostName, d.HostName)
	off += WriteAVPUint16(buf, off, true, AVPAssignedTunnelID, localTID)
	off += WriteAVPUint16(buf, off, true, AVPReceiveWindowSize, d.RecvWindow)
	if len(ourChallenge) > 0 {
		off += WriteAVPBytes(buf, off, true, 0, AVPChallenge, ourChallenge)
	}
	if len(peerResponse) > 0 {
		off += WriteAVPBytes(buf, off, true, 0, AVPChallengeResponse, peerResponse)
	}
	return off
}

// writeStopCCNBody writes the AVP body of a StopCCN into buf starting at
// offset 0 and returns the byte length written. RFC 2661 S6.4 lists the
// AVPs a StopCCN MUST carry; the Result Code AVP itself is S4.4.2:
//   - Message Type AVP (value = StopCCN = 4)
//   - Assigned Tunnel ID AVP (our local TID, so the peer can correlate
//     the teardown with the tunnel in its own map)
//   - Result Code AVP (compound; rc as given. A caller that sends Result
//     Code 2 MUST set ErrorPresent, because that Result Code says the
//     Error Code carries the detail.)
func writeStopCCNBody(buf []byte, localTID uint16, rc ResultCodeValue) int {
	off := 0
	off += WriteAVPUint16(buf, off, true, AVPMessageType, uint16(MsgStopCCN))
	off += WriteAVPUint16(buf, off, true, AVPAssignedTunnelID, localTID)
	off += writeAVPResultCode(buf, off, rc)
	return off
}

// scccnInfo collects the fields parseSCCCN extracts from an SCCCN body.
type scccnInfo struct {
	MessageType              MessageType
	ChallengeResponsePresent bool
	ChallengeResponseValue   []byte
}

// parseSCCCN walks the AVP stream of an SCCCN body and collects the
// fields the FSM needs. Message Type AVP MUST be first (RFC 2661 S4.4.1);
// Challenge Response is optional on the wire but required when the
// caller established a Challenge during SCCRP emission -- that check is
// the caller's concern.
func parseSCCCN(payload []byte) (scccnInfo, error) {
	var info scccnInfo
	iter := NewAVPIterator(payload)
	first := true
	for {
		vendorID, attrType, flags, value, ok := iter.Next()
		if !ok {
			if err := iter.Err(); err != nil {
				return scccnInfo{}, err
			}
			break
		}
		if flags&FlagUnrecognized != 0 {
			if flags&FlagMandatory != 0 {
				return scccnInfo{}, fmt.Errorf("l2tp: mandatory SCCCN AVP type %d not recognized", attrType)
			}
			continue
		}
		if skip, err := skipHiddenAVP("SCCCN", attrType, flags); err != nil {
			return scccnInfo{}, err
		} else if skip {
			continue
		}
		if vendorID != 0 {
			if flags&FlagMandatory != 0 {
				return scccnInfo{}, fmt.Errorf("l2tp: mandatory SCCCN vendor %d AVP not recognized", vendorID)
			}
			continue
		}
		if first {
			if attrType != AVPMessageType {
				return scccnInfo{}, errors.New("l2tp: first SCCCN AVP must be Message Type (RFC 2661 S4.4.1)")
			}
			mt, rerr := readAVPUint16(value)
			if rerr != nil {
				return scccnInfo{}, fmt.Errorf("l2tp: read SCCCN message type: %w", rerr)
			}
			info.MessageType = MessageType(mt)
			if info.MessageType != MsgSCCCN {
				return scccnInfo{}, fmt.Errorf("l2tp: expected SCCCN (3), got %d", info.MessageType)
			}
			first = false
			continue
		}
		if attrType == AVPChallengeResponse {
			info.ChallengeResponsePresent = true
			info.ChallengeResponseValue = append([]byte(nil), value...)
			continue
		}
		// Any other AVP (including unexpected ones) is ignored; SCCCN
		// carries only the Challenge Response AVP in the phase-4 scope.
	}
	if first {
		return scccnInfo{}, errors.New("l2tp: empty SCCCN body")
	}
	return info, nil
}

// protocolVersionValue is the 2-byte Protocol Version AVP value (v1 rev0)
// per RFC 2661 S4.4.3. Shared across all outbound control messages.
var protocolVersionValue = [2]byte{0x01, 0x00}

// protocolVersionSupported is protocolVersionValue read as the 2-octet
// unsigned integer parseSCCRQ produces, so the version ze writes and the
// version ze accepts are one declaration.
var protocolVersionSupported = binary.BigEndian.Uint16(protocolVersionValue[:])

// StopCCN Result Codes (RFC 2661 S4.4.2). The name of each constant is
// NOT the RFC's wording; the comment is. Read the value, not the name.
const (
	resultGeneralError       uint16 = 1 // "General request to clear control connection"
	resultProtocolError      uint16 = 2 // "General error--Error Code indicates the problem"
	resultNotAuthorized      uint16 = 4 // "Requester is not authorized to establish a control connection"
	resultVersionUnsupported uint16 = 5 // "The protocol version of the requester is not supported"
	resultAdministrative     uint16 = 6 // "Administrative shutdown"
)

// General Error Codes carried in the Result Code AVP's optional second
// field (RFC 2661 S4.4.2). Meaningful only beside resultProtocolError,
// which is the Result Code that delegates the detail to this field.
const (
	errorValueOutOfRange     uint16 = 3 // "One of the field values was out of range or reserved field was non-zero"
	errorUnknownMandatoryAVP uint16 = 8 // "Session or tunnel was shutdown due to receipt of an unknown AVP with the M-bit set"
)

// handleStopCCN processes a peer-sent StopCCN on any tunnel state.
// The tunnel transitions to closed and the engine begins its retention
// window. During retention, the engine continues to ACK retransmitted
// StopCCNs via the NeedsZLB path. AC-14.
//
// RFC 2661 S6.4: on a StopCCN "all active sessions are implicitly
// cleared" and the control connection closes. S5.7 states the teardown
// procedure.
func (t *L2TPTunnel) handleStopCCN(now time.Time, payload []byte) []sendRequest {
	if t.state == L2TPTunnelClosed {
		t.logger.Debug("l2tp: StopCCN on already-closed tunnel ignored")
		return nil
	}
	info, err := parseStopCCN(payload)
	if err != nil {
		// RFC 2661 Section 4.1: "If the M bit is set on an unrecognized AVP
		// within a message associated with the overall tunnel, the entire
		// tunnel (and all sessions within) MUST be terminated." Section 7.1
		// clears the control connection for any other malformed message.
		// The peer asked to stop, so no StopCCN goes back: the tunnel closes
		// here exactly as it does for a well-formed StopCCN.
		t.logger.Warn("l2tp: malformed StopCCN; closing the tunnel", "error", err.Error())
		t.closeOnPeerStopCCN(now, "malformed StopCCN received")
		return nil
	}
	t.closeOnPeerStopCCN(now, "StopCCN received")
	t.logger.Info("l2tp: peer StopCCN received; tunnel closed",
		"result", info.Result,
		"error-code", info.Error,
		"message", strconv.Quote(info.Message))
	return nil
}

// closeOnPeerStopCCN clears every session and closes the tunnel after the
// peer sent a StopCCN, well-formed or not. reason names the transition.
func (t *L2TPTunnel) closeOnPeerStopCCN(now time.Time, reason string) {
	// AC-9: cascade CDN to all active sessions before closing tunnel.
	// RFC 2661 S6.4: on a StopCCN "all active sessions are implicitly
	// cleared".
	// The peer ended the control connection, so the transport under every
	// session on it is gone. RFC 2866 Section 5.10 value 3, Lost Service:
	// "Service can no longer be provided; for example, user's connection to a
	// host was interrupted." That is true whatever Result Code the peer
	// stated, and it is what ze can attribute without reading the peer's
	// intent into a billing record.
	cleared := t.clearSessions(l2tpevents.TerminateCauseLostService)
	if len(cleared) > 0 {
		t.logger.Info("l2tp: StopCCN clearing sessions", "count", len(cleared))
	}
	t.transition(L2TPTunnelClosed, reason)
	t.engine.Close(now)
}

// stopCCNInfo collects the fields parseStopCCN extracts from a StopCCN body.
type stopCCNInfo struct {
	AssignedTunnelID uint16
	Result           uint16
	Error            uint16
	Message          string
}

// parseStopCCN walks the AVP stream of a StopCCN body and collects the
// required fields. Message Type AVP MUST be first (RFC 2661 S4.4.1);
// Assigned Tunnel ID and Result Code are required per S6.4.
func parseStopCCN(payload []byte) (stopCCNInfo, error) {
	var info stopCCNInfo
	var assignedTIDSeen, resultCodeSeen bool
	iter := NewAVPIterator(payload)
	first := true
	for {
		vendorID, attrType, flags, value, ok := iter.Next()
		if !ok {
			if err := iter.Err(); err != nil {
				return stopCCNInfo{}, err
			}
			break
		}
		if flags&FlagUnrecognized != 0 {
			if flags&FlagMandatory != 0 {
				return stopCCNInfo{}, fmt.Errorf("l2tp: mandatory StopCCN AVP type %d not recognized", attrType)
			}
			continue
		}
		if skip, err := skipHiddenAVP("StopCCN", attrType, flags); err != nil {
			return stopCCNInfo{}, err
		} else if skip {
			continue
		}
		if vendorID != 0 {
			if flags&FlagMandatory != 0 {
				return stopCCNInfo{}, fmt.Errorf("l2tp: mandatory StopCCN vendor %d AVP not recognized", vendorID)
			}
			continue
		}
		if first {
			if attrType != AVPMessageType {
				return stopCCNInfo{}, errors.New("l2tp: first StopCCN AVP must be Message Type (RFC 2661 S4.4.1)")
			}
			mt, rerr := readAVPUint16(value)
			if rerr != nil {
				return stopCCNInfo{}, fmt.Errorf("l2tp: read StopCCN message type: %w", rerr)
			}
			if MessageType(mt) != MsgStopCCN {
				return stopCCNInfo{}, fmt.Errorf("l2tp: expected StopCCN (4), got %d", mt)
			}
			first = false
			continue
		}
		if attrType == AVPAssignedTunnelID {
			v, rerr := readAVPUint16(value)
			if rerr != nil {
				return stopCCNInfo{}, fmt.Errorf("l2tp: read StopCCN assigned tunnel id: %w", rerr)
			}
			info.AssignedTunnelID = v
			assignedTIDSeen = true
			continue
		}
		if attrType == AVPResultCode {
			rc, rerr := readResultCode(value)
			if rerr != nil {
				return stopCCNInfo{}, fmt.Errorf("l2tp: read StopCCN result code: %w", rerr)
			}
			info.Result = rc.Result
			if rc.ErrorPresent {
				info.Error = rc.Error
			}
			info.Message = rc.Message
			resultCodeSeen = true
			continue
		}
	}
	if first {
		return stopCCNInfo{}, errors.New("l2tp: empty StopCCN body")
	}
	// RFC 2661 Section 6.4: "The following AVPs MUST be present in the StopCCN:"
	//
	//	Message Type
	//	Assigned Tunnel ID
	//	Result Code
	if !assignedTIDSeen {
		return stopCCNInfo{}, errors.New("l2tp: StopCCN missing Assigned Tunnel ID AVP (RFC 2661 S6.4)")
	}
	if !resultCodeSeen {
		return stopCCNInfo{}, errors.New("l2tp: StopCCN missing Result Code AVP (RFC 2661 S6.4)")
	}
	return info, nil
}

// handleHello reads a peer HELLO body. A clean body needs no action beyond
// the ACK: the engine's NeedsZLB path already schedules the ZLB, and the
// reactor's Process caller resets lastActivity.
//
// HELLO is a message associated with the overall tunnel, so an unrecognized
// AVP with the M bit set in it clears the tunnel with Error Code 8, and a
// body the iterator cannot walk clears it as Section 7.1 malformed.
func (t *L2TPTunnel) handleHello(now time.Time, payload []byte) []sendRequest {
	err := parseHello(payload)
	if err == nil {
		t.logger.Debug("l2tp: Hello received")
		return nil
	}
	t.logger.Warn("l2tp: HELLO refused; clearing the control connection", "error", err.Error())
	errorCode := errorValueOutOfRange
	if errors.Is(err, errUnrecognizedMandatoryAVP) {
		// RFC 2661 Section 4.1: "If the M bit is set on an unrecognized AVP
		// within a message associated with the overall tunnel, the entire
		// tunnel (and all sessions within) MUST be terminated."
		errorCode = errorUnknownMandatoryAVP
	}
	return t.teardownStopCCN(now, ResultCodeValue{
		Result:       resultProtocolError,
		ErrorPresent: true,
		Error:        errorCode,
	}, l2tpevents.TerminateCauseNASError)
}

// parseHello walks a HELLO body through the same AVPIterator every other
// parser uses. RFC 2661 Section 6.5 gives HELLO the Message Type AVP alone,
// so every other AVP is one ze does not act on: M=0 is skipped, and M=1 on a
// vendor, hidden or unrecognized AVP returns errUnrecognizedMandatoryAVP.
// A recognized IETF AVP is skipped whatever its M bit, because Section 4.1
// terminates only on an unrecognized one. Returns nil for a clean body.
func parseHello(payload []byte) error {
	iter := NewAVPIterator(payload)
	for {
		vendorID, attrType, flags, _, ok := iter.Next()
		if !ok {
			return iter.Err()
		}
		if flags&FlagMandatory == 0 {
			continue
		}
		if flags&FlagUnrecognized != 0 {
			return fmt.Errorf("%w: HELLO AVP type %d", errUnrecognizedMandatoryAVP, attrType)
		}
		if vendorID != 0 {
			return fmt.Errorf("%w: HELLO vendor %d AVP type %d", errUnrecognizedMandatoryAVP, vendorID, attrType)
		}
		if flags&FlagHidden != 0 {
			return fmt.Errorf("%w: hidden HELLO AVP type %d", errUnrecognizedMandatoryAVP, attrType)
		}
	}
}

// handleHelloTimer is called by the reactor when the HELLO interval
// has elapsed without peer activity on an established tunnel. It
// enqueues a HELLO control message (body = Message Type AVP only,
// MsgHello = 6) through the reliable engine. The peer's ZLB ACK will
// flow through the engine's NeedsZLB path; no FSM response is needed.
// AC-12.
//
// RFC 2661 S5.5: a Hello message (S6.5) is sent after a dead interval during
// which a control message has not been received.
func (t *L2TPTunnel) handleHelloTimer(now time.Time) []sendRequest {
	if t.state != L2TPTunnelEstablished {
		return nil
	}
	bodyBuf := GetBuf()
	defer PutBuf(bodyBuf)
	n := WriteAVPUint16(*bodyBuf, 0, true, AVPMessageType, uint16(MsgHello))
	wire, err := t.engine.Enqueue(0, (*bodyBuf)[:n], now, true)
	if err != nil {
		t.logger.Warn("l2tp: HELLO enqueue failed", "error", err.Error())
		return nil
	}
	t.logger.Debug("l2tp: HELLO sent on silence timeout")
	return t.enqueuedSend(wire)
}
