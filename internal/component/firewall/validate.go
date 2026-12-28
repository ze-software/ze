// Design: docs/architecture/firewall/README.md -- Firewall verify-time validation
// Related: model.go -- Types validated here
// Related: engine.go -- OnConfigVerify call site

package firewall

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ifaceNameMaxLen mirrors the kernel's IFNAMSIZ-1 byte cap on interface
// names. A name longer than this is truncated by the kernel when stored
// in the chain register, so any match against it would silently never
// fire. We reject at verify so `ze config validate` surfaces the typo
// before reload.
const ifaceNameMaxLen = 15

// ValidateTables runs the shared structural checks that do not need a selected backend:
// per-item Validate, term non-emptiness, cross-references (Jump / Goto target
// chains, FlowOffload flowtable, MatchInSet named set), and the "exact or
// reject" guards on actions the backend cannot yet program exactly
// (SetDSCP on non-IPv4 tables, named Counter).
func ValidateTables(tables []Table) error {
	return validateTables(tables, false)
}

func validateTables(tables []Table, nftNATPlacement bool) error {
	if err := validateDynamicSingleTable(tables); err != nil {
		return err
	}
	if err := validateExternalSingleTable(tables); err != nil {
		return err
	}
	for i := range tables {
		tbl := &tables[i]
		if err := tbl.Validate(); err != nil {
			return err
		}
		chainNames := collectChainNames(tbl)
		setNames := collectSetNames(tbl)
		setDefs := collectSetDefs(tbl)
		flowtableNames := collectFlowtableNames(tbl)

		for j := range tbl.Sets {
			if err := tbl.Sets[j].Validate(); err != nil {
				return fmt.Errorf("table %q: %w", tbl.OperatorName(), err)
			}
		}
		for j := range tbl.Flowtables {
			if err := tbl.Flowtables[j].Validate(); err != nil {
				return fmt.Errorf("table %q: %w", tbl.OperatorName(), err)
			}
		}
		if err := validateCtHelpers(tbl); err != nil {
			return err
		}
		for j := range tbl.Chains {
			ch := &tbl.Chains[j]
			if err := ch.Validate(); err != nil {
				return fmt.Errorf("table %q: %w", tbl.OperatorName(), err)
			}
			if ch.IsBase && IsDynamicHelperChain(ch.Name) {
				return refuseReservedDynamicChainPrefix(tbl.Name, ch.Name)
			}
			if nftNATPlacement && ch.IsBase && ch.Type == ChainNAT {
				if err := validateNftNATBaseChain(tbl, ch); err != nil {
					return err
				}
			}
			for k := range ch.Terms {
				if err := validateTerm(tbl, ch, &ch.Terms[k], chainNames, setNames, setDefs, flowtableNames, nftNATPlacement); err != nil {
					return err
				}
				if IsDynamicHelperChain(ch.Name) {
					if err := validateDynamicHelperTermActions(tbl.Name, ch.Name, &ch.Terms[k]); err != nil {
						return err
					}
				}
			}
		}
		if err := validateDynamicTableWriters(tbl); err != nil {
			return err
		}
		if err := validateTableJumpDepth(tbl); err != nil {
			return err
		}
	}
	return nil
}

func collectChainNames(t *Table) map[string]bool {
	m := make(map[string]bool, len(t.Chains))
	for i := range t.Chains {
		m[t.Chains[i].Name] = true
	}
	return m
}

// collectSetNames returns a map keyed by set name with the set's
// element type as value. validateMatch uses the type to reject
// MatchInSet where the field and the set type disagree (e.g.
// source-address pointing at an inet_service port set) at verify
// time, rather than letting the mismatch reach the lowering layer
// at Apply.
func collectSetNames(t *Table) map[string]SetType {
	m := make(map[string]SetType, len(t.Sets))
	for i := range t.Sets {
		m[t.Sets[i].Name] = t.Sets[i].Type
	}
	return m
}

func collectSetDefs(t *Table) map[string]Set {
	m := make(map[string]Set, len(t.Sets))
	for i := range t.Sets {
		m[t.Sets[i].Name] = t.Sets[i]
	}
	return m
}

func collectFlowtableNames(t *Table) map[string]bool {
	m := make(map[string]bool, len(t.Flowtables))
	for i := range t.Flowtables {
		m[t.Flowtables[i].Name] = true
	}
	return m
}

func validateTerm(tbl *Table, ch *Chain, term *Term, chains map[string]bool, sets map[string]SetType, setDefs map[string]Set, flowtables map[string]bool, nftNATPlacement bool) error {
	if err := ValidateName(term.Name); err != nil {
		return fmt.Errorf("table %q chain %q: term: %w", tbl.OperatorName(), ch.Name, err)
	}
	if len(term.Actions) == 0 {
		return fmt.Errorf("table %q chain %q term %q: at least one action required",
			tbl.OperatorName(), ch.Name, term.Name)
	}
	for _, m := range term.Matches {
		if err := validateMatch(tbl, ch, term, m, sets); err != nil {
			return err
		}
	}
	for _, a := range term.Actions {
		if err := validateAction(tbl, ch, term, a, chains, setDefs, flowtables, nftNATPlacement); err != nil {
			return err
		}
	}
	return nil
}

func validateMatch(tbl *Table, ch *Chain, term *Term, m Match, sets map[string]SetType) error {
	// An arp table hands a rule the ARP header where the other families hand
	// it the IP header, and the nftables lowering of these matches reads fixed IP
	// offsets (lowerAddrMatch, internal/plugins/firewall/nft/lower_linux.go).
	// In arp those offsets land inside the ARP header, so the rule compares
	// the wrong bytes and fires on packets the operator never named.
	if tbl.Family == FamilyARP {
		if leaf, readsIP := ipHeaderMatchLeaf(m); readsIP {
			return fmt.Errorf("table %q chain %q term %q: %s match reads the IP header, and family arp carries no IP header; move the term to a table of family ip, ip6 or inet",
				tbl.OperatorName(), ch.Name, term.Name, leaf)
		}
	}
	switch v := m.(type) {
	case MatchInSet:
		setType, ok := sets[v.SetName]
		if !ok {
			// A set another registry owner supplies is absent from this
			// table's own Sets at verify time: the owners meet only at
			// ApplyAll. The match carries the element type that owner will
			// supply, so the field check below still runs. Only the config
			// parser sets ProvidedType, and only for the IRR leaves, so a
			// name the operator typed is still refused here (model.go).
			if v.ProvidedType == 0 {
				return fmt.Errorf("table %q chain %q term %q: match references unknown set %q",
					tbl.OperatorName(), ch.Name, term.Name, v.SetName)
			}
			setType = v.ProvidedType
		}
		if err := validateSetFieldMatch(tbl, ch, term, v, setType); err != nil {
			return err
		}
	case MatchSourceAddress:
		if err := validateAddressList(tbl, ch, term, "source-address", v.Prefixes); err != nil {
			return err
		}
	case MatchDestinationAddress:
		if err := validateAddressList(tbl, ch, term, "destination-address", v.Prefixes); err != nil {
			return err
		}
	case MatchDestinationLocal:
		if !isIPTableFamily(tbl.Family) {
			var tb textbuf.Buffer
			return opererr.New(
				tb.Str("Firewall table ").Quoted(tbl.OperatorName()).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).
					Str(": destination-local is valid only in family ip, ip6, or inet, got ").Str(tbl.Family.String()).String(),
				"destination-local performs a kernel IP FIB address-type lookup, which requires an IPv4 or IPv6 packet header.",
				tb.Reset().Str("move term ").Str(term.Name).Str(" to a table of family ip, ip6, or inet").String(),
			)
		}
	case MatchFIBType:
		if err := validateFIBType(tbl, ch, term, v, sets); err != nil {
			return err
		}
	case MatchSocketTransparent:
		if err := validateSocketTransparent(tbl, ch, term); err != nil {
			return err
		}
	case MatchICMPType:
		// ICMPv4 type numbers only apply to IPv4. An `inet` table is
		// accepted, and lowerICMPTypeMatch
		// (internal/plugins/firewall/nft/lower_linux.go) puts a
		// `meta l4proto 1` dependency ahead of the type-byte read there,
		// so the match keeps to ICMPv4 in a table that sees both
		// protocols. Any other family is a configuration error.
		if tbl.Family != FamilyIP && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: icmp-type is valid only in family ip or inet, got %s",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
	case MatchICMPv6Type:
		if tbl.Family != FamilyIP6 && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: icmpv6-type is valid only in family ip6 or inet, got %s",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
	case MatchHopLimit:
		// The hop limit byte lives at IPv6 network-header offset 7 (RFC 8200
		// Section 3). An inet table is accepted because lowerIPv6HopLimitMatch
		// prepends a `meta nfproto ipv6` guard ahead of the read.
		if tbl.Family != FamilyIP6 && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: hop-limit is valid only in family ip6 or inet, got %s",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
	case MatchInputInterface:
		if err := validateInterfaceName(tbl, ch, term, "input-interface", v.Name); err != nil {
			return err
		}
	case MatchInputInterfaceKind:
		// The kernel keeps a kind in a buffer of the size of an interface name.
		if err := validateInterfaceName(tbl, ch, term, "input-interface kind", v.Kind); err != nil {
			return err
		}
	case MatchOutputInterface:
		if err := validateInterfaceName(tbl, ch, term, "output-interface", v.Name); err != nil {
			return err
		}
	case MatchInputNetworkInstance:
		if err := validateNetworkInstanceMatch(tbl, ch, term, "input-network-instance", v.Name, true); err != nil {
			return err
		}
	case MatchOutputNetworkInstance:
		if err := validateNetworkInstanceMatch(tbl, ch, term, "output-network-instance", v.Name, false); err != nil {
			return err
		}
	case MatchDSCP:
		// DSCP lives in the IPv4 TOS byte (offset 1 of the network
		// header). Lowering is IPv4-only; in ip6/arp/bridge/netdev
		// the same offset points at a different byte (traffic-class
		// high + flow-label high nibble for IPv6; non-IP header for
		// the others) so the rule would silently misfire. inet is
		// fine because the lowering emits a `meta nfproto ipv4` guard
		// ahead of the read there (lowerDSCPMatch,
		// internal/plugins/firewall/nft/lower_linux.go).
		if tbl.Family != FamilyIP && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: dscp match is IPv4-only; move to a table with family ip or inet (got %s)",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
	case MatchIPv4TTLBelow:
		// The TTL byte is at IPv4 network-header offset 8, so the read is
		// IPv4-only for the same reason the DSCP read above is, and inet is
		// accepted for the same reason: lowerIPv4TTLBelowMatch
		// (internal/plugins/firewall/nft/lower_linux.go) emits the
		// `meta nfproto ipv4` guard ahead of it.
		if tbl.Family != FamilyIP && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: ttl-below match is IPv4-only; move to a table with family ip or inet (got %s)",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
		if v.Floor == 0 {
			return fmt.Errorf("table %q chain %q term %q: ttl-below floor is 0, which no TTL can be below",
				tbl.OperatorName(), ch.Name, term.Name)
		}
	case MatchIPv6HopLimitBelow:
		// The hop limit is at IPv6 network-header offset 7, so the read is
		// IPv6-only, and inet is accepted because lowerIPv6HopLimitBelowMatch
		// (internal/plugins/firewall/nft/lower_linux.go) emits the
		// `meta nfproto ipv6` guard ahead of it.
		if tbl.Family != FamilyIP6 && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: hop-limit-below match is IPv6-only; move to a table with family ip6 or inet (got %s)",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
		if v.Floor == 0 {
			return fmt.Errorf("table %q chain %q term %q: hop-limit-below floor is 0, which no hop limit can be below",
				tbl.OperatorName(), ch.Name, term.Name)
		}
	case MatchICMPErrorQuotedTCPPort:
		if tbl.Family != FamilyIP && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: icmp-quoted-tcp-port match is IPv4-only; move to a table with family ip or inet (got %s)",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
		if v.Side != QuotedPortSource && v.Side != QuotedPortDestination {
			return fmt.Errorf("table %q chain %q term %q: icmp-quoted-tcp-port names no side",
				tbl.OperatorName(), ch.Name, term.Name)
		}
		if v.Port == 0 {
			return fmt.Errorf("table %q chain %q term %q: icmp-quoted-tcp-port is 0, which no TCP session carries",
				tbl.OperatorName(), ch.Name, term.Name)
		}
	case MatchICMPErrorQuotedDestination:
		// The read is 4 octets at a fixed offset inside a quoted IPv4 header,
		// so the family rule is the one MatchICMPErrorQuotedTCPPort follows.
		if tbl.Family != FamilyIP && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: icmp-quoted-destination match is IPv4-only; move to a table with family ip or inet (got %s)",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
		// The unspecified address is no peer. An IPv6 or zero address has no
		// 4-octet form. Each would be a compare against bytes that name nothing.
		if !v.Addr.Is4() || v.Addr.IsUnspecified() {
			return fmt.Errorf("table %q chain %q term %q: icmp-quoted-destination names no IPv4 address (got %v)",
				tbl.OperatorName(), ch.Name, term.Name, v.Addr)
		}
	case MatchARPOperation:
		// Only an arp table hands a rule the ARP header as its network
		// header; in any other family the opcode offset is an IP field.
		if tbl.Family != FamilyARP {
			return fmt.Errorf("table %q chain %q term %q: arp-operation match is valid only in family arp, got %s",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
		if v.Operation != ARPOperationRequest && v.Operation != ARPOperationReply {
			return fmt.Errorf("table %q chain %q term %q: arp-operation names no opcode (got %d)",
				tbl.OperatorName(), ch.Name, term.Name, v.Operation)
		}
	case MatchARPSenderAddress:
		if tbl.Family != FamilyARP {
			return fmt.Errorf("table %q chain %q term %q: arp-sender-address match is valid only in family arp, got %s",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
		// The compare is 4 octets of an Ethernet/IPv4 ARP packet, so only a
		// specified IPv4 address names a sender.
		if !v.Addr.Is4() {
			return fmt.Errorf("table %q chain %q term %q: arp-sender-address names no IPv4 address (got %v)",
				tbl.OperatorName(), ch.Name, term.Name, v.Addr)
		}
		if v.Addr.IsUnspecified() {
			return fmt.Errorf("table %q chain %q term %q: arp-sender-address names no IPv4 address (got %v)",
				tbl.OperatorName(), ch.Name, term.Name, v.Addr)
		}
	case MatchNDTargetAddress:
		if tbl.Family != FamilyIP6 && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: nd-target-address match is valid only in family ip6 or inet, got %s",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
		if !v.Addr.Is6() {
			return fmt.Errorf("table %q chain %q term %q: nd-target-address names no IPv6 address (got %v)",
				tbl.OperatorName(), ch.Name, term.Name, v.Addr)
		}
		if v.Addr.Is4In6() {
			return fmt.Errorf("table %q chain %q term %q: nd-target-address names no IPv6 address (got %v)",
				tbl.OperatorName(), ch.Name, term.Name, v.Addr)
		}
		if v.Addr.IsUnspecified() {
			return fmt.Errorf("table %q chain %q term %q: nd-target-address names no IPv6 address (got %v)",
				tbl.OperatorName(), ch.Name, term.Name, v.Addr)
		}
	case MatchTCPFlags:
		if err := validateTCPFlags(tbl, ch, term, v); err != nil {
			return err
		}
	}
	return nil
}

// validateFIBType validates a MatchFIBType predicate: IP/IPv6/inet table
// family, valid lookup side, non-empty valid route-type bitmask, and Choice
// C-2 Option A IPv4 discard-type refusal (blackhole, unreachable, and prohibit
// are allowed only on IPv6-only terms).
func validateFIBType(tbl *Table, ch *Chain, term *Term, m MatchFIBType, sets map[string]SetType) error {
	var tb textbuf.Buffer
	table := tbl.OperatorName()
	problem := tb.Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).Str(" has invalid fib match").String()
	editTerm := tb.Reset().Str("edit firewall table ").Str(table).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).String()

	if !isIPTableFamily(tbl.Family) {
		return opererr.New(
			tb.Reset().Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).
				Str(": fib match is valid only in family ip, ip6, or inet, got ").Str(tbl.Family.String()).String(),
			"A fib match performs a kernel IP FIB address-type lookup, which requires an IPv4 or IPv6 packet header.",
			tb.Reset().Str("move term ").Str(term.Name).Str(" to a table of family ip, ip6, or inet").String(),
		)
	}
	if !m.Side.Valid() {
		return opererr.New(
			problem,
			"fib lookup must select source-address or destination-address.",
			tb.Reset().Str("set firewall table ").Str(table).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).
				Str(" when fib lookup source-address").String(),
		)
	}
	if m.Types == 0 {
		return opererr.New(
			problem,
			"fib type must include at least one route type.",
			editTerm,
		)
	}
	if m.Types&^FIBTypeAll != 0 {
		return opererr.New(
			problem,
			"fib type contains unsupported route-type bits.",
			editTerm,
		)
	}
	if ipv6Only := m.Types & FIBTypeIPv6Only; ipv6Only != 0 {
		if !termIsIPv6Only(tbl, term, sets) {
			return opererr.New(
				tb.Reset().Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).
					Str(": fib route type ").Str(ipv6Only.String()).Str(" cannot be used on an IPv4-capable term (table family ").
					Str(tbl.Family.String()).Byte(')').String(),
				"Linux IPv4 nft_fib address-type lookup (inet_dev_addr_type) queries only RT_TABLE_LOCAL and never reports blackhole, unreachable, or prohibit.",
				tb.Reset().Str("move term ").Str(term.Name).Str(" to a family ip6 table or restrict the term to IPv6 (for example with an IPv6 address, icmpv6-type, or hop-limit match)").String(),
			)
		}
	}
	return nil
}

// termIsIPv6Only reports whether term in tbl is proven to match only IPv6
// packets and can never match IPv4.
func termIsIPv6Only(tbl *Table, term *Term, sets map[string]SetType) bool {
	if tbl.Family == FamilyIP6 {
		return true
	}
	if tbl.Family != FamilyInet {
		return false
	}
	if term.NFProto == FamilyIP {
		return false
	}
	if term.NFProto == FamilyIP6 {
		return true
	}
	constraint := TermFamilyConstraint(tbl.OperatorName(), tbl.Family, term.Matches, term.Actions)
	if !constraint.AllowV4 {
		return true
	}
	for _, m := range term.Matches {
		if matchIsIPv6Only(m, sets) {
			return true
		}
	}
	return false
}

func matchIsIPv6Only(m Match, sets map[string]SetType) bool {
	switch v := m.(type) {
	case MatchSourceAddress:
		return prefixesAreAllIPv6(v.Prefixes)
	case MatchDestinationAddress:
		return prefixesAreAllIPv6(v.Prefixes)
	case MatchInSet:
		setType, ok := sets[v.SetName]
		if !ok {
			setType = v.ProvidedType
		}
		return setType == SetTypeIPv6
	case MatchICMPv6Type, MatchHopLimit, MatchIPv6HopLimitBelow, MatchNDTargetAddress:
		return true
	case MatchProtocol:
		return v.Protocol == traceProtoICMPv6
	}
	return false
}

func prefixesAreAllIPv6(prefixes []netip.Prefix) bool {
	if len(prefixes) == 0 {
		return false
	}
	for _, p := range prefixes {
		addr := p.Addr()
		if !addr.Is6() {
			return false
		}
		if addr.Is4In6() {
			return false
		}
	}
	return true
}

// validateTCPFlags rejects MatchTCPFlags values that check no bits (both Flags
// and Mask zero) or require bits outside Mask. Mask == 0 with non-zero Flags
// remains valid as the shorthand for Mask == Flags.
func validateTCPFlags(tbl *Table, ch *Chain, term *Term, m MatchTCPFlags) error {
	var tb textbuf.Buffer
	table := tbl.OperatorName()
	if m.Mask == 0 {
		if m.Flags == 0 {
			return opererr.New(
				tb.Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).
					Str(": tcp-flags match has empty flags and mask").String(),
				"A tcp-flags match with both flags and mask zero checks no bits and matches every TCP packet.",
				tb.Reset().Str("set firewall table ").Str(table).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).
					Str(" when tcp-flags syn").String(),
			)
		}
		return nil
	}
	if m.Flags&^m.Mask != 0 {
		return opererr.New(
			tb.Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).
				Str(": tcp-flags requires bits outside its mask").String(),
			"Every required TCP flag bit must also be selected in the mask, or the match can never fire.",
			tb.Reset().Str("edit firewall table ").Str(table).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).String(),
		)
	}
	return nil
}

// ipHeaderMatchLeaf names the config leaf of a match whose lowering reads the
// IP header or the transport header behind it, or reports false for a match
// that reads none (an interface, a mark, the ARP fields). The family-specific
// IP matches (icmp-type, icmpv6-type, dscp, the TTL and quoted-header reads)
// answer false here because validateMatch refuses them in arp with their own
// message.
func ipHeaderMatchLeaf(m Match) (string, bool) {
	switch v := m.(type) {
	case MatchSourceAddress:
		return leafSourceAddr, true
	case MatchDestinationAddress:
		return leafDestAddr, true
	case MatchSourcePort:
		return "source-port", true
	case MatchDestinationPort:
		return "destination-port", true
	case MatchProtocol:
		return "protocol", true
	case MatchConnState:
		return "connection-state", true
	case MatchConnMark:
		return "connection-mark", true
	case MatchTCPFlags:
		return "tcp-flags", true
	case MatchInSet:
		if v.MatchField == SetFieldInputIface {
			return "", false
		}
		if v.MatchField == SetFieldOutputIface {
			return "", false
		}
		return setMatchLeaf(v), true
	}
	return "", false
}

// setMatchLeaf names the leaf that produced a set match: the IRR leaves build
// their set names from irrV4Prefix (irrSetMatch), and every other set match is
// an address, port, or interface leaf naming "@set".
func setMatchLeaf(m MatchInSet) string {
	source := m.MatchField == SetFieldSourceAddr || m.MatchField == SetFieldSourcePort
	if strings.HasPrefix(m.SetName, irrV4Prefix) {
		if source {
			return "source-asn or source-as-set"
		}
		return "destination-asn or destination-as-set"
	}
	switch m.MatchField {
	case SetFieldSourceAddr:
		return "source-address set"
	case SetFieldDestAddr:
		return "destination-address set"
	case SetFieldSourcePort:
		return "source-port set"
	case SetFieldDestPort:
		return "destination-port set"
	case SetFieldInputIface:
		return "input-interface set"
	case SetFieldOutputIface:
		return "output-interface set"
	}
	return "set"
}

// validateSetFieldMatch rejects MatchInSet where (a) the field and
// the referenced set's element type disagree, or (b) the set's
// family and the parent table's family disagree. (a) catches
// `source-address "@ports"` against an inet_service set; (b) catches
// `source-address "@ipv4set"` in an ip6 table, which would lower to
// Payload(Network,12,4) reading the middle of the IPv6 source addr.
// Unknown MatchField values also reject: the set of valid fields is
// finite and a future enum entry that bypasses this function would
// silently accept.
func validateSetFieldMatch(tbl *Table, ch *Chain, term *Term, m MatchInSet, setType SetType) error {
	switch m.MatchField {
	case SetFieldSourceAddr, SetFieldDestAddr:
		if setType != SetTypeIPv4 && setType != SetTypeIPv6 {
			return fmt.Errorf("table %q chain %q term %q: match against %q expects an ipv4/ipv6 set, set type is %s",
				tbl.OperatorName(), ch.Name, term.Name, m.SetName, setType)
		}
		return validateSetFamilyCompat(tbl, ch, term, m, setType)
	case SetFieldSourcePort, SetFieldDestPort:
		if setType != SetTypeInetService {
			return fmt.Errorf("table %q chain %q term %q: match against %q expects an inet-service set, set type is %s",
				tbl.OperatorName(), ch.Name, term.Name, m.SetName, setType)
		}
		return nil
	case SetFieldInputIface, SetFieldOutputIface:
		if setType != SetTypeIfname {
			return fmt.Errorf("table %q chain %q term %q: match against %q expects an ifname set, set type is %s",
				tbl.OperatorName(), ch.Name, term.Name, m.SetName, setType)
		}
		return nil
	default:
		// Open SetFieldType enum; reject any unrecognized field explicitly.
		return fmt.Errorf("table %q chain %q term %q: match against %q uses unknown set field %d",
			tbl.OperatorName(), ch.Name, term.Name, m.SetName, m.MatchField)
	}
}

// validateSetFamilyCompat rejects address-field matches where the set
// element family and the parent table family contradict. An ipv4 set
// used in an ip6 table would lower against the IPv6 header at IPv4
// offsets (wrong bytes). Both families are valid in an inet table
// because the lowering emits a `meta nfproto` guard ahead of the read
// there (nfprotoGuard, internal/plugins/firewall/nft/lower_linux.go).
// The chain itself dispatches nothing: it sees both families, and a raw
// payload read takes whichever bytes sit at the offset.
//
// arp/bridge/netdev are also rejected: those families dispatch on
// non-IP headers, so an address match has no meaningful offset to
// read. In arp, validateMatch already refused every IP-header match,
// literal or set, before this runs (ipHeaderMatchLeaf).
func validateSetFamilyCompat(tbl *Table, ch *Chain, term *Term, m MatchInSet, setType SetType) error {
	switch tbl.Family {
	case FamilyInet:
		return nil
	case FamilyIP:
		if setType == SetTypeIPv6 {
			return fmt.Errorf("table %q chain %q term %q: match against %q (%s set) is invalid in family ip (use family ip6 or inet)",
				tbl.OperatorName(), ch.Name, term.Name, m.SetName, setType)
		}
		return nil
	case FamilyIP6:
		if setType == SetTypeIPv4 {
			return fmt.Errorf("table %q chain %q term %q: match against %q (%s set) is invalid in family ip6 (use family ip or inet)",
				tbl.OperatorName(), ch.Name, term.Name, m.SetName, setType)
		}
		return nil
	case familyUnknown, FamilyARP, FamilyBridge, FamilyNetdev:
		return fmt.Errorf("table %q chain %q term %q: address match against %q is invalid in family %s (use ip, ip6, or inet)",
			tbl.OperatorName(), ch.Name, term.Name, m.SetName, tbl.Family)
	default:
		panic("BUG: unknown validated firewall table family")
	}
}

// validateAddressList refuses a literal address match no lowering programs
// exactly. The config parser refuses these already (ParseAddressList), so
// this guards the matches a producer builds directly: an empty list would
// lower to no compare and match every packet, a list mixing IPv4 and IPv6
// has no one header layout, and a prefix of the other family in an ip or ip6
// table reads the bytes of a header the table never sees, since no nfproto
// guard is emitted there (nfprotoGuard, internal/plugins/firewall/nft).
func validateAddressList(tbl *Table, ch *Chain, term *Term, leaf string, prefixes []netip.Prefix) error {
	setType, err := PrefixListSetType(prefixes)
	if err != nil {
		return fmt.Errorf("table %q chain %q term %q: %s: %w", tbl.OperatorName(), ch.Name, term.Name, leaf, err)
	}
	if tbl.Family == FamilyIP && setType == SetTypeIPv6 {
		return fmt.Errorf("table %q chain %q term %q: %s %s is IPv6, and family ip carries IPv4 packets only; move the term to a table of family ip6 or inet",
			tbl.OperatorName(), ch.Name, term.Name, leaf, DisplayPrefixList(prefixes))
	}
	if tbl.Family == FamilyIP6 && setType == SetTypeIPv4 {
		return fmt.Errorf("table %q chain %q term %q: %s %s is IPv4, and family ip6 carries IPv6 packets only; move the term to a table of family ip or inet",
			tbl.OperatorName(), ch.Name, term.Name, leaf, DisplayPrefixList(prefixes))
	}
	return nil
}

// validateInterfaceName rejects the two ways an interface-name match can
// silently never fire: an empty name (e.g. operator typed `input-interface
// "*"`, which parses to Name="" + Wildcard=true) and a name longer than
// IFNAMSIZ-1 (the kernel stores interface names in a 16-byte register;
// anything longer is truncated before the compare).
func validateInterfaceName(tbl *Table, ch *Chain, term *Term, leaf, name string) error {
	if name == "" {
		return fmt.Errorf("table %q chain %q term %q: %s name must not be empty",
			tbl.OperatorName(), ch.Name, term.Name, leaf)
	}
	if len(name) > ifaceNameMaxLen {
		return fmt.Errorf("table %q chain %q term %q: %s name %q exceeds %d-byte kernel limit",
			tbl.OperatorName(), ch.Name, term.Name, leaf, name, ifaceNameMaxLen)
	}
	return nil
}

func validateAction(tbl *Table, ch *Chain, term *Term, a Action, chains map[string]bool, setDefs map[string]Set, flowtables map[string]bool, nftNATPlacement bool) error {
	switch v := a.(type) {
	case SNAT, DNAT, Masquerade, Redirect:
		if nftNATPlacement {
			return validateNftNATAction(tbl, ch, term, a)
		}
	case TProxy:
		return validateTProxy(tbl, ch, term, v)
	case Jump:
		if !chains[v.Target] {
			return fmt.Errorf("table %q chain %q term %q: jump target chain %q not defined in table",
				tbl.OperatorName(), ch.Name, term.Name, v.Target)
		}
	case Goto:
		if !chains[v.Target] {
			return fmt.Errorf("table %q chain %q term %q: goto target chain %q not defined in table",
				tbl.OperatorName(), ch.Name, term.Name, v.Target)
		}
	case FlowOffload:
		if !flowtables[v.FlowtableName] {
			return fmt.Errorf("table %q chain %q term %q: flow-offload references unknown flowtable %q",
				tbl.OperatorName(), ch.Name, term.Name, v.FlowtableName)
		}
	case SetCtHelper:
		if !tableHasCtHelper(tbl, v.Name) {
			return fmt.Errorf("table %q chain %q term %q: assigns unknown ct helper %q",
				tbl.OperatorName(), ch.Name, term.Name, v.Name)
		}
	case SetCtZone:
		if !isIPTableFamily(tbl.Family) {
			return fmt.Errorf("table %q chain %q term %q: ct zone set requires family ip, ip6, or inet (got %s)",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
		if v.Zone == 0 {
			return fmt.Errorf("table %q chain %q term %q: ct zone must be non-zero",
				tbl.OperatorName(), ch.Name, term.Name)
		}
		if !v.Direction.Valid() {
			return fmt.Errorf("table %q chain %q term %q: invalid ct zone direction %d",
				tbl.OperatorName(), ch.Name, term.Name, v.Direction)
		}
	case Counter:
		if v.Name != "" {
			return fmt.Errorf("table %q chain %q term %q: named counter %q not yet supported; omit the name for an anonymous counter",
				tbl.OperatorName(), ch.Name, term.Name, v.Name)
		}
	case SetDSCP:
		// dscp-set rewrites the DSCP field, which sits in the IPv4 TOS
		// byte and in the IPv6 traffic class. An `inet` chain sees both
		// families, so lowerTerm
		// (internal/plugins/firewall/nft/lower_linux.go) programs the
		// term as two rules there, one guarded on each family, and each
		// rule writes its own header layout.
		// arp/bridge/netdev carry no IP header to rewrite and are
		// rejected. ip6 is still rejected: setDSCPv6 can now program it,
		// so widening this to FamilyIP6 is a config-surface change with
		// its own functional test, not a gap in the lowering.
		if tbl.Family != FamilyIP && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: dscp-set is IPv4-only; move to a table with family ip or inet (got %s)",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
	case SetTCPMSS:
		if tbl.Family != FamilyIP && tbl.Family != FamilyIP6 && tbl.Family != FamilyInet {
			return fmt.Errorf("table %q chain %q term %q: tcp-mss requires family ip, ip6, or inet (got %s)",
				tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
		}
	case ClampTCPMSSToPMTU:
		return validateClampTCPMSSToPMTU(tbl, ch, term)
	case AddToGroup:
		return validateAddToGroupAction(tbl, ch, term, v, setDefs)
	}
	return nil
}

// isIPTableFamily reports whether f carries IP packets (ip, ip6, or inet).
func isIPTableFamily(f TableFamily) bool {
	switch f {
	case FamilyIP, FamilyIP6, FamilyInet:
		return true
	case familyUnknown, FamilyARP, FamilyBridge, FamilyNetdev:
		return false
	}
	return false
}

// validateSocketTransparent enforces Linux nf_tables nft_socket_init and
// nft_socket_validate constraints at verify time: IP/IPv6/inet table family
// and placement only on prerouting, input, or output hooks (including regular
// chains reachable from base chains via jump or goto).
func validateSocketTransparent(tbl *Table, ch *Chain, term *Term) error {
	var tb textbuf.Buffer
	table := tbl.OperatorName()
	problem := tb.Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).Str(" cannot use socket-transparent").String()

	if !isIPTableFamily(tbl.Family) {
		return opererr.New(
			problem,
			tb.Reset().Str("socket-transparent is valid only in family ip, ip6, or inet, got ").Str(tbl.Family.String()).Byte('.').String(),
			tb.Reset().Str("move term ").Str(term.Name).Str(" to a table of family ip, ip6, or inet").String(),
		)
	}
	if base := socketTransparentIncompatibleBase(tbl, ch); base != nil {
		editTerm := tb.Reset().Str("edit firewall table ").Str(table).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).String()
		if ch.IsBase {
			return opererr.New(
				problem,
				tb.Reset().Str("Hook ").Str(base.Hook.String()).
					Str(" does not support socket-transparent; Linux nf_tables allows socket-transparent only on prerouting, input, or output hooks.").String(),
				editTerm,
			)
		}
		return opererr.New(
			problem,
			tb.Reset().Str("Base chain ").Quoted(base.Name).Str(" at hook ").Str(base.Hook.String()).
				Str(" reaches chain ").Quoted(ch.Name).
				Str(" through jump or goto; Linux nf_tables allows socket-transparent only on prerouting, input, or output hooks.").String(),
			editTerm,
		)
	}
	return nil
}

// socketTransparentHookAllowed reports whether Linux nft_socket_validate
// accepts socket expressions at hook h (prerouting, input, or output).
func socketTransparentHookAllowed(h ChainHook) bool {
	switch h {
	case HookPrerouting, HookInput, HookOutput:
		return true
	case chainHookUnknown, HookForward, HookPostrouting, HookIngress, HookEgress:
		return false
	}
	return false
}

// socketTransparentIncompatibleBase returns a base chain reaching ch (or ch
// itself when ch is a base chain) whose hook Linux nft_socket_validate rejects.
// A regular chain reached by no base chain is never evaluated and returns nil.
func socketTransparentIncompatibleBase(tbl *Table, ch *Chain) *Chain {
	if ch.IsBase {
		if !socketTransparentHookAllowed(ch.Hook) {
			return ch
		}
		return nil
	}
	byName := make(map[string]*Chain, len(tbl.Chains))
	for i := range tbl.Chains {
		byName[tbl.Chains[i].Name] = &tbl.Chains[i]
	}
	for i := range tbl.Chains {
		base := &tbl.Chains[i]
		if !base.IsBase {
			continue
		}
		if socketTransparentHookAllowed(base.Hook) {
			continue
		}
		if chainReaches(byName, base, ch.Name) {
			return base
		}
	}
	return nil
}

// validateTProxy enforces every Linux nf_tables tproxy constraint at verify
// time so invalid placements never fail opaquely at kernel apply:
// IP/IPv6/inet table family, non-zero port, target address family match,
// explicit tcp or udp protocol match, no NAT conflict, and prerouting filter
// chain reachability.
func validateTProxy(tbl *Table, ch *Chain, term *Term, tp TProxy) error {
	var tb textbuf.Buffer
	table := tbl.OperatorName()
	problem := tb.Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).Str(" cannot use tproxy").String()
	editTerm := tb.Reset().Str("edit firewall table ").Str(table).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).String()

	if !isIPTableFamily(tbl.Family) {
		return opererr.New(
			problem,
			tb.Reset().Str("tproxy is valid only in family ip, ip6, or inet, got ").Str(tbl.Family.String()).Byte('.').String(),
			editTerm,
		)
	}
	if tp.Port == 0 {
		return opererr.New(
			problem,
			"tproxy requires to-port between 1 and 65535, got 0.",
			editTerm,
		)
	}
	if tp.Address.IsValid() {
		if tp.Address.Zone() != "" {
			return opererr.New(
				problem,
				"tproxy to-address cannot include an IPv6 zone identifier.",
				editTerm,
			)
		}
		if tp.Address.Is4In6() {
			return opererr.New(
				problem,
				"tproxy to-address must be a native IPv4 or IPv6 address, not IPv4-mapped IPv6.",
				editTerm,
			)
		}
		if tbl.Family == FamilyIP {
			if !tp.Address.Is4() {
				return opererr.New(
					problem,
					tb.Reset().Str("tproxy to-address ").Addr(tp.Address).Str(" is IPv6, which does not match table family ip.").String(),
					editTerm,
				)
			}
		}
		if tbl.Family == FamilyIP6 {
			if !tp.Address.Is6() {
				return opererr.New(
					problem,
					tb.Reset().Str("tproxy to-address ").Addr(tp.Address).Str(" is IPv4, which does not match table family ip6.").String(),
					editTerm,
				)
			}
		}
	}

	hasProto := false
	for _, m := range term.Matches {
		mp, ok := m.(MatchProtocol)
		if !ok {
			continue
		}
		if mp.Protocol != traceProtoTCP {
			if mp.Protocol != traceProtoUDP {
				return opererr.New(
					problem,
					tb.Reset().Str("tproxy requires protocol tcp or udp, got ").Str(mp.Protocol).Byte('.').String(),
					editTerm,
				)
			}
		}
		hasProto = true
	}
	if !hasProto {
		return opererr.New(
			problem,
			"tproxy requires an explicit protocol match (tcp or udp) in the same term.",
			editTerm,
		)
	}

	for _, other := range term.Actions {
		if natName := tproxyConflictingNATName(other); natName != "" {
			return opererr.New(
				problem,
				tb.Reset().Str("tproxy cannot be combined with ").Str(natName).Str(" in the same term.").String(),
				editTerm,
			)
		}
	}

	if base := tproxyIncompatibleBase(tbl, ch); base != nil {
		return opererr.New(
			problem,
			tb.Reset().Str("Base chain ").Quoted(base.Name).Str(" has type ").Str(base.Type.String()).
				Str(" at hook ").Str(base.Hook.String()).
				Str(". Place tproxy where every reaching base chain has type filter and hook prerouting.").String(),
			editTerm,
		)
	}
	return nil
}

func tproxyConflictingNATName(a Action) string {
	switch a.(type) {
	case DNAT:
		return "dnat"
	case SNAT:
		return "snat"
	case Masquerade:
		return "masquerade"
	case Redirect:
		return "redirect"
	}
	return ""
}

// tproxyIncompatibleBase returns a base chain reaching ch (or ch itself when
// ch is a base chain) that does not have type filter and hook prerouting.
// Linux nft_tproxy_validate restricts tproxy to prerouting filter chains.
func tproxyIncompatibleBase(tbl *Table, ch *Chain) *Chain {
	if ch.IsBase {
		if ch.Type != ChainFilter {
			return ch
		}
		if ch.Hook != HookPrerouting {
			return ch
		}
		return nil
	}
	byName := make(map[string]*Chain, len(tbl.Chains))
	for i := range tbl.Chains {
		byName[tbl.Chains[i].Name] = &tbl.Chains[i]
	}
	for i := range tbl.Chains {
		base := &tbl.Chains[i]
		if !base.IsBase {
			continue
		}
		if base.Type == ChainFilter {
			if base.Hook == HookPrerouting {
				continue
			}
		}
		if chainReaches(byName, base, ch.Name) {
			return base
		}
	}
	return nil
}

// validateClampTCPMSSToPMTU refuses every placement the kernel would refuse,
// so a commit never fails at the netlink socket with an error the operator cannot map to
// a term. nft_rt_validate (net/netfilter/nft_rt.c) accepts the route MSS only
// in the ip, ip6 and inet families, and only in a chain whose hooks are all
// forward, output or postrouting; for a regular chain the kernel checks the
// hook of every base chain that reaches it through jump or goto.
func validateClampTCPMSSToPMTU(tbl *Table, ch *Chain, term *Term) error {
	if tbl.Family != FamilyIP && tbl.Family != FamilyIP6 && tbl.Family != FamilyInet {
		return fmt.Errorf("table %q chain %q term %q: tcp-mss-clamp-to-pmtu requires family ip, ip6, or inet (got %s)",
			tbl.OperatorName(), ch.Name, term.Name, tbl.Family)
	}
	for _, other := range term.Actions {
		if _, ok := other.(SetTCPMSS); ok {
			return fmt.Errorf("table %q chain %q term %q: tcp-mss and tcp-mss-clamp-to-pmtu cannot be combined in one term; keep one of them",
				tbl.OperatorName(), ch.Name, term.Name)
		}
	}
	if ch.IsBase {
		if !routeMSSHook(ch.Hook) {
			return fmt.Errorf("table %q chain %q term %q: tcp-mss-clamp-to-pmtu is not available at hook %s, because the kernel computes the route MSS only at forward, output or postrouting; move the term to a chain with hook forward or postrouting",
				tbl.OperatorName(), ch.Name, term.Name, ch.Hook)
		}
		return nil
	}
	base, hook, found := baseChainReaching(tbl, ch.Name)
	if found {
		return fmt.Errorf("table %q chain %q term %q: tcp-mss-clamp-to-pmtu is not available at hook %s, which reaches this chain from base chain %q through jump or goto, because the kernel computes the route MSS only at forward, output or postrouting; move the term to a chain reached only from hook forward or postrouting",
			tbl.OperatorName(), ch.Name, term.Name, hook, base)
	}
	return nil
}

// routeMSSHook reports whether the kernel computes the route MSS at hook h:
// the hook mask NFT_RT_TCPMSS carries in nft_rt_validate is forward, local
// out and postrouting.
func routeMSSHook(h ChainHook) bool {
	switch h {
	case HookForward, HookOutput, HookPostrouting:
		return true
	case chainHookUnknown, HookInput, HookPrerouting, HookIngress, HookEgress:
		return false
	}
	return false
}

// baseChainReaching finds a base chain of tbl whose hook does not allow the
// route MSS and that reaches the regular chain target through jump or goto.
// It answers that base chain's name and hook. A regular chain no base chain
// reaches is never run, so the kernel never checks it and neither does this.
// The walk visits each chain once, so it is bounded by len(tbl.Chains).
func baseChainReaching(tbl *Table, target string) (string, ChainHook, bool) {
	byName := make(map[string]*Chain, len(tbl.Chains))
	for i := range tbl.Chains {
		byName[tbl.Chains[i].Name] = &tbl.Chains[i]
	}
	for i := range tbl.Chains {
		base := &tbl.Chains[i]
		if !base.IsBase {
			continue
		}
		if routeMSSHook(base.Hook) {
			continue
		}
		if chainReaches(byName, base, target) {
			return base.Name, base.Hook, true
		}
	}
	return "", chainHookUnknown, false
}

// chainReaches reports whether a jump or goto path leads from chain from to
// the chain named target. A breadth-first walk with a visited set, so a jump
// cycle (which the kernel refuses on its own) cannot loop it.
func chainReaches(byName map[string]*Chain, from *Chain, target string) bool {
	visited := make(map[string]bool, len(byName))
	queue := []*Chain{from}
	visited[from.Name] = true
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for i := range cur.Terms {
			for _, a := range cur.Terms[i].Actions {
				next := jumpTarget(a)
				if next == "" {
					continue
				}
				if next == target {
					return true
				}
				if visited[next] {
					continue
				}
				visited[next] = true
				if c, ok := byName[next]; ok {
					queue = append(queue, c)
				}
			}
		}
	}
	return false
}

// jumpTarget answers the chain a jump or goto action enters, and "" for an
// action that enters no chain.
func jumpTarget(a Action) string {
	switch v := a.(type) {
	case Jump:
		return v.Target
	case Goto:
		return v.Target
	}
	return ""
}

// validateCtHelpers checks each conntrack helper object of a table. The kernel
// holds ct helper objects only in the ip, ip6 and inet families
// (nft_ct_helper_obj_init, net/netfilter/nft_ct.c, refuses every other family
// with EOPNOTSUPP), so a table of another family is refused here rather than
// at Apply.
func validateCtHelpers(tbl *Table) error {
	if len(tbl.CtHelpers) == 0 {
		return nil
	}
	if tbl.Family != FamilyIP && tbl.Family != FamilyIP6 && tbl.Family != FamilyInet {
		return fmt.Errorf("table %q: ct helper objects require family ip, ip6, or inet (got %s)",
			tbl.OperatorName(), tbl.Family)
	}
	seen := make(map[string]bool, len(tbl.CtHelpers))
	for i := range tbl.CtHelpers {
		h := &tbl.CtHelpers[i]
		if err := h.Validate(); err != nil {
			return fmt.Errorf("table %q: %w", tbl.OperatorName(), err)
		}
		if seen[h.Name] {
			return fmt.Errorf("table %q: ct helper %q declared twice", tbl.OperatorName(), h.Name)
		}
		seen[h.Name] = true
	}
	return nil
}

// tableHasCtHelper reports whether tbl declares the ct helper object name.
func tableHasCtHelper(tbl *Table, name string) bool {
	for i := range tbl.CtHelpers {
		if tbl.CtHelpers[i].Name == name {
			return true
		}
	}
	return false
}

func validateNetworkInstanceMatch(tbl *Table, ch *Chain, term *Term, leaf, instanceName string, isInput bool) error {
	var tb textbuf.Buffer
	table := tbl.OperatorName()
	editTerm := tb.Str("edit firewall table ").Str(table).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).String()

	if strings.TrimSpace(instanceName) == "" {
		return opererr.New(
			tb.Reset().Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).
				Str(": ").Str(leaf).Str(" requires a network instance name").String(),
			"Specify \"default\" or a configured network instance name.",
			editTerm,
		)
	}
	if !tbl.Topology.HasInstance(instanceName) {
		return opererr.New(
			tb.Reset().Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).
				Str(": ").Str(leaf).Str(" ").Quoted(instanceName).Str(" names an unknown network instance").String(),
			unknownNetworkInstanceWhy(tbl.Topology),
			tb.Reset().Str("set network instance ").Str(instanceName).Str(" table <id>").String(),
		)
	}

	allowed := outputNetworkInstanceHookAllowed
	allowedDesc := "forward, output, postrouting, or egress"
	if isInput {
		allowed = inputNetworkInstanceHookAllowed
		allowedDesc = "ingress, prerouting, input, or forward"
	}
	if base := incompatibleHookBase(tbl, ch, allowed); base != nil {
		problem := tb.Reset().Str("Firewall table ").Quoted(table).Str(" chain ").Quoted(ch.Name).Str(" term ").Quoted(term.Name).
			Str(" cannot use ").Str(leaf).String()
		if ch.IsBase {
			return opererr.New(
				problem,
				tb.Reset().Str("Hook ").Str(base.Hook.String()).Str(" cannot match ").Str(leaf).
					Str("; ").Str(leaf).Str(" is allowed only on ").Str(allowedDesc).Str(" hooks.").String(),
				editTerm,
			)
		}
		return opererr.New(
			problem,
			tb.Reset().Str("Base chain ").Quoted(base.Name).Str(" at hook ").Str(base.Hook.String()).
				Str(" reaches chain ").Quoted(ch.Name).Str(" through jump or goto; ").
				Str(leaf).Str(" is allowed only on ").Str(allowedDesc).Str(" hooks.").String(),
			editTerm,
		)
	}
	return nil
}

func unknownNetworkInstanceWhy(topo *NetworkTopology) string {
	var tb textbuf.Buffer
	tb.Str("Configured network instances: default")
	if topo != nil {
		for i := range topo.Instances {
			tb.Str(", ").Str(topo.Instances[i].Name)
		}
	}
	tb.Byte('.')
	return tb.String()
}

func inputNetworkInstanceHookAllowed(h ChainHook) bool {
	switch h {
	case HookIngress, HookPrerouting, HookInput, HookForward:
		return true
	case chainHookUnknown, HookOutput, HookPostrouting, HookEgress:
		return false
	}
	return false
}

func outputNetworkInstanceHookAllowed(h ChainHook) bool {
	switch h {
	case HookForward, HookOutput, HookPostrouting, HookEgress:
		return true
	case chainHookUnknown, HookIngress, HookPrerouting, HookInput:
		return false
	}
	return false
}

func incompatibleHookBase(tbl *Table, ch *Chain, allowed func(ChainHook) bool) *Chain {
	if ch.IsBase {
		if !allowed(ch.Hook) {
			return ch
		}
		return nil
	}
	byName := make(map[string]*Chain, len(tbl.Chains))
	for i := range tbl.Chains {
		byName[tbl.Chains[i].Name] = &tbl.Chains[i]
	}
	for i := range tbl.Chains {
		base := &tbl.Chains[i]
		if !base.IsBase {
			continue
		}
		if allowed(base.Hook) {
			continue
		}
		if chainReaches(byName, base, ch.Name) {
			return base
		}
	}
	return nil
}
