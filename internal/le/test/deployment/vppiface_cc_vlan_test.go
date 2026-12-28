// Design: docs/architecture/testing/interop.md -- unit checks for VPP cross-connect VLAN deployment configs

package testdeployment

import (
	"strings"
	"testing"
)

// VALIDATES: VPP cross-connect VLAN deployment config builders emit valid
// cross-connect vlan-id units, distinct VRF tables (1001..1004), and clean
// partial and full teardown configurations.
// PREVENTS: broken generated configs failing TestVPPIfaceCrossConnectVLANDeployment.
func TestVPPIfaceCCVLANDeploymentConfigs(t *testing.T) {
	initial := vppCCVLANInitialConfig()
	for _, want := range []string{
		"cross-connect xc0 {",
		"vlan-id 10;",
		"vlan-id 20;",
		"table 1001;",
		"table 1002;",
		"table 1003;",
		"table 1004;",
		"interface [ host-r10-vpp xc-a.10 ];",
		"interface [ host-b20-vpp xc-b.20 ];",
	} {
		if !strings.Contains(initial, want) {
			t.Errorf("vppCCVLANInitialConfig missing %q:\n%s", want, initial)
		}
	}

	only10 := vppCCVLANOnly10Config()
	if !strings.Contains(only10, "vlan-id 10;") || strings.Contains(only10, "vlan-id 20;") {
		t.Errorf("vppCCVLANOnly10Config unexpected VLAN units:\n%s", only10)
	}

	torn := vppCCVLANTornDownConfig()
	if strings.Contains(torn, "cross-connect") || strings.Contains(torn, "network {") {
		t.Errorf("vppCCVLANTornDownConfig still contains cross-connect/network:\n%s", torn)
	}
}
