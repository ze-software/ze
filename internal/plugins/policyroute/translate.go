// Design: docs/architecture/policyroute/policy-routing.md -- config to nftables/ip-rule translation
// Related: sets.go -- resolves policy groups into ResolvedPolicyMatch before translation

package policyroute

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const policyRoutingTable = "ze_pr"

// ipRuleSpec pairs a fwmark rule with its address family (AF_INET or AF_INET6).
type ipRuleSpec struct {
	Priority int
	Mark     uint32
	Mask     uint32
	Table    uint32
	IsV6     bool
}

func (r ipRuleSpec) markRule() iprule.Mark {
	return iprule.Mark{
		Priority: r.Priority,
		Mark:     r.Mark,
		Mask:     r.Mask,
		Table:    r.Table,
	}
}

type translationResult struct {
	Tables     []firewall.Table
	IPRules    []ipRuleSpec
	AutoRoutes []autoRouteSpec
}

// autoRouteSpec is the default route of one auto table. NextHop is the zero Addr
// only for a route an earlier process left behind (linuxRuleManager.leftBehind):
// the ip rule that led to it names the table and not the next hop.
type autoRouteSpec struct {
	Table   uint32
	NextHop netip.Addr
}

func (a *allocator) translate(policies []PolicyRoute) (*translationResult, error) {
	work, err := ensureResolvedPolicies(policies)
	if err != nil {
		return nil, err
	}

	sets, err := referencedSets(work)
	if err != nil {
		return nil, err
	}

	result := &translationResult{}
	basePriority := 100

	// Type is FILTER, not ROUTE. nftables only accepts a `type route` chain on the
	// OUTPUT hook -- it exists to force a re-route of LOCALLY GENERATED packets
	// after a mark change. At prerouting the kernel rejects the combination with
	// EOPNOTSUPP, which surfaces as "netlink receive: operation not supported" and
	// takes the whole policy-routes plugin down at startup, so every test/policy
	// case timed out. Marking at prerouting in a filter chain is the correct and
	// standard way to drive `ip rule fwmark`: the routing decision for forwarded
	// traffic happens after prerouting, so it sees the mark this chain sets.
	chain := firewall.Chain{
		Name:     "prerouting",
		IsBase:   true,
		Type:     firewall.ChainFilter,
		Hook:     firewall.HookPrerouting,
		Priority: -150,
		Policy:   firewall.PolicyAccept,
	}

	for i := range work {
		terms, rules, autoRoutes, err := a.translatePolicy(&work[i], &basePriority)
		if err != nil {
			return nil, fmt.Errorf("policy %q: %w", work[i].Name, err)
		}
		chain.Terms = append(chain.Terms, terms...)
		result.IPRules = append(result.IPRules, rules...)
		result.AutoRoutes = append(result.AutoRoutes, autoRoutes...)
	}

	if len(chain.Terms) > 0 {
		result.Tables = []firewall.Table{{
			Name:   policyRoutingTable,
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{chain},
			Sets:   sets,
		}}
	}

	return result, nil
}

// ensureResolvedPolicies returns policies with every rule's Match.Resolved
// populated. Production deliveries arrive resolved from parsePolicySections;
// callers constructing PolicyRoute values directly resolve against an
// undelivered lookup so literal rules work while unresolved @group references
// fail closed.
func ensureResolvedPolicies(policies []PolicyRoute) ([]PolicyRoute, error) {
	needsResolve := false
	for i := range policies {
		for j := range policies[i].Rules {
			if !policies[i].Rules[j].Match.Resolved.Resolved {
				needsResolve = true
				break
			}
		}
		if needsResolve {
			break
		}
	}
	if !needsResolve {
		return policies, nil
	}
	work := make([]PolicyRoute, len(policies))
	for i := range policies {
		work[i] = policies[i]
		work[i].Rules = slices.Clone(policies[i].Rules)
		for j := range work[i].Rules {
			if work[i].Rules[j].Match.Resolved.Resolved {
				continue
			}
			resolved, err := resolvePolicyRuleMatch(&work[i].Rules[j], policygroup.Lookup{})
			if err != nil {
				return nil, fmt.Errorf("policy %q: rule %q: %w", work[i].Name, work[i].Rules[j].Name, err)
			}
			work[i].Rules[j].Match.Resolved = resolved
		}
	}
	return work, nil
}

// referencedSets deduplicates every policy-group and empty-address set
// referenced by policies into one table set slice for ze_pr, refusing any
// generated-name collision between distinct origins.
func referencedSets(policies []PolicyRoute) ([]firewall.Set, error) {
	collector := firewall.NewTableSetCollector()
	for i := range policies {
		for j := range policies[i].Rules {
			for _, set := range policies[i].Rules[j].Match.Resolved.Sets {
				if err := collector.Add(set, setOrigin(set)); err != nil {
					return nil, err
				}
			}
		}
	}
	return collector.Sets(), nil
}

func setOrigin(s firewall.Set) string {
	var tb textbuf.Buffer
	if s.GroupName == "" {
		return tb.Str("empty address match (").Str(s.Type.String()).Byte(')').String()
	}
	if s.Type == firewall.SetTypeInetService {
		return tb.Str("policy port-group ").Str(s.GroupName).String()
	}
	return tb.Str("policy address-group ").Str(s.GroupName).Str(" (").Str(s.Type.String()).Byte(')').String()
}

func (a *allocator) translatePolicy(policy *PolicyRoute, basePriority *int) ([]firewall.Term, []ipRuleSpec, []autoRouteSpec, error) {
	var terms []firewall.Term
	var ipRules []ipRuleSpec
	var autoRoutes []autoRouteSpec

	explicitRules := make(map[string]bool, len(policy.Rules))
	for i := range policy.Rules {
		explicitRules[policy.Rules[i].Name] = true
	}

	for i := range policy.Rules {
		rule := &policy.Rules[i]
		nonAddr, err := buildNonAddressMatches(&rule.Match)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("rule %q: %w", rule.Name, err)
		}

		res := &rule.Match.Resolved
		base := policy.Name + "-" + rule.Name
		dualFamily := res.HasAddr && res.SurviveV4 && res.SurviveV6
		if dualFamily {
			twinRule := rule.Name + "_v6"
			if explicitRules[twinRule] {
				return nil, nil, nil, twinRuleCollisionError(policy.Name, rule.Name, twinRule)
			}
		}

		needV4, needV6 := ruleIPRuleFamilies(res)
		actions, ruleSpecs, routeSpecs, err := a.buildActions(policy.Name, rule, needV4, needV6, basePriority)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("rule %q: %w", rule.Name, err)
		}

		switch {
		case !res.HasAddr:
			terms = append(terms, ruleTerms(policy, base, nonAddr, actions)...)
		case dualFamily:
			v4Matches := append(slices.Clone(res.V4Addr), nonAddr...)
			v6Matches := append(slices.Clone(res.V6Addr), nonAddr...)
			terms = append(terms, ruleTerms(policy, base, v4Matches, actions)...)
			terms = append(terms, ruleTerms(policy, base+"_v6", v6Matches, slices.Clone(actions))...)
		case res.SurviveV4:
			v4Matches := append(slices.Clone(res.V4Addr), nonAddr...)
			terms = append(terms, ruleTerms(policy, base, v4Matches, actions)...)
		default:
			v6Matches := append(slices.Clone(res.V6Addr), nonAddr...)
			terms = append(terms, ruleTerms(policy, base, v6Matches, actions)...)
		}

		ipRules = append(ipRules, ruleSpecs...)
		autoRoutes = append(autoRoutes, routeSpecs...)
	}

	return terms, ipRules, autoRoutes, nil
}

// ruleIPRuleFamilies reports which address families need an ip rule for one
// policy rule. Rules with no address predicate keep a single IPv4 rule; rules
// with address predicates install rules for every surviving family.
func ruleIPRuleFamilies(res *ResolvedPolicyMatch) (needV4, needV6 bool) {
	if !res.HasAddr {
		return true, false
	}
	return res.SurviveV4, res.SurviveV6
}

func twinRuleCollisionError(policyName, sourceRule, twinRule string) error {
	var tb textbuf.Buffer
	problem := tb.Str("generated IPv6 twin rule ").Quoted(twinRule).Str(" collides with another rule in policy route ").Str(policyName).String()
	why := "Dual-stack rules in ze_pr synthesize a <rule>_v6 twin beside <rule>."
	fix := tb.Reset().Str("rename policy route ").Str(policyName).Str(" rule ").Str(sourceRule).
		Str(" or rule ").Str(twinRule).String()
	return opererr.New(problem, why, fix)
}

// ruleTerms returns the terms one rule (or one family twin of a rule) installs:
// one term for each interface the policy names, and one term carrying no
// interface match where it names none.
//
// The interface leaf-list is an OR, because a packet arrives on exactly one
// interface and carries one name. nftables ANDs the matches inside a rule and
// has no branch inside one, so the alternatives cannot share a term: two
// interface matches in one term ask for a packet whose input interface is both
// names at once, which no packet satisfies. Separate terms become separate
// rules, and separate rules are how nftables ORs.
//
// The order the rules run in is unchanged. At most one term of the group can
// match a given packet, so their relative order decides nothing, and the group
// sits where the single term sat: after the terms of the previous rule and
// before those of the next, in the order the policy's `order` leaf established.
//
// Each term gets its own matches and actions slice. The mark and the ip rule
// are allocated once for the rule, before this call, so the group shares one
// mark and one ip rule rather than one per interface.
//
// The clone is on the per-interface branch alone. Several terms sharing one
// actions slice would alias, and no reader can see from a term that its
// neighbor holds the same backing array; the single term of the no-interface
// branch has nobody to alias with, so it takes the caller's slice as it is.
func ruleTerms(policy *PolicyRoute, base string, ruleMatches []firewall.Match, actions []firewall.Action) []firewall.Term {
	if len(policy.Interfaces) == 0 {
		return []firewall.Term{{Name: base, Matches: ruleMatches, Actions: actions}}
	}

	terms := make([]firewall.Term, 0, len(policy.Interfaces))
	for i, iface := range policy.Interfaces {
		matches := make([]firewall.Match, 0, 1+len(ruleMatches))
		matches = append(matches, firewall.MatchInputInterface{
			Name:     iface.Name,
			Wildcard: iface.Wildcard,
		})
		matches = append(matches, ruleMatches...)

		terms = append(terms, firewall.Term{
			Name:    termName(base, i, len(policy.Interfaces)),
			Matches: matches,
			Actions: slices.Clone(actions),
		})
	}
	return terms
}

// termName names the term an interface gets inside a rule's group. One
// interface keeps the <policy>-<rule> name the operator reads in the docs and
// in `show firewall ruleset`. Several interfaces take the interface's 1-based
// position in the leaf-list, because the counters of two terms that share a
// name merge into one row (mergeRuleCounters,
// internal/plugins/firewall/nft/backend_linux.go) and the show output would
// then report the group's total once for each interface.
//
// The position rather than the interface name: the name is operator input, it
// reaches the operator again through Rule.UserData and every show path, and it
// tells the reader nothing the position does not.
//
// No check stands behind that choice, so do not read one into it. ValidateName
// (internal/component/firewall/model.go) reaches a term name only from
// validateTerm. Only ValidateTables calls validateTerm, and ValidateTables has
// two callers (internal/component/firewall/engine.go). Both read the firewall
// engine's OWN cfg.Tables. firewall.RegisterTables checks the ze_ table-name
// prefix and nothing else. A term this plugin registers is therefore never
// name-checked.
func termName(base string, index, count int) string {
	if count == 1 {
		return base
	}
	return base + "-" + strconv.Itoa(index+1)
}

func buildNonAddressMatches(pm *PolicyMatch) ([]firewall.Match, error) {
	var matches []firewall.Match

	if pm.Protocol != "" {
		matches = append(matches, firewall.MatchProtocol{Protocol: pm.Protocol})
	}

	if pm.Resolved.DestPort != nil {
		matches = append(matches, pm.Resolved.DestPort)
	}

	if pm.Resolved.SourcePort != nil {
		matches = append(matches, pm.Resolved.SourcePort)
	}

	if pm.TCPFlags != "" {
		flags, mask, err := firewall.ParseTCPFlags(pm.TCPFlags)
		if err != nil {
			return nil, fmt.Errorf("tcp-flags: %w", err)
		}
		matches = append(matches, firewall.MatchTCPFlags{Flags: flags, Mask: mask})
	}

	return matches, nil
}

func (a *allocator) buildActions(policyName string, rule *PolicyRule, needV4, needV6 bool, basePriority *int) ([]firewall.Action, []ipRuleSpec, []autoRouteSpec, error) {
	var actions []firewall.Action
	var ipRules []ipRuleSpec
	var autoRoutes []autoRouteSpec

	if rule.Action.TCPMSS > 0 {
		actions = append(actions, firewall.SetTCPMSS{Size: rule.Action.TCPMSS})
	}

	switch rule.Action.Type {
	case 0:
		// A rule without a terminal action retains any TCP-MSS adjustment.
	case ActionAccept:
		actions = append(actions, firewall.Accept{})

	case ActionDrop:
		actions = append(actions, firewall.Drop{})

	case ActionTable:
		mark, err := a.allocateMark(markKey(policyName, rule.Action.Table))
		if err != nil {
			return nil, nil, nil, err
		}
		actions = append(actions, firewall.SetMark{Value: mark, Mask: 0xFFFFFFFF})
		if needV4 {
			ipRules = append(ipRules, ipRuleSpec{
				Priority: *basePriority,
				Mark:     mark,
				Mask:     0xFFFFFFFF,
				Table:    rule.Action.Table,
				IsV6:     false,
			})
		}
		if needV6 {
			ipRules = append(ipRules, ipRuleSpec{
				Priority: *basePriority,
				Mark:     mark,
				Mask:     0xFFFFFFFF,
				Table:    rule.Action.Table,
				IsV6:     true,
			})
		}
		*basePriority++

	case ActionNextHop:
		tbl, isNew, err := a.allocateTable(rule.Action.NextHop)
		if err != nil {
			return nil, nil, nil, err
		}
		mark, err := a.allocateMark(markKeyNextHop(policyName, rule.Action.NextHop))
		if err != nil {
			return nil, nil, nil, err
		}
		actions = append(actions, firewall.SetMark{Value: mark, Mask: 0xFFFFFFFF})
		ipRules = append(ipRules, ipRuleSpec{
			Priority: *basePriority,
			Mark:     mark,
			Mask:     0xFFFFFFFF,
			Table:    tbl,
			IsV6:     rule.Action.NextHop.Is6(),
		})
		*basePriority++
		if isNew {
			autoRoutes = append(autoRoutes, autoRouteSpec{
				Table:   tbl,
				NextHop: rule.Action.NextHop,
			})
		}
	default:
		panic("BUG: policyroute: invalid action type")
	}

	return actions, ipRules, autoRoutes, nil
}
