// Design: docs/architecture/bgp/README.md -- policy/family-filter config parsing
// Related: handler.go -- family-filter runtime handler and export-chain guard

package filter_family

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
)

// Action values for a family-filter instance (YANG enumeration).
const (
	actionRemove   = "remove"
	actionTearDown = "tear-down"
)

// familyFilter is a parsed policy/family-filter instance.
type familyFilter struct {
	name   string
	family family.Family
	action string // actionRemove | actionTearDown
}

// chainFilterRef records one explicit family-filter reference found in a BGP
// import or export filter chain, used by the runtime missing-instance check.
type chainFilterRef struct {
	networkInstance string
	filter          string
	scope           string
}

// familyConfigState holds the parsed family-filter instances and the explicit
// family-filter chain references for one config version, both combined and
// keyed per network instance ("" for default, VRF name for named instances).
type familyConfigState struct {
	instances    map[string]*familyFilter
	chainRefs    []chainFilterRef
	instanceRefs map[string][]chainFilterRef
}

// parseFamilyConfigStateByInstance parses policy/family-filter instances,
// enforces the import-only tear-down rule, and collects explicit family-filter
// chain refs per network instance.
func parseFamilyConfigStateByInstance(policyCfg map[string]any, bgpByInstance map[string]map[string]any) (familyConfigState, error) {
	instances := make(map[string]*familyFilter)

	ffBlock, _ := policyCfg["family-filter"].(map[string]any)
	for name, v := range ffBlock {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		instance, err := parseFamilyFilter(name, m)
		if err != nil {
			return familyConfigState{}, err
		}
		instances[name] = instance
	}

	sortedInstances := make([]string, 0, len(bgpByInstance))
	for inst := range bgpByInstance {
		sortedInstances = append(sortedInstances, inst)
	}
	slices.Sort(sortedInstances)

	perInstance := make(map[string][]chainFilterRef, len(sortedInstances))
	var allRefs []chainFilterRef
	for _, inst := range sortedInstances {
		bgpCfg := bgpByInstance[inst]
		if err := validateNoTearDownInExportInInstance(inst, bgpCfg, instances); err != nil {
			return familyConfigState{}, err
		}
		instRefs := collectFamilyChainRefsInInstance(inst, bgpCfg)
		if len(instRefs) > 0 {
			perInstance[inst] = instRefs
			allRefs = append(allRefs, instRefs...)
		}
	}
	slices.SortFunc(allRefs, compareChainFilterRef)
	return familyConfigState{
		instances:    instances,
		chainRefs:    allRefs,
		instanceRefs: perInstance,
	}, nil
}

func compareChainFilterRef(a, b chainFilterRef) int {
	if c := cmp.Compare(a.filter, b.filter); c != 0 {
		return c
	}
	if c := cmp.Compare(a.networkInstance, b.networkInstance); c != 0 {
		return c
	}
	return cmp.Compare(a.scope, b.scope)
}

// parseFamilyFilters reads policy/family-filter instances and enforces the
// import-only constraint on tear-down (AC-7): a tear-down instance referenced in
// any export chain of bgpCfg is a configuration error (rejected at verify).
func parseFamilyFilters(policyCfg, bgpCfg map[string]any) (map[string]*familyFilter, error) {
	instances := make(map[string]*familyFilter)

	ffBlock, _ := policyCfg["family-filter"].(map[string]any)
	for name, v := range ffBlock {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		instance, err := parseFamilyFilter(name, m)
		if err != nil {
			return nil, err
		}
		instances[name] = instance
	}

	if err := validateNoTearDownInExport(bgpCfg, instances); err != nil {
		return nil, err
	}
	return instances, nil
}

// parseFamilyFilter reads one family-filter instance. The BGP path and the
// Loc-RIB route evaluator (rib_evaluator.go) both parse an instance here.
func parseFamilyFilter(name string, m map[string]any) (*familyFilter, error) {
	famStr, _ := m["family"].(string)
	if famStr == "" {
		return nil, fmt.Errorf("family-filter %q: missing family", name)
	}
	fam, ok := family.LookupFamily(famStr)
	if !ok {
		return nil, fmt.Errorf("family-filter %q: unknown address family %q", name, famStr)
	}
	actStr, _ := m["action"].(string)
	switch actStr {
	case actionRemove, actionTearDown:
	default:
		return nil, fmt.Errorf("family-filter %q: invalid action %q (want remove or tear-down)", name, actStr)
	}
	return &familyFilter{name: name, family: fam, action: actStr}, nil
}

// validateNoTearDownInExport reports an error if any export chain (global, group,
// or peer level) references a tear-down family-filter instance. tear-down is
// import-only: tearing down a session on what we are about to SEND is illogical.
func validateNoTearDownInExport(bgpCfg map[string]any, instances map[string]*familyFilter) error {
	return validateNoTearDownInExportInInstance("", bgpCfg, instances)
}

func validateNoTearDownInExportInInstance(networkInstance string, bgpCfg map[string]any, instances map[string]*familyFilter) error {
	check := func(refs []string) error {
		for _, ref := range refs {
			name := exportRefInstanceName(ref)
			if name == "" {
				continue
			}
			if inst, ok := instances[name]; ok && inst.action == actionTearDown {
				if networkInstance != "" {
					return fmt.Errorf("network instance %s: family-filter %q: action tear-down cannot be used in an export chain (import only)", networkInstance, name)
				}
				return fmt.Errorf("family-filter %q: action tear-down cannot be used in an export chain (import only)", name)
			}
		}
		return nil
	}

	if err := check(exportChain(bgpCfg)); err != nil {
		return err
	}
	// This visitor validates and stores nothing, so it keys no template and does
	// not read the origin. A dynamic group's template visit still carries the
	// group's map, so the group's export chain is checked on that visit exactly
	// as it is for a group that lists peers.
	var visitErr error
	configjson.ForEachPeer(bgpCfg, func(_ string, peerMap, groupMap map[string]any, _ configjson.PeerOrigin) {
		if visitErr != nil {
			return
		}
		if groupMap != nil {
			if err := check(exportChain(groupMap)); err != nil {
				visitErr = err
				return
			}
		}
		if peerMap != nil {
			if err := check(exportChain(peerMap)); err != nil {
				visitErr = err
			}
		}
	})
	return visitErr
}

// exportChain returns the export filter chain leaf-list from a config level
// (bgp / group / peer), or nil if absent.
func exportChain(m map[string]any) []string {
	refs, ok := directionChain(m, dirExport)
	// refuse-by-default: guards validateNoTearDownInExport -- a config level without an export filter block has no export refs to check
	if !ok {
		return nil
	}
	return refs
}

// directionChain returns the import or export filter chain leaf-list from a
// config level (bgp / group / peer) and whether such a block is present.
func directionChain(m map[string]any, dir string) ([]string, bool) {
	if m == nil {
		return nil, false
	}
	filterBlock, ok := m["filter"].(map[string]any)
	if !ok {
		return nil, false
	}
	policy, ok := filterBlock[dir].(map[string]any)
	if !ok {
		return nil, false
	}
	return configvalue.LeafList(policy["filters"]), true
}

// exportRefInstanceName returns the family-filter instance name a chain ref points
// to, or "" if the ref targets another plugin. Accepts bgp-filter-family:NAME,
// family-filter:NAME, and a bare NAME. Refs arrive clean via ToMap (per-member
// deactivation is out-of-band), so there is no inactive: prefix to strip.
func exportRefInstanceName(ref string) string {
	before, after, found := strings.Cut(ref, ":")
	if !found {
		return ref // bare name; the caller checks it against our instance set
	}
	switch before {
	case pluginName, filterTypeName:
		return after
	default:
		return "" // a different plugin's filter
	}
}

// explicitFamilyRefName returns the instance name when ref explicitly targets
// bgp-filter-family (bgp-filter-family:NAME or family-filter:NAME).
// Bare names are rejected because they may target other filter types.
func explicitFamilyRefName(ref string) (string, bool) {
	before, after, found := strings.Cut(ref, ":")
	if !found {
		return "", false
	}
	if after == "" {
		return "", false
	}
	switch before {
	case pluginName, filterTypeName:
		return after, true
	default:
		return "", false
	}
}

// collectFamilyChainRefs walks global, group, and peer import/export chains in
// bgpCfg and returns sorted, deduplicated explicit family-filter references.
func collectFamilyChainRefs(bgpCfg map[string]any) []chainFilterRef {
	return collectFamilyChainRefsInInstance("", bgpCfg)
}

// collectFamilyChainRefsInInstance walks global, group, and peer import/export
// chains in bgpCfg for one network instance ("" for default).
func collectFamilyChainRefsInInstance(networkInstance string, bgpCfg map[string]any) []chainFilterRef {
	if len(bgpCfg) == 0 {
		return nil
	}
	prefix := ""
	if networkInstance != "" {
		prefix = "network instance " + networkInstance + " "
	}
	seen := make(map[chainFilterRef]struct{})
	addFrom := func(m map[string]any, level string) {
		for _, dir := range []string{dirImport, dirExport} {
			chain, ok := directionChain(m, dir)
			if !ok {
				continue
			}
			for _, ref := range chain {
				name, matched := explicitFamilyRefName(ref)
				if !matched {
					continue
				}
				seen[chainFilterRef{
					networkInstance: networkInstance,
					filter:          name,
					scope:           prefix + level + " (" + dir + ")",
				}] = struct{}{}
			}
		}
	}

	addFrom(bgpCfg, "bgp")
	configjson.ForEachPeer(bgpCfg, func(peerName string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		if groupMap != nil {
			groupLabel := "group"
			if origin.Group != "" {
				groupLabel = "group " + origin.Group
			}
			addFrom(groupMap, groupLabel)
		}
		if peerMap != nil {
			addFrom(peerMap, "peer "+peerName)
		}
	})

	if len(seen) == 0 {
		return nil
	}
	refs := make([]chainFilterRef, 0, len(seen))
	for r := range seen {
		refs = append(refs, r)
	}
	slices.SortFunc(refs, compareChainFilterRef)
	return refs
}
