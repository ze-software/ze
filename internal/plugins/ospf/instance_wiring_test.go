// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPF multi-instance registration and wiring.
// Related: register.go -- ConfigRoots, AddConfigNeed, OnExecuteInstanceCommand, and commandDecls.
// Related: register_shapes.go -- in-core declaration of instance-enabled OSPF commands.

package ospf

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/component/sysctl" // close interface and ospf dependency graph in ResolveDependencies
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance" // register network-instance owner for AddConfigNeed resolution
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testOSPFInstanceName     = "red"
	testOSPFInstanceRID      = "10.0.0.1"
	testExecuteCommandMethod = "ze-plugin-callback:execute-command"
	testRedOSPFData          = `{"network":{"instance":{"red":{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0.0.0.0":{"area-id":"0.0.0.0"}}},"interfaces":{"interface":{"eth0":{"area":"0.0.0.0","passive":"true"}}}}}}}}`
)

// TestOSPFInstanceConfigNeedAndDelivery exercises the Phase 1 multi-instance
// entry-point wiring (ConfigRoots, AddConfigNeed, in-core CommandDecl.Instance
// declarations, default-instance command preservation) and the TDD wiring checks
// for named-instance config delivery, table bounds (1000..1999), and
// OnExecuteInstanceCommand dispatch.
//
// VALIDATES: spec-vrf-4f K-1, K-2, K-3, and Phase 1 Wiring Test rows --
// `network/instance/*/ospf` registers as a ConfigRoot and ConfigNeed on
// `network-instance`, all 31 OSPF commands declare `Instance: true` in-core,
// bare and default-instance commands stay unchanged, named-instance config
// sections deliver and validate table bounds (1000..1999), and named-instance
// commands dispatch through `OnExecuteInstanceCommand`.
// PREVENTS: an `ospf` block inside a network instance failing to auto-load the
// `ospf` plugin, commands refused as non-instance before Stage 1, out-of-range
// instance table IDs landing in the main table, or named-instance commands
// falling back silently to the default engine.
func TestOSPFInstanceConfigNeedAndDelivery(t *testing.T) {
	t.Run("config roots and network-instance ConfigNeed", func(t *testing.T) {
		ospfReg := registry.Lookup(Namespace)
		require.NotNil(t, ospfReg, "ospf plugin must be registered")
		assert.Equal(t, []string{Namespace, instanceRoot}, ospfReg.ConfigRoots)

		niReg := registry.Lookup(instancePlugin)
		require.NotNil(t, niReg, "network-instance plugin must be registered")
		assert.Contains(t, niReg.OptionalDependencies, Namespace)

		wantPath := []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, Namespace}
		hasNeed := slices.ContainsFunc(niReg.ConfigNeeds, func(need registry.ConfigNeed) bool {
			if need.Value != registry.AnyValue {
				return false
			}
			if !slices.Equal(need.Path, wantPath) {
				return false
			}
			return slices.Equal(need.Providers, []string{Namespace})
		})
		assert.True(t, hasNeed, "network-instance ConfigNeeds = %+v, want path %v -> %q", niReg.ConfigNeeds, wantPath, Namespace)

		cfgWithInstanceOSPF := map[string]any{
			ni.ConfigRoot: map[string]any{
				ni.InstanceListKey: map[string]any{
					testOSPFInstanceName: map[string]any{
						"table": "1001",
						Namespace: map[string]any{
							"router-id": testOSPFInstanceRID,
						},
					},
				},
			},
		}
		resolved, err := registry.ResolveDependencies([]string{instancePlugin}, nil, config.ConfigNeedHolds(cfgWithInstanceOSPF))
		require.NoError(t, err)
		assert.Contains(t, resolved, Namespace, "network instance ospf block must auto-load ospf")
		_, err = registry.TopologicalTiers(resolved, nil)
		require.NoError(t, err, "network-instance -> ospf dependency graph must be cycle-free")

		cfgWithoutInstanceOSPF := map[string]any{
			ni.ConfigRoot: map[string]any{
				ni.InstanceListKey: map[string]any{
					testOSPFInstanceName: map[string]any{
						"table": "1001",
					},
				},
			},
		}
		resolvedPlain, err := registry.ResolveDependencies([]string{instancePlugin}, nil, config.ConfigNeedHolds(cfgWithoutInstanceOSPF))
		require.NoError(t, err)
		assert.NotContains(t, resolvedPlain, Namespace, "network instance without ospf block must not auto-load ospf")
	})

	t.Run("all thirty-one commands declare instance capability in-core", func(t *testing.T) {
		decls := commandDecls()
		require.Len(t, decls, 31, "OSPF declares 31 commands (13 OSPFv2 show, 9 OSPFv3 show, 1 hidden show rib, 8 clear/request/debug)")
		require.NoError(t, rpc.ValidateCommandDeclarations(decls, pipeDecls()))

		for _, decl := range decls {
			assert.Truef(t, decl.Instance, "command %q must set Instance: true", decl.Name)
			assert.Truef(t, command.AnswersInInstance(decl.Name),
				"command %q must be declared instance-capable in-core by register_shapes.go", decl.Name)
		}
	})

	t.Run("default and bare commands stay unchanged", func(t *testing.T) {
		installTopologyAddressBackend(t)
		f := newOSPFRuntimeRollbackFixture(t, "socket")
		f.assertRuntime(t, 17, 5)

		bareAnswer, err := f.engine.mux.CallAnswer(f.ctx, testExecuteCommandMethod, rpc.ExecuteCommandInput{
			Serial:  "bare-show-ospf",
			Command: cmdShowProcess,
		})
		require.NoError(t, err, "bare show ospf RPC must succeed")
		_, collapseErr := rpc.CollapseAnswer(bareAnswer)
		require.NoError(t, bareAnswer.Err(), "bare show ospf answer must reach terminator")
		require.NoError(t, collapseErr, "bare show ospf answer must collapse")
		require.Empty(t, bareAnswer.Message(), "bare show ospf must keep answering on the default engine")

		defaultAnswer, err := f.engine.mux.CallAnswer(f.ctx, testExecuteCommandMethod, rpc.ExecuteCommandInput{
			Serial:        "default-show-ospf",
			Command:       cmdShowProcess,
			Instance:      ni.DefaultName,
			InstanceTable: ni.DefaultTableID,
		})
		require.NoError(t, err, "explicit default-instance show ospf RPC must succeed")
		_, collapseErr = rpc.CollapseAnswer(defaultAnswer)
		require.NoError(t, defaultAnswer.Err(), "explicit default-instance show ospf answer must reach terminator")
		require.NoError(t, collapseErr, "explicit default-instance show ospf answer must collapse")
		require.Empty(t, defaultAnswer.Message(), "explicit default-instance show ospf must keep answering on the default engine")
	})

	t.Run("named-instance config section delivery and table bounds", func(t *testing.T) {
		for _, validTable := range []uint32{1000, 1001, 1999} {
			sections := []sdk.ConfigSection{{
				Root:            instanceRoot,
				NetworkInstance: testOSPFInstanceName,
				Table:           validTable,
				Interfaces:      []string{"eth0"},
				Data:            testRedOSPFData,
			}}
			parsed, present, err := parseOSPFTransactionSections(sections)
			require.NoErrorf(t, err, "named-instance table %d must be accepted", validTable)
			assert.Truef(t, present, "named-instance section (table %d) must be recognized as present", validTable)
			assert.False(t, parsed.cfg.Present(), "named-instance-only delivery must not populate default-instance config")
			instCfg, ok := parsed.instances[testOSPFInstanceName]
			require.Truef(t, ok, "parsed instances must hold %q", testOSPFInstanceName)
			assert.Equal(t, validTable, instCfg.table)
			assert.Equal(t, testOSPFInstanceRID, instCfg.cfg.RouterID.String())
			assert.Equal(t, []string{"eth0"}, instCfg.interfaces)
		}

		for _, invalidTable := range []uint32{0, 999, 2000} {
			sections := []rpc.ConfigSection{{
				Root:            instanceRoot,
				NetworkInstance: testOSPFInstanceName,
				Table:           invalidTable,
				Data:            testRedOSPFData,
			}}
			err := verifyOSPFConfigSections(sections)
			assert.Errorf(t, err, "named-instance table %d outside 1000..1999 must be refused", invalidTable)
		}
	})

	// Expected RED in Phase 1 (reaches the Phase 1 OnExecuteInstanceCommand stub
	// returning "OSPF in network instance red is not yet implemented"; turns
	// GREEN once Phase 3/4 wire per-instance engines and command dispatch).
	t.Run("named-instance command dispatch", func(t *testing.T) {
		installTopologyAddressBackend(t)
		f := newOSPFRuntimeRollbackFixture(t, "socket")
		f.assertRuntime(t, 17, 5)

		answer, err := f.engine.mux.CallAnswer(f.ctx, testExecuteCommandMethod, rpc.ExecuteCommandInput{
			Serial:        "named-red-show-ospf",
			Command:       cmdShowProcess,
			Instance:      testOSPFInstanceName,
			InstanceTable: 1001,
		})
		require.NoError(t, err, "show network instance red ospf RPC must complete")
		_, collapseErr := rpc.CollapseAnswer(answer)
		require.NoError(t, answer.Err(), "show network instance red ospf answer must reach terminator")
		require.NoError(t, collapseErr, "show network instance red ospf answer must collapse")
		require.Empty(t, answer.Message(), "show network instance red ospf must succeed once multi-VRF dispatch is implemented")
	})
}
