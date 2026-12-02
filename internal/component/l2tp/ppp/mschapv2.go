// Design: docs/research/l2tpv2-ze-integration.md -- PPP auth-phase MS-CHAPv2 codec
// Related: auth_events.go -- EventAuthRequest emitted from runMSCHAPv2AuthPhase
// Related: chap.go -- sibling CHAP-MD5 codec sharing Auth-Protocol 0xC223 and chapIdentifier
// Related: session.go -- pppSession.chapIdentifier counter shared with CHAP-MD5
// Related: session_run.go -- frame pool (getFrameBuf/putFrameBuf) and sendAuthEvent

// Implements PPP MS-CHAPv2 (Microsoft CHAP Extensions, Version 2).
// Reference: RFC 2759 -- Microsoft PPP CHAP Extensions, Version 2
// Spec: standards/rfc/short/rfc2759.md

package ppp

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// MS-CHAPv2 packet codes. Section 4 inherits the CHAP framing from
// RFC 1994 Section 4: Challenge / Response / Success / Failure at codes
// 1/2/3/4. Code 7 (Change-Password) is out of scope for Phase 6.
const (
	MSCHAPv2CodeChallenge uint8 = 1
	MSCHAPv2CodeResponse  uint8 = 2
	MSCHAPv2CodeSuccess   uint8 = 3
	MSCHAPv2CodeFailure   uint8 = 4
)

// mschapv2HeaderLen is the fixed header: Code + Identifier + Length.
const mschapv2HeaderLen = 4

// Response Value layout per RFC 2759 Section 4 (and Section 5 for the
// Peer-Challenge / NT-Response interpretation): Peer-Challenge (16) +
// Reserved (8) + NT-Response (24) + Flags (1) = 49 octets total.
const (
	mschapv2ChallengeValueLen = 16
	mschapv2ResponseValueLen  = 49
	mschapv2PeerChallengeLen  = 16
	mschapv2ReservedLen       = 8
	mschapv2NTResponseLen     = 24
	mschapv2FlagsLen          = 1
)

// mschapv2AuthenticatorResponseLen is the length of the raw 20-octet
// Authenticator-Response returned by the auth handler (l2tp-auth plugin
// in production, test stubs in unit tests). It is hex-encoded to 40
// uppercase ASCII characters for the `S=` field of the Success Message
// per RFC 2759 Section 5.
const mschapv2AuthenticatorResponseLen = 20

// mschapv2LNSName is the Name field ze emits in outgoing Challenge
// packets until Phase 7 wires an operator-configured hostname. Matches
// the Phase 5 chapLNSName default.
//
// TODO(phase-7): source this from config (proposed: a local-name leaf
// in the l2tp YANG grouping) and thread it into pppSession via
// StartSession.
const mschapv2LNSName = "ze"

var (
	errMSCHAPv2TooShort        = errors.New("ppp: MSCHAPv2 packet shorter than 4-byte header")
	errMSCHAPv2LengthMismatch  = errors.New("ppp: MSCHAPv2 Length field does not match buffer")
	errMSCHAPv2WrongCode       = errors.New("ppp: MSCHAPv2 packet is not Response")
	errMSCHAPv2ValueSizeWrong  = errors.New("ppp: MSCHAPv2 Value-Size is not 49")
	errMSCHAPv2ReservedNonZero = errors.New("ppp: MSCHAPv2 Reserved octets are non-zero")
	errMSCHAPv2FlagsNonZero    = errors.New("ppp: MSCHAPv2 Flags octet is non-zero")
)

// mSCHAPv2Response is a parsed MS-CHAPv2 Response packet (code 2).
// PeerChallenge and NTResponse are freshly allocated copies (the
// parser does `make([]byte, N) + copy(...)`), so the caller may
// retain them past the parser-input buffer's lifetime without any
// additional copy. Reserved (8 octets) and Flags (1 octet) are
// validated as zero and dropped -- they are not exposed because the
// RFC 2759 Section 5 hash recipes do not take them as input, so
// passing them downstream would be noise.
type mSCHAPv2Response struct {
	Identifier    uint8
	PeerChallenge []byte
	NTResponse    []byte
	Name          string
}

// parseMSCHAPv2Response decodes an MS-CHAPv2 Response payload (after the
// 2-byte PPP protocol field has been stripped by ParseFrame).
//
// RFC 2759 Section 4 packet format:
//
//	Code (1) | Identifier (1) | Length (2) | Value-Size (1)
//	| Peer-Challenge (16) | Reserved (8) | NT-Response (24) | Flags (1)
//	| Name (Length - 5 - 49)
//
// RFC 2759 Section 4: Value-Size MUST be exactly 49 on Response;
// Reserved MUST be zero on transmit and MUST be rejected if non-zero on
// receive; Flags MUST be zero in this version.
func parseMSCHAPv2Response(buf []byte) (mSCHAPv2Response, error) {
	if len(buf) < mschapv2HeaderLen {
		return mSCHAPv2Response{}, errMSCHAPv2TooShort
	}
	if buf[0] != MSCHAPv2CodeResponse {
		// RFC 2759 Section 8 defines Code 7 (Change-Password) which a
		// peer MAY send after receiving Failure with E=648
		// (ERROR_PASSWD_EXPIRED). ze does not implement
		// Change-Password; such packets fall into this path and the
		// caller (runMSCHAPv2AuthPhase) fails the session. Honoring
		// Code 7 is deferred to a future spec.
		return mSCHAPv2Response{}, errMSCHAPv2WrongCode
	}
	identifier := buf[1]
	length := int(binary.BigEndian.Uint16(buf[2:4]))
	if length < mschapv2HeaderLen+1+mschapv2ResponseValueLen {
		return mSCHAPv2Response{}, errMSCHAPv2LengthMismatch
	}
	if length > len(buf) {
		return mSCHAPv2Response{}, errMSCHAPv2LengthMismatch
	}
	if length > MaxFrameLen {
		return mSCHAPv2Response{}, errMSCHAPv2LengthMismatch
	}
	body := buf[mschapv2HeaderLen:length]

	valueSize := int(body[0])
	if valueSize != mschapv2ResponseValueLen {
		return mSCHAPv2Response{}, errMSCHAPv2ValueSizeWrong
	}
	// Value field layout within body:
	//   [1 .. 1+16)                Peer-Challenge
	//   [17 .. 17+8)               Reserved (MUST be zero)
	//   [25 .. 25+24)              NT-Response
	//   [49]                       Flags (MUST be zero)
	peerChallengeOff := 1
	reservedOff := peerChallengeOff + mschapv2PeerChallengeLen
	ntResponseOff := reservedOff + mschapv2ReservedLen
	flagsOff := ntResponseOff + mschapv2NTResponseLen
	nameOff := flagsOff + mschapv2FlagsLen

	// RFC 2759 Section 4: Reserved MUST be zero. A non-zero Reserved
	// block is a protocol violation and MUST be rejected so a peer
	// that smuggles bits in the Reserved space cannot slip past.
	for i := range mschapv2ReservedLen {
		if body[reservedOff+i] != 0 {
			return mSCHAPv2Response{}, errMSCHAPv2ReservedNonZero
		}
	}
	// RFC 2759 Section 4: Flags MUST be zero in this version.
	if body[flagsOff] != 0 {
		return mSCHAPv2Response{}, errMSCHAPv2FlagsNonZero
	}

	peerChallenge := make([]byte, mschapv2PeerChallengeLen)
	copy(peerChallenge, body[peerChallengeOff:peerChallengeOff+mschapv2PeerChallengeLen])
	ntResponse := make([]byte, mschapv2NTResponseLen)
	copy(ntResponse, body[ntResponseOff:ntResponseOff+mschapv2NTResponseLen])
	name := string(body[nameOff:])

	return mSCHAPv2Response{
		Identifier:    identifier,
		PeerChallenge: peerChallenge,
		NTResponse:    ntResponse,
		Name:          name,
	}, nil
}

// writeMSCHAPv2Challenge encodes an MS-CHAPv2 Challenge (code 1) into
// buf at offset off and returns the number of bytes written. Shape
// matches WriteCHAPChallenge (shared Auth-Protocol 0xC223 framing) with
// a fixed Value-Size of 16 per RFC 2759 Section 4.
//
// The caller MUST provide room for the header and Value. A MaxFrameLen-byte
// Information field permits the largest Name; smaller buffers clamp it.
//
// RFC 2759 Section 4 reuses the RFC 1994 Section 4.1 Identifier
// discipline: the Identifier MUST change each time a Challenge is sent.
// runMSCHAPv2AuthPhase owns that counter via s.chapIdentifier (shared
// with CHAP-MD5 because LCP negotiates exactly one Auth-Protocol per
// session).
func writeMSCHAPv2Challenge(buf []byte, off int, identifier uint8, value, name []byte) int {
	return writeMSCHAPv2Valued(buf, off, MSCHAPv2CodeChallenge, identifier, value, name)
}

func writeMSCHAPv2Valued(buf []byte, off int, code, identifier uint8, value, name []byte) int {
	// Authenticator Challenge is fixed at 16 octets per RFC 2759 Section 4.
	// A caller that passes a longer value is clamped; a shorter value
	// leaves the Value tail UNDEFINED because buf comes from a sync.Pool
	// of reused MaxFrameBufLen buffers that are not zeroed on Get. The
	// Value-Size byte still reports 16 unconditionally. Production callers
	// (runMSCHAPv2AuthPhase) MUST pass exactly mschapv2ChallengeValueLen
	// bytes drawn by drawMSCHAPv2Challenge.
	valueSize := min(len(value), mschapv2ChallengeValueLen)
	buf[off] = code
	buf[off+1] = identifier
	// Skip Length; backfill once the body is written. Same pattern as
	// writeCHAPValued (rules/buffer-first.md).
	buf[off+4] = byte(mschapv2ChallengeValueLen)
	copy(buf[off+5:], value[:valueSize])
	nameOff := 5 + mschapv2ChallengeValueLen
	// Clamp Name to the smaller of single-frame room and actual buffer
	// room at off, with a max(, 0) guard for buffers too small to hold
	// the header + Value (see writeCHAPValued for the full rationale).
	frameRoom := MaxFrameLen - mschapv2HeaderLen - 1 - mschapv2ChallengeValueLen
	bufRoom := len(buf) - off - mschapv2HeaderLen - 1 - mschapv2ChallengeValueLen
	maxName := max(min(frameRoom, bufRoom), 0)
	nameLen := min(len(name), maxName)
	copy(buf[off+nameOff:], name[:nameLen])
	total := nameOff + nameLen
	binary.BigEndian.PutUint16(buf[off+2:off+4], uint16(total))
	return total
}

// writeMSCHAPv2Success encodes an MS-CHAPv2 Success (code 3) into buf at
// offset off and returns the number of bytes written. The caller MUST
// ensure buf[off:] has cap >= 4 + 45 + len(message). Panics with
// "BUG: ..." if authResponseBlob is not exactly 20 octets.
//
// RFC 2759 Section 5 packet format:
//
//	Code (1) | Identifier (1) | Length (2) | Message (Length - 4)
//
// Message layout (structured ASCII):
//
//	"S=" + 40 uppercase hex chars of authResponseBlob + " M=" + message
//
// Like CHAP-MD5 Success/Failure there is NO Msg-Length octet between
// the header and the Message: the Message runs from byte 4 to Length.
// Hex digits A-F are emitted uppercase per RFC 2759 Section 5. The
// encoder clamps the combined preface + message to MaxFrameLen -
// mschapv2HeaderLen so the declared Length always fits a single PPP
// frame.
func writeMSCHAPv2Success(buf []byte, off int, identifier uint8, authResponseBlob, message []byte) int {
	if len(authResponseBlob) != mschapv2AuthenticatorResponseLen {
		panic("BUG: WriteMSCHAPv2Success authResponseBlob length != " +
			strconv.Itoa(mschapv2AuthenticatorResponseLen))
	}
	// Preface: 'S' '=' + 40 hex + ' ' 'M' '=' = 2 + 40 + 3 = 45 bytes.
	const (
		prefaceLen = 2 + 2*mschapv2AuthenticatorResponseLen + 3
		hexdigits  = "0123456789ABCDEF"
	)

	frameRoom := MaxFrameLen - mschapv2HeaderLen
	bufRoom := len(buf) - off - mschapv2HeaderLen
	maxMessage := max(min(frameRoom, bufRoom), 0)

	buf[off] = MSCHAPv2CodeSuccess
	buf[off+1] = identifier

	// Stage the preface in a fixed-size stack array so clamping at the
	// frame boundary is a single bounded copy with no allocation.
	var preface [prefaceLen]byte
	preface[0] = 'S'
	preface[1] = '='
	for i, b := range authResponseBlob {
		preface[2+2*i] = hexdigits[b>>4]
		preface[2+2*i+1] = hexdigits[b&0x0F]
	}
	preface[2+2*mschapv2AuthenticatorResponseLen] = ' '
	preface[2+2*mschapv2AuthenticatorResponseLen+1] = 'M'
	preface[2+2*mschapv2AuthenticatorResponseLen+2] = '='

	msgStart := off + mschapv2HeaderLen
	prefaceWrite := min(prefaceLen, maxMessage)
	copy(buf[msgStart:], preface[:prefaceWrite])
	msgRoom := max(maxMessage-prefaceWrite, 0)
	msgLen := min(len(message), msgRoom)
	copy(buf[msgStart+prefaceWrite:], message[:msgLen])

	total := mschapv2HeaderLen + prefaceWrite + msgLen
	binary.BigEndian.PutUint16(buf[off+2:off+4], uint16(total))
	return total
}

// writeMSCHAPv2Failure encodes an MS-CHAPv2 Failure (code 4). The
// Message is written verbatim. RFC 2759 Section 5 specifies a
// structured format `E=<code> R=<retry> C=<32-hex> V=<ver> M=<text>` --
// the auth handler is responsible for assembling that string. ze's
// encoder does not interpret the error code.
func writeMSCHAPv2Failure(buf []byte, off int, identifier uint8, message []byte) int {
	return writeMSCHAPv2Reply(buf, off, MSCHAPv2CodeFailure, identifier, message)
}

func writeMSCHAPv2Reply(buf []byte, off int, code, identifier uint8, message []byte) int {
	// Clamp Message to the smaller of single-frame room and actual
	// buffer room at off. Same pattern as writeCHAPReply.
	frameRoom := MaxFrameLen - mschapv2HeaderLen
	bufRoom := len(buf) - off - mschapv2HeaderLen
	maxMessage := max(min(frameRoom, bufRoom), 0)
	msgLen := min(len(message), maxMessage)
	buf[off] = code
	buf[off+1] = identifier
	copy(buf[off+mschapv2HeaderLen:], message[:msgLen])
	total := mschapv2HeaderLen + msgLen
	binary.BigEndian.PutUint16(buf[off+2:off+4], uint16(total))
	return total
}

// drawMSCHAPv2Challenge fills the first mschapv2ChallengeValueLen
// octets of dst with random bytes from crypto/rand. RFC 2759 Section 4:
// the Authenticator Challenge MUST be a 16-octet random value drawn
// from a cryptographic source. Panics with "BUG: ..." if dst is shorter
// than mschapv2ChallengeValueLen -- that is a programmer error, not a
// runtime failure.
func drawMSCHAPv2Challenge(dst []byte) error {
	if len(dst) < mschapv2ChallengeValueLen {
		panic("BUG: drawMSCHAPv2Challenge dst shorter than mschapv2ChallengeValueLen")
	}
	_, err := rand.Read(dst[:mschapv2ChallengeValueLen])
	return err
}

// sendMSCHAPv2Challenge writes one MS-CHAPv2 Challenge into buf and onto
// the wire: a fresh Authenticator Challenge drawn into value, the next
// Identifier, and the LNS Name. It returns the Identifier and whether the
// write succeeded; a failure has already been reported through s.fail.
// waitCHAPLike calls it for the first Challenge and for each
// retransmission.
//
// RFC 1994 Section 4.1: "The Identifier field MUST be changed each time a Challenge is sent."
// RFC 1994 Section 4.1: "The Challenge Value MUST be changed each time a Challenge is sent."
func (s *pppSession) sendMSCHAPv2Challenge(buf []byte, value *[mschapv2ChallengeValueLen]byte) (uint8, bool) {
	if err := drawMSCHAPv2Challenge(value[:]); err != nil {
		var tb textbuf.Buffer
		s.fail(tb.Str("chap-v2: crypto/rand: ").Err(err).String())
		return 0, false
	}
	s.chapIdentifier++
	identifier := s.chapIdentifier
	off := WriteFrame(buf, 0, ProtoCHAP, nil)
	off += writeMSCHAPv2Challenge(buf, off, identifier, value[:], []byte(mschapv2LNSName))
	return identifier, s.writeFrame(buf[:off])
}

// runMSCHAPv2AuthPhase drives the MS-CHAPv2 mutual authentication as
// authenticator: draw a fresh 16-byte Authenticator Challenge, send
// Challenge (and a new one each restart interval while unanswered, see
// waitCHAPLike), read the peer's Response, validate Value-Size (49) and
// zero-Reserved / zero-Flags, emit EventAuthRequest, wait for the
// external handler's AuthResponse carrying the 20-byte
// Authenticator-Response, and write Success (accept) or Failure
// (reject). Returns false if the session should tear down (reject,
// timeout, stop, wire error).
//
// The EventAuthRequest payload carries the 40-byte hash inputs the
// external handler needs to recompute GenerateAuthenticatorResponse:
// Challenge = the Authenticator Challenge ze sent; Response =
// Peer-Challenge (16) || NT-Response (24). Reserved and Flags are
// validated and dropped (RFC 2759 Section 5 hash recipes do not take
// them).
//
// Called from runAuthPhase when LCP negotiated Auth-Protocol = 0xC223
// with Algorithm = 0x81 (MS-CHAPv2); see session_run.go method switch.
// The emit/wait/timeout triplet is factored into awaitAuthDecision
// (auth.go).
//
// RFC 2759 Section 4 inherits RFC 1994 Section 4.1's Identifier
// discipline: the Identifier MUST change each time a Challenge is sent.
// Like CHAP-MD5, an unanswered Challenge is followed by a new one every
// restart interval until a Response or the retry counter (waitCHAPLike).
// sendMSCHAPv2Challenge increments s.chapIdentifier and draws a fresh
// value for every Challenge, the retransmissions waitCHAPLike sends
// included; the peer's Response MUST echo the newest Identifier, and
// value then holds the newest Value. The counter is shared with CHAP-MD5
// because LCP negotiates exactly one Auth-Protocol method per session.
func (s *pppSession) runMSCHAPv2AuthPhase() bool {
	var value [mschapv2ChallengeValueLen]byte
	var identifier uint8

	challengeBuf := getFrameBuf()
	defer putFrameBuf(challengeBuf)

	// RFC 2759 Section 4 (via RFC 1994 §4.1): Response Identifier MUST
	// match the outstanding Challenge Identifier. AC-16: mismatched
	// Identifiers are silently discarded (handled in waitMSCHAPv2Response).
	// Structural parse errors (Reserved/Flags non-zero, wrong 49-byte
	// length) remain hard fails.
	resp, ok := s.waitMSCHAPv2Response(func() (uint8, bool) {
		var sent bool
		identifier, sent = s.sendMSCHAPv2Challenge(challengeBuf, &value)
		return identifier, sent
	})
	if !ok {
		return false
	}

	// Event payload: Challenge = the Authenticator Challenge we sent
	// (16 bytes, bytes.Clone so the caller may retain it past the read
	// buffer's lifetime); Response = Peer-Challenge || NT-Response
	// (40 bytes). Both are the full input set GenerateAuthenticatorResponse
	// needs alongside Username (= Name).
	responsePayload := make([]byte, mschapv2PeerChallengeLen+mschapv2NTResponseLen)
	copy(responsePayload, resp.PeerChallenge)
	copy(responsePayload[mschapv2PeerChallengeLen:], resp.NTResponse)

	evt := EventAuthRequest{
		TunnelID:   s.tunnelID,
		SessionID:  s.sessionID,
		Method:     AuthMethodMSCHAPv2,
		Identifier: identifier,
		Username:   resp.Name,
		Challenge:  bytes.Clone(value[:]),
		Response:   responsePayload,
		PeerName:   resp.Name,
	}
	decision, ok := s.awaitAuthDecision(evt, "chap-v2")
	if !ok {
		return false
	}

	// Validate the plugin-supplied blob BEFORE acquiring the frame
	// buffer, so the rare bad-plugin path does not allocate work it
	// never uses.
	//
	// RFC 2759 Section 5: Success carries the 20-octet
	// Authenticator-Response which the peer verifies for mutual
	// authentication. The auth handler (l2tp-auth plugin in Phase 8)
	// computes it via GenerateAuthenticatorResponse and returns the
	// raw 20 bytes via decision.authResponseBlob; ze hex-encodes and
	// formats. A blob of any other length is a plugin protocol
	// violation -- fail the session cleanly rather than panic, because
	// the auth handler runs in an external process and the PPP
	// goroutine is not recovered at any higher level. A panic here
	// would crash the whole daemon for one misbehaving plugin.
	// WriteMSCHAPv2Success still panics on wrong-length blobs from
	// DIRECT callers (programmer error).
	if decision.accept && len(decision.authResponseBlob) != mschapv2AuthenticatorResponseLen {
		var bFail textbuf.Buffer
		s.fail(bFail.Reset().Str("chap-v2: auth handler returned authResponseBlob length ").Int(int64(len(decision.authResponseBlob))).Str(", want ").Int(int64(mschapv2AuthenticatorResponseLen)).String())
		s.sendAuthEvent(eventAuthFailure{
			TunnelID:  s.tunnelID,
			SessionID: s.sessionID,
			Reason:    "auth handler returned wrong authResponseBlob length",
		})
		return false
	}

	writeBuf := getFrameBuf()
	defer putFrameBuf(writeBuf)
	replyBuf := writeBuf[:min(frameLen(int(s.transmitMRU())), len(writeBuf))]
	rOff := WriteFrame(replyBuf, 0, ProtoCHAP, nil)
	message := decision.message
	if decision.accept {
		// Keep the complete S=<40 hex> M= preface. Only its following
		// human-readable text consumes the remaining space.
		const prefaceLen = 2 + 2*mschapv2AuthenticatorResponseLen + 3
		if len(replyBuf)-rOff < mschapv2HeaderLen+prefaceLen {
			const reason = "chap-v2: authenticator response does not fit the transmit MRU"
			s.fail(reason)
			s.sendAuthEvent(eventAuthFailure{TunnelID: s.tunnelID, SessionID: s.sessionID, Reason: reason})
			return false
		}
		messageLen := min(len(message), max(len(replyBuf)-rOff-mschapv2HeaderLen-prefaceLen, 0))
		message = message[:messageLen]
	} else {
		// RFC 2759 Section 6 makes the error fields protocol-significant.
		// Only M= display text can be shortened; never cut C= or the other
		// structured fields to make an invalid failure fit a small link.
		if decision.displayText {
			message = mschapv2RefusalMessage(value[:], message)
		}
		var fits bool
		message, fits = fitMSCHAPv2FailureMessage(message, len(replyBuf)-rOff-mschapv2HeaderLen)
		if !fits {
			const reason = "chap-v2: auth failure fields exceed the transmit MRU"
			s.fail(reason)
			s.sendAuthEvent(eventAuthFailure{TunnelID: s.tunnelID, SessionID: s.sessionID, Reason: reason})
			return false
		}
	}
	msg := []byte(message)
	if decision.accept {
		rOff += writeMSCHAPv2Success(replyBuf, rOff, identifier,
			decision.authResponseBlob, msg)
	} else {
		rOff += writeMSCHAPv2Failure(replyBuf, rOff, identifier, msg)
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
	// Mirror runCHAPAuthPhase reject path: emit EventSessionDown on
	// the lifecycle channel via s.fail before EventAuthFailure on the
	// auth channel, so the transport can tear the session down.
	s.closeLinkAfterRefusal(decision)
	var tb textbuf.Buffer
	s.fail(tb.Str("chap-v2: auth rejected: ").Str(decision.message).String())
	s.sendAuthEvent(eventAuthFailure{
		TunnelID:  s.tunnelID,
		SessionID: s.sessionID,
		Reason:    decision.message,
	})
	return false
}

// mschapv2ErrorAuthenticationFailure is the RFC 2759 Section 6 error code a
// refusal Ze writes itself carries: 691 ERROR_AUTHENTICATION_FAILURE.
const mschapv2ErrorAuthenticationFailure = 691

// mschapv2PasswordChangeVersion is the V= field. RFC 2759 Section 6: "For
// MS-CHAP-V2, this value SHOULD always be 3."
const mschapv2PasswordChangeVersion = 3

// mschapv2RefusalMessage formats display text Ze wrote itself (a realm relay
// refusing a subscriber, Driver.RefuseAuth) as the Message field of an
// MS-CHAPv2 Failure. A free-text Failure is not one a peer can parse, and,
// with no M= field, fitMSCHAPv2FailureMessage cannot shorten it, so a long
// one never reaches the wire.
//
// RFC 2759 Section 6: "There is, however, formatted text stored in the
// Message field which, contrary to the standard CHAP rules, does affect the
// operation of the protocol."
//
//	"E=eeeeeeeeee R=r C=cccccccccccccccccccccccccccccccc V=vvvvvvvvvv M=<msg>"
//
// R is 0: Ze offers no retry, because the refusal closes the link (RFC 1661
// Section 3.5). C is the Authenticator Challenge this exchange sent, in the
// upper case hexadecimal Section 5 writes. RFC 2759 Section 6: "This field
// MUST be exactly 32 octets long and MUST be present." challenge is
// mschapv2ChallengeValueLen (16) octets, so its hexadecimal form is 32.
func mschapv2RefusalMessage(challenge []byte, text string) string {
	if len(challenge) != mschapv2ChallengeValueLen {
		panic("BUG: mschapv2RefusalMessage: challenge is not the 16-octet Authenticator Challenge")
	}
	var tb textbuf.Buffer
	tb.Str("E=").Int(mschapv2ErrorAuthenticationFailure).Str(" R=0 C=")
	tb.Str(strings.ToUpper(hex.EncodeToString(challenge)))
	tb.Str(" V=").Int(mschapv2PasswordChangeVersion).Str(" M=").Str(text)
	return tb.String()
}

// fitMSCHAPv2FailureMessage preserves every fitting handler message. For an
// oversized structured failure, the full E=/R=/C=/V=/M= preface MUST fit and
// only M='s display text can be cut. The caller MUST refuse an unfit preface.
func fitMSCHAPv2FailureMessage(message string, limit int) (string, bool) {
	if len(message) <= limit {
		return message, true
	}
	optional := strings.Index(message, " M=")
	if optional < 0 || optional+3 > limit {
		return "", false
	}
	return message[:limit], true
}
