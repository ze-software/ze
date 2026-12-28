// Design: docs/architecture/testing/interop.md -- unit checks for multi-instance VPP NAT44 deployment configs

package testdeployment

import (
	"strings"
	"testing"
)

// TestVPPFirewallNAT44MultiNIDeploymentConfigs validates the rendered declarative
// configs for TestVPPFirewallNAT44MultiNIDeployment, verifying overlapping
// 10.0.0.1/24 LANs across VRFs 1001 and 1002 and full teardown rendering.
//
// VALIDATES: spec-vrf-vpp-advanced Phase 4 config structure before running
// ze-vpp-deployment container tests.
// PREVENTS: config syntax drift breaking the Linux integration deployment test.
func TestVPPFirewallNAT44MultiNIDeploymentConfigs(t *testing.T) {
	full := vppFirewallNAT44MultiNIInitialConfig()
	for _, want := range []string{
		"instance red",
		"table 1001;",
		"instance blue",
		"table 1002;",
		"output-network-instance red;",
		"output-network-instance blue;",
		`snat { to "198.51.100.10-198.51.100.11"; }`,
		"masquerade;",
		"input-network-instance red;",
		"input-network-instance blue;",
	} {
		if !strings.Contains(full, want) {
			t.Errorf("initial config missing %q:\n%s", want, full)
		}
	}
	if count := strings.Count(full, "10.0.0.1/24"); count != 2 {
		t.Errorf("expected overlapping 10.0.0.1/24 in both red and blue instances, got count=%d", count)
	}

	redOnly := vppFirewallNAT44MultiNIRedOnlyConfig()
	if strings.Contains(redOnly, "instance blue") || strings.Contains(redOnly, "masquerade;") {
		t.Errorf("red-only config still contains blue:\n%s", redOnly)
	}

	torn := vppFirewallNAT44MultiNITornDownConfig()
	if strings.Contains(torn, "firewall {") || strings.Contains(torn, "network {") {
		t.Errorf("torn-down config still contains firewall or network blocks:\n%s", torn)
	}
}
