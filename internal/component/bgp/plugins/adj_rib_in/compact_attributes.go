// Design: docs/architecture/plugin/rib-storage-design.md -- what a received route keeps of its attributes
// RFC: standards/rfc/short/rfc4271.md -- Section 4.3, the path attribute section
// RFC: standards/rfc/short/rfc4760.md -- Sections 3 and 4, the attributes that carry routes
// Overview: compact_store.go -- the store that interns what this keeps

package adj_rib_in

import (
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// nextHopPlace answers where the relay puts a NEXT_HOP attribute back into
// block, as an octet offset: the start of one of its attributes, or its length.
// block frames whole and holds no NEXT_HOP, MP_REACH_NLRI or MP_UNREACH_NLRI.
//
// The store is given it rather than holding the rule, because the relay writer
// has to follow the same one: two rules that drift apart give a replay other
// bytes than the live forward had.
type nextHopPlace func(block []byte) int

// splitBaseAttributes copies into dst the attributes of one UPDATE that are the
// same for every route it carries, in wire order, and returns the octets
// written. Two UPDATEs that differ only in what it leaves out share one stored
// value. leftOut is the address in the NEXT_HOP it left out, borrowed from
// attributes, and nil when it left none out.
//
// It always leaves out MP_REACH_NLRI and MP_UNREACH_NLRI: the store keeps each
// route's own next hop and NLRI, and the other prefixes belong to other routes.
// It leaves out NEXT_HOP only when the relay, putting it back at place, gives
// the received octets: there is one, its header is the one the relay writes,
// and it stands at that place once the other two are gone. Any other NEXT_HOP
// stays where the source put it.
//
// attributes is the peer's own bytes. From the first header that does not
// frame, the rest is kept once, verbatim: nothing after it can be told apart,
// so NEXT_HOP stays too. dst MUST hold len(attributes) octets and MUST NOT
// overlap attributes.
func splitBaseAttributes(dst, attributes []byte, place nextHopPlace) (octets int, leftOut []byte) {
	without := copyBaseAttributes(dst, attributes, false)
	if without.nextHops == 0 {
		return without.octets, nil
	}
	if without.restores(dst, place) {
		return without.octets, without.nextHop[len(without.nextHop)-4:]
	}
	return copyBaseAttributes(dst, attributes, true).octets, nil
}

// baseCopy is what copyBaseAttributes wrote and the NEXT_HOP it met.
type baseCopy struct {
	octets    int    // written to dst
	nextHops  int    // NEXT_HOP attributes met
	nextHop   []byte // the first of them, whole
	nextHopAt int    // offset in dst it stood at
	framed    bool   // the section framed to its end
}

// copyBaseAttributes copies the attributes into dst without MP_REACH_NLRI and
// MP_UNREACH_NLRI, and without NEXT_HOP unless keepNextHop. The loop is bounded
// by len(attributes): every step that continues it consumes at least a
// three-octet header.
func copyBaseAttributes(dst, attributes []byte, keepNextHop bool) baseCopy {
	var copied baseCopy
	iterator := attribute.NewAttrIterator(attributes)
	for {
		start := iterator.Offset()
		code, _, _, ok := iterator.Next()
		if !ok {
			// The iterator stays at the header it refused.
			copied.framed = start == len(attributes)
			copied.octets += copy(dst[copied.octets:], attributes[start:])
			return copied
		}
		if code == attribute.AttrMPReachNLRI {
			continue
		}
		if code == attribute.AttrMPUnreachNLRI {
			continue
		}
		whole := attributes[start:iterator.Offset()]
		if code == attribute.AttrNextHop {
			copied.nextHops++
			if copied.nextHops == 1 {
				copied.nextHop, copied.nextHopAt = whole, copied.octets
			}
			if !keepNextHop {
				continue
			}
		}
		copied.octets += copy(dst[copied.octets:], whole)
	}
}

// restores reports whether putting NEXT_HOP back into dst, which the copy left
// without it, gives the received octets.
func (c *baseCopy) restores(dst []byte, place nextHopPlace) bool {
	if !c.framed {
		return false
	}
	if c.nextHops != 1 {
		return false
	}
	if len(c.nextHop) != attribute.NextHopAttributeOctets {
		return false
	}
	if c.nextHop[0] != byte(attribute.FlagTransitive) {
		return false
	}
	return place(dst[:c.octets]) == c.nextHopAt
}
