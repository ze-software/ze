// Design: docs/architecture/wire/capabilities.md -- per-VRF LLNH capability isolation
// Related: llnh.go -- llnhCapabilityExtractor and refuseLinkLocalCapabilityWithoutAddressSections

package llnh

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestLLNHIsolatesVRFs verifies that overlapping peer IP 192.0.2.2 in default,
// red, and blue receives distinct LLNH CapabilityDecls stamped with each
// section's NetworkInstance, removing red leaves default/blue intact, and an
// invalid LLNH peer in red refuses with a network instance red message.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (llnh per-VRF capabilities).
// PREVENTS: cross-VRF bleed or silent validation skip in named VRFs.
func TestLLNHIsolatesVRFs(t *testing.T) {
	t.Parallel()

	sections := []sdk.ConfigSection{
		{
			Root: configRootBGP,
			Data: `{"bgp":{"peer":{"192.0.2.2":{"session":{"link-local":"fe80::1","capability":{"link-local-nexthop":"enable"}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "red",
			Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"session":{"link-local":"fe80::2","capability":{"link-local-nexthop":"enable"}}}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Data:            `{"network":{"instance":{"blue":{"bgp":{"peer":{"192.0.2.2":{"session":{"link-local":"fe80::3","capability":{"link-local-nexthop":"enable"}}}}}}}}}`,
		},
	}

	require.NoError(t, refuseLinkLocalCapabilityWithoutAddressSections(sections))

	decl, err := llnhCapabilities(sections)
	require.NoError(t, err)
	decls := decl.Capabilities
	require.Len(t, decls, 3)

	seen := make(map[string]bool, len(decls))
	for _, d := range decls {
		assert.Equal(t, uint8(llnhCapCode), d.Code)
		assert.Equal(t, []string{"192.0.2.2"}, d.Peers)
		seen[d.NetworkInstance] = true
	}
	assert.True(t, seen[""])
	assert.True(t, seen["red"])
	assert.True(t, seen["blue"])

	// Removing red leaves default and blue intact.
	declAfter, err := llnhCapabilities([]sdk.ConfigSection{
		sections[0],
		{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`},
		sections[2],
	})
	require.NoError(t, err)
	declsAfter := declAfter.Capabilities
	require.Len(t, declsAfter, 2)
	for _, d := range declsAfter {
		assert.NotEqual(t, "red", d.NetworkInstance)
	}

	// Refusal in red names network instance red.
	badRed := []sdk.ConfigSection{
		{
			Root:            instanceRootBGP,
			NetworkInstance: "red",
			Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"session":{"capability":{"link-local-nexthop":"enable"}}}}}}}}}`,
		},
	}
	err = refuseLinkLocalCapabilityWithoutAddressSections(badRed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red")
}
