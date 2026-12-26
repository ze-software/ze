package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

func externalEndpointTree(runCmd, networkInstance string, setInstance bool) *Tree {
	ep := NewTree()
	ext := NewTree()
	ext.Set("run", runCmd)
	ep.SetContainer("external", ext)
	if setInstance {
		ep.Set(busLeafNetworkInstance, networkInstance)
	}
	return ep
}

func addDeclaredNetworkInstance(tree *Tree, name, table string) {
	netContainer := tree.GetContainer(ni.ConfigRoot)
	if netContainer == nil {
		netContainer = NewTree()
		tree.SetContainer(ni.ConfigRoot, netContainer)
	}
	inst := NewTree()
	inst.Set(ni.TableLeaf, table)
	netContainer.AddListEntry(ni.InstanceListKey, name, inst)
}

// TestBusEndpointNetworkInstanceValidation verifies two-stage validation of
// bus > endpoint > network-instance across FirstPass/ExtractPluginsFromTree and
// ValidateBusConfig: valid external pinning to a declared VRF or default,
// refusal on internal endpoints, refusal on undeclared VRFs, and refusal on
// invalid label syntax.
//
// VALIDATES: spec-vrf-4e-1-bgp-vrf-foundation AC-5 (first-pass syntax +
// internal refusal, full-tree declared VRF check, PluginConfig.NetworkInstance).
// PREVENTS: pinning built-in internal plugins, referencing undeclared VRFs, or
// accepting empty/overlong/invalid network-instance labels.
func TestBusEndpointNetworkInstanceValidation(t *testing.T) {
	registerBusTestPlugins(t)

	t.Run("valid_external_pinned_to_declared_red", func(t *testing.T) {
		tree := makeBusTree(map[string]*Tree{
			"exabgp-red": externalEndpointTree("ze exabgp plugin -- ./script.py", "red", true),
		}, nil)
		addDeclaredNetworkInstance(tree, "red", "1000")

		require.NoError(t, ValidateBusConfig(tree))
		eps, err := ExtractPluginsFromTree(tree)
		require.NoError(t, err)
		require.Len(t, eps, 1)
		assert.Equal(t, "exabgp-red", eps[0].Name)
		assert.Equal(t, "red", eps[0].NetworkInstance)
	})

	t.Run("valid_external_pinned_to_default_without_network_block", func(t *testing.T) {
		tree := makeBusTree(map[string]*Tree{
			"exabgp-def": externalEndpointTree("/bin/true", ni.DefaultName, true),
		}, nil)

		require.NoError(t, ValidateBusConfig(tree))
		eps, err := ExtractPluginsFromTree(tree)
		require.NoError(t, err)
		require.Len(t, eps, 1)
		assert.Equal(t, ni.DefaultName, eps[0].NetworkInstance)
	})

	t.Run("valid_external_unpinned_leaves_network_instance_empty", func(t *testing.T) {
		tree := makeBusTree(map[string]*Tree{
			"exabgp-any": externalEndpointTree("/bin/true", "", false),
		}, nil)

		require.NoError(t, ValidateBusConfig(tree))
		eps, err := ExtractPluginsFromTree(tree)
		require.NoError(t, err)
		require.Len(t, eps, 1)
		assert.Empty(t, eps[0].NetworkInstance)
	})

	t.Run("refused_pinning_on_internal_endpoint", func(t *testing.T) {
		ep := internalEndpointTree("test-emitter")
		ep.Set(busLeafNetworkInstance, "red")
		tree := makeBusTree(map[string]*Tree{"bgp-rib": ep}, nil)
		addDeclaredNetworkInstance(tree, "red", "1000")

		_, err := ExtractPluginsFromTree(tree)
		assertOperErrContains(t, err,
			"bus endpoint bgp-rib: network-instance pinning is only supported on external endpoints (built-in internal plugins serve all configured network instances in one process)",
			"fix: remove network-instance from bus endpoint bgp-rib",
		)

		err = ValidateBusConfig(tree)
		assertOperErrContains(t, err,
			"bus endpoint bgp-rib: network-instance pinning is only supported on external endpoints",
			"fix: remove network-instance from bus endpoint bgp-rib",
		)
	})

	t.Run("refused_undeclared_vrf_in_full_tree_validation", func(t *testing.T) {
		tree := makeBusTree(map[string]*Tree{
			"exabgp-red": externalEndpointTree("/bin/true", "red", true),
		}, nil)

		// First-pass extraction accepts a syntactically valid VRF before
		// network { instance ... } is parsed.
		eps, err := ExtractPluginsFromTree(tree)
		require.NoError(t, err)
		require.Len(t, eps, 1)
		assert.Equal(t, "red", eps[0].NetworkInstance)

		// Full-tree ValidateBusConfig refuses the undeclared VRF.
		assertOperErrContains(t, ValidateBusConfig(tree),
			`bus endpoint exabgp-red: unknown network-instance "red"`,
			"fix: define network instance red before referencing it, or change bus endpoint exabgp-red network-instance",
		)
	})

	t.Run("refused_invalid_label_syntax", func(t *testing.T) {
		invalidLabels := []struct {
			name  string
			label string
		}{
			{"empty", ""},
			{"too_long_16_bytes", "abcdefghijklmnop"},
			{"double_dot", "red..vrf"},
			{"leading_dash", "-red"},
			{"reserved_all", "all"},
			{"reserved_lo", "lo"},
			{"slash_char", "red/vrf"},
		}
		for _, tc := range invalidLabels {
			t.Run(tc.name, func(t *testing.T) {
				tree := makeBusTree(map[string]*Tree{
					"exabgp-bad": externalEndpointTree("/bin/true", tc.label, true),
				}, nil)
				_, err := ExtractPluginsFromTree(tree)
				assertOperErrContains(t, err, "bus endpoint exabgp-bad")
				assertOperErrContains(t, ValidateBusConfig(tree), "bus endpoint exabgp-bad")
			})
		}
	})

	t.Run("first_pass_parses_external_pin_and_refuses_internal_pin", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), "bus-vrf.conf")

		validInput := `
network {
	instance red {
		table 1000;
	}
}
bus {
	endpoint exabgp-red {
		network-instance red;
		external {
			run "ze exabgp plugin -- ./script.py";
		}
	}
}
`
		fp, err := FirstPass(validInput, cfgPath, nil)
		require.NoError(t, err)
		require.Len(t, fp.External, 1)
		assert.Equal(t, "exabgp-red", fp.External[0].Name)
		assert.Equal(t, "red", fp.External[0].NetworkInstance)

		internalInput := `
bus {
	endpoint em-red {
		internal test-emitter;
		network-instance red;
	}
}
`
		_, err = FirstPass(internalInput, cfgPath, nil)
		assertOperErrContains(t, err,
			"bus endpoint em-red: network-instance pinning is only supported on external endpoints",
			"fix: remove network-instance from bus endpoint em-red",
		)
	})
}
