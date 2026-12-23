// Design: docs/research/vpp-deployment-reference.md -- VPP interface role registry
// Related: verify_refs.go -- role provider registry, candidate verifier, and doctor check

package vpp

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func isolateRoleProviders(t *testing.T) {
	t.Helper()
	t.Cleanup(snapshotInterfaceRoleProviders())
	interfaceRoleProviders.mu.Lock()
	interfaceRoleProviders.providers = nil
	interfaceRoleProviders.mu.Unlock()
}

func mustParseVPPConfigMap(t *testing.T, input string) (*config.Tree, map[string]any) {
	t.Helper()
	tree, err := config.ParseTreeForValidation(input)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	pluginMap := tree.ToPluginMap()
	return tree, pluginMap
}

func mustRegisterTestProvider(t *testing.T, name string, usages []InterfaceUsage) {
	t.Helper()
	if err := RegisterInterfaceRoleProvider(name, func(*config.Tree) ([]InterfaceUsage, error) {
		return slices.Clone(usages), nil
	}); err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
}

func assertContainsAll(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("message %q missing %q", got, want)
		}
	}
}

// TestRegisterInterfaceRoleProviderValidation checks registration guards,
// deterministic sorted snapshot order, and test snapshot restoration.
//
// VALIDATES: RegisterInterfaceRoleProvider rejects empty/invalid names, nil
// providers, and duplicate names; registeredInterfaceRoleProviders returns
// entries sorted by name; snapshotInterfaceRoleProviders restores prior state.
// PREVENTS: invalid role providers entering the registry or leaking across tests.
func TestRegisterInterfaceRoleProviderValidation(t *testing.T) {
	isolateRoleProviders(t)

	noop := func(*config.Tree) ([]InterfaceUsage, error) { return nil, nil }
	if err := RegisterInterfaceRoleProvider("", noop); err == nil {
		t.Fatal("empty provider name was accepted")
	}
	if err := RegisterInterfaceRoleProvider("bad name", noop); err == nil {
		t.Fatal("invalid provider name was accepted")
	}
	if err := RegisterInterfaceRoleProvider("nil-provider", nil); err == nil {
		t.Fatal("nil provider was accepted")
	}
	if err := RegisterInterfaceRoleProvider("zeta", noop); err != nil {
		t.Fatalf("register zeta: %v", err)
	}
	if err := RegisterInterfaceRoleProvider("alpha", noop); err != nil {
		t.Fatalf("register alpha: %v", err)
	}
	if err := RegisterInterfaceRoleProvider("alpha", noop); err == nil {
		t.Fatal("duplicate provider name was accepted")
	}

	got := registeredInterfaceRoleProviders()
	names := make([]string, len(got))
	for i, p := range got {
		names[i] = p.name
	}
	if !slices.Equal(names, []string{"alpha", "zeta"}) {
		t.Fatalf("provider order = %v, want [alpha zeta]", names)
	}

	if RoleUnspecified.String() != "unspecified" || RoleMember.String() != "member" ||
		RoleMirrorDestination.String() != "mirror-destination" ||
		RoleLCPPaired.String() != "lcp-paired" || RoleFeature.String() != "feature" {
		t.Fatalf("unexpected role labels: %q %q %q %q %q",
			RoleUnspecified, RoleMember, RoleMirrorDestination, RoleLCPPaired, RoleFeature)
	}
}

// TestVPPInterfaceConflictFeatureAndMember checks AC-1 and AC-5 symmetrically
// across feature+bridge-member and feature+mirror-destination pairs.
//
// VALIDATES: verifyVPPInterfaceRefs rejects incompatible RoleFeature with
// RoleMember and RoleMirrorDestination symmetrically regardless of provider
// registration order, naming the interface, both sources, why, and fix.
// PREVENTS: incompatible VPP interface roles passing config verify or depending
// on provider registration order.
func TestVPPInterfaceConflictFeatureAndMember(t *testing.T) {
	_, candidate := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
	}
}
`)

	cases := []struct {
		name      string
		firstName string
		first     InterfaceUsage
		secName   string
		second    InterfaceUsage
	}{
		{
			name:      "feature then bridge-member",
			firstName: "a-feature",
			first:     InterfaceUsage{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
			secName:   "z-member",
			second:    InterfaceUsage{Interface: "dummy0", Role: RoleMember, Source: "bridge br0 member dummy0"},
		},
		{
			name:      "bridge-member then feature",
			firstName: "a-member",
			first:     InterfaceUsage{Interface: "dummy0", Role: RoleMember, Source: "bridge br0 member dummy0"},
			secName:   "z-feature",
			second:    InterfaceUsage{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
		},
		{
			name:      "feature then mirror-dest",
			firstName: "a-feature",
			first:     InterfaceUsage{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
			secName:   "z-mirror",
			second:    InterfaceUsage{Interface: "dummy0", Role: RoleMirrorDestination, Source: "mirror ingress from eth0 unit u0"},
		},
		{
			name:      "mirror-dest then feature",
			firstName: "a-mirror",
			first:     InterfaceUsage{Interface: "dummy0", Role: RoleMirrorDestination, Source: "mirror ingress from eth0 unit u0"},
			secName:   "z-feature",
			second:    InterfaceUsage{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateRoleProviders(t)
			mustRegisterTestProvider(t, tc.firstName, []InterfaceUsage{tc.first})
			mustRegisterTestProvider(t, tc.secName, []InterfaceUsage{tc.second})

			err := verifyVPPInterfaceRefs(nil, candidate)
			if err == nil {
				t.Fatalf("expected conflict error for %s, got nil", tc.name)
			}
			assertContainsAll(t, err.Error(), "dummy0", tc.first.Source, tc.second.Source, "\nfix: ")
		})
	}

	t.Run("provider error fails closed", func(t *testing.T) {
		isolateRoleProviders(t)
		if err := RegisterInterfaceRoleProvider("failing", func(*config.Tree) ([]InterfaceUsage, error) {
			return nil, errors.New("boom")
		}); err != nil {
			t.Fatalf("register failing: %v", err)
		}
		err := verifyVPPInterfaceRefs(nil, candidate)
		if err == nil {
			t.Fatal("expected fail-closed error from failing provider, got nil")
		}
		assertContainsAll(t, err.Error(), "failing", "boom", "\nfix: ")
	})
}

// TestVPPInterfaceDeleteWhileReferenced checks AC-2 and AC-5 for transitions,
// static validation, and non-VPP kernel configs.
//
// VALIDATES: deleting a previously declared interface still referenced by a VPP
// feature is rejected with interface, referencing source, and fix; static
// validation (previous == nil) without an ethernet stanza passes; kernel
// backend configs are unaffected.
// PREVENTS: dangling VPP feature references on delete while preserving static
// unmanaged-device configs and kernel backend behavior.
func TestVPPInterfaceDeleteWhileReferenced(t *testing.T) {
	isolateRoleProviders(t)
	mustRegisterTestProvider(t, "test-traffic", []InterfaceUsage{
		{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
	})

	_, previous := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
	}
}
`)
	_, candidate := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
}
`)
	err := verifyVPPInterfaceRefs(previous, candidate)
	if err == nil {
		t.Fatal("expected referenced-deletion error for dummy0, got nil")
	}
	assertContainsAll(t, err.Error(), "dummy0", "traffic control interface dummy0", "\nfix: ")

	// Static single-file validate with no previous tree permits undeclared device.
	if err := verifyVPPInterfaceRefs(nil, candidate); err != nil {
		t.Fatalf("static validate without ethernet stanza rejected: %v", err)
	}

	// Kernel backend configs are unaffected by VPP role providers.
	_, kernelPrev := mustParseVPPConfigMap(t, `
interface {
	backend kernel;
	dummy dummy0 {
	}
}
`)
	_, kernelCand := mustParseVPPConfigMap(t, `
interface {
	backend kernel;
}
`)
	mustRegisterTestProvider(t, "test-member", []InterfaceUsage{
		{Interface: "dummy0", Role: RoleMember, Source: "bridge br0 member dummy0"},
	})
	if err := verifyVPPInterfaceRefs(kernelPrev, kernelCand); err != nil {
		t.Fatalf("kernel backend config rejected by VPP verifier: %v", err)
	}
}

// TestVPPInterfaceSingleRoleOK checks AC-3 and AC-4 for valid single-role,
// compatible LCP+feature, and unreferenced LCP-paired dummy deletion configs.
//
// VALIDATES: feature-only, bridge-member-only, mirror-destination-only,
// LCP+feature coexistence, and deleting an unreferenced LCP-paired dummy all
// pass verifyVPPInterfaceRefs.
// PREVENTS: false-positive rejections on valid VPP interface configurations.
func TestVPPInterfaceSingleRoleOK(t *testing.T) {
	_, vppWithDummy := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
	}
}
`)
	_, vppNoDummy := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
}
`)

	cases := []struct {
		name   string
		prev   map[string]any
		cand   map[string]any
		usages []InterfaceUsage
	}{
		{
			name:   "feature only",
			cand:   vppWithDummy,
			usages: []InterfaceUsage{{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"}},
		},
		{
			name:   "bridge member only",
			cand:   vppWithDummy,
			usages: []InterfaceUsage{{Interface: "dummy0", Role: RoleMember, Source: "bridge br0 member dummy0"}},
		},
		{
			name:   "mirror destination only",
			cand:   vppWithDummy,
			usages: []InterfaceUsage{{Interface: "dummy0", Role: RoleMirrorDestination, Source: "mirror ingress from eth0 unit u0"}},
		},
		{
			name: "LCP plus feature coexistence",
			cand: vppWithDummy,
			usages: []InterfaceUsage{
				{Interface: "dummy0", Role: RoleLCPPaired, Source: "LCP pair on dummy dummy0"},
				{Interface: "dummy0", Role: RoleFeature, Source: "pppoe interface dummy0"},
			},
		},
		{
			name:   "delete unreferenced LCP-paired dummy",
			prev:   vppWithDummy,
			cand:   vppNoDummy,
			usages: []InterfaceUsage{{Interface: "dummy0", Role: RoleLCPPaired, Source: "LCP pair on dummy dummy0"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateRoleProviders(t)
			mustRegisterTestProvider(t, "test-roles", tc.usages)
			if err := verifyVPPInterfaceRefs(tc.prev, tc.cand); err != nil {
				t.Fatalf("%s unexpectedly rejected: %v", tc.name, err)
			}
		})
	}
}

// TestVPPInterfaceRefsJudgeOnlyAVPPCandidate gives the verifier a role conflict
// under a kernel data plane, under VPP, and in a build whose plugins declare no
// data plane.
//
// VALIDATES: a candidate that does not select VPP is accepted without being
// rebuilt into a tree, and the same conflict is refused once it selects VPP.
// PREVENTS: a commit or reload refused by a VPP check on a router that runs no
// VPP, or in a build with no interface component.
func TestVPPInterfaceRefsJudgeOnlyAVPPCandidate(t *testing.T) {
	isolateRoleProviders(t)
	mustRegisterTestProvider(t, "test-roles", []InterfaceUsage{
		{Interface: "dummy0", Role: RoleMember, Source: "bridge br0 member dummy0"},
		{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
	})
	_, onVPP := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
	}
}
`)
	if err := verifyVPPInterfaceRefs(nil, onVPP); err == nil {
		t.Fatal("the conflict was accepted on the VPP data plane")
	}
	// An int is no config value, so rebuilding this map into a tree fails.
	offVPP := map[string]any{"revision": 1}
	if err := verifyVPPInterfaceRefs(nil, offVPP); err != nil {
		t.Fatalf("a candidate on the default data plane was refused: %v", err)
	}
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	registry.Reset()
	if err := verifyVPPInterfaceRefs(nil, offVPP); err != nil {
		t.Fatalf("a build that offers no data plane refused the candidate: %v", err)
	}
}

// TestVPPMirrorDestinationDelete checks AC-6 for deleting a SPAN mirror target.
//
// VALIDATES: deleting an interface still targeted as a SPAN mirror destination
// fails and names both the destination and the mirroring source.
// PREVENTS: dangling SPAN sessions after deleting a capture/mirror sink.
func TestVPPMirrorDestinationDelete(t *testing.T) {
	isolateRoleProviders(t)
	const mirrorSrc = "mirror egress from eth0 unit u0"
	mustRegisterTestProvider(t, "test-mirror", []InterfaceUsage{
		{Interface: "span0", Role: RoleMirrorDestination, Source: mirrorSrc},
	})

	_, previous := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy span0 {
	}
}
`)
	_, candidate := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
}
`)
	err := verifyVPPInterfaceRefs(previous, candidate)
	if err == nil {
		t.Fatal("expected mirror-destination deletion error, got nil")
	}
	assertContainsAll(t, err.Error(), "span0", mirrorSrc, "\nfix: ")
}

// TestVPPLCPRoleConflictAndDelete checks AC-7 for LCP role conflicts and
// LCP-aware referenced-deletion diagnostics.
//
// VALIDATES: LCP pairing conflicts with bridge members and mirror destinations;
// deleting an LCP-paired interface still referenced by a VPP feature names both
// the LCP status and the referencing feature.
// PREVENTS: conflicting LCP TAP pairings or losing LCP context on delete errors.
func TestVPPLCPRoleConflictAndDelete(t *testing.T) {
	_, withDummy := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
	}
}
`)
	_, withoutDummy := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
}
`)

	t.Run("LCP conflicts with bridge member", func(t *testing.T) {
		isolateRoleProviders(t)
		mustRegisterTestProvider(t, "test-lcp", []InterfaceUsage{
			{Interface: "dummy0", Role: RoleLCPPaired, Source: "LCP pair on dummy dummy0"},
			{Interface: "dummy0", Role: RoleMember, Source: "bridge br0 member dummy0"},
		})
		err := verifyVPPInterfaceRefs(nil, withDummy)
		if err == nil {
			t.Fatal("expected LCP vs bridge-member conflict, got nil")
		}
		assertContainsAll(t, err.Error(), "dummy0", "LCP pair on dummy dummy0", "bridge br0 member dummy0", "\nfix: ")
	})

	t.Run("LCP conflicts with mirror destination", func(t *testing.T) {
		isolateRoleProviders(t)
		mustRegisterTestProvider(t, "test-lcp", []InterfaceUsage{
			{Interface: "dummy0", Role: RoleLCPPaired, Source: "LCP pair on dummy dummy0"},
			{Interface: "dummy0", Role: RoleMirrorDestination, Source: "mirror ingress from eth0 unit u0"},
		})
		err := verifyVPPInterfaceRefs(nil, withDummy)
		if err == nil {
			t.Fatal("expected LCP vs mirror-destination conflict, got nil")
		}
		assertContainsAll(t, err.Error(), "dummy0", "LCP pair on dummy dummy0", "mirror ingress from eth0 unit u0", "\nfix: ")
	})

	t.Run("delete LCP-paired interface still referenced by feature", func(t *testing.T) {
		isolateRoleProviders(t)
		if err := RegisterInterfaceRoleProvider("test-dynamic", func(tree *config.Tree) ([]InterfaceUsage, error) {
			usages := []InterfaceUsage{
				{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
			}
			if iface := tree.GetContainer("interface"); iface != nil {
				if _, exists := iface.GetList("dummy")["dummy0"]; exists {
					usages = append(usages, InterfaceUsage{
						Interface: "dummy0",
						Role:      RoleLCPPaired,
						Source:    "LCP pair on dummy dummy0",
					})
				}
			}
			return usages, nil
		}); err != nil {
			t.Fatalf("register test-dynamic: %v", err)
		}
		err := verifyVPPInterfaceRefs(withDummy, withoutDummy)
		if err == nil {
			t.Fatal("expected referenced-deletion error for LCP-paired dummy0, got nil")
		}
		assertContainsAll(t, err.Error(), "dummy0", "traffic control interface dummy0", "LCP pair on dummy dummy0", "\nfix: ")
	})
}

// TestVPPTunnelTargetDelete checks AC-8 for deleting referenced gre, gretap,
// ipip, and vxlan tunnel interfaces.
//
// VALIDATES: deleting any referenced VPP tunnel target (gre, gretap, ipip,
// vxlan) fails and names the tunnel interface and referencing feature.
// PREVENTS: dangling VPP feature references when tunnel interfaces are deleted.
func TestVPPTunnelTargetDelete(t *testing.T) {
	_, candidate := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
}
`)

	cases := []struct {
		name   string
		tun    string
		config string
	}{
		{
			name: "gre",
			tun:  "tun-gre",
			config: `
interface {
	backend vpp;
	tunnel tun-gre {
		encapsulation {
			gre {
				local { ip 192.0.2.1; }
				remote { ip 192.0.2.2; }
			}
		}
	}
}
`,
		},
		{
			name: "gretap",
			tun:  "tun-gretap",
			config: `
interface {
	backend vpp;
	tunnel tun-gretap {
		encapsulation {
			gretap {
				local { ip 192.0.2.1; }
				remote { ip 192.0.2.2; }
			}
		}
	}
}
`,
		},
		{
			name: "ipip",
			tun:  "tun-ipip",
			config: `
interface {
	backend vpp;
	tunnel tun-ipip {
		encapsulation {
			ipip {
				local { ip 192.0.2.1; }
				remote { ip 192.0.2.2; }
			}
		}
	}
}
`,
		},
		{
			name: "vxlan",
			tun:  "tun-vxlan",
			config: `
interface {
	backend vpp;
	tunnel tun-vxlan {
		encapsulation {
			vxlan {
				local { ip 192.0.2.1; }
				remote { ip 192.0.2.2; }
				vni 100;
			}
		}
	}
}
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateRoleProviders(t)
			src := "traffic control interface " + tc.tun
			mustRegisterTestProvider(t, "test-tunnel", []InterfaceUsage{
				{Interface: tc.tun, Role: RoleFeature, Source: src},
			})
			_, previous := mustParseVPPConfigMap(t, tc.config)
			err := verifyVPPInterfaceRefs(previous, candidate)
			if err == nil {
				t.Fatalf("expected deletion error for %s tunnel %s, got nil", tc.name, tc.tun)
			}
			assertContainsAll(t, err.Error(), tc.tun, src, "\nfix: ")
		})
	}
}

// TestVPPVLANUnitDelete checks AC-9 when removing a referenced VLAN unit while
// its parent interface remains configured.
//
// VALIDATES: removing a referenced <parent>.<vlan-id> unit while its parent
// stays rejects and explicitly names the exact <parent>.<vlan-id> sub-interface
// and referencing feature.
// PREVENTS: dangling references to removed VLAN sub-interfaces.
func TestVPPVLANUnitDelete(t *testing.T) {
	isolateRoleProviders(t)
	mustRegisterTestProvider(t, "test-vlan", []InterfaceUsage{
		{Interface: "dummy0.100", Role: RoleFeature, Source: "traffic control interface dummy0.100"},
	})

	_, previous := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
		unit u0 {
			vlan-id 100;
		}
	}
}
`)
	_, candidate := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
	}
}
`)
	err := verifyVPPInterfaceRefs(previous, candidate)
	if err == nil {
		t.Fatal("expected VLAN unit removal error for dummy0.100, got nil")
	}
	assertContainsAll(t, err.Error(), "VLAN sub-interface", "dummy0.100", "traffic control interface dummy0.100", "\nfix: ")
}

// TestVPPParentDeleteWithReferencedUnit checks AC-10 when deleting a parent
// interface that owns a referenced VLAN sub-interface.
//
// VALIDATES: deleting a parent interface whose <parent>.<vlan-id> unit is still
// referenced rejects and explicitly names both the parent and the
// <parent>.<vlan-id> sub-interface alongside the referencing feature.
// PREVENTS: silently dropping a referenced VLAN sub-interface by deleting its parent.
func TestVPPParentDeleteWithReferencedUnit(t *testing.T) {
	isolateRoleProviders(t)
	mustRegisterTestProvider(t, "test-parent", []InterfaceUsage{
		{Interface: "dummy0.100", Role: RoleFeature, Source: "traffic control interface dummy0.100"},
	})

	_, previous := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
		unit u0 {
			vlan-id 100;
		}
	}
}
`)
	_, candidate := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
}
`)
	err := verifyVPPInterfaceRefs(previous, candidate)
	if err == nil {
		t.Fatal("expected parent deletion error naming dummy0 and dummy0.100, got nil")
	}
	assertContainsAll(t, err.Error(), "dummy0", "dummy0.100", "traffic control interface dummy0.100", "\nfix: ")
}

// TestVPPBondMemberConflictAndDelete checks AC-11 across bond members and
// LCP-paired bond interfaces.
//
// VALIDATES: bond member conflicts with feature, mirror-dest, LCP, bridge
// member, and a second bond are rejected; deleting a referenced bond member is
// rejected; LCP-paired bond conflicts with mirror-dest and bridge member are
// rejected.
// PREVENTS: conflicting or dangling VPP bond/member roles reaching apply.
func TestVPPBondMemberConflictAndDelete(t *testing.T) {
	_, withBond := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	ethernet eth0 {
	}
	bond bond0 {
		member [ eth0 ];
	}
}
`)
	_, withoutEth0 := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	bond bond0 {
		member [ eth0 ];
	}
}
`)

	conflictCases := []struct {
		name  string
		iface string
		a     InterfaceUsage
		b     InterfaceUsage
	}{
		{
			name:  "bond member vs feature",
			iface: "eth0",
			a:     InterfaceUsage{Interface: "eth0", Role: RoleMember, Source: "bond bond0 member eth0"},
			b:     InterfaceUsage{Interface: "eth0", Role: RoleFeature, Source: "traffic control interface eth0"},
		},
		{
			name:  "bond member vs mirror destination",
			iface: "eth0",
			a:     InterfaceUsage{Interface: "eth0", Role: RoleMember, Source: "bond bond0 member eth0"},
			b:     InterfaceUsage{Interface: "eth0", Role: RoleMirrorDestination, Source: "mirror ingress from eth1 unit u0"},
		},
		{
			name:  "bond member vs LCP",
			iface: "eth0",
			a:     InterfaceUsage{Interface: "eth0", Role: RoleMember, Source: "bond bond0 member eth0"},
			b:     InterfaceUsage{Interface: "eth0", Role: RoleLCPPaired, Source: "LCP pair on dummy eth0"},
		},
		{
			name:  "bond member vs bridge member",
			iface: "eth0",
			a:     InterfaceUsage{Interface: "eth0", Role: RoleMember, Source: "bond bond0 member eth0"},
			b:     InterfaceUsage{Interface: "eth0", Role: RoleMember, Source: "bridge br0 member eth0"},
		},
		{
			name:  "bond member in second bond",
			iface: "eth0",
			a:     InterfaceUsage{Interface: "eth0", Role: RoleMember, Source: "bond bond0 member eth0"},
			b:     InterfaceUsage{Interface: "eth0", Role: RoleMember, Source: "bond bond1 member eth0"},
		},
		{
			name:  "LCP-paired bond vs mirror destination",
			iface: "bond0",
			a:     InterfaceUsage{Interface: "bond0", Role: RoleLCPPaired, Source: "LCP pair on bond bond0"},
			b:     InterfaceUsage{Interface: "bond0", Role: RoleMirrorDestination, Source: "mirror egress from eth1 unit u0"},
		},
		{
			name:  "LCP-paired bond vs bridge member",
			iface: "bond0",
			a:     InterfaceUsage{Interface: "bond0", Role: RoleLCPPaired, Source: "LCP pair on bond bond0"},
			b:     InterfaceUsage{Interface: "bond0", Role: RoleMember, Source: "bridge br0 member bond0"},
		},
	}

	for _, tc := range conflictCases {
		t.Run(tc.name, func(t *testing.T) {
			isolateRoleProviders(t)
			mustRegisterTestProvider(t, "test-bond", []InterfaceUsage{tc.a, tc.b})
			err := verifyVPPInterfaceRefs(nil, withBond)
			if err == nil {
				t.Fatalf("expected conflict error for %s, got nil", tc.name)
			}
			assertContainsAll(t, err.Error(), tc.iface, tc.a.Source, tc.b.Source, "\nfix: ")
		})
	}

	t.Run("delete referenced bond member", func(t *testing.T) {
		isolateRoleProviders(t)
		mustRegisterTestProvider(t, "test-bond", []InterfaceUsage{
			{Interface: "eth0", Role: RoleMember, Source: "bond bond0 member eth0"},
		})
		err := verifyVPPInterfaceRefs(withBond, withoutEth0)
		if err == nil {
			t.Fatal("expected deletion error for bond member eth0, got nil")
		}
		assertContainsAll(t, err.Error(), "eth0", "bond bond0 member eth0", "\nfix: ")
	})
}

// TestVPPInterfaceInUseDoctorCheck checks the parsed-config doctor check across
// conflicting VPP, valid VPP, kernel, and provider-error cases.
//
// VALIDATES: vpp-interface-in-use reports doctor-vpp-interface-in-use at error
// severity with the interface name, both sources, and a non-empty fix on
// conflicts and provider errors, and returns nil on valid VPP and kernel
// configs.
// PREVENTS: pre-existing VPP interface role conflicts going unreported by ze doctor.
func TestVPPInterfaceInUseDoctorCheck(t *testing.T) {
	vppTree, _ := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	dummy dummy0 {
	}
}
`)
	kernelTree, _ := mustParseVPPConfigMap(t, `
interface {
	backend kernel;
	dummy dummy0 {
	}
}
`)

	t.Run("conflict reported", func(t *testing.T) {
		isolateRoleProviders(t)
		mustRegisterTestProvider(t, "test-feature", []InterfaceUsage{
			{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
		})
		mustRegisterTestProvider(t, "test-mirror", []InterfaceUsage{
			{Interface: "dummy0", Role: RoleMirrorDestination, Source: "mirror ingress from eth0 unit u0"},
		})
		diags := vppInterfaceInUseDoctorCheck().Check(diagnostic.DoctorCheckContext{Tree: vppTree})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		d := diags[0]
		if d.Code != doctorVPPInterfaceInUseCode {
			t.Errorf("code = %q, want %q", d.Code, doctorVPPInterfaceInUseCode)
		}
		if d.Severity != diagnostic.SeverityError {
			t.Errorf("severity = %q, want %q", d.Severity, diagnostic.SeverityError)
		}
		assertContainsAll(t, d.Message, "dummy0", "traffic control interface dummy0", "mirror ingress from eth0 unit u0")
		if d.Fix == "" {
			t.Error("expected non-empty fix")
		}
	})

	t.Run("valid VPP config clean", func(t *testing.T) {
		isolateRoleProviders(t)
		mustRegisterTestProvider(t, "test-ok", []InterfaceUsage{
			{Interface: "dummy0", Role: RoleLCPPaired, Source: "LCP pair on dummy dummy0"},
			{Interface: "dummy0", Role: RoleFeature, Source: "pppoe interface dummy0"},
		})
		if diags := vppInterfaceInUseDoctorCheck().Check(diagnostic.DoctorCheckContext{Tree: vppTree}); len(diags) != 0 {
			t.Fatalf("expected no diagnostics for valid VPP config, got %+v", diags)
		}
	})

	t.Run("kernel config clean", func(t *testing.T) {
		isolateRoleProviders(t)
		mustRegisterTestProvider(t, "test-conflict", []InterfaceUsage{
			{Interface: "dummy0", Role: RoleMember, Source: "bridge br0 member dummy0"},
			{Interface: "dummy0", Role: RoleFeature, Source: "traffic control interface dummy0"},
		})
		if diags := vppInterfaceInUseDoctorCheck().Check(diagnostic.DoctorCheckContext{Tree: kernelTree}); len(diags) != 0 {
			t.Fatalf("expected no diagnostics for kernel config, got %+v", diags)
		}
	})

	t.Run("provider error reported", func(t *testing.T) {
		isolateRoleProviders(t)
		if err := RegisterInterfaceRoleProvider("failing", func(*config.Tree) ([]InterfaceUsage, error) {
			return nil, errors.New("provider failure")
		}); err != nil {
			t.Fatalf("register failing: %v", err)
		}
		diags := vppInterfaceInUseDoctorCheck().Check(diagnostic.DoctorCheckContext{Tree: vppTree})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != doctorVPPInterfaceInUseCode {
			t.Errorf("code = %q, want %q", diags[0].Code, doctorVPPInterfaceInUseCode)
		}
		if diags[0].Severity != diagnostic.SeverityError {
			t.Errorf("severity = %q, want %q", diags[0].Severity, diagnostic.SeverityError)
		}
		assertContainsAll(t, diags[0].Message, "failing", "provider failure")
		if diags[0].Fix == "" {
			t.Error("expected non-empty fix")
		}
	})
}

// VALIDATES: each active port of a cross-connect and each VLAN over it is a declared
// target, and the entry is none.
// PREVENTS: a VPP feature that accepts the name of the cable, and a false deletion report.
//
// MUTATION: drop recordPortTargets from collectDeclaredTargets, and no port is a target.
func TestCollectDeclaredTargetsOfACrossConnect(t *testing.T) {
	tree, block := config.NewTree(), config.NewTree()
	pair, red, unit := config.NewTree(), config.NewTree(), config.NewTree()
	unit.Set("vlan-id", "100")
	red.AddListEntry("unit", "u0", unit)
	pair.AddListEntry("port", "rb-red", red)
	pair.AddListEntry("port", "rb-blue", config.NewTree())
	block.AddListEntry("cross-connect", "rb", pair)
	tree.SetContainer("interface", block)

	got, err := collectDeclaredTargets(tree)
	if err != nil {
		t.Fatalf("collectDeclaredTargets: %v", err)
	}
	want := map[string]declaredTarget{
		"rb-red":     {name: "rb-red"},
		"rb-red.100": {name: "rb-red.100", parent: "rb-red"},
		"rb-blue":    {name: "rb-blue"},
	}
	if len(got) != len(want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("target %q = %+v, want %+v", name, got[name], want[name])
		}
	}
}

// TestCollectDeclaredTargets checks schema-driven target discovery for veth
// peers, disabled entries/units, tunnels, and VLAN sub-interface parent links.
//
// VALIDATES: collectDeclaredTargets captures active entries across schema
// kinds, veth peer names, and <parent>.<vlan-id> units with parent attribution,
// while excluding disabled entries and disabled units.
// PREVENTS: missing targets or false deletion reports from disabled config.
func TestCollectDeclaredTargets(t *testing.T) {
	tree, _ := mustParseVPPConfigMap(t, `
interface {
	backend vpp;
	ethernet eth0 {
		unit u0 {
			vlan-id 100;
		}
		unit u1 {
			disable;
			vlan-id 200;
		}
	}
	ethernet eth-off {
		disable;
		unit u0 {
			vlan-id 300;
		}
	}
	dummy d0 {
	}
	veth veth0 {
		peer veth0p;
	}
	tunnel tun0 {
		encapsulation {
			gretap {
				local { ip 192.0.2.1; }
				remote { ip 192.0.2.2; }
			}
		}
		unit u0 {
			vlan-id 400;
		}
	}
}
`)
	got, err := collectDeclaredTargets(tree)
	if err != nil {
		t.Fatalf("collectDeclaredTargets: %v", err)
	}
	want := map[string]declaredTarget{
		"eth0":     {name: "eth0"},
		"eth0.100": {name: "eth0.100", parent: "eth0"},
		"d0":       {name: "d0"},
		"veth0":    {name: "veth0"},
		"veth0p":   {name: "veth0p"},
		"tun0":     {name: "tun0"},
		"tun0.400": {name: "tun0.400", parent: "tun0"},
	}
	if len(got) != len(want) {
		t.Fatalf("targets len = %d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for name, wantTarget := range want {
		gotTarget, ok := got[name]
		if !ok {
			t.Errorf("missing declared target %q", name)
			continue
		}
		if gotTarget != wantTarget {
			t.Errorf("target %q = %+v, want %+v", name, gotTarget, wantTarget)
		}
	}
}
