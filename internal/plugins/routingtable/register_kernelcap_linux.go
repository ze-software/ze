//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- standalone mark rules
// Related: rule.go -- standalone rule family selection

package routingtable

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	rt "github.com/ze-software/ze/internal/core/routingtable"
)

func init() {
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "routing-rule-ipv4", Component: pluginName, Kernel: "CONFIG_IP_MULTIPLE_TABLES",
		ConfigLeaf: "routing rule with family ipv4", InUse: routingRuleInUse(RuleFamilyIPv4),
		CodeAbsent: "doctor-routing-rule-ipv4-unavailable", CodeUnknown: "doctor-routing-rule-ipv4-unknown",
	})
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "routing-rule-ipv6", Component: pluginName, Kernel: "CONFIG_IPV6_MULTIPLE_TABLES",
		ConfigLeaf: "routing rule with family ipv6", InUse: routingRuleInUse(RuleFamilyIPv6),
		CodeAbsent: "doctor-routing-rule-ipv6-unavailable", CodeUnknown: "doctor-routing-rule-ipv6-unknown",
	})
}

// A table name alone holds no kernel state. Only a rule selects a family.
func routingRuleInUse(family RuleFamily) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		if tree == nil {
			return false
		}
		routing := tree.GetContainer(rt.ConfigRoot)
		if routing == nil {
			return false
		}
		if block := tree.GetContainer("interface"); block != nil {
			if backend, set := block.Get("backend"); set && backend != "kernel" {
				return false
			}
		}
		for _, rule := range routing.GetList(rt.RuleListKey) {
			raw, _ := rule.Get("family")
			if got, valid := parseRuleFamily(raw); valid && got == family {
				return true
			}
		}
		return false
	}
}
