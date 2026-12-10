// Design: docs/architecture/core-design.md -- BMP wire format
//
// Related: bmp.go -- plugin lifecycle and session handling
// Related: tlv.go -- TLV encode/decode
// Related: msg.go -- message type encode/decode

package bmp

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// RFC 7854 Section 4.1: Common Header.
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+
//	|    Version    |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                        Message Length                         |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   Msg. Type   |
//	+-+-+-+-+-+-+-+-+

const (
	Version          = 3
	CommonHeaderSize = 6
	PeerHeaderSize   = 42
	DefaultPort      = 11019
)

// Message types (RFC 7854 Section 4).
const (
	MsgRouteMonitoring  uint8 = 0
	MsgStatisticsReport uint8 = 1
	MsgPeerDownNotify   uint8 = 2
	MsgPeerUpNotify     uint8 = 3
	MsgInitiation       uint8 = 4
	MsgTermination      uint8 = 5
	MsgRouteMirroring   uint8 = 6
)

// Peer types (RFC 7854 Section 4.2).
const (
	PeerTypeGlobal uint8 = 0
	PeerTypeL3VPN  uint8 = 1
	PeerTypeLocal  uint8 = 2
	PeerTypeLocRIB uint8 = 3
)

// Peer flags (RFC 7854 Section 4.2, RFC 8671, RFC 9069).
const (
	PeerFlagV uint8 = 1 << 7 // IPv6
	PeerFlagL uint8 = 1 << 6 // post-policy
	PeerFlagA uint8 = 1 << 5 // 2-byte AS (legacy)
	PeerFlagO uint8 = 1 << 4 // Adj-RIB-Out (RFC 8671)
)

var (
	errShortHeader = errors.New("bmp: common header too short")
	errBadVersion  = errors.New("bmp: unsupported version")
	errShortPeer   = errors.New("bmp: per-peer header too short")
)

// CommonHeader is the 6-byte BMP common header.
type CommonHeader struct {
	Version uint8
	Length  uint32
	Type    uint8
}

// decodeCommonHeader parses a CommonHeader from buf at the given offset.
// Returns the number of bytes consumed (always CommonHeaderSize on success).
//
//nolint:unparam // (buf, off) is the codec contract of this package, shared with decodePeerHeader, WriteCommonHeader and writePeerHeader: a decoder reads at an offset in the caller's read buffer, so no step reslices or copies. decodePeerHeader receives non-zero offsets from msg.go; the common header reads at 0 because it starts the message
func decodeCommonHeader(buf []byte, off int) (CommonHeader, int, error) {
	if len(buf)-off < CommonHeaderSize {
		return CommonHeader{}, 0, errShortHeader
	}
	h := CommonHeader{
		Version: buf[off],
		Length:  binary.BigEndian.Uint32(buf[off+1 : off+5]),
		Type:    buf[off+5],
	}
	if h.Version != Version {
		return CommonHeader{}, 0, fmt.Errorf("%w: got %d", errBadVersion, h.Version)
	}
	return h, CommonHeaderSize, nil
}

// WriteCommonHeader writes a CommonHeader into buf at off.
// Returns the number of bytes written (always CommonHeaderSize).
func WriteCommonHeader(buf []byte, off int, h CommonHeader) int {
	buf[off] = h.Version
	binary.BigEndian.PutUint32(buf[off+1:off+5], h.Length)
	buf[off+5] = h.Type
	return CommonHeaderSize
}

// PeerHeader is the 42-byte BMP per-peer header.
//
// RFC 7854 Section 4.2:
//
//	Peer Type (1) + Flags (1) + Peer Distinguisher (8) +
//	Peer Address (16) + Peer AS (4) + Peer BGP ID (4) +
//	Timestamp seconds (4) + Timestamp microseconds (4) = 42 bytes.
type PeerHeader struct {
	PeerType      uint8
	Flags         uint8
	Distinguisher uint64
	Address       [16]byte // IPv4 occupies the final four octets; first twelve are zero.
	PeerAS        uint32
	PeerBGPID     uint32
	TimestampSec  uint32
	TimestampUsec uint32
}

// IsIPv6 returns true if the V flag is set (and peer type is not Loc-RIB).
func (h *PeerHeader) IsIPv6() bool {
	return h.PeerType != PeerTypeLocRIB && h.Flags&PeerFlagV != 0
}

// isPostPolicy returns true if the L flag is set.
func (h *PeerHeader) isPostPolicy() bool {
	return h.Flags&PeerFlagL != 0
}

// is2ByteAS returns true if the A flag is set (legacy 2-byte ASN).
func (h *PeerHeader) is2ByteAS() bool {
	return h.Flags&PeerFlagA != 0
}

// isAdjRIBOut returns true if the O flag is set (RFC 8671).
func (h *PeerHeader) isAdjRIBOut() bool {
	return h.Flags&PeerFlagO != 0
}

// asPathASN4 answers whether the UPDATE a Route Monitoring message carries
// encodes AS_PATH and AGGREGATOR with four-octet AS numbers.
//
// RFC 7854 Section 4.2: "The A flag, if set to 1, indicates that the message
// is formatted using the legacy 2-byte AS_PATH format.  If set to 0, the
// message is formatted using the 4-byte AS_PATH format [RFC6793]."
//
// A Loc-RIB Instance Peer has no A flag: RFC 9069 Section 4.2 defines only
// the F flag for it, and of the other bits says "They MUST be transmitted as
// 0, and their values MUST be ignored on receipt." Its bit 5 is therefore
// ignored and its UPDATEs read as four-octet.
func (h *PeerHeader) asPathASN4() bool {
	if h.PeerType == PeerTypeLocRIB {
		return true
	}
	return !h.is2ByteAS()
}

// ribFeed names one of the route streams a monitored router multiplexes for
// one peer on a BMP session. Each is stored under its own RIB key
// (bmpCompositeKey), so one stream never overwrites another's routes.
type ribFeed uint8

const (
	ribFeedUnspecified ribFeed = iota
	// ribFeedAdjRIBInPrePolicy is L=0, O=0: what the peer sent, before inbound policy.
	ribFeedAdjRIBInPrePolicy
	// ribFeedAdjRIBInPostPolicy is L=1, O=0: the peer's routes after inbound policy.
	ribFeedAdjRIBInPostPolicy
	// ribFeedAdjRIBOutPrePolicy is L=0, O=1 (RFC 8671 Section 5.2): routes
	// for the peer before outbound policy.
	ribFeedAdjRIBOutPrePolicy
	// ribFeedAdjRIBOutPostPolicy is L=1, O=1 (RFC 8671 Section 5.1): what was
	// sent to the peer.
	ribFeedAdjRIBOutPostPolicy
	// ribFeedLocRIB is the one stream of a Loc-RIB Instance Peer (RFC 9069),
	// whose header has no L or O flag.
	ribFeedLocRIB
)

// ribFeedNames is the one declaration of each feed's name: the JSON value
// `show bmp | peers` reports, and the RIB key suffix bmpCompositeKey appends.
var ribFeedNames = [...]string{
	ribFeedUnspecified:         "unspecified",
	ribFeedAdjRIBInPrePolicy:   "adj-rib-in-pre-policy",
	ribFeedAdjRIBInPostPolicy:  "adj-rib-in-post-policy",
	ribFeedAdjRIBOutPrePolicy:  "adj-rib-out-pre-policy",
	ribFeedAdjRIBOutPostPolicy: "adj-rib-out-post-policy",
	ribFeedLocRIB:              "loc-rib",
}

// String answers the feed's name, for a human and for the JSON a command
// returns. Code compares the typed value, never this text.
func (f ribFeed) String() string {
	if int(f) < len(ribFeedNames) {
		return ribFeedNames[f]
	}
	return ribFeedNames[ribFeedUnspecified]
}

// MarshalText makes a feed encode as its name in JSON.
func (f ribFeed) MarshalText() ([]byte, error) {
	return []byte(f.String()), nil
}

// UnmarshalText reads a feed back from its name, refusing a name no feed has.
func (f *ribFeed) UnmarshalText(text []byte) error {
	for i, name := range ribFeedNames {
		if ribFeed(i) != ribFeedUnspecified && name == string(text) {
			*f = ribFeed(i)
			return nil
		}
	}
	return fmt.Errorf("bmp: unknown RIB feed %q", text)
}

// adjRIBFeeds lists, in display order, the feeds of a peer that is not a
// Loc-RIB Instance Peer. A Peer Down withdraws every one of them.
var adjRIBFeeds = [...]ribFeed{
	ribFeedAdjRIBInPrePolicy,
	ribFeedAdjRIBInPostPolicy,
	ribFeedAdjRIBOutPrePolicy,
	ribFeedAdjRIBOutPostPolicy,
}

// ribFeed answers which stream a Route Monitoring message belongs to.
//
// RFC 7854 Section 5: "When an implementation chooses to send both pre- and
// post-policy routes, it is effectively multiplexing two update streams onto
// the BMP session.  The streams are distinguished by their L flags."
// RFC 8671 Section 4: "The O flag indicates Adj-RIB-In if set to 0 and
// Adj-RIB-Out if set to 1."
// A Loc-RIB Instance Peer carries neither flag (RFC 9069 Section 4.2), so it
// has one stream.
func (h *PeerHeader) ribFeed() ribFeed {
	if h.PeerType == PeerTypeLocRIB {
		return ribFeedLocRIB
	}
	if h.isAdjRIBOut() {
		if h.isPostPolicy() {
			return ribFeedAdjRIBOutPostPolicy
		}
		return ribFeedAdjRIBOutPrePolicy
	}
	if h.isPostPolicy() {
		return ribFeedAdjRIBInPostPolicy
	}
	return ribFeedAdjRIBInPrePolicy
}

// decodePeerHeader parses a PeerHeader from buf at the given offset.
// Returns the number of bytes consumed (always PeerHeaderSize on success).
func decodePeerHeader(buf []byte, off int) (PeerHeader, int, error) {
	if len(buf)-off < PeerHeaderSize {
		return PeerHeader{}, 0, errShortPeer
	}
	p := PeerHeader{
		PeerType:      buf[off],
		Flags:         buf[off+1],
		Distinguisher: binary.BigEndian.Uint64(buf[off+2 : off+10]),
		PeerAS:        binary.BigEndian.Uint32(buf[off+26 : off+30]),
		PeerBGPID:     binary.BigEndian.Uint32(buf[off+30 : off+34]),
		TimestampSec:  binary.BigEndian.Uint32(buf[off+34 : off+38]),
		TimestampUsec: binary.BigEndian.Uint32(buf[off+38 : off+42]),
	}
	copy(p.Address[:], buf[off+10:off+26])
	return p, PeerHeaderSize, nil
}

// writePeerHeader writes a PeerHeader into buf at off.
// Returns the number of bytes written (always PeerHeaderSize).
func writePeerHeader(buf []byte, off int, p PeerHeader) int {
	buf[off] = p.PeerType
	buf[off+1] = p.Flags
	binary.BigEndian.PutUint64(buf[off+2:off+10], p.Distinguisher)
	copy(buf[off+10:off+26], p.Address[:])
	binary.BigEndian.PutUint32(buf[off+26:off+30], p.PeerAS)
	binary.BigEndian.PutUint32(buf[off+30:off+34], p.PeerBGPID)
	binary.BigEndian.PutUint32(buf[off+34:off+38], p.TimestampSec)
	binary.BigEndian.PutUint32(buf[off+38:off+42], p.TimestampUsec)
	return PeerHeaderSize
}

// hasPeerHeader returns true if the message type includes a per-peer header.
// RFC 7854: Initiation (4) and Termination (5) have no per-peer header.
func hasPeerHeader(msgType uint8) bool {
	return msgType != MsgInitiation && msgType != MsgTermination
}
