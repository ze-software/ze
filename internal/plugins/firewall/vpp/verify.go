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

// aclTagPrefix starts every VPP ACL tag owned by Ze's firewall backend.
const aclTagPrefix = "ze/"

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
	type scopeEntry struct {
		tbl       *firewall.Table
		orig      *firewall.Chain
		effective *firewall.Chain
		scoped    bool
	}
	var errs []error
	seenGlobalConflicts := make(map[string]bool)

	for _, inst := range desiredInstanceScopes(desired, arriving) {
		var entries []scopeEntry
		for i := range desired {
			tbl := &desired[i]
			for j := range tbl.Chains {
				ch := &tbl.Chains[j]
				if !filtersPackets(ch, arriving) {
					continue
				}
				if !chainHasInstanceMatch(ch) {
					entries = append(entries, scopeEntry{
						tbl:       tbl,
						orig:      ch,
						effective: ch,
						scoped:    false,
					})
					continue
				}
				targets, err := expandChainACLTargets(tbl, ch)
				if err != nil {
					continue
				}
				for k := range targets {
					if targets[k].instance == inst {
						entries = append(entries, scopeEntry{
							tbl:       tbl,
							orig:      ch,
							effective: targets[k].chain,
							scoped:    true,
						})
						break
					}
				}
			}
		}
		if len(entries) <= 1 {
			continue
		}

		first := entries[0]
		hidden := false
		anyScoped := first.scoped
		var chains, writers, keyBuf textbuf.Buffer
		seenWriterTable := make(map[string]bool)
		for idx, entry := range entries {
			if idx > 0 {
				chains.Str(" and ")
				keyBuf.Byte('|')
				if entry.tbl.Family != first.tbl.Family || !sameFilter(first.effective, entry.effective) {
					hidden = true
				}
			}
			if entry.scoped {
				anyScoped = true
			}
			chains.Str("table ").Quoted(entry.tbl.OperatorName()).Str(" chain ").Quoted(entry.orig.Name)
			keyBuf.Str(entry.tbl.Name).Byte('/').Str(entry.orig.Name)
			if !seenWriterTable[entry.tbl.Name] {
				seenWriterTable[entry.tbl.Name] = true
				// The operator wrote no chain in a reserved table, so say who did.
				if control, reserved := firewall.TableControlOf(entry.tbl.Name); reserved {
					writers.Str("; the ").Str(control.Plugin).Str(" writes table ").Quoted(entry.tbl.OperatorName()).
						Str(", its rules follow ").Str(control.Decides).Str(", and this command shows them: ").Str(control.Command)
				}
			}
		}
		if !hidden {
			continue
		}
		conflictKey := keyBuf.String()
		if !anyScoped {
			if seenGlobalConflicts[conflictKey] {
				continue
			}
			seenGlobalConflicts[conflictKey] = true
		}

		packets := "leave (hooks output and postrouting)"
		if arriving {
			packets = "arrive (hooks input, forward, prerouting and ingress)"
		}
		if anyScoped {
			chains.Str(" (network-instance ").Quoted(inst).Byte(')')
		}
		what := chains.Str(": more than one filter chain for the packets that ").Str(packets).
			Str(" is not supported by backend vpp").String()
		errs = append(errs, opererr.New(what,
			"VPP reads these chains one after the other, and the policy of the first decides every packet, so the others would do nothing"+writers.String(),
			"keep one of these chains, with the terms of all of them, or "+kernelFix))
	}
	return errors.Join(errs...)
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
// Masquerade in a NAT chain only (planNAT). SetMark is refused by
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
	if _, err := planNAT(desired); err != nil {
		errs = append(errs, err)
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
	if !chainHasInstanceMatch(ch) {
		tag := aclTag(tbl.Name, ch.Name)
		if len(tag) > aclTagMaxLen {
			return fmt.Errorf("table %q chain %q: ACL tag %q exceeds VPP's %d-byte limit; shorten table or chain name",
				tbl.OperatorName(), ch.Name, tag, aclTagMaxLen)
		}
	}
	if !ch.IsBase {
		return fmt.Errorf("table %q chain %q: non-base chains (jump/goto targets) not supported by backend vpp (VPP ACL is flat rules, no chain traversal)",
			tbl.OperatorName(), ch.Name)
	}
	if ch.Type == firewall.ChainNAT {
		// planNAT owns every NAT chain, term, cross-table, and filter-beside-NAT check.
		return nil
	}
	var errs []error
	for i := range ch.Terms {
		if err := verifyTerm(tbl, ch, i); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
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
	if err := verifyNetworkInstanceTerm(prefix, tbl, ch, term); err != nil {
		errs = append(errs, err)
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
		firewall.MatchTCPFlags,
		firewall.MatchInputNetworkInstance,
		firewall.MatchOutputNetworkInstance:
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
	case firewall.SetCtZone:
		return opererr.New(
			prefix+": ct zone action is not supported by backend vpp",
			"VPP ACLs are stateless and do not use Linux netfilter conntrack zones",
			"remove ct zone from this term, or "+kernelFix,
		)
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

func verifyNetworkInstanceTerm(prefix string, tbl *firewall.Table, ch *firewall.Chain, term *firewall.Term) error {
	inst, scoped, err := termNetworkInstance(prefix, ch, term)
	if err != nil {
		return err
	}
	// refuse-by-default: guards verifyTerm -- a term without network-instance matches is unscoped and needs no instance check
	if !scoped {
		return nil
	}
	if tbl.Topology.HasInstance(inst) {
		return nil
	}
	var tb, why textbuf.Buffer
	why.Str("Configured network instances: default")
	if tbl.Topology != nil {
		for i := range tbl.Topology.Instances {
			why.Str(", ").Str(tbl.Topology.Instances[i].Name)
		}
	}
	why.Byte('.')
	return opererr.New(
		tb.Str(prefix).Str(": network-instance ").Quoted(inst).Str(" names an unknown network instance").String(),
		why.String(),
		tb.Reset().Str("set network instance ").Str(inst).Str(" table <id>").String(),
	)
}
