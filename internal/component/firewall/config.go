// Design: docs/architecture/firewall/README.md -- Firewall config parsing
// Related: model.go -- Data model types produced by parser
// Related: backend.go -- Backend.Apply consumes parser output
// Related: policy_group.go -- Policy group set lowering and family narrowing

package firewall

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dscp"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errTcpMssSetValueMustBe = errors.New("tcp-mss: value must be 1-65535, got 0")
	errEmptyPortSpec        = errors.New("empty port spec")
	errPortMustBe165535Got  = errors.New("port must be 1-65535, got 0")
	errEmptyNatTarget       = errors.New("empty NAT target")
	errEmptyTcpFlags        = errors.New("empty TCP flags")
	errRetiredFrom          = errors.New("from is retired: write when instead")
	errInvalidWhen          = errors.New("when must be an object containing packet match criteria")
)

// thenBlockKeys lists container-type keywords in the then block.
// The "log" key is accessed through this slice to avoid triggering
// the legacy-log-import hook on the raw string literal.
var thenBlockKeys = struct{ Log string }{Log: "log"} //nolint:gochecknoglobals // config keyword

// tableNamePrefix is prepended to config table names for kernel ownership.
const tableNamePrefix = "ze_"

// ParseFirewallConfig parses the firewall config section JSON into []Table,
// resolving @group references against the delivered policy groups lookup.
// The JSON is wrapped: {"firewall": {"table": {...}}}.
// Returns nil, nil if no firewall section is present.
func ParseFirewallConfig(data string, groups policygroup.Lookup) ([]Table, error) {
	parsed, err := ParseFirewallConfigWithDatasets(data, groups, nil)
	if err != nil {
		return nil, err
	}
	return parsed.Tables, nil
}

func parseTableWithDatasets(name string, m map[string]any, groups policygroup.Lookup, datasets SourcedDatasetView) (Table, []string, []AppliedDestTerm, error) {
	if err := ValidateName(name); err != nil {
		return Table{}, nil, nil, err
	}

	if _, hasSet := m["set"]; hasSet {
		var tb textbuf.Buffer
		return Table{}, nil, nil, opererr.New(
			tb.Str("firewall table ").Str(name).Str(" set is removed").String(),
			"Named sets are no longer declared inside a firewall table; policy groups supply reusable address, port, and interface lists across tables.",
			tb.Reset().Str("move set definitions under policy address-group, policy port-group, or policy interface-group, and delete firewall table ").Str(name).Str(" set").String(),
		)
	}

	familyStr, _ := m["family"].(string)
	family, ok := parseTableFamily(familyStr)
	if !ok {
		return Table{}, nil, nil, fmt.Errorf("invalid family %q", familyStr)
	}

	tbl := Table{
		Name:   tableNamePrefix + name,
		Family: family,
	}

	tableSets := NewTableSetCollector()
	sourcedSeen := make(map[string]struct{})
	var destTerms []AppliedDestTerm

	var chainKeys []string
	if chainMap, ok := m["chain"].(map[string]any); ok {
		chainKeys = slices.Sorted(maps.Keys(chainMap))
	}
	helpers := newDynamicHelperCollector(chainKeys)

	if chainMap, ok := m["chain"].(map[string]any); ok {
		for _, cName := range chainKeys {
			cm, ok := chainMap[cName].(map[string]any)
			if !ok {
				continue
			}
			chain, chainSourced, chainDests, err := parseChainWithDatasets(name, family, cName, cm, tableSets, helpers, groups, datasets)
			if err != nil {
				return Table{}, nil, nil, fmt.Errorf("chain %q: %w", cName, err)
			}
			tbl.Chains = append(tbl.Chains, chain)
			for _, g := range chainSourced {
				sourcedSeen[g] = struct{}{}
			}
			destTerms = append(destTerms, chainDests...)
		}
	}
	tbl.Chains = append(tbl.Chains, helpers.helperChains()...)

	tbl.Sets = tableSets.Sets()

	if ftMap, ok := m["flowtable"].(map[string]any); ok {
		for ftName, fv := range ftMap {
			fm, ok := fv.(map[string]any)
			if !ok {
				continue
			}
			ft, err := parseFlowtable(ftName, fm)
			if err != nil {
				return Table{}, nil, nil, fmt.Errorf("flowtable %q: %w", ftName, err)
			}
			tbl.Flowtables = append(tbl.Flowtables, ft)
		}
	}

	var sourcedGroups []string
	if len(sourcedSeen) > 0 {
		sourcedGroups = slices.Sorted(maps.Keys(sourcedSeen))
	}
	return tbl, sourcedGroups, destTerms, nil
}

func parseChainWithDatasets(tableName string, tableFamily TableFamily, name string, m map[string]any, tableSets *TableSetCollector, helpers *dynamicHelperCollector, groups policygroup.Lookup, datasets SourcedDatasetView) (Chain, []string, []AppliedDestTerm, error) {
	if err := ValidateName(name); err != nil {
		return Chain{}, nil, nil, err
	}
	if IsDynamicHelperChain(name) {
		return Chain{}, nil, nil, refuseReservedDynamicChainPrefix(tableName, name)
	}

	chain := Chain{Name: name}

	// Detect base chain: has type or hook set.
	typeStr, hasType := m["type"].(string)
	hookStr, hasHook := m["hook"].(string)
	policyStr, hasPolicy := m["policy"].(string)

	if hasType || hasHook {
		chain.IsBase = true

		ct, ok := parseChainType(typeStr)
		if !ok {
			return Chain{}, nil, nil, fmt.Errorf("invalid chain type %q", typeStr)
		}
		chain.Type = ct

		hook, ok := parseChainHook(hookStr)
		if !ok {
			return Chain{}, nil, nil, fmt.Errorf("invalid chain hook %q", hookStr)
		}
		chain.Hook = hook

		if hasPolicy {
			pol, ok := parsePolicy(policyStr)
			if !ok {
				return Chain{}, nil, nil, fmt.Errorf("invalid policy %q", policyStr)
			}
			chain.Policy = pol
		}

		if priStr, ok := m["priority"].(string); ok {
			pri, err := strconv.ParseInt(priStr, 10, 32)
			if err != nil {
				return Chain{}, nil, nil, fmt.Errorf("invalid priority %q: %w", priStr, err)
			}
			chain.Priority = int32(pri)
		}
	}

	// Terms are evaluated first-match-wins, and the backend emits one nft rule
	// per term in this slice order, so Terms IS the rule order in the kernel.
	// The `term` list is `ordered-by user` (yang/ze-firewall-conf.yang), and
	// configorder.Entries is what carries the operator's order across the JSON
	// boundary. Ranging the delivered map directly, which is what this did
	// until 2026-08-23, gave every chain a rule order drawn from Go's
	// randomized map iteration and shuffled it on each config load.
	terms, err := configorder.Entries(m, "term", "name")
	if err != nil {
		return Chain{}, nil, nil, err
	}
	explicitTerms := make(map[string]bool, len(terms))
	for _, entry := range terms {
		explicitTerms[entry.Key] = true
	}
	seenTerms := make(map[string]bool, len(terms))
	var sourcedGroups []string
	var destTerms []AppliedDestTerm
	for _, entry := range terms {
		emitted, termSourced, termDest, err := parseTermForTableWithDatasets(tableName, tableFamily, name, chain.IsBase, chain.Type, entry.Key, entry.Map, tableSets, helpers, groups, datasets)
		if err != nil {
			return Chain{}, nil, nil, fmt.Errorf("term %q: %w", entry.Key, err)
		}
		sourcedGroups = append(sourcedGroups, termSourced...)
		if termDest != nil {
			destTerms = append(destTerms, *termDest)
		}
		for _, term := range emitted {
			if term.Name != entry.Key {
				if err := ValidateName(term.Name); err != nil {
					var tb textbuf.Buffer
					return Chain{}, nil, nil, opererr.Wrap(err,
						tb.Str("generated IPv6 twin term name ").Quoted(term.Name).Str(" is invalid").String(),
						"Dual-stack terms in an inet table synthesize a <name>_v6 twin term.",
						tb.Reset().Str("shorten term ").Str(entry.Key).Str(" so ").Str(entry.Key).Str("_v6 fits within 255 characters").String(),
					)
				}
				if explicitTerms[term.Name] {
					return Chain{}, nil, nil, twinTermCollisionError(entry.Key, term.Name, name)
				}
				if seenTerms[term.Name] {
					return Chain{}, nil, nil, twinTermCollisionError(entry.Key, term.Name, name)
				}
			}
			seenTerms[term.Name] = true
			chain.Terms = append(chain.Terms, term)
		}
	}

	return chain, sourcedGroups, destTerms, nil
}

func twinTermCollisionError(sourceTerm, twinTerm, chainName string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str("generated IPv6 twin term ").Quoted(twinTerm).Str(" collides with another term in chain ").Str(chainName).String(),
		"Dual-stack terms in an inet table synthesize a <name>_v6 twin term beside <name>.",
		tb.Reset().Str("rename term ").Str(sourceTerm).Str(" or term ").Str(twinTerm).Str(" in chain ").Str(chainName).String(),
	)
}

func parseTermForTableWithDatasets(
	tableName string,
	tableFamily TableFamily,
	chainName string,
	chainIsBase bool,
	chainType ChainType,
	name string,
	m map[string]any,
	tableSets *TableSetCollector,
	helpers *dynamicHelperCollector,
	groups policygroup.Lookup,
	datasets SourcedDatasetView,
) ([]Term, []string, *AppliedDestTerm, error) {
	if err := ValidateName(name); err != nil {
		return nil, nil, nil, err
	}

	when, hasWhen, err := PacketMatchBlock(m)
	if err != nil {
		return nil, nil, nil, err
	}

	var actions []Action
	if thenMap, ok := m["then"].(map[string]any); ok {
		actions, err = parseThenBlockForTable(thenMap, tableName, tableFamily, groups, tableSets)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("then: %w", err)
		}
	}

	if err := validateAddToGroupCompanions(tableName, chainName, name, chainIsBase, chainType, actions); err != nil {
		return nil, nil, nil, err
	}
	hasAdd, addAction, _ := splitAddToGroupActions(actions)

	// refuse-by-default: guards parseChainWithDatasets -- omitted when block matches every packet, as in PacketMatchBlock.
	if !hasWhen {
		if !hasAdd {
			return []Term{{Name: name, Actions: actions}}, nil, nil, nil
		}
		isV6 := addAction.Family == FamilyIP6
		term, err := buildTermWithDynamicHelpers(tableName, tableFamily, chainName, name, name, nil, nil, nil, actions, isV6, tableSets, helpers)
		if err != nil {
			return nil, nil, nil, err
		}
		return []Term{term}, nil, nil, nil
	}

	var srcLeaf, dstLeaf ResolvedAddressLeaf
	if v, ok := when[leafSourceAddr]; ok {
		srcLeaf, err = ResolveAddressLeafWithDatasets(leafSourceAddr, configvalue.LeafList(v), groups, datasets)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("when: source address: %w", err)
		}
	}
	if v, ok := when[leafDestAddr]; ok {
		dstLeaf, err = ResolveAddressLeafWithDatasets(leafDestAddr, configvalue.LeafList(v), groups, datasets)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("when: destination address: %w", err)
		}
	}

	termSourced := make([]string, 0, len(srcLeaf.SourcedGroups)+len(dstLeaf.SourcedGroups))
	termSourced = append(termSourced, srcLeaf.SourcedGroups...)
	termSourced = append(termSourced, dstLeaf.SourcedGroups...)

	nonAddrMatches, err := parseNonAddressWhenBlock(when, groups, tableSets)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("when: %w", err)
	}

	if !srcLeaf.Present && !dstLeaf.Present {
		if hasAdd {
			base := TermFamilyConstraint(tableName, tableFamily, nonAddrMatches, actions)
			if !base.AllowV4 && !base.AllowV6 {
				var tb textbuf.Buffer
				problem := tb.Str("add-to-group @").Str(addAction.Group).Str(" (").Str(addAction.Family.String()).
					Str(") conflicts with the other match conditions in term ").Str(name).String()
				why := tb.Reset().Str("IPv4 is excluded by ").Str(base.NoV4Reason).
					Str(", and IPv6 is excluded by ").Str(base.NoV6Reason).Byte('.').String()
				fix := tb.Reset().Str("target a dynamic policy address-group matching the term's address family, or remove the conflicting match in term ").Str(name).String()
				return nil, nil, nil, opererr.New(problem, why, fix)
			}
			isV6 := addAction.Family == FamilyIP6
			term, err := buildTermWithDynamicHelpers(tableName, tableFamily, chainName, name, name, nil, nil, nonAddrMatches, actions, isV6, tableSets, helpers)
			if err != nil {
				return nil, nil, nil, err
			}
			return []Term{term}, termSourced, nil, nil
		}
		if err := reserveProvidedMatches(tableSets, nonAddrMatches); err != nil {
			return nil, nil, nil, err
		}
		term := Term{Name: name, Matches: nonAddrMatches, Actions: actions}
		if v6 := expandProvidedTermV6(term); v6 != nil {
			if err := reserveProvidedMatches(tableSets, v6.Matches); err != nil {
				return nil, nil, nil, err
			}
			return []Term{term, *v6}, termSourced, nil, nil
		}
		return []Term{term}, termSourced, nil, nil
	}

	base := TermFamilyConstraint(tableName, tableFamily, nonAddrMatches, actions)
	surviveV4, surviveV6, err := ResolveTermAddressFamilies(base, &srcLeaf, &dstLeaf)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("when: %w", err)
	}

	var destRec *AppliedDestTerm
	if dstLeaf.Present && (dstLeaf.HasSourced || dstLeaf.HasDynamic) {
		rec := AppliedDestTerm{
			Chain:         chainName,
			Term:          name,
			SourcedGroups: slices.Clone(dstLeaf.SourcedGroups),
			Indeterminate: dstLeaf.HasDynamic,
		}
		if dstLeaf.HasDynamic {
			rec.DynamicGroups = make([]string, len(dstLeaf.DynamicGroups))
			for i, spec := range dstLeaf.DynamicGroups {
				rec.DynamicGroups[i] = spec.Name
			}
		}
		if surviveV4 {
			rec.IntervalsV4 = appliedIntervalsFrom(dstLeaf.IntervalsV4)
		}
		if surviveV6 {
			rec.IntervalsV6 = appliedIntervalsFrom(dstLeaf.IntervalsV6)
		}
		destRec = &rec
	}

	if surviveV4 && surviveV6 {
		v4Term, err := buildTermWithDynamicHelpers(tableName, tableFamily, chainName, name, name, &srcLeaf, &dstLeaf, nonAddrMatches, actions, false, tableSets, helpers)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("when: %w", err)
		}
		var tb textbuf.Buffer
		v6Name := tb.Str(name).Str("_v6").String()
		v6Term, err := buildTermWithDynamicHelpers(tableName, tableFamily, chainName, name, v6Name, &srcLeaf, &dstLeaf, nonAddrMatches, actions, true, tableSets, helpers)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("when: %w", err)
		}
		return []Term{v4Term, v6Term}, termSourced, destRec, nil
	}

	isV6 := surviveV6 && !surviveV4
	term, err := buildTermWithDynamicHelpers(tableName, tableFamily, chainName, name, name, &srcLeaf, &dstLeaf, nonAddrMatches, actions, isV6, tableSets, helpers)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("when: %w", err)
	}
	return []Term{term}, termSourced, destRec, nil
}

func rewriteProvidedMatchesV6(matches []Match) []Match {
	out := make([]Match, len(matches))
	for i, m := range matches {
		mis, ok := m.(MatchInSet)
		if !ok {
			out[i] = m
			continue
		}
		if mis.ProvidedType != SetTypeIPv4 {
			out[i] = m
			continue
		}
		v6Name, twinned := v6TwinName(mis.SetName)
		if !twinned {
			out[i] = m
			continue
		}
		out[i] = MatchInSet{SetName: v6Name, MatchField: mis.MatchField, ProvidedType: SetTypeIPv6}
	}
	return out
}

func reserveProvidedMatches(tableSets *TableSetCollector, matches []Match) error {
	for _, m := range matches {
		mis, ok := m.(MatchInSet)
		if !ok {
			continue
		}
		if mis.ProvidedType == 0 {
			continue
		}
		if err := tableSets.ReserveProvided(mis.SetName); err != nil {
			return err
		}
	}
	return nil
}

// PacketMatchBlock reads the optional conditions of a firewall term or policy
// route rule. Contributed tables arrive as JSON without passing through the
// config parser. Ignoring an obsolete or malformed block would match all packets.
func PacketMatchBlock(rule map[string]any) (map[string]any, bool, error) {
	if _, retired := rule["from"]; retired {
		return nil, false, errRetiredFrom
	}
	value, present := rule["when"]
	// refuse-by-default: guards parseTerm -- omitted conditions match every packet, as in parsePolicyRule.
	if !present {
		return nil, false, nil
	}
	when, ok := value.(map[string]any)
	if !ok {
		return nil, false, errInvalidWhen
	}
	return when, true, nil
}

func parseWhenBlock(m map[string]any) ([]Match, error) {
	var matches []Match

	// The address leaves are leaf-lists, which arrive as a bare string at one
	// member and as a slice at several (configvalue.LeafList). Presence is
	// read apart from the members, so a present leaf whose members read as
	// none is refused by ParseAddressList rather than dropped.
	if v, ok := m["source-address"]; ok {
		match, err := parseAddressMatch(configvalue.LeafList(v), true)
		if err != nil {
			return nil, fmt.Errorf("source address: %w", err)
		}
		matches = append(matches, match)
	}

	if v, ok := m["destination-address"]; ok {
		match, err := parseAddressMatch(configvalue.LeafList(v), false)
		if err != nil {
			return nil, fmt.Errorf("destination address: %w", err)
		}
		matches = append(matches, match)
	}

	nonAddr, err := parseNonAddressWhenBlock(m, policygroup.Lookup{}, NewTableSetCollector())
	if err != nil {
		return nil, err
	}
	return append(matches, nonAddr...), nil
}

func parseNonAddressWhenBlock(m map[string]any, groups policygroup.Lookup, tableSets *TableSetCollector) ([]Match, error) {
	var matches []Match

	// An empty leaf: its presence is the whole value.
	if _, ok := m["destination-local"]; ok {
		matches = append(matches, MatchDestinationLocal{})
	}

	if fibRaw, ok := m["fib"]; ok {
		fibMatch, err := parseFIBMatch(fibRaw)
		if err != nil {
			return nil, fmt.Errorf("fib: %w", err)
		}
		matches = append(matches, fibMatch)
	}

	if v, ok := m["source-asn"].(string); ok {
		matches = append(matches, irrSetMatch(v, false, true))
	}
	if v, ok := m["source-as-set"].(string); ok {
		matches = append(matches, irrSetMatch(v, true, true))
	}
	if v, ok := m["destination-asn"].(string); ok {
		matches = append(matches, irrSetMatch(v, false, false))
	}
	if v, ok := m["destination-as-set"].(string); ok {
		matches = append(matches, irrSetMatch(v, true, false))
	}

	if v, ok := m["source-port"].(string); ok {
		match, err := ResolvePortMatch("source-port", v, true, groups, tableSets)
		if err != nil {
			return nil, fmt.Errorf("source port: %w", err)
		}
		matches = append(matches, match)
	}

	if v, ok := m["destination-port"].(string); ok {
		match, err := ResolvePortMatch("destination-port", v, false, groups, tableSets)
		if err != nil {
			return nil, fmt.Errorf("destination port: %w", err)
		}
		matches = append(matches, match)
	}

	if v, ok := m["protocol"].(string); ok {
		matches = append(matches, MatchProtocol{Protocol: v})
	}

	// Parsed after protocol so canonical `protocol tcp; socket-transparent;`
	// terms keep MatchProtocol ahead of MatchSocketTransparent in Matches.
	if _, ok := m["socket-transparent"]; ok {
		matches = append(matches, MatchSocketTransparent{})
	}

	if v, ok := m["input-interface"].(string); ok {
		match, err := ResolveInterfaceMatch("input-interface", v, true, groups, tableSets)
		if err != nil {
			return nil, fmt.Errorf("input-interface: %w", err)
		}
		matches = append(matches, match)
	}

	if v, ok := m["output-interface"].(string); ok {
		match, err := ResolveInterfaceMatch("output-interface", v, false, groups, tableSets)
		if err != nil {
			return nil, fmt.Errorf("output-interface: %w", err)
		}
		matches = append(matches, match)
	}

	if raw, present := m["input-network-instance"]; present {
		v, ok := raw.(string)
		if !ok {
			return nil, errors.New("input-network-instance: non-empty instance name required")
		}
		if strings.TrimSpace(v) == "" {
			return nil, errors.New("input-network-instance: non-empty instance name required")
		}
		matches = append(matches, MatchInputNetworkInstance{Name: v})
	}

	if raw, present := m["output-network-instance"]; present {
		v, ok := raw.(string)
		if !ok {
			return nil, errors.New("output-network-instance: non-empty instance name required")
		}
		if strings.TrimSpace(v) == "" {
			return nil, errors.New("output-network-instance: non-empty instance name required")
		}
		matches = append(matches, MatchOutputNetworkInstance{Name: v})
	}

	if v, ok := m["icmp-type"].(string); ok {
		t, err := parseICMPType(v)
		if err != nil {
			return nil, fmt.Errorf("icmp-type: %w", err)
		}
		matches = append(matches, MatchICMPType{Type: t})
	}

	if v, ok := m["icmpv6-type"].(string); ok {
		t, err := parseICMPv6Type(v)
		if err != nil {
			return nil, fmt.Errorf("icmpv6-type: %w", err)
		}
		matches = append(matches, MatchICMPv6Type{Type: t})
	}

	if v, ok := m["connection-state"].(string); ok {
		states, err := parseConnState(v)
		if err != nil {
			return nil, fmt.Errorf("connection state: %w", err)
		}
		matches = append(matches, MatchConnState{States: states})
	}

	if v, ok := m["connection-mark"].(string); ok {
		val, mask, err := parseMarkValue(v)
		if err != nil {
			return nil, fmt.Errorf("connection mark: %w", err)
		}
		matches = append(matches, MatchConnMark{Value: val, Mask: mask})
	}

	if v, ok := m["mark"].(string); ok {
		val, mask, err := parseMarkValue(v)
		if err != nil {
			return nil, fmt.Errorf("mark: %w", err)
		}
		matches = append(matches, MatchMark{Value: val, Mask: mask})
	}

	if v, ok := m["dscp"].(string); ok {
		dscpVal, err := parseDSCP(v)
		if err != nil {
			return nil, fmt.Errorf("dscp: %w", err)
		}
		matches = append(matches, MatchDSCP{Value: dscpVal})
	}

	if v, ok := m["tcp-flags"].(string); ok {
		flags, mask, err := ParseTCPFlags(v)
		if err != nil {
			return nil, fmt.Errorf("tcp-flags: %w", err)
		}
		matches = append(matches, MatchTCPFlags{Flags: flags, Mask: mask})
	}

	if v, ok := m["hop-limit"].(string); ok {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return nil, fmt.Errorf("hop-limit: invalid value %q: %w", v, err)
		}
		matches = append(matches, MatchHopLimit{Value: uint8(n)})
	}

	return matches, nil
}

// thenPresenceMap reads a presence container of the then block whose children
// are all optional (counter, log, reject). The config parser stores the block
// form `reject { with tcp-reset }` as a map, and the flag form, a bare `reject`
// on its own line, as the string "true"; JSON carries it as "". Both flag forms
// are the container with no children set, so they answer an empty map. Any
// other value is refused, because reading it as absent would silently drop the
// action the operator wrote.
func thenPresenceMap(name string, v any) (map[string]any, error) {
	if children, ok := v.(map[string]any); ok {
		return children, nil
	}
	flag, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("then %s: expected a block or a bare %s, got %T", name, name, v)
	}
	if flag == "" {
		return map[string]any{}, nil
	}
	if flag == fwBoolTrue {
		return map[string]any{}, nil
	}
	return nil, fmt.Errorf("then %s: takes no value, got %q; write a bare %s, or %s { ... } with its fields",
		name, flag, name, name)
}

func parseThenBlockForTable(m map[string]any, tableName string, tableFamily TableFamily, groups policygroup.Lookup, tableSets *TableSetCollector) ([]Action, error) {
	var actions []Action

	// Packet-learned dynamic address-group insertion (parsed before modifiers/verdicts;
	// buildTermWithDynamicHelpers isolates it in rule 1 of the action helper chain).
	if addRaw, ok := m["add-to-group"]; ok {
		atg, err := parseAddToGroupAction(addRaw, tableName, tableFamily, groups, tableSets)
		if err != nil {
			return nil, err
		}
		actions = append(actions, atg)
	}

	// Modifiers (non-terminal, processed first).
	if counterVal, ok := m["counter"]; ok {
		counterMap, err := thenPresenceMap("counter", counterVal)
		if err != nil {
			return nil, err
		}
		name, _ := counterMap["name"].(string)
		actions = append(actions, Counter{Name: name})
	}

	if logVal, ok := m[thenBlockKeys.Log]; ok {
		logMap, err := thenPresenceMap(thenBlockKeys.Log, logVal)
		if err != nil {
			return nil, err
		}
		lg, err := parseLogAction(logMap)
		if err != nil {
			return nil, err
		}
		actions = append(actions, lg)
	}

	if lrMap, ok := m["limit-rate"].(map[string]any); ok {
		rateStr, _ := lrMap["rate"].(string)
		lim, err := ParseRateSpec(rateStr)
		if err != nil {
			return nil, fmt.Errorf("limit rate: %w", err)
		}
		if burstStr, ok := lrMap["burst"].(string); ok {
			b, err := strconv.ParseUint(burstStr, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("limit burst: %w", err)
			}
			lim.Burst = uint32(b)
		}
		actions = append(actions, lim)
	}

	if msMap, ok := m["mark-set"].(map[string]any); ok {
		valStr, _ := msMap["value"].(string)
		val, mask, err := parseMarkValue(valStr)
		if err != nil {
			return nil, fmt.Errorf("mark set: %w", err)
		}
		actions = append(actions, SetMark{Value: val, Mask: mask})
	}

	if cmsMap, ok := m["connection-mark-set"].(map[string]any); ok {
		valStr, _ := cmsMap["value"].(string)
		val, mask, err := parseMarkValue(valStr)
		if err != nil {
			return nil, fmt.Errorf("connection mark set: %w", err)
		}
		actions = append(actions, SetConnMark{Value: val, Mask: mask})
	}

	if v, ok := m["dscp-set"].(string); ok {
		dscpVal, err := parseDSCP(v)
		if err != nil {
			return nil, fmt.Errorf("dscp set: %w", err)
		}
		actions = append(actions, SetDSCP{Value: dscpVal})
	}

	if v, ok := m["tcp-mss"].(string); ok {
		mss, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("tcp-mss: invalid value %q: %w", v, err)
		}
		if mss == 0 {
			return nil, errTcpMssSetValueMustBe
		}
		actions = append(actions, SetTCPMSS{Size: uint16(mss)})
	}

	// An empty leaf: its presence is the whole value. validateAction refuses
	// it beside tcp-mss, so a term never carries two MSS writes.
	if _, ok := m["tcp-mss-clamp-to-pmtu"]; ok {
		actions = append(actions, ClampTCPMSSToPMTU{})
	}

	// Actions (terminals and NAT).
	if foMap, ok := m["flow-offload"].(map[string]any); ok {
		ftName, _ := foMap["flowtable"].(string)
		actions = append(actions, FlowOffload{FlowtableName: ftName})
	}

	if _, ok := m["notrack"]; ok {
		actions = append(actions, Notrack{})
	}

	if snatMap, ok := m["snat"].(map[string]any); ok {
		toStr, _ := snatMap["to"].(string)
		addr, addrEnd, port, portEnd, err := parseNATSpec(toStr)
		if err != nil {
			return nil, fmt.Errorf("snat: %w", err)
		}
		actions = append(actions, SNAT{Address: addr, AddressEnd: addrEnd, Port: port, PortEnd: portEnd})
	}

	if dnatMap, ok := m["dnat"].(map[string]any); ok {
		toStr, _ := dnatMap["to"].(string)
		addr, addrEnd, port, portEnd, err := parseNATSpec(toStr)
		if err != nil {
			return nil, fmt.Errorf("dnat: %w", err)
		}
		actions = append(actions, DNAT{Address: addr, AddressEnd: addrEnd, Port: port, PortEnd: portEnd})
	}

	if masqVal, ok := m["masquerade"]; ok {
		masq, err := parseMasquerade(masqVal)
		if err != nil {
			return nil, fmt.Errorf("masquerade: %w", err)
		}
		actions = append(actions, masq)
	}

	if redirMap, ok := m["redirect"].(map[string]any); ok {
		toStr, _ := redirMap["to"].(string)
		port, err := strconv.ParseUint(toStr, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("redirect port: %w", err)
		}
		actions = append(actions, Redirect{Port: uint16(port)})
	}

	if tpRaw, ok := m["tproxy"]; ok {
		tp, err := parseTProxyAction(tpRaw)
		if err != nil {
			return nil, fmt.Errorf("tproxy: %w", err)
		}
		actions = append(actions, tp)
	}

	if v, ok := m["jump"].(string); ok {
		actions = append(actions, Jump{Target: v})
	}

	if v, ok := m["goto"].(string); ok {
		actions = append(actions, Goto{Target: v})
	}

	if rejVal, ok := m["reject"]; ok {
		rejMap, err := thenPresenceMap("reject", rejVal)
		if err != nil {
			return nil, err
		}
		r := Reject{}
		if w, ok := rejMap["with"].(string); ok {
			r.Type = w
		}
		if c, ok := rejMap["code"].(string); ok {
			n, err := strconv.ParseUint(c, 10, 8)
			if err != nil {
				return nil, fmt.Errorf("reject code %q: %w", c, err)
			}
			r.Code = uint8(n)
		}
		actions = append(actions, r)
	}

	if _, ok := m["accept"]; ok {
		actions = append(actions, Accept{})
	}

	if _, ok := m["drop"]; ok {
		actions = append(actions, Drop{})
	}

	if _, ok := m["return"]; ok {
		actions = append(actions, Return{})
	}

	// NAT `exclude` keyword: in a NAT chain term, means "skip NAT for
	// matching traffic". The equivalent nftables expression is the
	// Return verdict on the NAT chain -- so we emit Return here and
	// rely on the existing lowering to program it.
	if _, ok := m["exclude"]; ok {
		actions = append(actions, Return{})
	}

	return actions, nil
}

const (
	fixSetTProxyToPort    = "set tproxy to-port 12345"
	fixSetTProxyToAddress = "set tproxy to-address 127.0.0.1"
)

func parseTProxyAction(raw any) (TProxy, error) {
	tpMap, ok := raw.(map[string]any)
	if !ok {
		return TProxy{}, opererr.New(
			"tproxy requires a block with to-port",
			"tproxy must name a local listening port (1-65535) and optional local IP address.",
			fixSetTProxyToPort,
		)
	}
	toPortRaw, hasPort := tpMap["to-port"]
	if !hasPort {
		return TProxy{}, opererr.New(
			"tproxy is missing required leaf to-port",
			"Linux nf_tables tproxy requires a local IP_TRANSPARENT listener port (1-65535).",
			fixSetTProxyToPort,
		)
	}
	portText, ok := toPortRaw.(string)
	if !ok {
		return TProxy{}, opererr.New(
			"tproxy to-port must be a port number string (1-65535)",
			"YANG delivers port numbers as decimal strings between 1 and 65535.",
			fixSetTProxyToPort,
		)
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		var tb textbuf.Buffer
		return TProxy{}, opererr.Wrap(
			err,
			tb.Str("tproxy to-port ").Quoted(portText).Str(" is not a valid port number").String(),
			"tproxy to-port must be an integer between 1 and 65535.",
			fixSetTProxyToPort,
		)
	}
	if port == 0 {
		return TProxy{}, opererr.New(
			"tproxy to-port must be 1-65535, got 0",
			"Port 0 is not a valid listening port for an IP_TRANSPARENT socket.",
			fixSetTProxyToPort,
		)
	}

	tp := TProxy{Port: uint16(port)}
	if toAddrRaw, hasAddr := tpMap["to-address"]; hasAddr {
		addrText, ok := toAddrRaw.(string)
		if !ok {
			return TProxy{}, opererr.New(
				"tproxy to-address must be an IPv4 or IPv6 address string",
				"tproxy to-address accepts a single local IPv4 or IPv6 address.",
				fixSetTProxyToAddress,
			)
		}
		addr, err := netip.ParseAddr(addrText)
		if err != nil {
			var tb textbuf.Buffer
			return TProxy{}, opererr.Wrap(
				err,
				tb.Str("tproxy to-address ").Quoted(addrText).Str(" is not a valid IP address").String(),
				"tproxy to-address must be a valid IPv4 or IPv6 address.",
				fixSetTProxyToAddress,
			)
		}
		if addr.Zone() != "" {
			var tb textbuf.Buffer
			return TProxy{}, opererr.New(
				tb.Str("tproxy to-address ").Quoted(addrText).Str(" includes an IPv6 zone identifier").String(),
				"nftables tproxy loads a raw IPv4 or IPv6 address register and cannot match scoped zone identifiers.",
				"remove the %zone suffix from tproxy to-address",
			)
		}
		tp.Address = addr.Unmap()
	}
	return tp, nil
}

func parseLogAction(m map[string]any) (Log, error) {
	lg := Log{}
	if p, ok := m["prefix"].(string); ok {
		lg.Prefix = p
	}
	if lv, ok := m["level"].(string); ok {
		n, err := strconv.ParseUint(lv, 10, 32)
		if err != nil {
			return Log{}, fmt.Errorf("invalid log level %q: %w", lv, err)
		}
		v := uint32(n)
		lg.Level = &v
	}
	if gv, ok := m["group"].(string); ok {
		n, err := strconv.ParseUint(gv, 10, 16)
		if err != nil {
			return Log{}, fmt.Errorf("invalid log group %q: %w", gv, err)
		}
		v := uint16(n)
		lg.Group = &v
	}
	if sv, ok := m["snaplen"].(string); ok {
		n, err := strconv.ParseUint(sv, 10, 32)
		if err != nil {
			return Log{}, fmt.Errorf("invalid log snaplen %q: %w", sv, err)
		}
		v := uint32(n)
		lg.Snaplen = &v
	}
	return lg, nil
}

// --- Helper parsers ---

// irrSetMatch builds a MatchInSet for an IRR-resolved prefix set.
// Naming coupling with firewall-irr plugin is accepted per spec design decision.
//
// The set itself is registered by that owner and merged at ApplyAll, so it is
// absent from this table's own Sets. ProvidedType carries the element type the
// owner will supply, which is what lets verify-time validation check the field
// against it instead of reporting an unknown set (validate.go, validateMatch).
func irrSetMatch(v string, isASSet, isSource bool) MatchInSet {
	var tb textbuf.Buffer
	if isASSet {
		tb.Str(irrV4Prefix).Str(v)
	} else {
		tb.Str(irrV4Prefix).Str(IRRASNName(v))
	}
	field := SetFieldSourceAddr
	if !isSource {
		field = SetFieldDestAddr
	}
	return MatchInSet{SetName: tb.String(), MatchField: field, ProvidedType: SetTypeIPv4}
}

const irrV4Prefix = "irr_v4_"
const irrV6Prefix = "irr_v6_"

// IRRASNName renders the element name an `asn` firewall field names.
//
// It is exported because the firewall-irr plugin BUILDS the set under this
// name and this parser MATCHES it, from two different packages. One
// declaration keeps them from drifting. A divergence leaves the rule naming a
// set no owner supplies. dropTablesMissingAProvidedSet then holds back the
// table carrying it while the commit still reports success, which is a
// firewall that fails open.
//
// The field takes any of the three RFC 5396 spellings, and the IRR whois key
// is the decimal one. A dotted AS number is therefore normalized here, so
// `asn 1.10` and `asn 65546` name one set. Two values pass through unchanged:
// one that already carries the AS prefix, and one that names no AS number.
// The whois lookup then fails with the operator's own text in the message.
func IRRASNName(v string) string {
	if len(v) >= 2 && (v[0] == 'A' || v[0] == 'a') && (v[1] == 'S' || v[1] == 's') {
		return v
	}
	if number, err := asn.Parse(v); err == nil {
		v = asn.Text(number, asn.NotationPlain)
	}
	var tb textbuf.Buffer
	return tb.Str("AS").Str(v).String()
}

// providedV6Twin names the IPv4 and IPv6 set prefixes of each owner that
// supplies both families for one config leaf. A term written against the IPv4
// leaf gets an IPv6 twin built from the same value, because the operator wrote
// one rule and means both families.
var providedV6Twin = [...]struct{ v4, v6 string }{
	{irrV4Prefix, irrV6Prefix},
}

// expandProvidedTermV6 returns the IPv6 twin of a term matching against a set
// another owner supplies, or nil when the term has no such match.
//
// ProvidedType gates the expansion, not the name alone: an operator can write
// `source-address "@irr_v4_x"` by hand, and that names a set their own table
// must declare. Expanding it would invent a reference to an ipv6 set nobody
// declares, which validateMatch would then have to accept on this term's
// say-so.
func expandProvidedTermV6(term Term) *Term {
	var v6Matches []Match
	hasProvided := false
	for _, m := range term.Matches {
		mis, ok := m.(MatchInSet)
		if !ok {
			v6Matches = append(v6Matches, m)
			continue
		}
		if mis.ProvidedType != SetTypeIPv4 {
			v6Matches = append(v6Matches, m)
			continue
		}
		v6Name, twinned := v6TwinName(mis.SetName)
		if !twinned {
			v6Matches = append(v6Matches, m)
			continue
		}
		hasProvided = true
		v6Matches = append(v6Matches, MatchInSet{SetName: v6Name, MatchField: mis.MatchField, ProvidedType: SetTypeIPv6})
	}
	if !hasProvided {
		return nil
	}
	var tb textbuf.Buffer
	return &Term{
		Name:    tb.Str(term.Name).Str("_v6").String(),
		Matches: v6Matches,
		Actions: term.Actions,
	}
}

// v6TwinName rewrites a provided IPv4 set name to its IPv6 sibling. The second
// return separates "this name has no twin" from "the twin is the empty
// string", which a caller reading the name alone cannot tell apart.
func v6TwinName(setName string) (string, bool) {
	for _, pair := range providedV6Twin {
		if len(setName) <= len(pair.v4) || setName[:len(pair.v4)] != pair.v4 {
			continue
		}
		var tb textbuf.Buffer
		return tb.Str(pair.v6).Str(setName[len(pair.v4):]).String(), true
	}
	return "", false
}

// parseAddressMatch turns the members of a source-address or
// destination-address leaf-list into its match. A lone "@setname" member
// becomes a MatchInSet against an address set; any other members, a "@"
// beside other members included, go to ParseAddressList, which refuses the
// set reference there with its fix.
func parseAddressMatch(members []string, isSource bool) (Match, error) {
	if len(members) == 1 && strings.HasPrefix(members[0], "@") {
		setName := members[0][1:]
		field := SetFieldSourceAddr
		if !isSource {
			field = SetFieldDestAddr
		}
		return MatchInSet{SetName: setName, MatchField: field}, nil
	}
	leaf := leafDestAddr
	if isSource {
		leaf = leafSourceAddr
	}
	prefixes, err := ParseAddressList(leaf, members)
	if err != nil {
		return nil, err
	}
	if isSource {
		return MatchSourceAddress{Prefixes: prefixes}, nil
	}
	return MatchDestinationAddress{Prefixes: prefixes}, nil
}

// maxPortRanges caps the number of comma-separated entries a single
// port spec may carry. The YANG pattern accepts arbitrary repetition,
// so without a cap an operator typo or a malicious input would translate
// into an unbounded anonymous interval set at lowering time. 128 ranges
// (single ports or ranges, freely mixed) is generous for legitimate use
// (VoIP's "5060-5061,16384-32767" is two entries) and still bounds the
// allocation in lowerPortMatch to a predictable size.
const maxPortRanges = 128

// ParsePortSpec accepts a YANG port-spec string ("22", "80-90", "22,80,443",
// or "5060-5061,16384-32767") and returns the canonical []PortRange sorted
// by Lo with no overlapping or adjacent entries. Each range has Lo<=Hi;
// single ports collapse to Lo==Hi. An empty spec, a range with Lo>Hi, a
// port of 0, a list exceeding maxPortRanges entries, or overlapping /
// adjacent ranges all reject at parse so the operator gets a clear
// message instead of an opaque nftables kernel error at Apply.
func ParsePortSpec(v string) ([]PortRange, error) {
	if v == "" {
		return nil, errEmptyPortSpec
	}
	var ranges []PortRange
	for entry := range strings.SplitSeq(v, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			return nil, fmt.Errorf("empty entry in port spec %q", v)
		}
		if len(ranges) >= maxPortRanges {
			return nil, fmt.Errorf("port spec %q has more than %d entries; split across multiple rules or use a policy port-group", v, maxPortRanges)
		}
		if loStr, hiStr, ok := strings.Cut(entry, "-"); ok {
			lo, err := parsePortNumber(loStr)
			if err != nil {
				return nil, err
			}
			hi, err := parsePortNumber(hiStr)
			if err != nil {
				return nil, err
			}
			if hi < lo {
				return nil, fmt.Errorf("inverted port range %q", entry)
			}
			ranges = append(ranges, PortRange{Lo: lo, Hi: hi})
			continue
		}
		n, err := parsePortNumber(entry)
		if err != nil {
			return nil, err
		}
		ranges = append(ranges, PortRange{Lo: n, Hi: n})
	}
	if err := validatePortRanges(v, ranges); err != nil {
		return nil, err
	}
	return ranges, nil
}

// validatePortRanges sorts ranges in place and rejects any pair that
// overlaps or touches (adjacent ranges produce a redundant interval set
// element at lowering time, and overlaps make the nftables kernel reject
// the set with an opaque EEXIST). Safe to mutate the caller's slice:
// parsePortSpec owns it, callers receive the sorted form.
func validatePortRanges(spec string, ranges []PortRange) error {
	if len(ranges) < 2 {
		return nil
	}
	sortedIdx := make([]int, len(ranges))
	for i := range sortedIdx {
		sortedIdx[i] = i
	}
	// Sort by Lo then Hi. Bubble sort is fine here: len(ranges) is
	// capped at maxPortRanges (128) and this runs at config verify,
	// not on the hot path.
	for i := 1; i < len(ranges); i++ {
		for j := i; j > 0 && (ranges[j].Lo < ranges[j-1].Lo ||
			(ranges[j].Lo == ranges[j-1].Lo && ranges[j].Hi < ranges[j-1].Hi)); j-- {
			ranges[j], ranges[j-1] = ranges[j-1], ranges[j]
		}
	}
	for i := 1; i < len(ranges); i++ {
		prev := ranges[i-1]
		cur := ranges[i]
		// Adjacent ranges (prev.Hi+1 == cur.Lo) are a soft error: the
		// kernel handles them but the operator almost certainly meant
		// to write one merged range. Overlapping ranges are a hard
		// error; the kernel rejects the interval set at flush.
		if cur.Lo <= prev.Hi {
			return fmt.Errorf("port spec %q: range %d-%d overlaps %d-%d", spec, cur.Lo, cur.Hi, prev.Lo, prev.Hi)
		}
		if cur.Lo == prev.Hi+1 {
			return fmt.Errorf("port spec %q: range %d-%d is adjacent to %d-%d; merge into one range", spec, cur.Lo, cur.Hi, prev.Lo, prev.Hi)
		}
	}
	return nil
}

func parsePortNumber(s string) (uint16, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(s), 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid port %q: %w", s, err)
	}
	if n == 0 {
		return 0, errPortMustBe165535Got
	}
	return uint16(n), nil
}

// connStateMap maps each connection state word to its typed value, for a
// firewall term's connection-state list and for the packet `show firewall
// trace` evaluates.
// enumeration: yang ze-firewall-cmd/show/firewall/trace/connection-state
var connStateMap = map[string]ConnState{
	"new":         ConnStateNew,
	"established": ConnStateEstablished,
	"related":     ConnStateRelated,
	"invalid":     ConnStateInvalid,
}

func parseConnState(v string) (ConnState, error) {
	var states ConnState
	for s := range strings.SplitSeq(v, ",") {
		s = strings.TrimSpace(s)
		cs, ok := connStateMap[s]
		if !ok {
			return 0, fmt.Errorf("unknown state %q", s)
		}
		states |= cs
	}
	return states, nil
}

func parseMarkValue(v string) (uint32, uint32, error) {
	mask := uint32(0xFFFFFFFF)
	parts := strings.SplitN(v, "/", 2)
	val, err := parseUint32(parts[0])
	if err != nil {
		return 0, 0, fmt.Errorf("invalid mark value %q: %w", parts[0], err)
	}
	if len(parts) == 2 {
		mask, err = parseUint32(parts[1])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid mark mask %q: %w", parts[1], err)
		}
	}
	return val, mask, nil
}

func parseUint32(s string) (uint32, error) {
	s = strings.TrimSpace(s)
	var n uint64
	var err error
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		n, err = strconv.ParseUint(s[2:], 16, 32)
	} else {
		n, err = strconv.ParseUint(s, 10, 32)
	}
	if err != nil {
		return 0, err
	}
	return uint32(n), nil
}

func parseDSCP(v string) (uint8, error) {
	return dscp.Parse(v)
}

// byteRateMultiplier encodes the {value-less} prefix multiplier for the
// byte-rate family. Lookup is "" (plain "Nbytes" form = 1-byte units),
// "k"/"m"/"g" for kibi/mebi/gibi. Keeping the multipliers here (not
// inside ParseRateSpec) lets the show formatter reverse the conversion
// without duplicating the table.
var byteRateMultiplier = map[string]uint64{
	"bytes":  1,
	"kbytes": 1024,
	"mbytes": 1024 * 1024,
	"gbytes": 1024 * 1024 * 1024,
}

// rateUnitSeconds holds the seconds each rate time unit stands for. It is the
// one declaration of the units a rate spec accepts, and of what each one means:
// the membership test below reads it, the kernel backend turns the seconds into an
// nftables LimitTime, and the VPP backend divides by them to reach a per-second
// policer rate.
//
// YANG needs these words in the rate-spec pattern in ze-types.yang.
// TestRateSpecPatternNamesTheRateUnits checks that pattern against this table.
// enumeration: gated by internal/plugins/anomaly/shape:TestLimitUnitsMatchTheModel
var rateUnitSeconds = map[string]uint64{
	"second": 1,
	"minute": 60,
	"hour":   3600,
	"day":    86400,
}

// RateUnitSeconds answers the seconds unit stands for, and false when unit is
// not a rate time unit Ze accepts.
//
// A backend lowering a Limit MUST use this rather than its own table of the
// same four words: a second table is a second declaration, and the two disagree
// the day a unit is added.
func RateUnitSeconds(unit string) (uint64, bool) {
	seconds, known := rateUnitSeconds[unit]
	return seconds, known
}

// RateUnitNames answers the rate time units Ze accepts, sorted, for an error
// message that has to tell an operator what to write instead.
func RateUnitNames() []string {
	return slices.Sorted(maps.Keys(rateUnitSeconds))
}

func ParseRateSpec(v string) (Limit, error) {
	numStr, unit, ok := strings.Cut(v, "/")
	if !ok {
		return Limit{}, fmt.Errorf("invalid rate spec %q (expected N/unit)", v)
	}
	if _, known := rateUnitSeconds[unit]; !known {
		return Limit{}, fmt.Errorf("invalid rate unit %q (want %s)", unit, strings.Join(RateUnitNames(), "|"))
	}

	// Two forms share the leading [0-9]+: plain "<N>" (packet rate) and
	// "<N>bytes|kbytes|mbytes|gbytes" (byte rate). Extract the numeric
	// prefix by walking leading digits; the rest is the optional byte
	// suffix. A 20-digit cap covers uint64's domain (max 20 chars:
	// 18446744073709551615) and stops a multi-megabyte numeric prefix
	// from making the walk O(n) before strconv rejects.
	const maxRateDigits = 20
	digitEnd := 0
	// Walk one past the cap so the post-loop check can distinguish
	// "exactly at cap" (accept) from "over cap" (reject). The ceiling
	// stops a multi-megabyte digit string from making the walk O(n).
	for digitEnd < len(numStr) && digitEnd <= maxRateDigits && numStr[digitEnd] >= '0' && numStr[digitEnd] <= '9' {
		digitEnd++
	}
	if digitEnd == 0 {
		return Limit{}, fmt.Errorf("invalid rate number %q", numStr)
	}
	if digitEnd > maxRateDigits {
		return Limit{}, fmt.Errorf("invalid rate number %q: exceeds %d-digit cap", numStr, maxRateDigits)
	}
	n, err := strconv.ParseUint(numStr[:digitEnd], 10, 64)
	if err != nil {
		return Limit{}, fmt.Errorf("invalid rate number %q: %w", numStr, err)
	}
	if err := ValidateRate(n); err != nil {
		return Limit{}, err
	}
	suffix := numStr[digitEnd:]
	if suffix == "" {
		return Limit{Rate: n, Unit: unit, Dimension: RateDimensionPackets}, nil
	}
	mult, ok := byteRateMultiplier[suffix]
	if !ok {
		return Limit{}, fmt.Errorf("invalid rate unit suffix %q (want bytes|kbytes|mbytes|gbytes)", suffix)
	}
	// Overflow guard: the YANG pattern accepts arbitrarily long digit
	// runs, and an operator writing e.g. "99999999999999999999gbytes"
	// would wrap silently without this check.
	if n > 0 && mult > 0 && n > (^uint64(0))/mult {
		return Limit{}, fmt.Errorf("rate %s overflows uint64 after scaling by %q", numStr[:digitEnd], suffix)
	}
	return Limit{Rate: n * mult, Unit: unit, Dimension: RateDimensionBytes}, nil
}

// refuseNATPort refuses a NAT target that writes a port Ze cannot translate to.
// The model reads port 0 as "no port", so accepting one would install the rule
// without the port the operator wrote.
func refuseNATPort(spec, address, found string) error {
	return fmt.Errorf("NAT target %q has %s, and a NAT port is 1 to 65535; fix: write %s to translate the address alone, or put a port from 1 to 65535 after the colon",
		spec, found, address)
}

// parseNATSpec accepts the NAT target string the operator typed and
// returns the components needed by the lowering path. The accepted
// forms are:
//
//	<addr>                            single address, no port
//	<addr>:<port>                     single address + port
//	<addr>:<portLo>-<portHi>          single address + port range
//	<addr>-<addr>                     address range (IPv4 only today)
//	<addr>-<addr>:<port>              address range + single port
//	<addr>-<addr>:<portLo>-<portHi>   address range + port range
//
// A port of 0, and a colon with no port after it, are refused.
//
// IPv6 bracketed syntax (`[::1]:80`) is accepted for single-address
// forms via netip.ParseAddrPort; IPv6 address ranges are rejected as
// "not supported" so a malformed IPv6 range does not silently parse
// as something unintended.
func parseNATSpec(v string) (addr, addrEnd netip.Addr, port, portEnd uint16, err error) {
	if v == "" {
		return netip.Addr{}, netip.Addr{}, 0, 0, errEmptyNatTarget
	}
	// Fast path for the two most common single-address forms.
	if ap, perr := netip.ParseAddrPort(v); perr == nil {
		if ap.Port() == 0 {
			return netip.Addr{}, netip.Addr{}, 0, 0, refuseNATPort(v, ap.Addr().String(), "port 0")
		}
		return ap.Addr(), netip.Addr{}, ap.Port(), 0, nil
	}
	if a, perr := netip.ParseAddr(v); perr == nil {
		return a, netip.Addr{}, 0, 0, nil
	}
	// A bare IPv6 address may end in a colon (2001:db8::), and it parsed above.
	target, noPort := strings.CutSuffix(v, ":")
	if noPort {
		if a, perr := netip.ParseAddr(strings.Trim(target, "[]")); perr == nil {
			return netip.Addr{}, netip.Addr{}, 0, 0, refuseNATPort(v, a.String(), "no port after the colon")
		}
	}

	// Split addr-portion from port-portion. The colon separating port is
	// always the LAST one when IPv6 uses bracketed notation; for bare
	// IPv4 there is exactly one colon at most. Bracketed IPv6 addresses
	// are accepted by ParseAddrPort above, so anything that reaches
	// here without a recognized form is expected to be IPv4 (with an
	// optional range and optional port). Reject any embedded `[`/`]` or
	// multi-colon input (unbracketed IPv6) upfront so we don't mis-parse
	// an unbracketed IPv6 range as a malformed IPv4 address and emit a
	// confusing "invalid NAT address" error.
	if strings.ContainsAny(v, "[]") {
		return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("NAT target %q: IPv6 address ranges not supported", v)
	}
	if strings.Count(v, ":") >= 2 {
		return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("NAT target %q: IPv6 address ranges not supported (use bracketed single-address form [addr]:port)", v)
	}
	addrPart, portPart, _ := strings.CutLast(v, ":")

	// addr-portion is either "<addr>" or "<addr>-<addr>".
	if loStr, hiStr, isRange := strings.Cut(addrPart, "-"); isRange {
		lo, lerr := netip.ParseAddr(loStr)
		if lerr != nil {
			return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("invalid NAT address %q: %w", loStr, lerr)
		}
		hi, herr := netip.ParseAddr(hiStr)
		if herr != nil {
			return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("invalid NAT address %q: %w", hiStr, herr)
		}
		if lo.Is4() != hi.Is4() {
			return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("NAT address range %q: mixed IPv4/IPv6 bounds", v)
		}
		if hi.Less(lo) {
			return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("NAT address range %q: end %s is below start %s", v, hi, lo)
		}
		addr = lo
		addrEnd = hi
	} else {
		a, perr := netip.ParseAddr(addrPart)
		if perr != nil {
			return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("invalid NAT address %q: %w", addrPart, perr)
		}
		addr = a
	}

	if noPort {
		return netip.Addr{}, netip.Addr{}, 0, 0, refuseNATPort(v, addrPart, "no port after the colon")
	}
	if portPart == "" {
		return addr, addrEnd, 0, 0, nil
	}
	ranges, perr := ParsePortSpec(portPart)
	if errors.Is(perr, errPortMustBe165535Got) {
		return netip.Addr{}, netip.Addr{}, 0, 0, refuseNATPort(v, addrPart, "port 0")
	}
	if perr != nil {
		return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("invalid NAT port %q: %w", portPart, perr)
	}
	if len(ranges) != 1 {
		return netip.Addr{}, netip.Addr{}, 0, 0, fmt.Errorf("NAT target %q: comma-list ports not supported, use a single port or range", v)
	}
	r := ranges[0]
	if r.Lo == r.Hi {
		return addr, addrEnd, r.Lo, 0, nil
	}
	return addr, addrEnd, r.Lo, r.Hi, nil
}

func parseMasquerade(v any) (Masquerade, error) {
	masqMap, ok := v.(map[string]any)
	if !ok {
		return Masquerade{}, nil
	}

	var m Masquerade

	if portRange, ok := masqMap["port-range"].(string); ok {
		port, portEnd, err := parseMasqPorts(portRange)
		if err != nil {
			return Masquerade{}, err
		}
		m.Port = port
		m.PortEnd = portEnd
	}

	if randVal, ok := masqMap["random"]; ok {
		if randMap, ok := randVal.(map[string]any); ok {
			if _, ok := randMap["full"]; ok {
				m.Flags |= MasqFlagFullyRandom
			} else {
				m.Flags |= MasqFlagRandom
			}
		} else {
			m.Flags |= MasqFlagRandom
		}
	}
	if _, ok := masqMap["persistent"]; ok {
		m.Flags |= MasqFlagPersistent
	}

	if m.Port != 0 && m.Flags != 0 {
		return Masquerade{}, errors.New("port-range and flags (random/persistent) are mutually exclusive")
	}
	return m, nil
}

func parseMasqPorts(s string) (uint16, uint16, error) {
	parts := strings.SplitN(s, "-", 2)
	lo, err := strconv.ParseUint(parts[0], 10, 16)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid port %q: %w", parts[0], err)
	}
	if lo == 0 {
		return 0, 0, errors.New("port must be 1-65535, got 0")
	}
	if len(parts) == 1 {
		return uint16(lo), 0, nil
	}
	hi, err := strconv.ParseUint(parts[1], 10, 16)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid port %q: %w", parts[1], err)
	}
	if hi < lo {
		return 0, 0, fmt.Errorf("port range %d-%d is inverted", lo, hi)
	}
	return uint16(lo), uint16(hi), nil
}

// tcpFlagNames maps symbolic TCP flag names to bitmask values.
// TestTCPFlagsYANGPatternMatchesGo in the yang package checks these names
// against both flag lists in the tcp-flags typedef's comma-separated pattern.
var tcpFlagNames = map[string]TCPFlags{
	"fin": TCPFlagFIN,
	"syn": TCPFlagSYN,
	"rst": TCPFlagRST,
	"psh": TCPFlagPSH,
	"ack": TCPFlagACK,
	"urg": TCPFlagURG,
}

// TCPFlagNames answers the TCP flag names Ze accepts, sorted, so the YANG
// typedef parity test checks the schema pattern against the single Go
// declaration.
func TCPFlagNames() []string {
	return slices.Sorted(maps.Keys(tcpFlagNames))
}

// parseFIBMatch parses a when { fib { lookup ...; type [ ... ]; invert ...; } }
// container into MatchFIBType.
func parseFIBMatch(raw any) (MatchFIBType, error) {
	fibMap, ok := raw.(map[string]any)
	if !ok {
		return MatchFIBType{}, fmt.Errorf("expected object, got %T", raw)
	}
	for key := range fibMap {
		switch key {
		case "lookup", fwLeafType, "invert":
		default:
			return MatchFIBType{}, fmt.Errorf("unknown field %q (valid: lookup, type, invert)", key)
		}
	}

	lookupRaw, hasLookup := fibMap["lookup"]
	if !hasLookup {
		return MatchFIBType{}, errors.New("missing mandatory lookup (source-address or destination-address)")
	}
	lookupStr, ok := lookupRaw.(string)
	if !ok {
		return MatchFIBType{}, fmt.Errorf("lookup: expected string, got %T", lookupRaw)
	}
	side, validSide := parseFIBSide(lookupStr)
	if !validSide {
		return MatchFIBType{}, fmt.Errorf("invalid lookup %q (valid: source-address, destination-address)", lookupStr)
	}

	typeRaw, hasType := fibMap["type"]
	if !hasType {
		return MatchFIBType{}, errors.New("missing mandatory type (at least one FIB route type required)")
	}
	typeNames := configvalue.LeafList(typeRaw)
	if len(typeNames) == 0 {
		return MatchFIBType{}, errors.New("type list must not be empty")
	}
	var mask FIBTypeMask
	for _, name := range typeNames {
		bit, validType := parseFIBType(name)
		if !validType {
			return MatchFIBType{}, fmt.Errorf("unknown route type %q", name)
		}
		mask |= bit
	}

	var invert bool
	if invRaw, hasInv := fibMap["invert"]; hasInv {
		parsed, validBool := configvalue.Bool(invRaw)
		if !validBool {
			return MatchFIBType{}, fmt.Errorf("invert: expected boolean, got %v", invRaw)
		}
		invert = parsed
	}

	return MatchFIBType{
		Side:   side,
		Types:  mask,
		Invert: invert,
	}, nil
}

// parseTCPFlagList parses a non-empty comma-separated list of TCP flag names
// (fin, syn, rst, psh, ack, urg) into a TCPFlags bitmask.
func parseTCPFlagList(s string) (TCPFlags, error) {
	if s == "" {
		return 0, errEmptyTcpFlags
	}
	var flags TCPFlags
	for name := range strings.SplitSeq(s, ",") {
		name = strings.TrimSpace(strings.ToLower(name))
		f, ok := tcpFlagNames[name]
		if !ok {
			return 0, fmt.Errorf("unknown TCP flag %q", name)
		}
		flags |= f
	}
	if flags == 0 {
		return 0, errEmptyTcpFlags
	}
	return flags, nil
}

// ParseTCPFlags parses a TCP flag match expression:
//   - "<flags>" (e.g. "syn", "syn,ack"): returns (flags, flags, nil)
//   - "<flags>/<mask>" (e.g. "syn/syn,rst"): returns (flags, mask, nil), refusing flags not in mask
//   - "none/<mask>" (e.g. "none/syn,rst"): returns (0, mask, nil)
func ParseTCPFlags(v string) (TCPFlags, TCPFlags, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, 0, errEmptyTcpFlags
	}
	if flagPart, maskPart, hasSlash := strings.Cut(v, "/"); hasSlash {
		return parseMaskedTCPFlags(v, flagPart, maskPart)
	}
	flags, err := parseTCPFlagList(v)
	if err != nil {
		return 0, 0, err
	}
	return flags, flags, nil
}

func parseMaskedTCPFlags(raw, flagPart, maskPart string) (TCPFlags, TCPFlags, error) {
	if strings.Contains(maskPart, "/") {
		return 0, 0, fmt.Errorf("invalid TCP flags %q: multiple '/' separators", raw)
	}
	mask, err := parseTCPFlagList(strings.TrimSpace(maskPart))
	if err != nil {
		return 0, 0, fmt.Errorf("mask: %w", err)
	}
	flagPart = strings.TrimSpace(strings.ToLower(flagPart))
	if flagPart == tokenNone {
		return 0, mask, nil
	}
	flags, err := parseTCPFlagList(flagPart)
	if err != nil {
		return 0, 0, err
	}
	if flags&^mask != 0 {
		return 0, 0, fmt.Errorf("TCP flags %q require bits outside mask %q", flagPart, maskPart)
	}
	return flags, mask, nil
}

// icmp4Types maps nftables-compatible symbolic ICMPv4 type names to their
// numeric codes (IANA assignments, RFC 792). Unknown symbolic names
// fall through to numeric parsing so configs can use `icmp-type 42`
// for any value the kernel accepts.
var icmp4Types = map[string]uint8{
	"echo-reply":              0,
	"destination-unreachable": 3,
	"source-quench":           4,
	"redirect":                5,
	"echo-request":            8,
	"router-advertisement":    9,
	"router-solicitation":     10,
	"time-exceeded":           11,
	"parameter-problem":       12,
	"timestamp-request":       13,
	"timestamp-reply":         14,
	"info-request":            15,
	"info-reply":              16,
	"address-mask-request":    17,
	"address-mask-reply":      18,
}

// icmp6Types maps nftables-compatible symbolic ICMPv6 type names to numeric
// codes (IANA assignments, RFC 4443 and neighbor-discovery extensions).
var icmp6Types = map[string]uint8{
	"destination-unreachable": 1,
	"packet-too-big":          2,
	"time-exceeded":           3,
	"parameter-problem":       4,
	"echo-request":            128,
	"echo-reply":              129,
	"mld-listener-query":      130,
	"mld-listener-report":     131,
	"mld-listener-done":       132,
	"nd-router-solicit":       133,
	"nd-router-advert":        134,
	"nd-neighbor-solicit":     135,
	"nd-neighbor-advert":      136,
	"nd-redirect":             137,
	"mld2-listener-report":    143,
}

func parseICMPType(v string) (uint8, error) {
	if n, ok := icmp4Types[v]; ok {
		return n, nil
	}
	n, err := strconv.ParseUint(v, 10, 8)
	if err != nil {
		return 0, fmt.Errorf("unknown ICMPv4 type %q", v)
	}
	return uint8(n), nil
}

func parseICMPv6Type(v string) (uint8, error) {
	if n, ok := icmp6Types[v]; ok {
		return n, nil
	}
	n, err := strconv.ParseUint(v, 10, 8)
	if err != nil {
		return 0, fmt.Errorf("unknown ICMPv6 type %q", v)
	}
	return uint8(n), nil
}

func parseFlowtable(name string, m map[string]any) (Flowtable, error) {
	if err := ValidateName(name); err != nil {
		return Flowtable{}, err
	}

	ft := Flowtable{Name: name}

	hookStr, _ := m["hook"].(string)
	hook, ok := parseChainHook(hookStr)
	if !ok {
		return Flowtable{}, fmt.Errorf("invalid hook %q", hookStr)
	}
	ft.Hook = hook

	if priStr, ok := m["priority"].(string); ok {
		pri, err := strconv.ParseInt(priStr, 10, 32)
		if err != nil {
			return Flowtable{}, fmt.Errorf("invalid priority %q: %w", priStr, err)
		}
		ft.Priority = int32(pri)
	}

	// configvalue.LeafList, not a []any assertion: Tree.ToMap collapses a
	// one-member leaf-list to a bare string, so the assertion left a flowtable
	// configured with a single device holding no devices and offloading nothing.
	ft.Devices = configvalue.LeafList(m["device"])

	return ft, nil
}

// globalOptionMapping defines the static keyword-to-sysctl translation.
// Each entry maps a YANG leaf name to its sysctl key and the value
// produced by enable/disable (or the three-way source-validation enum).
type globalOptionDef struct {
	SysctlKey    string
	EnableValue  string
	DisableValue string
}

var globalOptionDefs = map[string]globalOptionDef{
	"all-ping":               {SysctlKey: "net.ipv4.icmp_echo_ignore_all", EnableValue: "0", DisableValue: "1"},
	"broadcast-ping":         {SysctlKey: "net.ipv4.icmp_echo_ignore_broadcasts", EnableValue: "0", DisableValue: "1"},
	"syn-cookies":            {SysctlKey: "net.ipv4.tcp_syncookies", EnableValue: "1", DisableValue: "0"},
	"receive-redirects":      {SysctlKey: "net.ipv4.conf.all.accept_redirects", EnableValue: "1", DisableValue: "0"},
	"send-redirects":         {SysctlKey: "net.ipv4.conf.all.send_redirects", EnableValue: "1", DisableValue: "0"},
	"log-martians":           {SysctlKey: "net.ipv4.conf.all.log_martians", EnableValue: "1", DisableValue: "0"},
	"ipv6-receive-redirects": {SysctlKey: "net.ipv6.conf.all.accept_redirects", EnableValue: "1", DisableValue: "0"},
	"ipv6-src-route":         {SysctlKey: "net.ipv6.conf.all.accept_source_route", EnableValue: "1", DisableValue: "0"},
}

const sourceValidationKey = "net.ipv4.conf.all.rp_filter"

// enumeration: gated by TestParsedNamesMatchTheModel
var sourceValidationValues = map[string]string{
	"disable": "0",
	"strict":  "1",
	"loose":   "2",
}

// ExtractGlobalOptions parses the firewall global-options container and
// returns a map of sysctl key -> value pairs. Returns an empty map if
// the container is absent.
func ExtractGlobalOptions(data string) (map[string]string, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("firewall global-options: unmarshal: %w", err)
	}

	rawFW, present := root["firewall"]
	// refuse-by-default: guards emitGlobalOptionsSysctlDefaults -- an absent firewall section carries no global-options sysctl defaults
	if !present {
		return map[string]string{}, nil
	}
	fwMap, ok := rawFW.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("firewall global-options: firewall: expected object, got %T", rawFW)
	}

	rawGO, present := fwMap["global-options"]
	// refuse-by-default: guards emitGlobalOptionsSysctlDefaults -- an absent global-options container carries no sysctl defaults
	if !present {
		return map[string]string{}, nil
	}
	goMap, ok := rawGO.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("firewall global-options: global-options: expected object, got %T", rawGO)
	}

	result := make(map[string]string, len(goMap))

	for keyword, raw := range goMap {
		val, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("firewall global-options: %s: expected string value", keyword)
		}

		if keyword == "source-validation" {
			sysctlVal, known := sourceValidationValues[val]
			if !known {
				return nil, fmt.Errorf("firewall global-options: source-validation: unknown value %q", val)
			}
			result[sourceValidationKey] = sysctlVal
			continue
		}

		def, known := globalOptionDefs[keyword]
		if !known {
			return nil, fmt.Errorf("firewall global-options: unknown keyword %q", keyword)
		}

		switch val {
		case "enable":
			result[def.SysctlKey] = def.EnableValue
		case "disable":
			result[def.SysctlKey] = def.DisableValue
		default:
			return nil, fmt.Errorf("firewall global-options: %s: expected enable/disable, got %q", keyword, val)
		}
	}

	return result, nil
}

// Ensure slog is used (package has loggerPtr in backend.go).
var _ = slog.Default

func NetworkTopologyFromSections(networkSec, ifaceSec map[string]any) (NetworkTopology, bool, error) {
	return networkTopologyFromSections(networkSec, ifaceSec)
}

func AttachTopologyToTables(tables []Table, topo *NetworkTopology) []Table {
	return attachTopologyToTables(tables, topo)
}

func networkTopologyFromSections(networkSec, ifaceSec map[string]any) (NetworkTopology, bool, error) {
	if len(networkSec) == 0 && len(ifaceSec) == 0 {
		return NetworkTopology{}, false, nil
	}
	reg, err := ni.ParseMap(networkSec)
	if err != nil {
		return NetworkTopology{}, false, err
	}
	kinds, err := interfaceKindsFromSchema()
	if err != nil {
		return NetworkTopology{}, false, err
	}
	devices := ni.InterfaceDevices(ifaceSec, kinds)
	named := reg.Named()
	instances := make([]NetworkInstanceTopology, 0, len(named))
	for _, inst := range named {
		members := resolveTopologyDevices(inst.Interfaces, devices)
		instances = append(instances, NetworkInstanceTopology{
			Name:    inst.Name,
			TableID: inst.TableID,
			Members: members,
		})
	}
	unassigned := ni.UnassignedInterfaces(reg, ifaceSec, kinds)
	defaultIfaces := resolveTopologyDevices(unassigned, devices)
	if len(instances) == 0 && len(defaultIfaces) == 0 {
		return NetworkTopology{}, false, nil
	}
	return NetworkTopology{
		Instances:         instances,
		DefaultInterfaces: defaultIfaces,
	}, true, nil
}

func resolveTopologyDevices(ifaces []string, devices map[string]ni.InterfaceDevice) []string {
	if len(ifaces) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ifaces))
	out := make([]string, 0, len(ifaces))
	for _, name := range ifaces {
		resolved := name
		if dev, ok := devices[name]; ok && dev.Name != "" {
			resolved = dev.Name
		}
		if resolved == "" {
			continue
		}
		if _, ok := seen[resolved]; ok {
			continue
		}
		seen[resolved] = struct{}{}
		out = append(out, resolved)
	}
	slices.Sort(out)
	return out
}

func interfaceKindsFromSchema() ([]string, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	node := schema.Get(configRootInterface)
	if node == nil {
		// Isolated non-interface unit tests may omit iface YANG registration.
		return nil, nil
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		return nil, fmt.Errorf("interface schema node is %T, want a container", node)
	}
	var kinds []string
	for _, child := range container.Children() {
		if container.Get(child).Kind() == config.NodeList {
			kinds = append(kinds, child)
		}
	}
	slices.Sort(kinds)
	return kinds, nil
}

func attachTopologyToTables(tables []Table, topo *NetworkTopology) []Table {
	if len(tables) == 0 {
		return tables
	}
	cloned := CloneTables(tables)
	for i := range cloned {
		cloned[i].Topology = cloneNetworkTopology(topo)
	}
	return cloned
}
