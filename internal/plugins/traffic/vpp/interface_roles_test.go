// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- VPP traffic-control interface role provider
// Related: interface_roles.go -- traffic-vpp interface role provider
// Related: register.go -- init registration of traffic-vpp provider

package trafficvpp

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

func parseTrafficRoleTree(t *testing.T, input string) *config.Tree {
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

// TestInterfaceRoleProviderRegistered verifies init() registers traffic-vpp.
//
// VALIDATES: duplicate registration of traffic-vpp is rejected after package init.
// PREVENTS: silently leaving traffic-vpp unregistered from VPP role validation.
func TestInterfaceRoleProviderRegistered(t *testing.T) {
	err := vppcomp.RegisterInterfaceRoleProvider(interfaceRoleProviderName, func(*config.Tree) ([]vppcomp.InterfaceUsage, error) {
		return nil, nil
	})
	if err == nil {
		t.Fatal("expected duplicate-registration error for traffic-vpp, got nil")
	}
}

// TestInterfaceRoleUsagesVPPBackend checks active traffic-control interface roles.
//
// VALIDATES: when traffic/control/backend is vpp, active interface entries emit
// RoleFeature in deterministic sorted order and inactive entries are skipped.
// PREVENTS: missing VPP traffic-control references during conflict or deletion checks.
func TestInterfaceRoleUsagesVPPBackend(t *testing.T) {
	tree := parseTrafficRoleTree(t, `
traffic {
	control {
		backend vpp;
		interface eth1 {
		}
		interface dummy0 {
		}
		interface eth2 {
		}
	}
}
`)
	tree.GetContainerPath("traffic/control").GetList("interface")["eth2"].SetInactive(true)

	got, err := interfaceRoleUsages(tree)
	if err != nil {
		t.Fatalf("interfaceRoleUsages: %v", err)
	}
	want := []vppcomp.InterfaceUsage{
		{Interface: "dummy0", Role: vppcomp.RoleFeature, Source: "traffic control interface dummy0"},
		{Interface: "eth1", Role: vppcomp.RoleFeature, Source: "traffic control interface eth1"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("usages mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

// TestInterfaceRoleUsagesSkipsKernelAndDefault checks non-VPP exclusions.
//
// VALIDATES: traffic/control/backend kernel, omitted backend (schema default
// kernel), and nil/empty trees emit zero usages.
// PREVENTS: false-positive VPP role conflicts for kernel traffic-control configs.
func TestInterfaceRoleUsagesSkipsKernelAndDefault(t *testing.T) {
	if got, err := interfaceRoleUsages(nil); err != nil || len(got) != 0 {
		t.Fatalf("nil tree: got (%+v, %v), want (nil, nil)", got, err)
	}
	cases := []struct {
		name  string
		input string
	}{
		{
			name: "explicit kernel",
			input: `
traffic {
	control {
		backend kernel;
		interface eth0 {
		}
	}
}
`,
		},
		{
			name: "omitted backend defaults to kernel",
			input: `
traffic {
	control {
		interface eth0 {
		}
	}
}
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := parseTrafficRoleTree(t, tc.input)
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
