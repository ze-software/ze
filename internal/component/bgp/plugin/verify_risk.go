// Design: docs/architecture/config/transaction-protocol.md -- BGP session-path risk warnings
// Related: register.go -- OnConfigVerifyWithContext emits BGP risk warnings

package plugin

import (
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	riskCodeBGPRootRemoved   = "bgp-session-root-removed"
	riskCodeBGPRootDisabled  = "bgp-session-root-disabled"
	riskCodeBGPPeerRemoved   = "bgp-session-peer-removed"
	riskCodeBGPPeerDisabled  = "bgp-session-peer-disabled"
	riskCodeBGPPolicyChanged = "bgp-session-policy-changed"
	riskCodeBGPGroupChanged  = "bgp-session-group-changed"

	bgpRiskFix = "run commit confirmed <seconds> to apply with automatic rollback, or commit now force to override risk warnings"
)

// bgpSecretKeys lists sensitive leaves stripped before comparing submaps so
// secret changes never trigger false risk-text leaks.
var bgpSecretKeys = map[string]bool{
	"password":       true,
	"md5":            true,
	"secret":         true,
	"key":            true,
	"keychain":       true,
	"authentication": true,
	"ao":             true,
}

func checkBGPRiskWarnings(runningTree, candidateTree map[string]any, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	if origin == nil {
		return nil
	}
	if origin.LocalVerified {
		return nil
	}
	if origin.SessionRoute == nil {
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(origin.SessionRoute.RouteProtocol), "bgp") {
		return nil
	}
	if len(runningTree) == 0 {
		return nil
	}

	routePrefix := strings.TrimSpace(origin.SessionRoute.RoutePrefix)
	nextHop, _ := netip.ParseAddr(strings.TrimSpace(origin.SessionRoute.NextHop))
	if nextHop.IsValid() {
		nextHop = nextHop.Unmap()
	}

	var warnings []rpc.VerifyWarning
	add := func(code, subject, message string) {
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     code,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  message,
			Fix:      bgpRiskFix,
		})
	}

	if len(candidateTree) == 0 {
		msg := "removes BGP configuration carrying the management session route"
		if routePrefix != "" {
			msg += " " + routePrefix
		}
		add(riskCodeBGPRootRemoved, "bgp", msg)
		return warnings
	}
	if !mapBoolTrue(runningTree, "disable") && mapBoolTrue(candidateTree, "disable") {
		msg := "disables BGP carrying the management session route"
		if routePrefix != "" {
			msg += " " + routePrefix
		}
		add(riskCodeBGPRootDisabled, "bgp", msg)
	}

	runPeers, _ := runningTree["peer"].(map[string]any)
	candPeers, _ := candidateTree["peer"].(map[string]any)
	runGroups, _ := runningTree["group"].(map[string]any)
	candGroups, _ := candidateTree["group"].(map[string]any)

	affectedGroups := make(map[string]bool)
	peerNames := sortedMapKeys(runPeers)
	for _, peerName := range peerNames {
		rp, ok := runPeers[peerName].(map[string]any)
		if !ok {
			continue
		}
		if nextHop.IsValid() {
			remoteIP := peerRemoteIP(rp)
			if !remoteIP.IsValid() {
				continue
			}
			if remoteIP != nextHop {
				continue
			}
		}
		if groupName, _ := rp["group"].(string); groupName != "" {
			affectedGroups[groupName] = true
		}

		cp, exists := candPeers[peerName].(map[string]any)
		if !exists {
			msg := "removes BGP peer " + peerName + " carrying session route"
			if routePrefix != "" {
				msg += " " + routePrefix
			}
			add(riskCodeBGPPeerRemoved, "peer "+peerName, msg)
			continue
		}
		if !mapBoolTrue(rp, "disable") && mapBoolTrue(cp, "disable") {
			msg := "disables BGP peer " + peerName + " carrying session route"
			if routePrefix != "" {
				msg += " " + routePrefix
			}
			add(riskCodeBGPPeerDisabled, "peer "+peerName, msg)
		}
		if peerPolicyOrRoutingChanged(rp, cp) {
			msg := "modifies routing or policy configuration on BGP peer " + peerName
			if routePrefix != "" {
				msg += " affecting session route " + routePrefix
			}
			add(riskCodeBGPPolicyChanged, "peer "+peerName, msg)
		}
	}

	groupNames := sortedMapKeys(runGroups)
	for _, groupName := range groupNames {
		if nextHop.IsValid() && !affectedGroups[groupName] {
			continue
		}
		rg, ok := runGroups[groupName].(map[string]any)
		if !ok {
			continue
		}
		cg, exists := candGroups[groupName].(map[string]any)
		if !exists {
			msg := "removes BGP group " + groupName + " used by peers carrying session route"
			if routePrefix != "" {
				msg += " " + routePrefix
			}
			add(riskCodeBGPGroupChanged, "group "+groupName, msg)
			continue
		}
		if !mapBoolTrue(rg, "disable") && mapBoolTrue(cg, "disable") {
			msg := "disables BGP group " + groupName + " used by peers carrying session route"
			if routePrefix != "" {
				msg += " " + routePrefix
			}
			add(riskCodeBGPGroupChanged, "group "+groupName, msg)
			continue
		}
		if peerPolicyOrRoutingChanged(rg, cg) {
			msg := "modifies routing or policy configuration on BGP group " + groupName
			if routePrefix != "" {
				msg += " affecting session route " + routePrefix
			}
			add(riskCodeBGPGroupChanged, "group "+groupName, msg)
		}
	}

	return warnings
}

func peerRemoteIP(peer map[string]any) netip.Addr {
	conn, _ := peer["connection"].(map[string]any)
	remote, _ := conn["remote"].(map[string]any)
	raw, _ := remote["ip"].(string)
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

func mapBoolTrue(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	switch v := m[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	default:
		return false
	}
}

func peerPolicyOrRoutingChanged(before, after map[string]any) bool {
	for _, key := range []string{"policy", "filter", "rib", "family", "connection", "local-as", "remote-as", "router-id", "next-hop"} {
		if !reflect.DeepEqual(stripSecrets(before[key]), stripSecrets(after[key])) {
			return true
		}
	}
	return false
}

func stripSecrets(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(tv))
		for k, val := range tv {
			if bgpSecretKeys[strings.ToLower(k)] {
				continue
			}
			out[k] = stripSecrets(val)
		}
		return out
	case []any:
		out := make([]any, len(tv))
		for i := range tv {
			out[i] = stripSecrets(tv[i])
		}
		return out
	default:
		return v
	}
}

func sortedMapKeys(m map[string]any) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
