// Design: docs/architecture/policyroute/policy-routing.md -- Policy-routing verify risk warnings
// Related: register.go -- OnConfigVerifyWithContext hookup
// Related: model.go -- PolicyRoute, PolicyRule, PolicyMatch, PolicyAction
package policyroute

import (
	"net/netip"
	"reflect"
	"strings"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	prWarnMgmtChange = "policy-route-mgmt-change"
	prWarnFix        = "verify management routing and run 'commit confirmed 120' or 'commit now force'"
)

// policyRouteRiskWarnings returns structured "risk" warnings when the candidate
// policy-routing configuration adds, changes, moves, or removes rules or tables that
// match the committing session's remote address or egress interface. Warning
// text never includes secret values.
func policyRouteRiskWarnings(prev *policyInstall, candidate []PolicyRoute, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	if origin == nil {
		return nil
	}
	if origin.LocalVerified {
		return nil
	}
	remoteAddr, hasRemote := parsePROriginAddr(origin.RemoteAddr)
	egress := ""
	if origin.SessionRoute != nil {
		egress = strings.TrimSpace(origin.SessionRoute.EgressInterface)
	}
	if !hasRemote && egress == "" {
		return nil
	}

	var prevPolicies []PolicyRoute
	if prev != nil {
		prevPolicies = prev.policies
	}

	prevByName := indexPolicyRoutes(prevPolicies)
	nextByName := indexPolicyRoutes(candidate)
	var warnings []rpc.VerifyWarning

	for name, nextPolicy := range nextByName {
		prevPolicy, existed := prevByName[name]
		if existed && reflect.DeepEqual(prevPolicy, nextPolicy) {
			continue
		}
		warnings = appendPolicyDiffWarnings(warnings, prevPolicy, existed, nextPolicy, remoteAddr, hasRemote, egress)
	}

	for name, prevPolicy := range prevByName {
		if _, stillExists := nextByName[name]; stillExists {
			continue
		}
		if !policyInterfacesMatch(&prevPolicy, egress) {
			continue
		}
		for i := range prevPolicy.Rules {
			rule := prevPolicy.Rules[i]
			if !ruleMatchesMgmt(&rule, remoteAddr, hasRemote) {
				continue
			}
			warnings = append(warnings, rpc.VerifyWarning{
				Code:     prWarnMgmtChange,
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  prSubject(name, rule.Name),
				Message:  prMessage("removing a policy-routing rule matching management traffic may disrupt the committing session", &rule.Action),
				Fix:      prWarnFix,
			})
		}
	}

	return warnings
}

func indexPolicyRoutes(policies []PolicyRoute) map[string]PolicyRoute {
	out := make(map[string]PolicyRoute, len(policies))
	for i := range policies {
		out[policies[i].Name] = policies[i]
	}
	return out
}

func indexPolicyRules(rules []PolicyRule) map[string]PolicyRule {
	out := make(map[string]PolicyRule, len(rules))
	for i := range rules {
		out[rules[i].Name] = rules[i]
	}
	return out
}

// movedRules answers the names of the rules in both prev and next whose place among those
// common rules changed: other common rules run before them than before the commit. The rank
// alone does not say it, because the middle rule of a reversed list keeps its rank. A rule
// that only one of the two holds moves nothing, and gets its own warning.
func movedRules(prev, next []PolicyRule) map[string]bool {
	inNext := indexPolicyRules(next)
	ranks := make(map[string]int, len(prev))
	rank := 0
	for i := range prev {
		if _, common := inNext[prev[i].Name]; common {
			ranks[prev[i].Name] = rank
			rank++
		}
	}

	moved := make(map[string]bool)
	rank = 0
	highest := -1 // The highest old rank of the rules before this one.
	for i := range next {
		old, common := ranks[next[i].Name]
		if !common {
			continue
		}
		// The same rules run before it when its rank is the same and none of them came from behind it.
		if old != rank {
			moved[next[i].Name] = true
		}
		if highest > old {
			moved[next[i].Name] = true
		}
		highest = max(highest, old)
		rank++
	}
	return moved
}

func appendPolicyDiffWarnings(
	warnings []rpc.VerifyWarning,
	prevPolicy PolicyRoute,
	existed bool,
	nextPolicy PolicyRoute,
	remoteAddr netip.Addr,
	hasRemote bool,
	egress string,
) []rpc.VerifyWarning {
	ifaceChanged := !existed || !reflect.DeepEqual(prevPolicy.Interfaces, nextPolicy.Interfaces)
	matchesNextIface := policyInterfacesMatch(&nextPolicy, egress)
	matchesPrevIface := existed && policyInterfacesMatch(&prevPolicy, egress)

	if !matchesNextIface && !matchesPrevIface {
		return warnings
	}

	prevRules := map[string]PolicyRule{}
	if existed {
		prevRules = indexPolicyRules(prevPolicy.Rules)
	}
	nextRules := indexPolicyRules(nextPolicy.Rules)
	moved := movedRules(prevPolicy.Rules, nextPolicy.Rules)

	for i := range nextPolicy.Rules {
		rule := nextPolicy.Rules[i]
		prevRule, ruleExisted := prevRules[rule.Name]
		change := "adding or modifying a policy-routing rule matching management traffic may disrupt the committing session"
		if ruleExisted && reflect.DeepEqual(prevRule, rule) && !ifaceChanged {
			if !moved[rule.Name] {
				continue
			}
			change = "changing which rules run before a policy-routing rule matching management traffic may disrupt the committing session"
		}
		if !isSteeringOrDropAction(&rule.Action) {
			if !ruleExisted {
				continue
			}
			if !isSteeringOrDropAction(&prevRule.Action) {
				continue
			}
		}
		if matchesNextIface && ruleMatchesMgmt(&rule, remoteAddr, hasRemote) {
			warnings = append(warnings, rpc.VerifyWarning{
				Code:     prWarnMgmtChange,
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  prSubject(nextPolicy.Name, rule.Name),
				Message:  prMessage(change, &rule.Action),
				Fix:      prWarnFix,
			})
			continue
		}
		if ruleExisted && matchesPrevIface && ruleMatchesMgmt(&prevRule, remoteAddr, hasRemote) {
			warnings = append(warnings, rpc.VerifyWarning{
				Code:     prWarnMgmtChange,
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  prSubject(nextPolicy.Name, rule.Name),
				Message:  prMessage("modifying a policy-routing rule previously matching management traffic may disrupt the committing session", &prevRule.Action),
				Fix:      prWarnFix,
			})
		}
	}

	if existed && matchesPrevIface {
		for i := range prevPolicy.Rules {
			prevRule := prevPolicy.Rules[i]
			if _, stillExists := nextRules[prevRule.Name]; stillExists {
				continue
			}
			if !ruleMatchesMgmt(&prevRule, remoteAddr, hasRemote) {
				continue
			}
			warnings = append(warnings, rpc.VerifyWarning{
				Code:     prWarnMgmtChange,
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  prSubject(nextPolicy.Name, prevRule.Name),
				Message:  prMessage("removing a policy-routing rule matching management traffic may disrupt the committing session", &prevRule.Action),
				Fix:      prWarnFix,
			})
		}
	}

	return warnings
}

func isSteeringOrDropAction(a *PolicyAction) bool {
	switch a.Type {
	case ActionTable, ActionNextHop, ActionNetworkInstance:
		return true
	case ActionNone:
	}
	switch a.Disposition {
	case DispositionDrop:
		return true
	case DispositionUnspecified, DispositionAccept, DispositionContinue:
		return false
	default:
		return false
	}
}

func policyInterfacesMatch(p *PolicyRoute, egress string) bool {
	if len(p.Interfaces) == 0 {
		return true
	}
	if egress == "" {
		return true
	}
	for i := range p.Interfaces {
		spec := p.Interfaces[i]
		if spec.Wildcard {
			if strings.HasPrefix(egress, spec.Name) {
				return true
			}
			continue
		}
		if spec.Name == egress {
			return true
		}
		if spec.device() == egress {
			return true
		}
	}
	return false
}

func ruleMatchesMgmt(rule *PolicyRule, remoteAddr netip.Addr, hasRemote bool) bool {
	if !hasRemote {
		return true
	}
	m := &rule.Match
	if !m.Resolved.HasAddr && len(m.SourceAddresses) == 0 && len(m.DestinationAddresses) == 0 {
		return true
	}
	if m.Resolved.Resolved {
		if matchesResolvedAddr(m.Resolved.V4Addr, m.Resolved.Sets, remoteAddr) {
			return true
		}
		if matchesResolvedAddr(m.Resolved.V6Addr, m.Resolved.Sets, remoteAddr) {
			return true
		}
		return false
	}
	if rawAddressesContain(m.SourceAddresses, remoteAddr) {
		return true
	}
	if rawAddressesContain(m.DestinationAddresses, remoteAddr) {
		return true
	}
	return false
}

func matchesResolvedAddr(matches []firewall.Match, sets []firewall.Set, addr netip.Addr) bool {
	for _, fm := range matches {
		switch m := fm.(type) {
		case firewall.MatchSourceAddress:
			if firewall.PrefixesContain(m.Prefixes, addr) {
				return true
			}
		case firewall.MatchDestinationAddress:
			if firewall.PrefixesContain(m.Prefixes, addr) {
				return true
			}
		case firewall.MatchInSet:
			for i := range sets {
				if sets[i].Name != m.SetName {
					continue
				}
				if prSetContainsAddr(&sets[i], addr) {
					return true
				}
			}
		default:
		}
	}
	return false
}

func prSetContainsAddr(s *firewall.Set, addr netip.Addr) bool {
	for i := range s.Elements {
		if tokenContainsAddr(s.Elements[i].Value, addr) {
			return true
		}
	}
	return false
}

func rawAddressesContain(tokens []string, addr netip.Addr) bool {
	for _, tok := range tokens {
		if tokenContainsAddr(tok, addr) {
			return true
		}
	}
	return false
}

func tokenContainsAddr(raw string, addr netip.Addr) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if p, err := netip.ParsePrefix(raw); err == nil {
		return p.Contains(addr)
	}
	if a, err := netip.ParseAddr(raw); err == nil {
		return a.Unmap() == addr
	}
	return false
}

func parsePROriginAddr(raw string) (netip.Addr, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return netip.Addr{}, false
	}
	if ap, err := netip.ParseAddrPort(raw); err == nil {
		return ap.Addr().Unmap(), true
	}
	if a, err := netip.ParseAddr(raw); err == nil {
		return a.Unmap(), true
	}
	return netip.Addr{}, false
}

func prSubject(policyName, ruleName string) string {
	var tb textbuf.Buffer
	tb.Str(policyName)
	if ruleName != "" {
		tb.Byte('/').Str(ruleName)
	}
	return tb.String()
}

func prMessage(base string, act *PolicyAction) string {
	var tb textbuf.Buffer
	tb.Str(base)
	switch act.Type {
	case ActionTable:
		tb.Str(" (table ").Uint(uint64(act.Table)).Byte(')')
	case ActionNextHop:
		if act.NextHop.IsValid() {
			tb.Str(" (next-hop ").Addr(act.NextHop).Byte(')')
		}
	case ActionNetworkInstance:
		if act.NetworkInstance != "" {
			tb.Str(" (network-instance ").Str(act.NetworkInstance).Byte(')')
		}
	case ActionNone:
		switch act.Disposition {
		case DispositionDrop:
			tb.Str(" (action drop)")
		case DispositionAccept:
			tb.Str(" (action accept)")
		case DispositionContinue:
			tb.Str(" (action continue)")
		case DispositionUnspecified:
		default:
		}
	default:
	}
	return tb.String()
}
