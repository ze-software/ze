package filter_prefix

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/policy"
)

// TestMatchesPrefix verifies pure-data prefix-list membership matching across
// IPv4 and IPv6, exact-match defaults, ge-only, le-only, multi-entry OR, and
// cross-family exclusion.
//
// VALIDATES: Membership returns true iff any entry contains the route prefix
// within its [ge, le] bounds and matching address family.
// PREVENTS: Wrong subnet inclusion logic, off-by-one ge/le, IPv4/IPv6 confusion.
//
// RFC requirement: RFC4632-5.3-1 positive -- an entry holds a prefix and its length: 10.0.0.0/8 matches the route 10.0.0.0/8, and with the bounds 16 to 24 it matches 10.1.0.0/20.
// RFC requirement: RFC4632-5.3-1 negative -- the length is judged: 10.0.0.0/8 without bounds does not match 10.1.0.0/16, and with the bounds 16 to 24 it matches neither a /25 nor a /15.
func TestMatchesPrefix(t *testing.T) {
	mk := func(p string, ge, le any) policy.PrefixEntry {
		t.Helper()
		entry, err := policy.ParsePrefixBounds(p, ge, le)
		if err != nil {
			t.Fatalf("ParsePrefixBounds(%q, %v, %v): %v", p, ge, le, err)
		}
		return entry
	}

	tests := []struct {
		name    string
		entries []policy.PrefixEntry
		route   string
		want    bool
	}{
		{
			name:    "in_range_match",
			entries: []policy.PrefixEntry{mk("10.0.0.0/8", 16, 24)},
			route:   "10.1.0.0/20",
			want:    true,
		},
		{
			name:    "too_specific_no_match",
			entries: []policy.PrefixEntry{mk("10.0.0.0/8", 16, 24)},
			route:   "10.1.0.0/25",
			want:    false,
		},
		{
			name:    "too_general_no_match",
			entries: []policy.PrefixEntry{mk("10.0.0.0/8", 16, 24)},
			route:   "10.0.0.0/15",
			want:    false,
		},
		{
			name:    "exact_default_matches_exact",
			entries: []policy.PrefixEntry{mk("10.0.0.0/8", nil, nil)},
			route:   "10.0.0.0/8",
			want:    true,
		},
		{
			name:    "exact_default_rejects_subnet",
			entries: []policy.PrefixEntry{mk("10.0.0.0/8", nil, nil)},
			route:   "10.1.0.0/16",
			want:    false,
		},
		{
			name: "multi_entry_or_second_matches",
			entries: []policy.PrefixEntry{
				mk("0.0.0.0/0", nil, 7),
				mk("0.0.0.0/0", 25, nil),
			},
			route: "192.0.2.0/25",
			want:  true,
		},
		{
			name: "multi_entry_or_middle_misses",
			entries: []policy.PrefixEntry{
				mk("0.0.0.0/0", nil, 7),
				mk("0.0.0.0/0", 25, nil),
			},
			route: "192.0.2.0/24",
			want:  false,
		},
		{
			name:    "no_entry_matches",
			entries: []policy.PrefixEntry{mk("10.0.0.0/8", 8, 8)},
			route:   "192.168.0.0/24",
			want:    false,
		},
		{
			name:    "ipv4_match",
			entries: []policy.PrefixEntry{mk("172.16.0.0/12", 12, 24)},
			route:   "172.16.5.0/24",
			want:    true,
		},
		{
			name:    "ipv6_match",
			entries: []policy.PrefixEntry{mk("2001:db8::/32", 32, 48)},
			route:   "2001:db8:1::/48",
			want:    true,
		},
		{
			name:    "ge_zero_default_route",
			entries: []policy.PrefixEntry{mk("0.0.0.0/0", 0, 32)},
			route:   "0.0.0.0/0",
			want:    true,
		},
		{
			name:    "le_128_ipv6_host",
			entries: []policy.PrefixEntry{mk("2001:db8::/32", 32, 128)},
			route:   "2001:db8::1/128",
			want:    true,
		},
		{
			name:    "cross_family_no_match",
			entries: []policy.PrefixEntry{mk("10.0.0.0/8", 8, 32)},
			route:   "::1/128",
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			route := netip.MustParsePrefix(tt.route)
			got := matchesPrefix(tt.entries, route)
			if got != tt.want {
				t.Errorf("matchesPrefix(%s) = %v, want %v", tt.route, got, tt.want)
			}
			pl := &prefixList{name: tt.name, entries: tt.entries}
			if pl.Matches(route) != tt.want {
				t.Errorf("prefixList.Matches(%s) = %v, want %v", tt.route, pl.Matches(route), tt.want)
			}
		})
	}
}
