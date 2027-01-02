// Design: docs/architecture/ike/ipsec-14-responder.md -- IKE responder handshake (mirror of the initiator)
// Related: ts_narrow.go -- RFC 7296 Section 2.9 narrowing of the initiator's traffic selectors
// RFC: standards/rfc/short/rfc7296.md -- IKE_SA_INIT / IKE_AUTH responder (Sections 1.2, 2.4, 2.15)

package engine

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
)

// newResponderSA creates the SA for an inbound (responder) IKE exchange. The peer
// is the IKE-SA initiator, so InitiatorSPI is taken from the request and we
// generate our own ResponderSPI; IsInitiator is false, which flips SK key
// direction, AUTH octets, and Child SA key roles throughout the engine. The DH
// exchange is created later in handleSAInitRequest, once the group is negotiated.
func newResponderSA(peerName string, peer ipsec.SiteToSitePeer, ikeGroup ipsec.IKEGroup, espGroup ipsec.ESPGroup, initiatorSPI [8]byte) (*SA, error) {
	rspi, err := GenerateSPI()
	if err != nil {
		return nil, err
	}
	nonce, err := GenerateNonce(nonceLen)
	if err != nil {
		return nil, err
	}
	return &SA{
		PeerName:     peerName,
		PeerCfg:      peer,
		IKEGroup:     ikeGroup,
		ESPGroup:     espGroup,
		InitiatorSPI: initiatorSPI,
		ResponderSPI: rspi,
		IsInitiator:  false,
		State:        StateIdle,
		LocalNonce:   nonce,
		CreatedAt:    time.Now(),
	}, nil
}

// handleResponderInbound processes inbound handshake requests for a responder SA.
// It runs on the shared dispatch goroutine (established=false); post-establishment
// traffic is routed to the owner loop instead. Every message here is a request from
// the initiator. RFC 7296 Section 1.2, Section 2.16.
func (ps *PeerSession) handleResponderInbound(sa *SA, msg *wire.Message, pkt transport.Packet, tr *transport.UDPTransport, log *slog.Logger) {
	ps.childLifecycleMu.Lock()
	defer ps.childLifecycleMu.Unlock()
	if msg.Header.Flags&wire.FlagResponse != 0 {
		log.Debug("ike: responder ignoring unexpected response", "peer", sa.PeerName, "state", sa.State)
		return
	}
	sa.replyLocal, sa.replyRemote, sa.replyNATT = pkt.LocalAddr, pkt.RemoteAddr, pkt.NATT
	defer func() { sa.replyLocal, sa.replyRemote, sa.replyNATT = nil, nil, false }()
	switch sa.State {
	case StateIdle:
		if msg.Header.ExchangeType == wire.ExchangeIKESAInit {
			handleSAInitRequest(sa, msg, pkt.Data, tr, pkt.RemoteAddr, log)
		}
	case StateSAInitReceived:
		switch msg.Header.ExchangeType {
		case wire.ExchangeIKESAInit:
			resendResponderSAInit(sa, pkt.Data, tr, pkt.RemoteAddr, log)
		case wire.ExchangeIKEAuth:
			ps.handleAuthRequest(sa, msg, pkt.Data, tr, pkt.RemoteAddr, log)
		}
	case StateEAPInProgress:
		if msg.Header.ExchangeType == wire.ExchangeIKEAuth {
			// The EAP exchange spans several round trips. It holds this window open
			// far longer than the direct path does. A lost response there is answered
			// by a retransmission of the request (RFC 7296 Section 2.1).
			//
			// Without this guard the duplicate reaches handleResponderEAP. That
			// function decrypts it, finds neither an EAP nor an AUTH payload, and
			// kills the SA.
			if replayCachedResponse(sa, msg, pkt, tr, suppressedUnauthenticatedHandshake, log) {
				return
			}
			ps.handleResponderEAP(sa, msg, pkt.Data, tr, pkt.RemoteAddr, log)
		}
	case StateAuthReceived:
		if msg.Header.ExchangeType == wire.ExchangeIKEAuth {
			// RFC 4739 rounds: the first response is cached, and a retransmission of
			// the first request draws it again rather than being read as a round
			// (RFC 7296 Section 2.1).
			if replayCachedResponse(sa, msg, pkt, tr, suppressedUnauthenticatedHandshake, log) {
				return
			}
			ps.handleResponderAuthRound(sa, msg, pkt.Data, tr, pkt.RemoteAddr, log)
		}
	case StateEstablished:
		// Narrow window before a run loop adopts the SA into the owner loop: a
		// retransmitted final IKE_AUTH is answered from the cached response. A held
		// successor never reaches here: handleInbound answers its requests through
		// handleHeldSuccessorInbound (held_successor.go).
		replayCachedResponse(sa, msg, pkt, tr, suppressedUnauthenticatedEstablished, log)
	case StateAuthSent, StateSAInitSent, StateDead:
		log.Debug("ike: responder message in unexpected state", "peer", sa.PeerName, "state", sa.State)
	default:
		panic("BUG: unknown IKE SA state in responder dispatch")
	}
}

// replayCachedResponse answers a retransmitted request from sa.lastResponse on the
// pre-adoption dispatch path, before runResponder moves the SA into its owner loop.
//
// It reports whether msgID names the cached response. A true result means the caller
// MUST NOT process the message again. That holds whether or not a datagram goes back.
// A guard below can refuse to ANSWER a duplicate. No guard makes it safe to REPROCESS
// one.
//
// RFC 7296 Section 2.1: "the responder MUST ignore the retransmitted request except
// insofar as it causes a retransmission of the response".
//
// THE DESTINATION IS THE OBSERVED SOURCE, as at the sibling replay site in
// handleOwnedInbound (inbound.go). The stored endpoint is no substitute here.
//
// Without MOBIKE, adoptAuthenticatedEndpoint is the only writer of sa.peerEndpoint
// before establishment. On the EAP path handleAuthRequest returns at its startResponderEAP
// call and never reaches it, and handleResponderEAP adopts only once the final
// AUTH-from-MSK verifies. peerEndpoint therefore stays nil for every EAP round before that
// one, and sa.remoteUDPAddr falls back to the CONFIGURED remote address. For a peer behind
// a NAT that address is never the mapped port the request arrived from.
//
// RFC 7296 Section 2.11 states the same answer directly. An implementation
// "MUST respond to the address and port from which the request was received".
//
// An attacker therefore chooses this destination. The cached IKE_AUTH response is
// several hundred octets, and the request that draws it is a 28-byte header. An unguarded
// replay is a spoofable amplifier. Three guards bound it, and each is needed.
//
// RFC 7296 Section 2.4 MUST, requirement RFC7296-2.4-12: "Implementations MUST limit
// the rate at which they take actions based on unprotected messages". The guards below
// serve that one obligation. Every genuine retransmission carries an Encrypted payload.
// carriesSKPayload therefore separates a real one from a forged header, with no decrypt
// (notify_error.go). The token bucket then caps what survives it. Last, a repeat whose
// source is not the stored endpoint must authenticate, so a forger cannot choose the
// destination. Without MOBIKE no endpoint is stored before the peer authenticated, so
// every repeat must. With MOBIKE, handleAuthRequest stores the source of the first IKE_AUTH
// before it verifies AUTH, and a repeat from there is answered without this check. That is
// harmless, because the source came from a message that decrypted.
// reason names that drop in ze_ipsec_error_notify_suppressed_total.
//
// Refusing to answer is a CHOICE the RFC permits, not an obligation it imposes, and the
// difference matters to anyone reading this guard later. Section 2.21.4 says of a
// message outside a known IKE SA that "if the message is marked as a request, the node
// can audit the suspicious event and MAY send a response". Its MUST NOTs govern other
// cases, among them a message marked as a RESPONSE and a peer receiving the unprotected
// INVALID_IKE_SPI Notify that answer produces. None of them is the case here. Ze refuses
// because the amplification is not worth the courtesy, not because 2.21.4 forbids it.
func replayCachedResponse(sa *SA, msg *wire.Message, pkt transport.Packet, tr *transport.UDPTransport, reason string, log *slog.Logger) bool {
	if !sa.lastResponseSet || msg.Header.MessageID != sa.lastResponseID {
		return false
	}
	if tr == nil || pkt.RemoteAddr == nil {
		return true
	}
	if !carriesSKPayload(msg) {
		log.Debug("ike: unprotected message at the cached message id, not answered",
			"peer", sa.PeerName, "src", pkt.RemoteAddr)
		countErrorNotifySuppressed("unprotected-retransmit")
		return true
	}
	if !sa.cachedReplayAllowed() {
		log.Debug("ike: cached IKE_AUTH replay rate limited", "peer", sa.PeerName, "src", pkt.RemoteAddr)
		countErrorNotifySuppressed("replay-rate-limited")
		return true
	}
	if sa.peerEndpoint == nil || !sameUDPEndpoint(sa.peerEndpoint, pkt.RemoteAddr) {
		// RFC 7296 Section 2.4. An error (errInnerParse) marks a repeat that authenticated
		// and does not parse. It is the peer's own, so it is answered.
		_, dropped, _ := openProtected(sa, msg, pkt.Data, reason, log) //nolint:errcheck // only a drop stops the answer
		if dropped {
			return true
		}
	}
	// sendReply, not tr.Send. RFC 3948 Section 2.2 needs the non-ESP marker when the
	// request reached the NAT-T socket. A bare replay there is one the peer reads as
	// ESP, and drops.
	// refuse-by-default: guards handleResponderInbound -- cached UDP replay send failure is best-effort because the initiator retransmits if needed
	if err := sendReplyFrom(tr, sa.lastResponse, pkt.LocalAddr, pkt.RemoteAddr); err != nil {
		log.Debug("ike: resend cached IKE_AUTH response failed", "peer", sa.PeerName, "error", err)
	}
	return true
}

// handleSAInitRequest processes an inbound IKE_SA_INIT request as the responder:
// negotiate a proposal, complete the DH exchange, derive the SK_* hierarchy, and
// send the IKE_SA_INIT response. Mirrors handleSAInitResponse (initiator).
// RFC 7296 Section 1.2, Section 2.7.
func handleSAInitRequest(sa *SA, msg *wire.Message, rawMsg []byte, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	// tryResponderSAInit stored these octets before it published the SA. Writing them again
	// would race the other receive loop, which compares them (SATable.lookupSAInitRequest).
	if !bytes.Equal(sa.InitiatorSAInitMsg, rawMsg) {
		sa.InitiatorSAInitMsg = bytes.Clone(rawMsg)
	}

	var remoteSA *wire.PayloadSA
	var remoteKE *wire.PayloadKE
	var remoteNonce *wire.PayloadNonce
	for _, pe := range msg.Payloads {
		switch p := pe.Payload.(type) {
		case *wire.PayloadSA:
			remoteSA = p
		case *wire.PayloadKE:
			remoteKE = p
		case *wire.PayloadNonce:
			remoteNonce = p
		case *wire.PayloadNotify:
			if p.NotifyMsgType == wire.NotifySignatureHashAlgorithms {
				sa.RemoteHashAlgos = parseHashAlgoNotify(p.NotificationData)
			}
		}
	}
	if remoteSA == nil || remoteKE == nil || remoteNonce == nil {
		log.Warn("ike: incomplete IKE_SA_INIT request", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}
	// RFC 7296 Section 3.3: the first Proposal MUST have a Proposal Num of one.
	// Each later structure MUST be one greater than the previous one.
	// This message is a request, so its SA payload is always an offer.
	// A response carries the accepted number instead (Section 3.3.1).
	// That number is not checked here.
	if err := remoteSA.ValidateOfferNumbering(); err != nil {
		log.Warn("ike: IKE_SA_INIT request has misnumbered proposals",
			"peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	// RFC 7296 Section 3.3.1: for an initial IKE SA negotiation the SPI Size field MUST be
	// zero, because the SPI comes from the outer header. An IKE_SA_INIT IS that initial
	// negotiation, so the rule applies here and nowhere the exchange is unknown. A later
	// negotiation runs as a CREATE_CHILD_SA, and it carries an 8-octet SPI.
	if err := remoteSA.ValidateInitialSPISize(); err != nil {
		log.Warn("ike: IKE_SA_INIT request carries an SPI in its proposals",
			"peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	// RFC 7296 Section 2.7: responder selects exactly one proposal.
	localProposals, err := localIKEProposals(sa.IKEGroup)
	if err != nil {
		// No configured proposal can be offered, so none is acceptable: the peer is
		// answered as for any offer this node cannot accept, and the cause is logged.
		log.Warn("ike: configured IKE proposals do not resolve", "peer", sa.PeerName, "error", err)
		sendSAInitNotify(sa, tr, remote, wire.NotifyNoProposalChosen, nil, log)
		sa.State = StateDead
		return
	}
	remoteProposals := wireProposalsToIKE(remoteSA.Proposals)
	chosen, err := crypto.NegotiateIKE(remoteProposals, localProposals)
	if err != nil {
		// RFC 7296 Sections 3.3.2, 3.3.3, and 3.3.6: IKE supports ENCR, PRF, INTEG*,
		// and D-H only; proposals carrying any other Transform Type (including Type 5 ESN)
		// fail negotiation while remaining proposals in the SA payload are still tried.
		log.Warn("ike: no acceptable proposal from initiator", "peer", sa.PeerName, "error", err)
		sendSAInitNotify(sa, tr, remote, wire.NotifyNoProposalChosen, nil, log)
		sa.State = StateDead
		return
	}
	sa.Proposal = chosen
	logKeyLengthUpgrade(log, sa.PeerName, chosen)

	// RFC 7296 Section 1.2: the KEi group must equal the selected DH group, else
	// respond with INVALID_KE_PAYLOAD carrying the group we accept.
	dhGroupID := chosen.DHGroup.ID
	if uint16(dhGroupID) != remoteKE.DHGroup {
		log.Info("ike: initiator KE group mismatch", "peer", sa.PeerName, "want", uint16(dhGroupID), "got", remoteKE.DHGroup)
		grp := []byte{byte(uint16(dhGroupID) >> 8), byte(dhGroupID)}
		sendSAInitNotify(sa, tr, remote, wire.NotifyInvalidKEPayload, grp, log)
		sa.State = StateDead
		return
	}

	dh, err := crypto.NewDHExchange(dhGroupID)
	if err != nil {
		log.Warn("ike: responder DH create failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	sa.LocalDH = dh
	sa.RemoteNonce = remoteNonce.NonceData
	sa.RemoteDHPub = remoteKE.KeyExchangeData

	detectResponderNAT(sa, msg)

	sharedSecret, err := dh.SharedSecret(sa.RemoteDHPub)
	if err != nil {
		log.Warn("ike: responder DH shared secret failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	// RFC 7296 Section 2.14: SKEYSEED and SK_* use absolute Ni | Nr | SPIi | SPIr.
	skeyseed, err := crypto.DeriveSKEYSEED(chosen.PRF.ID, sa.initiatorNonce(), sa.responderNonce(), sharedSecret)
	if err != nil {
		clear(sharedSecret)
		log.Warn("ike: responder SKEYSEED failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	skKeys, err := crypto.DeriveSKKeys(
		chosen.PRF.ID, skeyseed,
		sa.initiatorNonce(), sa.responderNonce(),
		sa.InitiatorSPI[:], sa.ResponderSPI[:],
		chosen.Encryption, chosen.Integrity,
	)
	clear(sharedSecret)
	clear(skeyseed)
	if err != nil {
		log.Warn("ike: responder SK key derivation failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	sa.SKKeys = skKeys

	resp, err := buildSAInitResponse(sa, chosen)
	if err != nil {
		log.Warn("ike: IKE_SA_INIT response too large, dropping", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	sa.ResponderSAInitMsg = append([]byte(nil), resp...)
	sa.LocalDH.Clear()

	// RFC 7296 Section 2.3: cache the response and advance the expected request ID
	// so the peer's IKE_AUTH (message ID 1) is accepted next.
	cacheResponse(sa, msg.Header.MessageID, resp)
	sa.State = StateSAInitReceived
	sa.LastSentMsg = resp
	// RFC 7296 Section 2.23 lets an initiator use port 4500 from the very start, so
	// even an IKE_SA_INIT response can need the non-ESP marker. sendReply reads the
	// arrival socket and frames the answer for it.
	//
	// A session with no transport has nothing to answer on, and that is not a
	// failure: the unit harness drives this function with neither. The send is
	// therefore skipped rather than reported.
	if tr != nil && remote != nil {
		if err := sendReplyFrom(tr, resp, sa.replyLocal, remote); err != nil {
			log.Warn("ike: send IKE_SA_INIT response failed", "peer", sa.PeerName, "error", err)
		}
	}
	log.Debug("ike: sent IKE_SA_INIT response (responder)", "peer", sa.PeerName,
		"ispi", SPIHex(sa.InitiatorSPI), "rspi", SPIHex(sa.ResponderSPI))
}

// resendResponderSAInit replays the cached IKE_SA_INIT response when request is the
// IKE_SA_INIT this SA answered: the initiator did not receive the first response. Any other
// datagram draws nothing.
//
// RFC 7296 Section 2.1: "The responder MUST never retransmit a response unless it receives a
// retransmission of the request." And: "A retransmission from the initiator MUST be bitwise
// identical to the original request." Nothing authenticates an IKE_SA_INIT, so the octets
// are the only evidence. A header alone could otherwise draw the whole response to an
// address its sender chose.
func resendResponderSAInit(sa *SA, request []byte, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	if len(sa.ResponderSAInitMsg) == 0 {
		return
	}
	if !bytes.Equal(request, sa.InitiatorSAInitMsg) {
		log.Debug("ike: IKE_SA_INIT differs from the one this half-open SA answered, dropped",
			"peer", sa.PeerName, "src", remote, "ispi", SPIHex(sa.InitiatorSPI))
		countErrorNotifySuppressed("sa-init-not-a-repeat")
		return
	}
	if !sa.cachedReplayAllowed() {
		log.Debug("ike: cached IKE_SA_INIT replay rate limited",
			"peer", sa.PeerName, "src", remote, "ispi", SPIHex(sa.InitiatorSPI))
		countErrorNotifySuppressed("replay-rate-limited")
		return
	}
	// refuse-by-default: guards handleResponderInbound -- unauthenticated IKE_SA_INIT reply resend failure is best-effort because the initiator retransmits
	if err := sendReplyFrom(tr, sa.ResponderSAInitMsg, sa.replyLocal, remote); err != nil {
		log.Debug("ike: resend IKE_SA_INIT response failed", "peer", sa.PeerName, "error", err)
	}
}

// buildSAInitResponse builds the plaintext IKE_SA_INIT response carrying the single
// chosen proposal, our KE, our nonce, the signature-hash notify, MULTIPLE_AUTH_SUPPORTED
// for a peer with a second authentication round, and NAT detection.
// It returns an error (without writing) if the encoded message would not fit the
// fixed buffer, so the caller aborts rather than send a truncated IKE message.
func buildSAInitResponse(sa *SA, chosen crypto.IKEProposal) ([]byte, error) {
	payloads := []wire.PayloadEntry{
		{Payload: &wire.PayloadSA{Proposals: chosenIKEProposalToWire(chosen)}},
		{Payload: &wire.PayloadKE{DHGroup: uint16(chosen.DHGroup.ID), KeyExchangeData: sa.LocalDH.PublicKey}},
		{Payload: &wire.PayloadNonce{NonceData: sa.LocalNonce}},
		{Payload: buildSignatureHashAlgosNotify()},
	}

	// RFC 7296 Section 3.10 allows HTTP_CERT_LOOKUP_SUPPORTED in any message that can
	// carry a CERTREQ, and Section 3.7 puts one in the IKE_SA_INIT response.
	if notify := hashAndURLNotify(sa); notify != nil {
		payloads = append(payloads, wire.PayloadEntry{Payload: notify})
	}

	// RFC 4739 Section 2.1: "The peers announce support for this IKEv2 extension by
	// including a MULTIPLE_AUTH_SUPPORTED notification in the IKE_SA_INIT response
	// (responder) and the first IKE_AUTH request (initiator)." Ze announces it only for
	// a peer that configures a second round, so every other peer's response is unchanged.
	if sa.PeerCfg.Auth.HasSecondRound() {
		payloads = append(payloads, wire.PayloadEntry{Payload: multipleAuthNotify()})
	}

	localIP := cycleLocalAddress(sa)
	remoteIP := cycleRemoteAddress(sa)
	if localIP != nil && remoteIP != nil {
		payloads = append(payloads, buildNATDetectionPayloads(sa.InitiatorSPI, sa.ResponderSPI, localIP, remoteIP, transport.IKEPort)...)
	}

	msg := wire.Message{
		Header: wire.Header{
			InitiatorSPI: sa.InitiatorSPI,
			ResponderSPI: sa.ResponderSPI,
			MajorVersion: 2,
			MinorVersion: 0,
			ExchangeType: wire.ExchangeIKESAInit,
			Flags:        wire.FlagResponse,
			MessageID:    0,
		},
		Payloads: payloads,
	}
	buf := make([]byte, 4096)
	n, err := msg.CheckedWriteTo(buf, 0)
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}

// chosenIKEProposalToWire encodes a single negotiated IKE proposal for the SAr
// payload of the IKE_SA_INIT response and of the response to an IKE SA rekey
// (RFC 7296 Section 3.3: one proposal).
//
// RFC 7296 Section 2.7: "The responder MUST choose a single suite, which may be any subset
// of the SA proposal following the rules below." And: "The accepted cryptographic suite MUST
// contain exactly one transform of each type included in the proposal." A peer that offers a
// combined-mode cipher may omit INTEG or name it once as NONE (Section 3.3). The answer to
// the first carries no INTEG transform, because a type the peer never offered is outside its
// proposal. The answer to the second carries NONE.
func chosenIKEProposalToWire(chosen crypto.IKEProposal) []wire.Proposal {
	transforms := []wire.Transform{
		{Type: wire.TransformTypeENCR, ID: uint16(chosen.Encryption.ID), Attrs: encAttrs(chosen.Encryption)},
		{Type: wire.TransformTypePRF, ID: uint16(chosen.PRF.ID)},
	}
	switch {
	case !chosen.Encryption.IsAEAD:
		transforms = append(transforms, wire.Transform{
			Type: wire.TransformTypeINTG, ID: uint16(chosen.Integrity.ID),
		})
	case chosen.IntegrityOffered:
		transforms = append(transforms, wire.Transform{
			Type: wire.TransformTypeINTG, ID: uint16(crypto.AUTH_NONE),
		})
	}
	transforms = append(transforms, wire.Transform{Type: wire.TransformTypeDH, ID: uint16(chosen.DHGroup.ID)})
	return []wire.Proposal{{
		Number:     uint8(chosen.Number),
		ProtocolID: wire.ProtocolIKE,
		SPISize:    0,
		Transforms: transforms,
	}}
}

// detectResponderNAT inspects the initiator's NAT_DETECTION notifies. The initiator
// computed them with the responder SPI still zero (it did not know ours yet), so we
// verify against the SPIs as they appear in the request header. RFC 7296 Section 2.23.
func detectResponderNAT(sa *SA, msg *wire.Message) {
	peerIP := cycleRemoteAddress(sa)
	localIP := cycleLocalAddress(sa)
	for _, pe := range msg.Payloads {
		p, ok := pe.Payload.(*wire.PayloadNotify)
		if !ok {
			continue
		}
		switch p.NotifyMsgType {
		case wire.NotifyNATDetectionSourceIP:
			if peerIP != nil {
				expected := transport.NATDetectionHash(msg.Header.InitiatorSPI, msg.Header.ResponderSPI, peerIP, transport.IKEPort)
				if !natHashEqual(p.NotificationData, expected) {
					sa.NATDetected = true
					// The hash the INITIATOR computed over its own address does not match
					// the address this node sees it arrive from, so the initiator's address
					// was translated: the PEER is behind the NAT. RFC 7296 Section 2.23.1
					// reads that side on its own: "If the client is behind a NAT, substitute
					// the IP address in the TSi entries with the remote address of the IKE
					// SA."
					sa.PeerBehindNAT = true
					// RFC 7296 Section 2.23 MUST: an endpoint
					// "that discovers a NAT between it and its correspondent (as described below) MUST send all subsequent traffic from port 4500".
					// This is the discovery, so the float is taken here.
					sa.floatToNATTPort()
				}
			}
		case wire.NotifyNATDetectionDestIP:
			if localIP != nil {
				expected := transport.NATDetectionHash(msg.Header.InitiatorSPI, msg.Header.ResponderSPI, localIP, transport.IKEPort)
				if !natHashEqual(p.NotificationData, expected) {
					sa.NATDetected = true
					// This node's own address was translated on the way to the initiator, so
					// THIS node is behind the NAT. RFC 7296 Section 2.23.1: "If the server is
					// behind a NAT, substitute the IP address in the TSr entries with the
					// local address of the IKE SA."
					sa.BehindNAT = true
					sa.floatToNATTPort()
				}
			}
		}
	}
}

// sendSAInitNotify sends an unencrypted IKE_SA_INIT response carrying a single
// notify (NO_PROPOSAL_CHOSEN / INVALID_KE_PAYLOAD). RFC 7296 Section 2.21.
func sendSAInitNotify(sa *SA, tr *transport.UDPTransport, remote *net.UDPAddr, notifyType uint16, data []byte, log *slog.Logger) {
	sendSAInitNotifyRaw(tr, sa.replyLocal, remote, sa.InitiatorSPI, sa.ResponderSPI, notifyType, data, sa.PeerName, log)
}

// sendSAInitNotifyRaw encodes and sends one unencrypted IKE_SA_INIT notify response.
//
// It takes SPIs rather than an *SA because the COOKIE challenge has no SA: the whole
// point of the challenge is that no state is committed until the sender proves it
// receives at its claimed address (RFC 7296 Section 2.6). Every IKE_SA_INIT notify this
// node sends goes through this one encoder, so the 512-octet bound and the
// drop-never-truncate rule hold for all of them.
func sendSAInitNotifyRaw(
	tr *transport.UDPTransport,
	local, remote *net.UDPAddr,
	spiI, spiR [8]byte,
	notifyType uint16,
	data []byte,
	peerName string,
	log *slog.Logger,
) {
	if tr == nil || remote == nil {
		return
	}
	msg := wire.Message{
		Header: wire.Header{
			InitiatorSPI: spiI,
			ResponderSPI: spiR,
			MajorVersion: 2,
			ExchangeType: wire.ExchangeIKESAInit,
			Flags:        wire.FlagResponse,
			MessageID:    0,
		},
		Payloads: []wire.PayloadEntry{{Payload: &wire.PayloadNotify{NotifyMsgType: notifyType, NotificationData: data}}},
	}
	buf := make([]byte, 512)
	n, err := msg.CheckedWriteTo(buf, 0)
	if err != nil {
		// RFC 7296 Section 3: a truncated IKE message is malformed. Drop rather
		// than send a partial notify (ai/rules/completion.md).
		log.Warn("ike: SA_INIT notify too large, dropping", "peer", peerName, "notify", notifyType, "error", err)
		return
	}
	// refuse-by-default: guards sendCookieChallenge -- unauthenticated IKE_SA_INIT notify send failure is best-effort because the peer retransmits or is gone
	if err := sendReplyFrom(tr, buf[:n], local, remote); err != nil {
		log.Debug("ike: send SA_INIT notify failed", "peer", peerName, "error", err)
	}
}

// sendCookieChallenge answers an inbound IKE_SA_INIT with a COOKIE notification, and
// commits no state doing it.
//
// RFC 7296 Section 2.6 fixes the header: "When the IKE_SA_INIT exchange does not result
// in the creation of an IKE SA due to INVALID_KE_PAYLOAD, NO_PROPOSAL_CHOSEN, or COOKIE,
// the responder's SPI will be zero also in the response message."
//
// The response is strictly SMALLER than the request that drew it, so it can never
// amplify: 28 octets of header, 4 of generic header, 4 of notify and a 33-octet cookie
// answer an IKE_SA_INIT whose KE payload alone is 256 octets for MODP-2048. Its only
// destination is the source address of the datagram, which matchResponderPeer has
// already matched against a CONFIGURED peer, so it cannot be aimed at a third party.
// Its rate is bounded one-for-one by the inbound token bucket in dispatchInbound.
func sendCookieChallenge(
	tr *transport.UDPTransport,
	local, remote *net.UDPAddr,
	spiI [8]byte,
	cookie []byte,
	peerName string,
	log *slog.Logger,
) {
	// RFC 7296 Section 2.6 MUST: the cookie data is "between 1 and 64 octets in length
	// (inclusive)". mintCookie returns cookieDataLen, so this can only fire on a code
	// change -- which is exactly what makes it the guard rather than a comment.
	if len(cookie) < minCookieLen || len(cookie) > maxCookieLen {
		log.Warn("ike: refusing to send a COOKIE outside the 1..64 octet bound",
			"peer", peerName, "length", len(cookie))
		return
	}
	countCookieChallenge(peerName)
	sendSAInitNotifyRaw(tr, local, remote, spiI, [8]byte{}, wire.NotifyCookie, cookie, peerName, log)
}

// handleAuthRequest processes an inbound IKE_AUTH request as the responder:
// decrypt, verify the initiator's AUTH (PSK/X.509) or begin EAP, install the first
// Child SA, and send the IKE_AUTH response, establishing the SA. RFC 7296 Section 1.2.
func (ps *PeerSession) handleAuthRequest(sa *SA, msg *wire.Message, rawMsg []byte, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	// RFC 7296 Section 2.4: an IKE_AUTH that does not decrypt ends nothing.
	inner, dropped, err := openProtected(sa, msg, rawMsg, suppressedUnauthenticatedHandshake, log)
	if dropped {
		return
	}
	if err != nil {
		// Authenticated (errInnerParse), so the payloads are the peer's own and the handshake ends.
		log.Warn("ike: IKE_AUTH request authenticated but its payloads do not parse, handshake ended", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	// RFC 4555 Section 3.9 protects the first AUTH independently of whether the
	// peer advertises MOBIKE. An absent capability cannot waive local NAT policy.
	if sa.PeerCfg.ProhibitNAT && (sa.NATDetected || notifyOf(inner, wire.NotifyNoNATsAllowed) == nil) {
		notify := wire.NotifyAuthenticationFailed
		// RFC 7296 Section 2.21.2 forbids fatal extension errors until the
		// peer has shown it understands them. Either RFC 4555 notification
		// demonstrates that understanding; policy alone cannot manufacture it.
		if notifyOf(inner, wire.NotifyMobikeSupported) != nil || notifyOf(inner, wire.NotifyNoNATsAllowed) != nil {
			notify = wire.NotifyUnexpectedNATDetected
		}
		ps.respondAuthError(sa, msg.Header.MessageID, notify, tr, remote, log)
		sa.State = StateDead
		return
	}
	if notify := validateMobikeRequest(sa, inner, remote, sa.replyLocal); notify != 0 {
		ps.respondAuthError(sa, msg.Header.MessageID, notify, tr, remote, log)
		sa.State = StateDead
		return
	}

	var authPayload *wire.PayloadAUTH
	var remoteSAi2 *wire.PayloadSA
	var tsi, tsr *wire.PayloadTS
	var certPayloads []*wire.PayloadCERT
	var setWindowSize *wire.PayloadNotify
	var cps []*wire.PayloadCP
	var transportRequested bool
	// RFC 7296 Section 2.5 forbids rejecting a message over payload order, so this walk
	// only collects and every check runs after it.
	for _, pe := range inner {
		switch p := pe.Payload.(type) {
		case *wire.PayloadCP:
			cps = append(cps, p)
		case *wire.PayloadID:
			if p.IDPayloadType == wire.PayloadTypeIDi {
				sa.RemoteIDPayload = p
			}
		case *wire.PayloadAUTH:
			authPayload = p
		case *wire.PayloadCERT:
			if acceptedCertEncoding(sa, p) {
				certPayloads = append(certPayloads, p)
			}
		case *wire.PayloadNotify:
			// RFC 7296 Section 2.4: honor INITIAL_CONTACT -- the peer asserts this is the
			// only IKE SA to its identity, so we may drop any stale SA to it once this
			// IKE_AUTH authenticates (finishResponderEstablish supersede).
			if p.NotifyMsgType == wire.NotifyInitialContact {
				sa.InitialContact = true
			}
			// RFC 7296 Section 2.3: the peer states how many outstanding requests it
			// keeps. IKE_AUTH is the read point, because "The window size is always one
			// until the initial exchanges complete".
			if p.NotifyMsgType == wire.NotifySetWindowSize {
				setWindowSize = p
			}
			// RFC 7296 Section 1.3.1: "The USE_TRANSPORT_MODE notification MAY be
			// included in a request message that also includes an SA payload requesting
			// a Child SA. It requests that the Child SA use transport mode rather than
			// tunnel mode for the SA created." Recording the ASK is separate from
			// deciding it; decideResponderTransportMode below makes the decision.
			if p.NotifyMsgType == wire.NotifyUseTransportMode {
				transportRequested = true
			}
		case *wire.PayloadSA:
			remoteSAi2 = p
		case *wire.PayloadTS:
			switch p.TSPayloadType {
			case wire.PayloadTypeTSi:
				tsi = p
			case wire.PayloadTypeTSr:
				tsr = p
			}
		}
	}

	if err := storeRemoteCerts(sa, certPayloads, log); err != nil {
		if errors.Is(err, errCertURLPending) {
			// The lookup runs on a worker, not on this goroutine. This one is the SHARED
			// dispatch goroutine that serves every IKE session while a handshake is still
			// half-open (certurl.go).
			//
			// The request is dropped and the SA is left ALIVE. Nothing above cached a
			// response or advanced ExpectedMsgID. The initiator sends the request again
			// (RFC 7296 Section 2.1), ze processes it as the fresh request it is, and it
			// finds the object cached.
			log.Debug("ike: hash-and-url lookup pending, dropping the AUTH request",
				"peer", sa.PeerName)
			return
		}
		log.Warn("ike: peer certificate chain refused", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	if err := recordPeerWindowSize(sa, setWindowSize); err != nil {
		log.Warn("ike: peer SET_WINDOW_SIZE refused", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	// RFC 7296 Section 1.3.1: decide the Child SA mode BEFORE the selectors are narrowed,
	// because transport mode constrains them to a single address (Section 2.23.1). Both
	// the direct and the EAP path below read the decision. It is the IKE_AUTH exchange's
	// alone, kept on the SA because its Child SA is built after the EAP rounds.
	sa.UseTransportMode = decideResponderTransportMode(sa, transportRequested) == modeTransport
	// RFC 7296 Section 4: the CFG_REQUEST is parsed in the first IKE_AUTH on both paths;
	// the address is granted only after authentication (selectAuthChildSA).
	sa.cpRequest = decideCPRequest(cps)
	if remoteSAi2 != nil {
		sa.acceptMobikeOffer(inner)
		sa.recordMobikeLocal(sa.replyLocal)
		if sa.mobike.enabled && remote != nil {
			// RFC 4555 Section 3.3 initializes the IKE tuple from the first
			// IKE_AUTH request. Child creation below follows authentication and
			// must already know the observed (possibly translated) peer port.
			sa.peerEndpoint = copyUDPAddr(remote)
		}
	}

	// RFC 7296 Section 2.16: no AUTH payload signals the initiator wants EAP.
	if authPayload == nil {
		if ipsec.IsEAPMode(sa.remoteAuth().Mode) {
			ps.startResponderEAP(sa, msg.Header.MessageID, remoteSAi2, tsi, tsr, tr, remote, log)
			return
		}
		log.Warn("ike: IKE_AUTH request without AUTH and not EAP", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}

	if err := verifyRemoteAuth(sa, authPayload); err != nil {
		log.Warn("ike: initiator AUTH verification failed", "peer", sa.PeerName, "error", err)
		ps.sendAuthFailed(sa, msg.Header.MessageID, tr, remote, log)
		sa.State = StateDead
		return
	}

	// RFC 4739 Section 2.1: "The peers announce support for this IKEv2 extension by
	// including a MULTIPLE_AUTH_SUPPORTED notification in the IKE_SA_INIT response
	// (responder) and the first IKE_AUTH request (initiator)." This is that request.
	sa.peerMultipleAuth = notifyOf(inner, wire.NotifyMultipleAuthSupported) != nil
	if err := sa.settleAnotherAuth(notifyOf(inner, wire.NotifyAnotherAuthFollows) != nil); err != nil {
		log.Warn("ike: IKE_AUTH request refused", "peer", sa.PeerName, "error", err)
		ps.sendAuthFailed(sa, msg.Header.MessageID, tr, remote, log)
		sa.State = StateDead
		return
	}
	if sa.localSecondRoundConfigured() && !sa.peerMultipleAuth {
		warnLocalRoundSkipped(sa)
	}
	if sa.moreAuthRounds() {
		ps.answerFirstAuthExchange(sa, msg.Header.MessageID, remoteSAi2, tsi, tsr, tr, remote, log)
		return
	}

	// The initiator authenticated, so this observation is corroborated. It is taken
	// HERE, before buildAuthResponse. That call installs the first Child SA, and the
	// Child SA's UDP encapsulation follows the port this SA runs on (child.go).
	// Taking it only in finishResponderEstablish installs the Child SA one step too
	// early to see the float.
	sa.adoptAuthenticatedEndpoint(remote, tr.IsNATT(), log)

	resp, child, err := ps.buildAuthResponse(sa, msg.Header.MessageID, remoteSAi2, tsi, tsr, false, log)
	if err != nil {
		// verifyRemoteAuth already passed, so the initiator authenticated, but no
		// response could be built at all: a refused piggybacked Child SA is not an
		// error here (buildChildlessAuthResponse). RFC 7296 Section 2.21.2 answers it
		// with an error notification, not silence, and the IKE SA ends.
		log.Warn("ike: build IKE_AUTH response failed", "peer", sa.PeerName, "error", err)
		ps.respondAuthError(sa, msg.Header.MessageID, notifyForRefusal(err), tr, remote, log)
		sa.State = StateDead
		return
	}
	ps.finishResponderEstablish(sa, msg.Header.MessageID, resp, child, tr, remote, log)
}

// selectResponderESP picks one ESP proposal from the initiator's SAi2 that our
// esp-group accepts and narrows sa.ESPGroup to it, so the IKE_AUTH response carries
// exactly one proposal (RFC 7296 Section 2.7, Section 3.3) and the installed Child SA
// uses the negotiated algorithm (createFirstChildSA keys from Proposals[0]).
//
// It also records the Proposal Num the peer put on that proposal. RFC 7296
// Section 3.3.1 makes the response carry the peer's number, not our config key. The
// types that proposal offered as NONE are recorded beside it, because the response
// has to carry them too (RFC 7296 Section 2.7, espAnswerWire).
//
// The SPI ze sends ESP on is recorded from the same proposal. RFC 7296 Section 3.3.1 puts
// "The sending entity's SPI." in each proposal, so the SPI of a proposal ze did not accept
// belongs to a suite the peer is not running.
//
// A nil remoteSAi2 (the EAP final IKE_AUTH) is a no-op. Selection already ran on the
// first IKE_AUTH (startResponderEAP).
func selectResponderESP(sa *SA, remoteSAi2 *wire.PayloadSA) error {
	if remoteSAi2 == nil {
		return nil
	}
	// A proposal whose SPI ESP cannot be sent on is passed over, and an offer that holds a
	// proposal numbered zero is refused whole.
	remoteSAi2 = withUsableESPSPI(remoteSAi2)
	for i := range sa.ESPGroup.Proposals {
		our := sa.ESPGroup.Proposals[i]
		// RFC 7296 Section 1.2: "Thus, the SA payloads in the IKE_AUTH exchange cannot
		// contain Transform Type 4 (Diffie-Hellman group) with any value other than NONE."
		// The answer names one transform of each type the proposal included (Section 2.7),
		// so a proposal that names only real groups has no answer here. It is passed over,
		// and a later proposal that omits the type or offers NONE is still selected. The
		// esp-group's pfs leaf governs CREATE_CHILD_SA, where a KE payload exists
		// (respondChildRekey, rekey.go).
		m, ok, err := matchOfferedESPWithESN(remoteSAi2, our, espDHMatch{Want: dhGroupNone})
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		sa.ESPGroup.Proposals = []ipsec.ESPProposal{our}
		sa.ChildProposalNum = m.proposal.Number
		sa.childNoneOffered = noneOffered(m.proposal)
		sa.ChildESN = m.useESN
		// withUsableESPSPI left only proposals whose SPI is usable.
		sa.ChildOutboundSPI, _ = espProposalSPI(m.proposal)
		return nil
	}
	return crypto.ErrNoProposalChosen
}

// espDHMatch says what Transform Type 4 must look like in a Child SA proposal.
//
// Its zero value requires an offer that names no Diffie-Hellman group, which is the
// strict reading and the one a rekey without Perfect Forward Secrecy needs. Nothing in
// this type defaults to accepting a group the exchange will not run.
type espDHMatch struct {
	// Want is the group the offer must carry. dhGroupNone requires an offer that carries
	// no group.
	Want crypto.DHGroupID
}

// espProposalMatch holds one accepted wire ESP proposal and the negotiated ESN value.
type espProposalMatch struct {
	proposal wire.Proposal
	useESN   bool
}

// esnNegotiate selects whether to use 64-bit Extended Sequence Numbers from the
// local proposal's ESN mode and the Transform Type 5 IDs offered by the peer.
//
// RFC 7296 Section 3.3.2: Transform Type 5 (ESN); value 0 = No ESN, value 1 = ESN.
// RFC 7296 Section 2.7: "The accepted cryptographic suite MUST contain exactly one
// transform of each type included in the proposal."
// RFC 4303 Section 3.3.3: 64-bit extended sequence number; high-order 32 bits not transmitted.
//
// Unknown ESN transform IDs outside {0, 1} are never accepted; when local policy is
// ESNOptional and the peer offers both 0 and 1, ESN (1) is preferred.
func esnNegotiate(local ipsec.ESNMode, offered []uint16) (useESN, ok bool) {
	hasNoESN := slices.Contains(offered, espESNNotExtended)
	hasESN := slices.Contains(offered, espESNExtended)
	switch local {
	case ipsec.ESNDisabled:
		if hasNoESN {
			return false, true
		}
		return false, false
	case ipsec.ESNRequired:
		if hasESN {
			return true, true
		}
		return false, false
	case ipsec.ESNOptional:
		if hasESN {
			return true, true
		}
		if hasNoESN {
			return false, true
		}
		return false, false
	default:
		// Open config enum; refuse an unrecognized ESN mode instead of defaulting.
		return false, false
	}
}

// matchOfferedESPWithESN returns the ESP proposal in the peer's offer that agrees
// with one configured proposal along with the negotiated ESN choice, and reports
// whether the offer holds one. The caller reads its Proposal Num, which RFC 7296
// Section 3.3.1 makes the response echo.
//
// A configured proposal whose algorithm the crypto registry does not hold is an error,
// never "no match": it would otherwise match an offer of Transform ID 0.
func matchOfferedESPWithESN(offer *wire.PayloadSA, our ipsec.ESPProposal, dh espDHMatch) (espProposalMatch, bool, error) {
	if offer == nil {
		return espProposalMatch{}, false, nil
	}
	enc, err := lookupESPEncryption(our.Encryption)
	if err != nil {
		return espProposalMatch{}, false, fmt.Errorf("esp proposal %d: %w", our.Number, err)
	}
	aead := our.Encryption.IsAEAD()
	var integID uint16
	if !aead {
		integ, err := lookupESPIntegrity(our.Hash)
		if err != nil {
			return espProposalMatch{}, false, fmt.Errorf("esp proposal %d: %w", our.Number, err)
		}
		integID = uint16(integ.ID)
	}
	for _, rp := range offer.Proposals {
		if rp.ProtocolID != wire.ProtocolESP {
			continue
		}
		if our.ESN == ipsec.ESNDisabled {
			if espProposalMatches(rp, uint16(enc.ID), enc.KeyLength, integID, aead, dh) {
				return espProposalMatch{proposal: rp, useESN: false}, true, nil
			}
			continue
		}
		useESN, ok := espProposalMatchESN(rp, uint16(enc.ID), enc.KeyLength, integID, aead, dh, our.ESN)
		if ok {
			return espProposalMatch{proposal: rp, useESN: useESN}, true, nil
		}
	}
	return espProposalMatch{}, false, nil
}

// matchOfferedESP returns the ESP proposal in the peer's offer that agrees
// with one configured proposal, and reports whether the offer holds one.
func matchOfferedESP(offer *wire.PayloadSA, our ipsec.ESPProposal, dh espDHMatch) (wire.Proposal, bool, error) {
	m, ok, err := matchOfferedESPWithESN(offer, our, dh)
	return m.proposal, ok, err
}

// logKeyLengthUpgrade reports an encryption key that the responder accepted above its own
// policy. RFC 7296 Section 3.3.5 lets a responder accept a key that supplies greater
// security, and crypto.NegotiateIKE records the configured length when it does. The
// operator asked for the shorter key, so the running key is stated rather than silent
// (ai/rules/protocol.md). A responder that accepts the configured length logs
// nothing.
func logKeyLengthUpgrade(log *slog.Logger, peer string, chosen crypto.IKEProposal) {
	if chosen.PolicyKeyLength == 0 {
		return
	}
	log.Warn("ike: accepted an encryption key longer than the configured one",
		"peer", peer,
		"configured-bits", chosen.PolicyKeyLength,
		"accepted-bits", chosen.Encryption.KeyLength)
}

// espProposalMatches reports whether a wire ESP proposal offers exactly the given
// ENCR id + key length and integrity (integrity NONE for AEAD), and agrees with
// ESNDisabled (No-ESN).
func espProposalMatches(p wire.Proposal, encID, keyLen, integID uint16, aead bool, dh espDHMatch) bool {
	_, ok := espProposalMatchESN(p, encID, keyLen, integID, aead, dh, ipsec.ESNDisabled)
	return ok
}

// espProposalMatchESN reports whether a wire ESP proposal offers exactly the given
// ENCR id + key length, integrity (integrity NONE for AEAD), Diffie-Hellman group,
// and an ESN value permitted by esnMode, returning the negotiated ESN choice.
//
// RFC 7296 Section 3.3.6 makes a proposal that carries a Transform Type the responder does
// not understand, or that misses a mandatory one, unacceptable. RFC 7296 Section 3.3.3
// gives ESP the mandatory types ENCR and ESN, with INTEG and D-H optional. A proposal
// that carries any other type, or lacks ENCR or ESN, does not match.
//
// DELIBERATE DEVIATION, Section 3.3.5. The implementation note there says an implementer
// "SHOULD accept values that they deem to supply greater security", which covers ESP as
// much as IKE. The IKE responder does accept a longer key (crypto.NegotiateIKE under
// keyLengthAtLeast, reported by logKeyLengthUpgrade). This ESP comparison does not: it
// requires gotKeyLen to equal the configured length exactly.
//
// The reason is that accepting one here would key the two ends differently. Section 3.3.5
// also states that the Key Length attribute "is always returned unchanged". A responder
// that accepts a longer key MUST therefore echo it, and MUST derive at it. Ze does
// neither. selectResponderESP narrows sa.ESPGroup to the CONFIGURED proposal, and
// createFirstChildSA reads its encryption from espGroup.Proposals[0] (child.go:127). A
// peer that offered 256 would therefore derive at 256 while ze derived at 128, and the
// Child SA would carry no traffic.
//
// The deviation is in the safe direction: ze refuses rather than mis-keys, and the
// operator gets exactly the cipher configured. Closing it means plumbing the accepted key
// length through ESP proposal selection and Child SA key derivation, which is the
// dataplane keying path. It is not a comparison change.
// ALTERNATIVES, Section 3.3. One proposal CAN carry several transforms of the same type,
// and that is the mandated encoding for a choice: Section 3.3.5 requires two encryption
// key lengths to be offered as two separate ENCR transforms. Every transform of a type is
// therefore read as an alternative the peer would accept.
//
// Reading only the LAST of each type, which this did before, was wrong twice over. It
// refused a proposal it should have accepted, because a peer offering AES-GCM-128 and
// then AES-CBC-256 was judged on the second alone. Worse, the key length and the
// algorithm id were carried in separate variables that each survived into the next
// transform, so a key length taken from one ENCR transform was compared beside the id of
// another. Ze could match, and then key, a combination the peer never offered. The pair
// now moves together, one entry per transform.
//
// The two types are selected INDEPENDENTLY, so this needs no cross product and no bound
// on one. Section 3.3 has the responder "select a single transform of each type", so an
// offer is acceptable exactly when each type carries at least one alternative ze accepts.
// The scan is linear in the transform count rather than multiplicative in it, which is
// why appendIKECombinations needs maxIKECombinations and this does not.
func espProposalMatchESN(p wire.Proposal, encID, keyLen, integID uint16, aead bool, dh espDHMatch, esnMode ipsec.ESNMode) (useESN, ok bool) {
	// The id and its key length are read raw and kept together, one entry per ENCR
	// transform. Pairing them in the element is what stops a length from one transform
	// reaching the comparison of another.
	type espEnc struct{ id, keyLen uint16 }
	var (
		encs   []espEnc
		integs []uint16
		esns   []uint16
		dhs    []uint16
		// offeredTypes and usableTypes hold one bit per Transform Type: offered by the
		// peer, and left with at least one acceptable transform.
		offeredTypes, usableTypes uint32
	)
	for _, t := range p.Transforms {
		if !crypto.TransformTypeUnderstoodESP(crypto.TransformType(t.Type)) {
			return false, false
		}
		// RFC 7296 Section 3.3.6: "if the responder receives a transform that it does
		// not understand, or one that contains a Transform Attribute it does not
		// understand, it MUST consider this transform unacceptable; other transforms
		// with the same Transform Type are processed as usual." The transform is
		// dropped and its siblings stay on offer. A transform Ze does not understand by
		// its ID never equals the configured one, so the comparisons below skip it.
		offeredTypes |= uint32(1) << t.Type
		if !t.AttrsUnderstood() {
			continue
		}
		usableTypes |= uint32(1) << t.Type
		switch t.Type {
		case wire.TransformTypeENCR:
			e := espEnc{id: t.ID}
			for _, a := range t.Attrs {
				if a.Type == wire.AttrTypeKeyLength {
					e.keyLen = a.Value
				}
			}
			encs = append(encs, e)
		case wire.TransformTypeINTG:
			integs = append(integs, t.ID)
		case wire.TransformTypeESN:
			esns = append(esns, t.ID)
		case wire.TransformTypeDH:
			// A Diffie-Hellman group is optional for ESP (RFC 7296 Section 3.3.3), and a
			// Child SA rekey with Perfect Forward Secrecy runs one. Every alternative the
			// peer offers is collected, and espDHAcceptable below decides. A pseudorandom
			// function transform never reaches here, because ESP does not use that type.
			dhs = append(dhs, t.ID)
		}
	}
	// A type offered with every transform dropped above has nothing left to answer with.
	// Its empty list would otherwise read as a type the peer omitted, which the ESN, D-H
	// and AEAD integrity checks below accept.
	if offeredTypes != usableTypes {
		return false, false
	}
	// RFC 7296 Section 3.3.6: "If the responder receives a proposal that contains a
	// Transform Type it does not understand, or a proposal that is missing a mandatory
	// Transform Type, it MUST consider this proposal unacceptable; however, other
	// proposals in the same SA payload are processed as usual."
	// Section 3.3.3 makes ENCR and ESN mandatory for ESP. An offer with no Transform
	// Type 5 is therefore refused here, and selectResponderESP and selectNewChildESP go
	// on to the peer's next proposal; with none left they answer NO_PROPOSAL_CHOSEN.
	// Accepting it was the defect: espAnswerWire answers with an ESN transform, so the
	// peer was handed a transform its proposal never offered.
	if mandatory := crypto.MandatoryTransformTypesESP(); usableTypes&mandatory != mandatory {
		return false, false
	}
	if !slices.Contains(encs, espEnc{id: encID, keyLen: keyLen}) {
		return false, false
	}
	// RFC 7296 Section 2.7: "The accepted cryptographic suite MUST contain exactly one
	// transform of each type included in the proposal" (rfc/full/rfc7296.txt:1976-1980).
	// RFC 7296 Section 3.3.2: Transform Type 5 (ESN); value 0 = No ESN, value 1 = ESN.
	//
	// This check owns the ESN VALUE (Section 3.3.2), and the mandatory-type mask above
	// owns its PRESENCE (Sections 3.3.3 and 3.3.6). Guarding on len(esns) > 0 keeps the
	// two apart: an offer with no Transform Type 5 passes here and is refused by the mask
	// alone, so the mask's refusal is the one a test of a missing ESN observes.
	//
	// Refusing here reaches the peer as NO_PROPOSAL_CHOSEN, which RFC 7296 Section 2.7
	// names as the answer when no proposal is acceptable (selectResponderESP returns
	// crypto.ErrNoProposalChosen, and notifyForRefusal maps it).
	if len(esns) > 0 {
		var esnOK bool
		useESN, esnOK = esnNegotiate(esnMode, esns)
		if !esnOK {
			return false, false
		}
	}
	if !espDHAcceptable(dhs, dh) {
		return false, false
	}
	if aead {
		// RFC 7296 Section 3.3: "Combined-mode ciphers include both integrity and
		// encryption in a single encryption algorithm, and MUST either offer no
		// integrity algorithm or a single integrity algorithm of "NONE", with no
		// integrity algorithm being the RECOMMENDED method." Either is accepted, and
		// espAnswerWire answers NONE to the offer that named it.
		//
		// A peer that offers a real integrity algorithm beside NONE breaks that rule
		// (RFC 7634 Section 4 and RFC 5282 Section 8 repeat it). Each of the three binds
		// the sender and none tells the receiver to refuse, so NONE is selected from the
		// alternatives and the SA runs no separate integrity algorithm, which is what
		// RFC 5282 Section 8 asks of the selection. A real algorithm alone is refused.
		if len(integs) == 0 {
			return useESN, true
		}
		if slices.Contains(integs, 0) {
			return useESN, true
		}
		return false, false
	}
	if slices.Contains(integs, integID) {
		return useESN, true
	}
	return false, false
}

// espDHAcceptable reports whether the Diffie-Hellman alternatives one ESP proposal offers
// hold the group this exchange will run.
//
// RFC 7296 Section 2.7 makes the accepted suite carry "exactly one transform of each type
// included in the proposal", so a proposal ze accepts is one ze can answer transform for
// transform. Two refusals follow from that, and each of them replaces a silent mis-key.
// An offer with no group cannot satisfy a rekey that requires one, and keying it without
// the Diffie-Hellman exchange would give the operator who asked for Perfect Forward
// Secrecy a rekey that reuses SK_d alone. An offer that names a group cannot be answered
// by a suite that omits Type 4, and keying it without the exchange the peer ran would
// install a Child SA neither end can read. IKE_AUTH runs no such exchange for its Child SA,
// so it always asks for dhGroupNone (selectResponderESP).
func espDHAcceptable(offered []uint16, dh espDHMatch) bool {
	if dh.Want != dhGroupNone {
		return slices.Contains(offered, uint16(dh.Want))
	}
	// A proposal with no Type 4 transform names no group, and an explicit NONE says the
	// same thing, exactly as an absent integrity transform and an explicit NONE do for an
	// AEAD proposal above. The answers differ: an offer that named NONE is answered with
	// NONE (espAnswerWire).
	if len(offered) == 0 {
		return true
	}
	return slices.Contains(offered, uint16(dhGroupNone))
}

// buildAuthResponse builds the SK-encrypted IKE_AUTH response of an initiator whose
// AUTH verified, and installs the first Child SA when one can be built. When fromEAP
// is true the AUTH is derived from the EAP MSK, otherwise from the configured
// credential. RFC 7296 Section 1.2, Section 2.17.
//
// The authentication half (IDr, [CERT], AUTH) is built first, the Child SA half
// second. A Child SA that cannot be built does not fail the exchange: the response
// carries the authentication half and the error notify, and the returned Child SA
// is nil (buildChildlessAuthResponse). The error return is reserved for a response
// that could not be built at all, and the caller MUST then end the IKE SA.
func (ps *PeerSession) buildAuthResponse(sa *SA, msgID uint32, remoteSAi2 *wire.PayloadSA, tsi, tsr *wire.PayloadTS, fromEAP bool, log *slog.Logger) ([]byte, *ChildSA, error) {
	authInner, err := buildAuthIdentityPayloads(sa, fromEAP)
	if err != nil {
		return nil, nil, err
	}
	return ps.buildFinalAuthResponse(sa, msgID, authInner, remoteSAi2, tsi, tsr, fromEAP, log)
}

// buildFinalAuthResponse builds the IKE_AUTH response that closes the exchange from
// an authentication half the caller built, and the Child SA half answering the
// initiator's offer. buildAuthResponse passes this side's only round. The RFC 4739
// final response passes this side's second round, or nothing when it runs none
// (handleResponderAuthRound). The contract on errors is buildAuthResponse's.
func (ps *PeerSession) buildFinalAuthResponse(sa *SA, msgID uint32, authInner []wire.PayloadEntry, remoteSAi2 *wire.PayloadSA, tsi, tsr *wire.PayloadTS, fromEAP bool, log *slog.Logger) ([]byte, *ChildSA, error) {
	childInner, ifID, err := selectAuthChildSA(sa, ps.virtualIP, remoteSAi2, tsi, tsr, fromEAP)
	if err != nil {
		return buildChildlessAuthResponse(sa, msgID, authInner, err, log)
	}

	inner := slices.Concat(authInner, childInner, mobikeAuthOffer(sa))
	resp, err := buildEncryptedMessageEx(sa, inner, msgID, wire.ExchangeIKEAuth, wire.FlagResponse)
	if err != nil {
		return nil, nil, fmt.Errorf("ike auth: build response: %w", err)
	}
	// Finish every fallible response encoding step before changing shared policy
	// templates. A parallel handshake may follow a MOBIKE move; preserving an old
	// selector on rollback would not restore its migrated tunnel endpoints.
	// The response already names ChildInboundSPI, which the constructor reuses.
	child, err := createFirstChildSA(sa, sa.ESPGroup, ipText(cycleLocalAddress(sa)), ipText(cycleRemoteAddress(sa)), ifID, dataplane.Get(), log)
	if err != nil {
		// The response above promised a Child SA the dataplane refused, so it is
		// replaced by the childless answer before anything was sent.
		return buildChildlessAuthResponse(sa, msgID, authInner, err, log)
	}
	return resp, child, nil
}

// buildAuthIdentityPayloads builds the authentication half of the responder's
// IKE_AUTH response: IDr, CERT when the peer authenticates with X.509, and AUTH.
func buildAuthIdentityPayloads(sa *SA, fromEAP bool) ([]wire.PayloadEntry, error) {
	var authPayload *wire.PayloadAUTH
	var err error
	if fromEAP {
		authPayload, err = computeEAPAuth(sa)
	} else {
		authPayload, err = computeLocalAuth(sa)
	}
	if err != nil {
		return nil, err
	}
	return roundIdentityPayloads(sa, false, authPayload)
}

// roundIdentityPayloads builds the payloads of one authentication round of this side:
// its identification payload (IDi when isInitiator, else IDr), its certificate chain
// when the round is x509, and authPayload. The round is the one localAuth answers for.
func roundIdentityPayloads(sa *SA, isInitiator bool, authPayload *wire.PayloadAUTH) ([]wire.PayloadEntry, error) {
	inner := make([]wire.PayloadEntry, 0, 4)
	inner = append(inner, wire.PayloadEntry{Payload: buildIDPayload(sa, isInitiator)})
	if sa.localAuth().Mode == ipsec.AuthX509 {
		certPayloads, err := buildCertPayloads(sa)
		if err != nil {
			return nil, err
		}
		inner = append(inner, certPayloads...)
	}
	return append(inner, wire.PayloadEntry{Payload: authPayload}), nil
}

// errNoInitiatorESPSPI reports an IKE_AUTH request that names no ESP SPI ze can send on:
// it carried no SAi2, or every ESP proposal named SPI 0 or an SPI of the wrong size.
var errNoInitiatorESPSPI = errors.New("ike auth: no usable initiator ESP SPI in SAi2")

// selectAuthChildSA negotiates the Child SA piggybacked on IKE_AUTH and returns the
// Child SA half of the response (SAr2, [USE_TRANSPORT_MODE], TSi, TSr) and the XFRM
// interface id the Child SA installs on. An error means no Child SA can be built and
// names the refusal (notifyForRefusal). For a pool-bound peer the half opens with the
// CFG_REPLY, and vip is the engine's lease state the address is granted from.
func selectAuthChildSA(sa *SA, vip *virtualIPState, remoteSAi2 *wire.PayloadSA, tsi, tsr *wire.PayloadTS, fromEAP bool) ([]wire.PayloadEntry, uint32, error) {
	// The EAP path selected the Child SA on the first IKE_AUTH, before the initiator
	// had authenticated, and kept a refusal for this final IKE_AUTH to answer.
	if fromEAP && sa.eapChildRefusal != nil {
		return nil, 0, sa.eapChildRefusal
	}
	// SAi2/TS come in the first IKE_AUTH. For a direct (PSK/X.509) exchange they are
	// passed here; for EAP they were parsed and stored on the SA during the first
	// IKE_AUTH (startResponderEAP), so the final call passes nil and reuses them.
	// An exchange that names no ESP SPI ze can send on has no Child SA to build, and it is
	// refused before a pool-bound peer is granted an address.
	spiOffered := sa.ChildOutboundSPI != 0
	if remoteSAi2 != nil {
		spiOffered = offersESPSPI(remoteSAi2)
	}
	if !spiOffered {
		return nil, 0, errNoInitiatorESPSPI
	}

	// The peer has authenticated, so a pool-bound peer is granted its inner address
	// HERE, before the selectors are narrowed with it and before createFirstChildSA.
	// RFC 3948 Section 5.1, RFC 7296 Sections 2.19 and 3.15.4
	if err := assignVirtualIP(sa, vip); err != nil {
		return nil, 0, err
	}
	// The EAP path kept a bound peer's proposal unnarrowed from the first IKE_AUTH,
	// because the lease it is narrowed with exists only now.
	if fromEAP && sa.eapTSi != nil && sa.eapTSr != nil {
		tsi, tsr = sa.eapTSi, sa.eapTSr
	}

	// RFC 7296 Section 2.9: narrow the initiator's proposal to a subset the operator's
	// policy allows, and record the RESULT. The echoed TS payloads and the installed
	// Child SA both read that one result, so the wire and the dataplane cannot disagree.
	if tsi != nil && tsr != nil {
		if err := narrowChildSelectors(sa, tsi, tsr, nil); err != nil {
			return nil, 0, err
		}
	}

	// Select exactly one ESP proposal (narrows sa.ESPGroup); no-op on the EAP final
	// (already narrowed on the first IKE_AUTH). RFC 7296 Section 2.7.
	// It accepts only a proposal with a usable SPI, so ChildOutboundSPI is set below here.
	if err := selectResponderESP(sa, remoteSAi2); err != nil {
		return nil, 0, err
	}

	// The IKE_AUTH response is a RESPONSE, so SAr2 names one proposal and carries
	// the number the initiator put on it (RFC 7296 Sections 3.3, 3.3.1).
	espSPI, saPayload, respTSi, respTSr, err := buildChildSAResponsePayloads(sa)
	if err != nil {
		return nil, 0, err
	}
	sa.ChildInboundSPI = espSPI

	ifID, err := resolveIfID(&sa.PeerCfg)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", errChildBinding, err)
	}

	inner := make([]wire.PayloadEntry, 0, 5)
	// RFC 7296 Section 2.19: "In all cases, the CP payload MUST be inserted before the SA
	// payload." And: "In variations of the protocol where there are multiple IKE_AUTH
	// exchanges, the CP payloads MUST be inserted in the messages containing the SA
	// payloads." This half is what carries SAr2 on the direct and the EAP final path, so
	// the CFG_REPLY opens it. Only a granted request reaches here with a lease, and RFC
	// 7296 Section 2.19: "The responder MUST NOT send a CFG_REPLY without having first
	// received a CP(CFG_REQUEST) from the initiator".
	if grant := sa.leaseGrant(); grant != nil {
		inner = append(inner, wire.PayloadEntry{Payload: buildCFGReply(grant)})
	}
	inner = append(inner, wire.PayloadEntry{Payload: saPayload})
	// RFC 7296 Section 1.3.1 MUST: "If the request is accepted, the response MUST also
	// include a notification of type USE_TRANSPORT_MODE." It is absent when the request
	// was declined, and the peer then reads a tunnel-mode Child SA, which is the outcome
	// the same paragraph names for a decline.
	if sa.UseTransportMode {
		inner = append(inner, wire.PayloadEntry{Payload: transportModeNotify()})
	}
	inner = append(inner,
		wire.PayloadEntry{Payload: respTSi},
		wire.PayloadEntry{Payload: respTSr},
	)
	return inner, ifID, nil
}

// buildChildlessAuthResponse builds the IKE_AUTH response of an initiator that
// authenticated while its piggybacked Child SA was refused, and keeps the IKE SA:
// the caller establishes it with no Child SA. The returned Child SA is always nil.
//
// RFC 7296 Section 2.21.2: "a responder may include all the payloads associated with
// authentication (IDr, CERT, and AUTH) while sending error notifications for the
// piggybacked exchanges (FAILED_CP_REQUIRED, NO_PROPOSAL_CHOSEN, and so on)".
// RFC 7296 Section 1.3.1: "A failed attempt to create a Child SA SHOULD NOT tear down
// the IKE SA: there is no reason to lose the work done to set up the IKE SA".
func buildChildlessAuthResponse(sa *SA, msgID uint32, authInner []wire.PayloadEntry, childErr error, log *slog.Logger) ([]byte, *ChildSA, error) {
	notifyType := notifyForRefusal(childErr)
	log.Warn("ike: refused the IKE_AUTH Child SA, keeping the IKE SA", "peer", sa.PeerName,
		"notify", wire.NotifyTypeName(notifyType), "error", childErr, "fix", childRefusedResponderFix(childErr))
	refusal := wire.PayloadEntry{Payload: &wire.PayloadNotify{NotifyMsgType: notifyType}}
	// RFC 7296 Section 2.19: "That address persists at least until the deletion of the IKE
	// SA." A lease granted before the Child SA was refused (a selector or dataplane
	// refusal after assignVirtualIP) stays with the IKE SA, and a later CREATE_CHILD_SA
	// uses it, so the peer is told its address here too, as strongSwan's ike_config
	// build_r answers independently of the Child SA outcome. No lease, no CFG_REPLY.
	var reply []wire.PayloadEntry
	if grant := sa.leaseGrant(); grant != nil {
		reply = []wire.PayloadEntry{{Payload: buildCFGReply(grant)}}
	}
	inner := slices.Concat(authInner, reply, []wire.PayloadEntry{refusal}, mobikeAuthOffer(sa))
	resp, err := buildEncryptedMessageEx(sa, inner, msgID, wire.ExchangeIKEAuth, wire.FlagResponse)
	if err != nil {
		return nil, nil, fmt.Errorf("ike auth: build childless response: %w", err)
	}
	countErrorNotifySent(notifyType, true)
	return resp, nil, nil
}

// finishResponderEstablish caches and sends the IKE_AUTH response, adopts the installed
// Child SA, advances the PEER's request counter past the IKE_AUTH it just answered, and
// marks the SA established. RFC 7296 Section 2.2 gives an endpoint two counters and this
// moves one. The body says why this side's own id stays 0. runResponder then takes over.
func (ps *PeerSession) finishResponderEstablish(sa *SA, msgID uint32, resp []byte, child *ChildSA, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	// A different SA already owns the loop => this is a PARALLEL re-initiation that has
	// now authenticated (we reached finishResponderEstablish only after verifyRemoteAuth).
	// RFC 7296 Section 2.4: the old SA is superseded ONLY here, on this authenticated
	// message -- never on the unauthenticated IKE_SA_INIT. Keep the new Child SA in the
	// second slot until the owner loop relinquishes and runResponder promotes it
	// (make-before-break, R-2).
	//
	// The line above installed this Child SA, and its policies UPSERT the selector the
	// old owner's Child SA already holds (dataplane.xfrmBackend.InstallPolicy), so the
	// kernel now has ONE policy per direction shared by both pairs. The old owner's
	// cleanupChild therefore does NOT remove only its own child's policies: it is told
	// about this pending child and keeps them (established.go). An earlier version of
	// this comment claimed the isolation was automatic, and it was not -- the promoted
	// Child SA came up with states and no policy, which sends traffic in the clear.
	//
	// A successor in the second slot is parallel with no owner loop running too: an
	// `initiate` session keeps the gateway's reauthentication in flight across its
	// reconnect (adoptPeerStartedSuccessor), and the reconnect's own SA, not this one,
	// takes the session's slots. Its Child SA is staged and supersede signaled, so the
	// next owner loop, or the next cycle, adopts it (RFC 7296 Section 2.8.3).
	parallel := ps.ownedSA.Load() != nil || ps.getPendingSA() == sa
	if parallel {
		ps.setPendingChild(child)
	} else {
		ps.setChildSA(child)
	}
	cacheResponse(sa, msgID, resp) // advances ExpectedMsgID to msgID+1 (=2)
	// sa.NextMsgID is deliberately NOT written here, and it stays 0.
	//
	// RFC 7296 Section 2.2: "Each endpoint in the IKE Security Association maintains two
	// 'current' Message IDs: the next one to be used for a request it initiates and the
	// next one it expects to see in a request from the other end." The two counters are
	// INDEPENDENT, which the same section spells out: "each integer n may appear as the
	// Message ID in four distinct messages: the nth request from the original IKE
	// initiator, the corresponding response, the nth request from the original IKE
	// responder, and the corresponding response." This side has raised no request yet, so
	// its next one is 0. cacheResponse above moved the OTHER counter, which is the one
	// msgID belongs to.
	//
	// It used to be set to msgID+1, which spent the initiator's ids on this side's
	// counter. Every exchange this node then started -- DPD probe, Delete, Child SA
	// rekey, IKE SA rekey -- carried id 2 while a conforming peer expected 0, and
	// classifyInbound (msgid.go) matches ExpectedMsgID EXACTLY. MEASURED 2026-08-18 in
	// QEMU: the responding daemon logged "child-sa: rekey initiated msgid=2", the
	// initiating daemon answered nothing, and the Child SA hard-expired five seconds
	// later (test/ipsec/ipsec-child-rekey-xfrm.ci).
	//
	// Section 2.2's ceiling still applies to this counter, and advanceMsgID (msgid.go)
	// is where it lives: the counter only moves when this side raises a request. The
	// PEER's counter reaches the ceiling through cacheResponse above, which marks the SA
	// exhausted.
	sa.LastSentMsg = resp
	// The initiator authenticated, so this observation of its source is corroborated.
	// RFC 7296 Section 2.11 makes it the destination of every later message on this
	// SA, and Section 2.23 explains why the PORT matters: a NAT picked it.
	// Every caller reaches here only after verifyRemoteAuth or the EAP AUTH check.
	sa.adoptAuthenticatedEndpoint(remote, tr.IsNATT(), log)
	if err := sendReplyFrom(tr, resp, sa.replyLocal, remote); err != nil {
		log.Warn("ike: send IKE_AUTH response failed", "peer", sa.PeerName, "error", err)
	}
	sa.State = StateEstablished
	sa.EstablishedAt = time.Now()
	log.Info("ike: responder established SA", "peer", sa.PeerName,
		"ispi", SPIHex(sa.InitiatorSPI), "rspi", SPIHex(sa.ResponderSPI),
		"parallel", parallel, "initial-contact", sa.InitialContact)
	if !parallel {
		return
	}
	// A successor whose Child SA was refused, or whose install failed, has nothing to
	// switch to, so it is HELD beside the owner rather than adopted: the old IKE SA and
	// its Child SA keep the session and carry the traffic. Superseding on
	// authentication alone removed the working Child SA and promoted a childless one.
	// buildChildlessAuthResponse already logged the refusal notify and its fix; an
	// install failure there answered the peer with that refusal before anything was
	// sent, so the peer holds no half of the pair and no Delete is owed for it.
	//
	// RFC 7296 Section 2.21.2: "This failure does not automatically cause the IKE SA to
	// be deleted."
	//
	// RFC 7296 Section 2.8.3: "Reauthentication is done by creating a new IKE SA from
	// scratch (using IKE_SA_INIT/IKE_AUTH exchanges, without any REKEY_SA Notify
	// payloads), creating new Child SAs within the new IKE SA (without REKEY_SA Notify
	// payloads), and finally deleting the old IKE SA (which deletes the old Child SAs as
	// well)."
	//
	// The held successor is resolved when the owner loop ends: resolvePendingAfterOwnerLoop
	// (respond) and adoptPeerStartedSuccessor (initiate) delete it rather than promote a
	// session with no Child SA.
	if child == nil {
		log.Warn("ike: re-initiated IKE SA authenticated without a Child SA, holding it beside the established SA rather than adopting it",
			"peer", sa.PeerName, "ispi", SPIHex(sa.InitiatorSPI), "rspi", SPIHex(sa.ResponderSPI),
			"fix", "make the peer's traffic selectors and ESP proposals match this peer's configuration (see the refusal logged just before); the established tunnel keeps carrying traffic")
		return
	}
	// RFC 7296 Section 2.4: "The INITIAL_CONTACT notification asserts that this IKE
	// SA is the only IKE SA currently active between the authenticated identities";
	// the recipient "MAY use this information to delete any other IKE SAs it has to
	// the same authenticated identity without waiting for a timeout." ze is
	// one-SA-per-configured-peer, so an authenticated re-initiation whose Child SA is
	// installed supersedes.
	ps.signalSupersede(log)
}

// respondAuthError sends an SK-encrypted IKE_AUTH response carrying one error notify,
// to the address the request came from. RFC 7296 Section 2.21.2.
//
// It does not cache the response. The IKE SA is about to die, so no retransmission of
// this request will ever be classified against the cache.
func (ps *PeerSession) respondAuthError(sa *SA, msgID uint32, notifyType uint16, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	resp, err := buildErrorNotifyResponse(sa, msgID, wire.ExchangeIKEAuth, notifyType, nil)
	if err != nil {
		reportAttr := raiseMessageBuildIssue(sa.PeerName, "ike-auth-error-notify", err, log)
		log.Warn("ike: failed to build IKE_AUTH error notify response; the peer will not receive the error notification and must wait for retransmit timeout",
			"code", codeDoctorIPsecMessageBuildFailed,
			"peer", sa.PeerName,
			"notify", wire.NotifyTypeName(notifyType),
			"error", err,
			"fix", fixShowIPsecSA,
			reportAttr)
		countErrorNotifySuppressed("build-failed")
		return
	}
	if tr == nil || remote == nil {
		countErrorNotifySuppressed("no-destination")
		return
	}
	// refuse-by-default: guards handleAuthRequest -- pre-establishment IKE_AUTH error reply send failure is counted via countErrorNotifySuppressed as the SA is being abandoned
	if err := sendReplyFrom(tr, resp, sa.replyLocal, remote); err != nil {
		log.Debug("ike: send IKE_AUTH error notify failed", "peer", sa.PeerName, "error", err)
		countErrorNotifySuppressed("send-failed")
		return
	}
	countErrorNotifySent(notifyType, true)
}

// sendAuthFailed sends an SK-encrypted IKE_AUTH response carrying
// AUTHENTICATION_FAILED. RFC 7296 Section 2.21.
func (ps *PeerSession) sendAuthFailed(sa *SA, msgID uint32, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	notify := &wire.PayloadNotify{NotifyMsgType: wire.NotifyAuthenticationFailed}
	resp, err := buildEncryptedMessageEx(sa, []wire.PayloadEntry{{Payload: notify}}, msgID, wire.ExchangeIKEAuth, wire.FlagResponse)
	if err != nil {
		reportAttr := raiseMessageBuildIssue(sa.PeerName, "ike-auth-failed-notify", err, log)
		log.Warn("ike: failed to build AUTHENTICATION_FAILED response; the peer will not receive the rejection and must wait for retransmit timeout",
			"code", codeDoctorIPsecMessageBuildFailed,
			"peer", sa.PeerName,
			"error", err,
			"fix", fixShowIPsecSA,
			reportAttr)
		return
	}
	// refuse-by-default: guards handleAuthRequest -- pre-establishment AUTHENTICATION_FAILED reply send failure cannot be acted on because the SA is being abandoned
	if err := sendReplyFrom(tr, resp, sa.replyLocal, remote); err != nil {
		log.Debug("ike: send AUTHENTICATION_FAILED failed", "peer", sa.PeerName, "error", err)
	}
}
