// Design: docs/architecture/ospf/ospf-af-unify.md -- RawPacket is the address-family-neutral received
// OSPF datagram handed from a transport (ospf/transport on IPv4, ospfv3/transport on
// IPv6) up to the shared engine. Both transports retain Dst/HopLimit from the IP
// header. IPv6 uses them for checksum verification and the link-local hop-limit check.
// This leaf imports nothing from the engine, so both transports can alias it without
// violating dependency direction.

package wire

import "net/netip"

// RawPacket is one received OSPF datagram: the upper-layer payload plus the metadata the
// engine needs to dispatch and (for IPv6) verify it.
type RawPacket struct {
	IfIndex  int
	Src      netip.Addr
	Dst      netip.Addr
	HopLimit uint8
	Payload  []byte
	// Closed is closed with the socket the packet came in on. It is nil on a transport that
	// does not say.
	Closed <-chan struct{}
}

// Stale reports whether the socket the packet came in on is closed. The receiver MUST drop
// such a packet: the interface can be open again with IPsec that the packet did not pass.
//
// RFC 4552 Section 3: "OSPFv3 packets that are not protected with AH or ESP MUST be
// silently discarded."
func (p *RawPacket) Stale() bool {
	select {
	case <-p.Closed:
		return true
	default:
		return false
	}
}
