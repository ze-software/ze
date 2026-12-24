// Design: docs/architecture/plugin/plugin-system.md -- data-plane writer resolution
// Related: dataplane_writer.go -- HeldNeedProducers, the producer under test

package registry

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: a producer that a held need pulls counts for the choice of the FIB
// writer when the path of the need is configuration that the producer owns or
// reads, and not when the path is the setting of another feature.
// PREVENTS: static routes in a network instance with no writer, and a writer
// loaded because BGP reads the topology of a routing protocol.
// MUTATION: remove the receivesPath guard from HeldNeedProducers and "setting of
// another feature" turns red. Remove the needHolds guard and "need not held" does.
func TestHeldNeedProducers(t *testing.T) {
	snapshot := Snapshot()
	t.Cleanup(func() { Restore(snapshot) })
	Reset()
	instancePath := []string{"network", "instance", AnyEntry, "routes"}
	tablePath := []string{"tables", "table", AnyEntry, "routes"}
	featurePath := []string{"feature", "export"}
	for _, reg := range []Registration{
		{Name: "producer", NeedsDataPlane: true, ConfigRoots: []string{"routes", "network/instance/*/routes"}, ConfigReads: []string{"tables"}},
		{Name: "reader", ConfigRoots: []string{"network/instance/*/reader"}},
		{Name: "instances", ConfigNeeds: []ConfigNeed{
			{Path: instancePath, Value: AnyValue, Providers: []string{"producer"}},
			{Path: []string{"network", "instance", AnyEntry, "reader"}, Value: AnyValue, Providers: []string{"reader"}},
		}, OptionalDependencies: []string{"producer", "reader"}},
		{Name: "tables", OptionalDependencies: []string{"producer"}, ConfigNeeds: []ConfigNeed{{Path: tablePath, Value: AnyValue, Providers: []string{"producer"}}}},
		{Name: "feature", OptionalDependencies: []string{"producer"}, ConfigNeeds: []ConfigNeed{{Path: featurePath, Value: AnyValue, Providers: []string{"producer"}}}},
	} {
		reg.Description = "test plugin"
		reg.RunEngine = func(net.Conn) int { return 0 }
		reg.CLIHandler = func([]string) int { return 0 }
		require.NoError(t, Register(reg))
	}
	every := func(string, ConfigNeed) bool { return true }
	none := func(string, ConfigNeed) bool { return false }
	for _, tc := range []struct {
		name  string
		names []string
		holds NeedHolds
		want  []string
	}{
		{"block in an instance", []string{"instances"}, every, []string{"producer"}},
		{"block in a routing table", []string{"tables"}, every, []string{"producer"}},
		{"setting of another feature", []string{"feature"}, every, nil},
		{"need not held", []string{"instances", "tables"}, none, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := HeldNeedProducers(tc.names, tc.holds)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
