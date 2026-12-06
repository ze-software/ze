// Design: docs/architecture/plugin/rib-storage-design.md -- AS-number notation in bgp.aggregate configuration
// Related: aggregate.go -- parseAggregateConfig, parseAggregateSpeaker, parseAggregateRule, parseAggregateASN
// Related: config_tx.go -- parseRIBConfig

package rib

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestParseAggregateASNReadsEveryNotation proves aggregate configuration parses
// local AS and brief-origin-as through asn.Parse for every RFC 5396 spelling
// (asplain, asdot, and asdot+) as well as JSON numbers, and rejects malformed
// or out-of-range inputs.
//
// VALIDATES: parseAggregateASN and parseRIBConfig accept asplain, asdot,
// asdot+, and valid JSON numbers for bgp.session.asn.local and
// bgp.aggregate.brief-origin-as, and reject invalid or zero brief-origin-as
// values.
// PREVENTS: a private 32-bit decimal parser drifting from RFC 5396 spellings or
// silently accepting malformed AS numbers in aggregate config.
func TestParseAggregateASNReadsEveryNotation(t *testing.T) {
	validCases := []struct {
		name  string
		input any
		want  uint32
	}{
		{name: "asplain 2-byte", input: "65000", want: 65000},
		{name: "asplain 4-byte", input: "65546", want: 65546},
		{name: "asplain max", input: "4294967295", want: 4294967295},
		{name: "asdot 4-byte", input: "1.10", want: 65546},
		{name: "asdot max", input: "65535.65535", want: 4294967295},
		{name: "asdot+ 2-byte", input: "0.65000", want: 65000},
		{name: "json number", input: float64(65546), want: 65546},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseAggregateASN(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	invalidCases := []struct {
		name  string
		input any
	}{
		{name: "asplain overflow", input: "4294967296"},
		{name: "asdot high overflow", input: "65536.0"},
		{name: "asdot low overflow", input: "1.65536"},
		{name: "negative string", input: "-1"},
		{name: "empty string", input: ""},
		{name: "non-numeric", input: "not-an-asn"},
		{name: "negative float", input: float64(-1)},
		{name: "overflow float", input: float64(4294967296)},
		{name: "fractional float", input: 1.5},
		{name: "unsupported type", input: true},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseAggregateASN(tc.input)
			require.Error(t, err)
		})
	}

	// End-to-end config delivery path through parseRIBConfig with asdot and asdot+ spellings.
	const aggPrefix = "203.0.113.0/24"
	raw, err := json.Marshal(map[string]any{
		"bgp": map[string]any{
			"router-id": "198.51.100.1",
			"session":   map[string]any{"asn": map[string]any{"local": "1.10"}},
			"aggregate": map[string]any{
				aggPrefix: map[string]any{
					"prefix":          aggPrefix,
					"brief-origin-as": "1.20",
				},
			},
		},
	})
	require.NoError(t, err)

	cfg, hasBGP, err := parseRIBConfig([]sdk.ConfigSection{{Root: "bgp", Data: string(raw)}})
	require.NoError(t, err)
	require.True(t, hasBGP)
	require.Equal(t, uint32(65546), cfg.aggregates.Speaker.LocalAS)
	require.Len(t, cfg.aggregates.Rules, 1)
	require.True(t, cfg.aggregates.Rules[0].HasBriefOriginAS)
	require.Equal(t, uint32(65556), cfg.aggregates.Rules[0].BriefOriginAS)

	// Zero brief-origin-as must be rejected in every RFC 5396 spelling.
	for _, zeroASN := range []any{"0", "0.0", float64(0)} {
		badRaw, marshalErr := json.Marshal(map[string]any{
			"bgp": map[string]any{
				"router-id": "198.51.100.1",
				"session":   map[string]any{"asn": map[string]any{"local": "0.65000"}},
				"aggregate": map[string]any{
					aggPrefix: map[string]any{
						"prefix":          aggPrefix,
						"brief-origin-as": zeroASN,
					},
				},
			},
		})
		require.NoError(t, marshalErr)
		_, _, parseErr := parseRIBConfig([]sdk.ConfigSection{{Root: "bgp", Data: string(badRaw)}})
		require.Error(t, parseErr, "brief-origin-as %v must be refused", zeroASN)
	}
}
