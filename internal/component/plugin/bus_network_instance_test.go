package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestParseBusConfigNetworkInstance verifies that ParseBusConfigFromMap
// extracts bus > endpoint > network-instance into BusConfig.EndpointInstances,
// clones it cleanly, and rejects empty or non-string values with an operator
// error.
//
// VALIDATES: spec-vrf-4e-1-bgp-vrf-foundation AC-5 (bus endpoint VRF pin AST).
// PREVENTS: silent loss of endpoint network-instance pinning in BusConfig.
func TestParseBusConfigNetworkInstance(t *testing.T) {
	cfg, err := ParseBusConfigFromMap(map[string]any{
		"endpoint": map[string]any{
			"exabgp-red": map[string]any{
				"network-instance": "red",
			},
			"unpinned": map[string]any{},
		},
	})
	require.NoError(t, err)
	assert.False(t, cfg.IsEmpty())
	assert.Equal(t, map[string]string{"exabgp-red": "red"}, cfg.EndpointInstances)

	cloned := cfg.Clone()
	cloned.EndpointInstances["exabgp-red"] = "blue"
	assert.Equal(t, "red", cfg.EndpointInstances["exabgp-red"])

	t.Run("empty_refused", func(t *testing.T) {
		_, err := ParseBusConfigFromMap(map[string]any{
			"endpoint": map[string]any{
				"exabgp-red": map[string]any{
					"network-instance": "",
				},
			},
		})
		require.Error(t, err)
		var opErr *opererr.Error
		require.ErrorAs(t, err, &opErr)
		assert.NotEmpty(t, opErr.Fix())
	})

	t.Run("non_string_refused", func(t *testing.T) {
		_, err := ParseBusConfigFromMap(map[string]any{
			"endpoint": map[string]any{
				"exabgp-red": map[string]any{
					"network-instance": 42,
				},
			},
		})
		require.Error(t, err)
		var opErr *opererr.Error
		require.ErrorAs(t, err, &opErr)
		assert.NotEmpty(t, opErr.Fix())
	})
}
