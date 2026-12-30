// Design: docs/architecture/firewall/README.md -- Firewall verify risk warnings
// Related: engine.go -- OnConfigVerifyWithContext hookup
// Related: model.go -- Table, Chain, Term, Set, Match, Action types
package firewall

import (
	"net/netip"
	"reflect"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	fwWarnMgmtRule  = "firewall-mgmt-rule-change"
	fwWarnMgmtGroup = "firewall-mgmt-group-change"
	fwWarnFix       = "verify management access and run 'commit confirmed 120' or 'commit now force'"
)

// firewallRiskWarnings returns structured "risk" warnings when the candidate
// firewall configuration changes input/management chain rules or referenced
// policy-group sets affecting the committing session's remote address or
// management destination port. Warning text never includes secret values.
func firewallRiskWarnings(active, candidate *firewallConfig, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	if origin == nil {
		return nil
	}
	if origin.LocalVerified {
		return nil
	}
	remoteAddr, hasRemote := parseFirewallOriginAddr(origin.RemoteAddr)
	mgmtPort, hasPort := parseFirewallOriginPort(origin.LocalAddr)
	if !hasRemote && !hasPort {
		return nil
	}
	if candidate == nil {
		return nil
	}

	var activeTables []Table
	if active != nil {
		activeTables = active.Tables
	}

	activeByKey := indexFirewallTablesByKey(activeTables)
	candByKey := indexFirewallTablesByKey(candidate.Tables)
	var warnings []rpc.VerifyWarning

	for key, nextTable := range candByKey {
		prevTable, existed := activeByKey[key]
		warnings = appendFirewallTableRiskWarnings(warnings, prevTable, existed, nextTable, remoteAddr, hasRemote, mgmtPort, hasPort)
	}

	return warnings
}

type fwTableKey struct {
	name   string
	family TableFamily
}

func indexFirewallTablesByKey(tables []Table) map[fwTableKey]Table {
	out := make(map[fwTableKey]Table, len(tables))
	for i := range tables {
		t := tables[i]
		out[fwTableKey{name: t.Name, family: t.Family}] = t
	}
	return out
}

func appendFirewallTableRiskWarnings(
	warnings []rpc.VerifyWarning,
	prevTable Table,
	existed bool,
	nextTable Table,
	remoteAddr netip.Addr,
	hasRemote bool,
	mgmtPort uint16,
	hasPort bool,
) []rpc.VerifyWarning {
	nextSets := indexFirewallSets(nextTable.Sets)
	prevSets := map[string]Set{}
	if existed {
		prevSets = indexFirewallSets(prevTable.Sets)
	}

	nextChains := indexFirewallChains(nextTable.Chains)
	prevChains := map[string]Chain{}
	if existed {
		prevChains = indexFirewallChains(prevTable.Chains)
	}

	nextReachable := inputReachableChains(nextTable.Chains, nextChains)
	prevReachable := map[string]bool{}
	if existed {
		prevReachable = inputReachableChains(prevTable.Chains, prevChains)
	}

	for chainName := range nextReachable {
		nextChain := nextChains[chainName]
		prevChain, chainExisted := prevChains[chainName]

		if nextChain.IsBase && nextChain.Hook == HookInput && nextChain.Policy == PolicyDrop {
			if !chainExisted || prevChain.Policy != PolicyDrop {
				warnings = append(warnings, rpc.VerifyWarning{
					Code:     fwWarnMgmtRule,
					Severity: rpc.VerifyWarningSeverityRisk,
					Subject:  fwSubject(nextTable.OperatorName(), chainName, ""),
					Message:  "input chain policy is set to drop and may block the committing management session",
					Fix:      fwWarnFix,
				})
			}
		}

		restrictive := isChainRestrictive(nextChain, nextChains, nextReachable)
		warnings = appendFirewallChainTermWarnings(
			warnings,
			nextTable.OperatorName(),
			chainName,
			prevChain,
			chainExisted,
			nextChain,
			prevSets,
			nextSets,
			restrictive,
			remoteAddr,
			hasRemote,
			mgmtPort,
			hasPort,
		)
	}

	if existed {
		for chainName := range prevReachable {
			if nextReachable[chainName] {
				continue
			}
			prevChain := prevChains[chainName]
			if !isChainRestrictive(prevChain, prevChains, prevReachable) {
				continue
			}
			for i := range prevChain.Terms {
				term := prevChain.Terms[i]
				if !termAccepts(&term) {
					continue
				}
				if !termMatchesMgmt(&term, prevSets, remoteAddr, hasRemote, mgmtPort, hasPort) {
					continue
				}
				warnings = append(warnings, rpc.VerifyWarning{
					Code:     fwWarnMgmtRule,
					Severity: rpc.VerifyWarningSeverityRisk,
					Subject:  fwSubject(nextTable.OperatorName(), chainName, term.Name),
					Message:  "removing an input/management chain with an accept rule matching the committing session",
					Fix:      fwWarnFix,
				})
			}
		}
	}

	return warnings
}

func appendFirewallChainTermWarnings(
	warnings []rpc.VerifyWarning,
	tableName, chainName string,
	prevChain Chain,
	chainExisted bool,
	nextChain Chain,
	prevSets, nextSets map[string]Set,
	restrictive bool,
	remoteAddr netip.Addr,
	hasRemote bool,
	mgmtPort uint16,
	hasPort bool,
) []rpc.VerifyWarning {
	prevTerms := map[string]Term{}
	if chainExisted {
		for i := range prevChain.Terms {
			prevTerms[prevChain.Terms[i].Name] = prevChain.Terms[i]
		}
	}
	nextTerms := make(map[string]Term, len(nextChain.Terms))
	for i := range nextChain.Terms {
		nextTerms[nextChain.Terms[i].Name] = nextChain.Terms[i]
	}

	for i := range nextChain.Terms {
		term := nextChain.Terms[i]
		prevTerm, termExisted := prevTerms[term.Name]
		sameTerm := termExisted && reflect.DeepEqual(prevTerm, term)

		if termDropsOrRejects(&term) {
			if !sameTerm {
				if termMatchesMgmt(&term, nextSets, remoteAddr, hasRemote, mgmtPort, hasPort) {
					warnings = append(warnings, rpc.VerifyWarning{
						Code:     fwWarnMgmtRule,
						Severity: rpc.VerifyWarningSeverityRisk,
						Subject:  fwSubject(tableName, chainName, term.Name),
						Message:  "new or modified drop/reject rule in input chain may block the committing management session",
						Fix:      fwWarnFix,
					})
					continue
				}
			} else if groupName, changed := mgmtSetChanged(&term, prevSets, nextSets, remoteAddr, hasRemote, mgmtPort, hasPort, false); changed {
				warnings = append(warnings, rpc.VerifyWarning{
					Code:     fwWarnMgmtGroup,
					Severity: rpc.VerifyWarningSeverityRisk,
					Subject:  fwGroupSubject(tableName, chainName, term.Name, groupName),
					Message:  "referenced policy group change adds the committing management session to a drop/reject rule",
					Fix:      fwWarnFix,
				})
				continue
			}
		}

		if termAccepts(&term) && restrictive {
			if !sameTerm {
				if termExisted && termMatchesMgmt(&prevTerm, prevSets, remoteAddr, hasRemote, mgmtPort, hasPort) &&
					!termMatchesMgmt(&term, nextSets, remoteAddr, hasRemote, mgmtPort, hasPort) {
					warnings = append(warnings, rpc.VerifyWarning{
						Code:     fwWarnMgmtRule,
						Severity: rpc.VerifyWarningSeverityRisk,
						Subject:  fwSubject(tableName, chainName, term.Name),
						Message:  "modified accept rule in input chain no longer matches the committing management session",
						Fix:      fwWarnFix,
					})
					continue
				}
			} else if groupName, changed := mgmtSetChanged(&term, prevSets, nextSets, remoteAddr, hasRemote, mgmtPort, hasPort, true); changed {
				warnings = append(warnings, rpc.VerifyWarning{
					Code:     fwWarnMgmtGroup,
					Severity: rpc.VerifyWarningSeverityRisk,
					Subject:  fwGroupSubject(tableName, chainName, term.Name, groupName),
					Message:  "referenced policy group change removes the committing management session from an accept rule",
					Fix:      fwWarnFix,
				})
			}
		}
	}

	if chainExisted && restrictive {
		for i := range prevChain.Terms {
			prevTerm := prevChain.Terms[i]
			if _, stillExists := nextTerms[prevTerm.Name]; stillExists {
				continue
			}
			if !termAccepts(&prevTerm) {
				continue
			}
			if !termMatchesMgmt(&prevTerm, prevSets, remoteAddr, hasRemote, mgmtPort, hasPort) {
				continue
			}
			warnings = append(warnings, rpc.VerifyWarning{
				Code:     fwWarnMgmtRule,
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  fwSubject(tableName, chainName, prevTerm.Name),
				Message:  "removing an accept rule in input chain may block the committing management session",
				Fix:      fwWarnFix,
			})
		}
	}

	return warnings
}

func indexFirewallSets(sets []Set) map[string]Set {
	out := make(map[string]Set, len(sets))
	for i := range sets {
		out[sets[i].Name] = sets[i]
	}
	return out
}

func indexFirewallChains(chains []Chain) map[string]Chain {
	out := make(map[string]Chain, len(chains))
	for i := range chains {
		out[chains[i].Name] = chains[i]
	}
	return out
}

func inputReachableChains(chains []Chain, byName map[string]Chain) map[string]bool {
	visited := map[string]bool{}
	var queue []string
	for i := range chains {
		if chains[i].IsBase && chains[i].Hook == HookInput {
			if !visited[chains[i].Name] {
				visited[chains[i].Name] = true
				queue = append(queue, chains[i].Name)
			}
		}
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		ch, ok := byName[name]
		if !ok {
			continue
		}
		for i := range ch.Terms {
			for _, act := range ch.Terms[i].Actions {
				var target string
				switch a := act.(type) {
				case Jump:
					target = a.Target
				case Goto:
					target = a.Target
				default:
					continue
				}
				if target != "" && !visited[target] {
					if _, exists := byName[target]; exists {
						visited[target] = true
						queue = append(queue, target)
					}
				}
			}
		}
	}
	return visited
}

func isChainRestrictive(ch Chain, allChains map[string]Chain, reachable map[string]bool) bool {
	if ch.IsBase && ch.Hook == HookInput && ch.Policy == PolicyDrop {
		return true
	}
	for i := range ch.Terms {
		if termDropsOrRejects(&ch.Terms[i]) {
			return true
		}
	}
	for name := range reachable {
		other := allChains[name]
		if other.IsBase && other.Hook == HookInput && other.Policy == PolicyDrop {
			return true
		}
	}
	return false
}

func termDropsOrRejects(t *Term) bool {
	for _, act := range t.Actions {
		switch act.(type) {
		case Drop, Reject:
			return true
		default:
		}
	}
	return false
}

func termAccepts(t *Term) bool {
	for _, act := range t.Actions {
		if _, ok := act.(Accept); ok {
			return true
		}
	}
	return false
}

func termMatchesMgmt(
	t *Term,
	sets map[string]Set,
	remoteAddr netip.Addr,
	hasRemote bool,
	mgmtPort uint16,
	hasPort bool,
) bool {
	for _, m := range t.Matches {
		switch match := m.(type) {
		case MatchSourceAddress:
			if hasRemote && !PrefixesContain(match.Prefixes, remoteAddr) {
				return false
			}
		case MatchDestinationPort:
			if hasPort && !portRangesContain(match.Ranges, mgmtPort) {
				return false
			}
		case MatchInSet:
			s, ok := sets[match.SetName]
			if !ok {
				continue
			}
			if match.MatchField == SetFieldSourceAddr && hasRemote {
				if !setContainsAddr(s, remoteAddr) {
					return false
				}
			}
			if match.MatchField == SetFieldDestPort && hasPort {
				if !setContainsPort(s, mgmtPort) {
					return false
				}
			}
		default:
		}
	}
	return true
}

func mgmtSetChanged(
	t *Term,
	prevSets, nextSets map[string]Set,
	remoteAddr netip.Addr,
	hasRemote bool,
	mgmtPort uint16,
	hasPort bool,
	expectRemoved bool,
) (string, bool) {
	for _, m := range t.Matches {
		inSet, ok := m.(MatchInSet)
		if !ok {
			continue
		}
		prevSet, hadPrev := prevSets[inSet.SetName]
		nextSet, hasNext := nextSets[inSet.SetName]
		if !hadPrev && !hasNext {
			continue
		}
		if reflect.DeepEqual(prevSet.Elements, nextSet.Elements) {
			continue
		}
		groupName := nextSet.GroupName
		if groupName == "" {
			groupName = prevSet.GroupName
		}
		if groupName == "" {
			groupName = inSet.SetName
		}
		if inSet.MatchField == SetFieldSourceAddr && hasRemote {
			wasIn := hadPrev && setContainsAddr(prevSet, remoteAddr)
			nowIn := hasNext && setContainsAddr(nextSet, remoteAddr)
			if expectRemoved && wasIn && !nowIn {
				return groupName, true
			}
			if !expectRemoved && !wasIn && nowIn {
				return groupName, true
			}
		}
		if inSet.MatchField == SetFieldDestPort && hasPort {
			wasIn := hadPrev && setContainsPort(prevSet, mgmtPort)
			nowIn := hasNext && setContainsPort(nextSet, mgmtPort)
			if expectRemoved && wasIn && !nowIn {
				return groupName, true
			}
			if !expectRemoved && !wasIn && nowIn {
				return groupName, true
			}
		}
	}
	return "", false
}

func portRangesContain(ranges []PortRange, port uint16) bool {
	for _, r := range ranges {
		if port >= r.Lo && port <= r.Hi {
			return true
		}
	}
	return false
}

func setContainsAddr(s Set, addr netip.Addr) bool {
	if s.Type != SetTypeIPv4 && s.Type != SetTypeIPv6 {
		return false
	}
	for i := range s.Elements {
		val := strings.TrimSpace(s.Elements[i].Value)
		if val == "" {
			continue
		}
		if p, err := netip.ParsePrefix(val); err == nil {
			if p.Contains(addr) {
				return true
			}
			continue
		}
		if a, err := netip.ParseAddr(val); err == nil {
			if a.Unmap() == addr {
				return true
			}
		}
	}
	return false
}

func setContainsPort(s Set, port uint16) bool {
	if s.Type != SetTypeInetService {
		return false
	}
	for i := range s.Elements {
		val := strings.TrimSpace(s.Elements[i].Value)
		if val == "" {
			continue
		}
		if loStr, hiStr, isRange := strings.Cut(val, "-"); isRange {
			lo, errLo := strconv.ParseUint(strings.TrimSpace(loStr), 10, 16)
			hi, errHi := strconv.ParseUint(strings.TrimSpace(hiStr), 10, 16)
			if errLo == nil && errHi == nil && uint64(port) >= lo && uint64(port) <= hi {
				return true
			}
			continue
		}
		p, err := strconv.ParseUint(val, 10, 16)
		if err == nil && uint16(p) == port {
			return true
		}
	}
	return false
}

func parseFirewallOriginAddr(raw string) (netip.Addr, bool) {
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

func parseFirewallOriginPort(raw string) (uint16, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	if ap, err := netip.ParseAddrPort(raw); err == nil {
		if ap.Port() == 0 {
			return 0, false
		}
		return ap.Port(), true
	}
	return 0, false
}

func fwSubject(tableName, chainName, termName string) string {
	var tb textbuf.Buffer
	tb.Str(tableName).Byte('/').Str(chainName)
	if termName != "" {
		tb.Byte('/').Str(termName)
	}
	return tb.String()
}

func fwGroupSubject(tableName, chainName, termName, groupName string) string {
	var tb textbuf.Buffer
	tb.Str(tableName).Byte('/').Str(chainName).Byte('/').Str(termName).Str("@").Str(groupName)
	return tb.String()
}
