// Design: docs/architecture/testing/ci-format.md -- option=repeats
// Related: checker.go -- expectedOrKeepalive records what the peer holds

package peer

import "encoding/binary"

// singleIPv4Route returns the NLRI bytes of the one IPv4 unicast route an
// UPDATE announces or withdraws. ok is false for every other message: several
// routes, both fields in use, or a multiprotocol attribute.
//
// RFC 4271 Section 4.3, body offsets: withdrawn-length(2) | withdrawn(W) |
// attributes-length(2) | attributes(A) | announced(remainder).
func singleIPv4Route(msg *Message) (route string, ok bool) {
	body := msg.Body
	if len(body) < 4 {
		return "", false
	}
	withdrawn := int(binary.BigEndian.Uint16(body[0:2]))
	if 2+withdrawn+2 > len(body) {
		return "", false
	}
	attrs := int(binary.BigEndian.Uint16(body[2+withdrawn : 4+withdrawn]))
	start := 4 + withdrawn
	if start+attrs > len(body) {
		return "", false
	}
	nlri := body[start+attrs:]
	if withdrawn > 0 {
		if len(nlri) > 0 {
			return "", false
		}
		if attrs > 0 {
			return "", false
		}
		nlri = body[2 : 2+withdrawn]
	}
	if len(nlri) == 0 {
		return "", false
	}
	if nlri[0] > 32 {
		return "", false
	}
	if len(nlri) != 1+(int(nlri[0])+7)/8 {
		return "", false
	}
	for offset := start; offset < start+attrs; {
		header := 3
		if offset+header > start+attrs {
			return "", false
		}
		size := int(body[offset+2])
		if body[offset]&0x10 != 0 {
			header = 4
			if offset+header > start+attrs {
				return "", false
			}
			size = int(binary.BigEndian.Uint16(body[offset+2 : offset+4]))
		}
		// MP_REACH_NLRI and MP_UNREACH_NLRI carry routes of their own.
		code := body[offset+1]
		if code == 14 {
			return "", false
		}
		if code == 15 {
			return "", false
		}
		offset += header + size
	}
	return string(nlri), true
}

// holdLocked records a matched UPDATE as the state of its route. An UPDATE whose
// one route cannot be named may change any route, so it forgets them all, and
// the peer refuses the next repeat rather than guess. Caller must hold c.mu.
func (c *Checker) holdLocked(msg *Message) {
	if !c.repeats {
		return
	}
	if !msg.isUpdate() {
		return
	}
	route, ok := singleIPv4Route(msg)
	if !ok {
		c.held = nil
		return
	}
	if c.held == nil {
		c.held = make(map[string]string)
	}
	c.held[route] = msg.Stream()
}

// repeatsHeld reports whether msg is byte for byte the last UPDATE the peer
// matched for the same route, so it leaves the route as it is. A route that was
// withdrawn and comes back is not a repeat, nor is one with other attributes.
func (c *Checker) repeatsHeld(msg *Message) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.repeats {
		return false
	}
	if !msg.isUpdate() {
		return false
	}
	route, ok := singleIPv4Route(msg)
	if !ok {
		return false
	}
	last, held := c.held[route]
	return held && last == msg.Stream()
}
