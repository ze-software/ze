// Design: docs/architecture/config/yang-config-design.md -- Address pair group membership

package policygroup

import (
	"cmp"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const pairGroupPath = "policy address-pair-group "

// AddressPair is one normalized (source, destination) prefix tuple in a policy
// address-pair-group. Both prefixes belong to the same IP family (IPv4 or IPv6)
// and have their host bits cleared.
type AddressPair struct {
	Name string
	Src  netip.Prefix
	Dst  netip.Prefix
}

// PairGroup is the validated parsed form of a policy address-pair-group.
type PairGroup struct {
	Name     string
	Inverted bool
	External bool
	Spec     PacketSetSpec
	IPv4     []AddressPair
	IPv6     []AddressPair
}

// Empty reports whether g is an empty static placeholder with no pairs and no
// external source.
func (g PairGroup) Empty() bool {
	if g.External {
		return false
	}
	if len(g.IPv4) > 0 {
		return false
	}
	return len(g.IPv6) == 0
}

// HasIPv4 reports whether g carries IPv4 pairs or an IPv4 external set.
func (g PairGroup) HasIPv4() bool {
	if g.External {
		return g.Spec.Family == setFamilyIPv4
	}
	return len(g.IPv4) > 0
}

// HasIPv6 reports whether g carries IPv6 pairs or an IPv6 external set.
func (g PairGroup) HasIPv6() bool {
	if g.External {
		return g.Spec.Family == setFamilyIPv6
	}
	return len(g.IPv6) > 0
}

// ParsePairGroup validates and parses one policy address-pair-group entry map.
// It checks the group name, enforces mutual exclusivity between pair and
// external sources, refuses invert yes on empty static groups and external
// groups, normalizes bare hosts to /32 or /128, refuses CIDRs with host bits
// set, refuses mixed IPv4/IPv6 inside any single pair, and refuses duplicate
// or nested pairs within the same IP family.
func ParsePairGroup(name string, group map[string]any) (PairGroup, error) {
	if !ValidName(name) {
		return PairGroup{}, TypedNameError(KindAddressPair, name)
	}

	var tb textbuf.Buffer
	out := PairGroup{Name: name}

	var pairEntries []configvalue.ListEntry
	hasPairs := false
	if rawPair, present := group[LeafAddressPair]; present && rawPair != nil {
		if _, isMap := rawPair.(map[string]any); !isMap {
			return PairGroup{}, opererr.New(
				tb.Str(pairGroupPath).Str(name).Str(" has invalid pair entries").String(),
				"Each pair entry must be a named block carrying source and destination addresses or prefixes.",
				tb.Reset().Str("delete ").Str(pairGroupPath).Str(name).Str(" pair").String(),
			)
		}
		pairEntries = configvalue.ListEntries(rawPair)
		hasPairs = len(pairEntries) > 0
	}

	var extNode string
	var extParse PacketSetParser
	sources.RLock()
	for _, node := range sources.nodes {
		if _, present := group[node]; !present {
			continue
		}
		entry := sources.byNode[node]
		if !entry.isPacketSet {
			sources.RUnlock()
			return PairGroup{}, opererr.New(
				tb.Reset().Str(pairGroupPath).Str(name).Str(" cannot use source ").Str(node).String(),
				"An address-pair-group supports static pair entries or an external set source.",
				tb.Reset().Str("delete ").Str(pairGroupPath).Str(name).Byte(' ').Str(node).String(),
			)
		}
		if hasPairs {
			sources.RUnlock()
			return PairGroup{}, opererr.New(
				tb.Reset().Str(pairGroupPath).Str(name).Str(" has both pair and ").Str(node).String(),
				"An address-pair-group cannot combine static pair entries with an external source.",
				tb.Reset().Str("delete ").Str(pairGroupPath).Str(name).Byte(' ').Str(node).
					Str(" or delete ").Str(pairGroupPath).Str(name).Str(" pair").String(),
			)
		}
		if extNode != "" {
			sources.RUnlock()
			return PairGroup{}, opererr.New(
				tb.Reset().Str(pairGroupPath).Str(name).Str(" has both ").Str(extNode).Str(" and ").Str(node).String(),
				"An address-pair-group can have only one source of members.",
				tb.Reset().Str("delete ").Str(pairGroupPath).Str(name).Byte(' ').Str(node).
					Str(" or delete ").Str(pairGroupPath).Str(name).Byte(' ').Str(extNode).String(),
			)
		}
		extNode = node
		extParse = entry.parsePacketSet
	}
	sources.RUnlock()

	if rawInvert, present := group[invertNode]; present {
		switch rawInvert {
		case "yes", true:
			out.Inverted = true
		case "no", false:
			out.Inverted = false
		default:
			return PairGroup{}, opererr.New(
				tb.Reset().Str(pairGroupPath).Str(name).Str(" has invalid invert").String(),
				"invert accepts yes or no.",
				tb.Reset().Str("delete ").Str(pairGroupPath).Str(name).Str(" invert").String(),
			)
		}
	}

	if extNode != "" {
		if out.Inverted {
			return PairGroup{}, pairGroupExternalInvertError(name, extNode)
		}
		spec, err := extParse(KindAddressPair, name, group)
		if err != nil {
			return PairGroup{}, err
		}
		if !spec.External {
			return PairGroup{}, opererr.New(
				tb.Reset().Str(pairGroupPath).Str(name).Str(" cannot use source ").Str(extNode).String(),
				"An address-pair-group supports static pair entries or an external set source, not packet-learned dynamic sets.",
				tb.Reset().Str("delete ").Str(pairGroupPath).Str(name).Byte(' ').Str(extNode).String(),
			)
		}
		out.External = true
		out.Spec = spec
		return out, nil
	}

	if out.Inverted {
		if !hasPairs {
			return PairGroup{}, pairGroupEmptyInvertError(name)
		}
	}

	for _, entry := range pairEntries {
		pair, err := parseOneAddressPair(name, entry.Key, entry.Fields)
		if err != nil {
			return PairGroup{}, err
		}
		if pair.Src.Addr().Is4() {
			out.IPv4 = append(out.IPv4, pair)
		} else {
			out.IPv6 = append(out.IPv6, pair)
		}
	}
	if err := CheckNestedAddressPairs(name, out.IPv4); err != nil {
		return PairGroup{}, err
	}
	if err := CheckNestedAddressPairs(name, out.IPv6); err != nil {
		return PairGroup{}, err
	}
	return out, nil
}

func parseOneAddressPair(groupName, pairName string, fields map[string]any) (AddressPair, error) {
	var tb textbuf.Buffer
	pairPrefix := tb.Str(pairGroupPath).Str(groupName).Str(" pair ").Str(pairName).String()
	srcLeaf := tb.Reset().Str(pairPrefix).Str(" source").String()
	dstLeaf := tb.Reset().Str(pairPrefix).Str(" destination").String()

	srcRaw, _ := fields["source"].(string)
	if srcRaw == "" {
		return AddressPair{}, opererr.New(
			tb.Reset().Str(pairPrefix).Str(" is missing mandatory source").String(),
			"Every pair in an address-pair-group must declare both source and destination addresses or prefixes.",
			tb.Reset().Str("set ").Str(srcLeaf).Str(" <prefix>").String(),
		)
	}
	dstRaw, _ := fields["destination"].(string)
	if dstRaw == "" {
		return AddressPair{}, opererr.New(
			tb.Reset().Str(pairPrefix).Str(" is missing mandatory destination").String(),
			"Every pair in an address-pair-group must declare both source and destination addresses or prefixes.",
			tb.Reset().Str("set ").Str(dstLeaf).Str(" <prefix>").String(),
		)
	}

	srcPrefix, srcHostBits, err := Classify(srcLeaf, srcRaw)
	if err != nil {
		return AddressPair{}, err
	}
	if srcPrefix.Addr().Is4In6() {
		return AddressPair{}, opererr.New(
			tb.Reset().Str(srcLeaf).Byte(' ').Quoted(srcRaw).Str(" is an IPv4-mapped IPv6 address").String(),
			"Write a native IPv4 or IPv6 address or prefix.",
			tb.Reset().Str("set ").Str(srcLeaf).Byte(' ').Addr(srcPrefix.Addr().Unmap()).String(),
		)
	}
	if srcHostBits {
		return AddressPair{}, HostBitsError(srcLeaf, srcRaw, srcPrefix, false)
	}

	dstPrefix, dstHostBits, err := Classify(dstLeaf, dstRaw)
	if err != nil {
		return AddressPair{}, err
	}
	if dstPrefix.Addr().Is4In6() {
		return AddressPair{}, opererr.New(
			tb.Reset().Str(dstLeaf).Byte(' ').Quoted(dstRaw).Str(" is an IPv4-mapped IPv6 address").String(),
			"Write a native IPv4 or IPv6 address or prefix.",
			tb.Reset().Str("set ").Str(dstLeaf).Byte(' ').Addr(dstPrefix.Addr().Unmap()).String(),
		)
	}
	if dstHostBits {
		return AddressPair{}, HostBitsError(dstLeaf, dstRaw, dstPrefix, false)
	}

	if srcPrefix.Addr().Is4() != dstPrefix.Addr().Is4() {
		return AddressPair{}, mixedPairFamilyError(groupName, pairName, srcRaw, dstRaw)
	}

	return AddressPair{
		Name: pairName,
		Src:  srcPrefix.Masked(),
		Dst:  dstPrefix.Masked(),
	}, nil
}

// mixedPairFamilyError builds the operator refusal when one address-pair entry
// combines an IPv4 source with an IPv6 destination or vice versa.
func mixedPairFamilyError(groupName, pairName, srcRaw, dstRaw string) error {
	var tb textbuf.Buffer
	problem := tb.Str(pairGroupPath).Str(groupName).Str(" pair ").Str(pairName).
		Str(" mixes IPv4 and IPv6 (source ").Str(srcRaw).Str(", destination ").Str(dstRaw).Byte(')').String()
	why := "Each pair in an address-pair-group must use the same IP address family for both source and destination."
	fix := tb.Reset().Str("align source and destination in ").Str(pairGroupPath).Str(groupName).
		Str(" pair ").Str(pairName).Str(" to both IPv4 or both IPv6").String()
	return opererr.New(problem, why, fix)
}

// pairGroupEmptyInvertError builds the Decision 10a refusal when an empty
// static address-pair-group sets invert yes.
func pairGroupEmptyInvertError(name string) error {
	var tb textbuf.Buffer
	problem := tb.Str(pairGroupPath).Str(name).Str(" cannot invert an empty address-pair-group").String()
	why := "Inverting an empty address-pair-group would match every packet (empty source data must never yield a universal match)."
	fix := tb.Reset().Str("delete ").Str(pairGroupPath).Str(name).Str(" invert, or add pair entries to ").Str(pairGroupPath).Str(name).String()
	return opererr.New(problem, why, fix)
}

// pairGroupExternalInvertError builds the Decision 13 refusal when an external
// address-pair-group sets invert yes.
func pairGroupExternalInvertError(name, sourceNode string) error {
	var tb textbuf.Buffer
	problem := tb.Str(pairGroupPath).Str(name).Str(" combines invert yes with ").Str(sourceNode).String()
	why := "An external set starts empty in the kernel; Linux nf_tables negated set lookup (NFT_LOOKUP_F_INV) matches every packet when a set is empty and provides no atomic packet-path check for set->nelems > 0."
	fix := tb.Reset().Str("delete ").Str(pairGroupPath).Str(name).Str(" invert, or replace ").Str(sourceNode).Str(" with static pair entries").String()
	return opererr.New(problem, why, fix)
}

// OnlyEmptyPairError reports a consumer leaf-list naming only empty static
// address-pair-groups.
func OnlyEmptyPairError(leaf string, names []string) error {
	var tb textbuf.Buffer
	tb.Str(leaf).Str(" names only empty address-pair-groups: ")
	for i, name := range names {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Byte('@').Str(name)
	}
	problem := tb.String()
	why := "An empty address-pair-group holds no (source, destination) pairs and would match nothing."
	fix := tb.Reset().Str("set ").Str(pairGroupPath).Str(names[0]).Str(" pair <id> { source <cidr>; destination <cidr>; }, or delete ").Str(leaf).String()
	return opererr.New(problem, why, fix)
}

// CheckNestedAddressPairs refuses any pair in pairs that duplicates or sits
// inside another pair of the same IP family (both source and destination
// contained in the other pair). Linux nft_pipapo_insert rejects nested or
// duplicate elements in concatenated interval sets with ENOTEMPTY / EEXIST.
func CheckNestedAddressPairs(groupName string, pairs []AddressPair) error {
	if outer, inner, found := findNestedAddressPair(pairs); found {
		return nestedAddressPairError(groupName, outer, inner)
	}
	return nil
}

func findNestedAddressPair(pairs []AddressPair) (AddressPair, AddressPair, bool) {
	if len(pairs) < 2 {
		return AddressPair{}, AddressPair{}, false
	}
	sorted := make([]AddressPair, len(pairs))
	for i, p := range pairs {
		sorted[i] = AddressPair{
			Name: p.Name,
			Src:  p.Src.Masked(),
			Dst:  p.Dst.Masked(),
		}
	}
	slices.SortFunc(sorted, compareAddressPair)
	for i := range sorted {
		outer := sorted[i]
		for j := i + 1; j < len(sorted); j++ {
			inner := sorted[j]
			if !prefixContains(outer.Src, inner.Src) {
				break
			}
			if prefixContains(outer.Dst, inner.Dst) {
				return outer, inner, true
			}
		}
	}
	return AddressPair{}, AddressPair{}, false
}

func compareAddressPair(a, b AddressPair) int {
	if c := a.Src.Addr().Compare(b.Src.Addr()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Src.Bits(), b.Src.Bits()); c != 0 {
		return c
	}
	if c := a.Dst.Addr().Compare(b.Dst.Addr()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Dst.Bits(), b.Dst.Bits()); c != 0 {
		return c
	}
	return cmp.Compare(a.Name, b.Name)
}

func prefixContains(outer, inner netip.Prefix) bool {
	if outer.Bits() > inner.Bits() {
		return false
	}
	return outer.Overlaps(inner)
}

// nestedAddressPairError builds the operator refusal when one pair in a policy
// address-pair-group duplicates or sits completely inside another pair.
func nestedAddressPairError(groupName string, outer, inner AddressPair) error {
	var tb textbuf.Buffer
	relation := " sits inside "
	if outer.Src == inner.Src {
		if outer.Dst == inner.Dst {
			relation = " duplicates "
		}
	}
	tb.Str(pairGroupPath).Str(groupName).Byte(' ')
	appendAddressPairDesc(&tb, inner)
	tb.Str(relation)
	appendAddressPairDesc(&tb, outer)
	problem := tb.String()

	why := "Linux kernel concatenated interval sets reject a pair that duplicates or sits inside another pair in the same address-pair-group."

	var fix string
	if inner.Name == "" {
		fix = tb.Reset().Str("remove the nested pair (").Prefix(inner.Src).Str(" -> ").Prefix(inner.Dst).
			Str(") from ").Str(pairGroupPath).Str(groupName).String()
	} else {
		fix = tb.Reset().Str("delete ").Str(pairGroupPath).Str(groupName).Str(" pair ").Str(inner.Name).String()
	}
	return opererr.New(problem, why, fix)
}

func appendAddressPairDesc(tb *textbuf.Buffer, p AddressPair) {
	if p.Name == "" {
		tb.Str("pair (")
	} else {
		tb.Str("pair ").Str(p.Name).Str(" (")
	}
	tb.Prefix(p.Src).Str(" -> ").Prefix(p.Dst).Byte(')')
}
