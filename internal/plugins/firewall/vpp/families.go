// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- which address families a term reaches
// Related: translate.go -- the rules these families expand
// Related: verify.go -- the commit-time refusals
// Upstream: https://github.com/FDio/vpp/tree/v26.06, src/plugins/acl/acl.c (acl_add_list)
// and src/plugins/acl/public_inlines.h (single_acl_match_5tuple).
//
// A VPP ACL rule holds one address family, read from its source prefix, and
// never matches a packet of the other one. A rule whose prefixes were left empty
// is an IPv4 rule. A term of the config has no such limit, so this file says
// which families a term reaches, and refuses the matches that no one rule holds
// together.

package firewallvpp

import (
	"errors"
	"net/netip"

	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

const protocolUDP = 17

// ipFamilies is a set of address families.
type ipFamilies uint8

const (
	familiesNone ipFamilies = 0
	familyIPv4   ipFamilies = 1
	familyIPv6   ipFamilies = 2
	familiesBoth ipFamilies = familyIPv4 | familyIPv6
)

// aclRule is one rule before the split by address family. Its prefixes hold a
// family only when the term names an address.
type aclRule struct {
	acl_types.ACLRule
	families ipFamilies
}

// inFamilies answers one VPP rule for each family that both the rule and held
// name, IPv4 first. VPP refuses a rule whose two prefixes differ in family.
func (r *aclRule) inFamilies(held ipFamilies) []acl_types.ACLRule {
	families := r.families & held
	var rules []acl_types.ACLRule
	if families&familyIPv4 != 0 {
		rules = append(rules, r.in(ip_types.ADDRESS_IP4))
	}
	if families&familyIPv6 != 0 {
		rules = append(rules, r.in(ip_types.ADDRESS_IP6))
	}
	return rules
}

func (r *aclRule) in(family ip_types.AddressFamily) acl_types.ACLRule {
	rule := r.ACLRule
	rule.SrcPrefix.Address.Af = family
	rule.DstPrefix.Address.Af = family
	return rule
}

// tableFamilies answers the packets a table judges, and false for a table whose
// packets no VPP ACL rule describes.
func tableFamilies(family firewall.TableFamily) (ipFamilies, bool) {
	// Every other family is refused, one a later model adds included.
	//exhaustive:ignore
	switch family {
	case firewall.FamilyInet:
		return familiesBoth, true
	case firewall.FamilyIP:
		return familyIPv4, true
	case firewall.FamilyIP6:
		return familyIPv6, true
	}
	return familiesNone, false
}

// termFamilies answers the families a packet of the term can have. It answers
// familiesNone when two of them name different ones, so no packet matches both.
//
// A protocol names no family: the kernel backend compares the protocol number
// alone, so protocol icmpv6 also takes an IPv4 packet of protocol 58. NFProto
// names one, and it is set on a term whose matches do not.
func termFamilies(term *firewall.Term) ipFamilies {
	families := familiesBoth
	if term.NFProto == firewall.FamilyIP {
		families = familyIPv4
	}
	if term.NFProto == firewall.FamilyIP6 {
		families = familyIPv6
	}
	for _, m := range term.Matches {
		switch v := m.(type) {
		case firewall.MatchSourceAddress:
			families &= prefixFamilies(v.Prefixes)
		case firewall.MatchDestinationAddress:
			families &= prefixFamilies(v.Prefixes)
		case firewall.MatchICMPType:
			families &= familyIPv4
		case firewall.MatchICMPv6Type:
			families &= familyIPv6
		}
	}
	return families
}

func prefixFamilies(prefixes []netip.Prefix) ipFamilies {
	families := familiesNone
	for _, prefix := range prefixes {
		if prefix.Addr().Is4() {
			families |= familyIPv4
		} else {
			families |= familyIPv6
		}
	}
	return families
}

// refuseMatchesTogether refuses a term whose matches a VPP ACL rule can hold one
// by one and not together. The verifier and the translation both ask it.
func refuseMatchesTogether(location string, term *firewall.Term) error {
	var faults []error
	if protocolsConflict(term) {
		faults = append(faults, opererr.New(
			location+": matches of different protocols in one term are not supported by backend vpp",
			"no packet has two protocols, and a VPP ACL rule holds one, so the rule would match packets this term does not",
			"keep the matches of one protocol in this term, or "+kernelFix))
	}
	if termFamilies(term) == familiesNone {
		faults = append(faults, opererr.New(
			location+": IPv4 and IPv6 matches in one term are not supported by backend vpp",
			"no packet is both, and a VPP ACL rule holds one address family",
			"keep the matches of one address family in this term, or "+kernelFix))
	}
	return errors.Join(faults...)
}

// protocolsConflict reports two matches that require different IP protocols.
func protocolsConflict(term *firewall.Term) bool {
	held, found := byte(0), false
	for _, m := range term.Matches {
		protocol, known := impliedProtocol(m)
		if !known {
			continue
		}
		if found {
			if protocol != held {
				return true
			}
		}
		held, found = protocol, true
	}
	return false
}

// refusePorts refuses a port match that a VPP ACL rule would misread. VPP
// compares the ports only for a rule with a protocol (single_acl_match_5tuple),
// and it reads them from TCP and UDP alone: a packet of another protocol has two
// zeros there, or its ICMP type and code (acl_fill_5tuple_l4_and_pkt_data).
//
// A term of two protocols has no single one to judge the ports by, so MUST be
// called only after refuseMatchesTogether admitted the term.
func refusePorts(location string, term *firewall.Term) error {
	port, named, carriesPorts := false, false, false
	for _, m := range term.Matches {
		if protocol, known := impliedProtocol(m); known {
			named = true
			carriesPorts = protocol == protocolTCP || protocol == protocolUDP
		}
		switch m.(type) {
		case firewall.MatchSourcePort, firewall.MatchDestinationPort:
			port = true
		}
	}
	if !port {
		return nil
	}
	if !named {
		return opererr.New(
			location+": a port match needs a protocol match with backend vpp",
			"a VPP ACL rule compares ports only when it names a protocol, so this term would take the packets of every port",
			"add protocol tcp or protocol udp to this term, or "+kernelFix)
	}
	if !carriesPorts {
		return opererr.New(
			location+": a port match beside a protocol other than tcp or udp is not supported by backend vpp",
			"a VPP ACL reads the ports of TCP and UDP packets only, so this term would match other packets than it names",
			"delete the port match from this term, or "+kernelFix)
	}
	return nil
}

// refuseTermOutsideTable refuses a term that names packets its table never sees.
func refuseTermOutsideTable(location string, family firewall.TableFamily, term *firewall.Term) error {
	held, supported := tableFamilies(family)
	// refuse-by-default: guards verifyTerm -- verifyTable refuses the family of the table itself
	if !supported {
		return nil
	}
	named := termFamilies(term)
	// refuse-by-default: guards verifyTerm -- refuseMatchesTogether refuses a term of no family
	if named == familiesNone {
		return nil
	}
	if named&held != familiesNone {
		return nil
	}
	return opererr.New(
		location+": the matches name packets that a table of family "+family.String()+" never sees",
		"the term would match nothing, and backend vpp writes no rule for it",
		"use a match of the family of the table, or set family inet on the table")
}
