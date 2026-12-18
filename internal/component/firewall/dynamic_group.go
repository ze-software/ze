// Design: docs/architecture/firewall/README.md -- Dynamic policy address-group lowering and validation
// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Single-table dynamic sets and jump stack bounds
// Related: policy_group.go -- Policy group set lowering and family narrowing
// Related: config.go -- ParseFirewallConfig lowers add-to-group and dynamic matches through these helpers
// Related: validate.go -- ValidateTables enforces single-table ownership, writer presence, and jump depth

package firewall

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	dynamicSourceNode = "dynamic"

	// maxJumpStackDepth mirrors Linux NFT_JUMP_STACK_SIZE = 16. Linux nf_tables
	// rejects chain nesting deeper than 16 jump/goto levels with EMLINK.
	maxJumpStackDepth = 16
)

// parseDynamicPacketSet validates and parses a policy address-group's dynamic
// presence container into a policygroup.PacketSetSpec. Registered with
// policygroup.RegisterPacketSetSource from register.go init().
func parseDynamicPacketSet(kind, name string, group map[string]any) (policygroup.PacketSetSpec, error) {
	var tb textbuf.Buffer
	if kind == policygroup.KindAddressPair {
		return policygroup.PacketSetSpec{}, opererr.New(
			tb.Str(policyPairGroupPath).Str(name).Str(" cannot use source ").Str(dynamicSourceNode).String(),
			"An address-pair-group supports static pair entries or an external set source, not packet-learned dynamic sets.",
			tb.Reset().Str("delete ").Str(policyPairGroupPath).Str(name).Byte(' ').Str(dynamicSourceNode).String(),
		)
	}
	raw, ok := group[dynamicSourceNode]
	if !ok {
		return policygroup.PacketSetSpec{}, opererr.New(
			tb.Str(policyGroupPath).Str(name).Str(" dynamic container is missing").String(),
			"A dynamic policy address-group requires family, timeout, and size.",
			tb.Reset().Str("set ").Str(policyGroupPath).Str(name).Str(" dynamic { family ipv4; timeout 60; size 4096; }").String(),
		)
	}
	dynMap, ok := raw.(map[string]any)
	if !ok {
		return policygroup.PacketSetSpec{}, opererr.New(
			tb.Str(policyGroupPath).Str(name).Str(" dynamic block is incomplete").String(),
			"A dynamic policy address-group requires family (ipv4 or ipv6), timeout (1..86400), and size (1..65536).",
			tb.Reset().Str("set ").Str(policyGroupPath).Str(name).Str(" dynamic { family ipv4; timeout 60; size 4096; }").String(),
		)
	}

	family, _ := dynMap["family"].(string)
	if family != familyLabelIPv4 && family != familyLabelIPv6 {
		return policygroup.PacketSetSpec{}, opererr.New(
			tb.Reset().Str(policyGroupPath).Str(name).Str(" dynamic family ").Quoted(family).Str(" is invalid").String(),
			"A dynamic policy address-group must declare family ipv4 or ipv6.",
			tb.Reset().Str("set ").Str(policyGroupPath).Str(name).Str(" dynamic family ipv4").String(),
		)
	}

	timeoutVal, err := parseDynamicUint32(name, "timeout", dynMap["timeout"], DynamicTimeoutMin, DynamicTimeoutMax, "60")
	if err != nil {
		return policygroup.PacketSetSpec{}, err
	}
	sizeVal, err := parseDynamicUint32(name, "size", dynMap["size"], DynamicSizeMin, DynamicSizeMax, "4096")
	if err != nil {
		return policygroup.PacketSetSpec{}, err
	}

	return policygroup.PacketSetSpec{
		Name:    name,
		Source:  dynamicSourceNode,
		Family:  family,
		Size:    sizeVal,
		Timeout: timeoutVal,
	}, nil
}

func parseDynamicUint32(groupName, leaf string, raw any, minVal, maxVal uint32, example string) (uint32, error) {
	var tb textbuf.Buffer
	if raw == nil {
		return 0, opererr.New(
			tb.Str(policyGroupPath).Str(groupName).Str(" dynamic ").Str(leaf).Str(" is required").String(),
			tb.Reset().Str("dynamic ").Str(leaf).Str(" must be between ").Uint(uint64(minVal)).Str(" and ").Uint(uint64(maxVal)).Byte('.').String(),
			tb.Reset().Str("set ").Str(policyGroupPath).Str(groupName).Str(" dynamic ").Str(leaf).Byte(' ').Str(example).String(),
		)
	}
	var parsed uint64
	switch v := raw.(type) {
	case string:
		n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return 0, opererr.New(
				tb.Reset().Str(policyGroupPath).Str(groupName).Str(" dynamic ").Str(leaf).Byte(' ').Quoted(v).Str(" is not a valid integer").String(),
				tb.Reset().Str("dynamic ").Str(leaf).Str(" must be an integer between ").Uint(uint64(minVal)).Str(" and ").Uint(uint64(maxVal)).Byte('.').String(),
				tb.Reset().Str("set ").Str(policyGroupPath).Str(groupName).Str(" dynamic ").Str(leaf).Byte(' ').Str(example).String(),
			)
		}
		parsed = n
	case int:
		if v < 0 {
			return 0, dynamicBoundsError(groupName, leaf, minVal, maxVal, example)
		}
		parsed = uint64(v)
	case int64:
		if v < 0 {
			return 0, dynamicBoundsError(groupName, leaf, minVal, maxVal, example)
		}
		parsed = uint64(v)
	case uint32:
		parsed = uint64(v)
	case uint64:
		parsed = v
	case float64:
		if v < 0 {
			return 0, dynamicBoundsError(groupName, leaf, minVal, maxVal, example)
		}
		if math.Trunc(v) != v {
			return 0, dynamicBoundsError(groupName, leaf, minVal, maxVal, example)
		}
		if v > float64(math.MaxUint32) {
			return 0, dynamicBoundsError(groupName, leaf, minVal, maxVal, example)
		}
		parsed = uint64(v)
	default:
		return 0, dynamicBoundsError(groupName, leaf, minVal, maxVal, example)
	}
	if parsed < uint64(minVal) {
		return 0, dynamicBoundsError(groupName, leaf, minVal, maxVal, example)
	}
	if parsed > uint64(maxVal) {
		return 0, dynamicBoundsError(groupName, leaf, minVal, maxVal, example)
	}
	return uint32(parsed), nil
}

func dynamicBoundsError(groupName, leaf string, minVal, maxVal uint32, example string) error {
	var tb textbuf.Buffer
	problem := tb.Str(policyGroupPath).Str(groupName).Str(" dynamic ").Str(leaf).Str(" is out of range ").
		Uint(uint64(minVal)).Str("..").Uint(uint64(maxVal)).String()
	why := tb.Reset().Str("dynamic ").Str(leaf).Str(" must be between ").Uint(uint64(minVal)).
		Str(" and ").Uint(uint64(maxVal)).Byte('.').String()
	fix := tb.Reset().Str("set ").Str(policyGroupPath).Str(groupName).Str(" dynamic ").Str(leaf).Byte(' ').Str(example).String()
	return opererr.New(problem, why, fix)
}

// BuildDynamicAddressGroupSet constructs the table-local dynamic kernel Set
// for one dynamic policy address-group specification.
func BuildDynamicAddressGroupSet(spec policygroup.PacketSetSpec) Set {
	setType := SetTypeIPv4
	if spec.Family == familyLabelIPv6 {
		setType = SetTypeIPv6
	}
	return Set{
		Name:      GroupSetName(policygroup.KindAddress, spec.Family, spec.Name),
		Type:      setType,
		Flags:     SetFlagDynamic | SetFlagTimeout,
		Size:      spec.Size,
		Timeout:   spec.Timeout,
		GroupName: spec.Name,
	}
}

func dynamicSetOrigin(spec policygroup.PacketSetSpec) string {
	return policyGroupPath + spec.Name + " (" + spec.Family + ")"
}

// parseAddToGroupAction parses and validates a `then { add-to-group { ... } }`
// container, allocating the target dynamic Set into tableSets.
func parseAddToGroupAction(raw any, tableName string, tableFamily TableFamily, groups policygroup.Lookup, tableSets *TableSetCollector) (AddToGroup, error) {
	var tb textbuf.Buffer
	m, ok := raw.(map[string]any)
	if !ok {
		return AddToGroup{}, opererr.New(
			"add-to-group requires a block with group and field",
			"add-to-group must name a dynamic policy address-group and the packet field (source or destination) to learn.",
			"set add-to-group group @<name> and add-to-group field source",
		)
	}

	groupToken, _ := m["group"].(string)
	if groupToken == "" {
		return AddToGroup{}, opererr.New(
			"add-to-group requires a target group",
			"Packet insertion needs an @<name> reference to a dynamic policy address-group.",
			"set add-to-group group @<name>",
		)
	}
	groupName, hasAt := strings.CutPrefix(groupToken, "@")
	if !hasAt {
		return AddToGroup{}, opererr.New(
			tb.Reset().Str("add-to-group group ").Quoted(groupToken).Str(" is not a dynamic policy address-group reference").String(),
			"Packet insertion targets a dynamic policy address-group by @<name>; literals and none are not allowed.",
			"set policy address-group <name> dynamic { family ipv4; timeout 60; size 4096; }, then set add-to-group group @<name>",
		)
	}
	if !policygroup.ValidName(groupName) {
		return AddToGroup{}, opererr.New(
			tb.Reset().Str("add-to-group group ").Quoted(groupToken).Str(" is not a dynamic policy address-group reference").String(),
			"Packet insertion targets a dynamic policy address-group by @<name>; literals and none are not allowed.",
			"set policy address-group <name> dynamic { family ipv4; timeout 60; size 4096; }, then set add-to-group group @<name>",
		)
	}

	field, _ := m["field"].(string)
	if field != DynamicFieldSource && field != DynamicFieldDestination {
		return AddToGroup{}, opererr.New(
			tb.Reset().Str("add-to-group field ").Quoted(field).Str(" is invalid").String(),
			"add-to-group field must be source or destination.",
			"set add-to-group field source, or set add-to-group field destination",
		)
	}

	if !groups.Delivered() {
		return AddToGroup{}, opererr.New(
			"The policy section was not delivered to this process.",
			"add-to-group requires the policy address-group definitions.",
			"declare policy among the roots this process reads",
		)
	}
	groupNode, found := groups.Group(policygroup.KindAddress, groupName)
	if !found {
		return AddToGroup{}, opererr.New(
			tb.Reset().Str("add-to-group targets unknown policy address-group @").Str(groupName).String(),
			tb.Reset().Str("No policy address-group ").Str(groupName).Str(" is defined.").String(),
			tb.Reset().Str("set policy address-group ").Str(groupName).Str(" dynamic { family ipv4; timeout 60; size 4096; }").String(),
		)
	}

	spec, isPacketSet, err := policygroup.ParsePacketSet(groupName, groupNode)
	if err != nil {
		return AddToGroup{}, err
	}
	if !isPacketSet {
		srcNode, _ := policygroup.Source(groupName, groupNode)
		return AddToGroup{}, addToGroupNonDynamicError(groupName, srcNode)
	}
	if spec.External {
		return AddToGroup{}, addToGroupNonDynamicError(groupName, spec.Source)
	}

	addFamily := FamilyIP
	if spec.Family == familyLabelIPv6 {
		addFamily = FamilyIP6
	}
	if err := checkDynamicTableFamily(tableName, tableFamily, spec.Name, addFamily); err != nil {
		return AddToGroup{}, err
	}

	set := BuildDynamicAddressGroupSet(spec)
	if err := tableSets.Add(set, dynamicSetOrigin(spec)); err != nil {
		return AddToGroup{}, err
	}

	return AddToGroup{
		Group:   spec.Name,
		SetName: set.Name,
		Family:  addFamily,
		Field:   field,
		Timeout: spec.Timeout,
	}, nil
}

func addToGroupNonDynamicError(groupName, srcNode string) error {
	var tb textbuf.Buffer
	kindDesc := "an empty placeholder"
	if srcNode != "" {
		kindDesc = "source " + srcNode
	}
	return opererr.New(
		tb.Reset().Str("add-to-group targets @").Str(groupName).Str(", which uses ").Str(kindDesc).Str(" instead of dynamic").String(),
		"Packet insertion can only populate a policy address-group configured with dynamic.",
		tb.Reset().Str("configure a dynamic policy address-group (set policy address-group <name> dynamic { family ipv4; timeout 60; size 4096; }) and set add-to-group group @<name>").String(),
	)
}

func checkDynamicTableFamily(tableName string, tableFamily TableFamily, groupName string, dynFamily TableFamily) error {
	var tb textbuf.Buffer
	bareTable := StripZeTablePrefix(tableName)
	switch tableFamily {
	case FamilyInet:
		return nil
	case FamilyIP:
		if dynFamily == FamilyIP6 {
			return opererr.New(
				tb.Str("firewall table ").Str(bareTable).Str(" (family ip / IPv4) cannot use IPv6 dynamic address-group @").Str(groupName).String(),
				"An ip table processes IPv4 packets only, while @"+groupName+" stores IPv6 addresses.",
				tb.Reset().Str("define an ipv4 dynamic policy address-group (set policy address-group ").Str(groupName).Str(" dynamic family ipv4), or move the rule to a table with family ip6 or inet").String(),
			)
		}
		return nil
	case FamilyIP6:
		if dynFamily == FamilyIP {
			return opererr.New(
				tb.Str("firewall table ").Str(bareTable).Str(" (family ip6 / IPv6) cannot use IPv4 dynamic address-group @").Str(groupName).String(),
				"An ip6 table processes IPv6 packets only, while @"+groupName+" stores IPv4 addresses.",
				tb.Reset().Str("define an ipv6 dynamic policy address-group (set policy address-group ").Str(groupName).Str(" dynamic family ipv6), or move the rule to a table with family ip or inet").String(),
			)
		}
		return nil
	case familyUnknown, FamilyARP, FamilyBridge, FamilyNetdev:
		return opererr.New(
			tb.Str("firewall table ").Str(bareTable).Str(" (family ").Str(tableFamily.String()).Str(") cannot use dynamic address-group @").Str(groupName).String(),
			"Dynamic policy address-groups match and learn IPv4 or IPv6 packet addresses.",
			tb.Reset().Str("move the rule to a firewall table with family ip, ip6, or inet").String(),
		)
	default:
		return opererr.New(
			tb.Str("firewall table ").Str(bareTable).Str(" has unsupported family for dynamic address-group @").Str(groupName).String(),
			"Dynamic policy address-groups require family ip, ip6, or inet.",
			"move the rule to a firewall table with family ip, ip6, or inet",
		)
	}
}

func splitAddToGroupActions(actions []Action) (hasAdd bool, addAction AddToGroup, rest []Action) {
	for _, a := range actions {
		if atg, ok := a.(AddToGroup); ok && !hasAdd {
			hasAdd = true
			addAction = atg
			continue
		}
		rest = append(rest, a)
	}
	return hasAdd, addAction, rest
}

// validateAddToGroupCompanions enforces AC-11: allowed vs refused companion
// actions alongside add-to-group, and filter-chain-only placement.
func validateAddToGroupCompanions(tableName, chainName, termName string, chainIsBase bool, chainType ChainType, actions []Action) error {
	addCount := 0
	for _, a := range actions {
		if _, ok := a.(AddToGroup); ok {
			addCount++
		}
	}
	if addCount == 0 {
		return nil
	}
	var tb textbuf.Buffer
	bareTable := StripZeTablePrefix(tableName)
	if addCount > 1 {
		return opererr.New(
			tb.Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).Str(" term ").Str(termName).Str(" declares more than one add-to-group action").String(),
			"Each firewall term supports at most one add-to-group insertion.",
			"split each add-to-group action into its own term",
		)
	}
	if chainIsBase && chainType != ChainFilter {
		return opererr.New(
			tb.Reset().Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).Str(" term ").Str(termName).
				Str(": add-to-group is not allowed in a ").Str(chainType.String()).Str(" chain").String(),
			"add-to-group is only supported in filter chains.",
			"place add-to-group in a filter chain",
		)
	}
	for _, a := range actions {
		switch a.(type) {
		case AddToGroup, Accept, Drop, Reject, Log, SetMark, SetConnMark, SetDSCP, Counter:
			// Explicitly allowed companions (AC-11).
		case Limit:
			return opererr.New(
				tb.Reset().Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).Str(" term ").Str(termName).
					Str(" combines add-to-group with limit-rate").String(),
				"limit-rate acts as a conditional inside the rule, so combining it with add-to-group in one term cannot guarantee that rate-limited packets are never learned.",
				"move the limit-rate decision to a preceding chain so packets failing the rate limit are never learned",
			)
		case Return:
			return opererr.New(
				tb.Reset().Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).Str(" term ").Str(termName).
					Str(" combines add-to-group with return").String(),
				"add-to-group lowers through a helper chain, where return would exit only the helper chain instead of returning from the operator chain.",
				"split add-to-group and return into separate terms",
			)
		case Jump:
			return opererr.New(
				tb.Reset().Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).Str(" term ").Str(termName).
					Str(" combines add-to-group with jump").String(),
				"add-to-group lowers through a helper chain and cannot chain jump in the same term.",
				"split add-to-group and jump into separate terms",
			)
		case Goto:
			return opererr.New(
				tb.Reset().Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).Str(" term ").Str(termName).
					Str(" combines add-to-group with goto").String(),
				"add-to-group lowers through a helper chain and cannot chain goto in the same term.",
				"split add-to-group and goto into separate terms",
			)
		case SNAT, DNAT, Masquerade, Redirect, Notrack:
			return opererr.New(
				tb.Reset().Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).Str(" term ").Str(termName).
					Str(" combines add-to-group with a NAT or notrack action").String(),
				"add-to-group is only supported in filter chains and cannot be combined with NAT or notrack actions.",
				"place add-to-group in a filter chain term without NAT or notrack actions",
			)
		default:
			return opererr.New(
				tb.Reset().Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).Str(" term ").Str(termName).
					Str(" combines add-to-group with an unsupported companion action").String(),
				"add-to-group only supports accept, drop, reject, log, mark-set, connection-mark-set, dscp-set, counter, or fall-through in the same term.",
				"split the extra action into a separate term",
			)
		}
	}
	return nil
}

// dynamicHelperCollector builds collision-checked _ze_dyn_ helper chains for
// one firewall table during config parsing.
// NOT safe for concurrent use; one collector is created per parsed table.
type dynamicHelperCollector struct {
	usedNames map[string]bool
	chains    []Chain
}

func newDynamicHelperCollector(existingChainNames []string) *dynamicHelperCollector {
	used := make(map[string]bool, len(existingChainNames))
	for _, n := range existingChainNames {
		used[n] = true
	}
	return &dynamicHelperCollector{usedNames: used}
}

func (h *dynamicHelperCollector) allocate(tableName, chainName, termName, role string) string {
	var tb textbuf.Buffer
	tb.Str(tableName).Byte(0).Str(chainName).Byte(0).Str(termName).Byte(0).Str(role)
	sum := sha256.Sum256(tb.Bytes())
	base := DynamicHelperChainPrefix + hex.EncodeToString(sum[:6]) + "_" + role
	candidate := base
	for suffix := 2; h.usedNames[candidate]; suffix++ {
		candidate = tb.Reset().Str(base).Byte('_').Int(int64(suffix)).String()
	}
	h.usedNames[candidate] = true
	return candidate
}

func (h *dynamicHelperCollector) add(c Chain) {
	h.chains = append(h.chains, c)
}

func (h *dynamicHelperCollector) helperChains() []Chain {
	return h.chains
}

// lowerAddressLeafAlternatives returns all match alternatives for one present
// address leaf on one surviving IP family (ordinary static/sourced union if
// present for that family, plus each matching dynamic set for that family).
func lowerAddressLeafAlternatives(tableName, chainName, termName string, leaf *ResolvedAddressLeaf, isSource, isV6 bool, sets *TableSetCollector) ([]Match, error) {
	if leaf == nil {
		return nil, nil
	}
	if !leaf.Present {
		return nil, nil
	}
	if !leaf.HasDynamic {
		m, err := LowerAddressLeafForFamilyInTerm(tableName, chainName, termName, leaf, isSource, isV6, sets)
		if err != nil {
			return nil, err
		}
		return []Match{m}, nil
	}

	field := SetFieldDestAddr
	if isSource {
		field = SetFieldSourceAddr
	}
	wantFamily := familyLabelIPv4
	if isV6 {
		wantFamily = familyLabelIPv6
	}

	var alts []Match

	// 1. Ordinary (non-dynamic) alternative for this family, if any.
	hasOrd := leaf.HasOrdinaryV4
	if isV6 {
		hasOrd = leaf.HasOrdinaryV6
	}
	if hasOrd {
		ordLeaf := *leaf
		ordLeaf.HasDynamic = false
		ordLeaf.DynamicGroups = nil
		ordLeaf.IsLoneGroup = false
		ordLeaf.LoneGroupName = ""
		m, err := LowerAddressLeafForFamilyInTerm(tableName, chainName, termName, &ordLeaf, isSource, isV6, sets)
		if err != nil {
			return nil, err
		}
		alts = append(alts, m)
	}

	// 2. Packet-set (dynamic or external) alternatives for this family, deduplicated in written order.
	for _, spec := range leaf.DynamicGroups {
		if spec.Family != wantFamily {
			continue
		}
		set := buildPacketSetAddressGroupSet(spec)
		if err := sets.Add(set, dynamicSetOrigin(spec)); err != nil {
			return nil, err
		}
		alts = append(alts, MatchInSet{SetName: set.Name, MatchField: field})
	}

	if len(alts) == 0 {
		// Present leaf with no active alternative for this family (e.g. empty
		// complement or nobody-only): emit empty address set so it matches nobody.
		emptySet := EmptyAddressSet(isV6)
		if err := sets.Add(emptySet, "empty address match ("+wantFamily+")"); err != nil {
			return nil, err
		}
		alts = append(alts, MatchInSet{SetName: emptySet.Name, MatchField: field})
	}
	return alts, nil
}

// buildTermWithDynamicHelpers builds the operator chain's single Term for one
// surviving family and emits any required _ze_dyn_ helper chains (action helper
// for add-to-group, and goto dispatch helpers for multi-alternative matches).
func buildTermWithDynamicHelpers(
	tableName string,
	tableFamily TableFamily,
	chainName string,
	baseTermName string,
	termName string,
	srcLeaf *ResolvedAddressLeaf,
	dstLeaf *ResolvedAddressLeaf,
	pairLeaf *resolvedPairLeaf,
	nonAddrMatches []Match,
	actions []Action,
	isV6 bool,
	tableSets *TableSetCollector,
	helpers *dynamicHelperCollector,
) (Term, error) {
	srcAlts, err := lowerAddressLeafAlternatives(tableName, chainName, baseTermName, srcLeaf, true, isV6, tableSets)
	if err != nil {
		return Term{}, err
	}
	dstAlts, err := lowerAddressLeafAlternatives(tableName, chainName, baseTermName, dstLeaf, false, isV6, tableSets)
	if err != nil {
		return Term{}, err
	}
	pairAlts, err := lowerPairLeafAlternatives(pairLeaf, isV6, tableSets)
	if err != nil {
		return Term{}, err
	}

	var baseNonAddr []Match
	if isV6 {
		baseNonAddr = rewriteProvidedMatchesV6(nonAddrMatches)
	} else {
		baseNonAddr = slices.Clone(nonAddrMatches)
	}
	if err := reserveProvidedMatches(tableSets, baseNonAddr); err != nil {
		return Term{}, err
	}

	hasAdd, addAction, restActions := splitAddToGroupActions(actions)
	needsDispatch := len(srcAlts) > 1 || len(dstAlts) > 1 || len(pairAlts) > 1

	var termNFProto TableFamily
	if tableFamily == FamilyInet {
		if isV6 {
			termNFProto = FamilyIP6
		} else {
			termNFProto = FamilyIP
		}
	}

	if !hasAdd && !needsDispatch {
		matches := make([]Match, 0, len(srcAlts)+len(dstAlts)+len(pairAlts)+len(baseNonAddr))
		matches = append(matches, srcAlts...)
		matches = append(matches, dstAlts...)
		matches = append(matches, pairAlts...)
		matches = append(matches, baseNonAddr...)
		return Term{Name: termName, Matches: matches, Actions: actions, NFProto: termNFProto}, nil
	}

	if !hasAdd && needsDispatch {
		if err := validateDynamicDispatchActions(tableName, chainName, termName, actions); err != nil {
			return Term{}, err
		}
	}

	// Common action helper chain: carries the single expr.Counter and
	// Rule.UserData on its final action rule so matched packets are counted
	// strictly once, and isolates AddToGroup in its own rule ahead of the
	// verdict so full-set saturation can never skip accept/drop/reject.
	actChainName := helpers.allocate(tableName, chainName, termName, "act")
	var actTerms []Term
	if hasAdd {
		finalActions := restActions
		if len(finalActions) == 0 {
			// Fall-through add-to-group with no verdict/modifiers: attach an
			// explicit anonymous counter so the final rule carries a single
			// counter + UserData and returns cleanly to the caller chain.
			finalActions = []Action{Counter{}}
		}
		actTerms = []Term{
			{
				Name:            "_add",
				Actions:         []Action{addAction},
				SuppressCounter: true,
				NFProto:         termNFProto,
			},
			{
				Name:            termName,
				Actions:         finalActions,
				SuppressCounter: false,
				NFProto:         termNFProto,
			},
		}
	} else {
		actTerms = []Term{
			{
				Name:            termName,
				Actions:         actions,
				SuppressCounter: false,
				NFProto:         termNFProto,
			},
		}
	}
	helpers.add(Chain{
		Name:   actChainName,
		IsBase: false,
		Terms:  actTerms,
	})

	// Build optional pair, destination, and source goto dispatch helper chains.
	jumpTargetChain := actChainName
	opMatches := make([]Match, 0, len(baseNonAddr)+3)

	if len(pairAlts) > 1 {
		pairChainName := helpers.allocate(tableName, chainName, termName, "pair")
		pairTerms := make([]Term, len(pairAlts))
		var tb textbuf.Buffer
		for i, alt := range pairAlts {
			pairTerms[i] = Term{
				Name:            tb.Reset().Str("_p").Int(int64(i)).String(),
				Matches:         []Match{alt},
				Actions:         []Action{Goto{Target: jumpTargetChain}},
				SuppressCounter: true,
				NFProto:         termNFProto,
			}
		}
		helpers.add(Chain{
			Name:   pairChainName,
			IsBase: false,
			Terms:  pairTerms,
		})
		jumpTargetChain = pairChainName
	}

	if len(dstAlts) > 1 {
		dstChainName := helpers.allocate(tableName, chainName, termName, "dst")
		dstTerms := make([]Term, len(dstAlts))
		var tb textbuf.Buffer
		for i, alt := range dstAlts {
			dstTerms[i] = Term{
				Name:            tb.Reset().Str("_d").Int(int64(i)).String(),
				Matches:         []Match{alt},
				Actions:         []Action{Goto{Target: jumpTargetChain}},
				SuppressCounter: true,
				NFProto:         termNFProto,
			}
		}
		helpers.add(Chain{
			Name:   dstChainName,
			IsBase: false,
			Terms:  dstTerms,
		})
		jumpTargetChain = dstChainName
	}

	if len(srcAlts) > 1 {
		srcChainName := helpers.allocate(tableName, chainName, termName, "src")
		srcTerms := make([]Term, len(srcAlts))
		var tb textbuf.Buffer
		for i, alt := range srcAlts {
			srcTerms[i] = Term{
				Name:            tb.Reset().Str("_s").Int(int64(i)).String(),
				Matches:         []Match{alt},
				Actions:         []Action{Goto{Target: jumpTargetChain}},
				SuppressCounter: true,
				NFProto:         termNFProto,
			}
		}
		helpers.add(Chain{
			Name:   srcChainName,
			IsBase: false,
			Terms:  srcTerms,
		})
		jumpTargetChain = srcChainName
	}

	if len(srcAlts) == 1 {
		opMatches = append(opMatches, srcAlts[0])
	}
	if len(dstAlts) == 1 {
		opMatches = append(opMatches, dstAlts[0])
	}
	if len(pairAlts) == 1 {
		opMatches = append(opMatches, pairAlts[0])
	}
	opMatches = append(opMatches, baseNonAddr...)

	return Term{
		Name:            termName,
		Matches:         opMatches,
		Actions:         []Action{Jump{Target: jumpTargetChain}},
		SuppressCounter: true,
		NFProto:         termNFProto,
	}, nil
}

// refuseReservedDynamicChainPrefix rejects operator chain names starting with
// DynamicHelperChainPrefix (_ze_dyn_).
func refuseReservedDynamicChainPrefix(tableName, chainName string) error {
	var tb textbuf.Buffer
	bareTable := StripZeTablePrefix(tableName)
	return opererr.New(
		tb.Str("firewall table ").Str(bareTable).Str(" chain ").Quoted(chainName).Str(" uses reserved prefix ").Quoted(DynamicHelperChainPrefix).String(),
		"Chain names starting with "+DynamicHelperChainPrefix+" are reserved for synthetic dynamic address-group helper chains.",
		tb.Reset().Str("rename chain ").Str(chainName).Str(" in firewall table ").Str(bareTable).Str(" so it does not start with ").Str(DynamicHelperChainPrefix).String(),
	)
}

// validateDynamicDispatchActions refuses return and goto inside a
// multi-alternative dynamic match term lowered through _ze_dyn_ helper chains.
// Inside a jumped helper chain, return exits only the helper chain (resuming
// at the next term instead of returning to the operator chain's caller), and
// goto returns from its target to the next term instead of leaving the
// operator chain.
func validateDynamicDispatchActions(tableName, chainName, termName string, actions []Action) error {
	for _, a := range actions {
		switch a.(type) {
		case Return:
			var tb textbuf.Buffer
			problem := tb.Str("firewall table ").Str(tableName).Str(" chain ").Str(chainName).
				Str(" term ").Str(termName).Str(": return cannot be combined with a multi-alternative dynamic address-group match").String()
			why := "Multi-alternative dynamic address-group matches execute inside a synthetic helper chain reached by jump, where return would exit only the helper chain and fall through to the next term."
			fix := tb.Reset().Str("split the address alternatives in term ").Str(termName).Str(" into separate terms that each match one dynamic group or literal list").String()
			return opererr.New(problem, why, fix)
		case Goto:
			var tb textbuf.Buffer
			problem := tb.Str("firewall table ").Str(tableName).Str(" chain ").Str(chainName).
				Str(" term ").Str(termName).Str(": goto cannot be combined with a multi-alternative dynamic address-group match").String()
			why := "Multi-alternative dynamic address-group matches execute inside a synthetic helper chain reached by jump, where goto would return to the next term instead of exiting the enclosing chain."
			fix := tb.Reset().Str("split the address alternatives in term ").Str(termName).Str(" into separate terms that each match one dynamic group or literal list").String()
			return opererr.New(problem, why, fix)
		}
	}
	return nil
}

// validateDynamicHelperTermActions is the ValidateTables-level guard for
// synthetic _ze_dyn_ helper chains: Return is never valid inside a jumped
// helper chain, and Goto may target only another _ze_dyn_ helper chain.
func validateDynamicHelperTermActions(tableName, chainName string, term *Term) error {
	bareTable := StripZeTablePrefix(tableName)
	for _, a := range term.Actions {
		switch v := a.(type) {
		case Return:
			var tb textbuf.Buffer
			problem := tb.Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).
				Str(" term ").Str(term.Name).Str(": return is not allowed inside a dynamic helper chain").String()
			why := "Synthetic dynamic helper chains are reached by jump, so return would exit only the helper chain instead of the enclosing operator chain."
			fix := "split the term into separate terms without return inside the dynamic helper chain"
			return opererr.New(problem, why, fix)
		case Goto:
			if IsDynamicHelperChain(v.Target) {
				continue
			}
			var tb textbuf.Buffer
			problem := tb.Str("firewall table ").Str(bareTable).Str(" chain ").Str(chainName).
				Str(" term ").Str(term.Name).Str(": goto to operator chain ").Str(v.Target).Str(" is not allowed inside a dynamic helper chain").String()
			why := "Synthetic dynamic helper chains are reached by jump, so goto to an operator chain would return to the next term instead of exiting the enclosing operator chain."
			fix := "split the term into separate terms without goto inside the dynamic helper chain"
			return opererr.New(problem, why, fix)
		}
	}
	return nil
}

// validateDynamicSingleTable enforces Decision 14 across all firewall tables:
// each dynamic policy address-group may be referenced (for match or
// add-to-group) by at most one firewall table.
func validateDynamicSingleTable(tables []Table) error {
	type tableOwner struct {
		name   string
		family TableFamily
	}
	ownerByGroup := make(map[string]tableOwner)
	for i := range tables {
		tbl := &tables[i]
		bareTable := StripZeTablePrefix(tbl.Name)
		cur := tableOwner{name: bareTable, family: tbl.Family}
		groupsInTable := collectDynamicGroupNamesInTable(tbl)
		for _, group := range groupsInTable {
			first, seen := ownerByGroup[group]
			if !seen {
				ownerByGroup[group] = cur
				continue
			}
			if first == cur {
				continue
			}
			var tb textbuf.Buffer
			problem := tb.Str("dynamic policy address-group ").Str(group).Str(" is referenced by both firewall table ").
				Str(first.name).Str(" and firewall table ").Str(bareTable).String()
			why := "Linux nf_tables scopes every kernel set strictly to one table, so a dynamic address group can belong to at most one firewall table."
			fix := tb.Reset().Str("place the chains sharing @").Str(group).Str(" in one inet firewall table, or define separate dynamic policy address-groups for tables ").
				Str(first.name).Str(" and ").Str(bareTable).String()
			return opererr.New(problem, why, fix)
		}
	}
	return nil
}

func collectDynamicGroupNamesInTable(tbl *Table) []string {
	seen := make(map[string]struct{})
	for i := range tbl.Sets {
		s := &tbl.Sets[i]
		if s.Flags&SetFlagDynamic == 0 {
			continue
		}
		if s.GroupName == "" {
			continue
		}
		seen[s.GroupName] = struct{}{}
	}
	for i := range tbl.Chains {
		ch := &tbl.Chains[i]
		for j := range ch.Terms {
			for _, a := range ch.Terms[j].Actions {
				if atg, ok := a.(AddToGroup); ok && atg.Group != "" {
					seen[atg.Group] = struct{}{}
				}
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(seen))
}

// validateDynamicTableWriters verifies that every dynamic policy address-group
// referenced in tbl has at least one add-to-group writer term somewhere in tbl.
func validateDynamicTableWriters(tbl *Table) error {
	writtenSets := make(map[string]bool)
	for i := range tbl.Chains {
		ch := &tbl.Chains[i]
		for j := range ch.Terms {
			for _, a := range ch.Terms[j].Actions {
				if atg, ok := a.(AddToGroup); ok {
					writtenSets[atg.SetName] = true
				}
			}
		}
	}
	bareTable := StripZeTablePrefix(tbl.Name)
	for i := range tbl.Sets {
		s := &tbl.Sets[i]
		if s.Flags&SetFlagDynamic == 0 {
			continue
		}
		if s.GroupName == "" {
			continue
		}
		if writtenSets[s.Name] {
			continue
		}
		var tb textbuf.Buffer
		problem := tb.Str("firewall table ").Str(bareTable).Str(" references dynamic policy address-group @").
			Str(s.GroupName).Str(" with no add-to-group writer term").String()
		why := "A dynamic address group only learns addresses from add-to-group terms in the same table, so reading it without a writer would always match nobody."
		fix := tb.Reset().Str("add a term with 'then { add-to-group { group @").Str(s.GroupName).
			Str("; field source; } }' in firewall table ").Str(bareTable).Str(", or remove references to @").Str(s.GroupName).String()
		return opererr.New(problem, why, fix)
	}
	return nil
}

// validateAddToGroupAction validates an AddToGroup action inside tbl/ch/term
// (set existence, dynamic+timeout flags, family compatibility, field, timeout
// bounds, companion actions, and filter-chain placement).
func validateAddToGroupAction(tbl *Table, ch *Chain, term *Term, a AddToGroup, setDefs map[string]Set) error {
	var tb textbuf.Buffer
	bareTable := StripZeTablePrefix(tbl.Name)
	if a.Group == "" {
		return fmt.Errorf("table %q chain %q term %q: add-to-group requires group name", bareTable, ch.Name, term.Name)
	}
	if a.Field != DynamicFieldSource && a.Field != DynamicFieldDestination {
		return opererr.New(
			tb.Str("firewall table ").Str(bareTable).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).
				Str(": add-to-group field ").Quoted(a.Field).Str(" is invalid").String(),
			"add-to-group field must be source or destination.",
			"set add-to-group field source, or set add-to-group field destination",
		)
	}
	if a.Family != FamilyIP && a.Family != FamilyIP6 {
		return fmt.Errorf("table %q chain %q term %q: add-to-group requires IPv4 or IPv6 family, got %s",
			bareTable, ch.Name, term.Name, a.Family)
	}
	if a.Timeout < DynamicTimeoutMin {
		return dynamicBoundsError(a.Group, "timeout", DynamicTimeoutMin, DynamicTimeoutMax, "60")
	}
	if a.Timeout > DynamicTimeoutMax {
		return dynamicBoundsError(a.Group, "timeout", DynamicTimeoutMin, DynamicTimeoutMax, "60")
	}
	if err := checkDynamicTableFamily(tbl.Name, tbl.Family, a.Group, a.Family); err != nil {
		return err
	}
	set, exists := setDefs[a.SetName]
	if !exists {
		return fmt.Errorf("table %q chain %q term %q: add-to-group references unknown set %q",
			bareTable, ch.Name, term.Name, a.SetName)
	}
	if set.Flags&SetFlagDynamic == 0 {
		return fmt.Errorf("table %q chain %q term %q: add-to-group target set %q must carry dynamic and timeout flags",
			bareTable, ch.Name, term.Name, a.SetName)
	}
	if set.Flags&SetFlagTimeout == 0 {
		return fmt.Errorf("table %q chain %q term %q: add-to-group target set %q must carry dynamic and timeout flags",
			bareTable, ch.Name, term.Name, a.SetName)
	}
	wantSetType := SetTypeIPv4
	if a.Family == FamilyIP6 {
		wantSetType = SetTypeIPv6
	}
	if set.Type != wantSetType {
		return fmt.Errorf("table %q chain %q term %q: add-to-group set %q has type %s, want %s",
			bareTable, ch.Name, term.Name, a.SetName, set.Type, wantSetType)
	}
	if err := validateAddToGroupCompanions(tbl.Name, ch.Name, term.Name, ch.IsBase, ch.Type, term.Actions); err != nil {
		return err
	}
	if !ch.IsBase {
		if baseName, baseType, found := nonFilterBaseChainReaching(tbl, ch.Name); found {
			return opererr.New(
				tb.Reset().Str("firewall table ").Str(bareTable).Str(" chain ").Str(ch.Name).Str(" term ").Str(term.Name).
					Str(": add-to-group is reached from ").Str(baseType.String()).Str(" base chain ").Quoted(baseName).String(),
				"add-to-group is only supported in filter chains.",
				"place add-to-group in a filter chain",
			)
		}
	}
	return nil
}

func nonFilterBaseChainReaching(tbl *Table, target string) (string, ChainType, bool) {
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
			continue
		}
		if chainReaches(byName, base, target) {
			return base.Name, base.Type, true
		}
	}
	return "", chainTypeUnknown, false
}

// validateTableJumpDepth checks that worst-case simple-path Jump/Goto nesting
// in tbl (including generated _ze_dyn_ helper chains) does not exceed Linux
// NFT_JUMP_STACK_SIZE (16). Depth 16 is accepted; depth 17 is refused before
// apply. Back-edges in cyclic test graphs are skipped so cycle termination
// stays linear and compatible with existing tests.
func validateTableJumpDepth(tbl *Table) error {
	if len(tbl.Chains) == 0 {
		return nil
	}
	adj := make(map[string][]string, len(tbl.Chains))
	for i := range tbl.Chains {
		ch := &tbl.Chains[i]
		var nexts []string
		seen := make(map[string]bool)
		for j := range ch.Terms {
			for _, a := range ch.Terms[j].Actions {
				target := jumpTarget(a)
				if target == "" {
					continue
				}
				if seen[target] {
					continue
				}
				seen[target] = true
				nexts = append(nexts, target)
			}
		}
		adj[ch.Name] = nexts
	}

	var starts []string
	for i := range tbl.Chains {
		if tbl.Chains[i].IsBase {
			starts = append(starts, tbl.Chains[i].Name)
		}
	}
	if len(starts) == 0 {
		for i := range tbl.Chains {
			starts = append(starts, tbl.Chains[i].Name)
		}
	}

	memo := make(map[string]int, len(tbl.Chains))
	inPath := make(map[string]bool, len(tbl.Chains))

	// Bounded internal recursion: visited through inPath (capped at len(tbl.Chains)).
	var maxDepthFrom func(name string) (depth int, hitCycle bool)
	maxDepthFrom = func(name string) (int, bool) {
		if d, ok := memo[name]; ok {
			return d, false
		}
		inPath[name] = true
		best := 0
		cycled := false
		for _, next := range adj[name] {
			if inPath[next] {
				cycled = true
				continue
			}
			sub, subCycled := maxDepthFrom(next)
			if subCycled {
				cycled = true
			}
			if sub+1 > best {
				best = sub + 1
			}
		}
		delete(inPath, name)
		if !cycled {
			memo[name] = best
		}
		return best, cycled
	}

	bareTable := StripZeTablePrefix(tbl.Name)
	for _, start := range starts {
		hops, _ := maxDepthFrom(start)
		// Linux nf_tables nft_chain_validate starts ctx->level at 0 for the base
		// chain, increments on each jump/goto, and returns -EMLINK when
		// ctx->level == NFT_JUMP_STACK_SIZE (16). Stack depth (base chain + hops)
		// therefore permits at most 16 frames (15 nested jumps/gotos); 17 frames
		// (16 jumps/gotos) fails with EMLINK.
		depth := hops + 1
		if depth > maxJumpStackDepth {
			var tb textbuf.Buffer
			problem := tb.Str("firewall table ").Str(bareTable).Str(" chain ").Quoted(start).
				Str(" exceeds the Linux nf_tables maximum jump stack depth of ").Int(maxJumpStackDepth).
				Str(" (depth ").Int(int64(depth)).Byte(')').String()
			why := "Linux nf_tables enforces NFT_JUMP_STACK_SIZE = 16 (including generated dynamic address-group helper chains) and rejects deeper chain nesting with EMLINK."
			fix := tb.Reset().Str("flatten nested jump/goto chains or simplify mixed dynamic address-group terms in firewall table ").Str(bareTable).String()
			return opererr.New(problem, why, fix)
		}
	}
	return nil
}

// countOperatorChains returns the count of non-synthetic operator chains.
func countOperatorChains(chains []Chain) int {
	n := 0
	for i := range chains {
		if IsDynamicHelperChain(chains[i].Name) {
			continue
		}
		n++
	}
	return n
}

// filterOperatorChains returns a slice containing only non-synthetic operator
// chains, preserving order.
func filterOperatorChains(chains []Chain) []Chain {
	out := make([]Chain, 0, len(chains))
	for i := range chains {
		if IsDynamicHelperChain(chains[i].Name) {
			continue
		}
		out = append(out, chains[i])
	}
	return out
}
