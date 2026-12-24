// Design: docs/architecture/config/apply-ordering.md -- a commit makes a lost VRF device again
// Related: reload_tx.go -- the planner under test
// Related: reload_started_test.go -- the other plugins that a reload starts
// Related: internal/component/iface/instance_validate.go -- lostInstance, which looks at the kernel

package server

import (
	"context"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// lostDeviceBackend is the interface backend of these tests. It stays registered, because
	// the interface component has no way to take one away.
	lostDeviceBackend = "test-lost-device"

	instanceNetworkRoot  = "network"
	instanceEngine       = "instance-engine"
	instanceEngineBlock  = "blockengine"
	instanceEngineRoot   = "network/instance/*/" + instanceEngineBlock
	instanceEngineNeeder = "instance-engine-needer"

	ifaceOpPlace rpc.ConfigOperationType = "place-interfaces"
	ifaceIDPlace string                  = "interface-place-interfaces"
)

// lostDeviceKernel is a kernel with dum0 and the VRF devices of devices. The planner makes only
// these two reads, and any other call ends the test.
type lostDeviceKernel struct {
	iface.Backend
	iface.InstanceBackend
	devices []iface.InstanceDevice
}

func (k *lostDeviceKernel) ListInterfaces() ([]iface.InterfaceInfo, error) {
	return []iface.InterfaceInfo{{Name: "dum0", Type: "dummy", Index: 4}}, nil
}

func (k *lostDeviceKernel) ListInstanceDevices() ([]iface.InstanceDevice, error) {
	return k.devices, nil
}

func (k *lostDeviceKernel) Close() error { return nil }

// lostDevices has the devices of the next kernel that the backend factory answers.
var lostDevices []iface.InstanceDevice

func loadLostDeviceKernel(t *testing.T, devices ...iface.InstanceDevice) {
	t.Helper()
	if !slices.Contains(iface.RegisteredBackends(), lostDeviceBackend) {
		require.NoError(t, iface.RegisterBackend(lostDeviceBackend, func() (iface.Backend, error) {
			return &lostDeviceKernel{devices: lostDevices}, nil
		}))
	}
	lostDevices = devices
	require.NoError(t, iface.LoadBackend(lostDeviceBackend))
	t.Cleanup(func() { require.NoError(t, iface.CloseBackend()) })
}

// runInstancePlugin answers a plugin that takes roots and records in order what it applies: the
// ID of each operation, and its own name for a section.
func runInstancePlugin(name string, order *orderRecorder, roots []string, operations ...sdk.ConfigOperationDecl) func(net.Conn) int {
	return func(conn net.Conn) int {
		p := sdk.NewWithConn(name, conn)
		p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
		p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
			order.record(name)
			return nil
		})
		p.OnConfigRollback(func(string) error { return nil })
		p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
		p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
			order.record(input.Operation.ID)
			return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
		})
		p.OnConfigOperationRollback(func(sdk.ConfigOperationRollbackInput) error { return nil })
		p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
		defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
		if err := p.Run(context.Background(), &sdk.Registration{WantsConfig: roots, ConfigOperations: operations}); err != nil {
			return 1
		}
		return 0
	}
}

// runInstanceEngine answers an engine with the roots and the distance of the registration
// protocol, whose block in an instance is named block. It defers its routing activation, as each
// protocol of Ze does: the startup hands it the config, and the activation starts it. It records
// its name when it starts with a block, and when it applies a change.
func runInstanceEngine(order *orderRecorder, protocol *registry.Registration, block string) func(net.Conn) int {
	return func(conn net.Conn) int {
		p := sdk.NewWithConn(protocol.Name, conn)
		var hasBlock atomic.Bool
		p.OnConfigure(func(sections []sdk.ConfigSection) error {
			hasBlock.Store(slices.ContainsFunc(sections, func(section sdk.ConfigSection) bool {
				return strings.Contains(section.Data, `"`+block+`"`)
			}))
			return nil
		})
		p.OnRoutingActivate(func(context.Context) error {
			if hasBlock.Load() {
				order.record(protocol.Name)
			}
			return nil
		})
		p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
		p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
			order.record(protocol.Name)
			return nil
		})
		p.OnConfigRollback(func(string) error { return nil })
		defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
		if err := p.Run(context.Background(), &sdk.Registration{
			WantsConfig: protocol.ConfigRoots, RoutingDistanceKey: protocol.RoutingDistance.Key,
		}); err != nil {
			return 1
		}
		return 0
	}
}

// instanceEngineTree is a config with dum0 in red, and with block in red unless it is empty.
// The protocol has no top-level block.
func instanceEngineTree(block string) map[string]any {
	red := map[string]any{"table": "1001", "interface": []any{"dum0"}}
	if block != "" {
		red[block] = map[string]any{"enabled": "true"}
	}
	return map[string]any{
		"interface":         map[string]any{"backend": lostDeviceBackend, "dummy": map[string]any{"dum0": map[string]any{}}},
		instanceNetworkRoot: map[string]any{"instance": map[string]any{"red": red}},
	}
}

// VALIDATES: spec-vrf-4 AC-31 -- a commit that adds only a block of a protocol to an instance
// whose VRF device is lost applies the interface component first, and the engine of the protocol
// after it. That holds for an engine that runs, and for one that the commit starts, whose
// activation waits for the interfaces. With the device there, no operation is planned. The
// interface component then applies "network" whole, as each reader of a changed root does, and the
// engine still comes after it. Each case runs for a protocol that has only the block, and for
// static with the roots, the reads and the order of its real registration.
// PREVENTS: an engine that opens its sockets in an instance that has no device.
//
// MUTATION: drop the call of lostInstance from decomposeIfaceOperations, and each lost device
// leaves the two operations out of the order. Pass false in place of the last !recovery to
// startAutoLoadedWithMode in autoLoadForReload, and the engine that the commit starts comes first.
// Remove instanceRoot from the ConfigRoots of static, and no case of static has a record of it.
func TestInstanceEngineAppliesAfterInterfaces(t *testing.T) {
	t.Run("a protocol", func(t *testing.T) {
		requireEngineAfterInterfaces(t, &registry.Registration{
			Name: instanceEngine, Description: "engine of a protocol in an instance",
			ConfigRoots: []string{instanceEngineRoot}, RoutingDistance: registry.RoutingDistanceDecl{Key: "ospf"},
		}, instanceEngineBlock)
	})
	t.Run("static", func(t *testing.T) {
		// all_import_test.go links static into this binary. Its other dependencies and its
		// data plane say nothing about the order under test, and need plugins that are not here.
		static := registry.LookupWithoutYANG("static")
		require.NotNil(t, static)
		requireEngineAfterInterfaces(t, &registry.Registration{
			Name: static.Name, Description: static.Description,
			ConfigRoots: static.ConfigRoots, ConfigReads: static.ConfigReads,
			OptionalDependencies: static.OptionalDependencies, StartAfter: static.StartAfter,
			RoutingDistance: static.RoutingDistance,
		}, "static")
	})
}

// requireEngineAfterInterfaces runs the cases of TestInstanceEngineAppliesAfterInterfaces for
// an engine with the registration protocol, whose block in an instance is named block.
func requireEngineAfterInterfaces(t *testing.T, protocol *registry.Registration, block string) {
	t.Helper()
	for _, tc := range []struct {
		name    string
		started []string
		devices []iface.InstanceDevice
		want    []string
	}{
		{
			name: "the engine runs", started: []string{"interface", protocol.Name},
			want: []string{ifaceIDPlace, ifaceIDConfigure, protocol.Name},
		},
		{
			name: "the commit starts the engine", started: []string{"interface", instanceEngineNeeder},
			want: []string{ifaceIDPlace, ifaceIDConfigure, protocol.Name},
		},
		{
			name: "the device is there", started: []string{"interface", protocol.Name},
			devices: []iface.InstanceDevice{{Name: "red", Index: 9, Table: 1001}},
			want:    []string{"interface", protocol.Name},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			publishTestRIBDistanceSchema(t, false)
			loadLostDeviceKernel(t, tc.devices...)
			snapshot := registry.Snapshot()
			registry.Reset()
			t.Cleanup(func() { registry.Restore(snapshot) })
			order := &orderRecorder{}
			registerInstancePlugins(t, order, protocol, block)

			s, _ := newLifecycleStartupServer(t)
			r := &removalRecoveryReactor{}
			r.tree = instanceEngineTree("")
			s.reactor = r
			configs := make([]plugin.PluginConfig, 0, len(tc.started))
			for _, name := range tc.started {
				configs = append(configs, plugin.PluginConfig{Name: name, Internal: true, Encoder: plugin.EncodingJSON})
			}
			require.NoError(t, s.runPluginPhase(configs))
			require.Empty(t, order.snapshot())

			require.NoError(t, s.ReloadConfig(t.Context(), instanceEngineTree(block)))
			require.Equal(t, tc.want, order.snapshot())
		})
	}
}

// registerInstancePlugins registers a stand-in for the interface component, the engine, and a
// plugin that needs the engine once an instance has its block. The operations of the stand-in
// come from the decomposer of the real component.
func registerInstancePlugins(t *testing.T, order *orderRecorder, protocol *registry.Registration, block string) {
	t.Helper()
	noCLI := func([]string) int { return 0 }
	require.NoError(t, registry.Register(registry.Registration{
		Name: "interface", Description: "stands in for the interface component",
		ConfigRoots: []string{"interface"}, ConfigReads: []string{instanceNetworkRoot}, CLIHandler: noCLI,
		RunEngine: runInstancePlugin("interface", order, []string{"interface"}, sdk.ConfigOperationDecl{
			Root: "interface", Decompose: true,
			Operations: []sdk.ConfigOperationType{ifaceOpPlace, ifaceOpConfigure},
		}),
	}))
	engine := *protocol
	engine.CLIHandler = noCLI
	engine.RunEngine = runInstanceEngine(order, protocol, block)
	require.NoError(t, registry.Register(engine))
	require.NoError(t, registry.Register(registry.Registration{
		Name: instanceEngineNeeder, Description: "needs the engine for its block", CLIHandler: noCLI,
		OptionalDependencies: []string{protocol.Name},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:  []string{instanceNetworkRoot, "instance", registry.AnyEntry, block},
			Value: registry.AnyValue, Providers: []string{protocol.Name},
		}},
		RunEngine: runInstancePlugin(instanceEngineNeeder, order, nil),
	}))
}
