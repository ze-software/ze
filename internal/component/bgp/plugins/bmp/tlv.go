// RFC: standards/rfc/short/rfc7854.md
// Design: docs/architecture/plugin/plugin-relationships.md -- BMP TLV encoding
//
// Related: bmp.go -- plugin lifecycle and session handling
// Related: header.go -- common and per-peer header encode/decode
// Related: msg.go -- message type encode/decode

package bmp

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// TLV sizes.
const (
	TLVHeaderSize = 4 // Type (2) + Length (2)
)

// Initiation TLV types (RFC 7854 Section 4.3).
const (
	InitTLVString   uint16 = 0
	InitTLVSysDescr uint16 = 1
	InitTLVSysName  uint16 = 2
)

// Peer Up Information TLV types.
//
// RFC 9069 Section 8.3 renames the "BMP Initiation Message TLVs" registry to
// "BMP Initiation and Peer Up Information TLVs" and registers type 3, so the
// Initiation types above share this number space. RFC 9069 Section 5.3 defines
// the same type 3 for the Peer Down Information TLV that follows reason 6.
const (
	PeerTLVVRFTableName uint16 = 3
)

// Termination TLV types (RFC 7854 Section 4.5).
const (
	TermTLVString uint16 = 0
	TermTLVReason uint16 = 1
)

// Termination reason codes (RFC 7854 Section 4.5).
const (
	TermReasonAdminDown     uint16 = 0
	TermReasonUnspecified   uint16 = 1
	TermReasonOutOfRes      uint16 = 2
	TermReasonRedundant     uint16 = 3
	TermReasonPermAdminDown uint16 = 4
)

// Route Mirroring TLV types (RFC 7854 Section 4.7).
const (
	MirrorTLVBGPMsg      uint16 = 0
	MirrorTLVInformation uint16 = 1
)

// Route Mirroring Information codes (RFC 7854 Section 4.7).
const (
	MirrorInfoErroredPDU   uint16 = 0
	MirrorInfoMessagesLost uint16 = 1
)

// Statistics Report types (RFC 7854 Section 4.8).
const (
	StatPrefixesRejected        uint16 = 0
	StatDuplicatePrefix         uint16 = 1
	StatDuplicateWithdraw       uint16 = 2
	StatClusterListLoop         uint16 = 3
	StatASPathLoop              uint16 = 4
	StatOriginatorID            uint16 = 5
	StatASConfedLoop            uint16 = 6
	StatRoutesAdjRIBIn          uint16 = 7
	StatRoutesLocRIB            uint16 = 8
	StatRoutesPerAFIAdjRIBIn    uint16 = 9
	StatRoutesPerAFILocRIB      uint16 = 10
	StatTreatAsWithdrawUpdates  uint16 = 11
	StatTreatAsWithdrawPrefixes uint16 = 12
	StatDuplicateUpdates        uint16 = 13
)

var errShortTLV = errors.New("bmp: TLV too short")

// TLV represents a BMP information TLV (Type-Length-Value).
// The wire layout is Type(2) at offset 0, Length(2) at offset 2, then Value
// at offset 4 (RFC 7854 Sections 4.4, 4.5 and 4.7). Length excludes the header.
type TLV struct {
	Type   uint16
	Length uint16
	Value  []byte
}

// DecodeTLV parses a single TLV from buf at off.
// Returns the TLV and bytes consumed.
func DecodeTLV(buf []byte, off int) (TLV, int, error) {
	if off < 0 {
		return TLV{}, 0, errShortTLV
	}
	if off > len(buf) {
		return TLV{}, 0, errShortTLV
	}
	if len(buf)-off < TLVHeaderSize {
		return TLV{}, 0, errShortTLV
	}
	t := TLV{
		Type:   binary.BigEndian.Uint16(buf[off : off+2]),
		Length: binary.BigEndian.Uint16(buf[off+2 : off+4]),
	}
	if int(t.Length) > len(buf)-off-TLVHeaderSize {
		return TLV{}, 0, fmt.Errorf("%w: need %d bytes, have %d", errShortTLV, t.Length, len(buf)-off-TLVHeaderSize)
	}
	end := off + TLVHeaderSize + int(t.Length)
	t.Value = buf[off+TLVHeaderSize : end]
	return t, TLVHeaderSize + int(t.Length), nil
}

// writeTLV writes a TLV into buf at off.
// Returns bytes written.
func writeTLV(buf []byte, off int, t TLV) int {
	binary.BigEndian.PutUint16(buf[off:off+2], t.Type)
	binary.BigEndian.PutUint16(buf[off+2:off+4], t.Length)
	copy(buf[off+TLVHeaderSize:], t.Value)
	return TLVHeaderSize + int(t.Length)
}

// DecodeTLVs parses all TLVs from buf[off:end].
func DecodeTLVs(buf []byte, off, end int) ([]TLV, error) {
	if off < 0 {
		return nil, errShortTLV
	}
	if end < off {
		return nil, errShortTLV
	}
	if end > len(buf) {
		return nil, errShortTLV
	}
	var tlvs []TLV
	for off < end {
		t, n, err := DecodeTLV(buf[:end], off)
		if err != nil {
			return tlvs, err
		}
		tlvs = append(tlvs, t)
		off += n
	}
	return tlvs, nil
}

// writeTLVs writes multiple TLVs into buf at off.
// Returns total bytes written.
func writeTLVs(buf []byte, off int, tlvs []TLV) int {
	total := 0
	for i := range tlvs {
		n := writeTLV(buf, off, tlvs[i])
		off += n
		total += n
	}
	return total
}

// maxTLVValueLen is the maximum value length a TLV can encode (uint16).
const maxTLVValueLen = 65535

// makeStringTLV creates a TLV with a string value.
// Strings longer than 65535 bytes are truncated to fit the uint16 length field.
func makeStringTLV(typ uint16, s string) TLV {
	if len(s) > maxTLVValueLen {
		s = s[:maxTLVValueLen]
	}
	return TLV{Type: typ, Length: uint16(len(s)), Value: []byte(s)}
}
