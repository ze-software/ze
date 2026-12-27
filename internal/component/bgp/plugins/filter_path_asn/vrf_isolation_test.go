// Design: docs/architecture/bgp/filter-path-asn.md -- per-VRF reject-asn attachment isolation
// Related: filter_path_asn.go -- parseRejectASNSections

package filter_path_asn

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestFilterPathASNIsolatesVRFs verifies that filter_path_asn tracks peer
// references separately per VRF across overlapping peer IP 192.0.2.2 in
// default, red, and blue, and that removing red leaves default and blue intact.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (filter_path_asn per-VRF refs).
// PREVENTS: named-VRF peer references colliding with or overwriting default.
func TestFilterPathASNIsolatesVRFs(t *testing.T) {
	t.Parallel()

	policySection := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"reject-asn":{"block-def":{"anywhere":["64501"]},"block-red":{"anywhere":["64502"]},"block-blue":{"anywhere":["64503"]}}}}`,
	}
	defSection := sdk.ConfigSection{
		Root: configRootBGP,
		Data: `{"bgp":{"peer":{"192.0.2.2":{"filter":{"import":{"filters":["reject-asn:block-def"]}}}}}}`,
	}
	redSection := sdk.ConfigSection{
		Root:            instanceRootBGP,
		NetworkInstance: "red",
		Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"filter":{"import":{"filters":["reject-asn:block-red"]}}}}}}}}}`,
	}
	blueSection := sdk.ConfigSection{
		Root:            instanceRootBGP,
		NetworkInstance: "blue",
		Data:            `{"network":{"instance":{"blue":{"bgp":{"peer":{"192.0.2.2":{"filter":{"import":{"filters":["reject-asn:block-blue"]}}}}}}}}}`,
	}

	cfg, base, present, err := parseRejectASNSectionsWithBase(nil, []sdk.ConfigSection{policySection, defSection, redSection, blueSection})
	require.NoError(t, err)
	require.True(t, present)

	require.Contains(t, cfg.instanceAttachments, "")
	require.Contains(t, cfg.instanceAttachments, "red")
	require.Contains(t, cfg.instanceAttachments, "blue")
	assert.Contains(t, cfg.instanceAttachments[""], "block-def")
	assert.NotContains(t, cfg.instanceAttachments[""], "block-red")
	assert.Contains(t, cfg.instanceAttachments["red"], "block-red")
	assert.NotContains(t, cfg.instanceAttachments["red"], "block-blue")
	assert.Contains(t, cfg.instanceAttachments["blue"], "block-blue")

	// Removing red via partial reload (only red's empty {} section) drops ONLY
	// red's attachments while preserving default and blue.
	cfgAfter, _, present, err := parseRejectASNSectionsWithBase(base, []sdk.ConfigSection{
		{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`},
	})
	require.NoError(t, err)
	require.True(t, present)
	assert.NotContains(t, cfgAfter.instanceAttachments, "red")
	assert.Contains(t, cfgAfter.instanceAttachments[""], "block-def")
	assert.Contains(t, cfgAfter.instanceAttachments["blue"], "block-blue")

	// Per-VRF reject counter carries network_instance label ("default" vs "red").
	reg := installMetrics(t)
	rejectCounterInInstance("", directionImport, slotTransit).Inc()
	rejectCounterInInstance("red", directionImport, slotTransit).Inc()
	lines := scrapeRejects(t, reg)
	assert.Contains(t, lines, metricRejects+`{direction="import",network_instance="default",position="transit",reason="listed-asn"} 1`)
	assert.Contains(t, lines, metricRejects+`{direction="import",network_instance="red",position="transit",reason="listed-asn"} 1`)
}
