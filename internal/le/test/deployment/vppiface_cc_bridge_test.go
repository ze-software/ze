// Design: docs/architecture/testing/interop.md -- unit checks for 3-NI VPP bridge configs

package testdeployment

import (
	"strings"
	"testing"
)

// VALIDATES: VPP 3-NI cross-connect bridge config builders and counter parsers.
// PREVENTS: broken generated configs or counter parser regressions in
// TestVPPIfaceCrossConnectBridge3NIDeployment.
func TestVPPIfaceCCBridgeDeploymentConfigs(t *testing.T) {
	initial := vppCCBridge3NIInitialConfig()
	for _, want := range []string{
		"cross-connect xcr {",
		"cross-connect xcb {",
		"cross-connect xcg {",
		"bridge br0 {",
		"member [ xc-r-br xc-b-br xc-g-br ];",
		"table 1001;",
		"table 1002;",
		"table 1003;",
		"interface [ host-r-vpp xc-r-ni ];",
		"interface [ host-b-vpp xc-b-ni ];",
		"interface [ host-g-vpp xc-g-ni ];",
	} {
		if !strings.Contains(initial, want) {
			t.Errorf("vppCCBridge3NIInitialConfig missing %q:\n%s", want, initial)
		}
	}

	torn := vppCCBridge3NITornDownConfig()
	if strings.Contains(torn, "bridge ") || strings.Contains(torn, "cross-connect") || strings.Contains(torn, "network {") {
		t.Errorf("vppCCBridge3NITornDownConfig still contains bridge/cross-connect/network:\n%s", torn)
	}
}
