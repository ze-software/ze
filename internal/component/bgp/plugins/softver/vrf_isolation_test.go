// Design: docs/architecture/wire/capabilities.md -- per-VRF software-version capability isolation
// Related: softver.go -- softverCapabilityExtractor

package softver

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestSoftverIsolatesVRFs verifies that overlapping peer IP 192.0.2.2 in
// default, red, and blue receives distinct software-version CapabilityDecls
// stamped with each section's NetworkInstance, and that removing red leaves
// default and blue intact.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (softver per-VRF capabilities).
// PREVENTS: cross-VRF bleed or dropped NetworkInstance on capability code 75.
func TestSoftverIsolatesVRFs(t *testing.T) {
	t.Parallel()

	sections := []sdk.ConfigSection{
		{
			Root: configRootBGP,
			Data: `{"bgp":{"peer":{"192.0.2.2":{"session":{"capability":{"software-version":{"mode":"enable","encoding":"draft"}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "red",
			Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"session":{"capability":{"software-version":{"mode":"enable","encoding":"legacy"}}}}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Data:            `{"network":{"instance":{"blue":{"bgp":{"peer":{"192.0.2.2":{"session":{"capability":{"software-version":{"mode":"disable"}}}}}}}}}}`,
		},
	}

	decl, err := softverCapabilities(sections)
	require.NoError(t, err)
	decls := decl.Capabilities
	require.Len(t, decls, 2)

	byInst := make(map[string]sdk.CapabilityDecl, len(decls))
	for _, d := range decls {
		assert.Equal(t, uint8(softverCapCode), d.Code)
		assert.Equal(t, []string{"192.0.2.2"}, d.Peers)
		byInst[d.NetworkInstance] = d
	}
	require.Contains(t, byInst, "")
	require.Contains(t, byInst, "red")
	assert.NotContains(t, byInst, "blue", "blue disabled software-version and must not inherit default or red")
	assert.Equal(t, encodeValue(valueEncodingDraft), byInst[""].Payload)
	assert.Equal(t, encodeValue(valueEncodingLegacy), byInst["red"].Payload)
	assert.NotEqual(t, byInst[""].Payload, byInst["red"].Payload)

	// Removing red via empty {} section leaves default untouched and blue suppressed.
	declAfter, err := softverCapabilities([]sdk.ConfigSection{
		sections[0],
		{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`},
		sections[2],
	})
	require.NoError(t, err)
	declsAfter := declAfter.Capabilities
	require.Len(t, declsAfter, 1)
	assert.Equal(t, "", declsAfter[0].NetworkInstance)
	assert.Equal(t, encodeValue(valueEncodingDraft), declsAfter[0].Payload)
}
