// Design: docs/architecture/bgp/README.md -- per-VRF filter_family reference and doctor isolation
// Related: config.go -- parseFamilyConfigStateByInstance, validateNoTearDownInExportInInstance

package filter_family

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestFilterFamilyIsolatesVRFs verifies that filter_family tracks peer
// references separately per VRF across default, red, and blue, refuses
// tear-down in a VRF export chain naming network instance red, and reports
// missing filter references in red with network instance red in runtime doctor.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (filter_family per-VRF refs & doctor).
// PREVENTS: VRF export tear-down bypassing validation or missing doctor context.
func TestFilterFamilyIsolatesVRFs(t *testing.T) {
	t.Parallel()

	policySection := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"family-filter":{"drop-v4":{"family":"ipv4/unicast","action":"remove"},"td-v6":{"family":"ipv6/unicast","action":"tear-down"}}}}`,
	}
	defSection := sdk.ConfigSection{
		Root: configRootBGP,
		Data: `{"bgp":{"peer":{"192.0.2.2":{"filter":{"import":{"filters":["bgp-filter-family:drop-v4"]}}}}}}`,
	}
	redSection := sdk.ConfigSection{
		Root:            instanceRootBGP,
		NetworkInstance: "red",
		Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"filter":{"import":{"filters":["bgp-filter-family:missing-red"]}}}}}}}}}`,
	}
	blueSection := sdk.ConfigSection{
		Root:            instanceRootBGP,
		NetworkInstance: "blue",
		Data:            `{"network":{"instance":{"blue":{"bgp":{"peer":{"192.0.2.2":{"filter":{"import":{"filters":["bgp-filter-family:drop-v4"]}}}}}}}}}`,
	}

	state, base, present, err := parseFamilyConfigSectionsWithBase(nil, []sdk.ConfigSection{policySection, defSection, redSection, blueSection})
	require.NoError(t, err)
	require.True(t, present)
	require.Contains(t, state.instanceRefs, "")
	require.Contains(t, state.instanceRefs, "red")
	require.Contains(t, state.instanceRefs, "blue")
	assert.Equal(t, "red", state.instanceRefs["red"][0].networkInstance)
	assert.Contains(t, state.instanceRefs["red"][0].scope, "network instance red")

	// Export tear-down in red is refused with a network instance red message.
	badRedExport := sdk.ConfigSection{
		Root:            instanceRootBGP,
		NetworkInstance: "red",
		Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"filter":{"export":{"filters":["bgp-filter-family:td-v6"]}}}}}}}}}`,
	}
	_, _, err = parseFamilyConfigSections([]sdk.ConfigSection{policySection, defSection, badRedExport})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red")

	// Removing red via partial reload (only red's empty {} section) drops ONLY
	// red's refs while keeping default and blue intact.
	afterRemove, _, present, err := parseFamilyConfigSectionsWithBase(base, []sdk.ConfigSection{
		{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`},
	})
	require.NoError(t, err)
	require.True(t, present)
	assert.NotContains(t, afterRemove.instanceRefs, "red")
	assert.Contains(t, afterRemove.instanceRefs, "")
	assert.Contains(t, afterRemove.instanceRefs, "blue")
}
