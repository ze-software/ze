// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- LCP packets received after LCP opened
// Related: session.go -- negotiateLCP, runClientAuth and runIPCP, three of the four LCP loops
// Related: network_phase.go -- keepaliveLoop, the fourth
//
// RFC: standards/rfc/short/rfc1661.md

package pppoeclient

import (
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// lcpHeaderLen is the Code, Identifier and Length that open every LCP
	// packet (RFC 1661 Section 5).
	lcpHeaderLen = 4
	// lcpMagicLen is the Magic-Number field that opens the Data of an Echo
	// packet (RFC 1661 Section 5.8).
	lcpMagicLen = 4
)

// echoRejection records which Echo packets the peer Code-Rejected. The peer
// named a Code it does not implement, which no LCP restart changes, so one
// value lives as long as the session. The worker that drives the session is
// its only user.
type echoRejection struct {
	request bool
	reply   bool
}

// openedLCP is what an Opened LCP needs to treat a received packet.
// Authentication, IPCP and the network phase each read LCP packets, and all
// three hand them to receive, so one peer gets one treatment in every phase.
// newOpenedLCP is its only producer.
type openedLCP struct {
	// magic is the local Magic-Number, zero when the peer rejected the option.
	magic uint32
	// peerMagic is the Magic-Number of the Configure-Request this client
	// Acked, zero when the peer negotiated none.
	peerMagic uint32
	// replyMax is the longest reply this client sends (ppp.TransmitMRU of the
	// peer's MRU and this client's own MTU).
	replyMax   uint16
	identifier *uint8
	rejected   *echoRejection
}

// newOpenedLCP builds the value for one phase. replyMax MUST come from
// ppp.TransmitMRU. identifier is the session's LCP Identifier sequence and
// rejected its Echo rejections. A nil of either gets a value of its own, which
// a caller running one phase alone relies on.
func newOpenedLCP(magic, peerMagic uint32, replyMax uint16, identifier *uint8, rejected *echoRejection) openedLCP {
	if identifier == nil {
		identifier = new(uint8)
	}
	if rejected == nil {
		rejected = new(echoRejection)
	}
	return openedLCP{magic: magic, peerMagic: peerMagic, replyMax: replyMax, identifier: identifier, rejected: rejected}
}

// replyWithheld reports whether a reply of size octets, packet header
// included, is longer than replyMax. The caller MUST then send nothing. A
// Configure-Ack or Configure-Reject cannot be cut instead: RFC 1661 Sections
// 5.2 and 5.4 fix the options each carries.
//
// The request was not acknowledged, so a negotiation that is in Ack-Sent MUST
// return to Req-Sent, as RCR- does (RFC 1661 Section 4.1): the peer replaced
// the request this client acknowledged before. Every other state stays, Opened
// included, where one request that cannot be answered takes no traffic down.
//
// RFC 1661 Section 5: "The Length MUST NOT exceed the MRU of the link."
func replyWithheld(proto string, code uint8, size int, replyMax uint16, logger *slog.Logger) bool {
	if size <= int(replyMax) {
		return false
	}
	var problem textbuf.Buffer
	problem.Str("pppoe-client: ").Str(proto).Byte(' ').Str(ppp.LCPCodeName(code)).
		Str(" not sent: it needs ").Int(int64(size)).
		Str(" octets and the PPPoE session carries ").Uint16(replyMax).
		Str(", so this request stays unanswered; request fewer PPP options or a larger MRU on the access concentrator")
	reportPeerPPP(logger, proto+"-reply-too-long", problem.String())
	return true
}

// lcpRejectedError ends a session whose peer rejected what LCP cannot work
// without. lcpFatalReject is its only producer.
type lcpRejectedError struct{ reason string }

func (e lcpRejectedError) Error() string {
	return "pppoe-client: " + e.reason + "; check the PPP configuration of the access concentrator"
}

// reportFatalReject raises err on the report bus when an lcpRejectedError
// ended the session, and reports whether it did. The place where the session
// ends calls it, so one session leaves one report whatever phase it was in.
func reportFatalReject(logger *slog.Logger, err error) bool {
	if _, ok := errors.AsType[lcpRejectedError](err); !ok {
		return false
	}
	reportPeerPPP(logger, "lcp-reject", err.Error())
	return true
}

// lcpFatalReject returns the error that ends the session when pkt rejects what
// LCP cannot work without, and nil for any other packet.
//
// RFC 1661 Section 4.3: "The RXJ- event arises when the rejected value is
// catastrophic, such as a Code-Reject of Configure-Request, or a
// Protocol-Reject of LCP! This event communicates an unrecoverable error that
// terminates the connection."
func lcpFatalReject(pkt ppp.LCPPacket) error {
	reason, fatal := ppp.LCPFatalReject(pkt)
	// refuse-by-default: guards keepaliveLoop -- nil says the packet rejects nothing LCP needs, so the loop hands it to the case of its Code
	if !fatal {
		return nil
	}
	return lcpRejectedError{reason: reason}
}

// terminate sends one Terminate-Request because of cause, and returns cause,
// joined with the write error when the request could not be sent. The caller
// MUST have stopped network traffic, and MUST end the session on the result:
// the client does not wait for the Terminate-Ack, as closeIdleLCP does not.
//
// RFC 1661 Section 4.1, RXJ- in Opened: "tld,irc,str/5".
func (l openedLCP) terminate(w io.Writer, buf []byte, cause error) error {
	*l.identifier++
	return errors.Join(cause, sendLCPTerminateRequest(w, buf, *l.identifier))
}

// receive treats one LCP packet of a Code its phase does not own: the phase
// itself owns Configure-Request, Terminate-Request, Protocol-Reject and every
// reject lcpFatalReject names. It reports whether the packet is an Echo-Reply
// that proves the peer alive. An error means a reply could not be written.
func (l openedLCP) receive(w io.Writer, buf []byte, pkt ppp.LCPPacket, logger *slog.Logger) (bool, error) {
	if lcpCodeUnknown(pkt.Code) {
		return false, l.rejectCode(w, buf, pkt)
	}
	switch pkt.Code {
	case ppp.LCPEchoRequest:
		return false, l.answerEcho(w, buf, pkt, logger)
	case ppp.LCPEchoReply:
		return l.magicIsPeers(pkt, logger), nil
	case ppp.LCPCodeReject:
		l.stopRejectedCode(pkt, logger)
	}
	// Discard-Request has no reply. A Configure-Ack, Nak or Reject and a
	// Terminate-Ack leave the session as it is, which departs from RFC 1661
	// Section 4.1: RCA, RCN and RTA in Opened are "tld,scr" and negotiate LCP
	// again. The restart this client has starts from a peer's
	// Configure-Request only (connectedSession.restart).
	return false, nil
}

// lcpCodeUnknown reports whether LCP defines no packet for code. RFC 1661
// Section 5 defines Codes 1 to 11.
func lcpCodeUnknown(code uint8) bool {
	if code == 0 {
		return true
	}
	return code > ppp.LCPDiscardRequest
}

// rejectCode answers an LCP packet whose Code is unknown.
//
// RFC 1661 Section 5.6: "Reception of a LCP packet with an unknown Code
// indicates that the peer is operating with a different version. This MUST be
// reported back to the sender of the unknown Code by transmitting a
// Code-Reject."
// RFC 1661 Section 5.6: "The Identifier field MUST be changed for each
// Code-Reject sent."
func (l openedLCP) rejectCode(w io.Writer, buf []byte, pkt ppp.LCPPacket) error {
	*l.identifier++
	return sendCodeReject(w, buf, ppp.ProtoLCP, pkt, *l.identifier, l.replyMax)
}

// answerEcho sends the Echo-Reply an Echo-Request earns.
//
// RFC 1661 Section 5: "The Length MUST NOT exceed the MRU of the link." The
// Echo-Reply returns the peer's own Data, which this client accepts up to 1500
// octets whatever MRU the peer asked for, so the Data is cut to replyMax. The
// Magic-Number always stays.
func (l openedLCP) answerEcho(w io.Writer, buf []byte, pkt ppp.LCPPacket, logger *slog.Logger) error {
	if !l.magicIsPeers(pkt, logger) {
		return nil
	}
	if l.rejected.reply {
		// RFC 1661 Section 4.3: "The implementation MUST stop sending the
		// offending packet type."
		return nil
	}
	room := max(int(l.replyMax)-lcpHeaderLen, lcpMagicLen)
	pkt.Data = pkt.Data[:min(len(pkt.Data), room)]
	return sendEchoReply(w, buf, pkt, l.magic)
}

// magicIsPeers reports whether an Echo packet carries the Magic-Number the
// peer negotiated. A packet that fails is discarded: it is not answered, and
// as an Echo-Reply it does not clear the failure count, so a link that returns
// this client's own Echo-Requests ends as an unanswered one does.
//
// RFC 1661 Section 6.4: "The Magic-Number field of these packets SHOULD be
// inspected on reception."
// RFC 1661 Section 6.4: "All received Magic-Number fields MUST be equal to
// either zero or the peer's unique Magic-Number, depending on whether or not
// the peer negotiated a Magic-Number."
func (l openedLCP) magicIsPeers(pkt ppp.LCPPacket, logger *slog.Logger) bool {
	if len(pkt.Data) < lcpMagicLen {
		logger.Debug("pppoe-client: LCP echo packet dropped, too short for a Magic-Number",
			"code", ppp.LCPCodeName(pkt.Code), "id", pkt.Identifier, "len", len(pkt.Data))
		return false
	}
	received := binary.BigEndian.Uint32(pkt.Data[:lcpMagicLen])
	if received != l.peerMagic {
		// RFC 1661 Section 6.4: "Reception of a Magic-Number field equal to
		// the negotiated local Magic-Number indicates a looped-back link."
		next := "check the PPP configuration of the access concentrator"
		if l.magic != 0 {
			if received == l.magic {
				next = "it is Ze's own, so the link is looped back: remove the loop between Ze and the access concentrator"
			}
		}
		var problem textbuf.Buffer
		problem.Str("pppoe-client: LCP ").Str(ppp.LCPCodeName(pkt.Code)).
			Str(" dropped, its Magic-Number is not the access concentrator's (received ").Uint32(received).
			Str(", expected ").Uint32(l.peerMagic).Str(", local ").Uint32(l.magic).
			Str("); the session ends if no valid Echo-Reply arrives; ").Str(next)
		reportPeerPPP(logger, "echo-magic", problem.String())
		return false
	}
	return true
}

// stopRejectedCode records an Echo Code the peer Code-Rejected: keepaliveLoop
// then sends no Echo-Request and counts no failure, and answerEcho sends no
// Echo-Reply. The operator is told once for each Code in the session's life.
//
// RFC 1661 Section 4.3: "The RXJ+ event arises when the rejected value is
// acceptable, such as a Code-Reject of an extended code, or a Protocol-Reject
// of a NCP. These are within the scope of normal operation. The
// implementation MUST stop sending the offending packet type."
//
// RFC 1661 Section 5.6: the Rejected-Packet opens the Data, and its first
// octet is the rejected Code. The caller has ended the session already on a
// Code-Reject of Codes 1 to 8 (lcpFatalReject). Discard-Request and the Codes
// LCP does not define are never sent, so their rejection changes nothing.
func (l openedLCP) stopRejectedCode(pkt ppp.LCPPacket, logger *slog.Logger) {
	if len(pkt.Data) == 0 {
		return
	}
	switch pkt.Data[0] {
	case ppp.LCPEchoRequest:
		if l.rejected.request {
			return
		}
		l.rejected.request = true
		reportPeerPPP(logger, "echo-request-rejected",
			"pppoe-client: the access concentrator does not support LCP Echo-Request, so Ze can no longer detect a dead peer on this session; if the link fails silently, the session stays up without traffic; enable LCP Echo on the access concentrator")
	case ppp.LCPEchoReply:
		if l.rejected.reply {
			return
		}
		l.rejected.reply = true
		logger.Info("pppoe-client: the access concentrator does not support LCP Echo-Reply, so its Echo-Requests go unanswered")
	}
}

// rejectsProtocol reports whether an LCP Protocol-Reject names proto.
// RFC 1661 Section 5.7: "The Rejected-Protocol field is two octets, and
// contains the PPP Protocol field of the packet which is being rejected." It
// is octets 0..1 of Data; a shorter packet names nothing.
func rejectsProtocol(pkt ppp.LCPPacket, proto uint16) bool {
	if len(pkt.Data) < 2 {
		return false
	}
	return binary.BigEndian.Uint16(pkt.Data[:2]) == proto
}

// acknowledgeTerminate answers the peer's Terminate-Request and returns once
// this client may disconnect. The caller MUST have stopped network traffic,
// and MUST end the session when this returns.
//
// RFC 1661 Section 5.5: "Upon reception of a Terminate-Request, a
// Terminate-Ack MUST be transmitted."
// RFC 1661 Section 3.7: "The receiver of a Terminate-Request SHOULD wait for
// the peer to disconnect, and MUST NOT disconnect until at least one Restart
// time has passed after sending a Terminate-Ack."
//
// This is the Stopping state. A repeated Terminate-Request is answered again,
// because the first Terminate-Ack can be lost, and does not restart the timer
// (RFC 1661 Section 4.1, RTR in Stopping is sta alone). A PADT and a local
// stop both close stop, and end the wait at once, as does the loss of the
// transport. An error means a packet could not be written.
func (l openedLCP) acknowledgeTerminate(w io.Writer, reader *frameReader, buf []byte, pkt ppp.LCPPacket, restartTimer time.Duration, stop <-chan struct{}, logger *slog.Logger) error {
	if err := sendTerminateAck(w, buf, pkt); err != nil {
		return err
	}
	wait := time.NewTimer(restartTimer)
	defer wait.Stop()
	for {
		select {
		case <-stop:
			return nil
		case <-wait.C:
			return nil
		case frame, ok := <-reader.next():
			reader.received()
			// refuse-by-default: guards keepaliveLoop -- the input closed, so the link is gone and the wait has nothing left to wait for
			if !ok {
				return nil
			}
			if frame.err != nil {
				logger.Debug("pppoe-client: PPP input ended while LCP was closing", "error", frame.err)
				return nil //nolint:nilerr // The peer disconnected, which is what this wait is for.
			}
			if err := l.receiveStopping(w, buf, frame.data, logger); err != nil {
				return err
			}
		}
	}
}

// receiveStopping answers one frame received in the Stopping state. Only a
// Terminate-Request and an unknown Code earn a reply there (RFC 1661 Section
// 4.1, the Stopping column).
func (l openedLCP) receiveStopping(w io.Writer, buf, data []byte, logger *slog.Logger) error {
	proto, payload, _, err := ppp.ParseFrame(data)
	if err != nil {
		return nil //nolint:nilerr // RFC 1661 Section 5: an invalid packet is silently discarded.
	}
	if proto != ppp.ProtoLCP {
		// RFC 1661 Section 3.7: "Any non-LCP packets received during this
		// phase MUST be silently discarded."
		return nil
	}
	pkt, err := ppp.ParseLCPPacket(payload)
	if err != nil {
		return nil //nolint:nilerr // RFC 1661 Section 5: an invalid packet is silently discarded.
	}
	if lcpCodeUnknown(pkt.Code) {
		return l.rejectCode(w, buf, pkt)
	}
	if pkt.Code != ppp.LCPTerminateRequest {
		return nil
	}
	logger.Debug("pppoe-client: LCP Terminate-Request repeated while LCP was closing", "id", pkt.Identifier)
	return sendTerminateAck(w, buf, pkt)
}
