//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- per-family ip rules
// Related: translate.go -- buildActions determines the rules a policy installs

package policyroute

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func init() {
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "policy-route-ipv4", Component: pluginName, Kernel: "CONFIG_IP_MULTIPLE_TABLES",
		ConfigLeaf: "policy route selecting an IPv4 table or next hop", InUse: policyRuleInUse(false),
		CodeAbsent: "doctor-policy-route-ipv4-unavailable", CodeUnknown: "doctor-policy-route-ipv4-unknown",
	})
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "policy-route-ipv6", Component: pluginName, Kernel: "CONFIG_IPV6_MULTIPLE_TABLES",
		ConfigLeaf: "policy route selecting an IPv6 table", InUse: policyRuleInUse(true),
		CodeAbsent: "doctor-policy-route-ipv6-unavailable", CodeUnknown: "doctor-policy-route-ipv6-unknown",
	})
}

// Use the same group resolution and translation as apply. A table action
// can emit rules for both families, while a verdict alone emits none.
// Config verification owns invalid policies and isolates them individually.
func policyRuleInUse(ipv6 bool) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		if tree == nil {
			return false
		}
		policy := tree.GetContainer(configRootPolicy)
		if policy == nil {
			return false
		}
		if len(policy.GetList(configKeyRoute)) == 0 {
			return false
		}
		if block := tree.GetContainer("interface"); block != nil {
			if backend, set := block.Get("backend"); set && backend != "kernel" {
				return false
			}
		}
		var instanceTables map[string]uint32
		if net := tree.GetContainer(networkinstance.ConfigRoot); net != nil {
			if instances, err := networkinstance.ParseMap(map[string]any{networkinstance.ConfigRoot: net.ToPluginMap()}); err == nil {
				instanceTables = make(map[string]uint32, len(instances.Named()))
				for _, inst := range instances.Named() {
					instanceTables[inst.Name] = inst.TableID
				}
			}
		}
		groups := policygroup.FromSection(policy.ToPluginMap())
		for name, entry := range policy.GetList(configKeyRoute) {
			route, err := parsePolicyRoute(name, entry.ToPluginMap())
			if err != nil {
				continue
			}
			for j := range route.Rules {
				rule := &route.Rules[j]
				if rule.Action.Type != ActionNetworkInstance {
					continue
				}
				if rule.Action.NetworkInstance == networkinstance.DefaultName {
					rule.Action.Table = networkinstance.DefaultTableID
					continue
				}
				rule.Action.Table = instanceTables[rule.Action.NetworkInstance]
			}
			routes := []PolicyRoute{route}
			if err := resolvePolicyGroups(routes, groups); err != nil {
				continue
			}
			result, err := newAllocator().translate(routes)
			if err != nil {
				continue
			}
			for _, rule := range result.IPRules {
				if rule.IsV6 == ipv6 {
					return true
				}
			}
		}
		return false
	}
}
