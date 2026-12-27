// Design: docs/architecture/wire/capabilities.md -- per-VRF hostname capability isolation
// Related: hostname.go -- hostnameCapabilityExtractor

package hostname

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestHostnameIsolatesVRFs verifies that overlapping peer IP 192.0.2.2 in
// default, red, and blue receives distinct hostname CapabilityDecls stamped
// with each section's NetworkInstance, and that removing red leaves default
// and blue intact.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (hostname per-VRF capabilities).
// PREVENTS: cross-VRF bleed or dropped NetworkInstance on capability code 73.
func TestHostnameIsolatesVRFs(t *testing.T) {
	t.Parallel()

	sections := []sdk.ConfigSection{
		{
			Root: configRootBGP,
			Data: `{"bgp":{"peer":{"192.0.2.2":{"session":{"capability":{"hostname":{"name":"def-host","domain":"def.example"}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "red",
			Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"session":{"capability":{"hostname":{"name":"red-host","domain":"red.example"}}}}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Data:            `{"network":{"instance":{"blue":{"bgp":{"peer":{"192.0.2.2":{"session":{"capability":{"hostname":{"name":"blue-host","domain":"blue.example"}}}}}}}}}}`,
		},
	}

	decl, err := hostnameCapabilities(sections)
	require.NoError(t, err)
	decls := decl.Capabilities
	require.Len(t, decls, 3)

	byInst := make(map[string]sdk.CapabilityDecl, len(decls))
	for _, d := range decls {
		assert.Equal(t, uint8(fqdnCapCode), d.Code)
		assert.Equal(t, []string{"192.0.2.2"}, d.Peers)
		byInst[d.NetworkInstance] = d
	}
	require.Contains(t, byInst, "")
	require.Contains(t, byInst, "red")
	require.Contains(t, byInst, "blue")
	assert.NotEqual(t, byInst[""].Payload, byInst["red"].Payload)
	assert.NotEqual(t, byInst["red"].Payload, byInst["blue"].Payload)

	// Removing red via empty {} section leaves default and blue untouched.
	afterRemove := []sdk.ConfigSection{
		sections[0],
		{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`},
		sections[2],
	}
	declAfter, err := hostnameCapabilities(afterRemove)
	require.NoError(t, err)
	declsAfter := declAfter.Capabilities
	require.Len(t, declsAfter, 2)
	for _, d := range declsAfter {
		assert.NotEqual(t, "red", d.NetworkInstance)
	}
}
