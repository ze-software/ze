// VALIDATES: ResolveRIBDistances reads ze-rib-conf.yang defaults (connected=5,
// static=10, ebgp=20, rsvp-te=100, ospf=110, isis=115, ibgp=200), applies explicit
// overrides without mutating the input tree, discovers augmented uint8 leaves,
// rejects invalid values, and returns nil cleanly when rib/distance is absent.
// PREVENTS: Duplicated hardcoded administrative distance tables drifting from
// ze-rib-conf.yang and sysrib.
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/sysrib/yang"
)

// TestResolveRIBDistancesDefaultsAndOverrides verifies YANG schema defaults,
// explicit overrides, immutability of input trees, augmented leaves, invalid
// values, and clean absence handling when ze-rib-conf is not linked.
func TestResolveRIBDistancesDefaultsAndOverrides(t *testing.T) {
	wantDefaults := map[string]uint8{
		"connected": 5,
		"static":    10,
		"ebgp":      20,
		"rsvp-te":   100,
		"ospf":      110,
		"isis":      115,
		"ibgp":      200,
	}

	schema, err := YANGSchema()
	require.NoError(t, err)

	for _, tc := range []struct {
		name   string
		tree   map[string]any
		schema *Schema
	}{
		{name: "nil tree with explicit schema", tree: nil, schema: schema},
		{name: "empty tree with nil schema", tree: map[string]any{}, schema: nil},
		{name: "unrelated section only", tree: map[string]any{"other": map[string]any{}}, schema: schema},
		{name: "empty rib container", tree: map[string]any{"rib": map[string]any{}}, schema: schema},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, resolveErr := ResolveRIBDistances(tc.tree, tc.schema)
			require.NoError(t, resolveErr)
			assert.Equal(t, wantDefaults, got)
		})
	}

	t.Run("explicit overrides keep remaining defaults and do not mutate caller tree", func(t *testing.T) {
		distInput := map[string]any{
			"connected": 0,
			"ebgp":      float64(30),
			"isis":      "90",
			"ibgp":      uint8(255),
		}
		tree := map[string]any{
			"rib": map[string]any{
				"distance": distInput,
			},
		}
		got, resolveErr := ResolveRIBDistances(tree, schema)
		require.NoError(t, resolveErr)
		assert.Equal(t, map[string]uint8{
			"connected": 0,
			"static":    10,
			"ebgp":      30,
			"rsvp-te":   100,
			"ospf":      110,
			"isis":      90,
			"ibgp":      255,
		}, got)
		assert.Len(t, distInput, 4, "ResolveRIBDistances must not mutate the caller's distance map")
	})

	t.Run("augmented leaf under rib/distance is discovered from schema", func(t *testing.T) {
		custom := NewSchema()
		custom.Define("rib", Container(
			Field("distance", Container(
				Field("ospf", LeafWithDefault(TypeUint16, "110")),
				Field("custom-proto", LeafWithDefault(TypeUint16, "42")),
			)),
		))
		got, resolveErr := ResolveRIBDistances(map[string]any{}, custom)
		require.NoError(t, resolveErr)
		assert.Equal(t, map[string]uint8{
			"ospf":         110,
			"custom-proto": 42,
		}, got)
	})

	t.Run("rib/distance absent from schema returns empty map without error", func(t *testing.T) {
		minimal := NewSchema()
		got, resolveErr := ResolveRIBDistances(map[string]any{}, minimal)
		require.NoError(t, resolveErr)
		assert.Empty(t, got)
	})

	t.Run("invalid values fail closed", func(t *testing.T) {
		invalidCases := []struct {
			name string
			tree map[string]any
		}{
			{
				name: "rib is not an object",
				tree: map[string]any{"rib": "bad"},
			},
			{
				name: "distance is not an object",
				tree: map[string]any{"rib": map[string]any{"distance": "bad"}},
			},
			{
				name: "out of range above 255",
				tree: map[string]any{"rib": map[string]any{"distance": map[string]any{"ospf": 256}}},
			},
			{
				name: "negative distance",
				tree: map[string]any{"rib": map[string]any{"distance": map[string]any{"connected": -1}}},
			},
			{
				name: "fractional float",
				tree: map[string]any{"rib": map[string]any{"distance": map[string]any{"ospf": 10.5}}},
			},
			{
				name: "non-numeric string",
				tree: map[string]any{"rib": map[string]any{"distance": map[string]any{"ospf": "high"}}},
			},
		}
		for _, tc := range invalidCases {
			t.Run(tc.name, func(t *testing.T) {
				_, resolveErr := ResolveRIBDistances(tc.tree, schema)
				require.Error(t, resolveErr)
			})
		}
	})
}
