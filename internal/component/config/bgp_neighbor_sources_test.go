// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- the neighbor set CoPP derives from the bgp section
// Overview: bgp_neighbor_sources.go -- BGPNeighborSources, the code under test

package config

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/policygroup"
)

// bgpSectionFromJSON decodes a bgp body in the shape the plugin SDK delivers,
// so the test reads what CoPP reads rather than a hand-built Go map.
func bgpSectionFromJSON(t *testing.T, body string) map[string]any {
	t.Helper()

	var bgp map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &bgp))
	return bgp
}

// TestNeighborSourcesFromBGPSection proves the one reader of
// `connection > remote` answers every source a configured neighbor may
// connect from: static IPv4, IPv6 and link-local peers as host prefixes,
// standalone and grouped, and a dynamic group's ranges as written.
//
// VALIDATES: BGPNeighborSources over a section holding each kind of source.
// PREVENTS: a CoPP neighbor set that drops a real peer's SYN because the set
// was built by a second reader that disagrees with the BGP parse.
func TestNeighborSourcesFromBGPSection(t *testing.T) {
	bgp := bgpSectionFromJSON(t, `{
		"peer": {
			"v4": {"connection": {"remote": {"ip": "192.0.2.1"}}},
			"v6": {"connection": {"remote": {"ip": "2001:db8::1"}}},
			"ll": {"connection": {"remote": {"ip": "fe80::1%eth0"}}}
		},
		"group": {
			"static": {"peer": {"member": {"connection": {"remote": {"ip": "198.51.100.7"}}}}},
			"inherit": {"connection": {"remote": {"ip": "203.0.113.9"}}, "peer": {"only": {}}},
			"dyn": {
				"connection": {"remote": {"ip": "dynamic", "range": ["10.10.0.0/16", "2001:db8:100::/48"], "connect": "false"}}
			},
			"dyn-one": {"connection": {"remote": {"ip": "dynamic", "range": "172.16.0.0/12", "connect": "false"}}}
		}
	}`)

	got, err := BGPNeighborSources(bgp, policygroup.Lookup{})
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("10.10.0.0/16"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.0.2.1/32"),
		netip.MustParsePrefix("198.51.100.7/32"),
		netip.MustParsePrefix("203.0.113.9/32"),
		netip.MustParsePrefix("2001:db8::1/128"),
		netip.MustParsePrefix("2001:db8:100::/48"),
		netip.MustParsePrefix("fe80::1/128"),
	}, got)
}

// TestNeighborSourcesEmptySection keeps an empty answer distinct from a
// failure: a bgp section with no peer and no group names no neighbor, and
// that is a valid set, not an error.
func TestNeighborSourcesEmptySection(t *testing.T) {
	got, err := BGPNeighborSources(bgpSectionFromJSON(t, `{"router-id": "192.0.2.254"}`), policygroup.Lookup{})
	require.NoError(t, err)
	assert.Empty(t, got)
}

// TestNeighborSourcesRefusesWhatTheParseRefuses proves the reader never
// answers a set for a section the BGP parse rejects, so it cannot omit a
// neighbor the parse would accept: each case names the source it refused.
func TestNeighborSourcesRefusesWhatTheParseRefuses(t *testing.T) {
	cases := map[string]struct {
		body string
		want string
	}{
		"missing ip":      {`{"peer": {"p": {"connection": {"remote": {}}}}}`, "bgp/peer p: missing required connection > remote > ip"},
		"dynamic on peer": {`{"peer": {"p": {"connection": {"remote": {"ip": "dynamic"}}}}}`, "bgp/peer p: ip dynamic is only valid at group level"},
		"bad ip":          {`{"peer": {"p": {"connection": {"remote": {"ip": "not-an-ip"}}}}}`, `bgp/peer p: invalid remote ip "not-an-ip"`},
		"bad range":       {`{"group": {"g": {"connection": {"remote": {"ip": "dynamic", "range": ["10.0.0.0/33"]}}}}}`, `bgp/group g: bgp group g connection remote range member "10.0.0.0/33" is not an IPv4 or IPv6 address or prefix`},
		"no range":        {`{"group": {"g": {"connection": {"remote": {"ip": "dynamic"}}}}}`, "bgp/group g: ip dynamic requires at least one range"},
		"grouped missing": {`{"group": {"g": {"peer": {"m": {}}}}}`, "bgp/group g peer m: missing required connection > remote > ip"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := BGPNeighborSources(bgpSectionFromJSON(t, tc.body), policygroup.Lookup{})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestBGPRemoteRangesGroup proves BGPRemoteRanges and BGPNeighborSources
// expand policy address-groups (both families, invert yes, bare hosts,
// deduplicated unique prefixes preserving distinct prefix lengths), keep
// empty standby beside a literal, and treat explicit nobody and empty
// complements as valid dormant templates with zero eligible ranges.
//
// VALIDATES: AC-6, AC-13, AC-16, AC-17 on BGPRemoteRanges and BGPNeighborSources.
// PREVENTS: silent skipping of @group references, collapsing distinct prefix
// lengths needed for longest-match selection, or emitting a wildcard for none.
func TestBGPRemoteRangesGroup(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"branches": map[string]any{
				"cidr": []any{"10.20.0.0/16", "2001:db8:20::/48", "10.20.0.0/16", "192.0.2.9", "2001:db8::9"},
			},
			"standby": map[string]any{},
			"quarantine": map[string]any{
				"cidr": []any{"none"},
			},
			"empty-cover": map[string]any{
				"cidr":   []any{"0.0.0.0/0"},
				"invert": "yes",
			},
			"outside-half": map[string]any{
				"cidr":   []any{"0.0.0.0/1"},
				"invert": "yes",
			},
		},
	})

	t.Run("group both families bare hosts and overlap preservation", func(t *testing.T) {
		res, err := BGPRemoteRanges("branches", map[string]any{
			"range": []any{"@branches", "10.20.1.0/24"},
		}, groups)
		require.NoError(t, err)
		assert.True(t, res.Present)
		assert.False(t, res.Dormant())
		assert.Equal(t, []netip.Prefix{
			netip.MustParsePrefix("10.20.0.0/16"),
			netip.MustParsePrefix("10.20.1.0/24"),
			netip.MustParsePrefix("192.0.2.9/32"),
			netip.MustParsePrefix("2001:db8::9/128"),
			netip.MustParsePrefix("2001:db8:20::/48"),
		}, res.Ranges)
	})

	t.Run("inverted group complements into disjoint prefixes", func(t *testing.T) {
		res, err := BGPRemoteRanges("inv", map[string]any{
			"range": []any{"@outside-half"},
		}, groups)
		require.NoError(t, err)
		assert.True(t, res.Present)
		assert.False(t, res.Dormant())
		assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("128.0.0.0/1")}, res.Ranges)
	})

	t.Run("standby empty group beside literal admits literal", func(t *testing.T) {
		res, err := BGPRemoteRanges("mixed", map[string]any{
			"range": []any{"@standby", "10.20.0.0/16"},
		}, groups)
		require.NoError(t, err)
		assert.True(t, res.Present)
		assert.False(t, res.Dormant())
		assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.20.0.0/16")}, res.Ranges)
	})

	for name, rawRange := range map[string]any{
		"literal none":       []any{"none"},
		"quarantine group":   []any{"@quarantine"},
		"empty complement":   []any{"@empty-cover"},
		"standby plus none":  []any{"@standby", "@quarantine"},
		"scalar none string": "none",
	} {
		t.Run("dormant "+name, func(t *testing.T) {
			res, err := BGPRemoteRanges("dormant", map[string]any{"range": rawRange}, groups)
			require.NoError(t, err)
			assert.True(t, res.Present)
			assert.True(t, res.Dormant())
			assert.Empty(t, res.Ranges)
		})
	}

	t.Run("BGPNeighborSources includes group ranges and keeps dormant template empty", func(t *testing.T) {
		bgp := bgpSectionFromJSON(t, `{
			"peer": {"static1": {"connection": {"remote": {"ip": "198.51.100.1"}}}},
			"group": {
				"branches": {"connection": {"remote": {"ip": "dynamic", "range": ["@branches"], "connect": "false"}}},
				"paused": {"connection": {"remote": {"ip": "dynamic", "range": ["@quarantine"], "connect": "false"}}},
				"empty-inv": {"connection": {"remote": {"ip": "dynamic", "range": ["@empty-cover"], "connect": "false"}}}
			}
		}`)
		got, err := BGPNeighborSources(bgp, groups)
		require.NoError(t, err)
		assert.Equal(t, []netip.Prefix{
			netip.MustParsePrefix("10.20.0.0/16"),
			netip.MustParsePrefix("192.0.2.9/32"),
			netip.MustParsePrefix("198.51.100.1/32"),
			netip.MustParsePrefix("2001:db8::9/128"),
			netip.MustParsePrefix("2001:db8:20::/48"),
		}, got)
	})
}

// TestBGPRemoteRangesEmptyGroup proves BGPRemoteRanges refuses empty groups
// alone, host bits with canonical repair, mixed literal none, missing groups,
// undelivered policy sections, and malformed non-string member values.
//
// VALIDATES: AC-7, AC-13, AC-16, AC-17 refusal paths on BGPRemoteRanges.
// PREVENTS: empty placeholders, masked host bits, or undelivered policy
// sections silently resolving to an empty or altered dynamic range set.
func TestBGPRemoteRangesEmptyGroup(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"empty": map[string]any{},
		},
	})

	cases := []struct {
		name      string
		remote    map[string]any
		lookup    policygroup.Lookup
		wantParts []string
	}{
		{
			name:      "only empty group",
			remote:    map[string]any{"range": []any{"@empty"}},
			lookup:    groups,
			wantParts: []string{"@empty", "set policy address-group empty cidr"},
		},
		{
			name:      "written empty list",
			remote:    map[string]any{"range": []any{}},
			lookup:    groups,
			wantParts: []string{"empty list", "bgp group g connection remote range"},
		},
		{
			name:      "ipv4 host bits",
			remote:    map[string]any{"range": []any{"198.51.100.7/24"}},
			lookup:    groups,
			wantParts: []string{"host bits", "198.51.100.0/24", "delete bgp group g connection remote range 198.51.100.7/24, then set bgp group g connection remote range 198.51.100.0/24"},
		},
		{
			name:      "ipv6 host bits",
			remote:    map[string]any{"range": []any{"2001:db8::7/64"}},
			lookup:    groups,
			wantParts: []string{"host bits", "2001:db8::/64", "delete bgp group g connection remote range 2001:db8::7/64, then set bgp group g connection remote range 2001:db8::/64"},
		},
		{
			name:      "covered ipv4 host bits suggests delete only",
			remote:    map[string]any{"range": []any{"198.51.100.0/24", "198.51.100.7/24"}},
			lookup:    groups,
			wantParts: []string{"host bits", "delete bgp group g connection remote range 198.51.100.7/24"},
		},
		{
			name:      "none beside other members",
			remote:    map[string]any{"range": []any{"none", "10.20.0.0/16"}},
			lookup:    groups,
			wantParts: []string{"none beside other members"},
		},
		{
			name:      "unknown group with empty policy root",
			remote:    map[string]any{"range": []any{"@missing"}},
			lookup:    policygroup.FromSection(map[string]any{}),
			wantParts: []string{"@missing", "no address group missing is defined"},
		},
		{
			name:      "group reference without delivered policy section",
			remote:    map[string]any{"range": []any{"@empty"}},
			lookup:    policygroup.Lookup{},
			wantParts: []string{"policy section was not delivered"},
		},
		{
			name:      "non-string element refused rather than skipped",
			remote:    map[string]any{"range": []any{"10.20.0.0/16", 42}},
			lookup:    groups,
			wantParts: []string{"invalid address members"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BGPRemoteRanges("g", tc.remote, tc.lookup)
			require.Error(t, err)
			for _, part := range tc.wantParts {
				assert.Contains(t, err.Error(), part)
			}
			if tc.name == "covered ipv4 host bits suggests delete only" {
				assert.NotContains(t, err.Error(), "then set")
			}
		})
	}
}
