// Design: docs/architecture/isis/isis-4-component-config.md -- IS-IS multi-instance registration and wiring.
// Related: register.go -- ConfigRoots, AddConfigNeed, OnExecuteInstanceCommand, and commandDecls.
// Related: register_shapes.go -- in-core declaration of instance-enabled IS-IS commands.

package isis

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/component/sysctl" // close interface and isis dependency graph in ResolveDependencies
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance" // register network-instance owner for AddConfigNeed resolution
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testInstanceName = "red"
	testInstanceNET  = "49.0001.0000.0000.0001.00"
	testInitialISIS  = `{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l2","interfaces":{"interface":{"isis-on-a":{"circuit-type":"point-to-point","hello-interval":"3600"}}}}}`
	testRedISISData  = `{"network":{"instance":{"red":{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l2"}}}}}`
)

// TestISISInstanceConfigNeedAndDelivery exercises the Phase 1 multi-instance
// entry-point wiring (ConfigRoots, AddConfigNeed, in-core CommandDecl.Instance
// declarations, default-instance command preservation) and the TDD wiring checks
// for named-instance config delivery, table bounds (1000..1999), and
// OnExecuteInstanceCommand dispatch.
//
// VALIDATES: spec-vrf-4g K-1, K-2, K-3, and Phase 1 Wiring Test rows --
// `network/instance/*/isis` registers as a ConfigRoot and ConfigNeed on
// `network-instance`, all 9 IS-IS commands declare `Instance: true` in-core,
// bare and default-instance commands stay unchanged, named-instance config
// sections deliver and validate table bounds (1000..1999), and named-instance
// commands dispatch through `OnExecuteInstanceCommand`.
// PREVENTS: an `isis` block inside a network instance failing to auto-load the
// `isis` plugin, commands refused as non-instance before Stage 1, out-of-range
// instance table IDs landing in the main table, or named-instance commands
// falling back silently to the default engine.
func TestISISInstanceConfigNeedAndDelivery(t *testing.T) {
	t.Run("config roots and network-instance ConfigNeed", func(t *testing.T) {
		isisReg := registry.Lookup(componentName)
		require.NotNil(t, isisReg, "isis plugin must be registered")
		assert.Equal(t, []string{configRoot, instanceRoot}, isisReg.ConfigRoots)

		niReg := registry.Lookup(instancePlugin)
		require.NotNil(t, niReg, "network-instance plugin must be registered")
		assert.Contains(t, niReg.OptionalDependencies, componentName)

		wantPath := []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRoot}
		hasNeed := slices.ContainsFunc(niReg.ConfigNeeds, func(need registry.ConfigNeed) bool {
			if need.Value != registry.AnyValue {
				return false
			}
			if !slices.Equal(need.Path, wantPath) {
				return false
			}
			return slices.Equal(need.Providers, []string{componentName})
		})
		assert.True(t, hasNeed, "network-instance ConfigNeeds = %+v, want path %v -> %q", niReg.ConfigNeeds, wantPath, componentName)

		cfgWithInstanceISIS := map[string]any{
			ni.ConfigRoot: map[string]any{
				ni.InstanceListKey: map[string]any{
					testInstanceName: map[string]any{
						"table": "1001",
						configRoot: map[string]any{
							"net": testInstanceNET,
						},
					},
				},
			},
		}
		resolved, err := registry.ResolveDependencies([]string{instancePlugin}, nil, config.ConfigNeedHolds(cfgWithInstanceISIS))
		require.NoError(t, err)
		assert.Contains(t, resolved, componentName, "network instance isis block must auto-load isis")
		_, err = registry.TopologicalTiers(resolved, nil)
		require.NoError(t, err, "network-instance -> isis dependency graph must be cycle-free")

		cfgWithoutInstanceISIS := map[string]any{
			ni.ConfigRoot: map[string]any{
				ni.InstanceListKey: map[string]any{
					testInstanceName: map[string]any{
						"table": "1001",
					},
				},
			},
		}
		resolvedPlain, err := registry.ResolveDependencies([]string{instancePlugin}, nil, config.ConfigNeedHolds(cfgWithoutInstanceISIS))
		require.NoError(t, err)
		assert.NotContains(t, resolvedPlain, componentName, "network instance without isis block must not auto-load isis")
	})

	t.Run("all nine commands declare instance capability in-core", func(t *testing.T) {
		decls := commandDecls()
		require.Len(t, decls, 9, "IS-IS declares 9 commands (6 show, 1 hidden show rib, 2 clear)")
		require.NoError(t, rpc.ValidateCommandDeclarations(decls, pipeDecls()))

		for _, decl := range decls {
			assert.Truef(t, decl.Instance, "command %q must set Instance: true", decl.Name)
			assert.Truef(t, command.AnswersInInstance(decl.Name),
				"command %q must be declared instance-capable in-core by register_shapes.go", decl.Name)
		}
	})

	t.Run("default and bare commands stay unchanged", func(t *testing.T) {
		useOnLinkBackend(t)
		eng, call := startISISRuntimeRollbackPluginWithBackend(t, true, testInitialISIS, &fakeBackend{})
		assertISISRollbackRuntime(t, eng, testInitialISIS, "startup")

		err := call("ze-plugin-callback:execute-command", rpc.ExecuteCommandInput{
			Serial:  "bare-show-isis",
			Command: cmdShowISIS,
		})
		require.NoError(t, err, "bare show isis must keep answering on the default engine")

		err = call("ze-plugin-callback:execute-command", rpc.ExecuteCommandInput{
			Serial:        "default-show-isis",
			Command:       cmdShowISIS,
			Instance:      ni.DefaultName,
			InstanceTable: ni.DefaultTableID,
		})
		require.NoError(t, err, "explicit default-instance show isis must keep answering on the default engine")
	})

	// Verifies Phase 2 multi-instance section delivery and table bounds
	// validation (1000..1999 accepted; 0, 999, 2000 refused).
	t.Run("named-instance config section delivery and table bounds", func(t *testing.T) {
		for _, validTable := range []uint32{1000, 1001, 1999} {
			sections := []sdk.ConfigSection{{
				Root:            instanceRoot,
				NetworkInstance: testInstanceName,
				Table:           validTable,
				Data:            testRedISISData,
			}}
			_, present, err := parseRuntimeConfig(sections)
			assert.NoErrorf(t, err, "named-instance table %d must be accepted", validTable)
			assert.Truef(t, present, "named-instance section (table %d) must be recognized as present", validTable)
		}

		for _, invalidTable := range []uint32{0, 999, 2000} {
			sections := []sdk.ConfigSection{{
				Root:            instanceRoot,
				NetworkInstance: testInstanceName,
				Table:           invalidTable,
				Data:            testRedISISData,
			}}
			err := verifyISISConfig(sections)
			assert.Errorf(t, err, "named-instance table %d outside 1000..1999 must be refused", invalidTable)
		}
	})

	// Verifies named-instance OnExecuteInstanceCommand dispatch: an
	// unconfigured named instance is refused rather than answered with default
	// data, and once configured, commands dispatch cleanly to that instance.
	t.Run("named-instance command dispatch", func(t *testing.T) {
		useOnLinkBackend(t)
		eng, call := startISISRuntimeRollbackPluginWithBackend(t, true, testInitialISIS, &fakeBackend{})
		assertISISRollbackRuntime(t, eng, testInitialISIS, "startup")

		err := call("ze-plugin-callback:execute-command", rpc.ExecuteCommandInput{
			Serial:        "named-red-unconfigured-show-isis",
			Command:       cmdShowISIS,
			Instance:      testInstanceName,
			InstanceTable: 1001,
		})
		require.Error(t, err, "unconfigured named instance red must be refused, not answered from default")
		assert.Contains(t, err.Error(), "not configured in network instance red")

		sections := []rpc.ConfigSection{
			{Root: configRoot, Data: testInitialISIS},
			{
				Root:            instanceRoot,
				NetworkInstance: testInstanceName,
				Table:           1001,
				Data:            testRedISISData,
			},
		}
		require.NoError(t, call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
			Sections: sections,
		}))
		require.NoError(t, call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
			Sections: []rpc.ConfigDiffSection{
				{Root: configRoot, Changed: testInitialISIS},
				{
					Root:            instanceRoot,
					NetworkInstance: testInstanceName,
					Table:           1001,
					Changed:         testRedISISData,
				},
			},
		}))

		err = call("ze-plugin-callback:execute-command", rpc.ExecuteCommandInput{
			Serial:        "named-red-show-isis",
			Command:       cmdShowISIS,
			Instance:      testInstanceName,
			InstanceTable: 1001,
		})
		require.NoError(t, err, "show network instance red isis must succeed once multi-VRF dispatch is implemented")
	})
}
