// RFC: standards/rfc/short/rfc7854.md
// Design: docs/architecture/plugin/plugin-relationships.md -- BMP message types
//
// Related: bmp.go -- plugin lifecycle and session handling
// Related: header.go -- common and per-peer header encode/decode
// Related: tlv.go -- TLV encode/decode

package bmp

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Peer Up fixed fields: LocalAddress(16) + LocalPort(2) + RemotePort(2) = 20.
const peerUpFixedSize = 20

// BGP message header size (marker + length + type).
const bgpHeaderSize = 19

// RFC 4271 Section 4: maximum BGP message size.
const bgpMaxMsgSize = 4096

var (
	errShortMsg     = errors.New("bmp: message too short")
	errBadMsgType   = errors.New("bmp: unknown message type")
	errShortPeerUp  = errors.New("bmp: peer up too short")
	errShortBGPOpen = errors.New("bmp: BGP OPEN too short")
)

// Initiation represents a BMP Initiation message (Type 4).
// RFC 7854 Section 4.3: no per-peer header.
type Initiation struct {
	TLVs []TLV
}

// Termination represents a BMP Termination message (Type 5).
// RFC 7854 Section 4.5: no per-peer header.
type Termination struct {
	TLVs []TLV
}

// PeerUp represents a BMP Peer Up Notification (Type 3).
// RFC 7854 Section 4.10.
type PeerUp struct {
	Peer            PeerHeader
	LocalAddress    [16]byte
	LocalPort       uint16
	RemotePort      uint16
	SentOpenMsg     []byte
	ReceivedOpenMsg []byte
	InfoTLVs        []TLV
}

// PeerDown represents a BMP Peer Down Notification (Type 2).
// RFC 7854 Section 4.9.
type PeerDown struct {
	Peer   PeerHeader
	Reason uint8
	Data   []byte // NOTIFICATION PDU or FSM event code, depending on reason
}

// Peer Down reason codes (RFC 7854 Section 4.9, and RFC 9069 Section 8.4 for
// reason 6).
const (
	PeerDownLocalNotify   uint8 = 1
	PeerDownLocalNoNotify uint8 = 2
	PeerDownRemoteNotify  uint8 = 3
	PeerDownRemoteNoData  uint8 = 4
	PeerDownDeconfigured  uint8 = 5
	// PeerDownTLVData is "Local system closed, TLV data follows". RFC 9069
	// Section 5.3: "The Peer Down notification MUST use reason code 6." It is
	// the reason of the Loc-RIB instance peer, which has no BGP session and so
	// no FSM event or NOTIFICATION to report.
	PeerDownTLVData uint8 = 6
)

// RouteMonitoring represents a BMP Route Monitoring message (Type 0).
// RFC 7854 Section 4.6: per-peer header + BGP UPDATE.
type RouteMonitoring struct {
	Peer      PeerHeader
	BGPUpdate []byte // raw BGP UPDATE message (including BGP header)
}

// statisticsReport represents a BMP Statistics Report (Type 1).
// RFC 7854 Section 4.8.
type statisticsReport struct {
	Peer  PeerHeader
	Stats []StatEntry
}

// StatEntry is a single statistics counter.
type StatEntry struct {
	Type  uint16
	Value []byte // 8 bytes (global) or 11 bytes (per-AFI/SAFI)
}

// routeMirroring represents a BMP Route Mirroring message (Type 6).
// RFC 7854 Section 4.7.
type routeMirroring struct {
	Peer PeerHeader
	TLVs []TLV
}

// DecodeMsg decodes a complete BMP message from buf.
// The buf must contain exactly one complete message (common header length bytes).
func DecodeMsg(buf []byte) (any, error) {
	ch, n, err := decodeCommonHeader(buf, 0)
	if err != nil {
		return nil, err
	}
	if ch.Length < CommonHeaderSize {
		return nil, fmt.Errorf("%w: header length %d is below %d", errShortMsg, ch.Length, CommonHeaderSize)
	}
	if uint64(ch.Length) > uint64(len(buf)) {
		return nil, fmt.Errorf("%w: header says %d, have %d", errShortMsg, ch.Length, len(buf))
	}
	if uint64(ch.Length) != uint64(len(buf)) {
		return nil, fmt.Errorf("bmp: trailing bytes after message of length %d", ch.Length)
	}
	end := int(ch.Length)
	off := n

	switch ch.Type {
	case MsgInitiation:
		return decodeInitiation(buf, off, end)
	case MsgTermination:
		return decodeTermination(buf, off, end)
	case MsgPeerUpNotify:
		return decodePeerUp(buf, off, end)
	case MsgPeerDownNotify:
		return decodePeerDown(buf, off, end)
	case MsgRouteMonitoring:
		return decodeRouteMonitoring(buf, off, end)
	case MsgStatisticsReport:
		return decodeStatisticsReport(buf, off, end)
	case MsgRouteMirroring:
		return decodeRouteMirroring(buf, off, end)
	}
	return nil, fmt.Errorf("%w: %d", errBadMsgType, ch.Type)
}

func decodeInitiation(buf []byte, off, end int) (*Initiation, error) {
	tlvs, err := DecodeTLVs(buf, off, end)
	if err != nil {
		return nil, fmt.Errorf("initiation: %w", err)
	}
	// RFC 7854 Section 4.3: "The sysDescr and sysName Information TLVs MUST be
	// sent, any others are optional." Their presence is independent of their values.
	var sysName, sysDescr bool
	for _, tlv := range tlvs {
		switch tlv.Type {
		case InitTLVSysName:
			sysName = true
		case InitTLVSysDescr:
			sysDescr = true
		}
	}
	if !sysName {
		return nil, errors.New("initiation: missing sysName TLV")
	}
	if !sysDescr {
		return nil, errors.New("initiation: missing sysDescr TLV")
	}
	return &Initiation{TLVs: tlvs}, nil
}

func decodeTermination(buf []byte, off, end int) (*Termination, error) {
	tlvs, err := DecodeTLVs(buf, off, end)
	if err != nil {
		return nil, fmt.Errorf("termination: %w", err)
	}
	// RFC 7854 Section 4.5: "Inclusion of this TLV is REQUIRED." Its Information
	// field contains a two-byte reason code, not the optional termination string.
	reason := false
	for _, tlv := range tlvs {
		if tlv.Type != TermTLVReason {
			continue
		}
		if len(tlv.Value) != 2 {
			return nil, errors.New("termination: Reason TLV must contain two bytes")
		}
		reason = true
	}
	if !reason {
		return nil, errors.New("termination: missing Reason TLV")
	}
	return &Termination{TLVs: tlvs}, nil
}

func decodePeerUp(buf []byte, off, end int) (*PeerUp, error) {
	peer, n, err := decodePeerHeader(buf, off)
	if err != nil {
		return nil, fmt.Errorf("peer up: %w", err)
	}
	off += n

	if end-off < peerUpFixedSize {
		return nil, fmt.Errorf("%w: need %d fixed bytes, have %d", errShortPeerUp, peerUpFixedSize, end-off)
	}

	pu := &PeerUp{Peer: peer}
	copy(pu.LocalAddress[:], buf[off:off+16])
	pu.LocalPort = binary.BigEndian.Uint16(buf[off+16 : off+18])
	pu.RemotePort = binary.BigEndian.Uint16(buf[off+18 : off+20])
	off += peerUpFixedSize

	// Both OPEN messages, for every peer type. RFC 7854 Section 4.10 defines the
	// Peer Up body as the fixed fields followed by the "Sent OPEN Message" and
	// the "Received OPEN Message", and RFC 9069 Section 5.2 keeps both for the
	// Loc-RIB Instance Peer: "Sent OPEN Message: This is a fabricated BGP OPEN
	// message", "Received OPEN Message: Repeat of the same sent OPEN message.
	// The duplication allows the BMP receiver to parse the expected received
	// OPEN message as defined in Section 4.10 of [RFC7854]."
	//
	// The Information TLVs are located by walking past both, so a decoder that
	// skipped them for Peer Type 3 read the first TLV out of the middle of an
	// OPEN. This one did until 2026-08-31, on a reading of Section 5.2 that the
	// section states the reverse of.

	// Sent OPEN: BGP header (19 bytes) + optional params.
	sentOpen, n, err := extractBGPOpen(buf, off, end)
	if err != nil {
		return nil, fmt.Errorf("peer up sent open: %w", err)
	}
	pu.SentOpenMsg = sentOpen
	off += n

	// Received OPEN.
	recvOpen, n, err := extractBGPOpen(buf, off, end)
	if err != nil {
		return nil, fmt.Errorf("peer up received open: %w", err)
	}
	pu.ReceivedOpenMsg = recvOpen
	off += n

	// Optional trailing TLVs (RFC 9736).
	if off < end {
		tlvs, err := DecodeTLVs(buf, off, end)
		if err != nil {
			return nil, fmt.Errorf("peer up info tlvs: %w", err)
		}
		pu.InfoTLVs = tlvs
	}

	return pu, nil
}

// extractBGPOpen extracts a BGP OPEN message from buf.
// Returns the raw bytes and number of bytes consumed.
func extractBGPOpen(buf []byte, off, end int) ([]byte, int, error) {
	if end-off < bgpHeaderSize {
		return nil, 0, fmt.Errorf("%w: need %d bytes for BGP header", errShortBGPOpen, bgpHeaderSize)
	}
	// BGP message length is at offset 16-17 (after 16-byte marker).
	msgLen := int(binary.BigEndian.Uint16(buf[off+16 : off+18]))
	if msgLen < bgpHeaderSize {
		return nil, 0, fmt.Errorf("%w: BGP length %d", errShortBGPOpen, msgLen)
	}
	// RFC 4271 Section 4: BGP messages are at most 4096 bytes.
	if msgLen > bgpMaxMsgSize {
		return nil, 0, fmt.Errorf("%w: BGP length %d exceeds max %d", errShortBGPOpen, msgLen, bgpMaxMsgSize)
	}
	if off+msgLen > end {
		return nil, 0, fmt.Errorf("%w: BGP OPEN %d bytes, only %d available", errShortBGPOpen, msgLen, end-off)
	}
	return buf[off : off+msgLen], msgLen, nil
}

func decodePeerDown(buf []byte, off, end int) (*PeerDown, error) {
	peer, n, err := decodePeerHeader(buf, off)
	if err != nil {
		return nil, fmt.Errorf("peer down: %w", err)
	}
	off += n

	if off >= end {
		return nil, fmt.Errorf("%w: no reason byte", errShortMsg)
	}

	pd := &PeerDown{
		Peer:   peer,
		Reason: buf[off],
	}
	off++

	if off < end {
		pd.Data = buf[off:end]
	}

	return pd, nil
}

func decodeRouteMonitoring(buf []byte, off, end int) (*RouteMonitoring, error) {
	peer, n, err := decodePeerHeader(buf, off)
	if err != nil {
		return nil, fmt.Errorf("route monitoring: %w", err)
	}
	off += n

	return &RouteMonitoring{
		Peer:      peer,
		BGPUpdate: buf[off:end],
	}, nil
}

func decodeStatisticsReport(buf []byte, off, end int) (*statisticsReport, error) {
	peer, n, err := decodePeerHeader(buf, off)
	if err != nil {
		return nil, fmt.Errorf("statistics report: %w", err)
	}
	off += n

	// Stats count (4 bytes).
	if end-off < 4 {
		return nil, fmt.Errorf("%w: no stats count", errShortMsg)
	}
	count := binary.BigEndian.Uint32(buf[off : off+4])
	off += 4
	if count == 0 {
		return nil, errors.New("statistics report: no statistics")
	}

	// Each stat needs a TLV header, bounding both allocation and the decode loop.
	if uint64(count) > uint64(end-off)/TLVHeaderSize {
		return nil, fmt.Errorf("%w: stats count %d exceeds message", errShortMsg, count)
	}
	stats := make([]StatEntry, 0, int(count))
	for i := range count {
		if end-off < TLVHeaderSize {
			return nil, fmt.Errorf("%w: stat entry %d truncated", errShortMsg, i)
		}
		se := StatEntry{
			Type: binary.BigEndian.Uint16(buf[off : off+2]),
		}
		length := binary.BigEndian.Uint16(buf[off+2 : off+4])
		off += TLVHeaderSize
		if off+int(length) > end {
			return nil, fmt.Errorf("%w: stat value %d truncated", errShortMsg, i)
		}
		se.Value = buf[off : off+int(length)]
		off += int(length)
		stats = append(stats, se)
	}
	if off != end {
		return nil, errors.New("statistics report: trailing data after statistics")
	}

	return &statisticsReport{Peer: peer, Stats: stats}, nil
}

func decodeRouteMirroring(buf []byte, off, end int) (*routeMirroring, error) {
	peer, n, err := decodePeerHeader(buf, off)
	if err != nil {
		return nil, fmt.Errorf("route mirroring: %w", err)
	}
	off += n

	tlvs, err := DecodeTLVs(buf, off, end)
	if err != nil {
		return nil, fmt.Errorf("route mirroring: %w", err)
	}
	// RFC 7854 Section 4.7: "If the BGP Message TLV occurs in the Route Mirroring
	// message, it MUST occur last in the list of TLVs." For Errored PDU:
	// "A BGP Message TLV MUST also occur in the TLV list."
	// The PDU itself may be malformed; it is evidence of the reported error.
	var bgpMessage, erroredPDU bool
	for i, tlv := range tlvs {
		switch tlv.Type {
		case MirrorTLVBGPMsg:
			if i != len(tlvs)-1 {
				return nil, errors.New("route mirroring: BGP Message TLV is not last")
			}
			bgpMessage = true
		case MirrorTLVInformation:
			if len(tlv.Value) != 2 {
				return nil, errors.New("route mirroring: Information TLV must contain two bytes")
			}
			if binary.BigEndian.Uint16(tlv.Value) == MirrorInfoErroredPDU {
				erroredPDU = true
			}
		}
	}
	if erroredPDU {
		if !bgpMessage {
			return nil, errors.New("route mirroring: Errored PDU requires a BGP Message TLV")
		}
	}
	return &routeMirroring{Peer: peer, TLVs: tlvs}, nil
}

// --- Encoding ---

// writeInitiation writes a complete Initiation message into buf at off.
// Returns total bytes written.
//
//nolint:unparam // buffer-first wire contract write(buf, off) int (ai/rules/performance.md): off says how far the caller's pooled buffer is already filled, and it is what the skip-and-backfill start position is taken from. writeTLVs, writePeerUp and WriteCommonHeader take the same pair. sender.go passes 0 because it sends one BMP message per buffer
func writeInitiation(buf []byte, off int, init *Initiation) int {
	// Skip-and-backfill: reserve common header, write payload, backfill length.
	start := off
	off += CommonHeaderSize
	off += writeTLVs(buf, off, init.TLVs)
	totalLen := off - start
	WriteCommonHeader(buf, start, CommonHeader{Version: Version, Length: uint32(totalLen), Type: MsgInitiation})
	return totalLen
}

// writeTermination writes a complete Termination message into buf at off.
// Returns total bytes written.
//
//nolint:unparam // buffer-first wire contract write(buf, off) int (ai/rules/performance.md): off says how far the caller's pooled buffer is already filled, and it is what the skip-and-backfill start position is taken from. writeTLVs, writePeerUp and WriteCommonHeader take the same pair. sender.go passes 0 because it sends one BMP message per buffer
func writeTermination(buf []byte, off int, term *Termination) int {
	start := off
	off += CommonHeaderSize
	off += writeTLVs(buf, off, term.TLVs)
	totalLen := off - start
	WriteCommonHeader(buf, start, CommonHeader{Version: Version, Length: uint32(totalLen), Type: MsgTermination})
	return totalLen
}

// writePeerUp writes a complete Peer Up message into buf at off.
// Returns total bytes written.
//
//nolint:unparam // buffer-first wire contract write(buf, off) int (ai/rules/performance.md): off says how far the caller's pooled buffer is already filled, and it is what the skip-and-backfill start position is taken from. writeTLVs, writeInitiation and WriteCommonHeader take the same pair. sender.go passes 0 because it sends one BMP message per buffer
func writePeerUp(buf []byte, off int, pu *PeerUp) int {
	start := off
	off += CommonHeaderSize
	off += writePeerHeader(buf, off, pu.Peer)

	copy(buf[off:off+16], pu.LocalAddress[:])
	binary.BigEndian.PutUint16(buf[off+16:off+18], pu.LocalPort)
	binary.BigEndian.PutUint16(buf[off+18:off+20], pu.RemotePort)
	off += peerUpFixedSize

	copy(buf[off:], pu.SentOpenMsg)
	off += len(pu.SentOpenMsg)

	copy(buf[off:], pu.ReceivedOpenMsg)
	off += len(pu.ReceivedOpenMsg)

	if len(pu.InfoTLVs) > 0 {
		off += writeTLVs(buf, off, pu.InfoTLVs)
	}

	totalLen := off - start
	WriteCommonHeader(buf, start, CommonHeader{Version: Version, Length: uint32(totalLen), Type: MsgPeerUpNotify})
	return totalLen
}

// writePeerDown writes a complete Peer Down message into buf at off.
// Returns total bytes written.
//
//nolint:unparam // buffer-first wire contract write(buf, off) int (ai/rules/performance.md): off says how far the caller's pooled buffer is already filled, and it is what the skip-and-backfill start position is taken from. writeTLVs, writePeerUp and WriteCommonHeader take the same pair. sender.go passes 0 because it sends one BMP message per buffer
func writePeerDown(buf []byte, off int, pd *PeerDown) int {
	start := off
	off += CommonHeaderSize
	off += writePeerHeader(buf, off, pd.Peer)
	buf[off] = pd.Reason
	off++
	if len(pd.Data) > 0 {
		copy(buf[off:], pd.Data)
		off += len(pd.Data)
	}
	totalLen := off - start
	WriteCommonHeader(buf, start, CommonHeader{Version: Version, Length: uint32(totalLen), Type: MsgPeerDownNotify})
	return totalLen
}

// writeRouteMonitoring writes a complete Route Monitoring message into buf at off.
// Returns total bytes written.
func writeRouteMonitoring(buf []byte, off int, rm *RouteMonitoring) int { //nolint:unparam // off is the buffer-first WriteTo(buf, off) contract every BMP writer shares
	start := off
	off += CommonHeaderSize
	off += writePeerHeader(buf, off, rm.Peer)
	copy(buf[off:], rm.BGPUpdate)
	off += len(rm.BGPUpdate)
	totalLen := off - start
	WriteCommonHeader(buf, start, CommonHeader{Version: Version, Length: uint32(totalLen), Type: MsgRouteMonitoring})
	return totalLen
}

// writeStatisticsReport writes a complete Statistics Report into buf at off.
// Returns total bytes written.
//
//nolint:unparam // buffer-first wire contract write(buf, off) int (ai/rules/performance.md): off says how far the caller's pooled buffer is already filled, and it is what the skip-and-backfill start position is taken from. writeTLVs, writePeerUp and WriteCommonHeader take the same pair. sender.go passes 0 because it sends one BMP message per buffer
func writeStatisticsReport(buf []byte, off int, sr *statisticsReport) int {
	start := off
	off += CommonHeaderSize
	off += writePeerHeader(buf, off, sr.Peer)

	// Stats count.
	binary.BigEndian.PutUint32(buf[off:off+4], uint32(len(sr.Stats)))
	off += 4

	for i := range sr.Stats {
		binary.BigEndian.PutUint16(buf[off:off+2], sr.Stats[i].Type)
		binary.BigEndian.PutUint16(buf[off+2:off+4], uint16(len(sr.Stats[i].Value)))
		copy(buf[off+4:], sr.Stats[i].Value)
		off += TLVHeaderSize + len(sr.Stats[i].Value)
	}

	totalLen := off - start
	WriteCommonHeader(buf, start, CommonHeader{Version: Version, Length: uint32(totalLen), Type: MsgStatisticsReport})
	return totalLen
}

// writeRouteMirroring writes a complete Route Mirroring message into buf at off.
// Returns total bytes written.
//
//nolint:unparam // buffer-first wire contract write(buf, off) int (ai/rules/performance.md): off says how far the caller's pooled buffer is already filled, and it is what the skip-and-backfill start position is taken from. writeTLVs, writePeerUp and WriteCommonHeader take the same pair. sender.go passes 0 because it sends one BMP message per buffer
func writeRouteMirroring(buf []byte, off int, rm *routeMirroring) int {
	start := off
	off += CommonHeaderSize
	off += writePeerHeader(buf, off, rm.Peer)
	off += writeTLVs(buf, off, rm.TLVs)
	totalLen := off - start
	WriteCommonHeader(buf, start, CommonHeader{Version: Version, Length: uint32(totalLen), Type: MsgRouteMirroring})
	return totalLen
}
