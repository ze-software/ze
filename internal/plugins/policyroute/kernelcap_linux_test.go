//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- configuration-driven kernel requirements
// Related: register_kernelcap_linux.go -- registrations under test

package policyroute

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: Family selection follows the ip rules the translator emits.
// PREVENTS: Requiring both families for verdicts and missing group matches.
func TestPolicyRouteKernelCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name, action, value, match, backend string
		v4, v6                              bool
	}{
		{"verdict", "drop", "", "", "", false, false},
		{"unqualified", "table", "101", "", "", true, false},
		{"auto table", "next-hop", "192.0.2.1", "", "", true, false},
		{"IPv6 only", "table", "101", "2001:db8::/32", "kernel", false, true},
		{"mixed group", "table", "101", "@both", "", true, true},
		{"network instance", "network-instance", "red", "", "", true, true},
		{"other backend", "table", "101", "", "vpp", false, false},
	} {
		tree := policyRouteTree()
		inst := config.NewTree()
		inst.Set("table", "1001")
		tree.GetOrCreateContainer("network").AddListEntry("instance", "red", inst)
		if tc.backend != "" {
			tree.GetOrCreateContainer("interface").Set("backend", tc.backend)
		}
		policy := tree.GetContainer(policyRoot)
		group := config.NewTree()
		group.SetLeafListMembers("cidr", []string{"192.0.2.0/24", "2001:db8::/32"})
		policy.AddListEntry("address-group", "both", group)
		rule := policy.GetList("route")["pbr"].GetList("rule")["r1"]
		if tc.match != "" {
			rule.GetOrCreateContainer("when").SetLeafListMembers(leafDestAddr, []string{tc.match})
		}
		then := rule.GetOrCreateContainer("then")
		if tc.action != "drop" {
			then.Set("accept", "")
		}
		then.Set(tc.action, tc.value)
		want := map[string]bool{
			"policy-route-ipv4": tc.v4,
			"policy-route-ipv6": tc.v6,
		}
		for _, capability := range kernelcap.Capabilities() {
			use, owned := want[capability.Subsystem]
			if !owned {
				continue
			}
			if got := capability.InUse(tree); got != use {
				t.Errorf("%s: %s in use = %t, want %t", tc.name, capability.Subsystem, got, use)
			}
			delete(want, capability.Subsystem)
		}
		if len(want) != 0 {
			t.Fatalf("missing policy route registrations: %v", want)
		}
	}
}
