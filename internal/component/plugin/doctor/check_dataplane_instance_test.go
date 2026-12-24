// Design: docs/architecture/doctor-and-health-checks.md -- plugin lifecycle checks
// Related: check_dataplane_writer.go -- checkDataPlaneWriter, the check under test

package doctor

import (
	"net"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: `ze doctor` reports a block in a network instance whose routes no
// plugin can write, as boot refuses it, and reports nothing for a producer that
// the setting of another feature loads.
// PREVENTS: a doctor with no row for a config that ze refuses to start.
// MUTATION: remove the append of held from checkDataPlaneWriter and the instance
// has no row.
func TestDataPlaneWriterCheckCountsAnInstance(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	if err := registry.Register(registry.Registration{
		Name: "dataplane-selector-fixture", Description: "test",
		RunEngine: func(net.Conn) int { return 0 }, CLIHandler: func([]string) int { return 0 },
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath: "/interface/backend", Roots: []string{"interface"}, SelectsDataPlane: true,
			RegisteredBackends: func() []string { return []string{"kernel"} },
		},
	}); err != nil {
		t.Fatal(err)
	}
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
	for tree, want := range map[*config.Tree]int{inInstance: 1, forFeature: 0} {
		tree.GetOrCreateContainer("interface").Set("backend", dataPlaneUnprogrammed)
		rows := checkDataPlaneWriter(diagnostic.DoctorCheckContext{Tree: tree})
		if len(rows) != want {
			t.Fatalf("rows = %+v; want %d", rows, want)
		}
		if want == 0 {
			continue
		}
		if !strings.Contains(rows[0].Message, "held-need-producer") {
			t.Errorf("message %q does not name the producer", rows[0].Message)
		}
	}
}
