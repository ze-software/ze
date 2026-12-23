// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Commit-time rejection matrix

package firewallvpp

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// aclTagMaxLen is the longest name VPP keeps whole in the string[64] of an ACL
// tag, a NAT tag and a policer name: the last octet ends the string. VPP refuses
// an ACL tag of 64 octets (acl_add_list), and cuts a policer name of 64 when it
// lists the policer, so Ze would not know its own again. Reject at verify so
// the operator picks shorter names.
const aclTagMaxLen = 63

// refuseHiddenChains refuses filter chains that VPP would never reach. It binds
// the ACLs of every chain of one direction to each interface, and the first
// rule that matches decides (linear_multi_acl_match_5tuple). Each ACL ends in
// the policy of its chain, which matches every packet, so only the first counts.
//
// A chain that says the same as the first loses nothing by that. The FlowSpec
// table is such a pair: the same rules on hook forward and on hook input.
func refuseHiddenChains(desired []firewall.Table, arriving bool) error {
	var chains, writers textbuf.Buffer
	var first *firewall.Chain
	var firstFamily firewall.TableFamily
	hidden := false
	for i := range desired {
		tbl := &desired[i]
		here := false
		for j := range tbl.Chains {
			ch := &tbl.Chains[j]
			if !filtersPackets(ch, arriving) {
				continue
			}
			here = true
			if first == nil {
				first, firstFamily = ch, tbl.Family
			} else {
				chains.Str(" and ")
				if tbl.Family != firstFamily || !sameFilter(first, ch) {
					hidden = true
				}
			}
			chains.Str("table ").Quoted(tbl.OperatorName()).Str(" chain ").Quoted(ch.Name)
		}
		if !here {
			continue
		}
		// The operator wrote no chain in a reserved table, so say who did.
		if control, reserved := firewall.TableControlOf(tbl.Name); reserved {
			writers.Str("; the ").Str(control.Plugin).Str(" writes table ").Quoted(tbl.OperatorName()).
				Str(", its rules follow ").Str(control.Decides).Str(", and this command shows them: ").Str(control.Command)
		}
	}
	if !hidden {
		return nil
	}
	packets := "leave (hooks output and postrouting)"
	if arriving {
		packets = "arrive (hooks input, forward, prerouting and ingress)"
	}
	what := chains.Str(": more than one filter chain for the packets that ").Str(packets).
		Str(" is not supported by backend vpp").String()
	return opererr.New(what,
		"VPP reads these chains one after the other, and the policy of the first decides every packet, so the others would do nothing"+writers.String(),
		"keep one of these chains, with the terms of all of them, or "+kernelFix)
}

// filtersPackets reports a chain that becomes a VPP ACL in that direction.
func filtersPackets(ch *firewall.Chain, arriving bool) bool {
	return ch.IsBase && ch.Type != firewall.ChainNAT && hookIsInput(ch.Hook) == arriving
}

// sameFilter reports two chains of the same terms and policy.
func sameFilter(a, b *firewall.Chain) bool {
	return a.Policy == b.Policy && reflect.DeepEqual(a.Terms, b.Terms)
}

// Verify walks the parsed desired state and rejects expression types
// that the VPP ACL backend cannot represent faithfully. Registered via
// firewall.RegisterVerifier("vpp", Verify); runs in OnConfigVerify
// after ValidateTables passes, so operators see rejections at commit
// time before the backend loads.
//
// Accepted matches: MatchSourceAddress, MatchDestinationAddress,
// MatchSourcePort (single range only), MatchDestinationPort (single
// range only), MatchProtocol, MatchICMPType, MatchICMPv6Type,
// MatchTCPFlags. A port match needs protocol tcp or udp (refusePorts), and
// the matches of one term name one protocol and one address family
// (refuseMatchesTogether).
//
// Accepted tables: family inet, ip and ip6, with one filter chain for the
// packets that arrive and one for those that leave, counted over every table
// of every owner (refuseHiddenChains).
//
// Accepted actions: Accept, Drop and FlowOffload (VPP is the fast
// path) in a filter chain, whose every term needs an Accept or a Drop;
// Limit in a filter chain when VPP does what the term says (planTerm,
// refuseLimitsBesideNAT, refuseLimitsSharedByChains); SNAT, DNAT and
// Masquerade in a NAT chain only (verifyNATChain). SetMark is refused by
// planTerm.
//
// Everything else is rejected with a specific error naming the
// unsupported type and the reason. Errors from every table are
// collected via errors.Join so the operator sees all issues in one
// commit attempt.
func Verify(desired []firewall.Table) error {
	var errs []error
	for i := range desired {
		if err := verifyTable(&desired[i]); err != nil {
			// The operator configured no table of a reserved name, so the
			// refusal also names the configuration the table comes from.
			if control, reserved := firewall.TableControlOf(desired[i].Name); reserved {
				err = fmt.Errorf("the rules of table %q follow %s: %w", desired[i].Name, control.Decides, err)
			}
			errs = append(errs, err)
		}
	}
	if err := refuseLimitsBesideNAT(desired); err != nil {
		errs = append(errs, err)
	}
	if err := refuseLimitsSharedByChains(desired); err != nil {
		errs = append(errs, err)
	}
	for _, arriving := range []bool{true, false} {
		if err := refuseHiddenChains(desired, arriving); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func verifyTable(tbl *firewall.Table) error {
	var errs []error
	hasPlainSet := false
	for i := range tbl.Sets {
		s := &tbl.Sets[i]
		if s.Flags&firewall.SetFlagExternal != 0 {
			errs = append(errs, fmt.Errorf("table %q: external set %q not supported by backend vpp (VPP ACL has no sets populated over netlink); use firewall backend kernel", tbl.OperatorName(), s.Name))
			continue
		}
		hasPlainSet = true
	}
	if hasPlainSet {
		errs = append(errs, fmt.Errorf("table %q: named sets not supported by backend vpp (VPP ACL plugin has no set equivalent)", tbl.OperatorName()))
	}
	if len(tbl.Flowtables) > 0 {
		errs = append(errs, fmt.Errorf("table %q: flowtables not supported by backend vpp", tbl.OperatorName()))
	}
	if len(tbl.CtHelpers) > 0 {
		errs = append(errs, fmt.Errorf("table %q: conntrack helpers (system conntrack module) not supported by backend vpp (VPP has no conntrack helper or ALG); remove system conntrack module, or use firewall backend kernel", tbl.OperatorName()))
	}
	if _, supported := tableFamilies(tbl.Family); !supported {
		var tb textbuf.Buffer
		errs = append(errs, opererr.New(
			tb.Str("table ").Quoted(tbl.OperatorName()).Str(": family ").Str(tbl.Family.String()).
				Str(" is not supported by backend vpp").String(),
			"a VPP ACL rule matches IPv4 or IPv6 packets, so the rules of this table would apply to other packets than it names",
			"use family inet, ip or ip6, or "+kernelFix))
	}
	for i := range tbl.Chains {
		if err := verifyChain(tbl, &tbl.Chains[i]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func verifyChain(tbl *firewall.Table, ch *firewall.Chain) error {
	tag := aclTag(tbl.Name, ch.Name)
	if len(tag) > aclTagMaxLen {
		return fmt.Errorf("table %q chain %q: ACL tag %q exceeds VPP's %d-byte limit; shorten table or chain name",
			tbl.OperatorName(), ch.Name, tag, aclTagMaxLen)
	}
	if !ch.IsBase {
		return fmt.Errorf("table %q chain %q: non-base chains (jump/goto targets) not supported by backend vpp (VPP ACL is flat rules, no chain traversal)",
			tbl.OperatorName(), ch.Name)
	}
	if ch.Type == firewall.ChainNAT {
		return verifyNATChain(tbl, ch)
	}
	var errs []error
	for i := range ch.Terms {
		if err := verifyTerm(tbl, ch, i); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// verifyNATChain validates terms in a NAT chain for VPP NAT44-ED
// compatibility. NAT chains use VPP's NAT44-ED plugin instead of ACLs.
//
// Accepted NAT actions: SNAT, DNAT, Masquerade.
// Accepted matches in DNAT terms: protocol, destination port, destination
// address, and source address (these map to static mapping fields).
//
// SNAT and Masquerade only accept terms with no match constraints: VPP NAT44
// applies to the whole inside interface, so a source address match would not
// narrow translation and is refused.
func verifyNATChain(tbl *firewall.Table, ch *firewall.Chain) error {
	var errs []error
	for i := range ch.Terms {
		term := &ch.Terms[i]
		tag := natTag(tbl.Name, ch.Name, term.Name)
		if len(tag) > aclTagMaxLen {
			errs = append(errs, fmt.Errorf("table %q chain %q term %q: NAT tag %q exceeds VPP's %d-byte limit; shorten names",
				tbl.OperatorName(), ch.Name, term.Name, tag, aclTagMaxLen))
			continue
		}
		prefix := termLocation(tbl, ch, term)
		if err := verifyNATTerm(prefix, term); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func verifyNATTerm(prefix string, term *firewall.Term) error {
	var errs []error
	var hasNATAction bool
	var hasSrcNAT, hasDstNAT bool
	for _, a := range term.Actions {
		switch v := a.(type) {
		case firewall.SNAT:
			hasNATAction = true
			hasSrcNAT = true
			if err := verifyNATAddrFamily(prefix, "snat", v.Address, v.AddressEnd); err != nil {
				errs = append(errs, err)
			}
		case firewall.Masquerade:
			hasNATAction = true
			hasSrcNAT = true
			if v.Port != 0 || v.PortEnd != 0 {
				errs = append(errs, fmt.Errorf("%s: masquerade port mapping not supported by backend vpp", prefix))
			}
			if v.Flags != 0 {
				errs = append(errs, fmt.Errorf("%s: masquerade flags not supported by backend vpp", prefix))
			}
		case firewall.DNAT:
			hasNATAction = true
			hasDstNAT = true
			if err := verifyNATAddrFamily(prefix, "dnat", v.Address, v.AddressEnd); err != nil {
				errs = append(errs, err)
			}
		case firewall.Accept, firewall.Drop, firewall.FlowOffload:
			// Verdict actions are valid alongside NAT actions.
		default:
			errs = append(errs, fmt.Errorf("%s: action %T not supported in NAT chain by backend vpp", prefix, a))
		}
	}
	if !hasNATAction {
		errs = append(errs, fmt.Errorf("%s: NAT chain term has no NAT action (snat/dnat/masquerade)", prefix))
	}
	if hasSrcNAT {
		if err := verifyNATSourceMatches(prefix, term); err != nil {
			errs = append(errs, err)
		}
	}
	if hasDstNAT {
		if err := verifyNATDestMatches(prefix, term); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func verifyNATSourceMatches(prefix string, term *firewall.Term) error {
	for _, m := range term.Matches {
		switch v := m.(type) {
		case firewall.MatchInputInterfaceKind:
			return fmt.Errorf("%s: match on input-interface kind %q not supported with snat/masquerade by backend vpp (VPP has no Linux device kinds); use backend kernel", prefix, v.Kind)
		case firewall.MatchSourceAddress:
			return opererr.New(
				prefix+": source-address match is not supported with snat/masquerade by backend vpp",
				"VPP NAT44 applies to the whole inside interface and does not narrow translation by source address",
				"delete the source-address match from this term, or set firewall backend kernel and set interface backend kernel",
			)
		case firewall.MatchDestinationPort, firewall.MatchDestinationAddress,
			firewall.MatchProtocol:
			return fmt.Errorf("%s: destination/protocol match not supported with snat/masquerade by backend vpp (VPP NAT44 applies to all traffic on inside interfaces)", prefix)
		default:
			return fmt.Errorf("%s: match %T not supported in NAT chain by backend vpp", prefix, m)
		}
	}
	return nil
}

func verifyNATDestMatches(prefix string, term *firewall.Term) error {
	var hasProto, hasPort bool
	for _, m := range term.Matches {
		switch v := m.(type) {
		case firewall.MatchProtocol:
			hasProto = true
		case firewall.MatchDestinationPort:
			hasPort = true
		case firewall.MatchDestinationAddress:
			// Accepted: a destination address narrows the mapping scope.
			if err := verifyOnePrefix(prefix, "destination-address", v.Prefixes); err != nil {
				return err
			}
		case firewall.MatchSourceAddress:
			// Accepted: a source address narrows the mapping scope.
			if err := verifyOnePrefix(prefix, "source-address", v.Prefixes); err != nil {
				return err
			}
		case firewall.MatchDestinationLocal:
			return fmt.Errorf("%s: destination-local match not supported with dnat by backend vpp (a VPP NAT44 static mapping names a fixed external address and has no lookup of the router's own addresses); use backend kernel, or name the router's address with destination-address", prefix)
		case firewall.MatchInputInterfaceKind:
			return fmt.Errorf("%s: match on input-interface kind %q not supported with dnat by backend vpp (VPP has no Linux device kinds); use backend kernel", prefix, v.Kind)
		case firewall.MatchFIBType:
			return fmt.Errorf("%s: fib match not supported with dnat by backend vpp (a VPP NAT44 static mapping has no kernel FIB route-type lookup); use backend kernel", prefix)
		default:
			return fmt.Errorf("%s: match %T not supported with dnat by backend vpp (only protocol, destination port/address, source address)", prefix, m)
		}
	}
	if !hasProto {
		return fmt.Errorf("%s: dnat requires a protocol match (VPP NAT44 static mapping needs an L4 protocol)", prefix)
	}
	if !hasPort {
		return fmt.Errorf("%s: dnat requires a destination port match (VPP NAT44 static mapping needs an external port)", prefix)
	}
	return nil
}

func verifyNATAddrFamily(prefix, action string, addrs ...netip.Addr) error {
	for _, a := range addrs {
		if a.IsValid() && a.Is6() {
			return fmt.Errorf("%s: %s address %s is IPv6, but VPP NAT44-ED only supports IPv4", prefix, action, a)
		}
	}
	return nil
}

func verifyTerm(tbl *firewall.Table, ch *firewall.Chain, index int) error {
	term := &ch.Terms[index]
	prefix := termLocation(tbl, ch, term)
	var errs []error
	for _, m := range term.Matches {
		if err := verifyMatch(prefix, m); err != nil {
			errs = append(errs, err)
		}
	}
	if err := refuseMatchesTogether(prefix, term); err != nil {
		errs = append(errs, err)
	} else if err := refuseTermOutsideTable(prefix, tbl.Family, term); err != nil {
		errs = append(errs, err)
	}
	matchRefused := len(errs) != 0
	if !matchRefused {
		if err := refuseLimitOnBothFamilies(prefix, tbl, term); err != nil {
			errs = append(errs, err)
		}
		// planTerm refuses the ports of a term with a limit.
		if !termHasLimit(term) {
			if err := refusePorts(prefix, term); err != nil {
				errs = append(errs, err)
			}
		}
	}
	for _, a := range term.Actions {
		if err := verifyAction(prefix, a); err != nil {
			errs = append(errs, err)
		}
	}
	if termHasLimit(term) {
		if polName := limitPolicerName(tbl.Name, ch.Name, term.Name); len(polName) > aclTagMaxLen {
			errs = append(errs, fmt.Errorf("%s: policer name %q exceeds VPP's %d-byte limit; shorten the table, chain or term name",
				prefix, polName, aclTagMaxLen))
		}
	} else if err := refuseTwoVerdicts(prefix, term); err != nil {
		// planTerm refuses the drop of a term with a limit.
		errs = append(errs, err)
	}
	// planTerm reads the same matches, and would report a refused one again.
	if termUsesClassify(term) && !matchRefused {
		if _, _, err := planTerm(tbl, ch, index); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) != 0 {
		return errors.Join(errs...)
	}
	// translateTerm has no ACL rule for a term that decides nothing.
	if accepts, drops := termVerdicts(term); !accepts && !drops {
		return opererr.New(prefix+": a term without accept or drop is not supported by backend vpp",
			"a VPP ACL rule must accept or drop the packets it matches",
			"add accept or drop to this term, or "+kernelFix)
	}
	return nil
}

// refuseLimitOnBothFamilies refuses a limit on a term that takes IPv4 and IPv6
// packets. The policer sees the IPv4 ones only, so the IPv6 ones would pass at
// any rate or not at all.
func refuseLimitOnBothFamilies(prefix string, tbl *firewall.Table, term *firewall.Term) error {
	if !termHasLimit(term) {
		return nil
	}
	// Only an inet table sees both families.
	if tbl.Family != firewall.FamilyInet {
		return nil
	}
	if termFamilies(term) != familiesBoth {
		return nil
	}
	return opererr.New(
		prefix+": limit-rate on a term that takes IPv4 and IPv6 packets is not supported by backend vpp",
		"Ze writes the VPP classify table of a limit for IPv4 headers, so VPP would not limit the IPv6 packets of the term",
		"add an IPv4 address match to this term, such as source-address 0.0.0.0/0, or set family ip on the table, which then filters no IPv6 packet and lets every one through, or "+kernelFix)
}

func termUsesClassify(term *firewall.Term) bool {
	for _, a := range term.Actions {
		switch a.(type) {
		case firewall.SetMark, firewall.Limit:
			return true
		}
	}
	return false
}

// verifyOnePrefix refuses an address match that does not carry exactly one
// prefix. A VPP ACL rule holds one source and one destination prefix, so an
// address leaf-list of more than one member has no exact translation; the
// kernel backend lowers it to an anonymous set.
func verifyOnePrefix(prefix, leaf string, prefixes []netip.Prefix) error {
	if len(prefixes) == 1 {
		return nil
	}
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(prefix).Str(": ").Str(leaf).Str(" with ").Int(int64(len(prefixes))).
			Str(" prefixes is not supported by backend vpp").String(),
		tb.Reset().Str("A VPP ACL rule holds one ").Str(leaf).
			Str(" prefix, so a list of prefixes has no exact translation.").String(),
		"write one term per prefix, or set firewall backend kernel and set interface backend kernel",
	)
}

func verifyMatch(prefix string, m firewall.Match) error {
	switch v := m.(type) {
	case firewall.MatchSourceAddress:
		return verifyOnePrefix(prefix, "source-address", v.Prefixes)
	case firewall.MatchDestinationAddress:
		return verifyOnePrefix(prefix, "destination-address", v.Prefixes)
	case firewall.MatchProtocol,
		firewall.MatchICMPType,
		firewall.MatchICMPv6Type,
		firewall.MatchTCPFlags:
		return nil
	case firewall.MatchConnState:
		return verifyConnState(prefix, v)
	case firewall.MatchSourcePort:
		if len(v.Ranges) != 1 {
			return fmt.Errorf("%s: source port with %d ranges not supported by backend vpp (VPP ACLRule has one port range per rule; use separate terms)", prefix, len(v.Ranges))
		}
		return nil
	case firewall.MatchDestinationPort:
		if len(v.Ranges) != 1 {
			return fmt.Errorf("%s: destination port with %d ranges not supported by backend vpp (VPP ACLRule has one port range per rule; use separate terms)", prefix, len(v.Ranges))
		}
		return nil
	case firewall.MatchInputInterface:
		return fmt.Errorf("%s: input-interface match not supported by backend vpp (VPP ACL is bound per-interface, not matched per-rule)", prefix)
	case firewall.MatchInputInterfaceKind:
		return fmt.Errorf("%s: match on input-interface kind %q not supported by backend vpp (VPP has no Linux device kinds); use backend kernel", prefix, v.Kind)
	case firewall.MatchUnicast:
		return fmt.Errorf("%s: link-layer unicast match not supported by backend vpp (VPP ACL has no host packet-type metadata); use backend kernel", prefix)
	case firewall.MatchDestinationLocal:
		return fmt.Errorf("%s: destination-local match not supported by backend vpp (VPP ACL matches a fixed prefix and has no lookup of the router's own addresses); use backend kernel, or name the router's addresses with destination-address", prefix)
	case firewall.MatchFIBType:
		return fmt.Errorf("%s: fib match not supported by backend vpp (VPP ACL matches packet headers and has no kernel FIB route-type lookup); use backend kernel", prefix)
	case firewall.MatchSocketTransparent:
		return fmt.Errorf("%s: socket-transparent match not supported by backend vpp (VPP ACL has no Linux IP_TRANSPARENT socket lookup); use backend kernel", prefix)
	case firewall.MatchIPsecTransform:
		return fmt.Errorf("%s: IPsec transform match not supported by backend vpp (VPP ACL has no route or XFRM metadata); use backend kernel", prefix)
	case firewall.MatchOutputInterface:
		return fmt.Errorf("%s: output-interface match not supported by backend vpp (VPP ACL is bound per-interface, not matched per-rule)", prefix)
	case firewall.MatchConnMark:
		return fmt.Errorf("%s: connection-mark match not supported by backend vpp", prefix)
	case firewall.MatchMark:
		return fmt.Errorf("%s: mark match not supported by backend vpp (VPP ACL matches packet headers, not SKB metadata)", prefix)
	case firewall.MatchDSCP:
		return fmt.Errorf("%s: dscp match not supported by backend vpp (deferred: VPP classify pipeline not yet implemented)", prefix)
	case firewall.MatchHopLimit:
		return fmt.Errorf("%s: hop-limit match not supported by backend vpp (VPP ACL has no IPv6 hop-limit match); use backend kernel", prefix)
	case firewall.MatchInSet:
		return fmt.Errorf("%s: set match %q not supported by backend vpp (VPP ACL has no set equivalent)", prefix, v.SetName)
	case firewall.MatchIPv4TTLBelow:
		return refuseMatch(prefix, "IPv4 TTL", "a VPP ACL rule does not read the TTL of a packet")
	case firewall.MatchIPv6HopLimitBelow:
		return refuseMatch(prefix, "IPv6 hop limit floor", "a VPP ACL rule does not read the hop limit of a packet")
	case firewall.MatchICMPErrorQuotedTCPPort:
		return refuseMatch(prefix, "TCP port quoted in an ICMP error", "a VPP ACL rule does not read the packet that an ICMP error quotes")
	case firewall.MatchICMPErrorQuotedDestination:
		return refuseMatch(prefix, "destination address quoted in an ICMP error", "a VPP ACL rule does not read the packet that an ICMP error quotes")
	case firewall.MatchARPOperation:
		return refuseMatch(prefix, "ARP operation", "a VPP ACL rule matches IPv4 and IPv6 packets, and ARP is neither")
	case firewall.MatchARPSenderAddress:
		return refuseMatch(prefix, "ARP sender address", "a VPP ACL rule matches IPv4 and IPv6 packets, and ARP is neither")
	case firewall.MatchNDTargetAddress:
		return refuseMatch(prefix, "neighbor discovery target address", "a VPP ACL rule reads the type and the code of an ICMPv6 message, and nothing after them")
	}
	return fmt.Errorf("%s: match type %T not recognized by backend vpp", prefix, m)
}

func refuseMatch(prefix, match, why string) error {
	return opererr.New(prefix+": "+match+" match is not supported by backend vpp", why,
		"delete the match from this term, or "+kernelFix)
}

func verifyAction(prefix string, a firewall.Action) error {
	switch a.(type) {
	case firewall.Accept, firewall.Drop:
		return nil
	case firewall.FlowOffload:
		return nil
	case firewall.Reject:
		return fmt.Errorf("%s: reject action not supported by backend vpp (VPP ACL has deny, not reject-with-response)", prefix)
	case firewall.Jump:
		return fmt.Errorf("%s: jump action not supported by backend vpp (VPP ACL is flat rules, no chain traversal)", prefix)
	case firewall.Goto:
		return fmt.Errorf("%s: goto action not supported by backend vpp (VPP ACL is flat rules, no chain traversal)", prefix)
	case firewall.Return:
		return fmt.Errorf("%s: return action not supported by backend vpp (VPP ACL is flat rules, no chain traversal)", prefix)
	case firewall.SNAT:
		return fmt.Errorf("%s: snat action requires a NAT chain (type nat), not a filter chain", prefix)
	case firewall.DNAT:
		return fmt.Errorf("%s: dnat action requires a NAT chain (type nat), not a filter chain", prefix)
	case firewall.Masquerade:
		return fmt.Errorf("%s: masquerade action requires a NAT chain (type nat), not a filter chain", prefix)
	case firewall.Redirect:
		return fmt.Errorf("%s: redirect action not supported by backend vpp", prefix)
	case firewall.TProxy:
		return fmt.Errorf("%s: tproxy action not supported by backend vpp (VPP ACL has no Linux IP_TRANSPARENT socket delivery); use backend kernel", prefix)
	case firewall.Notrack:
		return fmt.Errorf("%s: notrack action not supported by backend vpp", prefix)
	case firewall.SetCtHelper:
		return fmt.Errorf("%s: ct helper assignment not supported by backend vpp (VPP has no conntrack helper or ALG)", prefix)
	case firewall.SetMark:
		return nil
	case firewall.SetConnMark:
		return fmt.Errorf("%s: connection-mark-set action not supported by backend vpp", prefix)
	case firewall.SetDSCP:
		return fmt.Errorf("%s: dscp-set action not supported by backend vpp", prefix)
	case firewall.SetTCPMSS:
		return fmt.Errorf("%s: tcp-mss action not supported by backend vpp", prefix)
	case firewall.ClampTCPMSSToPMTU:
		return fmt.Errorf("%s: tcp-mss-clamp-to-pmtu action not supported by backend vpp (VPP ACL cannot rewrite TCP options); use backend kernel", prefix)
	case firewall.Counter:
		return fmt.Errorf("%s: counter action not supported by backend vpp (VPP ACL has implicit per-ACL counters, not per-rule named counters)", prefix)
	case firewall.Log:
		return fmt.Errorf("%s: log action not supported by backend vpp (deferred: VPP trace pipeline not yet integrated)", prefix)
	case firewall.Limit:
		return nil
	case firewall.AddToGroup:
		return fmt.Errorf("%s: add-to-group action not supported by backend vpp (VPP ACL has no dynamic packet-learning sets); use backend kernel", prefix)
	}
	return fmt.Errorf("%s: action type %T not recognized by backend vpp", prefix, a)
}

// verifyConnState refuses every connection-state match. A VPP ACL rule compares
// header fields only (single_acl_match_5tuple). Its permit+reflect action is no
// substitute: it opens a session for the replies to the packets it permits, and
// it permits every packet the other fields match, new connections included.
func verifyConnState(prefix string, m firewall.MatchConnState) error {
	states := "connection-state"
	if m.States&(firewall.ConnStateNew|firewall.ConnStateInvalid) != 0 {
		states = "connection-state with new/invalid"
	}
	if m.States == 0 {
		states = "connection-state with an empty state mask"
	}
	return opererr.New(prefix+": "+states+" not supported by backend vpp",
		"a VPP ACL rule cannot test the state of a connection, so this term would take the packets of every state",
		"match the packets by address, protocol and port instead, or "+kernelFix)
}

// termLocation names a term in a refusal an operator reads.
func termLocation(tbl *firewall.Table, ch *firewall.Chain, term *firewall.Term) string {
	var tb textbuf.Buffer
	return tb.Str("table ").Quoted(tbl.OperatorName()).Str(" chain ").Quoted(ch.Name).
		Str(" term ").Quoted(term.Name).String()
}

// aclTag builds the VPP ACL tag from table and chain names. VPP ACL
// tags are descriptive strings stored alongside the ACL; the verifier
// rejects names whose tag exceeds aclTagMaxLen.
func aclTag(tableName, chainName string) string {
	var tb textbuf.Buffer
	return tb.Str("ze/").Str(tableName).Byte('/').Str(chainName).String()
}

// natTag builds the VPP NAT static mapping tag from table, chain, and
// term names. Same aclTagMaxLen limit as ACL tags.
func natTag(tableName, chainName, termName string) string {
	var tb textbuf.Buffer
	return tb.Str("ze/").Str(tableName).Byte('/').Str(chainName).Byte('/').Str(termName).String()
}
