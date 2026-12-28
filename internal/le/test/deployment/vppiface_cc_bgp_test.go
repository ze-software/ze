// Design: docs/architecture/testing/interop.md -- unit checks for VPP cross-connect BGP configs

package testdeployment

import (
	"strings"
	"testing"
)

// VALIDATES: spec-vrf-vpp-advanced Phase 5: VPP cross-connect BGP deployment
// configuration builders generate host-LCP VRF blocks with single-hop eBGP,
// per-VLAN pipe ends, and clean teardown.
// PREVENTS: broken generated configs in TestVPPIfaceCrossConnectBGPDeployment.
func TestVPPIfaceCCBGPDeploymentConfigs(t *testing.T) {
	initial := vppCCBGPInitialConfig()
	for _, want := range []string{
		"lcp { enabled true; }",
		"kernel { }",
		"cross-connect xc0 {",
		"vlan-id 10;",
		"table 1001;",
		"table 1002;",
		"interface [ host-r-vpp xc-a xc-a.10 ];",
		"interface [ host-b-vpp xc-b xc-b.10 ];",
		"peer to-blue {",
		"peer to-red {",
		"import connected { }",
	} {
		if !strings.Contains(initial, want) {
			t.Errorf("vppCCBGPInitialConfig missing %q:\n%s", want, initial)
		}
	}

	torn := vppCCBGPTornDownConfig()
	if strings.Contains(torn, "cross-connect") || strings.Contains(torn, "network {") || strings.Contains(torn, "bgp {") {
		t.Errorf("vppCCBGPTornDownConfig still contains cross-connect/network/bgp:\n%s", torn)
	}
}
