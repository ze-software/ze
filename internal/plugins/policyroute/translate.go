// Design: docs/architecture/policyroute/policy-routing.md -- config to nftables/ip-rule translation
// Related: guard.go -- the arrival rule and the guards of members
// Related: device.go -- the kernel device of each interface a policy names
// Related: sets.go -- resolves policy groups into ResolvedPolicyMatch before translation

package policyroute

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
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

	// numbers are the marks and auto tables this result uses, for the next one to keep.
	numbers numbers

	// guarded names the network instances whose addresses the guards of Tables need, in
	// the order of their sets (guard.go).
	guarded []string
}

// autoRouteSpec is the default route of one auto table. NextHop is the zero Addr
// only for a route read from the kernel (linuxRuleManager.held) that has no single
// gateway, which policy routing never writes. Member is the interface the route names in
// a named network instance, and empty in the default one, where the kernel chooses.
type autoRouteSpec struct {
	Table   uint32
	NextHop netip.Addr
	Member  string
}

func (a *allocator) translate(policies []PolicyRoute) (*translationResult, error) {
	for i := range policies {
		for j := range policies[i].Rules {
			rule := &policies[i].Rules[j]
			if rule.Action.Type != ActionNetworkInstance {
				continue
			}
			if rule.Action.Table == 0 && rule.Action.NetworkInstance != networkinstance.DefaultName {
				return nil, fmt.Errorf("policy route %q rule %q: network-instance %q table is unresolved",
					policies[i].Name, rule.Name, rule.Action.NetworkInstance)
			}
		}
	}
	work, err := ensureResolvedPolicies(policies)
	if err != nil {
		return nil, err
	}

	sets, err := referencedSets(work)
	if err != nil {
		return nil, err
	}

	wanted, err := destinationsOf(work)
	if err != nil {
		return nil, err
	}
	result := &translationResult{}
	if err := a.steer(wanted, result); err != nil {
		return nil, err
	}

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

	chains := []firewall.Chain{chain}
	if len(result.numbers.marks) > 0 {
		jump, arrival := arrivalRule()
		chain.Terms = append(chain.Terms, jump)
		chains = append(chains, arrival)
	}
	var guards guardList
	for i := range work {
		terms, err := translatePolicy(&work[i], result.numbers.marks, &guards)
		if err != nil {
			return nil, fmt.Errorf("policy %q: %w", work[i].Name, err)
		}
		chain.Terms = append(chain.Terms, terms...)
	}

	if len(chain.Terms) > 0 {
		chains[0] = chain
		for _, instance := range guards.instances {
			sets = append(sets, guardSets(instance, nil)...)
		}
		result.guarded = guards.instances
		result.Tables = []firewall.Table{{
			Name:   policyRoutingTable,
			Family: firewall.FamilyInet,
			Chains: append(chains, guards.chains...),
			Sets:   sets,
		}}
	}

	return result, nil
}

// destinationsOf lists the different destinations of policies in the order the rules name
// them, and refuses more than fit (checkLimits).
func destinationsOf(policies []PolicyRoute) ([]destination, error) {
	var wanted []destination
	seen := make(map[destination]bool)
	for i := range policies {
		for j := range policies[i].Rules {
			for _, band := range policyBands(&policies[i]) {
				d, steers := destinationOf(&policies[i].Rules[j], band)
				if !steers {
					continue
				}
				if seen[d] {
					continue
				}
				seen[d] = true
				wanted = append(wanted, d)
			}
		}
	}
	if err := checkLimits(wanted); err != nil {
		return nil, err
	}
	return wanted, nil
}

// destinationOf answers where a rule sends its packets, and false for a rule that sends
// them nowhere: one with no routing target (accept, drop, or continue without table/next-hop).
func destinationOf(rule *PolicyRule, band ruleBand) (destination, bool) {
	// Rules without a routing target leave the routing alone.
	switch rule.Action.Type {
	case ActionNone:
		return destination{}, false
	case ActionTable:
		v4, v6 := ruleIPRuleFamilies(rule.Action.Type, &rule.Match.Resolved)
		return destination{Table: rule.Action.Table, IPv4: v4, IPv6: v6, Band: band}, true
	case ActionNextHop:
		v6 := rule.Action.NextHop.Is6()
		return destination{NextHop: rule.Action.NextHop, Member: rule.Action.Member, IPv4: !v6, IPv6: v6, Band: band}, true
	case ActionNetworkInstance:
		table := rule.Action.Table
		if table == 0 && rule.Action.NetworkInstance == networkinstance.DefaultName {
			table = networkinstance.DefaultTableID
		}
		v4, v6 := ruleIPRuleFamilies(rule.Action.Type, &rule.Match.Resolved)
		return destination{Table: table, IPv4: v4, IPv6: v6, Band: band}, true
	default:
		panic("BUG: policyroute: invalid action type")
	}
}

// policyBands lists the bands a policy needs a mark in. A policy that names no interface
// is one of the default instance.
func policyBands(policy *PolicyRoute) []ruleBand {
	var bands []ruleBand
	for _, spec := range policy.Interfaces {
		if band := spec.band(); !slices.Contains(bands, band) {
			bands = append(bands, band)
		}
	}
	if len(bands) == 0 {
		return []ruleBand{bandDefault}
	}
	return bands
}

// steer gives each destination its mark, its routing rules and, for a next hop, its auto
// table and route. The priority of a rule is its position in its band. The marks differ,
// so the order of these rules decides nothing, and an old and a new rule can have one
// priority for the length of an install.
func (a *allocator) steer(wanted []destination, result *translationResult) error {
	position := make(map[ruleBand]int)
	for _, d := range wanted {
		table := d.Table
		if d.NextHop.IsValid() {
			allocated, isNew, err := a.allocateTable(d.hop())
			if err != nil {
				return err
			}
			table = allocated
			if isNew {
				result.AutoRoutes = append(result.AutoRoutes, autoRouteSpec{Table: table, NextHop: d.NextHop, Member: d.Member})
			}
		}
		mark, err := a.allocateMark(d)
		if err != nil {
			return err
		}
		spec := ipRuleSpec{
			Priority: d.Band.priorities().First + position[d.Band],
			Mark:     mark,
			Mask:     0xFFFFFFFF,
			Table:    table,
		}
		position[d.Band]++
		if d.IPv4 {
			result.IPRules = append(result.IPRules, spec)
		}
		if d.IPv6 {
			spec.IsV6 = true
			result.IPRules = append(result.IPRules, spec)
		}
	}
	result.numbers = a.given
	return nil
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

// translatePolicy answers the terms of one policy. marks MUST hold the mark of each of its
// destinations. guards gets the guard of each term on a member that marks.
func translatePolicy(policy *PolicyRoute, marks map[destination]uint32, guards *guardList) ([]firewall.Term, error) {
	var terms []firewall.Term

	explicitRules := make(map[string]bool, len(policy.Rules))
	for i := range policy.Rules {
		explicitRules[policy.Rules[i].Name] = true
	}

	for i := range policy.Rules {
		rule := &policy.Rules[i]
		nonAddr, err := buildNonAddressMatches(&rule.Match)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", rule.Name, err)
		}

		res := &rule.Match.Resolved
		base := policy.Name + "-" + rule.Name
		dualFamily := res.HasAddr && res.SurviveV4 && res.SurviveV6
		if dualFamily {
			twinRule := rule.Name + twinSuffix
			if explicitRules[twinRule] {
				return nil, twinRuleCollisionError(policy.Name, rule.Name, twinRule)
			}
		}

		actions := make(map[ruleBand][]firewall.Action)
		for _, band := range policyBands(policy) {
			actions[band] = buildActions(rule, band, marks)
		}

		switch {
		case !res.HasAddr:
			terms = append(terms, ruleTerms(policy, base, nonAddr, actions, guards)...)
		case dualFamily:
			v4Matches := append(slices.Clone(res.V4Addr), nonAddr...)
			v6Matches := append(slices.Clone(res.V6Addr), nonAddr...)
			terms = append(terms, ruleTerms(policy, base, v4Matches, actions, guards)...)
			terms = append(terms, ruleTerms(policy, base+twinSuffix, v6Matches, actions, guards)...)
		case res.SurviveV4:
			v4Matches := append(slices.Clone(res.V4Addr), nonAddr...)
			terms = append(terms, ruleTerms(policy, base, v4Matches, actions, guards)...)
		default:
			v6Matches := append(slices.Clone(res.V6Addr), nonAddr...)
			terms = append(terms, ruleTerms(policy, base, v6Matches, actions, guards)...)
		}
	}

	return terms, nil
}

// ruleIPRuleFamilies reports which address families need an ip rule for one
// policy rule. Rules with address predicates install rules for every surviving
// family. When a rule omits address predicates, network-instance steering
// installs both IPv4 and IPv6 ip rules so dual-stack traffic reaches the target
// instance table, while table rules keep a single IPv4 rule.
func ruleIPRuleFamilies(action PolicyActionType, res *ResolvedPolicyMatch) (needV4, needV6 bool) {
	if !res.HasAddr {
		if action == ActionNetworkInstance {
			return true, true
		}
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
// interface match where it names none. An interface is matched by its kernel
// device. One that no device has now gets no term, and the names of the others
// keep their position.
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
// actions holds the actions of each band the policy needs (policyBands), because a member
// of a network instance and an interface of the default one get different marks. The terms
// of one band share one mark and its ip rule, and the mark of a member goes behind a guard.
// Each term gets its own matches and actions
// slice: several terms sharing one would alias, and no reader can see from a term that its
// neighbor holds the same backing array.
func ruleTerms(policy *PolicyRoute, base string, ruleMatches []firewall.Match, actions map[ruleBand][]firewall.Action, guards *guardList) []firewall.Term {
	if len(policy.Interfaces) == 0 {
		return []firewall.Term{{Name: base, Matches: ruleMatches, Actions: slices.Clone(actions[bandDefault])}}
	}

	terms := make([]firewall.Term, 0, len(policy.Interfaces))
	for i, iface := range policy.Interfaces {
		if iface.Absent {
			continue // No packet arrives on it, and its name can be that of another device.
		}
		from := firewall.MatchInputInterface{Name: iface.device()}
		if iface.Wildcard {
			from = firewall.MatchInputInterface{Name: iface.Name, Wildcard: true}
		}
		matches := make([]firewall.Match, 0, 1+len(ruleMatches))
		matches = append(matches, from)
		matches = append(matches, ruleMatches...)

		name := termName(base, i, len(policy.Interfaces))
		terms = append(terms, firewall.Term{
			Name:    name,
			Matches: matches,
			Actions: guards.behind(iface.Instance, policy.excludedFrom(iface), name, slices.Clone(actions[iface.band()])),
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

// buildActions answers the actions of one rule for the packets of one band.
func buildActions(rule *PolicyRule, band ruleBand, marks map[destination]uint32) []firewall.Action {
	var actions []firewall.Action
	if rule.Action.TCPMSS > 0 {
		actions = append(actions, firewall.SetTCPMSS{Size: rule.Action.TCPMSS})
	}

	switch rule.Action.Type {
	case ActionNone:
	case ActionTable, ActionNextHop, ActionNetworkInstance:
		d, _ := destinationOf(rule, band) // all three actions have a destination
		mark, ok := marks[d]
		if !ok {
			panic("BUG: policyroute: a rule whose destination has no mark")
		}
		actions = append(actions, firewall.SetMark{Value: mark, Mask: 0xFFFFFFFF})
	default:
		panic("BUG: policyroute: invalid action type")
	}

	switch rule.Action.Disposition {
	case DispositionAccept:
		actions = append(actions, firewall.Accept{})
	case DispositionDrop:
		actions = append(actions, firewall.Drop{})
	case DispositionContinue:
		// Continue leaves ze_pr chain evaluation running to the next rule.
	case DispositionUnspecified:
		panic("BUG: policyroute: unspecified rule disposition")
	default:
		panic("BUG: policyroute: invalid rule disposition")
	}
	return actions
}
