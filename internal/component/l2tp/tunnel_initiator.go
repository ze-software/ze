// Design: docs/research/l2tpv2-implementation-guide.md -- S9 tunnel FSM, initiator half
// RFC: standards/rfc/short/rfc2661.md -- RFC 2661 Section 4.4.1 (Message Type AVP first), 4.4.3 (Challenge/Response AVPs), 6.1 (SCCRQ), 6.2 (SCCRP), 6.3 (SCCCN)
// Related: tunnel_fsm.go -- the answering half (handleSCCRQ / handleSCCCN)
// Related: reactor.go -- the reactor dial event that drives initiate

package l2tp

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
)

// initiate is the idle -> wait-ctl-reply transition on the LAC/initiator
// side (RFC 2661 Section 6.1). It stamps our local tunnel ID into the
// Assigned Tunnel ID AVP so the peer addresses subsequent messages to us,
// generates a random Challenge when a shared secret is configured (forcing
// mutual authentication, mirroring the answering side), includes the caller-
// supplied 8-byte Tie Breaker so simultaneous-open collisions resolve
// (RFC 2661 Section 4.4.3), enqueues the SCCRQ through the reliable engine
// (Ns=0, PeerTunnelID=0 because the peer has not assigned one yet), and
// transitions to wait-ctl-reply.
//
// Caller (reactor dial handler) MUST hold tunnelsMu and MUST have created
// the tunnel in the idle state with its peerAddr set to the dial target.
func (t *L2TPTunnel) initiate(now time.Time, defaults TunnelDefaults, tieBreaker []byte) []sendRequest {
	if t.state != L2TPTunnelIdle {
		t.logger.Debug("l2tp: initiate on non-idle tunnel ignored", "state", t.state.String())
		return nil
	}
	// Whenever a SharedSecret is configured we authenticate the peer by
	// always emitting our own Challenge; a peer cannot bypass auth by
	// omitting its Challenge Response. Symmetric with handleSCCRQ.
	if defaults.SharedSecret != "" {
		ours := make([]byte, 16)
		if _, err := rand.Read(ours); err != nil {
			t.logger.Warn("l2tp: unable to read random Challenge for SCCRQ; dial aborted", "error", err.Error())
			return nil
		}
		t.ourChallenge = ours
	}
	if len(tieBreaker) == 8 {
		t.tieBreaker = tieBreaker
	}

	bodyBuf := GetBuf()
	defer PutBuf(bodyBuf)
	n := writeSCCRQBody(*bodyBuf, t.localTID, defaults, t.ourChallenge, t.tieBreaker)

	wire, err := t.engine.Enqueue(0, (*bodyBuf)[:n], now, false)
	if err != nil {
		t.logger.Warn("l2tp: SCCRQ enqueue failed; tunnel stays idle", "error", err.Error())
		return nil
	}
	t.transition(L2TPTunnelWaitCtlReply, "dial")
	// t.logger already binds local-tid and peer (newTunnel).
	t.logger.Info("l2tp: SCCRQ sent; tunnel now wait-ctl-reply",
		"challenge", t.ourChallenge != nil,
		"tie-breaker", t.tieBreaker != nil)
	return t.enqueuedSend(wire)
}

// sharedSecret returns the secret this tunnel authenticates with and that its
// peer hides AVPs under (RFC 2661 Section 4.3: "The shared secret is the same
// secret that is used for tunnel authentication (see Section 5.1.1)."). An
// initiator dialing a specific remote uses that remote's secret; an answering
// tunnel, or a dial with no per-remote secret, uses the reactor's global
// default. Empty means no secret is configured.
func (t *L2TPTunnel) sharedSecret(defaults TunnelDefaults) string {
	if t.initiatorSecret != "" {
		return t.initiatorSecret
	}
	return defaults.SharedSecret
}

// handleSCCRP is the wait-ctl-reply -> established transition on the
// initiator side (RFC 2661 Section 6.2). The peer's SCCRP carries the
// tunnel ID it assigned for us (Assigned Tunnel ID AVP), which becomes the
// TunnelID field of every message we send from now on. Authentication is
// symmetric with the answering side:
//
//   - If we sent a Challenge (shared secret configured), the SCCRP MUST
//     carry a valid Challenge Response computed with the SCCRP CHAP ID; a
//     missing or wrong response tears the tunnel down with StopCCN RC=4.
//   - If the SCCRP carries the peer's own Challenge, we answer it in the
//     SCCCN with the SCCCN CHAP ID; if we have no shared secret we cannot
//     answer and tear down with RC=4.
//
// On success the SCCCN is enqueued and the tunnel is established.
func (t *L2TPTunnel) handleSCCRP(now time.Time, defaults TunnelDefaults, payload []byte) []sendRequest {
	if t.state == L2TPTunnelWaitCtlConn {
		// RFC 2661 Section 7.2.1: "wait-ctl-conn  Receive SCCRP, SCCRQ
		// Send StopCCN, Clean up  idle".
		return t.clearImproperSequence(now, MsgSCCRP)
	}
	if t.state == L2TPTunnelEstablished {
		// RFC 2661 Section 7.2.1: "established  Receive SCCRQ, SCCRP,
		// SCCCN  Send StopCCN Clean up  idle".
		return t.clearImproperSequence(now, MsgSCCRP)
	}
	if t.state == L2TPTunnelIdle {
		// RFC 2661 Section 7.2.1: "idle  Receive SCCRP  Send StopCCN
		// Clean up  idle". This tunnel sent no SCCRQ, so it knows no peer
		// tunnel ID: address the StopCCN to the one the SCCRP assigned. A
		// malformed SCCRP names none, and its StopCCN carries Tunnel ID 0.
		sccrp, err := parseSCCRP(payload)
		if err == nil {
			t.remoteTID = sccrp.AssignedTunnelID
			t.engine.setPeerTunnelID(sccrp.AssignedTunnelID)
		}
		return t.clearImproperSequence(now, MsgSCCRP)
	}
	if t.state != L2TPTunnelWaitCtlReply {
		// closed is already cleared.
		t.logger.Debug("l2tp: SCCRP on closed tunnel ignored", "state", t.state.String())
		return nil
	}
	sccrp, err := parseSCCRP(payload)
	if err != nil {
		t.logger.Warn("l2tp: malformed SCCRP; sending StopCCN RC=1", "error", err.Error())
		return t.teardownStopCCN(now, ResultCodeValue{Result: resultGeneralError}, l2tpevents.TerminateCauseNASError)
	}

	// Adopt the peer's assigned tunnel ID for every subsequent outbound
	// header (SCCCN, HELLO, session-scoped messages, and any StopCCN we may
	// emit below on an auth failure).
	t.remoteTID = sccrp.AssignedTunnelID
	t.engine.setPeerTunnelID(sccrp.AssignedTunnelID)
	t.peerHostName = sccrp.HostName
	t.peerFraming = sccrp.FramingCapabilities
	t.peerBearer = sccrp.BearerCapabilities
	t.peerRecvWindow = sccrp.RecvWindow

	secret := t.sharedSecret(defaults)

	// Authenticate the peer to us: verify its response to our Challenge.
	if t.ourChallenge != nil {
		if !sccrp.ChallengeResponsePresent {
			t.logger.Warn("l2tp: SCCRP missing Challenge Response; sending StopCCN RC=4")
			return t.teardownStopCCN(now, ResultCodeValue{Result: resultNotAuthorized}, l2tpevents.TerminateCauseNASError)
		}
		if !VerifyChallengeResponse(ChapIDSCCRP, []byte(secret), t.ourChallenge, sccrp.ChallengeResponseValue) {
			t.logger.Warn("l2tp: SCCRP Challenge Response did not verify; sending StopCCN RC=4")
			return t.teardownStopCCN(now, ResultCodeValue{Result: resultNotAuthorized}, l2tpevents.TerminateCauseNASError)
		}
	}

	// Authenticate us to the peer: answer its Challenge in the SCCCN.
	var ourResponse []byte
	if sccrp.ChallengePresent {
		if secret == "" {
			t.logger.Warn("l2tp: SCCRP Challenge AVP present but shared-secret is unset; sending StopCCN RC=4")
			return t.teardownStopCCN(now, ResultCodeValue{Result: resultNotAuthorized}, l2tpevents.TerminateCauseNASError)
		}
		resp := ChallengeResponse(ChapIDSCCCN, []byte(secret), sccrp.ChallengeValue)
		ourResponse = resp[:]
	}

	bodyBuf := GetBuf()
	defer PutBuf(bodyBuf)
	n := writeSCCCNBody(*bodyBuf, ourResponse)

	wire, enqErr := t.engine.Enqueue(0, (*bodyBuf)[:n], now, false)
	if enqErr != nil {
		t.logger.Warn("l2tp: SCCCN enqueue failed; tunnel stays wait-ctl-reply", "error", enqErr.Error())
		return nil
	}
	t.transition(L2TPTunnelEstablished, "SCCRP received")
	// Seed the dead-peer liveness clock (see handleSCCCN for rationale).
	t.lastLiveness = now
	// Release the challenge; no consumer reads it past established.
	t.ourChallenge = nil
	t.logger.Info("l2tp: tunnel now established (initiator)",
		"peer-host", strconv.Quote(sccrp.HostName),
		"peer-tid", t.remoteTID,
		"challenge", ourResponse != nil)
	return t.enqueuedSend(wire)
}

// writeSCCRQBody writes the AVP body of an SCCRQ into buf starting at offset
// 0 and returns the byte length written. RFC 2661 Section 6.1 required AVPs:
// Message Type, Protocol Version, Host Name, Framing Capabilities, Assigned
// Tunnel ID, Receive Window Size; Bearer Capabilities is required for a LAC
// that may place calls. A non-empty challenge appends a mandatory Challenge
// AVP; a non-empty 8-byte tieBreaker appends an optional Tie Breaker AVP.
// RFC 2661 Section 4.4.3 defines both. Caller supplies a pooled buffer;
// no `append` or `make`.
//
// Uses `off += Write*` because ze's L2TP wire helpers return bytes written,
// NOT a new offset (see writeSCCRPBody).
func writeSCCRQBody(buf []byte, localTID uint16, d TunnelDefaults, challenge, tieBreaker []byte) int {
	off := 0
	off += WriteAVPUint16(buf, off, true, AVPMessageType, uint16(MsgSCCRQ))
	off += WriteAVPBytes(buf, off, true, 0, AVPProtocolVersion, protocolVersionValue[:])
	off += WriteAVPUint32(buf, off, true, AVPFramingCapabilities, d.FramingCapabilities)
	off += WriteAVPUint32(buf, off, true, AVPBearerCapabilities, d.BearerCapabilities)
	off += WriteAVPString(buf, off, true, AVPHostName, d.HostName)
	off += WriteAVPUint16(buf, off, true, AVPAssignedTunnelID, localTID)
	off += WriteAVPUint16(buf, off, true, AVPReceiveWindowSize, d.RecvWindow)
	if len(challenge) > 0 {
		off += WriteAVPBytes(buf, off, true, 0, AVPChallenge, challenge)
	}
	if len(tieBreaker) == 8 {
		off += WriteAVPBytes(buf, off, false, 0, AVPTieBreaker, tieBreaker)
	}
	return off
}

// writeSCCCNBody writes the AVP body of an SCCCN into buf starting at offset
// 0 and returns the byte length written. RFC 2661 Section 6.3: Message Type,
// plus a Challenge Response AVP when the peer challenged us in its SCCRP.
func writeSCCCNBody(buf, challengeResponse []byte) int {
	off := 0
	off += WriteAVPUint16(buf, off, true, AVPMessageType, uint16(MsgSCCCN))
	if len(challengeResponse) > 0 {
		off += WriteAVPBytes(buf, off, true, 0, AVPChallengeResponse, challengeResponse)
	}
	return off
}

// sccrpInfo collects the fields parseSCCRP pulls out of an SCCRP AVP stream.
type sccrpInfo struct {
	MessageType              MessageType
	ProtocolVersion          uint16
	FramingCapabilities      uint32
	BearerCapabilities       uint32
	HostName                 string
	AssignedTunnelID         uint16
	RecvWindow               uint16
	ChallengePresent         bool
	ChallengeValue           []byte
	ChallengeResponsePresent bool
	ChallengeResponseValue   []byte
}

// parseSCCRP walks the AVP stream of an SCCRP body and collects the fields
// the initiator FSM needs. Message Type AVP MUST be first per RFC 2661
// Section 4.4.1, and every AVP Section 6.2 makes mandatory MUST be present.
// The Assigned Tunnel ID MUST also be non-zero, because it becomes the
// TunnelID of every message we send. Mirrors parseSCCRQ's structure and
// mandatory-AVP handling.
//
// Every error here reaches handleSCCRP, which tears the tunnel down with a
// StopCCN, so a refused SCCRP already gets the answer RFC 2661 Section 7.1
// requires: "the control connection cleared to ensure recovery to a known
// state".
//
// Presence is tracked in its own flag for each AVP, never inferred from the
// parsed value: 0 is a legal Framing Capabilities mask and a legal Protocol
// Version field, so a zero would read as an AVP that arrived.
func parseSCCRP(payload []byte) (sccrpInfo, error) {
	var info sccrpInfo
	var (
		protocolVersionSeen bool
		framingSeen         bool
		hostNameSeen        bool
	)
	iter := NewAVPIterator(payload)
	first := true
	for {
		vendorID, attrType, flags, value, ok := iter.Next()
		if !ok {
			if err := iter.Err(); err != nil {
				return sccrpInfo{}, err
			}
			break
		}
		if flags&FlagUnrecognized != 0 {
			if flags&FlagMandatory != 0 {
				return sccrpInfo{}, fmt.Errorf("l2tp: mandatory SCCRP AVP type %d not recognized", attrType)
			}
			continue
		}
		if skip, err := skipHiddenAVP("SCCRP", attrType, flags); err != nil {
			return sccrpInfo{}, err
		} else if skip {
			continue
		}
		if vendorID != 0 {
			if flags&FlagMandatory != 0 {
				return sccrpInfo{}, fmt.Errorf("l2tp: mandatory SCCRP vendor %d AVP not recognized", vendorID)
			}
			continue
		}
		if first {
			if attrType != AVPMessageType {
				return sccrpInfo{}, errors.New("l2tp: first SCCRP AVP must be Message Type (RFC 2661 S4.4.1)")
			}
			mt, rerr := readAVPUint16(value)
			if rerr != nil {
				return sccrpInfo{}, fmt.Errorf("l2tp: read SCCRP message type: %w", rerr)
			}
			info.MessageType = MessageType(mt)
			if info.MessageType != MsgSCCRP {
				return sccrpInfo{}, fmt.Errorf("l2tp: expected SCCRP (2), got %d", info.MessageType)
			}
			first = false
			continue
		}
		// Extract only SCCRP tunnel setup fields after generic AVP validation.
		//exhaustive:ignore
		switch attrType {
		case AVPProtocolVersion:
			// RFC 2661 Section 4.4.3 draws the Protocol Version AVP as one
			// Ver octet followed by one Rev octet.
			if len(value) != 2 {
				return sccrpInfo{}, errors.New("l2tp: SCCRP Protocol Version AVP must be 2 octets (RFC 2661 S4.4.3)")
			}
			info.ProtocolVersion = binary.BigEndian.Uint16(value)
			protocolVersionSeen = true
		case AVPFramingCapabilities:
			// The read error is not discarded: a 3-octet AVP would otherwise
			// leave the field 0, and 0 is a legal mask, so the tunnel would
			// establish on a value no peer sent.
			v, rerr := readAVPUint32(value)
			if rerr != nil {
				return sccrpInfo{}, errors.New("l2tp: SCCRP Framing Capabilities AVP must be 4 octets (RFC 2661 S4.4.3)")
			}
			info.FramingCapabilities = v
			framingSeen = true
		case AVPBearerCapabilities:
			if v, rerr := readAVPUint32(value); rerr == nil {
				info.BearerCapabilities = v
			}
		case AVPHostName:
			// RFC 2661 Section 4.4.3: "The Host Name is of arbitrary length,
			// but MUST be at least 1 octet."
			if len(value) == 0 {
				return sccrpInfo{}, errors.New("l2tp: SCCRP Host Name AVP must carry at least one octet (RFC 2661 S4.4.3)")
			}
			info.HostName = string(value)
			hostNameSeen = true
		case AVPAssignedTunnelID:
			v, rerr := readAVPUint16(value)
			if rerr != nil {
				return sccrpInfo{}, fmt.Errorf("l2tp: read SCCRP assigned tunnel id: %w", rerr)
			}
			if v == 0 {
				return sccrpInfo{}, errors.New("l2tp: SCCRP Assigned Tunnel ID AVP must be non-zero")
			}
			info.AssignedTunnelID = v
		case AVPReceiveWindowSize:
			if v, rerr := readAVPUint16(value); rerr == nil {
				info.RecvWindow = v
			}
		case AVPChallenge:
			// RFC 2661 S4.4.3: "The Challenge is one or more octets of
			// random data". An empty one would make the response trivially
			// forgeable and trip the ChallengeResponse panic guard.
			if len(value) == 0 {
				return sccrpInfo{}, errors.New("l2tp: SCCRP Challenge AVP must carry at least one octet (RFC 2661 S4.4.3)")
			}
			info.ChallengePresent = true
			info.ChallengeValue = append([]byte(nil), value...)
		case AVPChallengeResponse:
			info.ChallengeResponsePresent = true
			info.ChallengeResponseValue = append([]byte(nil), value...)
		}
	}
	// RFC 2661 Section 6.2: "The following AVPs MUST be present in the SCCRP:
	// Message Type, Protocol Version, Framing Capabilities, Host Name,
	// Assigned Tunnel ID." The order below is the RFC's own. `first` is still
	// set when no AVP carried a Message Type, an empty body included.
	if first {
		return sccrpInfo{}, errors.New("l2tp: SCCRP missing Message Type AVP (RFC 2661 S6.2)")
	}
	if !protocolVersionSeen {
		return sccrpInfo{}, errors.New("l2tp: SCCRP missing Protocol Version AVP (RFC 2661 S6.2)")
	}
	if !framingSeen {
		return sccrpInfo{}, errors.New("l2tp: SCCRP missing Framing Capabilities AVP (RFC 2661 S6.2)")
	}
	if !hostNameSeen {
		return sccrpInfo{}, errors.New("l2tp: SCCRP missing Host Name AVP (RFC 2661 S6.2)")
	}
	if info.AssignedTunnelID == 0 {
		return sccrpInfo{}, errors.New("l2tp: SCCRP missing Assigned Tunnel ID AVP (RFC 2661 S6.2)")
	}
	return info, nil
}
