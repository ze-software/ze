// Design: docs/architecture/firewall/README.md -- Policy group set lowering and family narrowing
// Related: config.go -- ParseFirewallConfig lowers policy group matches through these helpers
// Related: doctor_overlap.go -- Overlap check inspects GroupName on generated address sets

package firewall

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Generated kernel set name prefixes and empty-set names for policy groups.
// Prefixes are distinct from irr_v4_/irr_v6_ so policy group sets never collide
// with plugin-provided sets.
const (
	GroupSetPrefixIPv4      = policygroup.GroupSetPrefixIPv4
	GroupSetPrefixIPv6      = policygroup.GroupSetPrefixIPv6
	GroupSetPrefixIPv4Pair  = policygroup.GroupSetPrefixIPv4Pair
	GroupSetPrefixIPv6Pair  = policygroup.GroupSetPrefixIPv6Pair
	GroupSetPrefixPort      = "pgp_"
	GroupSetPrefixInterface = "pgi_"
	GroupSetPrefixHash      = policygroup.GroupSetPrefixHash
	groupSetPrefixMixedIPv4 = "pg4m_"
	groupSetPrefixMixedIPv6 = "pg6m_"

	// EmptySetNameIPv4 and EmptySetNameIPv6 name the empty interval sets used
	// when an address leaf resolves to nobody or an empty complement. The
	// double underscore cannot collide with pg4_<name> or pg6_<name> because
	// policygroup.ValidName requires a leading ASCII letter or digit.
	EmptySetNameIPv4 = "pg4__empty"
	EmptySetNameIPv6 = "pg6__empty"
)

// maxSetElements caps the expanded member count of one generated firewall set
// or anonymous mixed-list interval set per family.
const maxSetElements = 65536

const (
	familyLabelIPv4     = "ipv4"
	familyLabelIPv6     = "ipv6"
	policyGroupPath     = "policy address-group "
	policyPairGroupPath = "policy address-pair-group "
	leafSourceAddr      = "source-address"
	leafDestAddr        = "destination-address"
	leafSrcDstAddr      = "source-destination-address"
	tokenNone           = "none"
	kindGroup           = "group"
	kindLiteral         = "literal"
	kindPacketSet       = "packet-set"
)

// GroupSetName returns the deterministic kernel set name for a policy group
// reference in a table. When prefix+groupName exceeds the 255-byte kernel
// limit (ValidateName), it falls back to pgh_<sha256-hex(kind\x00family\x00name)>.
func GroupSetName(kind, family, groupName string) string {
	var prefix string
	switch kind {
	case policygroup.KindAddress:
		v4, v6 := policygroup.SetNames(groupName)
		if family == familyLabelIPv6 {
			return v6
		}
		return v4
	case policygroup.KindAddressPair:
		v4, v6 := policygroup.PairSetNames(groupName)
		if family == familyLabelIPv6 {
			return v6
		}
		return v4
	case policygroup.KindPort:
		prefix = GroupSetPrefixPort
	case policygroup.KindInterface:
		prefix = GroupSetPrefixInterface
	default:
		prefix = GroupSetPrefixHash
	}
	var tb textbuf.Buffer
	candidate := tb.Str(prefix).Str(groupName).String()
	if len(candidate) <= maxNameLen {
		return candidate
	}
	tb.Reset().Str(kind).Byte(0).Str(family).Byte(0).Str(groupName)
	sum := sha256.Sum256(tb.Bytes())
	return GroupSetPrefixHash + hex.EncodeToString(sum[:])
}

// EmptyGroupSetName returns the table-local empty interval set name for the
// given address family.
func EmptyGroupSetName(isV6 bool) string {
	if isV6 {
		return EmptySetNameIPv6
	}
	return EmptySetNameIPv4
}

// EmptyAddressSet returns an empty interval Set for the given address family.
// Looking up any address in an empty nftables interval set evaluates to false,
// preserving the rule's position and counters while matching nobody.
func EmptyAddressSet(isV6 bool) Set {
	setType := SetTypeIPv4
	if isV6 {
		setType = SetTypeIPv6
	}
	return Set{
		Name:  EmptyGroupSetName(isV6),
		Type:  setType,
		Flags: SetFlagInterval,
	}
}

// BuildAddressGroupSet constructs the table-local interval Set for one address
// family of a policy address-group. Overlapping prefixes are retained in
// Set.Elements so doctor_overlap.go can report them while the kernel backend
// coalesces them into half-open intervals.
func BuildAddressGroupSet(groupName string, isV6 bool, prefixes []netip.Prefix) (Set, error) {
	if len(prefixes) > maxSetElements {
		return Set{}, expandedSetCapError(policyGroupPath+groupName, groupName, len(prefixes))
	}
	family := familyLabelIPv4
	setType := SetTypeIPv4
	if isV6 {
		family = familyLabelIPv6
		setType = SetTypeIPv6
	}
	elems := make([]SetElement, len(prefixes))
	for i, p := range prefixes {
		elems[i] = SetElement{Value: p.String()}
	}
	sort.Slice(elems, func(i, j int) bool { return elems[i].Value < elems[j].Value })
	return Set{
		Name:      GroupSetName(policygroup.KindAddress, family, groupName),
		Type:      setType,
		Flags:     SetFlagInterval,
		GroupName: groupName,
		Elements:  elems,
	}, nil
}

// BuildPortGroupSet constructs the table-local inet-service Set for a policy
// port-group. SetFlagInterval is set only when at least one entry is a range
// (Lo != Hi).
func BuildPortGroupSet(groupName string, ranges []policygroup.PortRange) (Set, error) {
	if len(ranges) > maxSetElements {
		var tb textbuf.Buffer
		return Set{}, opererr.New(
			tb.Str("policy port-group ").Str(groupName).Str(" expands to ").Int(int64(len(ranges))).Str(" entries").String(),
			tb.Reset().Str("One firewall set holds at most ").Int(maxSetElements).Str(" entries.").String(),
			tb.Reset().Str("split policy port-group ").Str(groupName).Str(" into smaller port groups").String(),
		)
	}
	var flags SetFlags
	elems := make([]SetElement, len(ranges))
	var tb textbuf.Buffer
	for i, r := range ranges {
		if r.Lo != r.Hi {
			flags |= SetFlagInterval
			elems[i] = SetElement{Value: tb.Reset().Uint16(r.Lo).Byte('-').Uint16(r.Hi).String()}
			continue
		}
		elems[i] = SetElement{Value: tb.Reset().Uint16(r.Lo).String()}
	}
	return Set{
		Name:      GroupSetName(policygroup.KindPort, "", groupName),
		Type:      SetTypeInetService,
		Flags:     flags,
		GroupName: groupName,
		Elements:  elems,
	}, nil
}

// BuildInterfaceGroupSet constructs the table-local ifname Set for a policy
// interface-group. Elements are sorted for deterministic reload comparison.
func BuildInterfaceGroupSet(groupName string, names []string) (Set, error) {
	if len(names) > maxSetElements {
		var tb textbuf.Buffer
		return Set{}, opererr.New(
			tb.Str("policy interface-group ").Str(groupName).Str(" has ").Int(int64(len(names))).Str(" entries").String(),
			tb.Reset().Str("One firewall set holds at most ").Int(maxSetElements).Str(" entries.").String(),
			tb.Reset().Str("split policy interface-group ").Str(groupName).Str(" into smaller interface groups").String(),
		)
	}
	sorted := slices.Clone(names)
	slices.Sort(sorted)
	elems := make([]SetElement, len(sorted))
	for i, name := range sorted {
		elems[i] = SetElement{Value: name}
	}
	return Set{
		Name:      GroupSetName(policygroup.KindInterface, "", groupName),
		Type:      SetTypeIfname,
		GroupName: groupName,
		Elements:  elems,
	}, nil
}

// CollapsePrefixes returns a minimal sorted slice of non-overlapping canonical
// CIDR prefixes for one address family by dropping duplicates and prefixes
// covered by a wider prefix. Adjacent prefixes remain distinct.
func CollapsePrefixes(prefixes []netip.Prefix) []netip.Prefix {
	if len(prefixes) == 0 {
		return nil
	}
	ordered := make([]netip.Prefix, len(prefixes))
	for i, p := range prefixes {
		ordered[i] = p.Masked()
	}
	slices.SortFunc(ordered, func(a, b netip.Prefix) int {
		if cmp := a.Addr().Compare(b.Addr()); cmp != 0 {
			return cmp
		}
		return a.Bits() - b.Bits()
	})
	out := make([]netip.Prefix, 0, len(ordered))
	out = append(out, ordered[0])
	for _, p := range ordered[1:] {
		if out[len(out)-1].Contains(p.Addr()) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// TableSetCollector deduplicates table-local sets generated from policy groups
// and refuses any generated-name collision between distinct origins (including
// plugin-provided IRR sets).
// NOT safe for concurrent use; one collector is created per parsed table.
type TableSetCollector struct {
	origins map[string]string
	sets    []Set
}

// NewTableSetCollector returns an empty collector for one table's sets.
func NewTableSetCollector() *TableSetCollector {
	return &TableSetCollector{
		origins: make(map[string]string),
	}
}

// Add registers set s under origin. Calling Add again with the same name and
// origin reuses the existing set; a different origin is refused with both
// origins and a rename fix.
func (c *TableSetCollector) Add(s Set, origin string) error {
	if existing, ok := c.origins[s.Name]; ok {
		if existing == origin {
			return nil
		}
		return setNameCollisionError(s.Name, existing, origin)
	}
	c.origins[s.Name] = origin
	c.sets = append(c.sets, s)
	return nil
}

// ReserveProvided records a plugin-provided set name (such as irr_v4_* or
// irr_v6_*) so any collision with a generated policy-group set name is
// refused before apply.
func (c *TableSetCollector) ReserveProvided(setName string) error {
	origin := "provided set " + setName
	if existing, ok := c.origins[setName]; ok {
		if existing == origin {
			return nil
		}
		return setNameCollisionError(setName, existing, origin)
	}
	c.origins[setName] = origin
	return nil
}

// Sets returns the collected sets in deterministic insertion order.
func (c *TableSetCollector) Sets() []Set {
	return c.sets
}

func setNameCollisionError(setName, firstOrigin, secondOrigin string) error {
	var tb textbuf.Buffer
	problem := tb.Str("generated firewall set name ").Quoted(setName).Str(" collides between ").
		Str(firstOrigin).Str(" and ").Str(secondOrigin).String()
	why := "Each kernel set in one firewall table must have a distinct name."
	fix := tb.Reset().Str("rename one of the conflicting groups so generated set names do not collide on ").Str(setName).String()
	return opererr.New(problem, why, fix)
}

// ResolvedAddressLeaf holds the parsed and resolved representation of one
// present source-address or destination-address leaf before family narrowing
// and lowering.
type ResolvedAddressLeaf struct {
	Present       bool
	Leaf          string
	LiteralOnly   bool
	IsLoneGroup   bool
	LoneGroupName string
	IsNobodyOnly  bool
	HasSourced    bool
	SourcedGroups []string
	HasDynamic    bool
	DynamicGroups []policygroup.PacketSetSpec
	HasOrdinaryV4 bool
	HasOrdinaryV6 bool
	HasIPv4       bool
	HasIPv6       bool
	IPv4          []netip.Prefix
	IPv6          []netip.Prefix
	IntervalsV4   []policygroup.AddrInterval
	IntervalsV6   []policygroup.AddrInterval
	Resolution    policygroup.Resolution
}

// UsesGroupOrNone reports whether the leaf carries any @group reference or
// explicit none keyword (rather than literal prefixes/hosts alone).
func (l *ResolvedAddressLeaf) UsesGroupOrNone() bool {
	if l == nil {
		return false
	}
	return l.Present && !l.LiteralOnly
}

// ResolveAddressLeaf validates and resolves one present address leaf-list
// (source-address or destination-address). Literal-only lists keep
// ParseAddressList unchanged; lists containing @group or none enforce the
// 128 written-member cap, validate the literal subset through ParseAddressList,
// and expand groups via policygroup.ResolveStatic.
func ResolveAddressLeaf(leaf string, members []string, groups policygroup.Lookup) (ResolvedAddressLeaf, error) {
	if isLiteralOnlyAddressList(members) {
		prefixes, err := ParseAddressList(leaf, members)
		if err != nil {
			return ResolvedAddressLeaf{}, err
		}
		res := ResolvedAddressLeaf{
			Present:     true,
			Leaf:        leaf,
			LiteralOnly: true,
		}
		if prefixes[0].Addr().Is4() {
			res.HasIPv4 = true
			res.IPv4 = prefixes
		} else {
			res.HasIPv6 = true
			res.IPv6 = prefixes
		}
		return res, nil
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
	if len(literals) > 0 {
		if _, err := ParseAddressList(leaf, literals); err != nil {
			return ResolvedAddressLeaf{}, err
		}
	}

	resolved, err := policygroup.ResolveStatic(leaf, members, groups)
	if err != nil {
		return ResolvedAddressLeaf{}, err
	}

	out := ResolvedAddressLeaf{
		Present:    true,
		Leaf:       leaf,
		IPv4:       resolved.IPv4,
		IPv6:       resolved.IPv6,
		Resolution: resolved,
	}
	if len(members) == 1 {
		if name, ok := strings.CutPrefix(members[0], "@"); ok {
			out.IsLoneGroup = true
			out.LoneGroupName = name
		}
	}

	hasNonempty := false
	for _, c := range resolved.Values {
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

func isLiteralOnlyAddressList(members []string) bool {
	if len(members) == 0 {
		return true
	}
	for _, m := range members {
		if m == tokenNone {
			return false
		}
		if strings.HasPrefix(m, "@") {
			return false
		}
	}
	return true
}

// FamilyConstraint records which IP families a firewall term can match, and
// the reason a disallowed family is excluded (table family, single-family
// match/action, or single-family peer address predicate).
type FamilyConstraint struct {
	AllowV4    bool
	AllowV6    bool
	NoV4Reason string
	NoV6Reason string
}

// TermFamilyConstraint derives the allowed IP families for one term from its
// enclosing table family and its non-address matches and actions.
func TermFamilyConstraint(tableName string, tableFamily TableFamily, matches []Match, actions []Action) FamilyConstraint {
	var c FamilyConstraint
	var tb textbuf.Buffer
	switch tableFamily {
	case FamilyInet:
		c.AllowV4 = true
		c.AllowV6 = true
	case FamilyIP:
		c.AllowV4 = true
		c.NoV6Reason = tb.Str("table ").Str(tableName).Str(" (family ip)").String()
	case FamilyIP6:
		c.AllowV6 = true
		c.NoV4Reason = tb.Str("table ").Str(tableName).Str(" (family ip6)").String()
	case familyUnknown, FamilyARP, FamilyBridge, FamilyNetdev:
		reason := tb.Str("table ").Str(tableName).Str(" (family ").Str(tableFamily.String()).Byte(')').String()
		c.NoV4Reason = reason
		c.NoV6Reason = reason
	}

	for _, m := range matches {
		switch m.(type) {
		case MatchICMPType:
			c.disallowV6("icmp-type match (IPv4 only)")
		case MatchDSCP:
			c.disallowV6("dscp match (IPv4 only)")
		case MatchICMPv6Type:
			c.disallowV4("icmpv6-type match (IPv6 only)")
		case MatchHopLimit:
			c.disallowV4("hop-limit match (IPv6 only)")
		}
	}

	for _, a := range actions {
		switch v := a.(type) {
		case SNAT:
			if v.Address.IsValid() {
				if v.Address.Is4() {
					c.disallowV6("snat action (IPv4 target)")
				} else {
					c.disallowV4("snat action (IPv6 target)")
				}
			}
		case DNAT:
			if v.Address.IsValid() {
				if v.Address.Is4() {
					c.disallowV6("dnat action (IPv4 target)")
				} else {
					c.disallowV4("dnat action (IPv6 target)")
				}
			}
		case TProxy:
			if v.Address.IsValid() {
				if v.Address.Is4() {
					c.disallowV6("tproxy action (IPv4 target)")
				} else {
					c.disallowV4("tproxy action (IPv6 target)")
				}
			}
		case AddToGroup:
			switch v.Family {
			case FamilyIP:
				c.disallowV6("add-to-group @" + v.Group + " (IPv4 dynamic group)")
			case FamilyIP6:
				c.disallowV4("add-to-group @" + v.Group + " (IPv6 dynamic group)")
			case familyUnknown, FamilyInet, FamilyARP, FamilyBridge, FamilyNetdev:
			}
		}
	}
	return c
}

func (c *FamilyConstraint) disallowV4(reason string) {
	c.AllowV4 = false
	if c.NoV4Reason == "" {
		c.NoV4Reason = reason
	}
}

func (c *FamilyConstraint) disallowV6(reason string) {
	c.AllowV6 = false
	if c.NoV6Reason == "" {
		c.NoV6Reason = reason
	}
}

func narrowConstraintByPeer(base FamilyConstraint, peer *ResolvedAddressLeaf, peerLeaf string) FamilyConstraint {
	if peer == nil {
		return base
	}
	if !peer.Present {
		return base
	}
	if peer.IsNobodyOnly {
		return base
	}
	out := base
	if !peer.HasIPv4 {
		out.disallowV4(peerLeaf + " (IPv6 only)")
	}
	if !peer.HasIPv6 {
		out.disallowV6(peerLeaf + " (IPv4 only)")
	}
	return out
}

// ResolveTermAddressFamilies checks every nonempty group contribution and
// literal against the term's narrowed effective family set (Decision 3: a
// nonempty group with no representation in the narrowed family set is refused
// even beside usable literals or mixed groups) and returns the surviving IPv4
// and IPv6 flags.
func ResolveTermAddressFamilies(base FamilyConstraint, src, dst *ResolvedAddressLeaf) (surviveV4, surviveV6 bool, err error) {
	return resolveTermAddressAndPairFamilies(base, src, dst, nil)
}

// resolveTermAddressAndPairFamilies checks source-address, destination-address,
// and source-destination-address leaves against the term's narrowed effective
// family set (Decision 3) and returns the surviving IPv4 and IPv6 flags.
func resolveTermAddressAndPairFamilies(base FamilyConstraint, src, dst *ResolvedAddressLeaf, pair *resolvedPairLeaf) (surviveV4, surviveV6 bool, err error) {
	var empty ResolvedAddressLeaf
	if src == nil {
		src = &empty
	}
	if dst == nil {
		dst = &empty
	}
	var emptyPair resolvedPairLeaf
	if pair == nil {
		pair = &emptyPair
	}
	if !src.Present {
		if !dst.Present {
			if !pair.Present {
				return base.AllowV4, base.AllowV6, nil
			}
		}
	}

	srcConstraint := narrowConstraintByPair(narrowConstraintByPeer(base, dst, leafDestAddr), pair)
	dstConstraint := narrowConstraintByPair(narrowConstraintByPeer(base, src, leafSourceAddr), pair)
	pairConstraint := narrowConstraintByPeer(narrowConstraintByPeer(base, src, leafSourceAddr), dst, leafDestAddr)

	if src.Present {
		if err := checkLeafAgainstConstraint(src, srcConstraint); err != nil {
			return false, false, err
		}
	}
	if dst.Present {
		if err := checkLeafAgainstConstraint(dst, dstConstraint); err != nil {
			return false, false, err
		}
	}
	if pair.Present {
		if err := checkPairLeafAgainstConstraint(pair, pairConstraint); err != nil {
			return false, false, err
		}
	}

	surviveV4 = base.AllowV4
	surviveV6 = base.AllowV6
	if src.Present {
		surviveV4 = surviveV4 && src.HasIPv4
		surviveV6 = surviveV6 && src.HasIPv6
	}
	if dst.Present {
		surviveV4 = surviveV4 && dst.HasIPv4
		surviveV6 = surviveV6 && dst.HasIPv6
	}
	if pair.Present {
		surviveV4 = surviveV4 && pair.HasIPv4
		surviveV6 = surviveV6 && pair.HasIPv6
	}

	if !surviveV4 {
		if !surviveV6 {
			return false, false, noSurvivingFamilyWithPairError(base, src, dst, pair)
		}
	}

	// Preserve the inet IPv4+IPv6 twin whenever a sourced address-group participates
	// so future refreshes that add or remove a family never drop or rename the twin.
	if src.HasSourced || dst.HasSourced {
		if base.AllowV4 && leafCanEmitFamily(src, false) && leafCanEmitFamily(dst, false) && pairLeafCanEmitFamily(pair, false) {
			surviveV4 = true
		}
		if base.AllowV6 && leafCanEmitFamily(src, true) && leafCanEmitFamily(dst, true) && pairLeafCanEmitFamily(pair, true) {
			surviveV6 = true
		}
	}
	return surviveV4, surviveV6, nil
}

func leafCanEmitFamily(leaf *ResolvedAddressLeaf, isV6 bool) bool {
	if !leaf.Present {
		return true
	}
	if leaf.IsNobodyOnly {
		return true
	}
	if leaf.HasSourced {
		return true
	}
	if isV6 {
		return leaf.HasIPv6
	}
	return leaf.HasIPv4
}

func checkLeafAgainstConstraint(leaf *ResolvedAddressLeaf, constraint FamilyConstraint) error {
	if leaf.LiteralOnly {
		if leaf.HasIPv4 {
			if !constraint.AllowV4 {
				return incompatibleLiteralError(leaf.Leaf, DisplayPrefixList(leaf.IPv4), "IPv4", constraint.NoV4Reason)
			}
		}
		if leaf.HasIPv6 {
			if !constraint.AllowV6 {
				return incompatibleLiteralError(leaf.Leaf, DisplayPrefixList(leaf.IPv6), "IPv6", constraint.NoV6Reason)
			}
		}
		return nil
	}
	if leaf.IsNobodyOnly {
		if constraint.AllowV4 {
			return nil
		}
		if constraint.AllowV6 {
			return nil
		}
		reason := constraint.NoV4Reason
		if reason == "" {
			reason = constraint.NoV6Reason
		}
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(leaf.Leaf).Str(" has no usable IP family in ").Str(reason).String(),
			"An address match requires an IPv4 or IPv6 packet header.",
			tb.Reset().Str("move the term to a table of family ip, ip6, or inet, or delete ").Str(leaf.Leaf).String(),
		)
	}
	for _, c := range leaf.Resolution.Values {
		switch c.Kind {
		case kindGroup, kindPacketSet:
			v4OK := constraint.AllowV4 && c.HasIPv4
			v6OK := constraint.AllowV6 && c.HasIPv6
			if v4OK {
				continue
			}
			if v6OK {
				continue
			}
			groupName := strings.TrimPrefix(c.Token, "@")
			return incompatibleGroupError(leaf.Leaf, groupName, c.HasIPv4, c.HasIPv6, constraint)
		case kindLiteral:
			if c.HasIPv4 {
				if !constraint.AllowV4 {
					return incompatibleLiteralError(leaf.Leaf, c.Token, familyNameIPv4, constraint.NoV4Reason)
				}
			}
			if c.HasIPv6 {
				if !constraint.AllowV6 {
					return incompatibleLiteralError(leaf.Leaf, c.Token, familyNameIPv6, constraint.NoV6Reason)
				}
			}
		}
	}
	return nil
}

func incompatibleGroupError(leaf, groupName string, hasV4, hasV6 bool, constraint FamilyConstraint) error {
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
	problem := tb.Str(leaf).Str(" names @").Str(groupName).Str(" (").Str(haveDesc).Str(" only), which has no ").Str(needFamily).Str(" members").String()
	why := tb.Reset().Str(reason).Str(" excludes that address family, and an incompatible group is refused even beside usable members.").String()
	fix := tb.Reset().Str("add ").Str(needFamily).Str(" members to policy address-group ").Str(groupName).
		Str(", move the term to a compatible table or term, or delete ").Str(leaf).Str(" @").Str(groupName).String()
	return opererr.New(problem, why, fix)
}

func incompatibleLiteralError(leaf, literal, litFamily, reason string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" member ").Quoted(literal).Str(" is ").Str(litFamily).Str(", which conflicts with ").Str(reason).String()
	why := tb.Reset().Str(reason).Str(" excludes ").Str(litFamily).Str(" packets on this term.").String()
	fix := tb.Reset().Str("move the term to a compatible table or term, or delete ").Str(leaf).Byte(' ').Str(literal).String()
	return opererr.New(problem, why, fix)
}

func noSurvivingFamilyError(base FamilyConstraint, src, dst *ResolvedAddressLeaf) error {
	var tb textbuf.Buffer
	if src.Present {
		if dst.Present {
			return opererr.New(
				"source-address and destination-address share no common IP address family",
				"A single packet cannot have an IPv4 address on one side and an IPv6 address on the other.",
				"align source-address and destination-address to the same family, or split the rule into separate terms",
			)
		}
	}
	leaf := src.Leaf
	if !src.Present {
		leaf = dst.Leaf
	}
	reason := base.NoV4Reason
	if reason == "" {
		reason = base.NoV6Reason
	}
	return opererr.New(
		tb.Str(leaf).Str(" has no usable address for ").Str(reason).String(),
		"No address family survives the table and term constraints.",
		tb.Reset().Str("move the term to a compatible table or update ").Str(leaf).String(),
	)
}

// LowerAddressLeafForFamily lowers a resolved address leaf for one surviving
// IP family (IPv4 or IPv6), registering any required named or empty sets into
// sets and returning the resulting Match.
func LowerAddressLeafForFamily(leaf *ResolvedAddressLeaf, isSource, isV6 bool, sets *TableSetCollector) (Match, error) {
	return LowerAddressLeafForFamilyInTerm("", "", "", leaf, isSource, isV6, sets)
}

// LowerAddressLeafForFamilyInTerm lowers a resolved address leaf within a
// specific (table, chain, term) context so mixed lists containing sourced
// address-groups receive deterministic private named interval sets.
func LowerAddressLeafForFamilyInTerm(tableName, chainName, termName string, leaf *ResolvedAddressLeaf, isSource, isV6 bool, sets *TableSetCollector) (Match, error) {
	if leaf.HasSourced {
		return lowerSourcedAddressLeaf(tableName, chainName, termName, leaf, isSource, isV6, sets)
	}
	field := SetFieldDestAddr
	if isSource {
		field = SetFieldSourceAddr
	}
	prefixes := leaf.IPv4
	familyName := familyLabelIPv4
	if isV6 {
		prefixes = leaf.IPv6
		familyName = familyLabelIPv6
	}

	if leaf.LiteralOnly {
		if isSource {
			return MatchSourceAddress{Prefixes: prefixes}, nil
		}
		return MatchDestinationAddress{Prefixes: prefixes}, nil
	}

	if len(prefixes) == 0 {
		emptySet := EmptyAddressSet(isV6)
		if err := sets.Add(emptySet, "empty address match ("+familyName+")"); err != nil {
			return nil, err
		}
		return MatchInSet{SetName: emptySet.Name, MatchField: field}, nil
	}

	if leaf.IsLoneGroup {
		set, err := BuildAddressGroupSet(leaf.LoneGroupName, isV6, prefixes)
		if err != nil {
			return nil, err
		}
		origin := policyGroupPath + leaf.LoneGroupName + " (" + familyName + ")"
		if err := sets.Add(set, origin); err != nil {
			return nil, err
		}
		return MatchInSet{SetName: set.Name, MatchField: field}, nil
	}

	collapsed := CollapsePrefixes(prefixes)
	if len(collapsed) > maxSetElements {
		return nil, mixedListCapError(leaf, len(collapsed))
	}
	if isSource {
		return MatchSourceAddress{Prefixes: collapsed}, nil
	}
	return MatchDestinationAddress{Prefixes: collapsed}, nil
}

func expandedSetCapError(subject, groupName string, count int) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(subject).Str(" expands to ").Int(int64(count)).Str(" prefixes").String(),
		tb.Reset().Str("One firewall set holds at most ").Int(maxSetElements).Str(" prefixes per address family.").String(),
		tb.Reset().Str("split policy address-group ").Str(groupName).Str(" into smaller groups").String(),
	)
}

func mixedListCapError(leaf *ResolvedAddressLeaf, count int) error {
	var groupNames []string
	for _, c := range leaf.Resolution.Values {
		if c.Kind != kindGroup {
			continue
		}
		name := strings.TrimPrefix(c.Token, "@")
		if !slices.Contains(groupNames, name) {
			groupNames = append(groupNames, name)
		}
	}
	var tb textbuf.Buffer
	problem := tb.Str(leaf.Leaf).Str(" expands to ").Int(int64(count)).Str(" prefixes").String()
	why := tb.Reset().Str("One address match holds at most ").Int(maxSetElements).Str(" expanded prefixes per address family.").String()
	tb.Reset()
	if len(groupNames) > 0 {
		tb.Str("split policy address-group ").Str(strings.Join(groupNames, ", ")).Str(" across separate terms")
	} else {
		tb.Str("split ").Str(leaf.Leaf).Str(" across separate terms")
	}
	return opererr.New(problem, why, tb.String())
}

// ResolvePortMatch resolves a scalar source-port or destination-port leaf
// through policygroup.ResolvePort. Literal specs lower to MatchSourcePort /
// MatchDestinationPort; @group references register a shared inet-service Set
// in sets and return MatchInSet.
func ResolvePortMatch(leaf, value string, isSource bool, groups policygroup.Lookup, sets *TableSetCollector) (Match, error) {
	resolved, err := policygroup.ResolvePort(leaf, value, groups)
	if err != nil {
		return nil, err
	}
	if !resolved.IsGroup() {
		ranges := convertPortRanges(resolved.Ranges)
		if isSource {
			return MatchSourcePort{Ranges: ranges}, nil
		}
		return MatchDestinationPort{Ranges: ranges}, nil
	}
	set, err := BuildPortGroupSet(resolved.Group, resolved.Ranges)
	if err != nil {
		return nil, err
	}
	if err := sets.Add(set, "policy port-group "+resolved.Group); err != nil {
		return nil, err
	}
	field := SetFieldDestPort
	if isSource {
		field = SetFieldSourcePort
	}
	return MatchInSet{SetName: set.Name, MatchField: field}, nil
}

// ResolveInterfaceMatch resolves a scalar input-interface or output-interface
// leaf through policygroup.ResolveInterface. Literal names (including trailing
// '*' wildcards) lower to MatchInputInterface / MatchOutputInterface; @group
// references register a shared ifname Set in sets and return MatchInSet.
func ResolveInterfaceMatch(leaf, value string, isInput bool, groups policygroup.Lookup, sets *TableSetCollector) (Match, error) {
	resolved, err := policygroup.ResolveInterface(leaf, value, groups)
	if err != nil {
		return nil, err
	}
	if !resolved.IsGroup() {
		if isInput {
			return MatchInputInterface{Name: resolved.Name, Wildcard: resolved.Wildcard}, nil
		}
		return MatchOutputInterface{Name: resolved.Name, Wildcard: resolved.Wildcard}, nil
	}
	set, err := BuildInterfaceGroupSet(resolved.Group, resolved.Names)
	if err != nil {
		return nil, err
	}
	if err := sets.Add(set, "policy interface-group "+resolved.Group); err != nil {
		return nil, err
	}
	field := SetFieldOutputIface
	if isInput {
		field = SetFieldInputIface
	}
	return MatchInSet{SetName: set.Name, MatchField: field}, nil
}

func convertPortRanges(in []policygroup.PortRange) []PortRange {
	out := make([]PortRange, len(in))
	for i, r := range in {
		out[i] = PortRange{Lo: r.Lo, Hi: r.Hi}
	}
	return out
}
