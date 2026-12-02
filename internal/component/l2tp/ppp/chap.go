// Design: docs/research/l2tpv2-ze-integration.md -- PPP auth-phase CHAP-MD5 codec
// Related: auth_events.go -- EventAuthRequest emitted from runCHAPAuthPhase
// Related: pap.go -- sibling auth-phase codec with the same skip-and-backfill shape
// Related: session.go -- pppSession.chapIdentifier counter the handler increments
// Related: session_run.go -- frame pool (getFrameBuf/putFrameBuf) and sendAuthEvent

// Implements PPP CHAP (Challenge Handshake Authentication Protocol) with MD5.
// Reference: RFC 1994 -- PPP Challenge Handshake Authentication Protocol (CHAP)
// Spec: standards/rfc/short/rfc1994.md

package ppp

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// CHAP packet codes from RFC 1994 Section 4. The authenticator drives
// the exchange: it sends Challenge, the peer returns Response, and the
// authenticator replies Success or Failure.
const (
	CHAPCodeChallenge uint8 = 1
	CHAPCodeResponse  uint8 = 2
	CHAPCodeSuccess   uint8 = 3
	CHAPCodeFailure   uint8 = 4
)

// chapHeaderLen is the fixed header: Code + Identifier + Length.
const chapHeaderLen = 4

// chapMD5DigestLen is the response Value length for Algorithm 5 (MD5).
// RFC 1994 Section 4.1: the Response Value length depends on the hash
// algorithm used; for MD5 it is 16 octets.
//
// Declarative only in Phase 5: ParseCHAPResponse accepts any
// Value-Size in [1, 255] because the negotiated Algorithm is not yet
// threaded through LCP (Phase 7) and ze never computes the digest
// (Phase 8 l2tp-auth plugin validates via RADIUS). A bad Value-Size
// surfaces as a digest-mismatch reject out of RADIUS rather than a
// parser error.
const chapMD5DigestLen = 16

// chapChallengeValueLen is the Value length ze uses when generating
// Challenge packets. RFC 1994 Section 2.3 recommends a value "at least
// the length of the hash value"; 16 matches the MD5 digest size and
// every extant PPP stack.
const chapChallengeValueLen = 16

// chapLNSName is the Name field ze emits in outgoing Challenge packets
// until Phase 7 wires an operator-configured hostname.
//
// TODO(phase-7): source this from config (proposed: a local-name leaf
// in the l2tp YANG grouping) and thread it into pppSession via
// StartSession.
const chapLNSName = "ze"

var (
	errCHAPTooShort       = errors.New("ppp: CHAP packet shorter than 4-byte header")
	errCHAPLengthMismatch = errors.New("ppp: CHAP Length field does not match buffer")
	errCHAPWrongCode      = errors.New("ppp: CHAP packet is not Response")
	errCHAPValueSizeZero  = errors.New("ppp: CHAP Value-Size is zero")
	errCHAPValueOverflow  = errors.New("ppp: CHAP Value-Size exceeds packet")
)

// cHAPResponse is a parsed CHAP Response packet (code 2). Value is a
// fresh sub-slice of the parser input: the caller may retain it past
// the read-buffer lifetime by copying or converting it.
type cHAPResponse struct {
	Identifier uint8
	Value      []byte
	Name       string
}

// parseCHAPResponse decodes a CHAP Response payload (after the 2-byte
// PPP protocol field has been stripped by ParseFrame).
//
// RFC 1994 Section 4.1 packet format:
//
//	Code (1) | Identifier (1) | Length (2) | Value-Size (1)
//	| Value (Value-Size) | Name (Length - 5 - Value-Size)
//
// RFC 1994 Section 4.1 requires Value-Size >= 1 ("The length of the
// Challenge Value depends upon the method of generation ... The Value
// field is one or more octets").
func parseCHAPResponse(buf []byte) (cHAPResponse, error) {
	if len(buf) < chapHeaderLen {
		return cHAPResponse{}, errCHAPTooShort
	}
	if buf[0] != CHAPCodeResponse {
		return cHAPResponse{}, errCHAPWrongCode
	}
	identifier := buf[1]
	length := int(binary.BigEndian.Uint16(buf[2:4]))
	if length < chapHeaderLen+1 {
		return cHAPResponse{}, errCHAPLengthMismatch
	}
	if length > len(buf) {
		return cHAPResponse{}, errCHAPLengthMismatch
	}
	if length > MaxFrameLen {
		return cHAPResponse{}, errCHAPLengthMismatch
	}
	body := buf[chapHeaderLen:length]

	valueSize := int(body[0])
	if valueSize == 0 {
		return cHAPResponse{}, errCHAPValueSizeZero
	}
	if 1+valueSize > len(body) {
		return cHAPResponse{}, errCHAPValueOverflow
	}
	value := make([]byte, valueSize)
	copy(value, body[1:1+valueSize])
	name := string(body[1+valueSize:])

	return cHAPResponse{
		Identifier: identifier,
		Value:      value,
		Name:       name,
	}, nil
}

// writeCHAPChallenge encodes a CHAP Challenge (code 1) into buf at
// offset off and returns the number of bytes written. The caller
// MUST provide room for the header and Value. A MaxFrameLen-byte
// Information field permits the largest Name; smaller buffers clamp it.
//
// Value is clamped to 255 octets (Value-Size is a single octet per
// RFC 1994 Section 4.1); Name is clamped to the smaller of the
// single-frame room and the actual buf[off:] capacity. Both clamps
// are silent and should not occur for normal callers -- the Phase 5
// caller passes a 16-byte Value and a 2-byte Name ("ze"), and the
// Phase 7 config-driven Name MUST be validated at the caller before
// this function sees it.
//
// RFC 1994 Section 4.1: Challenge shares the Response layout. The
// Identifier MUST change each time a Challenge is sent; the caller
// (runCHAPAuthPhase) owns that counter.
func writeCHAPChallenge(buf []byte, off int, identifier uint8, value, name []byte) int {
	return writeCHAPValued(buf, off, CHAPCodeChallenge, identifier, value, name)
}

func writeCHAPValued(buf []byte, off int, code, identifier uint8, value, name []byte) int {
	valueSize := min(len(value), 0xFF)
	buf[off] = code
	buf[off+1] = identifier
	// Skip Length; backfill once the body is written. Same pattern as
	// writePAPReply and WriteLCPPacket (rules/buffer-first.md).
	buf[off+4] = byte(valueSize)
	copy(buf[off+5:], value[:valueSize])
	nameOff := 5 + valueSize
	// Clamp Name to the smaller of single-frame room and actual buffer
	// room at off. MaxFrameLen bounds the Information field.
	// Buffer cap = len(buf) - off. The min() lets a
	// legitimately short buffer (misuse, or a non-standard caller that
	// writes at off != 2) clamp safely without overrunning. The max(,0)
	// guard handles buffers so small they cannot hold even the header +
	// Value: we still need a non-negative slice bound for name[:nameLen].
	frameRoom := MaxFrameLen - chapHeaderLen - 1 - valueSize
	bufRoom := len(buf) - off - chapHeaderLen - 1 - valueSize
	maxName := max(min(frameRoom, bufRoom), 0)
	nameLen := min(len(name), maxName)
	copy(buf[off+nameOff:], name[:nameLen])
	total := nameOff + nameLen
	binary.BigEndian.PutUint16(buf[off+2:off+4], uint16(total))
	return total
}

// writeCHAPSuccess encodes a CHAP Success (code 3) into buf at offset
// off and returns the number of bytes written. The caller MUST ensure
// buf[off:] has cap >= 4 + len(message).
//
// RFC 1994 Section 4.2 packet format:
//
//	Code (1) | Identifier (1) | Length (2) | Message (Length - 4)
//
// Unlike PAP Ack/Nak, CHAP Success/Failure has NO Msg-Length octet:
// the Message runs from byte 4 to Length. The encoder clamps Message
// to MaxFrameLen - 4 (CHAP header) so the declared
// Length always fits a single PPP frame.
func writeCHAPSuccess(buf []byte, off int, identifier uint8, message []byte) int {
	return writeCHAPReply(buf, off, CHAPCodeSuccess, identifier, message)
}

// writeCHAPFailure encodes a CHAP Failure (code 4). Identical shape to
// Success except for the Code byte; see RFC 1994 Section 4.2.
func writeCHAPFailure(buf []byte, off int, identifier uint8, message []byte) int {
	return writeCHAPReply(buf, off, CHAPCodeFailure, identifier, message)
}

func writeCHAPReply(buf []byte, off int, code, identifier uint8, message []byte) int {
	// Clamp Message to the smaller of single-frame room and actual
	// buffer room at off; same reasoning as writeCHAPValued's Name
	// clamp (see that function's comment), including the max(,0) guard
	// against a buffer too small to hold even the CHAP header.
	frameRoom := MaxFrameLen - chapHeaderLen
	bufRoom := len(buf) - off - chapHeaderLen
	maxMessage := max(min(frameRoom, bufRoom), 0)
	msgLen := min(len(message), maxMessage)
	buf[off] = code
	buf[off+1] = identifier
	copy(buf[off+chapHeaderLen:], message[:msgLen])
	total := chapHeaderLen + msgLen
	binary.BigEndian.PutUint16(buf[off+2:off+4], uint16(total))
	return total
}

// drawCHAPChallenge fills the first chapChallengeValueLen octets of
// dst with random bytes from crypto/rand. RFC 1994 Section 2.3: "Each
// challenge value SHOULD be unique ... SHOULD also be unpredictable."
// Unlike generateMagic, zero is a legal Challenge Value, so no retry
// loop is needed. Panics if dst is shorter than chapChallengeValueLen
// -- that is a programmer error, not a runtime failure.
func drawCHAPChallenge(dst []byte) error {
	if len(dst) < chapChallengeValueLen {
		panic("BUG: drawCHAPChallenge dst shorter than chapChallengeValueLen")
	}
	_, err := rand.Read(dst[:chapChallengeValueLen])
	return err
}

// sendCHAPChallenge writes one CHAP-MD5 Challenge into buf and onto the
// wire: a fresh Value drawn into value, the next Identifier, and the LNS
// Name. It returns the Identifier and whether the write succeeded; a
// failure has already been reported through s.fail. waitCHAPLike calls it
// for the first Challenge and for each retransmission.
//
// RFC 1994 Section 4.1: "The Identifier field MUST be changed each time a Challenge is sent."
// RFC 1994 Section 4.1: "The Challenge Value MUST be changed each time a Challenge is sent."
func (s *pppSession) sendCHAPChallenge(buf []byte, value *[chapChallengeValueLen]byte) (uint8, bool) {
	if err := drawCHAPChallenge(value[:]); err != nil {
		var tb textbuf.Buffer
		s.fail(tb.Str("chap: crypto/rand: ").Err(err).String())
		return 0, false
	}
	s.chapIdentifier++
	identifier := s.chapIdentifier
	off := WriteFrame(buf, 0, ProtoCHAP, nil)
	off += writeCHAPChallenge(buf, off, identifier, value[:], []byte(chapLNSName))
	return identifier, s.writeFrame(buf[:off])
}

// runCHAPAuthPhase drives the CHAP-MD5 three-way handshake as
// authenticator: draw a fresh 16-byte Challenge value, send Challenge
// (and a new one each restart interval while unanswered, see
// waitCHAPLike), read the peer's Response, emit EventAuthRequest, wait for the
// external handler's AuthResponse, and write Success (accept) or
// Failure (reject). Returns false if the session should tear down
// (reject, timeout, stop, wire error).
//
// Phase 7 replaces runAuthPhase's AuthMethodNone fallthrough with a
// method switch that calls this function when LCP negotiated
// Auth-Protocol = 0xC223 (CHAP) with Algorithm = 5 (MD5).
//
// RFC 1994 Section 4.1: the Identifier and the Value MUST change each
// time a Challenge is sent. sendCHAPChallenge increments
// s.chapIdentifier and draws a fresh value for every Challenge, the
// retransmissions waitCHAPLike sends included; the peer's Response MUST
// echo the newest Identifier, and value then holds the newest Value.
//
// Called from runAuthPhase when LCP negotiated Auth-Protocol = 0xC223
// (CHAP) with Algorithm = 5 (MD5); see session_run.go method switch.
// The emit/wait/timeout triplet is factored into awaitAuthDecision
// (auth.go).
func (s *pppSession) runCHAPAuthPhase() bool {
	var value [chapChallengeValueLen]byte
	var identifier uint8

	challengeBuf := getFrameBuf()
	defer putFrameBuf(challengeBuf)

	// RFC 1994 Section 4.1
	resp, ok := s.waitCHAPResponse(func() (uint8, bool) {
		var sent bool
		identifier, sent = s.sendCHAPChallenge(challengeBuf, &value)
		return identifier, sent
	})
	if !ok {
		return false
	}

	// RFC 1994 Section 4.1 Response packet: Name identifies the peer.
	// Populate both Username and PeerName so Phase 6 (MS-CHAPv2) can
	// reuse Username with a different semantic without overloading the
	// field. Challenge carries the Value *we sent*; Response carries
	// the MD5 digest the peer returned. ze never computes the digest
	// -- that happens in the l2tp-auth plugin in Phase 8.
	evt := EventAuthRequest{
		TunnelID:   s.tunnelID,
		SessionID:  s.sessionID,
		Method:     AuthMethodCHAPMD5,
		Identifier: identifier,
		Username:   resp.Name,
		Challenge:  bytes.Clone(value[:]),
		Response:   resp.Value,
		PeerName:   resp.Name,
	}
	decision, ok := s.awaitAuthDecision(evt, "chap")
	if !ok {
		return false
	}

	writeBuf := getFrameBuf()
	defer putFrameBuf(writeBuf)
	// RFC 1994 Section 4.2 makes Message display text, independent of the
	// authentication outcome. The encoder respects this bounded buffer view
	// and keeps its header while trimming only text beyond the session cap.
	replyBuf := writeBuf[:min(frameLen(int(s.transmitMRU())), len(writeBuf))]
	rOff := WriteFrame(replyBuf, 0, ProtoCHAP, nil)
	messageLen := min(len(decision.message), max(len(replyBuf)-rOff-chapHeaderLen, 0))
	msg := []byte(decision.message[:messageLen])
	if decision.accept {
		rOff += writeCHAPSuccess(replyBuf, rOff, identifier, msg)
	} else {
		rOff += writeCHAPFailure(replyBuf, rOff, identifier, msg)
	}
	if !s.writeFrame(writeBuf[:rOff]) {
		return false
	}

	if decision.accept {
		s.sendAuthEvent(eventAuthSuccess{
			TunnelID:  s.tunnelID,
			SessionID: s.sessionID,
		})
		return true
	}
	// Mirror runPAPAuthPhase reject path: emit EventSessionDown on the
	// lifecycle channel via s.fail before EventAuthFailure on the auth
	// channel, so the transport can tear the session down.
	s.closeLinkAfterRefusal(decision)
	var tb textbuf.Buffer
	s.fail(tb.Str("chap: auth rejected: ").Str(decision.message).String())
	s.sendAuthEvent(eventAuthFailure{
		TunnelID:  s.tunnelID,
		SessionID: s.sessionID,
		Reason:    decision.message,
	})
	return false
}
