package all

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: in the composed binary, the firewall reads every extra config root a
// sourced address-group owner registered, system/rir among them.
// PREVENTS: the firewall and the address-group owner each registering without the pair
// being joined. A change of `system rir delegation-source` alone would then never reach
// the firewall, which would keep enforcing the previous mirror's dataset.
func TestFirewallReadsEveryExtraConfigRoot(t *testing.T) {
	const rirRoot = "system/rir"
	roots := policygroup.ExtraConfigReads()
	if !slices.Contains(roots, rirRoot) {
		t.Fatalf("extra config roots = %v, want %q among them", roots, rirRoot)
	}
	firewall := registry.Lookup("firewall")
	if firewall == nil {
		t.Fatal("the firewall plugin is not registered")
	}
	for _, root := range roots {
		if !slices.Contains(firewall.ConfigReads, root) {
			t.Errorf("firewall config reads = %v, want %q among them", firewall.ConfigReads, root)
		}
	}
}
