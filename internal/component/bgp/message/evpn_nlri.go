// Design: docs/architecture/wire/nlri-evpn.md -- received EVPN route lengths
// RFC: standards/rfc/short/rfc7432.md -- Sections 7.1 to 7.4; standards/rfc/short/rfc9136.md -- Section 3.1
// RFC: standards/rfc/short/rfc7606.md -- Sections 3 and 5.3
package message

// validEVPNNLRILengths checks the framing of an EVPN NLRI section and the Length
// of each route in it. The walk is bounded by len(nlris): every route advances it
// by at least the two header octets.
func validEVPNNLRILengths(nlris []byte, addPath bool) bool {
	for len(nlris) != 0 {
		if addPath {
			if len(nlris) < 4 {
				return false
			}
			nlris = nlris[4:]
		}
		if len(nlris) < 2 {
			return false
		}
		length := int(nlris[1])
		if length+2 > len(nlris) {
			return false
		}
		// RFC 7606 Section 5.3: "The length of any of the included NLRI is inconsistent
		// with the given AFI/SAFI (for example, if an IPv4 NLRI has a length greater
		// than 32 or an IPv6 NLRI has a length greater than 128)."
		if !validEVPNRouteLength(nlris[0], length) {
			return false
		}
		nlris = nlris[2+length:]
	}
	return true
}

// validEVPNRouteLength reports whether length, the octets after the two-octet
// header, is one the format of routeType can have. A route holds an address of 4 or
// 16 octets, which a MAC/IP Advertisement can leave out, and that route alone can
// hold a second label. A withdrawal has the format of the announcement.
//
// Octets of each route type, from RFC 7432 Sections 7.1 to 7.4 and RFC 9136
// Section 3.1. A is the address, 4 or 16 octets:
//
//	1 Ethernet A-D          RD 8, ESI 10, Tag 4, label 3                       25
//	2 MAC/IP Advertisement  RD 8, ESI 10, Tag 4, MAC 1+6, IP 1+(0 or A),
//	                        label 3, second label 0 or 3                       33 to 52
//	3 Inclusive Multicast   RD 8, Tag 4, IP 1+A                                17, 29
//	4 Ethernet Segment      RD 8, ESI 10, IP 1+A                               23, 35
//	5 IP Prefix             RD 8, ESI 10, Tag 4, prefix 1+A, gateway A, label 3  34, 58
//
// It judges the length alone. An address length octet inside the route that
// disagrees with it is not read here.
func validEVPNRouteLength(routeType byte, length int) bool {
	switch routeType {
	case 1:
		// RFC 7432 Section 7.1
		return length == 25
	case 2:
		// RFC 7432 Section 7.2: no IP address, IPv4, IPv6, each with one or two labels.
		switch length {
		case 33, 36, 37, 40, 49, 52:
			return true
		}
		return false
	case 3:
		// RFC 7432 Section 7.3
		return length == 17 || length == 29
	case 4:
		// RFC 7432 Section 7.4
		return length == 23 || length == 35
	case 5:
		// RFC 9136 Section 3.1: "The Length field of the BGP EVPN NLRI for an EVPN IP
		// Prefix route MUST be either 34 (if IPv4 addresses are carried) or 58 (if IPv6
		// addresses are carried)."
		return length == 34 || length == 58
	default:
		// The route type registry is open, and no format known here fixes the length of
		// another type. The RFC 7606 Section 5.4 filter rules on those.
		return true
	}
}

// retainEVPNNLRI is EVPN's registered nlrisyntax Retain answer (register_nlrisyntax.go).
// A route of the wrong length removes nothing: the section is reported unwalkable,
// because RFC 7606 Section 5.3 makes a length inconsistent with the family an incorrect
// attribute and Section 3(j) then owes the session reset.
//
// RFC 9136 asks for treat-as-withdraw in Sections 3.1 and 3.2 for combinations of field
// values. It names no reaction to a wrong Length, so RFC 7606 decides. Treat-as-withdraw
// has to name the route it withdraws, and the octets of such a route do not say where
// its fields end.
func retainEVPNNLRI(section []byte, addPath bool) (kept []byte, dropped int, framed bool) {
	return section, 0, validEVPNNLRILengths(section, addPath)
}
