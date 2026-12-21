// Design: docs/research/vpp-deployment-reference.md -- VPP interface role registry
// Related: interface_roles.go -- iface-vpp interface role provider
// Related: register.go -- init registration of iface-vpp provider

package ifacevpp

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

func parseIfaceRoleTree(t *testing.T, input string) *config.Tree {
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

// TestInterfaceRoleProviderRegistered verifies init() registers iface-vpp.
//
// VALIDATES: duplicate registration of iface-vpp is rejected after package init.
// PREVENTS: silently leaving iface-vpp unregistered from VPP role validation.
func TestInterfaceRoleProviderRegistered(t *testing.T) {
	err := vppcomp.RegisterInterfaceRoleProvider(interfaceRoleProviderName, func(*config.Tree) ([]vppcomp.InterfaceUsage, error) {
		return nil, nil
	})
	if err == nil {
		t.Fatal("expected duplicate-registration error for iface-vpp, got nil")
	}
}

// TestInterfaceRoleUsagesBridgeBondMirrorAndLCP checks all roles iface-vpp emits.
//
// VALIDATES: active bridge members and bond members emit RoleMember, active
// mirror ingress and egress leaves across multiple schema-discovered interface
// kinds emit RoleMirrorDestination, and active dummy/bond entries emit
// RoleLCPPaired when vpp/lcp/enabled is true.
// PREVENTS: missing VPP role declarations for L2 members, SPAN sinks, or LCP pairs.
func TestInterfaceRoleUsagesBridgeBondMirrorAndLCP(t *testing.T) {
	tree := parseIfaceRoleTree(t, `
vpp {
	lcp {
		enabled true;
	}
}
interface {
	backend vpp;
	ethernet eth0 {
		unit u0 {
			mirror {
				ingress span0;
			}
		}
	}
	ethernet eth1 {
	}
	ethernet eth2 {
	}
	dummy span0 {
	}
	dummy mon0 {
		unit u1 {
			mirror {
				egress mon1;
			}
		}
	}
	dummy mon1 {
	}
	tunnel tun0 {
		encapsulation {
			gre {
				local { ip 192.0.2.1; }
				remote { ip 192.0.2.2; }
			}
		}
		unit u2 {
			mirror {
				ingress mon1;
			}
		}
	}
	bridge br0 {
		member [ eth1 ];
	}
	bond bond0 {
		member [ eth2 ];
	}
}
`)

	got, err := interfaceRoleUsages(tree)
	if err != nil {
		t.Fatalf("interfaceRoleUsages: %v", err)
	}
	want := []vppcomp.InterfaceUsage{
		{Interface: "eth1", Role: vppcomp.RoleMember, Source: "bridge br0 member eth1"},
		{Interface: "eth2", Role: vppcomp.RoleMember, Source: "bond bond0 member eth2"},
		{Interface: "mon1", Role: vppcomp.RoleMirrorDestination, Source: "mirror egress from mon0 unit u1"},
		{Interface: "span0", Role: vppcomp.RoleMirrorDestination, Source: "mirror ingress from eth0 unit u0"},
		{Interface: "mon1", Role: vppcomp.RoleMirrorDestination, Source: "mirror ingress from tun0 unit u2"},
		{Interface: "mon0", Role: vppcomp.RoleLCPPaired, Source: "LCP pair on dummy mon0"},
		{Interface: "mon1", Role: vppcomp.RoleLCPPaired, Source: "LCP pair on dummy mon1"},
		{Interface: "span0", Role: vppcomp.RoleLCPPaired, Source: "LCP pair on dummy span0"},
		{Interface: "bond0", Role: vppcomp.RoleLCPPaired, Source: "LCP pair on bond bond0"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("usages mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

// TestInterfaceRoleUsagesSkipsDisabledAndLCPFalse checks exclusion rules.
//
// VALIDATES: disabled bridge/bond/dummy/ethernet entries and disabled units
// emit no usages, and vpp/lcp/enabled false omits RoleLCPPaired for active
// dummy and bond entries while keeping active member and mirror roles.
// PREVENTS: false-positive conflicts from disabled config or disabled LCP.
func TestInterfaceRoleUsagesSkipsDisabledAndLCPFalse(t *testing.T) {
	tree := parseIfaceRoleTree(t, `
vpp {
	lcp {
		enabled false;
	}
}
interface {
	backend vpp;
	ethernet eth0 {
		disable;
		unit u0 {
			mirror {
				ingress span0;
			}
		}
	}
	ethernet eth1 {
		unit u0 {
			disable;
			mirror {
				egress span0;
			}
		}
	}
	ethernet eth2 {
	}
	dummy d0 {
	}
	dummy span0 {
	}
	bridge br0 {
		disable;
		member [ eth2 ];
	}
	bond bond0 {
		member [ eth2 ];
	}
}
`)

	got, err := interfaceRoleUsages(tree)
	if err != nil {
		t.Fatalf("interfaceRoleUsages: %v", err)
	}
	want := []vppcomp.InterfaceUsage{
		{Interface: "eth2", Role: vppcomp.RoleMember, Source: "bond bond0 member eth2"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("usages mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

// TestInterfaceRoleUsagesLCPDefaultTrue checks schema default resolution.
//
// VALIDATES: when vpp/lcp/enabled is omitted, iface-vpp resolves the YANG
// default (true) and emits RoleLCPPaired for active dummy and bond entries.
// PREVENTS: silently dropping LCP pairing roles when operators rely on defaults.
func TestInterfaceRoleUsagesLCPDefaultTrue(t *testing.T) {
	tree := parseIfaceRoleTree(t, `
interface {
	backend vpp;
	dummy d0 {
	}
	bond bond0 {
	}
}
`)

	got, err := interfaceRoleUsages(tree)
	if err != nil {
		t.Fatalf("interfaceRoleUsages: %v", err)
	}
	want := []vppcomp.InterfaceUsage{
		{Interface: "d0", Role: vppcomp.RoleLCPPaired, Source: "LCP pair on dummy d0"},
		{Interface: "bond0", Role: vppcomp.RoleLCPPaired, Source: "LCP pair on bond bond0"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("usages mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

// TestInterfaceRoleUsagesInactiveEntriesSkipped checks inactive markers.
//
// VALIDATES: nil candidate trees and inactive interface/entry/unit/leaf nodes
// emit no usages.
// PREVENTS: deactivated config stanzas producing false VPP role conflicts.
func TestInterfaceRoleUsagesInactiveEntriesSkipped(t *testing.T) {
	if got, err := interfaceRoleUsages(nil); err != nil || len(got) != 0 {
		t.Fatalf("nil tree: got (%+v, %v), want (nil, nil)", got, err)
	}
	tree := parseIfaceRoleTree(t, `
vpp {
	lcp {
		enabled false;
	}
}
interface {
	backend vpp;
	ethernet eth0 {
		unit u0 {
			mirror {
				ingress eth1;
			}
		}
	}
	ethernet eth1 {
	}
	bond bond0 {
		member [ eth1 ];
	}
}
`)
	ifaceTree := tree.GetContainer("interface")
	ifaceTree.GetList("ethernet")["eth0"].GetList("unit")["u0"].SetInactive(true)
	ifaceTree.GetList("bond")["bond0"].SetInactive(true)

	got, err := interfaceRoleUsages(tree)
	if err != nil {
		t.Fatalf("interfaceRoleUsages: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no usages for inactive entries, got %+v", got)
	}
}
