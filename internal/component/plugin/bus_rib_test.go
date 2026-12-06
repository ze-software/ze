// Design: docs/architecture/api/architecture.md -- unit tests for BusRIBConfig parsing, validation, cloning, and equality
// Related: bus_config.go -- BusRIBConfig, BusBlock, ParseBusBlockFromMap, ExtractBusConfigFromMap

package plugin

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestBusRIBConfigParseCloneEqual verifies BusRIBConfig parsing, value methods,
// cloning, and BusBlockEqual semantics.
//
// VALIDATES: ParseBusBlockFromMap and ExtractBusConfigFromMap parse explicit
// rib to/from settings on endpoints and participants; BusRIBConfig value
// methods distinguish unset from enable/disable; Clone and BusBlockEqual
// preserve and compare RIB settings.
// PREVENTS: Dropping rib blocks during map extraction or collapsing omitted rib
// directions into explicit values.
func TestBusRIBConfigParseCloneEqual(t *testing.T) {
	raw := map[string]any{
		"bus": map[string]any{
			"endpoint": map[string]any{
				"script-a": map[string]any{
					"rib": map[string]any{
						"to":   "disable",
						"from": "enable",
					},
				},
			},
			"participant": map[string]any{
				"/bgp/peer/p1": map[string]any{
					"rib": map[string]any{
						"from": "disable",
					},
				},
			},
		},
	}

	cfg, err := ExtractBusConfigFromMap(raw)
	require.NoError(t, err)

	ep := cfg.Endpoints["script-a"]
	assert.False(t, ep.IsEmpty())
	assert.False(t, ep.RIB.IsEmpty())
	assert.Equal(t, BusRIBDisable, ep.RIB.To)
	assert.Equal(t, BusRIBEnable, ep.RIB.From)
	assert.True(t, ep.RIB.ToDisabled())
	assert.False(t, ep.RIB.FromDisabled())

	peer := cfg.Participants["/bgp/peer/p1"].Block
	assert.False(t, peer.IsEmpty())
	assert.Empty(t, peer.RIB.To)
	assert.Equal(t, BusRIBDisable, peer.RIB.From)
	assert.False(t, peer.RIB.ToDisabled())
	assert.True(t, peer.RIB.FromDisabled())

	cloned := ep.Clone()
	assert.True(t, BusBlockEqual(ep, cloned))
	cloned.RIB.From = BusRIBDisable
	assert.False(t, BusBlockEqual(ep, cloned))
	assert.False(t, ep.RIB.Equal(cloned.RIB))

	// Empty rib container stays empty so omitted directions are never invented.
	emptyBlock, err := ParseBusBlockFromMap(map[string]any{"rib": map[string]any{}}, "bus > endpoint empty")
	require.NoError(t, err)
	assert.True(t, emptyBlock.IsEmpty())
	assert.True(t, emptyBlock.RIB.IsEmpty())
}

// TestParseBusRIBRefusesInvalidInput verifies that ParseBusBlockFromMap refuses
// malformed rib containers, unknown keys, and invalid direction values with an
// operator error naming the fix.
//
// VALIDATES: Invalid rib blocks fail closed with an *opererr.Error carrying a
// concrete fix.
// PREVENTS: Silent ignoring of typos or invalid values inside bus rib blocks.
func TestParseBusRIBRefusesInvalidInput(t *testing.T) {
	cases := []struct {
		name string
		raw  map[string]any
		want string
	}{
		{
			name: "non-container rib",
			raw:  map[string]any{"rib": "disable"},
			want: "rib",
		},
		{
			name: "invalid to value",
			raw:  map[string]any{"rib": map[string]any{"to": "yes"}},
			want: "rib > to",
		},
		{
			name: "invalid from value",
			raw:  map[string]any{"rib": map[string]any{"from": "off"}},
			want: "rib > from",
		},
		{
			name: "non-string to value",
			raw:  map[string]any{"rib": map[string]any{"to": true}},
			want: "rib > to",
		},
		{
			name: "unknown rib key",
			raw:  map[string]any{"rib": map[string]any{"direction": "both"}},
			want: "direction",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseBusBlockFromMap(tc.raw, "bus > endpoint sample")
			require.Error(t, err)
			opErr, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "refusal must be an *opererr.Error")
			assert.Contains(t, opErr.Error(), tc.want)
			assert.NotEmpty(t, opErr.Fix())
		})
	}
}
