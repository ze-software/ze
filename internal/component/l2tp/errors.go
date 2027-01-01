// Design: docs/architecture/wire/l2tp.md — L2TP wire error taxonomy
// RFC: standards/rfc/short/rfc2661.md — RFC 2661 Sections 3.1, 4.4.3, 5.3
// Related: header.go — header parser that returns these errors
// Related: avp.go — AVP iterator that returns these errors
// Related: hidden.go — hidden AVP decryption errors

package l2tp

import "errors"

// ErrShortBuffer reports that the input slice does not contain enough
// bytes to parse the requested field.
var ErrShortBuffer = errors.New("l2tp: short buffer")

// ErrUnsupportedVersion reports that the L2TP header carries a version
// other than 2. L2F (Ver=1) is silently discarded by the reactor; L2TPv3
// (Ver=3) is rejected with StopCCN Result Code 5 by the tunnel state
// machine. This phase only reports the condition.
var ErrUnsupportedVersion = errors.New("l2tp: unsupported header version")

// ErrMalformedControl reports that a control message does not carry L=1
// and S=1 as required by RFC 2661 Section 3.1.
var ErrMalformedControl = errors.New("l2tp: malformed control header")

// ErrInvalidAVPLen reports that an AVP's Length field is out of range
// (below 6 or extends past the enclosing payload).
var ErrInvalidAVPLen = errors.New("l2tp: invalid AVP length")

// ErrHiddenLenMismatch reports that decrypting a hidden AVP produced an
// Original Length field that exceeds the ciphertext. Typically caused
// by a wrong shared secret or wrong Random Vector.
var ErrHiddenLenMismatch = errors.New("l2tp: hidden AVP length mismatch")

// sccrqRejection is an SCCRQ ze REFUSES and answers, rather than drops in
// silence. RFC 2661 Section 7.1 gives one treatment to the three shapes it
// names: "Examples of a malformed control message include one that has an
// invalid value in its header, contains an AVP that is formatted incorrectly
// or whose value is out of range, or a message that is missing a required
// AVP", and "Receipt of an invalid or unrecoverable malformed control message
// should be logged appropriately and the control connection cleared to ensure
// recovery to a known state." Section 7.2.1 spells the clearing for an SCCRQ
// that arrives in idle: "Receive SCCRQ, not acceptable | Send StopCCN, Clean
// up | idle".
//
// The reason sits in the error rather than at the reactor because the parser
// is what knows which AVP was wrong. Detail travels twice: onto the wire as
// the StopCCN Result Code AVP's Error Message field (RFC 2661 Section 4.4.2,
// "an arbitrary string providing further (human readable) text associated
// with the condition"), and into ze's own log line. It is read by the
// operator of an unauthenticated peer, so it names the AVP that is wrong and
// nothing about ze.
//
// The values below are the whole set the reactor answers; every other parse
// failure stays a silent drop. Each is a package var rather than a value
// built at the return, so a flood of malformed SCCRQs allocates nothing.
type sccrqRejection struct {
	// Detail names the AVP that is wrong, for the peer.
	Detail string
	// ErrorCode is the General Error Code the StopCCN carries beside Result Code
	// 2 (RFC 2661 Section 4.4.2). It is a field rather than one constant at
	// the emitter because the code the RFC gives depends on WHY ze refused:
	// Section 4.4.2 reserves code 8 for "Session or tunnel was shutdown due
	// to receipt of an unknown AVP with the M-bit set", and a refusal that
	// sent 3 for that would name the wrong fault on the wire. Every value is
	// written out below; only errChallengeWithoutSecret leaves the zero value, "No general
	// error", which would contradict Result Code 2 beside it.
	ErrorCode uint16
	// Result is the Result Code the StopCCN carries. It is a field for the
	// same reason ErrorCode is: RFC 2661 Section 4.4.2 reserves 2 for "General
	// error--Error Code indicates the problem" and 5 for "The protocol version
	// of the requester is not supported", and a refusal that sent 2 for an
	// unsupported version would make the peer read the Error Code as a fault
	// rather than as the version ze speaks. Every value is written out below.
	Result uint16
	// PeerTunnelID is the tunnel ID the peer assigned, which the header of the answer
	// carries, or 0 when the SCCRQ gave none that Ze could read.
	PeerTunnelID uint16
	// Log is the message of the Info line ze writes when it answers. It is a
	// field rather than one sentence at the emitter because a zero Assigned
	// Tunnel ID has been logged by name since ze first answered one, and that
	// sentence is what an operator greps for. Its two values are below.
	Log string
}

func (e *sccrqRejection) Error() string { return "l2tp: " + e.Detail }

// The two Info messages a refused SCCRQ produces. The Result Code, the Error
// Code and the Detail ride beside them as attributes.
const (
	logMalformedSCCRQ    = "l2tp: malformed SCCRQ answered with StopCCN"
	logZeroTunnelIDSCCRQ = "l2tp: zero Assigned Tunnel ID SCCRQ answered with StopCCN"
	logNoSecretSCCRQ     = "l2tp: SCCRQ Challenge AVP present but shared-secret is unset; answered with StopCCN"
	logBadVersionSCCRQ   = "l2tp: unsupported Protocol Version SCCRQ answered with StopCCN"
)

// The SCCRQ rejections, in the order RFC 2661 Section 6.1 lists the AVPs:
// "The following AVPs MUST be present in the SCCRQ: Message Type AVP,
// Protocol Version, Host Name, Framing Capabilities, Assigned Tunnel ID."
// Each AVP earns a rejection for being absent and one for carrying a value ze
// cannot read, because Section 7.1 treats the two alike.
//
// An M-bit test does not sort them. Section 7.1 says a malformed AVP whose
// M-bit is clear "should be ignored ... and the message accepted", and an
// ignored mandatory AVP is an absent one, which lands on the same rejection.
var (
	errSCCRQNoMessageType         = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ missing Message Type AVP"}
	errSCCRQMessageTypeNotFirst   = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ Message Type AVP must be the first AVP"}
	errSCCRQMessageTypeLength     = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ Message Type AVP must be 2 octets"}
	errSCCRQNoProtocolVersion     = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ missing Protocol Version AVP"}
	errSCCRQProtocolVersionLength = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ Protocol Version AVP must be 2 octets"}
	errSCCRQNoHostName            = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ missing Host Name AVP"}
	errSCCRQHostNameEmpty         = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ Host Name AVP must carry at least one octet"}
	errSCCRQNoFramingCapabilities = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ missing Framing Capabilities AVP"}
	errSCCRQFramingLength         = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ Framing Capabilities AVP must be 4 octets"}
	errSCCRQNoAssignedTunnelID    = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ missing Assigned Tunnel ID AVP"}
	errSCCRQAssignedTunnelIDLen   = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ Assigned Tunnel ID AVP must be 2 octets"}
)

// errChallengeWithoutSecret refuses an SCCRQ that asks Ze to authenticate itself when
// Ze has no secret. It fails no field, so the Error Code is 0, "No general error"
// (RFC 2661 Section 4.4.2), and Result Code 4 gives the reason.
var errChallengeWithoutSecret = &sccrqRejection{Result: resultNotAuthorized, Log: logNoSecretSCCRQ, Detail: "this end has no shared secret to answer the Challenge AVP"}

// errSCCRQHiddenNotRevealed reports a mandatory AVP still hidden when
// parseSCCRQ meets it: revealHiddenAVPs could not reveal it (no shared secret,
// no Random Vector before it, or a malformed hidden value) and logged why.
// RFC 2661 Section 7.1: "Thus, if a malformed AVP is received with the M-bit
// set, the session or tunnel should be terminated with a proper Result or
// Error Code sent." Error Code 3 is the one the other malformed SCCRQ AVPs
// carry; the Detail names no reason, because the reason is about ze's
// configuration and the peer is unauthenticated.
var errSCCRQHiddenNotRevealed = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logMalformedSCCRQ, Detail: "SCCRQ hidden mandatory AVP could not be revealed"}

// errSCCRQProtocolVersionUnsupported reports a Protocol Version AVP that is
// readable and names a version ze does not speak. RFC 2661 Section 4.4.3 fixes
// the pair: "The Ver field is a 1 octet unsigned integer containing the value
// 1. Rev field is a 1 octet unsigned integer containing 0."
//
// It is the one rejection that does NOT carry Result Code 2, because Section
// 4.4.2 reserves a code for exactly this refusal: "5 - The protocol version of
// the requester is not supported / Error Code indicates highest version
// supported". So the Error Code field carries the version ze speaks rather
// than a fault, and the peer can retry at a version that would work.
//
// It sits here, with the parser's other rejections, rather than in the tunnel
// state machine, because the answer is owed BEFORE a tunnel exists: the
// reactor emits it above tunnelsMu, so an unauthenticated peer announcing any
// version it likes allocates no tunnel entry and consumes no local Tunnel ID.
var errSCCRQProtocolVersionUnsupported = &sccrqRejection{
	Result:    resultVersionUnsupported,
	ErrorCode: protocolVersionSupported,
	Log:       logBadVersionSCCRQ,
	Detail:    "SCCRQ Protocol Version must be 1, revision 0",
}

// errZeroAssignedTunnelID reports an Assigned Tunnel ID AVP that carries
// the value 0. RFC 2661 Section 4.4.3: "The Assigned Tunnel ID is a 2
// octet non-zero unsigned integer", and Section 5.3: "The value of 0 for
// Session ID and Tunnel ID is special and MUST NOT be used as an Assigned
// Session ID or Assigned Tunnel ID."
//
// It is one of the rejections above: a value out of range, which Section 7.1
// names in the same sentence as an absent AVP.
var errZeroAssignedTunnelID = &sccrqRejection{Result: resultProtocolError, ErrorCode: errorValueOutOfRange, Log: logZeroTunnelIDSCCRQ, Detail: "SCCRQ Assigned Tunnel ID AVP must be non-zero"}

// detailNoMessageType is the Error Message a StopCCN carries when a control
// message body does not open with a well-formed Message Type AVP. RFC 2661
// Section 4.4.1: "The Message Type AVP MUST be the first AVP in a message,
// immediately following the control message header." It is the Section 7.1
// shape "a message that is missing a required AVP", and it covers both ways
// the body can fail to carry one: a first AVP that is some other attribute,
// and a body too short to hold the AVP at all.
const detailNoMessageType = "control message does not begin with a well-formed Message Type AVP"

// detailUnknownMessageType is the Error Message of the StopCCN that clears a
// tunnel on a Message Type ze does not implement, sent with the M-bit set.
const detailUnknownMessageType = "control message carries an unknown Message Type with the M-bit set"

// The two rejections an AVP earns for its HEADER rather than for its value,
// and the only two that carry a General Error Code other than 3.
//
// RFC 2661 Section 4.2: "Receipt of an unknown AVP that has the M-bit set is
// catastrophic to the session or tunnel it is associated with", and Section
// 4.4.2 gives the code that says so: "8 - Session or tunnel was shutdown due
// to receipt of an unknown AVP with the M-bit set (see section 4.2)."
//
// Until 2026-09-20 both returned a plain error, so the reactor logged the
// datagram and dropped it: the peer saw nothing, retransmitted its SCCRQ, and
// learned why only when it gave up.
var (
	errSCCRQUnknownMandatoryVendorAVP = &sccrqRejection{
		Result:    resultProtocolError,
		ErrorCode: errorUnknownMandatoryAVP,
		Log:       logMalformedSCCRQ,
		Detail:    "SCCRQ carries a vendor-specific AVP with the M-bit set that ze does not recognize",
	}
	// errUnrecognizedMandatoryAVP is the cause parseHello wraps when a HELLO
	// carries an unrecognized AVP with the M bit set, so handleHello can pick
	// Error Code 8 over the malformed-body Error Code 3.
	errUnrecognizedMandatoryAVP = errors.New("l2tp: unrecognized AVP with the M-bit set")
	// The same refusal for an IETF AVP (Vendor ID 0) whose Attribute Type the
	// RFC 2661 catalog does not define: AVPIterator.Next flags it
	// FlagUnrecognized, and Error Code 8 names the cause.
	errSCCRQUnknownMandatoryAVP = &sccrqRejection{
		Result:    resultProtocolError,
		ErrorCode: errorUnknownMandatoryAVP,
		Log:       logMalformedSCCRQ,
		Detail:    "SCCRQ carries an IETF AVP with the M-bit set whose attribute type ze does not recognize",
	}
	// A reserved bit that is not zero is "an invalid value in its header" in
	// the words of Section 7.1, and Error Code 3 is the one whose sentence
	// names it: "One of the field values was out of range or reserved field
	// was non-zero".
	errSCCRQMandatoryReservedBits = &sccrqRejection{
		Result:    resultProtocolError,
		ErrorCode: errorValueOutOfRange,
		Log:       logMalformedSCCRQ,
		Detail:    "SCCRQ carries an AVP with the M-bit set whose reserved bits are not zero",
	}
)
