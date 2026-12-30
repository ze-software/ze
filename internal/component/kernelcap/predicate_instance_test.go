// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: ../config/fib_writers.go -- PluginsThatWillRun

package kernelcap

import (
	"net"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: the kernel checks count the producer of a block in a network
// instance, as boot does, and not a producer that another feature loads.
// PREVENTS: no kernel check for a router whose only routes are in an instance.
// MUTATION: return willRun from config.PluginsThatWillRun and the instance turns red.
func TestProducerOfAnInstanceWillRun(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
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
	for tree, want := range map[*config.Tree]bool{inInstance: true, forFeature: false} {
		names, err := config.PluginsThatWillRun(tree)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(names, "held-need-producer") != want {
			t.Errorf("plugins that will run = %v; want the producer: %t", names, want)
		}
	}
}
