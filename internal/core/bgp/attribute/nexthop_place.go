// Design: docs/architecture/wire/attributes.md -- the order of path attributes
// RFC: standards/rfc/short/rfc4271.md -- Section 5, ascending order of type codes
// Related: iterator.go -- AttrIterator, which walks the block

package attribute

// NextHopInsertOffset returns where a NEXT_HOP attribute that is added to block
// goes, as an octet offset: the start of one of its attributes, or len(block)
// when it goes last. block is a path attribute section that holds no NEXT_HOP.
//
// It takes the place of an MP_REACH_NLRI, which carried the next hop. With none
// it goes before the first attribute of a higher type code, as an attribute added
// on the live forward of an UPDATE does. MP_UNREACH_NLRI is no insertion point:
// a rebuilt UPDATE does not carry it.
//
// The relay of a stored route puts NEXT_HOP back here, and bgp-adj-rib-in leaves
// NEXT_HOP out of what it stores only where this is the place it had. So both
// MUST call this one rule, or a replay has other octets than the live forward.
//
// From the first header that does not frame, nothing is read: the answer is then
// the place found before it, or len(block).
//
// RFC 4271 Section 5: "The sender of an UPDATE message SHOULD order path
// attributes within the UPDATE message in ascending order of attribute type."
func NextHopInsertOffset(block []byte) int {
	offset, placed := len(block), false
	iterator := NewAttrIterator(block)
	for {
		start := iterator.Offset()
		code, _, _, ok := iterator.Next()
		if !ok {
			return offset
		}
		if code == AttrMPReachNLRI {
			return start
		}
		if code == AttrMPUnreachNLRI {
			continue
		}
		if placed {
			continue
		}
		if code > AttrNextHop {
			offset, placed = start, true
		}
	}
}

// NextHopAttributeOctets is the size of the NEXT_HOP attribute that
// WriteWithNextHop adds.
const NextHopAttributeOctets = 7

// WriteWithNextHop writes block into buf at off, with a NEXT_HOP attribute of the
// IPv4 address nextHop at NextHopInsertOffset(block), and returns the octets
// written: len(block) + NextHopAttributeOctets.
//
// block MUST hold no NEXT_HOP. buf MUST have room from off and MUST NOT overlap
// block. The attribute has the usual header, well-known with one length octet:
//
//	 0       1       2       3       4       5       6
//	+-------+-------+-------+-------+-------+-------+-------+
//	| 0x40  | 3     | 4     | IPv4 address                  |
//	+-------+-------+-------+-------+-------+-------+-------+
//
// RFC 4271 Section 4.3: the flags, the type code, the length and the value of an
// attribute.
func WriteWithNextHop(buf []byte, off int, block []byte, nextHop [4]byte) int {
	start := off
	at := NextHopInsertOffset(block)
	off += copy(buf[off:], block[:at])
	buf[off] = byte(FlagTransitive)
	buf[off+1] = byte(AttrNextHop)
	buf[off+2] = byte(len(nextHop))
	off += NextHopAttributeOctets - len(nextHop)
	off += copy(buf[off:], nextHop[:])
	off += copy(buf[off:], block[at:])
	return off - start
}
