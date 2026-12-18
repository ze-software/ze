// Design: docs/architecture/firewall/README.md -- Correlated pair and external set lowering and validation
// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Single-table external sets and pair prefixes

package firewall

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const externalSourceNode = "external"

// parseExternalPacketSet validates and parses an `external` presence container
// on a policy address-group or policy address-pair-group into a
// policygroup.PacketSetSpec. Registered with
// policygroup.RegisterPacketSetSource from register.go init().
func parseExternalPacketSet(kind, name string, group map[string]any) (policygroup.PacketSetSpec, error) {
	var tb textbuf.Buffer
	groupPrefix := policyGroupPath
	if kind == policygroup.KindAddressPair {
		groupPrefix = policyPairGroupPath
	}

	raw, ok := group[externalSourceNode]
	if !ok {
		return policygroup.PacketSetSpec{}, opererr.New(
			tb.Str(groupPrefix).Str(name).Str(" external container is missing").String(),
			"An external policy group requires family (ipv4 or ipv6).",
			tb.Reset().Str("set ").Str(groupPrefix).Str(name).Str(" external { family ipv4; }").String(),
		)
	}
	extMap, ok := raw.(map[string]any)
	if !ok {
		return policygroup.PacketSetSpec{}, opererr.New(
			tb.Str(groupPrefix).Str(name).Str(" external block is incomplete").String(),
			"An external policy group requires family (ipv4 or ipv6) and optional interval, size, and timeout.",
			tb.Reset().Str("set ").Str(groupPrefix).Str(name).Str(" external { family ipv4; }").String(),
		)
	}

	family, _ := extMap["family"].(string)
	if family != familyLabelIPv4 {
		if family != familyLabelIPv6 {
			return policygroup.PacketSetSpec{}, opererr.New(
				tb.Reset().Str(groupPrefix).Str(name).Str(" external family ").Quoted(family).Str(" is invalid").String(),
				"An external policy group must declare family ipv4 or ipv6.",
				tb.Reset().Str("set ").Str(groupPrefix).Str(name).Str(" external family ipv4").String(),
			)
		}
	}

	// YANG default for external interval is true when omitted.
	interval := true
	if rawInterval, present := extMap["interval"]; present && rawInterval != nil {
		parsed, ok := parseConfigBool(rawInterval)
		if !ok {
			return policygroup.PacketSetSpec{}, opererr.New(
				tb.Reset().Str(groupPrefix).Str(name).Str(" external interval is not a valid boolean").String(),
				"external interval accepts true or false (default true).",
				tb.Reset().Str("set ").Str(groupPrefix).Str(name).Str(" external interval true").String(),
			)
		}
		interval = parsed
	}

	sizeVal, err := parseExternalOptionalUint32(groupPrefix, name, "size", extMap["size"], "65536")
	if err != nil {
		return policygroup.PacketSetSpec{}, err
	}
	timeoutVal, err := parseExternalOptionalUint32(groupPrefix, name, "timeout", extMap["timeout"], "300")
	if err != nil {
		return policygroup.PacketSetSpec{}, err
	}

	return policygroup.PacketSetSpec{
		Name:     name,
		Source:   externalSourceNode,
		Family:   family,
		Size:     sizeVal,
		Timeout:  timeoutVal,
		Interval: interval,
		External: true,
	}, nil
}

func parseConfigBool(raw any) (bool, bool) {
	switch v := raw.(type) {
	case bool:
		return v, true
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return false, false
		}
		return parsed, true
	default:
		return false, false
	}
}

func parseExternalOptionalUint32(groupPrefix, groupName, leaf string, raw any, example string) (uint32, error) {
	// refuse-by-default: guards parseExternalPacketSet -- size and timeout are optional uint32 leaves where 0 means unset.
	if raw == nil {
		return 0, nil
	}
	var parsed uint64
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		n, err := strconv.ParseUint(trimmed, 10, 32)
		if err != nil {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		parsed = n
	case int:
		if v < 0 {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		if uint64(v) > math.MaxUint32 {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		parsed = uint64(v)
	case int64:
		if v < 0 {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		if uint64(v) > math.MaxUint32 {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		parsed = uint64(v)
	case uint32:
		parsed = uint64(v)
	case uint64:
		if v > math.MaxUint32 {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		parsed = v
	case float64:
		if v < 0 {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		if math.Trunc(v) != v {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		if v > float64(math.MaxUint32) {
			return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
		}
		parsed = uint64(v)
	default:
		return 0, externalUint32Error(groupPrefix, groupName, leaf, example)
	}
	return uint32(parsed), nil
}

func externalUint32Error(groupPrefix, groupName, leaf, example string) error {
	var tb textbuf.Buffer
	problem := tb.Str(groupPrefix).Str(groupName).Str(" external ").Str(leaf).Str(" is not a valid uint32").String()
	why := tb.Reset().Str("external ").Str(leaf).Str(" must be an unsigned 32-bit integer.").String()
	fix := tb.Reset().Str("set ").Str(groupPrefix).Str(groupName).Str(" external ").Str(leaf).Byte(' ').Str(example).String()
	return opererr.New(problem, why, fix)
}

// buildExternalAddressGroupSet constructs the table-local external kernel Set
// for one external policy address-group specification.
func buildExternalAddressGroupSet(spec policygroup.PacketSetSpec) Set {
	setType := SetTypeIPv4
	if spec.Family == familyLabelIPv6 {
		setType = SetTypeIPv6
	}
	flags := SetFlagExternal
	if spec.Interval {
		flags |= SetFlagInterval
	}
	if spec.Timeout > 0 {
		flags |= SetFlagTimeout
	}
	return Set{
		Name:      GroupSetName(policygroup.KindAddress, spec.Family, spec.Name),
		Type:      setType,
		Flags:     flags,
		Size:      spec.Size,
		Timeout:   spec.Timeout,
		GroupName: spec.Name,
	}
}

// buildExternalPairGroupSet constructs the table-local external concatenated
// kernel Set (pg2v4_<name> or pg2v6_<name>) for one external policy
// address-pair-group specification.
func buildExternalPairGroupSet(spec policygroup.PacketSetSpec) Set {
	setType := SetTypeIPv4Pair
	if spec.Family == familyLabelIPv6 {
		setType = SetTypeIPv6Pair
	}
	flags := SetFlagExternal
	if spec.Interval {
		flags |= SetFlagInterval
	}
	if spec.Timeout > 0 {
		flags |= SetFlagTimeout
	}
	return Set{
		Name:      GroupSetName(policygroup.KindAddressPair, spec.Family, spec.Name),
		Type:      setType,
		Flags:     flags,
		Size:      spec.Size,
		Timeout:   spec.Timeout,
		GroupName: spec.Name,
	}
}

// buildPacketSetAddressGroupSet constructs the table-local kernel Set for a
// packet-set address-group (dynamic or external).
func buildPacketSetAddressGroupSet(spec policygroup.PacketSetSpec) Set {
	if spec.External {
		return buildExternalAddressGroupSet(spec)
	}
	return BuildDynamicAddressGroupSet(spec)
}

// buildPairGroupSet constructs the table-local concatenated interval Set
// (pg2v4_<name> or pg2v6_<name>) for one IP family of a static policy
// address-pair-group. Never sets SetFlagConstant on concatenated sets.
func buildPairGroupSet(groupName string, isV6 bool, pairs []policygroup.AddressPair) (Set, error) {
	if len(pairs) > maxSetElements {
		var tb textbuf.Buffer
		return Set{}, opererr.New(
			tb.Str(policyPairGroupPath).Str(groupName).Str(" expands to ").Int(int64(len(pairs))).Str(" pairs").String(),
			tb.Reset().Str("One firewall set holds at most ").Int(maxSetElements).Str(" entries.").String(),
			tb.Reset().Str("split ").Str(policyPairGroupPath).Str(groupName).Str(" into smaller pair groups").String(),
		)
	}
	if err := policygroup.CheckNestedAddressPairs(groupName, pairs); err != nil {
		return Set{}, err
	}
	family := familyLabelIPv4
	setType := SetTypeIPv4Pair
	if isV6 {
		family = familyLabelIPv6
		setType = SetTypeIPv6Pair
	}
	elems := make([]SetElementPair, len(pairs))
	for i, p := range pairs {
		elems[i] = SetElementPair{
			Src: p.Src.Masked(),
			Dst: p.Dst.Masked(),
		}
	}
	slices.SortFunc(elems, compareSetElementPair)
	return Set{
		Name:         GroupSetName(policygroup.KindAddressPair, family, groupName),
		Type:         setType,
		Flags:        SetFlagInterval,
		GroupName:    groupName,
		PairElements: elems,
	}, nil
}

func compareSetElementPair(a, b SetElementPair) int {
	if c := a.Src.Addr().Compare(b.Src.Addr()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Src.Bits(), b.Src.Bits()); c != 0 {
		return c
	}
	if c := a.Dst.Addr().Compare(b.Dst.Addr()); c != 0 {
		return c
	}
	return cmp.Compare(a.Dst.Bits(), b.Dst.Bits())
}

// resolvedPairLeaf holds the parsed and validated representation of one
// present source-destination-address leaf before family narrowing and lowering.
type resolvedPairLeaf struct {
	Present bool
	Leaf    string
	Groups  []policygroup.PairGroup
	HasIPv4 bool
	HasIPv6 bool
}

// resolvePairLeaf validates and resolves one present source-destination-address
// leaf-list. Every member must be an @<name> reference to a defined policy
// address-pair-group; lists naming only empty static pair groups are refused.
func resolvePairLeaf(leaf string, members []string, groups policygroup.Lookup) (resolvedPairLeaf, error) {
	if len(members) == 0 {
		return resolvedPairLeaf{}, policygroup.TypedEmptyListError(policygroup.KindAddressPair, leaf)
	}
	if len(members) > maxAddressPrefixes {
		var tb textbuf.Buffer
		problem := tb.Str(leaf).Str(" lists ").Int(int64(len(members))).Str(" members").String()
		why := tb.Reset().Str("One pair match holds at most ").Int(maxAddressPrefixes).Str(" written group references.").String()
		fix := tb.Reset().Str("consolidate pair entries into fewer policy address-pair-groups for ").Str(leaf).String()
		return resolvedPairLeaf{}, opererr.New(problem, why, fix)
	}
	if !groups.Delivered() {
		return resolvedPairLeaf{}, opererr.New(
			"The policy section was not delivered to this process.",
			"Address pair group references require the policy definitions.",
			"declare policy among the roots this process reads",
		)
	}

	out := resolvedPairLeaf{
		Present: true,
		Leaf:    leaf,
		Groups:  make([]policygroup.PairGroup, 0, len(members)),
	}
	seen := make(map[string]struct{}, len(members))
	var emptyNames []string

	for _, token := range members {
		name, isRef := strings.CutPrefix(token, "@")
		if !isRef {
			return resolvedPairLeaf{}, policygroup.InvalidTypedRefError(policygroup.KindAddressPair, leaf, token)
		}
		if !policygroup.ValidName(name) {
			return resolvedPairLeaf{}, policygroup.InvalidTypedRefError(policygroup.KindAddressPair, leaf, token)
		}
		rawGroup, found := groups.Group(policygroup.KindAddressPair, name)
		if !found {
			return resolvedPairLeaf{}, policygroup.UnknownTypedGroupError(
				policygroup.KindAddressPair,
				leaf,
				name,
				policygroup.OtherKinds(groups, policygroup.KindAddressPair, name),
			)
		}
		pg, err := policygroup.ParsePairGroup(name, rawGroup)
		if err != nil {
			return resolvedPairLeaf{}, err
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out.Groups = append(out.Groups, pg)
		if pg.Empty() {
			emptyNames = append(emptyNames, name)
			continue
		}
		if pg.HasIPv4() {
			out.HasIPv4 = true
		}
		if pg.HasIPv6() {
			out.HasIPv6 = true
		}
	}

	if len(emptyNames) == len(out.Groups) {
		return resolvedPairLeaf{}, policygroup.OnlyEmptyPairError(leaf, emptyNames)
	}
	return out, nil
}

func narrowConstraintByPair(base FamilyConstraint, pair *resolvedPairLeaf) FamilyConstraint {
	if pair == nil {
		return base
	}
	if !pair.Present {
		return base
	}
	out := base
	if !pair.HasIPv4 {
		out.disallowV4(leafSrcDstAddr + " (IPv6 only)")
	}
	if !pair.HasIPv6 {
		out.disallowV6(leafSrcDstAddr + " (IPv4 only)")
	}
	return out
}

func pairLeafCanEmitFamily(pair *resolvedPairLeaf, isV6 bool) bool {
	if pair == nil {
		return true
	}
	if !pair.Present {
		return true
	}
	if isV6 {
		return pair.HasIPv6
	}
	return pair.HasIPv4
}

func checkPairLeafAgainstConstraint(pair *resolvedPairLeaf, constraint FamilyConstraint) error {
	for i := range pair.Groups {
		pg := &pair.Groups[i]
		if pg.Empty() {
			continue
		}
		hasV4 := pg.HasIPv4()
		hasV6 := pg.HasIPv6()
		if constraint.AllowV4 && hasV4 {
			continue
		}
		if constraint.AllowV6 && hasV6 {
			continue
		}
		return incompatiblePairGroupError(pair.Leaf, pg.Name, hasV4, hasV6, constraint)
	}
	return nil
}

func incompatiblePairGroupError(leaf, groupName string, hasV4, hasV6 bool, constraint FamilyConstraint) error {
	var tb textbuf.Buffer
	var needFamily, reason string
	switch {
	case constraint.AllowV4 && !constraint.AllowV6:
		needFamily = familyNameIPv4
		reason = constraint.NoV6Reason
	case !constraint.AllowV4 && constraint.AllowV6:
		needFamily = familyNameIPv6
		reason = constraint.NoV4Reason
	default:
		needFamily = "compatible IP"
		reason = constraint.NoV4Reason
		if reason == "" {
			reason = constraint.NoV6Reason
		}
	}
	haveDesc := "neither IPv4 nor IPv6"
	switch {
	case hasV4 && !hasV6:
		haveDesc = familyNameIPv4
	case !hasV4 && hasV6:
		haveDesc = familyNameIPv6
	case hasV4 && hasV6:
		haveDesc = "IPv4 and IPv6"
	}
	problem := tb.Str(leaf).Str(" names @").Str(groupName).Str(" (").Str(haveDesc).Str(" only), which has no ").Str(needFamily).Str(" pairs").String()
	why := tb.Reset().Str(reason).Str(" excludes that address family, and an incompatible address-pair-group is refused even beside usable groups.").String()
	fix := tb.Reset().Str("add ").Str(needFamily).Str(" pairs to ").Str(policyPairGroupPath).Str(groupName).
		Str(", move the term to a compatible table or term, or delete ").Str(leaf).Str(" @").Str(groupName).String()
	return opererr.New(problem, why, fix)
}

func pairAddressFamilyMismatchError() error {
	return opererr.New(
		"source-destination-address and address matches share no common IP address family",
		"A single packet cannot match IPv4 on one address predicate and IPv6 on another.",
		"align source-destination-address, source-address, and destination-address to the same IP family, or split into separate terms",
	)
}

func noSurvivingFamilyWithPairError(base FamilyConstraint, src, dst *ResolvedAddressLeaf, pair *resolvedPairLeaf) error {
	if pair != nil && pair.Present {
		if src.Present {
			return pairAddressFamilyMismatchError()
		}
		if dst.Present {
			return pairAddressFamilyMismatchError()
		}
		reason := base.NoV4Reason
		if reason == "" {
			reason = base.NoV6Reason
		}
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(pair.Leaf).Str(" has no usable pair for ").Str(reason).String(),
			"No address family survives the table and term constraints.",
			tb.Reset().Str("move the term to a compatible table or update ").Str(pair.Leaf).String(),
		)
	}
	return noSurvivingFamilyError(base, src, dst)
}

// lowerPairLeafAlternatives returns all MatchInSet alternatives for one
// present source-destination-address leaf on one surviving IP family, adding
// the required table-local pair sets into sets.
func lowerPairLeafAlternatives(pair *resolvedPairLeaf, isV6 bool, sets *TableSetCollector) ([]Match, error) {
	if pair == nil {
		return nil, nil
	}
	if !pair.Present {
		return nil, nil
	}
	wantFamily := familyLabelIPv4
	if isV6 {
		wantFamily = familyLabelIPv6
	}
	var alts []Match
	for i := range pair.Groups {
		pg := &pair.Groups[i]
		if pg.Empty() {
			continue
		}
		if pg.External {
			if pg.Spec.Family != wantFamily {
				continue
			}
			set := buildExternalPairGroupSet(pg.Spec)
			origin := policyPairGroupPath + pg.Name + " (" + wantFamily + ")"
			if err := sets.Add(set, origin); err != nil {
				return nil, err
			}
			alts = append(alts, MatchInSet{
				SetName:    set.Name,
				MatchField: SetFieldSrcDstAddr,
			})
			continue
		}
		pairs := pg.IPv4
		if isV6 {
			pairs = pg.IPv6
		}
		if len(pairs) == 0 {
			continue
		}
		set, err := buildPairGroupSet(pg.Name, isV6, pairs)
		if err != nil {
			return nil, err
		}
		origin := policyPairGroupPath + pg.Name + " (" + wantFamily + ")"
		if err := sets.Add(set, origin); err != nil {
			return nil, err
		}
		alts = append(alts, MatchInSet{
			SetName:    set.Name,
			MatchField: SetFieldSrcDstAddr,
			Invert:     pg.Inverted,
		})
	}
	return alts, nil
}

// validateExternalSingleTable enforces Decision 14 across all firewall tables:
// each external policy address-group or address-pair-group may be referenced
// by at most one firewall table.
func validateExternalSingleTable(tables []Table) error {
	type externalGroupKey struct {
		isPair bool
		name   string
	}
	type tableOwner struct {
		name   string
		family TableFamily
	}
	ownerByGroup := make(map[externalGroupKey]tableOwner)
	for i := range tables {
		tbl := &tables[i]
		bareTable := tbl.OperatorName()
		cur := tableOwner{name: bareTable, family: tbl.Family}
		seenInTable := make(map[externalGroupKey]struct{})
		for j := range tbl.Sets {
			s := &tbl.Sets[j]
			if s.Flags&SetFlagExternal == 0 {
				continue
			}
			if s.GroupName == "" {
				continue
			}
			key := externalGroupKey{
				isPair: s.Type == SetTypeIPv4Pair || s.Type == SetTypeIPv6Pair,
				name:   s.GroupName,
			}
			if _, dup := seenInTable[key]; dup {
				continue
			}
			seenInTable[key] = struct{}{}
			first, seen := ownerByGroup[key]
			if !seen {
				ownerByGroup[key] = cur
				continue
			}
			if first == cur {
				continue
			}
			kindLabel := "policy address-group"
			if key.isPair {
				kindLabel = "policy address-pair-group"
			}
			var tb textbuf.Buffer
			problem := tb.Str("external ").Str(kindLabel).Byte(' ').Str(key.name).
				Str(" is referenced by both firewall table ").Str(first.name).
				Str(" and firewall table ").Str(bareTable).String()
			why := "Linux nf_tables scopes every kernel set strictly to one table, so an external group can belong to at most one firewall table."
			fix := tb.Reset().Str("place the chains sharing @").Str(key.name).
				Str(" in one inet firewall table, or define separate external ").Str(kindLabel).
				Str("s for tables ").Str(first.name).Str(" and ").Str(bareTable).String()
			return opererr.New(problem, why, fix)
		}
	}
	return nil
}
