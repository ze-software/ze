// Design: docs/architecture/ike/ipsec-3-data-model.md -- the typed model between YANG and the engine
// Related: traffic_selector.go -- PortSelector, the port form both surfaces share
// Related: validate.go -- spdRankMin and ValidatePolicyOrder, the rank range this file shares
// RFC: standards/rfc/short/rfc4301.md -- SPD dispositions and ordering (Sections 4.4.1, 4.4.1.1, 7.4)

package ipsec

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ErrSPDPolicy is the sentinel every refusal in this file wraps, so a caller can tell
// an operator-authored SPD entry apart from a peer or a group failure.
var ErrSPDPolicy = errors.New("ipsec spd policy")

// SPDDirection names which half of the Security Policy Database an entry belongs to.
//
// RFC 4301 Section 4.4.1 splits the database: "SPD-O: ... entries that define the
// policy for outbound traffic" and "SPD-I: ... entries that define the policy for
// inbound traffic". A policy is one-way, so an entry names one of them, or asks for
// the mirrored pair.
//
// The zero value names NEITHER, following the 1-based convention Mode and SADir use
// in the dataplane package. An entry that reached the engine with an unset direction
// skipped the parser, and installing it into a direction chosen here would put the
// operator's rule on a side they did not name.
type SPDDirection uint8

const (
	// SPDDirOut is RFC 4301's SPD-O: traffic leaving for the unprotected side.
	SPDDirOut SPDDirection = 1
	// SPDDirIn is RFC 4301's SPD-I: traffic arriving from the unprotected side.
	SPDDirIn SPDDirection = 2
	// SPDDirBoth installs the mirrored pair, one entry in each database.
	SPDDirBoth SPDDirection = 3
)

// String renders the operator spelling of this direction.
func (d SPDDirection) String() string {
	// enumeration: gated by TestVocabularyMatchesModel
	switch d {
	case SPDDirOut:
		return "out"
	case SPDDirIn:
		return "in"
	case SPDDirBoth:
		return "both"
	case 0:
		return "unspecified"
	default:
		panic("BUG: unknown operator SPD direction")
	}
}

// spdDirections is every direction an operator can name, in the order a refusal
// lists them. String above carries the spelling of each one, so the parser and
// the refusal below read the vocabulary from there rather than writing a second
// copy of it (ai/rules/principles.md).
var spdDirections = []SPDDirection{SPDDirOut, SPDDirIn, SPDDirBoth}

// parseSPDDirection answers the direction an operator named. The second result
// reports whether the word names one, and the caller MUST refuse a word it does
// not. A word read as no direction would install the entry on the side the
// struct default names rather than on the side the operator wrote.
func parseSPDDirection(word string) (SPDDirection, bool) {
	for _, direction := range spdDirections {
		if direction.String() == word {
			return direction, true
		}
	}
	return 0, false
}

// spdDirectionWords lists the accepted spellings for a refusal.
func spdDirectionWords() string {
	words := make([]string, 0, len(spdDirections))
	for _, direction := range spdDirections {
		words = append(words, direction.String())
	}
	return textbuf.Join(words, ", ")
}

// SPDPolicy is one operator-authored entry of the Security Policy Database.
//
// It carries the two dispositions of RFC 4301 Section 4.4.1 that no peer can produce.
// A PROTECT entry names an ESP transform and a peer to negotiate keys with, so it is
// written under site-to-site peer and reaches the dataplane through childPolicies.
// A BYPASS or a DISCARD entry names neither, so nothing negotiates it and nothing
// would install it without this type.
//
// Section 7.4 is why the DISCARD half exists: "All implementations MUST support
// DISCARDing of fragments using the normal SPD packet classification mechanisms."
// The disposition alone is not the obligation; an administrator has to be able to
// write one, which is what this type and its YANG list are.
type SPDPolicy struct {
	// Name identifies the entry in the configuration and in show output. It never
	// reaches a dataplane, which identifies a policy by its selector alone.
	Name string

	// Action is the disposition. It is SPActionBypass or SPActionDiscard, never
	// SPActionProtect: parseSPDPolicy refuses an absent or a protect value rather
	// than letting the SPAction zero value read as a disposition the operator did
	// not write (ai/rules/principles.md).
	Action dataplane.SPAction

	// Order is where this entry sits in the operator's total ordering of the
	// database. LOWER VALUE MEANS HIGHER PRECEDENCE, matching SPParams.Priority and
	// SiteToSitePeer.PolicyPriority, so one number means one thing across the
	// surface.
	Order uint32

	// Direction is which half of the database the entry belongs to.
	Direction SPDDirection

	// Protocol is the next-layer protocol selector of Section 4.4.1.1. Zero is that
	// section's ANY.
	Protocol uint8

	// LocalPrefix and RemotePrefix are the address selectors, always as written by
	// the operator: local is Ze's own side. The inbound entry of a both-direction
	// pair swaps them, because the local side of a flow is the DESTINATION of an
	// inbound packet, and that swap happens where the entry becomes SPParams rather
	// than here.
	LocalPrefix  *net.IPNet
	LocalPort    PortSelector
	RemotePrefix *net.IPNet
	RemotePort   PortSelector

	// ICMP is the ICMP message type and code selector of Section 4.4.1.1, read only
	// when Protocol is 1 (ICMP) or 58 (ICMPv6). Its zero value is that section's "ANY
	// type and ANY code", which is also what an entry with neither leaf means.
	ICMP ICMPSelector
}

// ICMPSelector is the ICMP message type and code selector of one SPD entry.
//
// RFC 4301 Section 4.4.1.1: "This 16-bit selector can contain a single type and a
// range of codes, a single type and ANY code, and ANY type and ANY code." Those are
// the three forms this type holds, and no other: a code without a type is not one of
// them, and validate refuses it.
//
// The ICMP type and code are not a local or a remote field. An ICMP message carries one
// type and one code whichever way it travels, so a both-direction entry installs the
// same selector in each direction rather than swapping it as it swaps ports.
type ICMPSelector struct {
	// HasType is false for ANY type, and Type is then unused.
	HasType bool
	Type    uint8
	// HasCode is false for ANY code. When it is true, CodeStart..CodeEnd is the
	// inclusive range of codes; a single code has CodeStart equal to CodeEnd.
	HasCode   bool
	CodeStart uint8
	CodeEnd   uint8
}

// IsAny reports whether the selector constrains neither the type nor the code.
func (s ICMPSelector) IsAny() bool { return !s.HasType && !s.HasCode }

// parseSPDPolicies reads the operator's policy list from the ipsec container.
// An absent list yields no entries, which is what every configuration written
// before the list existed carries.
func parseSPDPolicies(t *config.Tree) (map[string]SPDPolicy, error) {
	entries := t.GetListOrdered("policy")
	out := make(map[string]SPDPolicy, len(entries))
	for _, entry := range entries {
		p, err := parseSPDPolicy(entry.Key, entry.Value)
		if err != nil {
			return nil, err
		}
		out[entry.Key] = p
	}
	return out, nil
}

// parseSPDPolicy reads one entry. Every default it resolves is written here rather
// than left to a Go zero value, because two of the fields have a zero that reads as a
// legitimate value: SPAction's zero is PROTECT and SPDDirection's zero is no
// direction at all.
func parseSPDPolicy(name string, t *config.Tree) (SPDPolicy, error) {
	if err := validateName(name); err != nil {
		return SPDPolicy{}, fmt.Errorf("%w %q: %w", ErrSPDPolicy, name, err)
	}

	p := SPDPolicy{
		Name: name,
		// The YANG default. Resolved here so a policy that reaches the engine
		// carries a rank the kernel can order, never a zero that ties with every
		// policy installed without a priority (spdRankMin).
		Order:      1000,
		Direction:  SPDDirBoth,
		LocalPort:  AnyPort(),
		RemotePort: AnyPort(),
	}

	action, ok := t.Get("action")
	if !ok {
		return p, fmt.Errorf(
			"%w %q: action is required; accepted values are bypass and discard",
			ErrSPDPolicy, name)
	}
	switch action {
	case "bypass":
		p.Action = dataplane.SPActionBypass
	case "discard":
		p.Action = dataplane.SPActionDiscard
	default:
		return p, fmt.Errorf(
			"%w %q: action %q is not an SPD disposition this list carries; accepted values are bypass and discard. "+
				"A protect entry names a transform and a peer, so it is written under site-to-site peer",
			ErrSPDPolicy, name, action)
	}

	if v, ok := t.Get("order"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return p, fmt.Errorf("%w %q: order %q is not a number: %w", ErrSPDPolicy, name, v, err)
		}
		p.Order = uint32(n)
	}

	if v, ok := t.Get("direction"); ok {
		direction, known := parseSPDDirection(v)
		if !known {
			return p, fmt.Errorf(
				"%w %q: direction %q is not a side of the IPsec boundary; accepted values are %s",
				ErrSPDPolicy, name, v, spdDirectionWords())
		}
		p.Direction = direction
	}

	if v, ok := t.Get("protocol"); ok {
		proto, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return p, fmt.Errorf("%w %q: protocol %q is not a number in 0..255: %w", ErrSPDPolicy, name, v, err)
		}
		p.Protocol = uint8(proto)
	}

	icmp, err := parseICMPSelector(name, t)
	if err != nil {
		return p, err
	}
	p.ICMP = icmp

	for _, side := range []struct {
		name   string
		prefix **net.IPNet
		port   *PortSelector
	}{
		{sideLocal, &p.LocalPrefix, &p.LocalPort},
		{sideRemote, &p.RemotePrefix, &p.RemotePort},
	} {
		sub := t.GetContainer(side.name)
		if sub == nil {
			continue
		}
		if v, ok := sub.Get("prefix"); ok {
			_, n, err := net.ParseCIDR(v)
			if err != nil {
				return p, fmt.Errorf("%w %q: %s prefix %q: %w", ErrSPDPolicy, name, side.name, v, err)
			}
			*side.prefix = n
		}
		if v, ok := sub.Get("port"); ok {
			sel, err := parseSPDPort(name, side.name, v)
			if err != nil {
				return p, err
			}
			*side.port = sel
		}
	}

	return p, nil
}

// parseICMPSelector reads the icmp-type and icmp-code leaves. An absent leaf and the
// word any both mean ANY. The code is one number or a range written start-end.
func parseICMPSelector(name string, t *config.Tree) (ICMPSelector, error) {
	var sel ICMPSelector
	if v, ok := t.Get("icmp-type"); ok && v != portAnyKeyword {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return sel, fmt.Errorf("%w %q: icmp-type %q is not an ICMP type; accepted values are any or a number in 0..255",
				ErrSPDPolicy, name, v)
		}
		sel.HasType, sel.Type = true, uint8(n)
	}
	v, ok := t.Get("icmp-code")
	// refuse-by-default: guards ICMPSelector.IsAny -- an absent icmp-code leaf is ANY code, which HasCode false records
	if !ok {
		return sel, nil
	}
	if v == portAnyKeyword {
		return sel, nil
	}
	startText, endText, isRange := strings.Cut(v, "-")
	if !isRange {
		endText = startText
	}
	start, errStart := strconv.ParseUint(startText, 10, 8)
	end, errEnd := strconv.ParseUint(endText, 10, 8)
	if errStart != nil {
		return sel, fmt.Errorf("%w %q: icmp-code %q is not an ICMP code; accepted values are any, a number in 0..255, or a range start-end within 0..255",
			ErrSPDPolicy, name, v)
	}
	if errEnd != nil {
		return sel, fmt.Errorf("%w %q: icmp-code %q is not an ICMP code; accepted values are any, a number in 0..255, or a range start-end within 0..255",
			ErrSPDPolicy, name, v)
	}
	if start > end {
		return sel, fmt.Errorf("%w %q: icmp-code range %q starts above its end; write the lower code first, as %d-%d",
			ErrSPDPolicy, name, v, end, start)
	}
	sel.HasCode, sel.CodeStart, sel.CodeEnd = true, uint8(start), uint8(end)
	return sel, nil
}

// parseSPDPort reads one port leaf.
//
// It accepts ANY and one exact port and refuses everything else, which is exactly
// what the kernel selector Ze programs can express (xfrmSelectorPort, xfrm_linux.go).
// OPAQUE is refused rather than accepted: RFC 4301 Section 4.4.1.1 defines it as "the
// selector field is not available", which describes a PACKET rather than a rule an
// operator writes, and the traffic-selector list carries it only because RFC 7296
// Section 3.13.1 puts it on the wire.
func parseSPDPort(name, side, v string) (PortSelector, error) {
	if v == "" || v == portAnyKeyword {
		return PortSelector{Form: PortAny}, nil
	}
	port, err := strconv.ParseUint(v, 10, 16)
	if err != nil || port == 0 {
		return PortSelector{}, fmt.Errorf(
			"%w %q: %s port %q is not a port; accepted values are any or a port number in 1..65535",
			ErrSPDPolicy, name, side, v)
	}
	return PortSelector{Form: PortSingle, Port: uint16(port)}, nil
}

// ValidateSPDPolicies refuses every operator SPD entry a dataplane cannot program
// exactly, and every entry whose order is outside the SPD rank range.
//
// It runs at config verify, which is the only place the operator can still act on the
// refusal (ai/rules/protocol.md). An entry approximated at install time would bypass
// or discard traffic the operator never named, and this list is the one surface where
// a widened selector is a security failure in both directions: a widened BYPASS
// passes protected traffic in the clear, and a widened DISCARD black-holes traffic
// the operator meant to carry.
func (c *IPsecConfig) ValidateSPDPolicies() error {
	for name := range c.Policies {
		if err := c.Policies[name].validate(); err != nil {
			return err
		}
	}
	return nil
}

// validate holds the per-entry rules. It is a method on the entry so the same checks
// run for a policy that arrives from anywhere, not only from the config tree.
func (p SPDPolicy) validate() error {
	if p.LocalPrefix == nil {
		return fmt.Errorf("%w %q: local prefix is required", ErrSPDPolicy, p.Name)
	}
	if p.RemotePrefix == nil {
		return fmt.Errorf("%w %q: remote prefix is required", ErrSPDPolicy, p.Name)
	}

	// A kernel selector carries ONE address family (XfrmSelector.Family, vendor
	// nl/xfrm_linux.go). A mixed pair therefore has no faithful projection, and
	// picking a family here would install a rule over addresses the operator did not
	// write.
	if (p.LocalPrefix.IP.To4() != nil) != (p.RemotePrefix.IP.To4() != nil) {
		return fmt.Errorf(
			"%w %q: local prefix %s and remote prefix %s are different address families, and one policy selector carries one family",
			ErrSPDPolicy, p.Name, p.LocalPrefix, p.RemotePrefix)
	}

	// RFC 4301 Section 4.4.1: "Thus, a user or administrator MUST be able to order
	// the entries to express a desired access control policy." The order shares the
	// rank range of a peer's policy-priority (spdRankMin), so one number means one
	// thing across the database; a 0 would tie with every policy another tool
	// installs without a priority, and the kernel would let insertion order decide.
	if !spdRankValid(p.Order) {
		return fmt.Errorf(
			"%w %q: order %d is not a rank. A rank runs from %d to %d, and the lowest is "+
				"searched first. Set a rank in that range: set vpn ipsec policy %s order <rank>",
			ErrSPDPolicy, p.Name, p.Order, spdRankMin, spdRankMax, p.Name)
	}

	// RFC 4301 Section 4.4.1.1 lists the port selectors under "Next Layer Protocol",
	// and the port fields exist only for a protocol that carries them. A port
	// selector under protocol 0 asks the classifier to read a field it has not been
	// told is there, and the kernel would match it against whatever the transport
	// header decode left in the flow key.
	if !p.LocalPort.IsAny() || !p.RemotePort.IsAny() {
		if !protocolCarriesPorts(p.Protocol) {
			return opererr.Wrap(ErrSPDPolicy,
				"policy "+strconv.Quote(p.Name)+": a port selector needs a protocol that carries ports, "+
					"and protocol is "+textbuf.StringUint8(p.Protocol),
				"only 6 (TCP), 17 (UDP), 132 (SCTP) and 136 (UDP-Lite) carry ports this policy can select, "+
					"so the port would match a field the packet does not have; to match every port instead, set both ports to any",
				"set vpn ipsec policy "+p.Name+" protocol <6|17|132|136>")
		}
		if p.Protocol == protoDCCP {
			return opererr.Wrap(ErrSPDPolicy,
				"policy "+strconv.Quote(p.Name)+" names a specific DCCP port",
				"DCCP defines ports, but Linux XFRM does not copy DCCP ports into its flow selector, so this policy cannot select that port exactly",
				"set vpn ipsec policy "+p.Name+" local port any; set vpn ipsec policy "+p.Name+" remote port any")
		}
	}

	return p.validateICMP()
}

// validateICMP refuses an ICMP type or code selector the entry cannot carry.
func (p SPDPolicy) validateICMP() error {
	if p.ICMP.IsAny() {
		return nil
	}
	// RFC 4301 Section 4.4.1.1: "If the Next Layer Protocol value is ICMP, then there
	// is a 16-bit selector for the ICMP message type and code." The field exists only
	// under ICMP: under any other protocol the kernel would compare the type and code
	// against that protocol's ports (or against nothing), which is a different rule.
	if !dataplane.IsICMPProto(p.Protocol) {
		return fmt.Errorf(
			"%w %q: icmp-type and icmp-code need protocol 1 (ICMP) or 58 (ICMPv6), and protocol is %d. "+
				"Set protocol to 1 or 58, or set icmp-type and icmp-code to any",
			ErrSPDPolicy, p.Name, p.Protocol)
	}
	// RFC 4301 Section 4.4.1.1: "If the Next Layer Protocol value is ICMP, then there
	// is a 16-bit selector for the ICMP message type and code." validate has already
	// refused a pair of two families, so the local prefix names the entry's family.
	if family := icmpFamilyOf(p.LocalPrefix); p.Protocol != family.proto {
		return fmt.Errorf(
			"%w %q: icmp-type and icmp-code under protocol %d select %s messages, but local prefix %s and "+
				"remote prefix %s are %s, which carries %s as protocol %d, so the entry would match no packet. "+
				"Set protocol to %d, or use %s prefixes",
			ErrSPDPolicy, p.Name, p.Protocol, family.otherMessage, p.LocalPrefix, p.RemotePrefix,
			family.name, family.message, family.proto, family.proto, family.otherName)
	}
	// RFC 4301 Section 4.4.1.1: "This 16-bit selector can contain a single type and a
	// range of codes, a single type and ANY code, and ANY type and ANY code." A code
	// under ANY type is none of the three.
	if p.ICMP.HasCode && !p.ICMP.HasType {
		return fmt.Errorf(
			"%w %q: icmp-code needs an icmp-type, because RFC 4301 Section 4.4.1.1 gives a code range only under a single type. "+
				"Set icmp-type, or set icmp-code to any",
			ErrSPDPolicy, p.Name)
	}
	return p.validateICMPFragments()
}

// validateICMPFragments refuses an entry whose outbound half would also match every
// forwarded ICMP fragment.
//
// Linux reads no ICMP type or code from a fragment, initial or not, so the flow its
// policy lookup sees carries type 0 code 0 (net/core/flow_dissector.c,
// __skb_flow_dissect; net/xfrm/xfrm_policy.c, decode_session4 and decode_session6). On
// the forward path the outbound lookup runs before any reassembly (ip_forward calls
// xfrm4_route_forward, net/ipv4/ip_forward.c; ip6_forward calls xfrm6_route_forward,
// net/ipv6/ip6_output.c), so an outbound entry for type 0 with a code range that holds 0
// also takes every forwarded ICMP fragment between its prefixes, whatever message the
// fragment belongs to. As a BYPASS it sends in the clear the fragments of ICMP traffic
// another entry protects, which is the hazard RFC 4301 Section 7.4 names: "The concern
// is that BYPASS of a cleartext, non-initial fragment arriving at an IPsec
// implementation could undermine the security afforded IPsec-protected traffic directed
// to the same destination." As a DISCARD it drops fragments the operator never named.
// Either way the installed entry is wider than the one written, so it is refused.
//
// The inbound half is not affected: a packet for this node is reassembled before its
// policy check (ip_local_deliver, net/ipv4/ip_input.c). An in entry for that type and
// code is therefore accepted, and its forward projection is not built
// (engine/spd_policy.go, spdEntryHasTransit), because the forward check runs before any
// reassembly as the outbound lookup does.
func (p SPDPolicy) validateICMPFragments() error {
	if p.Direction == SPDDirIn {
		return nil
	}
	if p.ICMP.MatchesFragmentTypeCode() {
		return p.icmpFragmentsError()
	}
	return nil
}

// icmpFragmentsError is validateICMPFragments' refusal, naming the entry, the cause and
// both fixes.
func (p SPDPolicy) icmpFragmentsError() error {
	return fmt.Errorf(
		"%w %q: icmp-type 0 with icmp-code %s includes type 0 code 0, which is what Linux reads from every IP fragment, "+
			"and forwarded traffic is classified before it is reassembled, so the outbound half of this entry would also "+
			"take every forwarded ICMP fragment from %s to %s, whatever message it belongs to. "+
			"Set direction in (traffic for this node is reassembled before it is classified), or set icmp-code to a range that starts at 1",
		ErrSPDPolicy, p.Name, p.ICMP.codeText(), p.LocalPrefix, p.RemotePrefix)
}

// MatchesFragmentTypeCode reports whether the selector matches ICMP type 0 code 0, the
// type and code the kernel reads from a fragment (validateICMPFragments). The engine
// asks it before it projects an entry onto the forward lookup (spdEntryHasTransit).
func (s ICMPSelector) MatchesFragmentTypeCode() bool {
	typeZero := s.HasType && s.Type == 0
	if s.HasCode {
		return typeZero && s.CodeStart == 0
	}
	return typeZero
}

// codeText renders the code selector as the operator writes it: any, one code, or a
// start-end range.
func (s ICMPSelector) codeText() string {
	switch {
	case s.HasCode && s.CodeStart == s.CodeEnd:
		return portDecimal(uint16(s.CodeStart))
	case s.HasCode:
		return portDecimal(uint16(s.CodeStart)) + "-" + portDecimal(uint16(s.CodeEnd))
	default:
		// ANY code: HasCode false.
		return portAnyKeyword
	}
}

// icmpFamily is the ICMP protocol one address family carries, with the names an error
// message gives it and the other family.
type icmpFamily struct {
	proto                 uint8
	name, otherName       string
	message, otherMessage string
}

// icmpFamilyOf answers which ICMP protocol a prefix's family carries: ICMP (1) under
// IPv4 and ICMPv6 (58) under IPv6. The two number their message types apart (ICMPv4
// echo request is type 8, ICMPv6 echo request is type 128), so a type and code
// selector means something only under the protocol of its own family.
func icmpFamilyOf(prefix *net.IPNet) icmpFamily {
	if prefix.IP.To4() != nil {
		return icmpFamily{proto: dataplane.UpperProtoICMP, name: "IPv4", otherName: "IPv6",
			message: "ICMP", otherMessage: "ICMPv6"}
	}
	return icmpFamily{proto: dataplane.UpperProtoICMPv6, name: "IPv6", otherName: "IPv4",
		message: "ICMPv6", otherMessage: "ICMP"}
}

// protocolCarriesPorts reports whether an IP protocol number names a transport that
// has port fields. RFC 4301 Section 4.4.1.1 names TCP, UDP and SCTP; DCCP
// (RFC 4340 Section 5.1) and UDP-Lite (RFC 3828 Section 3.1) define them too.
// This says what the protocol defines, independently of backend support.
func protocolCarriesPorts(proto uint8) bool {
	switch proto {
	case protoTCP, protoUDP, protoDCCP, protoSCTP, protoUDPLite:
		return true
	}
	return false
}

// IP protocol numbers of transports with defined ports, plus Mobility Header's
// special Type selector (IANA "Protocol Numbers" registry).
const (
	protoTCP     uint8 = 6
	protoUDP     uint8 = 17
	protoDCCP    uint8 = 33
	protoSCTP    uint8 = 132
	protoUDPLite uint8 = 136
	// MobilityHeaderProtocol carries an MH Type in the high octet of the IKE
	// port value, per RFC 7296 Section 3.13.1, rather than transport ports.
	MobilityHeaderProtocol uint8 = 135
)
