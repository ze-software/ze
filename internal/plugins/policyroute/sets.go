// Design: docs/architecture/policyroute/policy-routing.md -- policy group resolution for policy routes
// Related: translate.go -- translate emits per-family terms and deduplicates resolved sets into ze_pr
// Related: register.go -- ConfigReads delivers the policy section beside policy/route

package policyroute

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	leafSourceAddr = "source-address"
	leafDestAddr   = "destination-address"
	leafSourcePort = "source-port"
	leafDestPort   = "destination-port"
)

// policyLookupFromSections extracts the delivered policy section from one
// transaction's sections. It never reuses a previous transaction's lookup:
// an absent policy root returns an undelivered Lookup{} so any @group
// reference fails closed, while an empty policy section ("{}" when the last
// policy block was removed) returns an empty delivered lookup.
func policyLookupFromSections(sections []sdk.ConfigSection) (policygroup.Lookup, error) {
	for _, s := range sections {
		if s.Root != configRootPolicy {
			continue
		}
		if strings.TrimSpace(s.Data) == "" {
			return policygroup.FromSection(map[string]any{}), nil
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
			return policygroup.Lookup{}, fmt.Errorf("policy-routes config: decode policy: %w", err)
		}
		section := configvalue.Section(configRootPolicy, root)
		if section == nil {
			// The engine delivers {} when the last policy block was removed.
			section = map[string]any{}
		}
		return policygroup.FromSection(section), nil
	}
	return policygroup.Lookup{}, nil
}

// parsePolicySections reads the policies of one delivery and resolves every
// address and port leaf against the policy section of the same delivery.
//
// Because policy is a read root, the engine delivers it whole beside
// policy/route whenever either root changes (reloadConfigSections,
// internal/component/plugin/server/reload_compensation.go), and so does
// `ze config validate` (ConfigSectionRoots). A delivery without a policy/route
// section therefore means the configuration holds no policy route, and the
// answer is no policies. A delivery without a policy section yields an
// undelivered lookup so literal rules still parse while any @group reference
// fails closed.
func parsePolicySections(sections []sdk.ConfigSection) ([]PolicyRoute, error) {
	groups, err := policyLookupFromSections(sections)
	if err != nil {
		return nil, err
	}
	var policies []PolicyRoute
	for _, section := range sections {
		if section.Root != configRoot {
			continue
		}
		parsed, err := parsePolicyConfig(section.Data)
		if err != nil {
			return nil, err
		}
		policies = parsed
	}
	if len(policies) == 0 {
		return nil, nil
	}
	if err := resolvePolicyGroups(policies, groups); err != nil {
		return nil, err
	}
	if err := placePolicies(policies, sections); err != nil {
		return nil, err
	}
	return policies, nil
}

// verifyPolicySections is what both verifiers run: the parse and policy-group
// resolution, then the translation the apply will run. The translation runs
// on a fresh allocator, which holds the only state it writes, so it touches
// nothing the plugin or the kernel holds. Running it here is what makes a
// refusal only translate can give (a tcp-flags value it cannot read, twin term
// name collisions, set name collisions, or mark/table exhaustion) a refusal at
// commit, not at apply.
func verifyPolicySections(sections []sdk.ConfigSection) ([]PolicyRoute, error) {
	policies, err := parsePolicySections(sections)
	if err != nil {
		return nil, err
	}
	if err := checkRuleNames(policies); err != nil {
		return nil, err
	}
	if _, err := newAllocator().translate(policies); err != nil {
		return nil, err
	}
	return policies, nil
}

// resolvePolicyGroups resolves every address and port match in policies
// against groups, populating each rule's Match.Resolved with its per-family
// matches and generated sets so policiesUnchanged compares resolved membership
// directly.
func resolvePolicyGroups(policies []PolicyRoute, groups policygroup.Lookup) error {
	for i := range policies {
		for j := range policies[i].Rules {
			rule := &policies[i].Rules[j]
			resolved, err := resolvePolicyRuleMatch(rule, groups)
			if err != nil {
				return fmt.Errorf("policy route %q: rule %q: %w", policies[i].Name, rule.Name, err)
			}
			rule.Match.Resolved = resolved
		}
	}
	return nil
}

// resolvePolicyRuleMatch resolves one rule's address leaf-lists and port
// matches through the shared firewall policy-group helpers, enforcing Decision
// 3 family compatibility and action family constraints.
func resolvePolicyRuleMatch(rule *PolicyRule, groups policygroup.Lookup) (ResolvedPolicyMatch, error) {
	pm := &rule.Match
	var srcLeaf, dstLeaf firewall.ResolvedAddressLeaf
	if hasAddressLeaf(pm.SourceAddressPresent, pm.SourceAddresses) {
		var err error
		srcLeaf, err = firewall.ResolveAddressLeaf(leafSourceAddr, pm.SourceAddresses, groups)
		if err != nil {
			return ResolvedPolicyMatch{}, fmt.Errorf("source address: %w", err)
		}
	}
	if hasAddressLeaf(pm.DestinationAddressPresent, pm.DestinationAddresses) {
		var err error
		dstLeaf, err = firewall.ResolveAddressLeaf(leafDestAddr, pm.DestinationAddresses, groups)
		if err != nil {
			return ResolvedPolicyMatch{}, fmt.Errorf("destination address: %w", err)
		}
	}

	base := ruleFamilyConstraint(rule.Action)
	surviveV4, surviveV6, err := firewall.ResolveTermAddressFamilies(base, &srcLeaf, &dstLeaf)
	if err != nil {
		return ResolvedPolicyMatch{}, err
	}

	ruleSets := firewall.NewTableSetCollector()
	resolved := ResolvedPolicyMatch{
		Resolved:  true,
		HasAddr:   srcLeaf.Present || dstLeaf.Present,
		SurviveV4: surviveV4,
		SurviveV6: surviveV6,
	}

	if resolved.HasAddr {
		if surviveV4 {
			matches, lowerErr := lowerRuleAddresses(&srcLeaf, &dstLeaf, false, ruleSets)
			if lowerErr != nil {
				return ResolvedPolicyMatch{}, lowerErr
			}
			resolved.V4Addr = matches
		}
		if surviveV6 {
			matches, lowerErr := lowerRuleAddresses(&srcLeaf, &dstLeaf, true, ruleSets)
			if lowerErr != nil {
				return ResolvedPolicyMatch{}, lowerErr
			}
			resolved.V6Addr = matches
		}
	}

	if pm.DestinationPort != "" {
		m, portErr := firewall.ResolvePortMatch(leafDestPort, pm.DestinationPort, false, groups, ruleSets)
		if portErr != nil {
			return ResolvedPolicyMatch{}, fmt.Errorf("destination port: %w", portErr)
		}
		resolved.DestPort = m
	}

	if pm.SourcePort != "" {
		m, portErr := firewall.ResolvePortMatch(leafSourcePort, pm.SourcePort, true, groups, ruleSets)
		if portErr != nil {
			return ResolvedPolicyMatch{}, fmt.Errorf("source port: %w", portErr)
		}
		resolved.SourcePort = m
	}

	resolved.Sets = ruleSets.Sets()
	return resolved, nil
}

func hasAddressLeaf(present bool, members []string) bool {
	if present {
		return true
	}
	return len(members) > 0
}

func ruleFamilyConstraint(action PolicyAction) firewall.FamilyConstraint {
	base := firewall.TermFamilyConstraint(policyRoutingTable, firewall.FamilyInet, nil, nil)
	if action.Type != ActionNextHop {
		return base
	}
	if !action.NextHop.IsValid() {
		return base
	}
	if action.NextHop.Is4() {
		base.AllowV6 = false
		base.NoV6Reason = "next-hop action (IPv4 target)"
		return base
	}
	base.AllowV4 = false
	base.NoV4Reason = "next-hop action (IPv6 target)"
	return base
}

func lowerRuleAddresses(srcLeaf, dstLeaf *firewall.ResolvedAddressLeaf, isV6 bool, sets *firewall.TableSetCollector) ([]firewall.Match, error) {
	matches := make([]firewall.Match, 0, 2)
	if srcLeaf.Present {
		m, err := firewall.LowerAddressLeafForFamily(srcLeaf, true, isV6, sets)
		if err != nil {
			return nil, fmt.Errorf("source address: %w", err)
		}
		matches = append(matches, m)
	}
	if dstLeaf.Present {
		m, err := firewall.LowerAddressLeafForFamily(dstLeaf, false, isV6, sets)
		if err != nil {
			return nil, fmt.Errorf("destination address: %w", err)
		}
		matches = append(matches, m)
	}
	return matches, nil
}
