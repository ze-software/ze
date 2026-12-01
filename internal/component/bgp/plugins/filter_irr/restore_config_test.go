// Design: docs/architecture/bgp/filter-irr.md -- effective per-peer IRR settings.
// Related: config.go -- the effective configuration read by the filter.

package filter_irr

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-1 selects the same inherited and overridden references as BGP.
// PREVENTS: a static grouped peer's filtering data being omitted from selection or enforcement.
func TestIRRRestoreEffectivePeerReference(t *testing.T) {
	bgp := map[string]any{
		"group": map[string]any{
			"upstream": map[string]any{
				"session": map[string]any{
					"asn": map[string]any{"remote": "65001"},
					"irr": map[string]any{"as-set": "AS-PROVIDERS"},
				},
				"peer": map[string]any{
					"inherited": map[string]any{},
					"specific": map[string]any{
						"session": map[string]any{
							"asn": map[string]any{"remote": "65002"},
							"irr": map[string]any{"as-set": "AS-CUSTOMER"},
						},
					},
					"disabled": map[string]any{
						"session": map[string]any{"irr": map[string]any{"enable": "disable"}},
					},
				},
			},
		},
	}
	cfg := parseIRRConfig(bgp)
	require.Len(t, cfg.Peers, 3)
	byName := make(map[string]*peerIRRConfig)
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		byName[peer.PeerAddr] = peer
	}
	require.Contains(t, byName, "inherited")
	require.Contains(t, byName, "specific")
	require.Contains(t, byName, "disabled")
	assert.Equal(t, uint32(65001), byName["inherited"].RemoteASN)
	assert.Equal(t, "AS-PROVIDERS", byName["inherited"].ASSet)
	assert.True(t, byName["inherited"].enrolled())
	assert.Equal(t, uint32(65002), byName["specific"].RemoteASN)
	assert.Equal(t, "AS-CUSTOMER", byName["specific"].ASSet)
	assert.True(t, byName["specific"].enrolled())
	assert.False(t, byName["disabled"].enrolled())
}
