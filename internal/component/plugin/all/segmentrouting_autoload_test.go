package all

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/segmentrouting"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestSegmentRoutingConfigDoesNotAutoLoadFibVPP proves that configuring the
// shared top-level segment-routing srv6 locator surface on a kernel-dataplane
// router never auto-loads fib-vpp or vpp.
//
// VALIDATES: spec-vpp-srv6-service-policy User Story 5 -- fib-vpp declares
// segment-routing/srv6 in ConfigReads rather than ConfigRoots, so kernel-only
// routers configuring SRv6 locators never pull in VPP.
// PREVENTS: accidentally placing segment-routing/srv6 in fib-vpp ConfigRoots
// and breaking kernel-dataplane configs that configure SRv6 locators.
func TestSegmentRoutingConfigDoesNotAutoLoadFibVPP(t *testing.T) {
	loc := config.NewTree()
	loc.Set("prefix", "2001:db8:96::/64")

	srv6 := config.NewTree()
	srv6.AddListEntry("locator", "local", loc)

	sr := config.NewTree()
	sr.SetContainer(segmentrouting.SRv6Container, srv6)

	root := config.NewTree()
	root.SetContainer(segmentrouting.SectionRoot, sr)

	selected := registry.PluginsForConfigPaths(config.CollectContainerPaths(root))
	if slices.Contains(selected, "fib-vpp") {
		t.Fatalf("segment-routing srv6 locator config auto-loaded fib-vpp: %v", selected)
	}
	if slices.Contains(selected, "vpp") {
		t.Fatalf("segment-routing srv6 locator config auto-loaded vpp: %v", selected)
	}

	if reg := registry.Lookup("fib-vpp"); reg != nil {
		if !slices.Contains(reg.ConfigReads, segmentrouting.SRv6SectionPath) {
			t.Errorf("fib-vpp ConfigReads = %v, want %q", reg.ConfigReads, segmentrouting.SRv6SectionPath)
		}
		if slices.Contains(reg.ConfigRoots, segmentrouting.SRv6SectionPath) {
			t.Errorf("fib-vpp ConfigRoots = %v must not contain %q", reg.ConfigRoots, segmentrouting.SRv6SectionPath)
		}
		if slices.Contains(reg.ConfigRoots, segmentrouting.SectionRoot) {
			t.Errorf("fib-vpp ConfigRoots = %v must not contain %q", reg.ConfigRoots, segmentrouting.SectionRoot)
		}
	}
}
