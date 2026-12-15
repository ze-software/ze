// Design: docs/architecture/firewall/README.md -- Sourced policy address-group interval lowering
// Related: policy_group.go -- Static policy group set lowering and family narrowing
// Related: sourced_reader.go -- Runtime state-store consumer following dataset notices
// Related: applied_destinations.go -- Read-only applied destination view for sourced groups

package firewall

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	kindEmptyGroup = "empty-group"
	kindGroupNone  = "group-none"
)

// SourcedDatasetView supplies verified stored datasets for sourced policy
// address-groups during firewall lowering. A nil view selects offline
// structural validation without stored datasets: static structure, member caps,
// literal syntax, group definitions, and table families are validated while
// sourced groups lower to empty placeholder sets and record table dependencies.
type SourcedDatasetView interface {
	DatasetFor(groupName string) (policygroup.StoredDataset, bool)
}

type sourcedDatasetMap map[string]policygroup.StoredDataset

func (m sourcedDatasetMap) DatasetFor(groupName string) (policygroup.StoredDataset, bool) {
	ds, ok := m[groupName]
	return ds, ok
}

// AppliedInterval is one closed inclusive [Lo, Hi] IP address range in JSON.
type AppliedInterval struct {
	Lo string `json:"lo"`
	Hi string `json:"hi"`
}

// AppliedDestTerm describes one firewall term whose destination-address leaf
// names at least one sourced or dynamic policy address-group, along with its
// concrete applied intervals per family (or Indeterminate when packet-learned
// dynamic destinations are present).
type AppliedDestTerm struct {
	Chain         string            `json:"chain"`
	Term          string            `json:"term"`
	SourcedGroups []string          `json:"sourced-groups,omitempty"`
	DynamicGroups []string          `json:"dynamic-groups,omitempty"`
	Indeterminate bool              `json:"indeterminate,omitempty"`
	IntervalsV4   []AppliedInterval `json:"intervals-v4,omitempty"`
	IntervalsV6   []AppliedInterval `json:"intervals-v6,omitempty"`
}

// AppliedDestTable describes one firewall table in the applied destinations
// view answered by `show firewall applied-destinations`.
type AppliedDestTable struct {
	Table      string            `json:"table"`
	Family     string            `json:"family"`
	HeldBack   bool              `json:"held-back"`
	HeldGroups []string          `json:"held-groups,omitempty"`
	Terms      []AppliedDestTerm `json:"terms,omitempty"`
}

// AppliedDestinationsView is the JSON payload returned by
// `show firewall applied-destinations`.
type AppliedDestinationsView struct {
	Generation uint32             `json:"generation"`
	Tables     []AppliedDestTable `json:"tables"`
}

// SourcedTableMeta identifies one configured firewall table that references at
// least one sourced policy address-group.
type SourcedTableMeta struct {
	BareName      string
	KernelName    string
	Family        TableFamily
	SourcedGroups []string
}

// ParsedFirewallConfig carries the parsed tables, static/sourced partition,
// table-level sourced group dependencies, and applied destination term records
// produced by ParseFirewallConfigWithDatasets.
type ParsedFirewallConfig struct {
	Tables           []Table
	StaticTables     []Table
	SourcedTables    []SourcedTableMeta
	SourcedByTable   map[string]Table
	DestTermsByTable map[string][]AppliedDestTerm
}

// AllSourcedGroups returns the sorted unique list of sourced policy
// address-group names referenced across all parsed tables.
func (p *ParsedFirewallConfig) AllSourcedGroups() []string {
	if p == nil {
		return nil
	}
	seen := make(map[string]struct{})
	for _, meta := range p.SourcedTables {
		for _, g := range meta.SourcedGroups {
			seen[g] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(seen))
}

// ParseFirewallConfigWithDatasets parses firewall section JSON into tables and
// sourced-group metadata using groups for policy lookups and datasets for
// sourced address-groups. Passing datasets == nil performs offline structural
// parsing without reading stored datasets.
func ParseFirewallConfigWithDatasets(data string, groups policygroup.Lookup, datasets SourcedDatasetView) (*ParsedFirewallConfig, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("firewall config: unmarshal: %w", err)
	}

	fwMap, ok := root[ConfigRoot].(map[string]any)
	// refuse-by-default: guards parseFirewallSections -- absent firewall container means zero configured tables
	if !ok {
		return &ParsedFirewallConfig{}, nil
	}

	tableMap, ok := fwMap["table"].(map[string]any)
	// refuse-by-default: guards parseFirewallSections -- firewall section without a table container holds zero tables
	if !ok {
		return &ParsedFirewallConfig{}, nil
	}

	parsed := &ParsedFirewallConfig{
		SourcedByTable:   make(map[string]Table),
		DestTermsByTable: make(map[string][]AppliedDestTerm),
	}

	for _, name := range slices.Sorted(maps.Keys(tableMap)) {
		tblMap, ok := tableMap[name].(map[string]any)
		if !ok {
			continue
		}
		tbl, sourcedGroups, destTerms, err := parseTableWithDatasets(name, tblMap, groups, datasets)
		if err != nil {
			return nil, fmt.Errorf("firewall table %q: %w", name, err)
		}
		parsed.Tables = append(parsed.Tables, tbl)
		if len(sourcedGroups) == 0 {
			parsed.StaticTables = append(parsed.StaticTables, tbl)
			continue
		}
		parsed.SourcedTables = append(parsed.SourcedTables, SourcedTableMeta{
			BareName:      name,
			KernelName:    tbl.Name,
			Family:        tbl.Family,
			SourcedGroups: sourcedGroups,
		})
		parsed.SourcedByTable[name] = tbl
		if len(destTerms) > 0 {
			parsed.DestTermsByTable[name] = destTerms
		}
	}
	return parsed, nil
}

// parseSingleTableFromData re-parses one named table from raw firewall section
// JSON using groups and datasets, leaving all other tables untouched (R-8).
func parseSingleTableFromData(data, tableName string, groups policygroup.Lookup, datasets SourcedDatasetView) (Table, []string, []AppliedDestTerm, bool, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return Table{}, nil, nil, false, fmt.Errorf("firewall config: unmarshal: %w", err)
	}
	fwMap, ok := root[ConfigRoot].(map[string]any)
	if !ok {
		return Table{}, nil, nil, false, nil
	}
	tableMap, ok := fwMap["table"].(map[string]any)
	if !ok {
		return Table{}, nil, nil, false, nil
	}
	tblMap, ok := tableMap[tableName].(map[string]any)
	if !ok {
		return Table{}, nil, nil, false, nil
	}
	tbl, sourcedGroups, destTerms, err := parseTableWithDatasets(tableName, tblMap, groups, datasets)
	if err != nil {
		return Table{}, nil, nil, true, fmt.Errorf("firewall table %q: %w", tableName, err)
	}
	return tbl, sourcedGroups, destTerms, true, nil
}

// ResolveAddressLeafWithDatasets resolves one present source-address or
// destination-address leaf-list. Static-only lists delegate unchanged to
// ResolveAddressLeaf; lists referencing at least one sourced policy
// address-group lower at the closed-interval level, apply invert directly via
// ComplementIntervals, merge overlapping/adjacent intervals, and enforce the
// per-family DatasetFamilyMax (500,000) bound.
func ResolveAddressLeafWithDatasets(leaf string, members []string, groups policygroup.Lookup, datasets SourcedDatasetView) (ResolvedAddressLeaf, error) {
	if isLiteralOnlyAddressList(members) {
		return ResolveAddressLeaf(leaf, members, groups)
	}

	if len(members) > maxAddressPrefixes {
		var tb textbuf.Buffer
		problem := tb.Str(leaf).Str(" lists ").Int(int64(len(members))).Str(" members").String()
		why := tb.Reset().Str("One address match holds at most ").Int(maxAddressPrefixes).
			Str(" written members; expand large prefix lists through a policy address-group.").String()
		fix := tb.Reset().Str("define policy address-group <name> cidr [ ... ], then delete ").Str(leaf).
			Str(" and set ").Str(leaf).Str(" @<name>").String()
		return ResolvedAddressLeaf{}, opererr.New(problem, why, fix)
	}

	if len(members) > 1 {
		if slices.Contains(members, tokenNone) {
			return ResolvedAddressLeaf{}, policygroup.NoneBesideMembersError(leaf)
		}
	}

	sourcedGroups, dynamicSpecs, err := detectLiveGroups(leaf, members, groups)
	if err != nil {
		return ResolvedAddressLeaf{}, err
	}
	if len(dynamicSpecs) > 0 {
		if err := validateLiteralMembers(leaf, members); err != nil {
			return ResolvedAddressLeaf{}, err
		}
		return resolveDynamicAddressList(leaf, members, sourcedGroups, dynamicSpecs, groups, datasets)
	}
	if len(sourcedGroups) == 0 {
		return ResolveAddressLeaf(leaf, members, groups)
	}

	if err := validateLiteralMembers(leaf, members); err != nil {
		return ResolvedAddressLeaf{}, err
	}

	return resolveSourcedAddressList(leaf, members, sourcedGroups, groups, datasets)
}

func detectLiveGroups(leaf string, members []string, groups policygroup.Lookup) ([]string, []policygroup.PacketSetSpec, error) {
	sourcedSeen := make(map[string]struct{})
	dynSeen := make(map[string]struct{})
	var dynSpecs []policygroup.PacketSetSpec
	for _, member := range members {
		name, isRef := strings.CutPrefix(member, "@")
		if !isRef {
			continue
		}
		if !groups.Delivered() {
			return nil, nil, opererr.New(
				"The policy section was not delivered to this process.",
				"Address group references require the policy definitions.",
				"declare policy among the roots this process reads",
			)
		}
		groupNode, found := groups.Group(policygroup.KindAddress, name)
		if !found {
			return nil, nil, policygroup.UnknownGroupError(leaf, name)
		}
		spec, isPacketSet, err := policygroup.ParsePacketSet(name, groupNode)
		if err != nil {
			return nil, nil, err
		}
		if isPacketSet {
			if _, dup := dynSeen[spec.Name]; !dup {
				dynSeen[spec.Name] = struct{}{}
				dynSpecs = append(dynSpecs, spec)
			}
			continue
		}
		_, isSourced, err := policygroup.IsSourced(name, groupNode)
		if err != nil {
			return nil, nil, err
		}
		if isSourced {
			sourcedSeen[name] = struct{}{}
		}
	}
	var sourcedGroups []string
	if len(sourcedSeen) > 0 {
		sourcedGroups = slices.Sorted(maps.Keys(sourcedSeen))
	}
	return sourcedGroups, dynSpecs, nil
}

func resolveDynamicAddressList(
	leaf string,
	members []string,
	sourcedGroups []string,
	dynamicSpecs []policygroup.PacketSetSpec,
	groups policygroup.Lookup,
	datasets SourcedDatasetView,
) (ResolvedAddressLeaf, error) {
	out := ResolvedAddressLeaf{
		Present:       true,
		Leaf:          leaf,
		HasSourced:    len(sourcedGroups) > 0,
		SourcedGroups: sourcedGroups,
		HasDynamic:    true,
		DynamicGroups: dynamicSpecs,
		Resolution: policygroup.Resolution{
			Values: make([]policygroup.Contribution, len(members)),
		},
	}
	if len(members) == 1 {
		if name, ok := strings.CutPrefix(members[0], "@"); ok {
			out.IsLoneGroup = true
			out.LoneGroupName = name
		}
	}

	var allV4 []policygroup.AddrInterval
	var allV6 []policygroup.AddrInterval
	var staticV4 []netip.Prefix
	var staticV6 []netip.Prefix

	for i, token := range members {
		contrib := &out.Resolution.Values[i]
		contrib.Token = token
		name, isRef := strings.CutPrefix(token, "@")
		if !isRef {
			p, _, err := policygroup.Classify(leaf, token)
			if err != nil {
				return ResolvedAddressLeaf{}, err
			}
			contrib.Kind = kindLiteral
			if p.Addr().Is4() {
				contrib.HasIPv4 = true
				out.HasOrdinaryV4 = true
				if out.HasSourced {
					allV4 = append(allV4, policygroup.PrefixInterval(p))
				} else {
					staticV4 = append(staticV4, p)
				}
			} else {
				contrib.HasIPv6 = true
				out.HasOrdinaryV6 = true
				if out.HasSourced {
					allV6 = append(allV6, policygroup.PrefixInterval(p))
				} else {
					staticV6 = append(staticV6, p)
				}
			}
			continue
		}

		groupNode, found := groups.Group(policygroup.KindAddress, name)
		if !found {
			return ResolvedAddressLeaf{}, policygroup.UnknownGroupError(leaf, name)
		}
		spec, isPacketSet, err := policygroup.ParsePacketSet(name, groupNode)
		if err != nil {
			return ResolvedAddressLeaf{}, err
		}
		if isPacketSet {
			contrib.Kind = kindPacketSet
			contrib.Source = spec.Source
			if spec.Family == familyLabelIPv4 {
				contrib.HasIPv4 = true
			} else {
				contrib.HasIPv6 = true
			}
			continue
		}

		sourceNode, isSourced, err := policygroup.IsSourced(name, groupNode)
		if err != nil {
			return ResolvedAddressLeaf{}, err
		}
		contrib.Source = sourceNode
		contrib.Inverted = isGroupInverted(groupNode)

		if isSourced {
			v4, v6, err := resolveSourcedMemberIntoContribution(name, contrib, datasets)
			if err != nil {
				return ResolvedAddressLeaf{}, err
			}
			if contrib.HasIPv4 {
				out.HasOrdinaryV4 = true
			}
			if contrib.HasIPv6 {
				out.HasOrdinaryV6 = true
			}
			allV4 = append(allV4, v4...)
			allV6 = append(allV6, v6...)
			continue
		}

		if sourceNode == "" {
			contrib.Kind = kindEmptyGroup
			continue
		}
		resolved, err := policygroup.ResolveStatic(leaf, []string{token}, groups)
		if err != nil {
			return ResolvedAddressLeaf{}, err
		}
		if len(resolved.Values) != 1 {
			return ResolvedAddressLeaf{}, fmt.Errorf("firewall: unexpected static resolution for @%s", name)
		}
		val := resolved.Values[0]
		contrib.Kind = val.Kind
		contrib.HasIPv4 = val.HasIPv4
		contrib.HasIPv6 = val.HasIPv6
		if len(val.IPv4) > 0 {
			out.HasOrdinaryV4 = true
			if out.HasSourced {
				allV4 = append(allV4, policygroup.PrefixesToIntervals(val.IPv4)...)
			} else {
				staticV4 = append(staticV4, val.IPv4...)
			}
		}
		if len(val.IPv6) > 0 {
			out.HasOrdinaryV6 = true
			if out.HasSourced {
				allV6 = append(allV6, policygroup.PrefixesToIntervals(val.IPv6)...)
			} else {
				staticV6 = append(staticV6, val.IPv6...)
			}
		}
	}

	if out.HasSourced {
		out.IntervalsV4 = policygroup.MergeIntervals(allV4)
		if len(out.IntervalsV4) > policygroup.DatasetFamilyMax {
			return ResolvedAddressLeaf{}, sourcedIntervalCapError(leaf, sourcedGroups, familyNameIPv4, len(out.IntervalsV4))
		}
		out.IntervalsV6 = policygroup.MergeIntervals(allV6)
		if len(out.IntervalsV6) > policygroup.DatasetFamilyMax {
			return ResolvedAddressLeaf{}, sourcedIntervalCapError(leaf, sourcedGroups, familyNameIPv6, len(out.IntervalsV6))
		}
	} else {
		out.IPv4 = staticV4
		out.IPv6 = staticV6
	}

	for _, c := range out.Resolution.Values {
		if c.Kind != kindLiteral && c.Kind != kindGroup && c.Kind != kindPacketSet {
			continue
		}
		if c.HasIPv4 {
			out.HasIPv4 = true
		}
		if c.HasIPv6 {
			out.HasIPv6 = true
		}
	}
	return out, nil
}

func validateLiteralMembers(leaf string, members []string) error {
	var literals []string
	for _, member := range members {
		if member == tokenNone {
			continue
		}
		if strings.HasPrefix(member, "@") {
			continue
		}
		literals = append(literals, member)
	}
	if len(literals) == 0 {
		return nil
	}
	_, err := ParseAddressList(leaf, literals)
	return err
}

func resolveSourcedAddressList(leaf string, members, sourcedGroups []string, groups policygroup.Lookup, datasets SourcedDatasetView) (ResolvedAddressLeaf, error) {
	out := ResolvedAddressLeaf{
		Present:       true,
		Leaf:          leaf,
		HasSourced:    true,
		SourcedGroups: sourcedGroups,
		Resolution: policygroup.Resolution{
			Values: make([]policygroup.Contribution, len(members)),
		},
	}
	if len(members) == 1 {
		if name, ok := strings.CutPrefix(members[0], "@"); ok {
			out.IsLoneGroup = true
			out.LoneGroupName = name
		}
	}

	var allV4 []policygroup.AddrInterval
	var allV6 []policygroup.AddrInterval

	for i, token := range members {
		contrib := &out.Resolution.Values[i]
		contrib.Token = token
		name, isRef := strings.CutPrefix(token, "@")
		if !isRef {
			p, _, err := policygroup.Classify(leaf, token)
			if err != nil {
				return ResolvedAddressLeaf{}, err
			}
			contrib.Kind = kindLiteral
			iv := policygroup.PrefixInterval(p)
			if p.Addr().Is4() {
				contrib.HasIPv4 = true
				allV4 = append(allV4, iv)
			} else {
				contrib.HasIPv6 = true
				allV6 = append(allV6, iv)
			}
			continue
		}

		groupNode, found := groups.Group(policygroup.KindAddress, name)
		if !found {
			return ResolvedAddressLeaf{}, policygroup.UnknownGroupError(leaf, name)
		}
		sourceNode, isSourced, err := policygroup.IsSourced(name, groupNode)
		if err != nil {
			return ResolvedAddressLeaf{}, err
		}
		contrib.Source = sourceNode
		contrib.Inverted = isGroupInverted(groupNode)

		if !isSourced {
			v4, v6, err := resolveStaticMemberIntoContribution(leaf, token, name, sourceNode, contrib, groups)
			if err != nil {
				return ResolvedAddressLeaf{}, err
			}
			allV4 = append(allV4, v4...)
			allV6 = append(allV6, v6...)
			continue
		}

		v4, v6, err := resolveSourcedMemberIntoContribution(name, contrib, datasets)
		if err != nil {
			return ResolvedAddressLeaf{}, err
		}
		allV4 = append(allV4, v4...)
		allV6 = append(allV6, v6...)
	}

	out.IntervalsV4 = policygroup.MergeIntervals(allV4)
	if len(out.IntervalsV4) > policygroup.DatasetFamilyMax {
		return ResolvedAddressLeaf{}, sourcedIntervalCapError(leaf, sourcedGroups, familyNameIPv4, len(out.IntervalsV4))
	}
	out.IntervalsV6 = policygroup.MergeIntervals(allV6)
	if len(out.IntervalsV6) > policygroup.DatasetFamilyMax {
		return ResolvedAddressLeaf{}, sourcedIntervalCapError(leaf, sourcedGroups, familyNameIPv6, len(out.IntervalsV6))
	}

	hasNonempty := false
	for _, c := range out.Resolution.Values {
		if c.Kind != kindLiteral && c.Kind != kindGroup {
			continue
		}
		hasNonempty = true
		if c.HasIPv4 {
			out.HasIPv4 = true
		}
		if c.HasIPv6 {
			out.HasIPv6 = true
		}
	}
	if !hasNonempty {
		out.IsNobodyOnly = true
		out.HasIPv4 = true
		out.HasIPv6 = true
	}
	return out, nil
}

func resolveStaticMemberIntoContribution(leaf, token, name, sourceNode string, contrib *policygroup.Contribution, groups policygroup.Lookup) ([]policygroup.AddrInterval, []policygroup.AddrInterval, error) {
	if sourceNode == "" {
		contrib.Kind = kindEmptyGroup
		return nil, nil, nil
	}
	resolved, err := policygroup.ResolveStatic(leaf, []string{token}, groups)
	if err != nil {
		return nil, nil, err
	}
	if len(resolved.Values) != 1 {
		return nil, nil, fmt.Errorf("firewall: unexpected static resolution for @%s", name)
	}
	val := resolved.Values[0]
	contrib.Kind = val.Kind
	contrib.HasIPv4 = val.HasIPv4
	contrib.HasIPv6 = val.HasIPv6
	return policygroup.PrefixesToIntervals(val.IPv4), policygroup.PrefixesToIntervals(val.IPv6), nil
}

func resolveSourcedMemberIntoContribution(name string, contrib *policygroup.Contribution, datasets SourcedDatasetView) ([]policygroup.AddrInterval, []policygroup.AddrInterval, error) {
	if datasets == nil {
		// Offline structural validation without a live store: treat sourced groups
		// as supporting IPv4 and IPv6 so non-IP table families (arp, bridge,
		// netdev) are still refused while valid ip/ip6/inet tables pass.
		contrib.Kind = kindGroup
		contrib.HasIPv4 = true
		contrib.HasIPv6 = true
		return nil, nil, nil
	}

	stored, ok := datasets.DatasetFor(name)
	if !ok {
		return nil, nil, missingSourcedDatasetError(name)
	}

	hasV4 := stored.Dataset.HasIPv4()
	hasV6 := stored.Dataset.HasIPv6()
	if !hasV4 && !hasV6 {
		// Complete DNS negative (raw family bitmap is 0): authoritative empty
		// membership matching nobody even when invert yes is configured.
		contrib.Kind = kindGroupNone
		return nil, nil, nil
	}

	contrib.Kind = kindGroup
	contrib.HasIPv4 = hasV4
	contrib.HasIPv6 = hasV6

	var ivV4, ivV6 []policygroup.AddrInterval
	if hasV4 {
		ivV4 = policygroup.PrefixesToIntervals(stored.Dataset.IPv4())
		if contrib.Inverted {
			ivV4 = policygroup.ComplementIntervals(ivV4, false)
		}
	}
	if hasV6 {
		ivV6 = policygroup.PrefixesToIntervals(stored.Dataset.IPv6())
		if contrib.Inverted {
			ivV6 = policygroup.ComplementIntervals(ivV6, true)
		}
	}
	return ivV4, ivV6, nil
}

func isGroupInverted(group map[string]any) bool {
	raw, present := group["invert"]
	if !present {
		return false
	}
	switch raw {
	case "yes", true:
		return true
	default:
		return false
	}
}

func lowerSourcedAddressLeaf(tableName, chainName, termName string, leaf *ResolvedAddressLeaf, isSource, isV6 bool, sets *TableSetCollector) (Match, error) {
	field := SetFieldDestAddr
	if isSource {
		field = SetFieldSourceAddr
	}
	intervals := leaf.IntervalsV4
	setType := SetTypeIPv4
	familyName := familyLabelIPv4
	if isV6 {
		intervals = leaf.IntervalsV6
		setType = SetTypeIPv6
		familyName = familyLabelIPv6
	}

	if len(intervals) > policygroup.DatasetFamilyMax {
		famLabel := familyNameIPv4
		if isV6 {
			famLabel = familyNameIPv6
		}
		return nil, sourcedIntervalCapError(leaf.Leaf, leaf.SourcedGroups, famLabel, len(intervals))
	}

	if leaf.IsLoneGroup {
		setName := GroupSetName(policygroup.KindAddress, familyName, leaf.LoneGroupName)
		set := Set{
			Name:         setName,
			Type:         setType,
			Flags:        SetFlagInterval,
			RawIntervals: true,
			GroupName:    leaf.LoneGroupName,
			Elements:     intervalsToSetElements(intervals),
		}
		origin := policyGroupPath + leaf.LoneGroupName + " (" + familyName + ")"
		if err := sets.Add(set, origin); err != nil {
			return nil, err
		}
		return MatchInSet{SetName: set.Name, MatchField: field}, nil
	}

	setName := mixedLiveSetName(tableName, chainName, termName, isSource, isV6)
	set := Set{
		Name:         setName,
		Type:         setType,
		Flags:        SetFlagInterval,
		RawIntervals: true,
		Elements:     intervalsToSetElements(intervals),
	}
	var tb textbuf.Buffer
	origin := tb.Str("mixed live ").Str(leaf.Leaf).Str(" in ").Str(tableName).Byte('/').Str(chainName).Byte('/').Str(termName).Str(" (").Str(familyName).Byte(')').String()
	if err := sets.Add(set, origin); err != nil {
		return nil, err
	}
	return MatchInSet{SetName: set.Name, MatchField: field}, nil
}

func mixedLiveSetName(tableName, chainName, termName string, isSource, isV6 bool) string {
	var tb textbuf.Buffer
	tb.Str(tableName).Byte(0).Str(chainName).Byte(0).Str(termName).Byte(0)
	if isSource {
		tb.Str("src")
	} else {
		tb.Str("dst")
	}
	sum := sha256.Sum256(tb.Bytes())
	prefix := groupSetPrefixMixedIPv4
	if isV6 {
		prefix = groupSetPrefixMixedIPv6
	}
	return tb.Reset().Str(prefix).Hex(sum[:8]).String()
}

// intervalsToSetElements converts sorted, disjoint closed [Lo, Hi] intervals
// into pre-expanded nftables half-open [Lo, Hi+1) SetElement boundary pairs.
// An interval ending at the address-family maximum (255.255.255.255 or
// ffff:...ffff) omits the closing IntervalEnd element so nftables extends the
// final range through the top of the key space.
func intervalsToSetElements(intervals []policygroup.AddrInterval) []SetElement {
	if len(intervals) == 0 {
		return nil
	}
	elems := make([]SetElement, 0, len(intervals)*2)
	for _, iv := range intervals {
		elems = append(elems, SetElement{Value: iv.Lo.String()})
		if next, ok := policygroup.NextAddr(iv.Hi); ok {
			elems = append(elems, SetElement{Value: next.String(), IntervalEnd: true})
		}
	}
	return elems
}

func appliedIntervalsFrom(intervals []policygroup.AddrInterval) []AppliedInterval {
	if len(intervals) == 0 {
		return nil
	}
	out := make([]AppliedInterval, len(intervals))
	for i, iv := range intervals {
		out[i] = AppliedInterval{Lo: iv.Lo.String(), Hi: iv.Hi.String()}
	}
	return out
}

func extractSourcedIdentitiesWithSections(groupNames []string, groups policygroup.Lookup, extraSections map[string]map[string]any) (map[string]policygroup.SourceIdentity, error) {
	identities := make(map[string]policygroup.SourceIdentity, len(groupNames))
	for _, name := range groupNames {
		groupNode, ok := groups.Group(policygroup.KindAddress, name)
		if !ok {
			return nil, policygroup.UnknownGroupError(policyGroupPath+name, name)
		}
		id, sourced, err := policygroup.SourceIdentityFromNodeWithSections(name, groupNode, extraSections)
		if err != nil {
			return nil, err
		}
		if !sourced {
			continue
		}
		identities[name] = id
	}
	return identities, nil
}

func sourcedIntervalCapError(leaf string, groups []string, family string, count int) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" expands to ").Int(int64(count)).Byte(' ').Str(family).Str(" intervals, over the ").Int(policygroup.DatasetFamilyMax).Str(" interval limit").String()
	why := tb.Reset().Str("One sourced firewall interval set holds at most ").Int(policygroup.DatasetFamilyMax).Str(" intervals per address family; partial lists are refused atomically.").String()
	tb.Reset()
	if len(groups) > 0 {
		tb.Str("reduce or split policy address-group ").Str(strings.Join(groups, ", "))
	} else {
		tb.Str("reduce or split ").Str(leaf)
	}
	return opererr.New(problem, why, tb.String())
}

func missingSourcedDatasetError(groupName string) error {
	var tb textbuf.Buffer
	problem := tb.Str("address group ").Str(groupName).Str(" has no stored members yet").String()
	why := "A sourced address-group must have a stored dataset before a firewall rule referencing it can be lowered; missing inputs are never omitted."
	fix := tb.Reset().Str("update policy address-group ").Str(groupName).String()
	return opererr.New(problem, why, fix)
}

func sourcedGroupNotStoredError(groupName string) error {
	var tb textbuf.Buffer
	problem := tb.Str("address group ").Str(groupName).Str(" has no stored members yet; run 'update policy address-group ").Str(groupName).Str("', or commit the group alone first and let its first fetch finish").String()
	why := "Firewall verification reads only the daemon's stored copy with no network I/O and refuses rules referencing unfetched sourced address-groups."
	fix := tb.Reset().Str("update policy address-group ").Str(groupName).String()
	return opererr.New(problem, why, fix)
}

func sourcedGroupSourceChangedError(groupName string) error {
	var tb textbuf.Buffer
	problem := tb.Str("address group ").Str(groupName).Str(" changed its source and the new source has no stored members yet").String()
	why := "The stored dataset for " + groupName + " belongs to its previous source and will not be enforced for the new source."
	fix := tb.Reset().Str("add a new policy address-group with the new source, run 'update policy address-group <new-name>', then move firewall references from @").Str(groupName).Str(" to @<new-name>").String()
	return opererr.New(problem, why, fix)
}

func sourcedGroupUnreadableError(groupName string, cause error) error {
	var tb textbuf.Buffer
	problem := tb.Str("stored dataset for policy address-group ").Str(groupName).Str(" is unreadable (").Str(codeSourcedGroupUnreadable).Byte(')').String()
	why := "The firewall cannot lower rules from a corrupt or unreadable stored address-group dataset."
	fix := tb.Reset().Str("clear policy address-group ").Str(groupName).Str(", then update policy address-group ").Str(groupName).String()
	return opererr.Wrap(cause, problem, why, fix)
}
