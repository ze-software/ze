//go:build ze_bfd

// Design: docs/architecture/config/apply-ordering.md -- the device of an instance before what runs in it
// Related: reload_instance_device_test.go -- the stand-ins that this test uses
// Related: internal/component/config/transaction/solver.go -- providesAddressing

package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: spec-vrf-4d A-1, which AC-11 stands on -- one commit adds the instance red, a BFD
// section and the static routes of red. The interface component places the interfaces first, so the
// VRF device exists when BFD applies its section, and static applies last. BFD and static have the
// roots and the order of their real registrations, and both run before the commit.
// PREVENTS: a BFD session of a new instance that finds no VRF device to bind its socket to.
//
// MUTATION: make the last return of providesAddressing (solver.go) answer false. An operation that
// declares nothing is then no addressing, and the section of bfd is applied before the device is
// made.
func TestBFDSectionAppliesAfterInstanceDevice(t *testing.T) {
	// all_import_test.go links both plugins into this binary.
	bfd := registry.LookupWithoutYANG("bfd")
	require.NotNil(t, bfd)
	static := registry.LookupWithoutYANG("static")
	require.NotNil(t, static)

	publishTestRIBDistanceSchema(t, false)
	loadLostDeviceKernel(t)
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })
	order := &orderRecorder{}
	registerInstancePlugins(t, order, &registry.Registration{
		Name: static.Name, Description: static.Description,
		ConfigRoots: static.ConfigRoots, ConfigReads: static.ConfigReads,
		OptionalDependencies: static.OptionalDependencies, StartAfter: static.StartAfter,
		RoutingDistance: static.RoutingDistance,
	}, "static")
	require.NoError(t, registry.Register(registry.Registration{
		Name: bfd.Name, Description: bfd.Description,
		ConfigRoots: bfd.ConfigRoots, StartAfter: bfd.StartAfter,
		CLIHandler: func([]string) int { return 0 },
		RunEngine:  runInstancePlugin(bfd.Name, order, bfd.ConfigRoots),
	}))

	s, _ := newLifecycleStartupServer(t)
	r := &removalRecoveryReactor{}
	r.tree = instanceEngineTree("")
	delete(r.tree, instanceNetworkRoot)
	s.reactor = r
	configs := make([]plugin.PluginConfig, 0, 3)
	for _, name := range []string{"interface", bfd.Name, static.Name} {
		configs = append(configs, plugin.PluginConfig{Name: name, Internal: true, Encoder: plugin.EncodingJSON})
	}
	require.NoError(t, s.runPluginPhase(configs))
	require.Empty(t, order.snapshot())

	next := instanceEngineTree("static")
	next[bfd.Name] = map[string]any{"single-hop-session": map[string]any{
		"192.0.2.2": map[string]any{"local": "192.0.2.1", "network-instance": "red"},
	}}
	require.NoError(t, s.ReloadConfig(t.Context(), next))
	require.Equal(t, []string{ifaceIDPlace, ifaceIDConfigure, bfd.Name, static.Name}, order.snapshot())
}
