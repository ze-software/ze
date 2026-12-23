//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- configuration-driven kernel requirements
// Related: register_kernelcap_linux.go -- registrations under test

package routingtable

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: Only an installed rule's address family needs policy tables.
// PREVENTS: Refusing a table declaration with no rule or an unused family.
func TestRoutingRuleKernelCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name, backend, family string
		v4, v6                bool
	}{
		{"table only", "", "", false, false},
		{"default backend", "", "ipv4", true, false},
		{"kernel", "kernel", "ipv6", false, true},
		{"other backend", "vpp", "ipv4", false, false},
	} {
		tree := config.NewTree()
		if tc.backend != "" {
			tree.GetOrCreateContainer("interface").Set("backend", tc.backend)
		}
		routing := tree.GetOrCreateContainer("routing")
		table := config.NewTree()
		table.Set("id", "101")
		routing.AddListEntry("table", "blue", table)
		if tc.family != "" {
			rule := config.NewTree()
			rule.Set("family", tc.family)
			rule.Set("table", "blue")
			rule.Set("priority", "1100")
			rule.Set("mark", "42")
			routing.AddListEntry("rule", "steer", rule)
		}
		want := map[string]bool{
			"routing-rule-ipv4": tc.v4,
			"routing-rule-ipv6": tc.v6,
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
			t.Fatalf("missing routing rule registrations: %v", want)
		}
	}
}
