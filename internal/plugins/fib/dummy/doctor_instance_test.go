package fibdummy

import (
	"net"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: the warning of fib dummy names the producer of a block in a network
// instance, and not one that the setting of another feature loads.
// PREVENTS: an information row for a config whose routes fib dummy does hold.
// MUTATION: remove the append of held from selectedDataPlaneProducers and the
// instance has no producer.
func TestDoctorNamesTheProducerOfAnInstance(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	registry.Reset()
	for _, reg := range []registry.Registration{
		{
			Name: "held-need-producer", NeedsDataPlane: true,
			ConfigRoots: []string{"held-need-routes", "network/instance/*/held-need-routes"},
		},
		{
			Name: "held-need-owner", ConfigRoots: []string{"held-need-owner"}, OptionalDependencies: []string{"held-need-producer"},
			ConfigNeeds: []registry.ConfigNeed{
				{Path: []string{"network", "instance", registry.AnyEntry, "held-need-routes"}, Value: registry.AnyValue, Providers: []string{"held-need-producer"}},
				{Path: []string{"held-need-owner", "export"}, Value: registry.AnyValue, Providers: []string{"held-need-producer"}},
			},
		},
	} {
		reg.Description = "test plugin"
		reg.RunEngine = func(net.Conn) int { return 0 }
		reg.CLIHandler = func([]string) int { return 0 }
		if err := registry.Register(reg); err != nil {
			t.Fatalf("register %s: %v", reg.Name, err)
		}
	}
	inInstance := config.NewTree()
	inInstance.GetOrCreateContainer("held-need-owner")
	red := config.NewTree()
	red.GetOrCreateContainer("held-need-routes")
	inInstance.GetOrCreateContainer("network").AddListEntry("instance", "red", red)
	forFeature := config.NewTree()
	forFeature.GetOrCreateContainer("held-need-owner").Set("export", "all")
	if got := selectedDataPlaneProducers(inInstance, diagnostic.DoctorCheckContext{}); !slices.Equal(got, []string{"held-need-producer"}) {
		t.Errorf("producers = %v; want the one of the instance", got)
	}
	if got := selectedDataPlaneProducers(forFeature, diagnostic.DoctorCheckContext{}); len(got) != 0 {
		t.Errorf("producers = %v; want none", got)
	}
}
