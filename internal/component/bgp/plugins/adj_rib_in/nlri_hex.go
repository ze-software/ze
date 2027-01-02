// Design: docs/architecture/plugin/rib-storage-design.md — what Adj-RIB-In stores of an event's wire bytes
// RFC: standards/rfc/short/rfc4271.md -- Section 4.3, the [length][prefix] NLRI encoding
// RFC: standards/rfc/short/rfc7911.md -- Section 3, the four-octet Path Identifier prepended to it
// RFC: standards/rfc/short/rfc2545.md -- Section 3, the 16-or-32-octet IPv6 next-hop field
// Overview: rib.go — the ingest paths that call these helpers
//
// The wire helpers the Adj-RIB-In ingest paths use to turn an event's bytes into
// the next hop and the NLRI the store takes. They are pure: they hold no manager
// state and take no lock.
//
// One rule governs all of them. A stored NLRI for a simple prefix family is the
// BARE RFC 4271 encoding, never the RFC 7911 extended one, and the path
// identifier travels beside it in the route key. Both storage framings existed
// before, one per ingest path, and nothing recorded which a given route carried
// -- so the relay could not emit either.

package adj_rib_in

import (
	"encoding/binary"
	"net"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// pathIDLen is the RFC 7911 Section 3 Path Identifier width: four octets,
// prepended to the NLRI when the session negotiated ADD-PATH for the family.
const pathIDLen = 4

// nextHopFromText converts a next-hop IP address string to its wire octets: four
// for IPv4, sixteen for IPv6. It returns nil when the text is no address, which
// the callers refuse as an announcement without a next hop.
func nextHopFromText(text string) []byte {
	addr, err := netip.ParseAddr(text)
	if err != nil {
		return nil
	}
	return addr.Unmap().AsSlice()
}

// nextHopFromAttributes returns the value of the legacy NEXT_HOP attribute, nil
// when attrs has none that names an address.
func nextHopFromAttributes(attrs *attribute.AttributesWire) []byte {
	if attrs == nil {
		return nil
	}
	attr, err := attrs.Get(attribute.AttrNextHop)
	// refuse-by-default: guards installStructuredNLRIs -- it stores no route of an UPDATE without a next hop
	if err != nil {
		return nil
	}
	nhop, ok := attr.(*attribute.NextHop)
	// refuse-by-default: guards installStructuredNLRIs -- it stores no route of an UPDATE without a next hop
	if !ok {
		return nil
	}
	return nhop.Addr.Unmap().AsSlice()
}

// splitRawNLRI splits a raw NLRI section into one bare RFC 4271 prefix per
// entry, in wire order, borrowed from data. Returns nil for complex families
// (VPN, EVPN, FlowSpec), whose NLRI does not split into per-route prefix bytes.
//
// addPath says whether the source session negotiated ADD-PATH for this family.
// When it did, RFC 7911 Section 3 puts four octets of Path Identifier ahead of
// each prefix; those octets are skipped, not returned, so the caller stores the
// same bytes for an ADD-PATH source as for any other and keeps the identifier in
// the route key.
//
// The flag is not optional. Without it the first octet of a Path Identifier is
// read as a prefix length, and the entries returned are neither the prefixes the
// source announced nor any prefix at all -- the route is then keyed correctly
// from the parsed NLRI list and stored under the bytes of a different one.
func splitRawNLRI(data []byte, fam family.Family, addPath bool) [][]byte {
	if !isSimplePrefixFamily(fam) {
		return nil
	}

	skip := 0
	if addPath {
		skip = pathIDLen
	}

	var result [][]byte
	offset := 0
	// Bounded by len(data): every iteration advances offset by at least one
	// octet (the length byte), and an entry that runs past the end ends the walk.
	for offset < len(data) {
		if offset+skip >= len(data) {
			break
		}
		prefixOff := offset + skip
		prefixLen := int(data[prefixOff])
		nlriLen := 1 + (prefixLen+7)/8

		if prefixOff+nlriLen > len(data) {
			break
		}
		result = append(result, data[prefixOff:prefixOff+nlriLen])
		offset = prefixOff + nlriLen
	}

	return result
}

// isSimplePrefixFamily returns true for families with simple [prefix-len][prefix-bytes] format.
// Complex families (VPN, EVPN, FlowSpec, etc.) have different NLRI structures.
func isSimplePrefixFamily(fam family.Family) bool {
	switch fam {
	case family.IPv4Unicast, family.IPv4Multicast, family.IPv6Unicast, family.IPv6Multicast:
		return true
	}
	return false
}

// prefixToWire converts a text prefix to bare RFC 4271 NLRI wire bytes, or to nil
// when the text is no prefix of fam. Only correct for simple prefix families
// (IPv4/IPv6 unicast/multicast), where no raw NLRI bytes are available.
//
// It writes no Path Identifier, whatever the source session negotiated. The
// identifier is carried in the route key, so putting it in the bytes as well
// would give one route two framings again -- and the branch that did so wrote
// the four octets only when the identifier was non-zero, which lost the legal
// identifier 0 (RFC 7911 Section 3 reserves no value).
func prefixToWire(fam family.Family, prefix string) []byte {
	_, ipnet, err := net.ParseCIDR(prefix)
	if err != nil {
		return nil
	}

	prefixLen, _ := ipnet.Mask.Size()
	prefixBytes := (prefixLen + 7) / 8

	var ipBytes net.IP
	switch fam.AFI {
	case family.AFIIPv4:
		ipBytes = ipnet.IP.To4()
	case family.AFIIPv6:
		ipBytes = ipnet.IP.To16()
	case family.AFIL2VPN, family.AFIBGPLS:
		// Complex AFIs handled via raw blob path; prefixToWire not called.
	default:
		// The event AFI set is open; unknown families have no prefix encoding.
	}

	if ipBytes == nil {
		return nil
	}

	wire := make([]byte, 1+prefixBytes)
	wire[0] = byte(prefixLen)
	copy(wire[1:], ipBytes[:prefixBytes])

	return wire
}

// mpReachNextHopFromUpdate reports the MP_REACH_NLRI next-hop field from a
// headerless BGP UPDATE body (raw.update in format=full JSON events), together
// with the family that attribute carries.
//
// Real format=full JSON events exclude MP_REACH_NLRI (14) and MP_UNREACH_NLRI
// (15) from raw.attributes (appendAttrHexFilterMP, format/text_update.go), while
// raw.update preserves the complete UPDATE body verbatim.
//
// Wire layout of a headerless BGP UPDATE body (RFC 4271 Section 4.3):
//
//	 0                   1
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   Withdrawn Routes Length (2) |  offset 0..1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   Withdrawn Routes (variable) |  offset 2..2+withdrawnLen-1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	| Total Path Attribute Length(2)|  offset 2+withdrawnLen..3+withdrawnLen
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   Path Attributes (variable)  |  offset 4+withdrawnLen..4+withdrawnLen+attrLen-1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   NLRI (variable)             |  offset 4+withdrawnLen+attrLen..end
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Returns (nil, zero family) when body is empty, truncated, malformed, or carries
// no MP_REACH_NLRI attribute.
func mpReachNextHopFromUpdate(body []byte) ([]byte, family.Family) {
	if len(body) < 4 {
		return nil, family.Family{}
	}
	withdrawnLen := int(binary.BigEndian.Uint16(body[0:2]))
	attrLenOff := 2 + withdrawnLen
	if attrLenOff+2 > len(body) {
		return nil, family.Family{}
	}
	attrLen := int(binary.BigEndian.Uint16(body[attrLenOff : attrLenOff+2]))
	if attrLen == 0 {
		return nil, family.Family{}
	}
	attrStart := attrLenOff + 2
	attrEnd := attrStart + attrLen
	if attrEnd > len(body) {
		return nil, family.Family{}
	}
	return mpReachNextHop(body[attrStart:attrEnd])
}

// mpReachNextHop reports the MP_REACH_NLRI next-hop field of a path attribute
// section, borrowed from packed, together with the family that attribute carries.
//
// The WHOLE field, exactly as the source framed it. RFC 2545 Section 3 lets an
// IPv6 next hop be a global address followed by a link-local one. A route stored
// with the global half alone can never be re-advertised in the form the source
// sent (RFC2545-3-1, RFC2545-3-2).
//
// A relayed route IS a re-advertisement, and the live forward rail relays the
// source's own bytes. So 16 stored octets for a 32-octet field put the two rails
// on different wire.
//
// Returns (nil, zero family) when the block holds no MP_REACH_NLRI, or cannot be
// indexed. The caller then falls back to the event's own next-hop string, which
// is all a legacy IPv4 unicast announcement carries.
func mpReachNextHop(packed []byte) ([]byte, family.Family) {
	if len(packed) == 0 {
		return nil, family.Family{}
	}
	idx, err := attribute.BuildSpanIndex(packed)
	if err != nil {
		return nil, family.Family{}
	}
	span, ok := idx.Find(attribute.AttrMPReachNLRI)
	if !ok {
		return nil, family.Family{}
	}
	end := int(span.Offset) + int(span.Length)
	if end > len(packed) {
		return nil, family.Family{}
	}
	mp := wireu.MPReachWire(packed[span.Offset:end])
	nextHop := mp.NextHopBytes()
	if len(nextHop) == 0 {
		return nil, family.Family{}
	}
	return nextHop, mp.Family()
}

func legacyNextHop(attrs *attribute.AttributesWire) string {
	if attrs == nil {
		return ""
	}
	attr, err := attrs.Get(attribute.AttrNextHop)
	if err != nil || attr == nil {
		return ""
	}
	nhop, ok := attr.(*attribute.NextHop)
	if !ok || !nhop.Addr.IsValid() {
		return ""
	}
	return nhop.Addr.String()
}
