// Design: docs/architecture/plugin/plugin-system.md -- VRF-capable plugin registration metadata
// Related: registry.go -- Registration.SupportsNetworkInstance and PluginSupportsNetworkInstance

package registry

import (
	"testing"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	testInstanceRootBGP            = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + AnyEntry + "/bgp"
	testInstanceRootBGPPrePolicy   = testInstanceRootBGP + "/pre-policy-rib"
	testTopLevelRootBGP            = "bgp"
	testNonWildcardNetworkRoot     = ni.ConfigRoot
	testUnregisteredPluginName     = "no-such-plugin"
	testSyntheticDefaultOnlyPlugin = "synthetic-default-only"
)

// TestPluginSupportsNetworkInstance verifies that PluginSupportsNetworkInstance
// reports true when a registered plugin sets SupportsNetworkInstance or declares
// a network/instance/*/ wildcard in ConfigRoots or ConfigReads, and false for
// top-level-only, unregistered, and newly registered synthetic plugins without
// VRF support.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine Phase 1 (AC-11, AC-52) -- registry
// VRF capability discovery without hard-coded plugin name lists.
// PREVENTS: a newly registered plugin without VRF support silently claiming
// network-instance support or a bus-loaded VRF-aware plugin (like bgp-aigp or
// bgp-rpki-decorator) failing capability checks.
func TestPluginSupportsNetworkInstance(t *testing.T) {
	snap := Snapshot()
	t.Cleanup(func() { Restore(snap) })
	Reset()

	cases := []struct {
		name string
		reg  Registration
		want bool
	}{
		{
			name: "top-level-only",
			reg: func() Registration {
				r := validReg("top-level-only")
				r.ConfigRoots = []string{testTopLevelRootBGP}
				return r
			}(),
			want: false,
		},
		{
			name: "explicit-flag-no-roots",
			reg: func() Registration {
				r := validReg("explicit-flag-no-roots")
				r.SupportsNetworkInstance = true
				return r
			}(),
			want: true,
		},
		{
			name: "wildcard-config-root",
			reg: func() Registration {
				r := validReg("wildcard-config-root")
				r.ConfigRoots = []string{testTopLevelRootBGP, testInstanceRootBGP}
				return r
			}(),
			want: true,
		},
		{
			name: "wildcard-nested-config-root",
			reg: func() Registration {
				r := validReg("wildcard-nested-config-root")
				r.ConfigRoots = []string{"bgp/pre-policy-rib", testInstanceRootBGPPrePolicy}
				return r
			}(),
			want: true,
		},
		{
			name: "wildcard-config-reads",
			reg: func() Registration {
				r := validReg("wildcard-config-reads")
				r.ConfigReads = []string{testTopLevelRootBGP, testInstanceRootBGP}
				return r
			}(),
			want: true,
		},
		{
			name: "non-wildcard-network-root",
			reg: func() Registration {
				r := validReg("non-wildcard-network-root")
				r.ConfigRoots = []string{testNonWildcardNetworkRoot}
				return r
			}(),
			want: false,
		},
		{
			name: testSyntheticDefaultOnlyPlugin,
			reg:  validReg(testSyntheticDefaultOnlyPlugin),
			want: false,
		},
	}

	for _, tc := range cases {
		if err := Register(tc.reg); err != nil {
			t.Fatalf("Register(%q) unexpected error: %v", tc.reg.Name, err)
		}
	}

	if PluginSupportsNetworkInstance(testUnregisteredPluginName) {
		t.Errorf("PluginSupportsNetworkInstance(%q) = true, want false", testUnregisteredPluginName)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := PluginSupportsNetworkInstance(tc.reg.Name)
			if got != tc.want {
				t.Errorf("PluginSupportsNetworkInstance(%q) = %v, want %v", tc.reg.Name, got, tc.want)
			}
		})
	}
}
