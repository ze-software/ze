// Design: docs/architecture/testing/interop.md -- RSVP-TE and multi-label MPLS wire codecs for real VPP proofs
// Overview: vppifacersvpte.go -- rsvpte-transit-swap scenario driving these helpers

package testdeployment

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// matchRSVPWireFrame reports whether frame is an Ethernet/IPv4 protocol-46 RSVP
// packet whose RSVP version is 1 and common-header MsgType equals wantMsgType.
func matchRSVPWireFrame(frame []byte, wantMsgType uint8) bool {
	if wantMsgType == 0 {
		return false
	}
	if len(frame) < 14+20+rsvpWireHdrLen {
		return false
	}
	if binary.BigEndian.Uint16(frame[12:14]) != ethTypeIPv4 {
		return false
	}
	ip := frame[14:]
	if ip[0]>>4 != 4 {
		return false
	}
	ihl := int(ip[0]&0x0f) * 4
	if ihl < 20 {
		return false
	}
	total := int(binary.BigEndian.Uint16(ip[2:4]))
	if total < ihl+rsvpWireHdrLen {
		return false
	}
	if total > len(ip) {
		return false
	}
	if ip[9] != rsvpWireIPProto {
		return false
	}
	rsvp := ip[ihl:total]
	if rsvp[0]>>4 != rsvpWireVersion {
		return false
	}
	return rsvp[1] == wantMsgType
}

// buildRSVPPathFrame encodes a raw Ethernet/IPv4 Router Alert RSVP PATH frame
// for the rsvpte-transit-swap topology from peerA toward egress 10.91.9.1.
func buildRSVPPathFrame() ([]byte, error) {
	rsvp := buildRSVPPathPayload()
	return wrapRSVPEtherIPv4(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, true, rsvp)
}

// buildRSVPResvFrame encodes a raw Ethernet/IPv4 RSVP RESV frame advertising
// label from peerB back to Ze's dn0 interface address 10.91.2.1.
func buildRSVPResvFrame(label uint32) ([]byte, error) {
	if label < mplsLabelMin {
		return nil, fmt.Errorf("RESV label %d out of range (%d..%d)", label, mplsLabelMin, mplsLabelMax)
	}
	if label > mplsLabelMax {
		return nil, fmt.Errorf("RESV label %d out of range (%d..%d)", label, mplsLabelMin, mplsLabelMax)
	}
	rsvp := buildRSVPResvPayload(label)
	return wrapRSVPEtherIPv4(rsvpteVPPDnMACBytes, rsvptePeerDnMACBytes, rsvptePeerDnIPBytes, rsvpteDnLocalBytes, false, rsvp)
}

// buildRSVPPathTearFrame encodes a raw Ethernet/IPv4 Router Alert RSVP
// PathTear frame matching the PATH originated by peerA.
func buildRSVPPathTearFrame() ([]byte, error) {
	rsvp := buildRSVPPathTearPayload()
	return wrapRSVPEtherIPv4(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, true, rsvp)
}

func wrapRSVPEtherIPv4(dstMAC, srcMAC [6]byte, srcIP, dstIP [4]byte, routerAlert bool, rsvp []byte) ([]byte, error) {
	if len(rsvp) < rsvpWireHdrLen {
		return nil, fmt.Errorf("RSVP payload too short: %d bytes", len(rsvp))
	}
	ihl := 20
	if routerAlert {
		ihl = 24
	}
	total := ihl + len(rsvp)
	if total > 65535 {
		return nil, fmt.Errorf("IPv4 RSVP packet length %d overflows uint16", total)
	}
	frame := make([]byte, 14+total)
	copy(frame[0:6], dstMAC[:])
	copy(frame[6:12], srcMAC[:])
	binary.BigEndian.PutUint16(frame[12:14], ethTypeIPv4)

	ip := frame[14 : 14+ihl]
	ip[0] = byte(4<<4 | (ihl / 4))
	binary.BigEndian.PutUint16(ip[2:4], uint16(total))
	binary.BigEndian.PutUint16(ip[4:6], 1)
	ip[8] = rsvpteOuterTTL
	ip[9] = rsvpWireIPProto
	copy(ip[12:16], srcIP[:])
	copy(ip[16:20], dstIP[:])
	if routerAlert {
		ip[20] = 0x94
		ip[21] = 0x04
	}
	binary.BigEndian.PutUint16(ip[10:12], ipv4HeaderChecksum(ip))
	copy(frame[14+ihl:], rsvp)
	return frame, nil
}

func buildRSVPPathPayload() []byte {
	msg := make([]byte, 0, 128)
	msg = append(msg, make([]byte, rsvpWireHdrLen)...)
	msg = appendRSVPSession(msg, rsvpteEgressIPBytes, rsvpteTunnelID, rsvptePeerUpIPBytes)
	msg = appendRSVPHop(msg, rsvptePeerUpIPBytes, 0)
	msg = appendRSVPTimeValues(msg, rsvpteRefreshMS)
	msg = appendRSVPERO(msg, [][4]byte{rsvpteUpLocalBytes, rsvptePeerDnIPBytes, rsvpteEgressIPBytes})
	msg = appendRSVPLabelRequest(msg, rsvpETHL3PIDIPv4)
	msg = appendRSVPSenderIdentity(msg, rsvpClassSenderTmpl, rsvptePeerUpIPBytes, rsvpteLSPID)
	msg = appendRSVPFlowSpec(msg, rsvpClassSenderTSpec, rsvpServiceGeneral)
	return finalizeRSVPMessage(msg, rsvpWireMsgPath, rsvpteOuterTTL)
}

func buildRSVPResvPayload(label uint32) []byte {
	msg := make([]byte, 0, 128)
	msg = append(msg, make([]byte, rsvpWireHdrLen)...)
	msg = appendRSVPSession(msg, rsvpteEgressIPBytes, rsvpteTunnelID, rsvptePeerUpIPBytes)
	msg = appendRSVPHop(msg, rsvptePeerDnIPBytes, 0)
	msg = appendRSVPTimeValues(msg, rsvpteRefreshMS)
	msg = appendRSVPStyle(msg, rsvpStyleFF)
	msg = appendRSVPFlowSpec(msg, rsvpClassFlowSpec, rsvpServiceCtrlLoad)
	msg = appendRSVPSenderIdentity(msg, rsvpClassFilterSpec, rsvptePeerUpIPBytes, rsvpteLSPID)
	msg = appendRSVPLabel(msg, label)
	return finalizeRSVPMessage(msg, rsvpWireMsgResv, rsvpteOuterTTL)
}

func buildRSVPPathTearPayload() []byte {
	msg := make([]byte, 0, 96)
	msg = append(msg, make([]byte, rsvpWireHdrLen)...)
	msg = appendRSVPSession(msg, rsvpteEgressIPBytes, rsvpteTunnelID, rsvptePeerUpIPBytes)
	msg = appendRSVPHop(msg, rsvptePeerUpIPBytes, 0)
	msg = appendRSVPSenderIdentity(msg, rsvpClassSenderTmpl, rsvptePeerUpIPBytes, rsvpteLSPID)
	msg = appendRSVPFlowSpec(msg, rsvpClassSenderTSpec, rsvpServiceGeneral)
	return finalizeRSVPMessage(msg, rsvpWireMsgPathTear, rsvpteOuterTTL)
}

func finalizeRSVPMessage(msg []byte, msgType, ttl uint8) []byte {
	msg[0] = rsvpWireVersion << 4
	msg[1] = msgType
	msg[2] = 0
	msg[3] = 0
	msg[4] = ttl
	msg[5] = 0
	binary.BigEndian.PutUint16(msg[6:8], uint16(len(msg)))
	binary.BigEndian.PutUint16(msg[2:4], rsvpInternetChecksum(msg))
	return msg
}

func rsvpInternetChecksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(b[i])<<8 | uint32(b[i+1])
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func appendRSVPObjectHeader(buf []byte, length uint16, classNum, cType uint8) []byte {
	var hdr [rsvpObjHdrLen]byte
	binary.BigEndian.PutUint16(hdr[0:2], length)
	hdr[2] = classNum
	hdr[3] = cType
	return append(buf, hdr[:]...)
}

func appendRSVPSession(buf []byte, endpoint [4]byte, tunnelID uint16, extTunnelID [4]byte) []byte {
	buf = appendRSVPObjectHeader(buf, 16, rsvpClassSession, 7)
	buf = append(buf, endpoint[:]...)
	buf = append(buf, 0, 0, byte(tunnelID>>8), byte(tunnelID))
	return append(buf, extTunnelID[:]...)
}

func appendRSVPHop(buf []byte, nextHop [4]byte, lih uint32) []byte {
	buf = appendRSVPObjectHeader(buf, 12, rsvpClassHop, 1)
	buf = append(buf, nextHop[:]...)
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], lih)
	return append(buf, b[:]...)
}

func appendRSVPTimeValues(buf []byte, refreshMS uint32) []byte {
	buf = appendRSVPObjectHeader(buf, 8, rsvpClassTimeValues, 1)
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], refreshMS)
	return append(buf, b[:]...)
}

func appendRSVPERO(buf []byte, strictHops [][4]byte) []byte {
	objLen := uint16(rsvpObjHdrLen + len(strictHops)*8)
	buf = appendRSVPObjectHeader(buf, objLen, rsvpClassERO, 1)
	for _, hop := range strictHops {
		buf = append(buf, 1, 8, hop[0], hop[1], hop[2], hop[3], 32, 0)
	}
	return buf
}

func appendRSVPLabelRequest(buf []byte, l3pid uint16) []byte {
	buf = appendRSVPObjectHeader(buf, 8, rsvpClassLabelRequest, 1)
	return append(buf, 0, 0, byte(l3pid>>8), byte(l3pid))
}

func appendRSVPSenderIdentity(buf []byte, classNum uint8, addr [4]byte, lspID uint16) []byte {
	buf = appendRSVPObjectHeader(buf, 12, classNum, 7)
	buf = append(buf, addr[:]...)
	return append(buf, 0, 0, byte(lspID>>8), byte(lspID))
}

func appendRSVPStyle(buf []byte, style uint32) []byte {
	buf = appendRSVPObjectHeader(buf, 8, rsvpClassStyle, 1)
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], style)
	return append(buf, b[:]...)
}

func appendRSVPLabel(buf []byte, label uint32) []byte {
	buf = appendRSVPObjectHeader(buf, 8, rsvpClassLabel, 1)
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], label)
	return append(buf, b[:]...)
}

func appendRSVPFlowSpec(buf []byte, classNum, service uint8) []byte {
	buf = appendRSVPObjectHeader(buf, 36, classNum, 2)
	var body [32]byte
	binary.BigEndian.PutUint16(body[2:4], 7)
	body[4] = service
	binary.BigEndian.PutUint16(body[6:8], 6)
	body[8] = 127
	binary.BigEndian.PutUint16(body[10:12], 5)
	binary.BigEndian.PutUint32(body[12:16], math.Float32bits(125000))
	binary.BigEndian.PutUint32(body[16:20], math.Float32bits(1000))
	binary.BigEndian.PutUint32(body[20:24], math.Float32bits(125000))
	binary.BigEndian.PutUint32(body[24:28], 64)
	binary.BigEndian.PutUint32(body[28:32], 1500)
	return append(buf, body[:]...)
}

// decodeRSVPWireFrame parses an Ethernet/IPv4 protocol-46 RSVP frame from raw
// wire bytes and validates its IPv4 and RSVP headers and checksums.
func decodeRSVPWireFrame(frame []byte) (decodedRSVPWire, error) {
	if len(frame) < 14+20+rsvpWireHdrLen {
		return decodedRSVPWire{}, fmt.Errorf("frame too short for RSVP: %d bytes", len(frame))
	}
	if ethType := binary.BigEndian.Uint16(frame[12:14]); ethType != ethTypeIPv4 {
		return decodedRSVPWire{}, fmt.Errorf("unexpected EtherType 0x%04x, want 0x0800", ethType)
	}
	ip := frame[14:]
	if ip[0]>>4 != 4 {
		return decodedRSVPWire{}, fmt.Errorf("unexpected IP version %d, want 4", ip[0]>>4)
	}
	ihl := int(ip[0]&0x0f) * 4
	if ihl < 20 {
		return decodedRSVPWire{}, fmt.Errorf("invalid IPv4 header length %d", ihl)
	}
	total := int(binary.BigEndian.Uint16(ip[2:4]))
	if total < ihl+rsvpWireHdrLen {
		return decodedRSVPWire{}, fmt.Errorf("IPv4 total length %d too small for IHL %d + RSVP", total, ihl)
	}
	if total > len(ip) {
		return decodedRSVPWire{}, fmt.Errorf("IPv4 total length %d exceeds frame payload %d", total, len(ip))
	}
	if ip[9] != rsvpWireIPProto {
		return decodedRSVPWire{}, fmt.Errorf("unexpected IP protocol %d, want 46", ip[9])
	}
	if csum := ipv4HeaderChecksum(ip[:ihl]); csum != 0 {
		return decodedRSVPWire{}, fmt.Errorf("invalid IPv4 header checksum remainder 0x%04x", csum)
	}

	out := decodedRSVPWire{
		srcIP:          netip.AddrFrom4([4]byte(ip[12:16])),
		dstIP:          netip.AddrFrom4([4]byte(ip[16:20])),
		ipTTL:          ip[8],
		hasRouterAlert: ipv4HasRouterAlert(ip[20:ihl]),
	}
	rsvp := ip[ihl:total]
	if rsvp[0]>>4 != rsvpWireVersion {
		return decodedRSVPWire{}, fmt.Errorf("unexpected RSVP version %d, want 1", rsvp[0]>>4)
	}
	rsvpLen := int(binary.BigEndian.Uint16(rsvp[6:8]))
	if rsvpLen < rsvpWireHdrLen {
		return decodedRSVPWire{}, fmt.Errorf("RSVP length %d smaller than header", rsvpLen)
	}
	if rsvpLen%4 != 0 {
		return decodedRSVPWire{}, fmt.Errorf("RSVP length %d not a multiple of 4", rsvpLen)
	}
	if rsvpLen > len(rsvp) {
		return decodedRSVPWire{}, fmt.Errorf("RSVP length %d exceeds payload %d", rsvpLen, len(rsvp))
	}
	if binary.BigEndian.Uint16(rsvp[2:4]) != 0 {
		if sum := rsvpInternetChecksum(rsvp[:rsvpLen]); sum != 0 {
			return decodedRSVPWire{}, fmt.Errorf("invalid RSVP checksum remainder 0x%04x", sum)
		}
	}
	out.msgType = rsvp[1]
	out.rsvpTTL = rsvp[4]

	for off := rsvpWireHdrLen; off < rsvpLen; {
		if off+rsvpObjHdrLen > rsvpLen {
			return decodedRSVPWire{}, fmt.Errorf("truncated RSVP object header at offset %d", off)
		}
		objLen := int(binary.BigEndian.Uint16(rsvp[off : off+2]))
		if objLen < rsvpObjHdrLen {
			return decodedRSVPWire{}, fmt.Errorf("RSVP object length %d too small at offset %d", objLen, off)
		}
		if objLen%4 != 0 {
			return decodedRSVPWire{}, fmt.Errorf("RSVP object length %d not 4-byte aligned at offset %d", objLen, off)
		}
		if off+objLen > rsvpLen {
			return decodedRSVPWire{}, fmt.Errorf("RSVP object length %d overflows message at offset %d", objLen, off)
		}
		classNum := rsvp[off+2]
		cType := rsvp[off+3]
		body := rsvp[off+rsvpObjHdrLen : off+objLen]
		decodeRSVPObject(&out, classNum, cType, body)
		off += objLen
	}
	return out, nil
}

func decodeRSVPObject(out *decodedRSVPWire, classNum, cType uint8, body []byte) {
	switch classNum {
	case rsvpClassSession:
		if cType == 7 && len(body) == 12 {
			out.hasSession = true
			out.tunnelEndpoint = netip.AddrFrom4([4]byte(body[0:4]))
			out.tunnelID = binary.BigEndian.Uint16(body[6:8])
			out.extTunnelID = binary.BigEndian.Uint32(body[8:12])
		}
	case rsvpClassHop:
		if cType == 1 && len(body) == 8 {
			out.hasHop = true
			out.hopNextHop = netip.AddrFrom4([4]byte(body[0:4]))
			out.hopLIH = binary.BigEndian.Uint32(body[4:8])
		}
	case rsvpClassSenderTmpl, rsvpClassFilterSpec:
		if cType == 7 && len(body) == 8 {
			out.hasSender = true
			out.senderAddr = netip.AddrFrom4([4]byte(body[0:4]))
			out.lspID = binary.BigEndian.Uint16(body[6:8])
		}
	case rsvpClassLabel:
		if cType == 1 && len(body) == 4 {
			out.hasLabel = true
			out.label = binary.BigEndian.Uint32(body[0:4])
		}
	}
}

func ipv4HasRouterAlert(options []byte) bool {
	for off := 0; off < len(options); {
		opt := options[off]
		if opt == 0 {
			return false
		}
		if opt == 1 {
			off++
			continue
		}
		if off+1 >= len(options) {
			return false
		}
		optLen := int(options[off+1])
		if optLen < 2 {
			return false
		}
		if off+optLen > len(options) {
			return false
		}
		if opt == 0x94 && optLen == 4 && options[off+2] == 0 && options[off+3] == 0 {
			return true
		}
		off += optLen
	}
	return false
}

// buildMPLSStackFrame builds a raw Ethernet 0x8847 frame carrying one or more
// MPLS label stack entries (RFC 3032 Section 2.1) and an IPv4/UDP payload.
func buildMPLSStackFrame(dst, src [6]byte, stack []mplsStackEntry, srcIP, dstIP [4]byte, tag []byte) ([]byte, error) {
	if len(stack) == 0 {
		return nil, errors.New("MPLS label stack must not be empty")
	}
	if len(stack) > mplsfib.MaxLabelStack {
		return nil, fmt.Errorf("MPLS label stack depth %d exceeds max %d", len(stack), mplsfib.MaxLabelStack)
	}
	for i, entry := range stack {
		if entry.label < mplsLabelMin {
			return nil, fmt.Errorf("MPLS label %d out of range (%d..%d)", entry.label, mplsLabelMin, mplsLabelMax)
		}
		if entry.label > mplsLabelMax {
			return nil, fmt.Errorf("MPLS label %d out of range (%d..%d)", entry.label, mplsLabelMin, mplsLabelMax)
		}
		if entry.ttl == 0 {
			return nil, errors.New("MPLS TTL must be positive")
		}
		wantBoS := i == len(stack)-1
		if entry.bos != wantBoS {
			return nil, fmt.Errorf("MPLS label stack entry %d bos=%t, want %t", i, entry.bos, wantBoS)
		}
	}

	stackBytes := len(stack) * 4
	udpLen := max(8+len(tag), 22)
	ipLen := 20 + udpLen
	frame := make([]byte, 14+stackBytes+ipLen)
	copy(frame[0:6], dst[:])
	copy(frame[6:12], src[:])
	binary.BigEndian.PutUint16(frame[12:14], ethTypeMPLS)
	for i, entry := range stack {
		var bosBit uint32
		if entry.bos {
			bosBit = 1
		}
		lse := entry.label<<12 | uint32(entry.tc&0x7)<<9 | bosBit<<8 | uint32(entry.ttl)
		binary.BigEndian.PutUint32(frame[14+i*4:14+(i+1)*4], lse)
	}

	ipOff := 14 + stackBytes
	ip := frame[ipOff : ipOff+20]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], uint16(ipLen))
	ip[8] = rsvpteOuterTTL
	ip[9] = 17
	copy(ip[12:16], srcIP[:])
	copy(ip[16:20], dstIP[:])
	binary.BigEndian.PutUint16(ip[10:12], ipv4HeaderChecksum(ip))

	udp := frame[ipOff+20:]
	binary.BigEndian.PutUint16(udp[0:2], 5300)
	binary.BigEndian.PutUint16(udp[2:4], 5400)
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpLen))
	copy(udp[8:], tag)
	return frame, nil
}

// decodeMPLSStack parses all MPLS label stack entries (up to mplsfib.MaxLabelStack)
// and the inner payload from a raw 0x8847 Ethernet frame.
func decodeMPLSStack(frame []byte) ([]mplsStackEntry, []byte, error) {
	if len(frame) < mplsMinFrameLen {
		return nil, nil, fmt.Errorf("frame too short for MPLS: %d bytes, need %d", len(frame), mplsMinFrameLen)
	}
	ethType := binary.BigEndian.Uint16(frame[12:14])
	if ethType != ethTypeMPLS {
		return nil, nil, fmt.Errorf("not MPLS: EtherType=0x%04x, want 0x%04x", ethType, ethTypeMPLS)
	}
	off := 14
	var stack []mplsStackEntry
	for range mplsfib.MaxLabelStack {
		if off+4 > len(frame) {
			return nil, nil, fmt.Errorf("truncated MPLS label stack at offset %d", off)
		}
		lse := binary.BigEndian.Uint32(frame[off : off+4])
		entry := mplsStackEntry{
			label: lse >> 12,
			tc:    uint8((lse >> 9) & 0x7),
			bos:   (lse & 0x100) != 0,
			ttl:   uint8(lse & 0xff),
		}
		stack = append(stack, entry)
		off += 4
		if entry.bos {
			return stack, frame[off:], nil
		}
	}
	return nil, nil, fmt.Errorf("MPLS label stack exceeded %d entries without bottom-of-stack", mplsfib.MaxLabelStack)
}

// vppMPLSFIBHasSwap reports whether VPP `show mpls fib table 0` holds BOTH
// `<inLabel>:eos` and `<inLabel>:neos` swapping to single label outLabel via
// nextHop (and not deag pop paths).
func vppMPLSFIBHasSwap(text string, inLabel, outLabel uint32, nextHop string) bool {
	if inLabel < vppMPLSLabelMin {
		return false
	}
	var hasEOS, hasNEOS bool
	for _, entry := range mplsFIBEntries(text) {
		if entry.label != inLabel {
			continue
		}
		if !blockHasSwapPath(entry.block, outLabel, nextHop) {
			continue
		}
		if entry.eos {
			hasEOS = true
		} else {
			hasNEOS = true
		}
	}
	return hasEOS && hasNEOS
}

func blockHasSwapPath(block string, outLabel uint32, nextHop string) bool {
	if deagPath(block, "ip4") {
		return false
	}
	if deagPath(block, "mpls") {
		return false
	}
	if strings.Contains(block, "dpo-drop") {
		return false
	}
	if !strings.Contains(block, "path:[") {
		return false
	}
	if !blockHasNextHopToken(block, nextHop) {
		return false
	}
	return blockHasOutLabel(block, outLabel)
}

func blockHasNextHopToken(block, nextHop string) bool {
	for line := range strings.SplitSeq(block, "\n") {
		for field := range strings.FieldsSeq(line) {
			if field == nextHop {
				return true
			}
		}
	}
	return false
}

func blockHasOutLabel(block string, outLabel uint32) bool {
	want := textbuf.StringUint32(outLabel)
	for line := range strings.SplitSeq(block, "\n") {
		_, rest, found := strings.Cut(line, rsvpLabelsPrefix)
		if !found {
			continue
		}
		end := strings.Index(rest, "]]")
		if end <= 0 {
			continue
		}
		inside := rest[:end]
		if strings.ContainsAny(inside, "[]") {
			continue
		}
		fields := strings.Fields(inside)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == want {
			return true
		}
	}
	return false
}

// mplsForwardingListsSwap reports whether entries from
// `ze show mpls forwarding | json` include a swap entry for inLabel imposing
// [outLabel] toward nextHop.
func mplsForwardingListsSwap(entries []mplsfib.ForwardingEntry, inLabel, outLabel uint32, nextHop string) bool {
	wantIn := int(inLabel)
	wantOut := int(outLabel)
	for i := range entries {
		entry := &entries[i]
		if entry.InLabel != wantIn {
			continue
		}
		if entry.Operation != "swap" {
			continue
		}
		if len(entry.OutLabels) != 1 {
			continue
		}
		if entry.OutLabels[0] != wantOut {
			continue
		}
		if entry.NextHop == nextHop {
			return true
		}
	}
	return false
}
