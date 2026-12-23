// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Translation contract
// Related: families.go -- the address families of a rule
//
// Pure translation functions mapping ze firewall Match/Action types to
// VPP ACL rule fields. These functions contain no I/O and no references
// to api.Channel; the backend composes their outputs into actual binary
// API calls. Keeping translation pure lets us unit-test the wire-level
// parameters without a running VPP.

package firewallvpp

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"

	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

// tableACLRules answers the VPP ACL of a chain in a table of the given family.
//
// VPP drops a packet that no rule of a bound ACL matches. The kernel never shows
// a packet to a table of the other address family, so for an ip or ip6 table the
// last rule permits that family. It hides no other chain of Ze: the verifier
// admits one filter chain per direction (refuseHiddenChains).
func tableACLRules(family firewall.TableFamily, ch *firewall.Chain) ([]acl_types.ACLRule, error) {
	held, supported := tableFamilies(family)
	if !supported {
		return nil, fmt.Errorf("chain %q: a table of family %s reached the VPP translation; verify refuses it", ch.Name, family)
	}
	chain, err := chainToACLRules(ch)
	if err != nil {
		return nil, err
	}
	var rules []acl_types.ACLRule
	for i := range chain {
		split := chain[i].inFamilies(held)
		if len(split) == 0 {
			return nil, fmt.Errorf("chain %q: a term that matches no packet of family %s reached the VPP translation; verify refuses it", ch.Name, family)
		}
		rules = append(rules, split...)
	}
	unjudged := defaultPolicyRule(firewall.PolicyAccept)
	return append(rules, unjudged.inFamilies(familiesBoth&^held)...), nil
}

// chainToACLRules translates all terms in a chain to a flat list of
// rules, each with the address families it reaches. The chain's default
// policy becomes the final catch-all rule.
func chainToACLRules(ch *firewall.Chain) ([]aclRule, error) {
	var rules []aclRule
	for i := range ch.Terms {
		termRules, err := translateTerm(&ch.Terms[i])
		if err != nil {
			return nil, err
		}
		rules = append(rules, termRules...)
	}
	rules = append(rules, defaultPolicyRule(ch.Policy))
	return rules, nil
}

func defaultPolicyRule(p firewall.Policy) aclRule {
	action := acl_types.ACL_ACTION_API_DENY
	if p == firewall.PolicyAccept {
		action = acl_types.ACL_ACTION_API_PERMIT
	}
	return aclRule{
		families: familiesBoth,
		ACLRule: acl_types.ACLRule{
			IsPermit:               action,
			SrcportOrIcmptypeFirst: 0,
			SrcportOrIcmptypeLast:  65535,
			DstportOrIcmpcodeFirst: 0,
			DstportOrIcmpcodeLast:  65535,
		},
	}
}

// refuseTwoVerdicts refuses a term that both accepts and drops. The kernel
// backend stops at the first of the two, and an ACL rule holds one. The verifier
// and the translation both ask it.
func refuseTwoVerdicts(location string, term *firewall.Term) error {
	accepts, drops := termVerdicts(term)
	// refuse-by-default: guards translateTerm -- a term with no accept holds at most one verdict
	if !accepts {
		return nil
	}
	// refuse-by-default: guards translateTerm -- a term with no drop holds at most one verdict
	if !drops {
		return nil
	}
	return opererr.New(
		location+": accept and drop in one term are not supported by backend vpp",
		"a VPP ACL rule accepts or drops the packets it matches, and cannot do both",
		"keep one of accept and drop in this term")
}

// translateTerm converts a ze Term into one rule and the address families
// it reaches. The verifier has refused every term this cannot translate;
// one that arrives here all the same is an error, never a wider rule.
func translateTerm(term *firewall.Term) ([]aclRule, error) {
	location := "term " + strconv.Quote(term.Name)
	if err := refuseTwoVerdicts(location, term); err != nil {
		return nil, err
	}
	if err := refuseMatchesTogether(location, term); err != nil {
		return nil, err
	}
	if err := refusePorts(location, term); err != nil {
		return nil, err
	}
	rule := acl_types.ACLRule{
		SrcportOrIcmptypeFirst: 0,
		SrcportOrIcmptypeLast:  65535,
		DstportOrIcmpcodeFirst: 0,
		DstportOrIcmpcodeLast:  65535,
	}

	var hasVerdict bool
	var hasICMPType bool

	for _, m := range term.Matches {
		if err := applyMatch(&rule, m, &hasICMPType); err != nil {
			return nil, fmt.Errorf("term %q: %w", term.Name, err)
		}
	}

	for _, a := range term.Actions {
		switch a.(type) {
		case firewall.Accept:
			rule.IsPermit = acl_types.ACL_ACTION_API_PERMIT
			hasVerdict = true
		case firewall.Drop:
			rule.IsPermit = acl_types.ACL_ACTION_API_DENY
			hasVerdict = true
		case firewall.FlowOffload:
			// VPP IS the fast path; silently ignored.
		}
	}

	if !hasVerdict {
		return nil, fmt.Errorf("term %q: no verdict action (accept/drop) found", term.Name)
	}

	families := termFamilies(term)
	if termHasLimit(term) {
		// The policer reads IPv4 packets only, and an IPv6 permit would let the
		// IPv6 packets of the term through at any rate. The verifier refuses
		// such a term (refuseLimitOnBothFamilies). One that arrives all the same
		// gets no IPv6 rule, so those packets meet the policy, which is drop.
		families &= familyIPv4
		if families == familiesNone {
			return nil, fmt.Errorf("term %q: a limit on IPv6 packets reached the VPP translation; verify refuses it", term.Name)
		}
	}
	return []aclRule{{ACLRule: rule, families: families}}, nil
}

func applyMatch(rule *acl_types.ACLRule, m firewall.Match, hasICMPType *bool) error {
	switch v := m.(type) {
	case firewall.MatchSourceAddress:
		// verifyOnePrefix refused any other count at commit; a model that
		// reaches here with one is a Ze defect, refused rather than
		// narrowed to its first prefix.
		if len(v.Prefixes) != 1 {
			return fmt.Errorf("source-address with %d prefixes reached the VPP translation; verify admits exactly one", len(v.Prefixes))
		}
		rule.SrcPrefix = prefixToVPP(v.Prefixes[0])
	case firewall.MatchDestinationAddress:
		if len(v.Prefixes) != 1 {
			return fmt.Errorf("destination-address with %d prefixes reached the VPP translation; verify admits exactly one", len(v.Prefixes))
		}
		rule.DstPrefix = prefixToVPP(v.Prefixes[0])
	case firewall.MatchProtocol:
		// ip_types.IPProto IS the IANA protocol number: VPP names the constants
		// after the registry and gives each one the registry's value (TCP=6,
		// SCTP=132, OSPF=89), and it has no constant at all for VRRP, which the
		// private table this replaced spelled as a bare 112. So the canonical
		// table is the value, not merely the key set, and no second table has
		// to be kept in step with it.
		num, ok := firewall.ProtocolNumber(v.Protocol)
		if !ok {
			return fmt.Errorf("unknown protocol %q", v.Protocol)
		}
		proto := ip_types.IPProto(num)
		rule.Proto = proto
		if proto == ip_types.IP_API_PROTO_ICMP || proto == ip_types.IP_API_PROTO_ICMP6 {
			if !*hasICMPType {
				rule.SrcportOrIcmptypeFirst = 0
				rule.SrcportOrIcmptypeLast = 255
				rule.DstportOrIcmpcodeFirst = 0
				rule.DstportOrIcmpcodeLast = 255
			}
		}
	case firewall.MatchSourcePort:
		if len(v.Ranges) != 1 {
			return fmt.Errorf("source-port with %d ranges reached the VPP translation; verify admits exactly one", len(v.Ranges))
		}
		rule.SrcportOrIcmptypeFirst = v.Ranges[0].Lo
		rule.SrcportOrIcmptypeLast = v.Ranges[0].Hi
	case firewall.MatchDestinationPort:
		if len(v.Ranges) != 1 {
			return fmt.Errorf("destination-port with %d ranges reached the VPP translation; verify admits exactly one", len(v.Ranges))
		}
		rule.DstportOrIcmpcodeFirst = v.Ranges[0].Lo
		rule.DstportOrIcmpcodeLast = v.Ranges[0].Hi
	case firewall.MatchConnState:
		return errors.New("connection-state reached the VPP translation; a VPP ACL rule cannot test it, and verify refuses it")
	case firewall.MatchICMPType:
		*hasICMPType = true
		rule.Proto = ip_types.IP_API_PROTO_ICMP
		rule.SrcportOrIcmptypeFirst = uint16(v.Type)
		rule.SrcportOrIcmptypeLast = uint16(v.Type)
		rule.DstportOrIcmpcodeFirst = 0
		rule.DstportOrIcmpcodeLast = 255
	case firewall.MatchICMPv6Type:
		*hasICMPType = true
		rule.Proto = ip_types.IP_API_PROTO_ICMP6
		rule.SrcportOrIcmptypeFirst = uint16(v.Type)
		rule.SrcportOrIcmptypeLast = uint16(v.Type)
		rule.DstportOrIcmpcodeFirst = 0
		rule.DstportOrIcmpcodeLast = 255
	case firewall.MatchTCPFlags:
		rule.Proto = ip_types.IP_API_PROTO_TCP
		rule.TCPFlagsValue = uint8(v.Flags)
		mask := uint8(v.Mask)
		if mask == 0 {
			mask = uint8(v.Flags)
		}
		rule.TCPFlagsMask = mask
	default:
		// Matches are an open set, and a rule that left one out would take
		// packets the term does not name.
		return fmt.Errorf("match %T reached the VPP translation, which has no ACL field for it", m)
	}
	return nil
}

// prefixToVPP converts a Go netip.Prefix to a VPP ip_types.Prefix.
func prefixToVPP(p netip.Prefix) ip_types.Prefix {
	addr := p.Masked().Addr()
	bits := p.Bits()
	if addr.Is4() {
		a4 := addr.As4()
		return ip_types.Prefix{
			Address: ip_types.Address{
				Af: ip_types.ADDRESS_IP4,
				Un: ip_types.AddressUnionIP4(ip_types.IP4Address(a4)),
			},
			Len: uint8(bits),
		}
	}
	a16 := addr.As16()
	return ip_types.Prefix{
		Address: ip_types.Address{
			Af: ip_types.ADDRESS_IP6,
			Un: ip_types.AddressUnionIP6(ip_types.IP6Address(a16)),
		},
		Len: uint8(bits),
	}
}
