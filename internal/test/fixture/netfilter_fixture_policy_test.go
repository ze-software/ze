// Design: docs/architecture/policyroute/policy-routing.md -- the reader behind the rule order fixture
// Related: netfilter_fixture_policy.go -- policyPortOrder, policyReorder

package fixture

import (
	"slices"
	"testing"
)

// VALIDATES: policyPortOrder answers the ports in the order of the rules, and leaves out a rule
// that matches no port.
// PREVENTS: policyReorder passing over a kernel that runs the rules in another order.
func TestPolicyPortOrder(t *testing.T) {
	const listing = `table inet ze_pr {
	chain prerouting {
		type filter hook prerouting priority -150; policy accept;
		meta mark & 0xffff0000 == 0x00050000 jump arrival
		iifname "eth0" udp dport 443 counter packets 0 bytes 0 drop
		iifname "eth0" tcp dport 80 counter packets 0 bytes 0 accept
		iifname "eth0" udp dport 53 counter packets 0 bytes 0 accept
	}
}
`
	if got, want := policyPortOrder(listing), []string{"443", "80", "53"}; !slices.Equal(got, want) {
		t.Errorf("ports %q, want %q", got, want)
	}
	if got := policyPortOrder(""); len(got) != 0 {
		t.Errorf("an empty listing gave ports %q", got)
	}
}
