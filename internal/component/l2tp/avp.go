// Design: docs/architecture/wire/l2tp.md — L2TP AVP parse and encode
// RFC: standards/rfc/short/rfc2661.md — RFC 2661 Section 4.1 (AVP format)
// Related: header.go — AVPs follow the header in a control-message payload
// Related: avp_compound.go — compound-value AVPs (Result Code, Q.931, Call Errors, ACCM)
// Related: hidden.go — AVPs with the H bit use hidden-value encryption
// Related: errors.go — ErrInvalidAVPLen

package l2tp

import (
	"encoding/binary"
	"fmt"
)

// AVPType is the 16-bit Attribute Type field of an AVP. For Vendor ID = 0
// (IETF standard space), the values follow the RFC 2661 catalog.
type AVPType uint16

// RFC 2661 AVP catalog (Vendor ID = 0).
const (
	AVPMessageType               AVPType = 0
	AVPResultCode                AVPType = 1
	AVPProtocolVersion           AVPType = 2
	AVPFramingCapabilities       AVPType = 3
	AVPBearerCapabilities        AVPType = 4
	AVPTieBreaker                AVPType = 5
	AVPFirmwareRevision          AVPType = 6
	AVPHostName                  AVPType = 7
	AVPVendorName                AVPType = 8
	AVPAssignedTunnelID          AVPType = 9
	AVPReceiveWindowSize         AVPType = 10
	AVPChallenge                 AVPType = 11
	AVPQ931CauseCode             AVPType = 12
	AVPChallengeResponse         AVPType = 13
	AVPAssignedSessionID         AVPType = 14
	AVPCallSerialNumber          AVPType = 15
	AVPMinimumBPS                AVPType = 16
	AVPMaximumBPS                AVPType = 17
	AVPBearerType                AVPType = 18
	AVPFramingType               AVPType = 19
	AVPCalledNumber              AVPType = 21
	AVPCallingNumber             AVPType = 22
	AVPSubAddress                AVPType = 23
	AVPTxConnectSpeed            AVPType = 24
	AVPPhysicalChannelID         AVPType = 25
	AVPInitialReceivedLCPConfReq AVPType = 26
	AVPLastSentLCPConfReq        AVPType = 27
	AVPLastReceivedLCPConfReq    AVPType = 28
	AVPProxyAuthenType           AVPType = 29
	AVPProxyAuthenName           AVPType = 30
	AVPProxyAuthenChallenge      AVPType = 31
	AVPProxyAuthenID             AVPType = 32
	AVPProxyAuthenResponse       AVPType = 33
	AVPCallErrors                AVPType = 34
	AVPACCM                      AVPType = 35
	AVPRandomVector              AVPType = 36
	AVPPrivateGroupID            AVPType = 37
	AVPRxConnectSpeed            AVPType = 38
	AVPSequencingRequired        AVPType = 39
)

// MessageType is the value of the Message Type AVP (AVPMessageType).
type MessageType uint16

// RFC 2661 Section 3.2 control message types.
const (
	MsgSCCRQ   MessageType = 1
	MsgSCCRP   MessageType = 2
	MsgSCCCN   MessageType = 3
	MsgStopCCN MessageType = 4
	MsgHello   MessageType = 6
	MsgOCRQ    MessageType = 7
	MsgOCRP    MessageType = 8
	MsgOCCN    MessageType = 9
	MsgICRQ    MessageType = 10
	MsgICRP    MessageType = 11
	MsgICCN    MessageType = 12
	MsgCDN     MessageType = 14
	MsgWEN     MessageType = 15
	MsgSLI     MessageType = 16
)

// AVPFlags is the decoded M/H/reserved flag state of an AVP.
// RFC 2661 Section 4.1: M in bit 0, H in bit 1, reserved in bits 2-5.
type AVPFlags uint8

const (
	// FlagMandatory reflects the M bit (unrecognized mandatory AVP => tear down).
	FlagMandatory AVPFlags = 1 << 0
	// FlagHidden reflects the H bit (value is encrypted, Section 4.3). A
	// control-message parser sees it only on an AVP revealHiddenAVPs could
	// not reveal; a revealed AVP reaches the parser with H clear.
	FlagHidden AVPFlags = 1 << 1
	// FlagReserved indicates that one or more reserved bits were non-zero on
	// the wire. Per RFC 2661 Section 4.1, the AVP must then be treated as
	// unrecognized; upstream applies the M-bit handling rule.
	FlagReserved AVPFlags = 1 << 2
	// FlagUnrecognized marks an AVP the receiver MUST treat as unrecognized.
	// Next sets it for two causes: a reserved bit that is not zero
	// (FlagReserved is then set too), and an IETF AVP (Vendor ID 0) whose
	// Attribute Type RFC 2661 does not define. Every parser tests this one
	// flag, so the M-bit rule of Section 4.1 is decided in one place. A
	// vendor-specific AVP is not flagged: each parser knows no vendor AVP,
	// and tests vendorID itself.
	FlagUnrecognized AVPFlags = 1 << 3
)

// avpTypeUndefined20 is the one value inside the RFC 2661 catalog range that
// the catalog skips: Framing Type is 19 and Called Number is 21.
const avpTypeUndefined20 AVPType = 20

// ietfAVPDefined reports whether attrType is an Attribute Type the RFC 2661
// catalog (the AVPType constants above) defines for Vendor ID 0.
func ietfAVPDefined(attrType AVPType) bool {
	if attrType > AVPSequencingRequired {
		return false
	}
	return attrType != avpTypeUndefined20
}

// AVPHeaderLen is the fixed 6-byte AVP header length.
const AVPHeaderLen = 6

// AVPMaxLen is the maximum AVP Length the 10-bit field can express.
const AVPMaxLen = 1023

// AVPIterator walks the AVP stream in an L2TP control-message payload.
//
// Zero-copy: the value returned by Next is a slice of the buffer passed to
// NewAVPIterator. The caller MUST NOT modify the buffer while iterating.
type AVPIterator struct {
	data   []byte
	offset int
	err    error
}

// NewAVPIterator returns an iterator over the AVP stream in payload.
func NewAVPIterator(payload []byte) AVPIterator {
	return AVPIterator{data: payload}
}

// Next returns the next AVP. On exhaustion or on the first malformed AVP,
// it returns ok=false and Err reports the cause.
func (it *AVPIterator) Next() (vendorID uint16, attrType AVPType, flags AVPFlags, value []byte, ok bool) {
	if it.err != nil || it.offset >= len(it.data) {
		return 0, 0, 0, nil, false
	}
	if it.offset+AVPHeaderLen > len(it.data) {
		it.err = ErrInvalidAVPLen
		return 0, 0, 0, nil, false
	}
	word := binary.BigEndian.Uint16(it.data[it.offset:])
	length := int(word & 0x03FF)
	// RFC 2661 Section 4.1: Length < 6 is malformed; so is Length extending past payload.
	if length < AVPHeaderLen || it.offset+length > len(it.data) {
		it.err = ErrInvalidAVPLen
		return 0, 0, 0, nil, false
	}
	if word&0x8000 != 0 {
		flags |= FlagMandatory
	}
	if word&0x4000 != 0 {
		flags |= FlagHidden
	}
	// Reserved bits (2-5) of the first byte => bits 11-8 of `word`.
	// RFC 2661 Section 4.1: "An AVP received with a reserved bit set to 1
	// MUST be treated as an unrecognized AVP."
	if word&0x3C00 != 0 {
		flags |= FlagReserved | FlagUnrecognized
	}
	vendorID = binary.BigEndian.Uint16(it.data[it.offset+2:])
	attrType = AVPType(binary.BigEndian.Uint16(it.data[it.offset+4:]))
	// RFC 2661 Section 4.1: "If the M bit is set on an unrecognized AVP
	// within a message associated with a particular session, the session
	// associated with this message MUST be terminated. If the M bit is set
	// on an unrecognized AVP within a message associated with the overall
	// tunnel, the entire tunnel (and all sessions within) MUST be
	// terminated." An IETF Attribute Type outside the catalog is such an
	// AVP; the parser that owns the message applies the M-bit rule.
	if vendorID == 0 && !ietfAVPDefined(attrType) {
		flags |= FlagUnrecognized
	}
	value = it.data[it.offset+AVPHeaderLen : it.offset+length]
	it.offset += length
	return vendorID, attrType, flags, value, true
}

// Err returns the iteration error, if any. Nil means clean exhaustion.
func (it *AVPIterator) Err() error { return it.err }

// skipHiddenAVP applies the M-bit rule to an AVP that is still hidden when its
// parser meets it. revealHiddenAVPs (hidden.go) reveals every hidden AVP it
// can before a control message reaches its parser, and leaves one hidden only
// when the tunnel has no shared secret, no Random Vector precedes it, it is a
// hidden Random Vector, or its hidden value is malformed; it logs which. The
// value is then ciphertext, so skip=true for every such AVP: no parser reads
// it. A mandatory one refuses the message, so callers never act on a message
// missing a value its sender marked mandatory.
//
// RFC 2661 Section 7.1: "Thus, if a malformed AVP is received with the M-bit
// set, the session or tunnel should be terminated with a proper Result or
// Error Code sent.  If the M-bit is not set, the AVP should be ignored (with
// the exception of logging a local error message) and the message accepted."
func skipHiddenAVP(msgName string, attrType AVPType, flags AVPFlags) (bool, error) {
	if flags&FlagHidden == 0 {
		return false, nil
	}
	if flags&FlagMandatory != 0 {
		return true, fmt.Errorf("l2tp: hidden mandatory %s AVP type %d could not be revealed", msgName, attrType)
	}
	return true, nil
}

// Remaining returns the number of bytes not yet consumed.
func (it *AVPIterator) Remaining() int { return len(it.data) - it.offset }

// WriteAVPHeader writes the 6-byte AVP header into buf at off, with the
// given flags, vendorID, attrType, and total length (valueLen + AVPHeaderLen).
// Returns AVPHeaderLen.
//
// Precondition: AVPHeaderLen <= totalLen <= AVPMaxLen. The Length field is
// 10 bits; violating the upper bound would silently truncate and produce
// malformed wire bytes, so we panic instead (programmer error, not a
// runtime condition).
func WriteAVPHeader(buf []byte, off int, flags AVPFlags, vendorID uint16, attrType AVPType, totalLen int) int {
	if totalLen < AVPHeaderLen || totalLen > AVPMaxLen {
		panic("BUG: l2tp WriteAVPHeader totalLen out of range [6,1023]")
	}
	var word uint16
	if flags&FlagMandatory != 0 {
		word |= 0x8000
	}
	if flags&FlagHidden != 0 {
		word |= 0x4000
	}
	word |= uint16(totalLen) & 0x03FF
	binary.BigEndian.PutUint16(buf[off:], word)
	binary.BigEndian.PutUint16(buf[off+2:], vendorID)
	binary.BigEndian.PutUint16(buf[off+4:], uint16(attrType))
	return AVPHeaderLen
}

// WriteAVPBytes writes an AVP whose value is the raw bytes in value.
// Returns AVPHeaderLen + len(value).
func WriteAVPBytes(buf []byte, off int, mandatory bool, vendorID uint16, attrType AVPType, value []byte) int {
	total := AVPHeaderLen + len(value)
	flags := AVPFlags(0)
	if mandatory {
		flags |= FlagMandatory
	}
	WriteAVPHeader(buf, off, flags, vendorID, attrType, total)
	copy(buf[off+AVPHeaderLen:], value)
	return total
}

// writeAVPEmpty writes a header-only AVP (no value), used by
// AVPSequencingRequired and similar. Returns AVPHeaderLen.
func writeAVPEmpty(buf []byte, off int, mandatory bool, vendorID uint16, attrType AVPType) int {
	flags := AVPFlags(0)
	if mandatory {
		flags |= FlagMandatory
	}
	return WriteAVPHeader(buf, off, flags, vendorID, attrType, AVPHeaderLen)
}

// No writeAVPUint8 exists: RFC 2661 defines no AVP whose Attribute Value is a
// single octet. The 1-octet fields the protocol does have (Q.931 Cause Msg,
// Proxy Authen ID) are members of a larger compound value and are written by
// their own encoders in avp_compound.go.

// WriteAVPUint16 writes an AVP with a uint16 value. Returns AVPHeaderLen + 2.
func WriteAVPUint16(buf []byte, off int, mandatory bool, attrType AVPType, value uint16) int {
	binary.BigEndian.PutUint16(buf[off+AVPHeaderLen:], value)
	flags := AVPFlags(0)
	if mandatory {
		flags |= FlagMandatory
	}
	WriteAVPHeader(buf, off, flags, 0, attrType, AVPHeaderLen+2)
	return AVPHeaderLen + 2
}

// WriteAVPUint32 writes an AVP with a uint32 value. Returns AVPHeaderLen + 4.
func WriteAVPUint32(buf []byte, off int, mandatory bool, attrType AVPType, value uint32) int {
	binary.BigEndian.PutUint32(buf[off+AVPHeaderLen:], value)
	flags := AVPFlags(0)
	if mandatory {
		flags |= FlagMandatory
	}
	WriteAVPHeader(buf, off, flags, 0, attrType, AVPHeaderLen+4)
	return AVPHeaderLen + 4
}

// writeAVPUint64 writes an AVP with a uint64 value (e.g. Tie Breaker).
// Returns AVPHeaderLen + 8.
func writeAVPUint64(buf []byte, off int, mandatory bool, attrType AVPType, value uint64) int {
	binary.BigEndian.PutUint64(buf[off+AVPHeaderLen:], value)
	flags := AVPFlags(0)
	if mandatory {
		flags |= FlagMandatory
	}
	WriteAVPHeader(buf, off, flags, 0, attrType, AVPHeaderLen+8)
	return AVPHeaderLen + 8
}

// WriteAVPString writes an AVP whose value is a UTF-8 string without a null
// terminator. Returns AVPHeaderLen + len(s).
//
// Precondition: buf[off:] has room for AVPHeaderLen + len(s) bytes. We
// compare the copy count against len(s) and panic on truncation (rather
// than silently shorten) because a truncated string on the wire produces
// a valid-looking AVP with wrong contents.
func WriteAVPString(buf []byte, off int, mandatory bool, attrType AVPType, s string) int {
	n := copy(buf[off+AVPHeaderLen:], s)
	if n != len(s) {
		panic("BUG: l2tp WriteAVPString buf too small; caller MUST size buf to AVPHeaderLen+len(s)")
	}
	flags := AVPFlags(0)
	if mandatory {
		flags |= FlagMandatory
	}
	total := AVPHeaderLen + n
	WriteAVPHeader(buf, off, flags, 0, attrType, total)
	return total
}

// readAVPUint16 extracts the uint16 value. Returns ErrInvalidAVPLen on wrong size.
func readAVPUint16(value []byte) (uint16, error) {
	if len(value) != 2 {
		return 0, ErrInvalidAVPLen
	}
	return binary.BigEndian.Uint16(value), nil
}

// readAVPUint32 extracts the uint32 value. Returns ErrInvalidAVPLen on wrong size.
func readAVPUint32(value []byte) (uint32, error) {
	if len(value) != 4 {
		return 0, ErrInvalidAVPLen
	}
	return binary.BigEndian.Uint32(value), nil
}

// readAVPUint64 extracts the uint64 value. Returns ErrInvalidAVPLen on wrong size.
func readAVPUint64(value []byte) (uint64, error) {
	if len(value) != 8 {
		return 0, ErrInvalidAVPLen
	}
	return binary.BigEndian.Uint64(value), nil
}
