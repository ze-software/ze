// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP firewall interface role provider
// Related: interface_roles.go -- firewall-vpp interface role provider
// Related: register.go -- init registration of firewall-vpp provider

package firewallvpp

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

func parseFirewallRoleTree(t *testing.T, input string) *config.Tree {
	t.Helper()
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("load YANG schema: %v", err)
	}
	tree, err := config.NewParser(schema).Parse(input)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	return tree
}

// TestInterfaceRoleProviderRegistered verifies init() registers firewall-vpp.
//
// VALIDATES: duplicate registration of firewall-vpp is rejected after package init.
// PREVENTS: silently leaving firewall-vpp unregistered from VPP role validation.
func TestInterfaceRoleProviderRegistered(t *testing.T) {
	err := vppcomp.RegisterInterfaceRoleProvider(interfaceRoleProviderName, func(*config.Tree) ([]vppcomp.InterfaceUsage, error) {
		return nil, nil
	})
	if err == nil {
		t.Fatal("expected duplicate-registration error for firewall-vpp, got nil")
	}
}

// TestInterfaceRoleUsagesGlobalChainsEmitNone checks zero false positives.
//
// VALIDATES: firewall backend vpp with global filter/NAT44 chains, firewall
// backend kernel, omitted backend (schema default kernel), and nil trees all
// emit zero per-interface usages.
// PREVENTS: global VPP firewall chains producing false-positive interface conflicts.
func TestInterfaceRoleUsagesGlobalChainsEmitNone(t *testing.T) {
	if got, err := interfaceRoleUsages(nil); err != nil || len(got) != 0 {
		t.Fatalf("nil tree: got (%+v, %v), want (nil, nil)", got, err)
	}
	cases := []struct {
		name  string
		input string
	}{
		{
			name: "vpp global filter and nat chains",
			input: `
firewall {
	backend vpp;
	table wan {
		family ip;
		chain input {
			type filter;
			hook input;
			priority 0;
			policy accept;
		}
		chain post {
			type nat;
			hook postrouting;
			priority 100;
			policy accept;
			term masq {
				then {
					masquerade {
					}
				}
			}
		}
	}
}
`,
		},
		{
			name: "explicit kernel",
			input: `
firewall {
	backend kernel;
}
`,
		},
		{
			name: "omitted backend defaults to kernel",
			input: `
firewall {
}
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := parseFirewallRoleTree(t, tc.input)
			got, err := interfaceRoleUsages(tree)
			if err != nil {
				t.Fatalf("interfaceRoleUsages: %v", err)
			}
			if len(got) != 0 {
				t.Fatalf("expected zero usages, got %+v", got)
			}
		})
	}
}
