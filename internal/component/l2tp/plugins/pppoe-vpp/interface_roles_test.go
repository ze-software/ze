// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP PPPoE interface role provider
// Related: startup.go -- registers pppoe-vpp with vpp.RegisterInterfaceRoleProvider

package pppoevpp

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// TestInterfaceRoleProviderRegistered verifies registerStartup() registers pppoe-vpp.
//
// VALIDATES: duplicate registration of pppoe-vpp is rejected after package init.
// PREVENTS: silently leaving pppoe-vpp unregistered from VPP role validation.
func TestInterfaceRoleProviderRegistered(t *testing.T) {
	err := vppcomp.RegisterInterfaceRoleProvider("pppoe-vpp", func(*config.Tree) ([]vppcomp.InterfaceUsage, error) {
		return nil, nil
	})
	if err == nil {
		t.Fatal("expected duplicate-registration error for pppoe-vpp, got nil")
	}
}

// TestInterfaceRoleUsagesPPPoEVPP checks RoleFeature emission for VPP PPPoE.
//
// VALIDATES: active pppoe/interface entries emit RoleFeature when PPPoE is
// enabled and the session backend is vpp, and emit nothing when backend is
// kernel, pppoe/enabled is false, or entries are inactive.
// PREVENTS: missing VPP PPPoE feature roles or false positives on kernel/disabled PPPoE.
func TestInterfaceRoleUsagesPPPoEVPP(t *testing.T) {
	if got, err := interfaceRoleUsages(nil); err != nil || len(got) != 0 {
		t.Fatalf("nil tree: got (%+v, %v), want (nil, nil)", got, err)
	}

	vppTree := vppPPPoETree(t, `
interface {
	backend vpp;
}
pppoe {
	interface access1 {}
	interface access0 {}
	interface access2 {}
}
`)
	vppTree.GetContainer("pppoe").GetList("interface")["access2"].SetInactive(true)

	got, err := interfaceRoleUsages(vppTree)
	if err != nil {
		t.Fatalf("interfaceRoleUsages (vpp): %v", err)
	}
	want := []vppcomp.InterfaceUsage{
		{Interface: "access0", Role: vppcomp.RoleFeature, Source: "pppoe interface access0"},
		{Interface: "access1", Role: vppcomp.RoleFeature, Source: "pppoe interface access1"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("usages mismatch:\n got: %+v\nwant: %+v", got, want)
	}

	omittedCases := []struct {
		name  string
		input string
	}{
		{
			name:  "kernel backend",
			input: `interface { backend kernel; } pppoe { interface access0 {} }`,
		},
		{
			name:  "pppoe disabled",
			input: `interface { backend vpp; } pppoe { enabled false; interface access0 {} }`,
		},
	}
	for _, tc := range omittedCases {
		t.Run(tc.name, func(t *testing.T) {
			tree := vppPPPoETree(t, tc.input)
			got, err := interfaceRoleUsages(tree)
			if err != nil {
				t.Fatalf("interfaceRoleUsages (%s): %v", tc.name, err)
			}
			if len(got) != 0 {
				t.Fatalf("expected zero usages for %s, got %+v", tc.name, got)
			}
		})
	}
}
