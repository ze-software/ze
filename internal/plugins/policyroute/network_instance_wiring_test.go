package policyroute

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/networkinstance"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
)

// VALIDATES: Phase 6 YANG schema and verification wiring for `policy route ...
// then { network-instance <name>; accept|continue; }` parse cleanly against
// YANG, resolve the target instance table, and verify without stub errors.
// PREVENTS: regressions in YANG-to-policyroute verification for `then network-instance`.
func TestPolicyRouteNetworkInstancePhase1Wiring(t *testing.T) {
	const cfgText = `
network {
	instance red {
		table 1001;
	}
}
policy {
	route p1 {
		interface [ eth0 ];
		rule r1 {
			then {
				network-instance red;
				accept;
			}
		}
	}
}
`
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	require.NoError(t, err)

	sections, err := config.BuildPluginConfigSections(
		tree.ToPluginMap(),
		[]string{configRoot, configRootPolicy, networkinstance.ConfigRoot},
	)
	require.NoError(t, err)

	var policyRouteData string
	for i := range sections {
		if sections[i].Root == configRoot {
			policyRouteData = sections[i].Data
			break
		}
	}
	require.NotEmpty(t, policyRouteData)

	policies, err := parsePolicyConfig(policyRouteData)
	require.NoError(t, err)
	require.Len(t, policies, 1)
	require.Len(t, policies[0].Rules, 1)
	assert.Equal(t, ActionNetworkInstance, policies[0].Rules[0].Action.Type)
	assert.Equal(t, "red", policies[0].Rules[0].Action.NetworkInstance)
	assert.Equal(t, DispositionAccept, policies[0].Rules[0].Action.Disposition)

	verified, err := verifyPolicySections(sections)
	require.NoError(t, err)
	require.Len(t, verified, 1)
	require.Len(t, verified[0].Rules, 1)
	assert.Equal(t, uint32(1001), verified[0].Rules[0].Action.Table)
	require.NoError(t, verifyPolicyConfig(sections))
}
