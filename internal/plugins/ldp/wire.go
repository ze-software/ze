// Design: docs/architecture/ldp/mpls-ldp.md -- LDP wire codec
// Related: session.go -- decodes these messages in the read loop
// Related: register.go -- discovery encodes/decodes Hello via this codec
//
// LDP message encoding/decoding per RFC 5036. LDP uses TLV-based messages
// over TCP (sessions) and UDP (discovery). All multi-byte fields are
// big-endian.
//
// Message format: LDP Header (10 bytes) + Message (variable).
// LDP Header: Version (2) + PDU Length (2) + LSR ID (4) + Label Space (2).
// Message: Type (2) + Length (2) + Message ID (4) + [Mandatory TLVs] + [Optional TLVs].
package ldp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
)

// RFC 5036 Section 3.5: LDP PDU header.
const (
	ldpVersion     = 1
	ldpHeaderLen   = 10
	ldpMsgHdrLen   = 8
	ldpTLVHdrLen   = 4
	ldpHelloPort   = 646
	ldpSessionPort = 646
)

// RFC 5036 Section 3.5.1: Message types.
const (
	MsgTypeNotification    uint16 = 0x0001
	MsgTypeHello           uint16 = 0x0100
	MsgTypeInitialize      uint16 = 0x0200
	MsgTypeKeepAlive       uint16 = 0x0201
	MsgTypeAddress         uint16 = 0x0300
	MsgTypeAddressWithdraw uint16 = 0x0301
	MsgTypeLabelMapping    uint16 = 0x0400
	MsgTypeLabelRequest    uint16 = 0x0401
	MsgTypeLabelWithdraw   uint16 = 0x0402
	MsgTypeLabelRelease    uint16 = 0x0403
	MsgTypeLabelAbortReq   uint16 = 0x0404
)

// RFC 5036 Section 3.4.1: TLV types.
const (
	TLVTypeFEC             uint16 = 0x0100
	TLVTypeAddressList     uint16 = 0x0101
	TLVTypeHopCount        uint16 = 0x0103
	TLVTypePathVector      uint16 = 0x0104
	TLVTypeGenericLabel    uint16 = 0x0200
	TLVTypeATMLabel        uint16 = 0x0201
	TLVTypeFRLabel         uint16 = 0x0202
	TLVTypeStatus          uint16 = 0x0300
	TLVTypeExtStatus       uint16 = 0x0301
	TLVTypeReturnedPDU     uint16 = 0x0302
	TLVTypeReturnedMsg     uint16 = 0x0303
	TLVTypeCommonHello     uint16 = 0x0400
	TLVTypeIPv4Transport   uint16 = 0x0401
	TLVTypeConfigSeqNo     uint16 = 0x0402
	TLVTypeIPv6Transport   uint16 = 0x0403
	TLVTypeCommonSession   uint16 = 0x0500
	TLVTypeATMSessionParam uint16 = 0x0501
	TLVTypeFRSessionParam  uint16 = 0x0502
)

// RFC 5036 Section 3.4.1: FEC element types.
const (
	FECWildcard uint8 = 0x01
	FECPrefix   uint8 = 0x02
)

// RFC 5036 Section 3.4.1: Address family numbers.
const (
	AFIIPv4 uint16 = 1
	AFIIPv6 uint16 = 2
)

// RFC 3032 Section 2.1: 20-bit label field.
const (
	MaxLabel      = 1048575
	MaxLabelStack = 16

	ImplicitNull uint32 = 3
	ExplicitNull uint32 = 0
)

var (
	errShortPDU     = errors.New("ldp: PDU too short")
	errBadVersion   = errors.New("ldp: unsupported version")
	errShortMessage = errors.New("ldp: message too short")
	errShortTLV     = errors.New("ldp: TLV too short")
	// errMissingStatusTLV is a Notification with no Status TLV (RFC 5036 Section 3.5.1).
	errMissingStatusTLV = errors.New("ldp: notification carries no status TLV")
	// errMalformedTLVValue is a TLV whose value ze reads and cannot decode (RFC
	// 5036 Section 3.5.1.2.2). Session.refuseMalformedTLV answers it.
	errMalformedTLVValue = errors.New("ldp: malformed TLV value")
	// errMissingParameter is a message without a parameter it must carry (RFC
	// 5036 Section 3.5.1.2.1). Session.ignoreUnknownTLV answers it.
	errMissingParameter = errors.New("ldp: mandatory parameter missing")
)

// PDUHeader is the LDP PDU header (RFC 5036 Section 3.5).
type PDUHeader struct {
	Version    uint16
	PDULength  uint16
	LSRID      [4]byte
	LabelSpace uint16
}

// encodePDUHeader writes a PDU header to buf. Returns bytes written.
func encodePDUHeader(buf []byte, h PDUHeader) int {
	binary.BigEndian.PutUint16(buf[0:2], h.Version)
	binary.BigEndian.PutUint16(buf[2:4], h.PDULength)
	copy(buf[4:8], h.LSRID[:])
	binary.BigEndian.PutUint16(buf[8:10], h.LabelSpace)
	return ldpHeaderLen
}

// decodePDUHeader reads a PDU header from buf.
func decodePDUHeader(buf []byte) (PDUHeader, error) {
	if len(buf) < ldpHeaderLen {
		return PDUHeader{}, errShortPDU
	}
	h := PDUHeader{
		Version:    binary.BigEndian.Uint16(buf[0:2]),
		PDULength:  binary.BigEndian.Uint16(buf[2:4]),
		LabelSpace: binary.BigEndian.Uint16(buf[8:10]),
	}
	copy(h.LSRID[:], buf[4:8])
	if h.Version != ldpVersion {
		return PDUHeader{}, fmt.Errorf("%w: got %d", errBadVersion, h.Version)
	}
	return h, nil
}

// MessageHeader is the common message header (RFC 5036 Section 3.5.1).
type MessageHeader struct {
	Type      uint16
	Length    uint16
	MessageID uint32
}

// encodeMessageHeader writes a message header to buf. Returns bytes written.
func encodeMessageHeader(buf []byte, h MessageHeader) int {
	binary.BigEndian.PutUint16(buf[0:2], h.Type)
	binary.BigEndian.PutUint16(buf[2:4], h.Length)
	binary.BigEndian.PutUint32(buf[4:8], h.MessageID)
	return ldpMsgHdrLen
}

// decodeMessageHeader reads a message header from buf.
func decodeMessageHeader(buf []byte) (MessageHeader, error) {
	if len(buf) < ldpMsgHdrLen {
		return MessageHeader{}, errShortMessage
	}
	return MessageHeader{
		Type:      binary.BigEndian.Uint16(buf[0:2]),
		Length:    binary.BigEndian.Uint16(buf[2:4]),
		MessageID: binary.BigEndian.Uint32(buf[4:8]),
	}, nil
}

// TLV is a generic Type-Length-Value container.
type TLV struct {
	Type   uint16
	Length uint16
	Value  []byte
	// IgnoreIfUnknown is the U bit of RFC 5036 Section 3.3, set by the sender on
	// a TLV a receiver that does not know it is to skip. DecodeTLV strips it, and
	// the F bit, out of Type; EncodeTLV writes Type as given.
	IgnoreIfUnknown bool
}

// The TLV type field, RFC 5036 Section 3.3: the U bit, the F bit, and a 14-bit
// type.
//
//	 0                   1
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|U|F|        Type               |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
const (
	tlvUnknownBit uint16 = 0x8000
	tlvTypeMask   uint16 = 0x3FFF
)

// unknownTLVError reports a TLV type ze does not know whose U bit is clear, which
// RFC 5036 Section 3.3 forbids skipping. Type is the 14-bit type.
type unknownTLVError struct {
	Type uint16
}

func (e *unknownTLVError) Error() string {
	return fmt.Sprintf("ldp: unknown TLV type %#04x with the U bit clear", e.Type)
}

// skipTLV decides what a session message decoder does with a TLV it reads
// nothing from. RFC 5036 Section 3.3: "Upon receipt of an unknown TLV, if U is
// clear (=0), a notification MUST be returned to the message originator and the
// entire message MUST be ignored; if U is set (=1), the unknown TLV MUST be
// silently ignored and the rest of the message processed as if the unknown TLV
// did not exist." A type the RFC registers is never unknown, so an optional
// parameter ze does not act on is skipped whatever its U bit says.
func skipTLV(t TLV) error {
	if t.IgnoreIfUnknown {
		return nil
	}
	if knownTLVType(t.Type) {
		return nil
	}
	return &unknownTLVError{Type: t.Type}
}

// knownTLVType reports whether typ is a TLV type RFC 5036 Section 3.4 registers.
func knownTLVType(typ uint16) bool {
	switch typ {
	case TLVTypeFEC, TLVTypeAddressList, TLVTypeHopCount, TLVTypePathVector,
		TLVTypeGenericLabel, TLVTypeATMLabel, TLVTypeFRLabel, TLVTypeStatus,
		TLVTypeExtStatus, TLVTypeReturnedPDU, TLVTypeReturnedMsg, TLVTypeCommonHello,
		TLVTypeIPv4Transport, TLVTypeConfigSeqNo, TLVTypeIPv6Transport,
		TLVTypeCommonSession, TLVTypeATMSessionParam, TLVTypeFRSessionParam:
		return true
	}
	return false
}

// EncodeTLV writes a TLV to buf. Returns bytes written.
func EncodeTLV(buf []byte, t TLV) int {
	binary.BigEndian.PutUint16(buf[0:2], t.Type)
	binary.BigEndian.PutUint16(buf[2:4], t.Length)
	copy(buf[4:4+t.Length], t.Value)
	return ldpTLVHdrLen + int(t.Length)
}

// DecodeTLV reads a TLV from buf.
func DecodeTLV(buf []byte) (TLV, int, error) {
	if len(buf) < ldpTLVHdrLen {
		return TLV{}, 0, errShortTLV
	}
	typeField := binary.BigEndian.Uint16(buf[0:2])
	t := TLV{
		Type:            typeField & tlvTypeMask,
		Length:          binary.BigEndian.Uint16(buf[2:4]),
		IgnoreIfUnknown: typeField&tlvUnknownBit != 0,
	}
	total := ldpTLVHdrLen + int(t.Length)
	if len(buf) < total {
		return TLV{}, 0, fmt.Errorf("%w: need %d, have %d", errShortTLV, total, len(buf))
	}
	t.Value = buf[ldpTLVHdrLen:total]
	return t, total, nil
}

// RFC 5036 Section 3.9 status codes, in the 32-bit form the Status TLV carries:
// the E-bit in the top bit, the F-bit below it, and the 30-bit Status Data in the
// remainder. Section 3.4.6 defines the E-bit: "Fatal error bit.  If set (=1),
// this is a fatal Error Notification." Section 3.9 sets E for each Session
// Rejected code and clears it for Unknown TLV and Loop Detected, which are
// advisory: the session stays up. It leaves the F-bit to the originating LSR, so
// ze clears it: no status ze sends describes an LSP a neighbor could forward the
// notification along.
const (
	statusFatalBit uint32 = 0x80000000

	statusBadProtocolVersion = statusFatalBit | 0x00000002
	// RFC 5036 Section 3.5.1.2.1 signals a Message Length that is too small or
	// too large with it. Section 3.9 gives it E = 1 and Status Data 0x00000005.
	statusBadMessageLength              = statusFatalBit | 0x00000005
	statusUnknownTLV             uint32 = 0x00000006
	statusMalformedTLVValue             = statusFatalBit | 0x00000008
	statusShutdown                      = statusFatalBit | 0x0000000A
	statusLoopDetected           uint32 = 0x0000000B
	statusSessionRejectedNoHello        = statusFatalBit | 0x00000010
	// RFC 5036 Section 3.5.1.2.3: "This is a fatal error signaled by the
	// KeepAlive Timer Expired Status Code." Section 3.9 gives it E = 1 and
	// Status Data 0x00000014.
	statusKeepaliveTimerExpired           = statusFatalBit | 0x00000014
	statusSessionRejectedBadKeepaliveTime = statusFatalBit | 0x00000018
	// RFC 5036 Section 3.9 gives Missing Message Parameters E = 0 and Status
	// Data 0x00000016.
	statusMissingMessageParameters uint32 = 0x00000016
	// RFC 5036 Section 3.5.1.2.7: "When such a condition prevents an
	// implementation from interacting correctly with a peer, the
	// implementation should, when capable of doing so, use the Internal
	// Error Status Code to signal the peer.  This is a fatal error."
	// Section 3.9 gives it E = 1 and Status Data 0x00000019.
	statusInternalError = statusFatalBit | 0x00000019
)

// notificationMessage is an LDP Notification (RFC 5036 Section 3.5.1). Status is
// the 32-bit Status Code of Section 3.9. ReferMessageID and ReferMessageType name
// the peer message the status answers; Section 3.4.6 makes zero in either field
// mean the status refers to no particular message or message type.
type notificationMessage struct {
	MessageID        uint32
	Status           uint32
	ReferMessageID   uint32
	ReferMessageType uint16
}

// encodeNotification writes a Notification message body to buf, after the PDU
// header. Returns bytes written. The caller owns buf and MUST leave at least 22
// octets: 8 for the message header and 14 for the one Status TLV.
//
// RFC 5036 Section 3.5.1, Notification message:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|0|   Notification (0x0001)     |      Message Length           |   off 0
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                     Message ID                                |   off 4
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                     Status (TLV)                              |   off 8
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// RFC 5036 Section 3.4.6, Status TLV, at off 8:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|U|F| Status (0x0300)           |      Length                   |   off 8
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                     Status Code                               |   off 12
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                     Message ID                                |   off 16
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|      Message Type             |                                   off 20
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// The U-bit and the F-bit are the top two bits of the TLV type, and TLVTypeStatus
// clears both. RFC 5036 Section 3.4.6: "U-bit SHOULD be 0 when the Status TLV is
// sent in a Notification message." The F-bit "SHOULD be the same as the setting of
// the F-bit in the Status Code field", which is clear in every code ze sends.
func encodeNotification(buf []byte, m notificationMessage) int {
	off := encodeMessageHeader(buf, MessageHeader{
		Type:      MsgTypeNotification,
		MessageID: m.MessageID,
	})

	var statusBuf [10]byte
	binary.BigEndian.PutUint32(statusBuf[0:4], m.Status)
	binary.BigEndian.PutUint32(statusBuf[4:8], m.ReferMessageID)
	binary.BigEndian.PutUint16(statusBuf[8:10], m.ReferMessageType)

	off += EncodeTLV(buf[off:], TLV{
		Type:   TLVTypeStatus,
		Length: 10,
		Value:  statusBuf[:],
	})

	// Message Length counts everything after the Type and Length fields, which
	// ldpTLVHdrLen sizes: the Message ID and the mandatory parameters.
	binary.BigEndian.PutUint16(buf[2:4], uint16(off-ldpTLVHdrLen))
	return off
}

// decodeNotification reads the Status TLV of a received Notification message
// (RFC 5036 Section 3.5.1). A Notification without a Status TLV is malformed:
// Section 3.5.1 makes the TLV mandatory.
func decodeNotification(msgID uint32, body []byte) (notificationMessage, error) {
	m := notificationMessage{MessageID: msgID}
	found := false
	off := 0
	for off < len(body) {
		tlv, n, err := DecodeTLV(body[off:])
		if err != nil {
			return m, err
		}
		switch tlv.Type {
		case TLVTypeStatus:
			if len(tlv.Value) < 10 {
				return m, fmt.Errorf("%w: status TLV value %d octets, need 10", errShortTLV, len(tlv.Value))
			}
			m.Status = binary.BigEndian.Uint32(tlv.Value[0:4])
			m.ReferMessageID = binary.BigEndian.Uint32(tlv.Value[4:8])
			m.ReferMessageType = binary.BigEndian.Uint16(tlv.Value[8:10])
			found = true
		default:
			if err := skipTLV(tlv); err != nil {
				return m, err
			}
		}
		off += n
	}
	if !found {
		return m, errMissingStatusTLV
	}
	return m, nil
}

// HelloMessage represents an LDP Hello (RFC 5036 Section 3.5.2).
type HelloMessage struct {
	MessageID     uint32
	HoldTime      uint16
	Targeted      bool
	RequestTarget bool
	TransportAddr netip.Addr
}

// EncodeHello writes a Hello message body (after PDU header) to buf.
// Returns total bytes written.
func EncodeHello(buf []byte, h HelloMessage) int {
	off := encodeMessageHeader(buf, MessageHeader{
		Type:      MsgTypeHello,
		MessageID: h.MessageID,
	})

	// Common Hello Parameters TLV: RFC 5036 Section 3.5.2.
	var flags uint16
	if h.Targeted {
		flags |= 0x8000
	}
	if h.RequestTarget {
		flags |= 0x4000
	}
	binary.BigEndian.PutUint16(buf[off+4:off+6], h.HoldTime)
	binary.BigEndian.PutUint16(buf[off+6:off+8], flags)
	n := EncodeTLV(buf[off:], TLV{
		Type:   TLVTypeCommonHello,
		Length: 4,
		Value:  buf[off+4 : off+8],
	})
	off += n

	// Optional IPv4/IPv6 transport address TLV.
	if h.TransportAddr.IsValid() {
		if h.TransportAddr.Is4() {
			addr4 := h.TransportAddr.As4()
			off += EncodeTLV(buf[off:], TLV{
				Type:   TLVTypeIPv4Transport,
				Length: 4,
				Value:  addr4[:],
			})
		} else {
			addr16 := h.TransportAddr.As16()
			off += EncodeTLV(buf[off:], TLV{
				Type:   TLVTypeIPv6Transport,
				Length: 16,
				Value:  addr16[:],
			})
		}
	}

	// Patch message length: total minus message header type+length fields.
	binary.BigEndian.PutUint16(buf[2:4], uint16(off-ldpTLVHdrLen))

	return off
}

// DecodeHello reads a Hello message body from buf (after message header).
func DecodeHello(msgID uint32, body []byte) (HelloMessage, error) {
	h := HelloMessage{MessageID: msgID}
	off := 0
	for off < len(body) {
		tlv, n, err := DecodeTLV(body[off:])
		if err != nil {
			return h, err
		}
		switch tlv.Type {
		case TLVTypeCommonHello:
			if len(tlv.Value) >= 4 {
				h.HoldTime = binary.BigEndian.Uint16(tlv.Value[0:2])
				flags := binary.BigEndian.Uint16(tlv.Value[2:4])
				h.Targeted = flags&0x8000 != 0
				h.RequestTarget = flags&0x4000 != 0
			}
		case TLVTypeIPv4Transport:
			if len(tlv.Value) >= 4 {
				h.TransportAddr = netip.AddrFrom4([4]byte(tlv.Value[:4]))
			}
		case TLVTypeIPv6Transport:
			if len(tlv.Value) >= 16 {
				h.TransportAddr = netip.AddrFrom16([16]byte(tlv.Value[:16]))
			}
		default:
			// The caller discards a Hello this refuses, with no Notification:
			// Section 3.5.1.2.2 handles a malformed discovery message "by silently
			// discarding the containing message".
			if err := skipTLV(tlv); err != nil {
				return h, err
			}
		}
		off += n
	}
	return h, nil
}

// initMessage represents an LDP Initialization message (RFC 5036 Section 3.5.3).
type initMessage struct {
	MessageID          uint32
	ProtocolVersion    uint16
	KeepaliveTime      uint16
	MaxPDULength       uint16
	ReceiverLSRID      [4]byte
	ReceiverLabelSpace uint16
	// OnDemand is the A bit: "A value of 0 means Downstream Unsolicited
	// advertisement; a value of 1 means Downstream On Demand." (RFC 5036
	// Section 3.5.3). ze proposes Downstream Unsolicited, so SendInit leaves it
	// false; DecodeInit records what the peer proposed.
	OnDemand        bool
	LoopDetection   bool
	PathVectorLimit uint8
}

// RFC 5036 Section 3.5.3, Common Session Parameters, third word:
//
//	 0                   1
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|A|D|  Reserved |     PVLim     |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// A and D are the two top bits of the flags octet; the six below them are
// reserved and "MUST be set to zero on transmission and ignored on receipt".
const (
	initFlagOnDemand      uint8 = 0x80
	initFlagLoopDetection uint8 = 0x40
)

// EncodeInit writes an Initialization message body to buf.
func EncodeInit(buf []byte, m initMessage) int {
	off := encodeMessageHeader(buf, MessageHeader{
		Type:      MsgTypeInitialize,
		MessageID: m.MessageID,
	})

	// Common Session Parameters TLV: RFC 5036 Section 3.5.3.
	var sessionBuf [14]byte
	binary.BigEndian.PutUint16(sessionBuf[0:2], m.ProtocolVersion)
	binary.BigEndian.PutUint16(sessionBuf[2:4], m.KeepaliveTime)
	var flags uint8
	if m.OnDemand {
		flags |= initFlagOnDemand
	}
	if m.LoopDetection {
		flags |= initFlagLoopDetection
	}
	sessionBuf[4] = flags
	// RFC 5036 Section 3.5.3: "PVLim, Path Vector Limit ... MUST be 0 if Loop
	// Detection is disabled (D = 0)." The limit is written only beside D=1.
	sessionBuf[5] = 0
	if m.LoopDetection {
		sessionBuf[5] = m.PathVectorLimit
	}
	binary.BigEndian.PutUint16(sessionBuf[6:8], m.MaxPDULength)
	copy(sessionBuf[8:12], m.ReceiverLSRID[:])
	binary.BigEndian.PutUint16(sessionBuf[12:14], m.ReceiverLabelSpace)

	off += EncodeTLV(buf[off:], TLV{
		Type:   TLVTypeCommonSession,
		Length: 14,
		Value:  sessionBuf[:],
	})

	binary.BigEndian.PutUint16(buf[2:4], uint16(off-ldpTLVHdrLen))
	return off
}

// DecodeInit reads an Initialization message body from buf (after message header).
func DecodeInit(msgID uint32, body []byte) (initMessage, error) {
	m := initMessage{MessageID: msgID}
	off := 0
	for off < len(body) {
		tlv, n, err := DecodeTLV(body[off:])
		if err != nil {
			return m, err
		}
		if tlv.Type != TLVTypeCommonSession {
			if err := skipTLV(tlv); err != nil {
				return m, err
			}
			off += n
			continue
		}
		if len(tlv.Value) >= 14 {
			m.ProtocolVersion = binary.BigEndian.Uint16(tlv.Value[0:2])
			m.KeepaliveTime = binary.BigEndian.Uint16(tlv.Value[2:4])
			// Only A and D are read; the six reserved bits are "ignored on
			// receipt" (RFC 5036 Section 3.5.3).
			m.OnDemand = tlv.Value[4]&initFlagOnDemand != 0
			m.LoopDetection = tlv.Value[4]&initFlagLoopDetection != 0
			m.PathVectorLimit = tlv.Value[5]
			m.MaxPDULength = binary.BigEndian.Uint16(tlv.Value[6:8])
			copy(m.ReceiverLSRID[:], tlv.Value[8:12])
			m.ReceiverLabelSpace = binary.BigEndian.Uint16(tlv.Value[12:14])
		}
		off += n
	}
	return m, nil
}

// keepaliveMessage represents an LDP KeepAlive message.
type keepaliveMessage struct {
	MessageID uint32
}

// encodeKeepalive writes a KeepAlive message to buf.
func encodeKeepalive(buf []byte, m keepaliveMessage) int {
	off := encodeMessageHeader(buf, MessageHeader{
		Type:      MsgTypeKeepAlive,
		Length:    4,
		MessageID: m.MessageID,
	})
	return off
}

// FECElement is a single FEC element in a FEC TLV.
type FECElement struct {
	Type    uint8
	Family  uint16
	PrefLen uint8
	Prefix  netip.Prefix
}

// labelMappingMessage represents an LDP Label Mapping message (RFC 5036 Section 3.5.7).
type labelMappingMessage struct {
	MessageID uint32
	FEC       FECElement
	Label     uint32
	// HopCount is the HC Value of a Hop Count TLV (RFC 5036 Section 3.4.4), and
	// HasHopCount says the message carried one: the TLV is optional and a value
	// of 0 means "unknown", so the value alone cannot say it was present.
	HopCount    uint8
	HasHopCount bool
}

// encodeFECTLV writes a FEC TLV for the given prefix into buf at offset off.
// Returns the number of bytes written.
func encodeFECTLV(buf []byte, off int, prefix netip.Prefix) int {
	var fecBuf [24]byte
	fecOff := 0
	fecBuf[fecOff] = FECPrefix
	fecOff++
	if prefix.Addr().Is4() {
		binary.BigEndian.PutUint16(fecBuf[fecOff:fecOff+2], AFIIPv4)
		fecOff += 2
		fecBuf[fecOff] = uint8(prefix.Bits())
		fecOff++
		prefixBytes := (prefix.Bits() + 7) / 8
		addr4 := prefix.Addr().As4()
		copy(fecBuf[fecOff:fecOff+prefixBytes], addr4[:prefixBytes])
		fecOff += prefixBytes
	} else {
		binary.BigEndian.PutUint16(fecBuf[fecOff:fecOff+2], AFIIPv6)
		fecOff += 2
		fecBuf[fecOff] = uint8(prefix.Bits())
		fecOff++
		prefixBytes := (prefix.Bits() + 7) / 8
		addr16 := prefix.Addr().As16()
		copy(fecBuf[fecOff:fecOff+prefixBytes], addr16[:prefixBytes])
		fecOff += prefixBytes
	}
	return EncodeTLV(buf[off:], TLV{
		Type:   TLVTypeFEC,
		Length: uint16(fecOff),
		Value:  fecBuf[:fecOff],
	})
}

// encodeLabelTLV writes a Generic Label TLV into buf at offset off.
func encodeLabelTLV(buf []byte, off int, label uint32) int {
	var labelBuf [4]byte
	binary.BigEndian.PutUint32(labelBuf[:], label)
	return EncodeTLV(buf[off:], TLV{
		Type:   TLVTypeGenericLabel,
		Length: 4,
		Value:  labelBuf[:],
	})
}

// encodeLabelMapping writes a Label Mapping message body to buf.
func encodeLabelMapping(buf []byte, m labelMappingMessage) int {
	off := encodeMessageHeader(buf, MessageHeader{
		Type:      MsgTypeLabelMapping,
		MessageID: m.MessageID,
	})
	off += encodeFECTLV(buf, off, m.FEC.Prefix)
	off += encodeLabelTLV(buf, off, m.Label)
	binary.BigEndian.PutUint16(buf[2:4], uint16(off-ldpTLVHdrLen))
	return off
}

// decodeLabelMapping reads a Label Mapping message body from buf.
func decodeLabelMapping(msgID uint32, body []byte) (labelMappingMessage, error) {
	m := labelMappingMessage{MessageID: msgID}
	hasFEC, hasLabel := false, false
	off := 0
	for off < len(body) {
		tlv, n, err := DecodeTLV(body[off:])
		if err != nil {
			return m, err
		}
		switch tlv.Type {
		case TLVTypeFEC:
			fec, err := decodeFECElement(tlv.Value)
			if err != nil {
				return m, err
			}
			m.FEC = fec
			hasFEC = true
		case TLVTypeGenericLabel:
			label, err := decodeGenericLabel(tlv.Value)
			if err != nil {
				return m, err
			}
			m.Label = label
			hasLabel = true
		case TLVTypeHopCount:
			if len(tlv.Value) >= 1 {
				m.HopCount = tlv.Value[0]
				m.HasHopCount = true
			}
		default:
			if err := skipTLV(tlv); err != nil {
				return m, err
			}
		}
		off += n
	}
	// RFC 5036 Section 3.5.1.2.1: "The message is missing one or more Mandatory
	// Parameters.  This is a non-fatal error signaled by the Missing Message
	// Parameters Status Code." Without this refusal an absent label reads as 0,
	// which is Explicit NULL.
	if !hasFEC {
		return m, fmt.Errorf("%w: label mapping has no FEC", errMissingParameter)
	}
	if !hasLabel {
		return m, fmt.Errorf("%w: label mapping has no generic label", errMissingParameter)
	}
	return m, nil
}

// decodeGenericLabel reads the label of a received Generic Label TLV value. It is
// the one place ze takes a label from a peer, so no label above MaxLabel reaches
// the LIB: sysrib refuses a whole (mpls-fib, label-binding) batch for one such
// label, and a replay batch carries the bindings of every peer.
//
// ze writes and reads the label as the number the four octets hold: Section
// 3.10.2 represents Implicit NULL as "a Label field value of 3".
//
// RFC 5036 Section 3.4.2.1: "This is a 20-bit label value represented as a 20-bit
// number in a 4 octet field as follows:"
// RFC 5036 Section 3.5.1.2.2: "The TLV Value is malformed.  This occurs when the
// receiver handles the TLV but cannot decode the TLV Value." A value shorter than
// the field, or above 20 bits, is no label, and errMalformedTLVValue says so.
func decodeGenericLabel(value []byte) (uint32, error) {
	if len(value) < 4 {
		return 0, fmt.Errorf("%w: generic label of %d octets, need 4", errMalformedTLVValue, len(value))
	}
	label := binary.BigEndian.Uint32(value[:4])
	if label > MaxLabel {
		return 0, fmt.Errorf("%w: generic label %d is above the 20-bit maximum %d",
			errMalformedTLVValue, label, MaxLabel)
	}
	return label, nil
}

func decodeFECElement(buf []byte) (FECElement, error) {
	if len(buf) < 1 {
		return FECElement{}, errors.New("ldp: empty FEC element")
	}
	fe := FECElement{Type: buf[0]}
	if fe.Type == FECWildcard {
		return fe, nil
	}
	if fe.Type != FECPrefix || len(buf) < 4 {
		return fe, fmt.Errorf("ldp: unsupported FEC type %d or too short", fe.Type)
	}
	fe.Family = binary.BigEndian.Uint16(buf[1:3])
	fe.PrefLen = buf[3]
	prefixBytes := int((fe.PrefLen + 7) / 8)
	if len(buf) < 4+prefixBytes {
		return fe, errors.New("ldp: FEC prefix truncated")
	}
	switch fe.Family {
	case AFIIPv4:
		var addr [4]byte
		copy(addr[:], buf[4:4+prefixBytes])
		fe.Prefix = netip.PrefixFrom(netip.AddrFrom4(addr), int(fe.PrefLen))
	case AFIIPv6:
		var addr [16]byte
		copy(addr[:], buf[4:4+prefixBytes])
		fe.Prefix = netip.PrefixFrom(netip.AddrFrom16(addr), int(fe.PrefLen))
	default:
		return fe, fmt.Errorf("ldp: unsupported address family %d", fe.Family)
	}
	return fe, nil
}

// labelWithdrawMessage represents an LDP Label Withdraw message (RFC 5036 Section 3.5.10).
type labelWithdrawMessage struct {
	MessageID uint32
	FEC       FECElement
	Label     uint32
	HasLabel  bool
}

// EncodeLabelWithdraw writes a Label Withdraw message body to buf.
func EncodeLabelWithdraw(buf []byte, m labelWithdrawMessage) int {
	off := encodeMessageHeader(buf, MessageHeader{
		Type:      MsgTypeLabelWithdraw,
		MessageID: m.MessageID,
	})
	off += encodeFECTLV(buf, off, m.FEC.Prefix)
	if m.HasLabel {
		off += encodeLabelTLV(buf, off, m.Label)
	}
	binary.BigEndian.PutUint16(buf[2:4], uint16(off-ldpTLVHdrLen))
	return off
}

// addressListMessage represents an LDP Address or Address Withdraw message
// (RFC 5036 Section 3.5.5/3.5.6): the set of interface addresses the peer uses as
// next hops. A downstream LSR uses these to resolve a label binding's advertising
// peer to the IP next hop on the shared link.
type addressListMessage struct {
	MessageID uint32
	Family    uint16
	Addresses []netip.Addr
}

// decodeAddressList reads an Address / Address Withdraw message body (after the
// message header). It tolerates and skips TLVs other than the Address List.
func decodeAddressList(msgID uint32, body []byte) (addressListMessage, error) {
	m := addressListMessage{MessageID: msgID}
	off := 0
	for off < len(body) {
		tlv, n, err := DecodeTLV(body[off:])
		if err != nil {
			return m, err
		}
		if tlv.Type != TLVTypeAddressList {
			if err := skipTLV(tlv); err != nil {
				return m, err
			}
			off += n
			continue
		}
		{
			if len(tlv.Value) < 2 {
				return m, errShortTLV
			}
			m.Family = binary.BigEndian.Uint16(tlv.Value[0:2])
			rest := tlv.Value[2:]
			switch m.Family {
			case AFIIPv4:
				for len(rest) >= 4 {
					m.Addresses = append(m.Addresses, netip.AddrFrom4([4]byte(rest[:4])))
					rest = rest[4:]
				}
			case AFIIPv6:
				for len(rest) >= 16 {
					m.Addresses = append(m.Addresses, netip.AddrFrom16([16]byte(rest[:16])))
					rest = rest[16:]
				}
			}
		}
		off += n
	}
	return m, nil
}

// encodeAddressList writes an Address or Address Withdraw message body to buf
// (RFC 5036 Section 3.5.5 / 3.5.6) and returns the byte count written.
// Caller guarantees buf has space for header, TLV header, AFI, and addresses.
func encodeAddressList(buf []byte, msgType uint16, m addressListMessage) int {
	off := encodeMessageHeader(buf, MessageHeader{
		Type:      msgType,
		MessageID: m.MessageID,
	})
	binary.BigEndian.PutUint16(buf[off:off+2], TLVTypeAddressList)
	tlvLenOff := off + 2
	off += ldpTLVHdrLen
	tlvValStart := off
	binary.BigEndian.PutUint16(buf[off:off+2], m.Family)
	off += 2
	for _, a := range m.Addresses {
		a = a.Unmap()
		switch m.Family {
		case AFIIPv4:
			if !a.Is4() {
				continue
			}
			b := a.As4()
			copy(buf[off:off+4], b[:])
			off += 4
		case AFIIPv6:
			if !a.Is6() {
				continue
			}
			b := a.As16()
			copy(buf[off:off+16], b[:])
			off += 16
		}
	}
	binary.BigEndian.PutUint16(buf[tlvLenOff:tlvLenOff+2], uint16(off-tlvValStart))
	binary.BigEndian.PutUint16(buf[2:4], uint16(off-ldpTLVHdrLen))
	return off
}
