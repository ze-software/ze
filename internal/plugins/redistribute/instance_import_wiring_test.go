package redistribute

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// VALIDATES: YANG schema, ConfigRoots/ConfigReads wiring, and non-redistributable
// "vrf-leak" identity for cross-instance import (`network { import ... }` and
// `network { instance <name> { import ... } }`).
// PREVENTS: config rejection or operator exposure of internal "vrf-leak" source.
func TestInstanceImportPhase1Wiring(t *testing.T) {
	const cfgText = `
network {
	import {
		from red {
			ipv4;
		}
	}
	instance red {
		table 1001;
		import {
			from default {
				ipv4;
			}
		}
	}
}
`
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	require.NoError(t, err)

	sections, err := config.BuildPluginConfigSections(
		tree.ToPluginMap(),
		registry.ConfigSectionRootsOf(Name),
	)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(sections), 2)

	require.NoError(t, verifyRedistributeConfig(sections))
	require.NoError(t, (&ruleState{}).verify(sections))

	_, ok := configredist.LookupSource(redistevents.VRFLeakProtocolName)
	assert.False(t, ok, "vrf-leak must not be exposed as an operator-importable source")
	id, known := redistevents.ProtocolIDOf(redistevents.VRFLeakProtocolName)
	assert.True(t, known, "vrf-leak must be registered in redistevents")
	assert.NotEqual(t, redistevents.ProtocolUnspecified, id)
}
