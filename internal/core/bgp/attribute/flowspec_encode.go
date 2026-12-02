// Design: docs/architecture/wire/attributes.md -- FlowSpec traffic-action extended communities
// RFC: standards/rfc/short/rfc8955.md -- traffic filtering actions (Section 7)
// Related: flowspec_action.go -- the colon-less action keywords, the other half of this vocabulary
// Related: extcomm_decoded.go -- the decode half, rendering these values back to their names

package attribute

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"strings"
)

// The FlowSpec Traffic Filtering Action extended communities of RFC 8955
// Section 7, built here and nowhere else.
//
// Three encoders used to hold their own copy of this vocabulary -- the config
// parser, the `update text` API parser, and the FlowSpec NLRI plugin -- and they
// disagreed. The config parser discarded the DSCP range error and wrote the
// operator's overflow into the Section 7.5 reserved bits; the plugin dropped
// `mark 0` and `rate-limit 0` because it read a zero value as "no action asked
// for"; the API parser refused a 4-octet AS in a redirect the config parser
// accepted; and none of the three implemented the type 0x81 redirect Section 7.4
// names. Every one of those is one copy being wrong where another was right,
// which is what a second copy of a vocabulary buys.
//
// So the vocabulary lives here, beside `flowSpecActionKeywords`, which was moved
// for the same reason and says so in its own comment.
const (
	// extCommTypeTransitiveFlowSpec is the high-order type octet every
	// Traffic Filtering Action shares: transitive, experimental use
	// (RFC 8955 Section 7, "All Traffic Filtering Actions are specified as
	// transitive BGP Extended Communities").
	extCommTypeTransitiveFlowSpec = 0x80

	extCommSubtypeTrafficAction  = 0x07 // RFC 8955 Section 7.3
	extCommSubtypeRedirect       = 0x08 // RFC 8955 Section 7.4
	extCommSubtypeTrafficMarking = 0x09 // RFC 8955 Section 7.5
)

// FlowSpecRateUnit names the traffic-rate sub-type, which is what decides
// whether the float that follows counts bytes per second or packets per second.
//
// The zero value names no sub-type, and FlowSpecTrafficRate refuses it, so a
// caller that forgets to say which rate it means is refused rather than handed
// one of them.
type FlowSpecRateUnit byte

const (
	// FlowSpecRateBytes is traffic-rate-bytes, RFC 8955 Section 7.1.
	FlowSpecRateBytes FlowSpecRateUnit = 0x06
	// FlowSpecRatePackets is traffic-rate-packets, RFC 8955 Section 7.2.
	FlowSpecRatePackets FlowSpecRateUnit = 0x0c
)

// flowSpecTrafficActionFlags maps each accepted action word to the bits it sets
// in the final octet of the Traffic Action Field.
//
// RFC 8955 Section 7.3 defines two bits and reserves the rest. The words are the
// ones the decoder prints (extcomm_decoded.go appendExtCommTrafficAction), so a
// community reads back in the spelling an operator may write.
var flowSpecTrafficActionFlags = map[string]byte{
	"terminal": 0x01, // T, bit 47
	"sample":   0x02, // S, bit 46
	// The decoder prints "none" when neither bit is set. Accepting it here keeps
	// a rendered community re-configurable; it sets no bit, which is what it says.
	"none": 0x00,
}

var (
	errFlowSpecRateUnit    = errors.New("flowspec traffic-rate needs a unit: bytes or packets")
	errFlowSpecRateNegSign = errors.New("flowspec traffic-rate must not be negative")
	errFlowSpecRateFinite  = errors.New("flowspec traffic-rate must be a finite number")
)

// FlowSpecTrafficRate returns the traffic-rate-bytes (sub-type 0x06) or
// traffic-rate-packets (sub-type 0x0c) extended community.
//
// Wire format, RFC 8955 Sections 7.1 and 7.2:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  0x80  | 0x06/0x0c |          2-octet id           | rate ...  |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	| ... rate (IEEE 754 single, octets 4..7)                        |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Octets 2 and 3 carry the 2-octet id, which Section 7.1 calls "purely
// informational". Octets 4 to 7 carry the rate.
//
// Two values are refused. RFC 8955 Section 7.1 states "On encoding, the
// traffic-rate MUST NOT be negative", and Section 7.2 repeats it for
// traffic-rate-packets. A non-finite rate is refused as well: the RFC gives an
// operator a rate or the zero that means discard, a NaN is neither, and Ze's own
// decoder reads a NaN back as zero (extcomm_decoded.go
// appendExtCommTrafficRate). Encoding one would turn a rate limit into a
// blackhole in silence, so it is refused at the point the operator wrote it.
func FlowSpecTrafficRate(unit FlowSpecRateUnit, asn uint16, rate float64) (ExtendedCommunity, error) {
	if unit != FlowSpecRateBytes && unit != FlowSpecRatePackets {
		return ExtendedCommunity{}, errFlowSpecRateUnit
	}
	if math.IsNaN(rate) || math.IsInf(rate, 0) {
		return ExtendedCommunity{}, fmt.Errorf("%w: %v", errFlowSpecRateFinite, rate)
	}
	// RFC 8955 Section 7.1: "On encoding, the traffic-rate MUST NOT be negative."
	// RFC 8955 Section 7.2: "On encoding, the traffic-rate-packets MUST NOT be negative."
	if rate < 0 {
		return ExtendedCommunity{}, fmt.Errorf("%w: %v", errFlowSpecRateNegSign, rate)
	}

	bits := math.Float32bits(float32(rate))
	return ExtendedCommunity{
		extCommTypeTransitiveFlowSpec, byte(unit),
		byte(asn >> 8), byte(asn),
		byte(bits >> 24), byte(bits >> 16), byte(bits >> 8), byte(bits),
	}, nil
}

// FlowSpecTrafficAction returns the traffic-action extended community for a
// hyphen-joined list of action words: "sample", "terminal", "sample-terminal",
// or "none".
//
// Wire format, RFC 8955 Section 7.3:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  0x80  |   0x07    |     Traffic Action Field (octets 2..6)    |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	| Tr. Action Field (cont., octet 7)                        |S|T| |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Only bits 46 (S) and 47 (T) are defined. RFC 8955 Section 7.3: the other bits
// "MUST be set to 0 on encoding and MUST be ignored during decoding", so octets
// 2 to 6 are written as literal zero and octet 7 carries nothing else.
//
// A word outside the table is an error. Accepting one used to return the
// community with both bits clear, which is a traffic-action the operator never
// asked for and which a typo in `terminal` produced in silence.
func FlowSpecTrafficAction(words string) (ExtendedCommunity, error) {
	var flags byte
	for word := range strings.SplitSeq(strings.ToLower(words), "-") {
		bit, ok := flowSpecTrafficActionFlags[word]
		if !ok {
			return ExtendedCommunity{}, fmt.Errorf(
				"unknown flowspec traffic-action %q: expected one of %v, joined with '-'",
				word, flowSpecTrafficActionWords())
		}
		flags |= bit
	}

	// RFC 8955 Section 7.3: every bit but S and T "MUST be set to 0 on encoding".
	return ExtendedCommunity{
		extCommTypeTransitiveFlowSpec, extCommSubtypeTrafficAction,
		0x00, 0x00, 0x00, 0x00, 0x00, flags,
	}, nil
}

// flowSpecTrafficActionWords returns the accepted action words, sorted, so the
// error above names what IS accepted rather than only what was not. Derived from
// the table, so a word cannot be added without the diagnostic naming it
// (ai/rules/evidence.md).
func flowSpecTrafficActionWords() []string {
	words := make([]string, 0, len(flowSpecTrafficActionFlags))
	for word := range flowSpecTrafficActionFlags {
		words = append(words, word)
	}
	sortStrings(words)
	return words
}

// FlowSpecDSCPMax is the largest DSCP a traffic-marking community can carry.
// RFC 8955 Section 7.5 puts the DSCP in "the 6 least significant bits" of the
// value, and RFC 2474 Section 3 gives the field the same six bits.
//
// Exported so a parser can refuse an out-of-range DSCP where the operator wrote
// it, and the encoder can refuse it again on the way to the wire, without either
// of them holding its own copy of the number.
const FlowSpecDSCPMax = 63

// FlowSpecTrafficMarking returns the traffic-marking extended community for a
// DSCP value.
//
// Wire format, RFC 8955 Section 7.5:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  0x80  |   0x09    |   reserved    |   reserved    | reserved  |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   reserved    | r.|    DSCP   |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// A DSCP above 63 is refused rather than truncated. Its two high bits land in
// the "r." field of the figure, and RFC 8955 Section 7.5 states "reserved (r):
// MUST be set to 0 on encoding and MUST be ignored during decoding". Truncating
// instead would install a marking the operator did not ask for: `mark 200` is
// DSCP 8 with both reserved bits set.
//
// The argument is a uint64 so the bound lives here rather than in whichever
// bit size each caller passed to strconv.
func FlowSpecTrafficMarking(dscp uint64) (ExtendedCommunity, error) {
	if dscp > FlowSpecDSCPMax {
		return ExtendedCommunity{}, fmt.Errorf("flowspec DSCP must be 0-%d, got %d", FlowSpecDSCPMax, dscp)
	}

	// RFC 8955 Section 7.5: "reserved (r): MUST be set to 0 on encoding".
	return ExtendedCommunity{
		extCommTypeTransitiveFlowSpec, extCommSubtypeTrafficMarking,
		0x00, 0x00, 0x00, 0x00, 0x00, byte(dscp),
	}, nil
}

// FlowSpecRedirect returns the rt-redirect extended community for a
// route-target written as a global administrator and a local administrator.
//
// RFC 8955 Section 7.4 gives the action three encodings and names the source of
// each: "It uses the same encoding as the Route Target Extended Community in
// Sections 3.1 (type 0x80: 2-octet AS, 4-octet value), 3.2 (type 0x81: 4-octet
// IPv4 address, 2-octet value), and 4 of [RFC4360] and Section 2 of [RFC5668]
// (type 0x82: 4-octet AS, 2-octet value) with the high-order octet of the Type
// field 0x80, 0x81, 0x82 respectively and the low-order octet of the Type field
// (Sub-Type) always 0x08."
//
// So the administrator decides the type, and the type decides how much the local
// value can hold. A value too large for the form its administrator selects is
// refused rather than truncated, because a truncated route-target names a
// different VRF.
func FlowSpecRedirect(admin, value string) (ExtendedCommunity, error) {
	if addr, err := netip.ParseAddr(admin); err == nil {
		return flowSpecRedirectIPv4(addr, value)
	}

	// ParseExtCommunityAdmin is the one reader of this field: every RFC 5396
	// spelling, and the `L` suffix that forces the 4-octet form whatever the
	// value. Nothing that parsed before changes, because both were errors here.
	number, forced4Byte, err := ParseExtCommunityAdmin(admin)
	if err != nil {
		return ExtendedCommunity{}, fmt.Errorf(
			"invalid redirect administrator %q: expected an AS number or an IPv4 address", admin)
	}
	if forced4Byte || number > 0xFFFF {
		return flowSpecRedirect4ByteAS(number, value)
	}
	return flowSpecRedirect2ByteAS(uint16(number), value)
}

// flowSpecRedirect2ByteAS builds the type 0x80 form: RFC 4360 Section 3.1, a
// 2-octet AS with a 4-octet local administrator.
func flowSpecRedirect2ByteAS(asn uint16, value string) (ExtendedCommunity, error) {
	local, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid redirect value %q (2-octet AS form holds 0-4294967295)", value)
	}
	return ExtendedCommunity{
		extCommTypeTransitiveFlowSpec, extCommSubtypeRedirect,
		byte(asn >> 8), byte(asn),
		byte(local >> 24), byte(local >> 16), byte(local >> 8), byte(local),
	}, nil
}

// flowSpecRedirectIPv4 builds the type 0x81 form: RFC 4360 Section 3.2, a
// 4-octet IPv4 address with a 2-octet local administrator.
//
// An IPv6 address has no rt-redirect encoding in RFC 8955 Section 7.4, whose
// three types are all 8 octets. RFC 8956 Section 6.1 gives IPv6 its own 20-octet
// community, which is a different action and a different attribute: it is
// written `redirect:[<IPv6>]:<value>` and built by FlowSpecRedirectIPv6, so
// the refusal here names that spelling.
func flowSpecRedirectIPv4(addr netip.Addr, value string) (ExtendedCommunity, error) {
	if !addr.Is4() {
		return ExtendedCommunity{}, fmt.Errorf(
			"redirect administrator %s is an IPv6 address, whose route-target redirect (RFC 8956 Section 6.1) "+
				"is written in brackets: redirect:[%s]:<0-65535>", addr, addr)
	}
	local, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid redirect value %q (IPv4 form holds 0-65535)", value)
	}
	ip := addr.As4()
	return ExtendedCommunity{
		0x81, extCommSubtypeRedirect,
		ip[0], ip[1], ip[2], ip[3],
		byte(local >> 8), byte(local),
	}, nil
}

// flowSpecRedirect4ByteAS builds the type 0x82 form: RFC 5668 Section 2, a
// 4-octet AS with a 2-octet local administrator.
func flowSpecRedirect4ByteAS(asn uint32, value string) (ExtendedCommunity, error) {
	local, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid redirect value %q (4-octet AS form holds 0-65535)", value)
	}
	return ExtendedCommunity{
		0x82, extCommSubtypeRedirect,
		byte(asn >> 24), byte(asn >> 16), byte(asn >> 8), byte(asn),
		byte(local >> 8), byte(local),
	}, nil
}

// flowSpecSubtypeRedirectToIP is the sub-type of the redirect-to-IP action, in
// both its IPv4-address-specific and its IPv6-address-specific form.
//
// The action is not RFC 8955 Section 7.4's rt-redirect, which names a VRF by
// route-target. It sends the matched traffic to one address, and it comes from
// draft-ietf-idr-flowspec-redirect-ip-16 Section 2: "For the IPv4 address-
// specific extended community [RFC4360], the IANA-assigned sub-type value 0x0c
// indicates that the Global Administrator and Local Administrator fields encode
// a flow-spec "redirect-to-IPv4" action."
const flowSpecSubtypeRedirectToIP = 0x0c

// flowSpecRedirectToIPFlags returns the 2-octet local administrator of a
// redirect-to-IP community: every bit zero but the copy bit.
//
// draft-ietf-idr-flowspec-redirect-ip-16 Section 2: "In the local administrator
// field the least-significant bit is defined as the "C" (or copy) bit.  When the
// "C" bit is set to 1 the redirection applies to copies of the matching packets
// and not to the original traffic stream." and "All bits other than the "C" bit
// in the local administrator field MUST be set to 0 by the originating BGP
// speaker and ignored by receiving BGP speakers."
func flowSpecRedirectToIPFlags(copyTraffic bool) byte {
	if copyTraffic {
		return 0x01
	}
	return 0x00
}

// FlowSpecRedirectToIPv4 returns the redirect-to-IP extended community for an
// IPv4 next hop: an IPv4-address-specific community (type 0x01) carrying the
// address and a flags field whose copy bit is copyTraffic. `redirect-to-nexthop
// <IPv4>` writes it clear and `copy-to-nexthop <IPv4>` writes it set.
//
// draft-ietf-idr-flowspec-redirect-ip-16 Section 2: "In the encoding of this
// action, the 4-octet Global Administrator field encodes the IPv4 unicast
// address that is the redirection target address and the 2-octet local
// administrator field is formatted as shown in Figure 1."
//
//	 0       1       2       3       4       5       6       7
//	+-------+-------+-------+-------+-------+-------+-------+-------+
//	| 0x01  | 0x0c  |      IPv4 redirection target  |Rsvd   |Rsvd |C|
//	+-------+-------+-------+-------+-------+-------+-------+-------+
func FlowSpecRedirectToIPv4(addr netip.Addr, copyTraffic bool) (ExtendedCommunity, error) {
	if !addr.Is4() {
		return ExtendedCommunity{}, fmt.Errorf("redirect-to-nexthop %s is not an IPv4 address", addr)
	}
	ip := addr.As4()
	return ExtendedCommunity{
		0x01, flowSpecSubtypeRedirectToIP,
		ip[0], ip[1], ip[2], ip[3],
		0x00, flowSpecRedirectToIPFlags(copyTraffic),
	}, nil
}

// FlowSpecRedirectToIPv6 returns the redirect-to-IP community for an IPv6 next
// hop, with the copy bit set when copyTraffic is.
//
// It is 20 octets, not 8, so it rides the IPV6_EXTENDED_COMMUNITIES attribute
// (code 25) rather than EXTENDED_COMMUNITIES. RFC 5701 Section 2 gives the
// layout: a first octet of 0x00 for a transitive sub-type, the sub-type, a
// 16-octet global administrator holding the address, and a 2-octet local
// administrator, which here is the same flags field FlowSpecRedirectToIPv4
// writes.
//
// draft-ietf-idr-flowspec-redirect-ip-16 Section 2: "In this encoding, the
// 16-octet Global Administrator field contains the IPv6 unicast address that is
// the redirection target address and the 2-octet local administrator field is
// again formatted as shown in Figure 1."
//
//	octet 0     1      2 .. 17                    18     19
//	+------+------+--------------------------+------+--------+
//	| 0x00 | 0x0c | IPv6 redirection target  | Rsvd | Rsvd |C|
//	+------+------+--------------------------+------+--------+
func FlowSpecRedirectToIPv6(addr netip.Addr, copyTraffic bool) (IPv6ExtendedCommunity, error) {
	var ec IPv6ExtendedCommunity
	if !addr.Is6() || addr.Is4In6() {
		return ec, fmt.Errorf("redirect-to-nexthop %s is not an IPv6 address", addr)
	}
	ip := addr.As16()
	// RFC 5701 Section 2: "The first high-order octet indicates whether a
	// particular sub-type of this community is transitive across Autonomous
	// Systems (ASes) (0x00), or not (0x40)."
	ec[0] = 0x00
	ec[1] = flowSpecSubtypeRedirectToIP
	copy(ec[2:18], ip[:])
	ec[18] = 0x00
	ec[19] = flowSpecRedirectToIPFlags(copyTraffic)
	return ec, nil
}

// flowSpecRedirectIPv6Prefix opens the text form of the rt-redirect-ipv6
// community: `redirect:[<IPv6>]:<value>`. It is the form
// IPv6ExtendedCommunity.AppendDecoded writes for type 0x000d (extcomm_decoded.go,
// appendExtCommIPv6Specific), so a community ze printed is one ze can send. The
// bracket is what tells it from the 8-octet `redirect:<administrator>:<value>`
// of RFC 8955 Section 7.4, whose administrator is never bracketed.
const flowSpecRedirectIPv6Prefix = "redirect:["

// ParseFlowSpecRedirectIPv6 reads one `redirect:[<IPv6>]:<value>` token into
// the rt-redirect-ipv6 community of RFC 8956 Section 6.1.
//
// matched is false when token does not open with `redirect:[`, and the caller
// then reads it as any other community. Once it does, every fault is refused by
// name, because the bracket already said which action the operator meant.
//
// The one table the config parser (config/routeattr_community.go
// ParseExtendedCommunity) and the `update text` parser
// (route/route_community.go ParseExtendedCommunityAttributes) both read, so the
// two cannot accept different spellings.
func ParseFlowSpecRedirectIPv6(token string) (IPv6ExtendedCommunity, bool, error) {
	rest, ok := strings.CutPrefix(token, flowSpecRedirectIPv6Prefix)
	if !ok {
		return IPv6ExtendedCommunity{}, false, nil
	}
	address, value, ok := strings.Cut(rest, "]:")
	if !ok {
		return IPv6ExtendedCommunity{}, true, fmt.Errorf(
			"invalid IPv6 redirect %q: write redirect:[<IPv6 address>]:<0-65535>", token)
	}
	addr, err := netip.ParseAddr(address)
	if err != nil {
		return IPv6ExtendedCommunity{}, true, fmt.Errorf(
			"invalid IPv6 redirect %q: %q is not an IPv6 address: write redirect:[<IPv6 address>]:<0-65535>",
			token, address)
	}
	ec, err := FlowSpecRedirectIPv6(addr, value)
	if err != nil {
		return IPv6ExtendedCommunity{}, true, fmt.Errorf("invalid IPv6 redirect %q: %w", token, err)
	}
	return ec, true, nil
}

// FlowSpecRedirectIPv6 returns the rt-redirect-ipv6 community: a redirect to
// the VRF that imports the IPv6-address-specific route-target addr:value.
//
// RFC 8956 Section 6.1: "This IPv6-Address-Specific Extended Community uses the
// same encoding as the IPv6-Address-Specific Route-Target Extended Community
// (Section 2 of [RFC5701]) with the Type value always 0x000d."
//
// It is 20 octets, so it rides IPV6_EXTENDED_COMMUNITIES (attribute 25), not
// the 8-octet EXTENDED_COMMUNITIES of the three RFC 8955 Section 7.4 forms
// FlowSpecRedirect writes.
//
//	octet 0      1      2 .. 17                         18 .. 19
//	+------+------+-------------------------------+----------------------+
//	| 0x00 | 0x0d | Global Administrator: IPv6    | Local Administrator  |
//	|      |      | address (16 octets)           | (2 octets)           |
//	+------+------+-------------------------------+----------------------+
//
// RFC 5701 Section 2: "Global Administrator field: 16 octets" and "Local
// Administrator field: 2 octets". A value wider than two octets is refused
// rather than truncated, because a truncated route-target names a different
// VRF.
func FlowSpecRedirectIPv6(addr netip.Addr, value string) (IPv6ExtendedCommunity, error) {
	var ec IPv6ExtendedCommunity
	if !addr.Is6() {
		return ec, fmt.Errorf(
			"redirect administrator %s is not an IPv6 address: an IPv4 one is written without brackets, redirect:%s:<value>",
			addr, addr)
	}
	if addr.Zone() != "" {
		return ec, fmt.Errorf(
			"redirect administrator %s carries a zone, which a route-target cannot hold: write the address without %%%s",
			addr, addr.Zone())
	}
	local, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return ec, fmt.Errorf("invalid redirect value %q: the IPv6 form's local administrator holds 0-65535", value)
	}
	ip := addr.As16()
	// RFC 8956 Section 6.1: "with the Type value always 0x000d".
	ec[0] = byte(extCommRedirectIPv6 >> 8)
	ec[1] = byte(extCommRedirectIPv6)
	copy(ec[2:18], ip[:])
	ec[18] = byte(local >> 8)
	ec[19] = byte(local)
	return ec, nil
}
