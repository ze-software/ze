// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the frames and the fragments the tables of a limit tell apart
// Related: classify.go -- classifyMaskMatch, the mask and the match these tables start from
// Related: classify_linux.go -- addLimitChain, which puts the tables in order
// Related: ops_limit_linux.go -- recognizeLimitTables, which reads rootMask back
// Upstream: https://github.com/FDio/vpp/tree/v26.06, src/vnet/ethernet/node.c,
// src/vnet/ethernet/ethernet.h, src/plugins/acl/public_inlines.h and
// src/plugins/policer/policer_node.c.
//
// The policer-classify node compares fixed octets from the start of the frame. So
// a session is right only for a frame whose IPv4 header starts where the session
// expects it, and its port octets are ports only in a packet that is not a later
// fragment. The tables below check both.

//go:build linux

package firewallvpp

import (
	"bytes"
	"encoding/binary"
	"math"

	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/binapi/policer_types"
)

const (
	// classifyVectorOctets is the width of one classify vector.
	classifyVectorOctets = 16

	etherTypeIPv4 = 0x0800

	// etherTypeOctet is where the EtherType, or the type of the first VLAN tag,
	// starts.
	etherTypeOctet = 12

	// vlanIDMask leaves the priority bits of a VLAN tag out.
	vlanIDMask = 0x0fff

	// ipv4FragmentOctet starts the two octets of the fragment offset, and
	// ipv4FragmentMask leaves the three flag bits out. The first fragment and a
	// whole packet have offset 0.
	ipv4FragmentOctet = 6
	ipv4FragmentMask  = 0x1fff

	// passPolicerName cannot be the name of a term's policer, which has three
	// parts (limitPolicerName).
	passPolicerName = limitPolicerPrefix + "pass"
)

// vlanTagTypes are the tag types VPP reads (ethernet_frame_is_tagged).
var vlanTagTypes = []uint16{0x8100, 0x88a8, 0x9100, 0x9200}

// frameLayout is one form of the octets before an IPv4 header. mask and each
// match are ipOffset octets long.
type frameLayout struct {
	ipOffset int
	mask     []byte
	matches  [][]byte
}

// frameLayouts answers the forms of a frame in which Ze places an IPv4 packet,
// for the interfaces of one ipHeaderOffset. No table has a session for any other
// form, so such a packet passes without its limit. Two are known:
//
//   - IPv4 behind an LLC and SNAP header, which only a host on the same link can
//     send. VPP takes it (llc-input, then snap-input).
//   - A packet that IPsec decrypted in policy mode. esp4-decrypt and esp6-decrypt
//     hand it to ip4-input-no-checksum and leave its interface as it was, so it
//     meets the ACLs and the policers again. The ACLs read the packet itself, and
//     the policer still reads the outer frame at the start of the buffer.
//
// A main interface gets the frames with no VLAN tag, and those with one tag of
// VLAN id 0, which carries a priority alone (eth_input_tag_lookup and
// eth_identify_subint). The tag moves the IP header by four octets. The VLANs
// that ipHeaderOffset accepts get only frames with their own number of tags.
func frameLayouts(ipOffset uint8) []frameLayout {
	plain := make([]byte, ipOffset)
	binary.BigEndian.PutUint16(plain[ipOffset-2:], etherTypeIPv4)
	own := frameLayout{ipOffset: int(ipOffset), mask: make([]byte, ipOffset), matches: [][]byte{plain}}
	binary.BigEndian.PutUint16(own.mask[ipOffset-2:], math.MaxUint16)
	if ipOffset != ethernetHeaderOctets {
		return []frameLayout{own}
	}

	const taggedOffset = ethernetHeaderOctets + vlanTagOctets
	priority := frameLayout{ipOffset: taggedOffset, mask: make([]byte, taggedOffset)}
	binary.BigEndian.PutUint16(priority.mask[etherTypeOctet:], math.MaxUint16)
	binary.BigEndian.PutUint16(priority.mask[ethernetHeaderOctets:], vlanIDMask)
	binary.BigEndian.PutUint16(priority.mask[taggedOffset-2:], math.MaxUint16)
	for _, tagType := range vlanTagTypes {
		tagged := make([]byte, taggedOffset)
		binary.BigEndian.PutUint16(tagged[etherTypeOctet:], tagType)
		binary.BigEndian.PutUint16(tagged[taggedOffset-2:], etherTypeIPv4)
		priority.matches = append(priority.matches, tagged)
	}
	return []frameLayout{own, priority}
}

// inFrame joins the octets before the IP header with a mask, or a match, that
// starts at the IP header, and drops the vectors that mask does not read. The IP
// header starts at octet 22 at most, so the result stays within the five vectors
// a table holds.
func (l frameLayout) inFrame(before, header, mask []byte) []byte {
	used := 0
	for i, octet := range mask {
		if octet != 0 {
			used = i + 1
		}
	}
	vectors := (l.ipOffset + used + classifyVectorOctets - 1) / classifyVectorOctets
	joined := make([]byte, vectors*classifyVectorOctets)
	copy(joined, before)
	copy(joined[l.ipOffset:], header[:used])
	return joined
}

// sessionTable is one classify table: the sessions that share a mask. A table
// with no session sends every packet on.
type sessionTable struct {
	mask     []byte
	matches  [][]byte
	policers []uint32
}

// add gives the packets of match to a policer, unless an earlier term takes them.
// VPP would let the second session replace the first.
func (t *sessionTable) add(match []byte, policerIndex uint32) {
	for _, held := range t.matches {
		if bytes.Equal(held, match) {
			return
		}
	}
	t.matches = append(t.matches, match)
	t.policers = append(t.policers, policerIndex)
}

// layoutTables orders the limits into tables, once for each frame layout. A
// packet takes the first table it hits, so terms share a table only while they
// follow each other: moving one past a term with another mask would let the later
// term win. A frame has one layout, so the layouts need no order between them.
// policers[i] is the index of the policer of limits[i].
func layoutTables(limits []termLimit, policers []uint32, layouts []frameLayout) []sessionTable {
	var tables []sessionTable
	for _, layout := range layouts {
		for i := range limits {
			mask := layout.inFrame(layout.mask, limits[i].mask, limits[i].mask)
			if len(tables) == 0 || !bytes.Equal(tables[len(tables)-1].mask, mask) {
				tables = append(tables, sessionTable{mask: mask})
			}
			last := &tables[len(tables)-1]
			for _, before := range layout.matches {
				last.add(layout.inFrame(before, limits[i].match, limits[i].mask), policers[i])
			}
		}
	}
	return tables
}

// firstFragments narrows each limit to the packets that hold a TCP, UDP or ICMP
// header: whole packets, and first fragments.
func firstFragments(limits []termLimit) []termLimit {
	narrowed := make([]termLimit, len(limits))
	for i := range limits {
		narrowed[i] = limits[i]
		narrowed[i].mask = bytes.Clone(limits[i].mask)
		binary.BigEndian.PutUint16(narrowed[i].mask[ipv4FragmentOctet:], ipv4FragmentMask)
	}
	return narrowed
}

// laterFragments answers what the ACL plugin compares for a fragment that is not
// the first: the protocol and the addresses. Its rule takes such a fragment
// whatever its port, ICMP type or TCP flags say (l4_match_nonfirst_fragment in
// single_acl_match_5tuple).
func laterFragments(limits []termLimit) []termLimit {
	widened := make([]termLimit, len(limits))
	for i := range limits {
		widened[i] = termLimit{
			policer: limits[i].policer,
			mask:    fragmentFields(limits[i].mask),
			match:   fragmentFields(limits[i].match),
		}
	}
	return widened
}

func fragmentFields(header []byte) []byte {
	kept := make([]byte, ipv4WindowOctets)
	kept[ipv4ProtocolOctet] = header[ipv4ProtocolOctet]
	copy(kept[ipv4SourceOctet:sourcePortOctet], header[ipv4SourceOctet:sourcePortOctet])
	return kept
}

// everyPacket is a limit that names no octet, for the steps of a chain that take
// what the terms left.
func everyPacket() []termLimit {
	return []termLimit{{mask: make([]byte, ipv4WindowOctets), match: make([]byte, ipv4WindowOctets)}}
}

// passPolicer lets every packet through. A hit in a classify table always goes to
// a policer, and only a hit ends the walk through the tables
// (policer_classify_inline), so this is how a chain says "no limit". VPP refuses
// a policer without a rate and a burst, whatever its actions are.
func passPolicer() policer.PolicerAddDel {
	transmit := policer_types.Sse2QosAction{Type: policer_types.SSE2_QOS_ACTION_API_TRANSMIT}
	return policer.PolicerAddDel{
		IsAdd:         true,
		Name:          passPolicerName,
		Cir:           1,
		Cb:            ipv4PacketOctetsMax,
		RateType:      policer_types.SSE2_QOS_RATE_API_KBPS,
		Type:          policer_types.SSE2_QOS_POLICER_TYPE_API_1R2C,
		ConformAction: transmit,
		ExceedAction:  transmit,
		ViolateAction: transmit,
	}
}

// rootMask is the mask of a root, which never holds a session. No packet is
// compared with it, so it holds what a later Ze reads: the IP offset of the
// interfaces that use the root, and a mark.
func rootMask(ipOffset uint8) []byte {
	mask := make([]byte, classifyVectorOctets)
	mask[0] = ipOffset
	binary.BigEndian.PutUint32(mask[1:], limitSessionTag)
	return mask
}

// readRootMask answers the offset in a mask that rootMask made, and false for any
// other mask.
func readRootMask(mask []byte) (uint8, bool) {
	if len(mask) == 0 {
		return 0, false
	}
	if mask[0] < ethernetHeaderOctets {
		return 0, false
	}
	return mask[0], bytes.Equal(mask, rootMask(mask[0]))
}
