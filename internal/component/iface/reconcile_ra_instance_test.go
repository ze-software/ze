// Design: docs/architecture/iface/management.md -- the table a Router Advertisement sender follows
// Related: reconcile_ra.go -- reconcileRA, under test
// Related: reconcile_ra_test.go -- the stub sender and its factory

package iface

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// raInstanceConfig answers a config whose units eth0 and eth0.100 advertise, in these
// network instances.
func raInstanceConfig(t *testing.T, instances ...networkinstance.Instance) *ifaceConfig {
	t.Helper()
	cfg := mustParseIfaceJSON(t, `{"interface": {"ethernet": {"eth0": {"unit": {
		"0": {"ipv6": {"router-advertisement": {"enabled": "true"}}},
		"100": {"vlan-id": "100", "ipv6": {"router-advertisement": {"enabled": "true"}}}
	}}}}}`)
	registry, err := networkinstance.NewRegistry(instances)
	require.NoError(t, err)
	cfg.Instances = registry
	return cfg
}

// raTables answers the table each running sender was last given, by unit.
func raTables(rec *raFactoryRecorder) map[string]uint32 {
	tables := make(map[string]uint32, len(rec.started))
	for _, sender := range rec.started {
		spec := sender.spec
		if n := len(sender.updates); n > 0 {
			spec = sender.updates[n-1]
		}
		tables[spec.Unit] = spec.Table
	}
	return tables
}

// VALIDATES: a sender is given the table of the network instance its unit is in, and 0
// outside every named one. A move to another instance, and the end of the instance,
// reach the running sender as an update of that unit alone.
// PREVENTS: a LAN in an instance told a Router Lifetime by the main table, and a move
// that needs a restart or withdraws the router with the final advertisement of Stop.
// MUTATION: reconcileRA without its spec.Table line gives 0 for each member;
// RASenderSpec.Equal without its Table line sends no update for a move.
func TestReconcileRAGivesTheTableOfTheInstance(t *testing.T) {
	rec := newRAFactoryRecorder(t)
	active := make(map[raUnitKey]raEntry)
	for _, step := range []struct {
		name      string
		instances []networkinstance.Instance
		want      map[string]uint32
		// updates is how many updates both senders had by the end of the step.
		updates int
	}{
		{"the parent in red", []networkinstance.Instance{instance("red", redTable, "eth0")}, map[string]uint32{"0": redTable, "100": 0}, 0},
		{"the parent moved to blue", []networkinstance.Instance{instance("blue", blueTable, "eth0")}, map[string]uint32{"0": blueTable, "100": 0}, 1},
		{"the VLAN unit in red beside it", []networkinstance.Instance{
			instance("blue", blueTable, "eth0"), instance("red", redTable, "eth0.100"),
		}, map[string]uint32{"0": blueTable, "100": redTable}, 2},
		{"no instance", nil, map[string]uint32{"0": 0, "100": 0}, 4},
	} {
		reconcileRA(raInstanceConfig(t, step.instances...), active, discardLog())
		require.Len(t, rec.started, 2, step.name)
		require.Equal(t, step.want, raTables(rec), step.name)
		updates := 0
		for _, sender := range rec.started {
			require.False(t, sender.stopped, step.name)
			updates += len(sender.updates)
		}
		require.Equal(t, step.updates, updates, step.name)
	}
}

// VALIDATES: with no named instance a sender follows the main table, and the same
// config applied again gives it nothing to do.
// PREVENTS: work for a feature that the config does not use.
// MUTATION: a reconcileRA that updates a sender whose spec is Equal gives an update.
func TestReconcileRAWithNoInstance(t *testing.T) {
	rec := newRAFactoryRecorder(t)
	active := make(map[raUnitKey]raEntry)
	for range 3 {
		reconcileRA(raInstanceConfig(t), active, discardLog())
	}
	require.Len(t, rec.started, 2)
	require.Equal(t, map[string]uint32{"0": 0, "100": 0}, raTables(rec))
	for _, sender := range rec.started {
		require.Empty(t, sender.updates)
	}
}
