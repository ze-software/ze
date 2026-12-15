package copp

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	policycomp "github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestCoppParseConfig(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"100/second","burst":"20"}}}`
	policy, found, err := parseCoppConfig(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found {
		t.Fatal("expected config to be found")
	}
	limit := policy.RateLimit
	if limit == nil {
		t.Fatal("RateLimit = nil, want the configured rate")
	}
	if limit.Rate != 100 {
		t.Errorf("Rate = %d, want 100", limit.Rate)
	}
	if limit.RateUnit != "second" {
		t.Errorf("RateUnit = %q, want second", limit.RateUnit)
	}
	if limit.Dimension != firewall.RateDimensionPackets {
		t.Errorf("Dimension = %d, want RateDimensionPackets", limit.Dimension)
	}
	if limit.Burst != 20 {
		t.Errorf("Burst = %d, want 20", limit.Burst)
	}
	if len(policy.ProtectedPorts) != 1 || policy.ProtectedPorts[0] != 179 {
		t.Errorf("ProtectedPorts = %v, want [179]", policy.ProtectedPorts)
	}
	if limit.OverPolicy != overPolicyDrop {
		t.Errorf("OverPolicy = %q, want drop (the default, spec-bcp194-3-session D-8)", limit.OverPolicy)
	}
}

// TestParseCoppConfigOverLimitDefaultDrop proves the over-limit-policy
// default: a limit written without the leaf drops what exceeds it, and the
// explicit `accept` spelling still admits and counts.
//
// VALIDATES: AC-10, parseRateLimit's default.
// PREVENTS: a configured limit that stops nothing (umbrella gap S2).
func TestParseCoppConfigOverLimitDefaultDrop(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"omitted", `{"control-plane-protection":{"bgp":{"rate":"10/second"}}}`, overPolicyDrop},
		{"explicit accept", `{"control-plane-protection":{"bgp":{"rate":"10/second","over-limit-policy":"accept"}}}`, overPolicyAccept},
		{"explicit drop", `{"control-plane-protection":{"bgp":{"rate":"10/second","over-limit-policy":"drop"}}}`, overPolicyDrop},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			policy, found, err := parseCoppConfig(tc.input)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if !found {
				t.Fatal("config parsed as absent")
			}
			if policy.RateLimit == nil {
				t.Fatal("RateLimit = nil, want the configured rate")
			}
			if policy.RateLimit.OverPolicy != tc.want {
				t.Errorf("OverPolicy = %q, want %q", policy.RateLimit.OverPolicy, tc.want)
			}
		})
	}
}

// TestCoppParseConfigBurstWithoutRateRefused proves a burst written alone is
// refused rather than dropped in silence: it sizes a limit that does not exist.
func TestCoppParseConfigBurstWithoutRateRefused(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"burst":"20"}}}`
	_, _, err := parseCoppConfig(input)
	if !errors.Is(err, errBurstWithoutRate) {
		t.Fatalf("err = %v, want errBurstWithoutRate", err)
	}
}

func TestCoppParseConfigNoBlock(t *testing.T) {
	input := `{"firewall":{}}`
	_, found, err := parseCoppConfig(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found {
		t.Error("expected config not to be found")
	}
}

func TestCoppParseConfigTrustedSources(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"50/second","trusted-source":["192.0.2.0/24","198.51.100.0/24"]}}}`
	policy, found, err := parseCoppConfig(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found {
		t.Fatal("expected config to be found")
	}
	if len(policy.TrustedSources) != 2 {
		t.Fatalf("TrustedSources len = %d, want 2", len(policy.TrustedSources))
	}
	want0 := netip.MustParsePrefix("192.0.2.0/24")
	if policy.TrustedSources[0] != want0 {
		t.Errorf("TrustedSources[0] = %v, want %v", policy.TrustedSources[0], want0)
	}
}

func TestCoppParseConfigProtectedPort(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"10/second","protected-port":"1790"}}}`
	policy, found, err := parseCoppConfig(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found {
		t.Fatal("expected config to be found")
	}
	if len(policy.ProtectedPorts) != 1 || policy.ProtectedPorts[0] != 1790 {
		t.Errorf("ProtectedPorts = %v, want [1790]", policy.ProtectedPorts)
	}
}

func TestCoppParseConfigOverLimitDrop(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"10/second","over-limit-policy":"drop"}}}`
	policy, _, err := parseCoppConfig(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if policy.RateLimit == nil {
		t.Fatal("RateLimit = nil, want the configured rate")
	}
	if policy.RateLimit.OverPolicy != "drop" {
		t.Errorf("OverPolicy = %q, want drop", policy.RateLimit.OverPolicy)
	}
}

func TestCoppParseConfigInvalidRate(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"0/second"}}}`
	_, _, err := parseCoppConfig(input)
	if err == nil {
		t.Error("expected error for rate 0")
	}
}

// TestCoppParseConfigMissingRate proves `rate` is optional: the container
// without it is the ACL alone, parsed as present with no limiter.
//
// VALIDATES: AC-11 (spec-bcp194-3-session D-7: the ACL is RFC 7454 Section
// 4's SHOULD, the limit its MAY, so the ACL does not wait on a rate).
func TestCoppParseConfigMissingRate(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{}}}`
	policy, found, err := parseCoppConfig(input)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !found {
		t.Fatal("a bgp container with no rate parsed as absent; want the ACL")
	}
	if policy.RateLimit != nil {
		t.Errorf("RateLimit = %+v, want nil: no rate was written", *policy.RateLimit)
	}
	if len(policy.ProtectedPorts) != 1 || policy.ProtectedPorts[0] != defaultPort {
		t.Errorf("ProtectedPorts = %v, want [%d]", policy.ProtectedPorts, defaultPort)
	}
}

func TestCoppParseConfigInvalidTrustedSource(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"10/second","trusted-source":"not-a-prefix"}}}`
	_, _, err := parseCoppConfig(input)
	if err == nil {
		t.Error("expected error for invalid trusted-source")
	}
}

func TestCoppParseConfigInvalidOverLimitPolicy(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"10/second","over-limit-policy":"reject"}}}`
	_, _, err := parseCoppConfig(input)
	if err == nil {
		t.Error("expected error for invalid over-limit-policy")
	}
}

func TestCoppParseConfigBoundaryRate(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"1/second"}}}`
	policy, found, err := parseCoppConfig(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found {
		t.Fatal("expected config to be found")
	}
	if policy.RateLimit == nil {
		t.Fatal("RateLimit = nil, want the configured rate")
	}
	if policy.RateLimit.Rate != 1 {
		t.Errorf("Rate = %d, want 1 (last valid)", policy.RateLimit.Rate)
	}
}

func TestCoppParseConfigBoundaryPort(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"10/second","protected-port":"65535"}}}`
	policy, _, err := parseCoppConfig(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(policy.ProtectedPorts) != 1 || policy.ProtectedPorts[0] != 65535 {
		t.Errorf("ProtectedPorts = %v, want [65535]", policy.ProtectedPorts)
	}
}

// ValidatePort rejects port 0 rather than silently substituting the default 179.
func TestCoppParseConfigPortZeroRejected(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"10/second","protected-port":"0"}}}`
	_, _, err := parseCoppConfig(input)
	if err == nil {
		t.Fatal("expected error for port 0")
	}
}

func TestCoppParseConfigPortInvalidRejected(t *testing.T) {
	input := `{"control-plane-protection":{"bgp":{"rate":"10/second","protected-port":"abc"}}}`
	_, _, err := parseCoppConfig(input)
	if err == nil {
		t.Fatal("expected error for invalid port string")
	}
}

// TestTrustedSourceGroup proves CoPP resolves policy address-group references
// in both trusted-source and BGP dynamic-group neighbor ranges, across SDK
// section deliveries, the config table builder, and the doctor expected-table
// path.
//
// VALIDATES: AC-6, AC-10, AC-13, AC-16, AC-17 on parseCoppSections,
// buildCoppTablesFromTree, expectedTable, and translatePolicy.
// PREVENTS: duplicate trusted term names on overlapping groups/literals,
// host-bit masking, empty groups alone succeeding, or explicit none/empty
// complements dropping independent BGP neighbor rules.
func TestTrustedSourceGroup(t *testing.T) {
	const policyData = `{"policy":{"address-group":{
		"noc":{"cidr":["192.0.2.0/24","2001:db8:1::/48","192.0.2.10"]},
		"branches":{"cidr":["10.20.0.0/16","2001:db8:20::/48"]},
		"standby":{},
		"quarantine":{"cidr":["none"]},
		"empty-cover":{"cidr":["0.0.0.0/0"],"invert":"yes"},
		"upper-half":{"cidr":["0.0.0.0/1"],"invert":"yes"}
	}}}`
	const bgpData = `{"bgp":{
		"peer":{"edge":{"connection":{"remote":{"ip":"198.51.100.1"}}}},
		"group":{"branches":{"connection":{"remote":{"ip":"dynamic","range":["@branches"],"connect":"false"}}}}
	}}`

	t.Run("noc group deduplicates overlaps and preserves dynamic group neighbors", func(t *testing.T) {
		coppData := `{"control-plane-protection":{"bgp":{"trusted-source":["@noc","192.0.2.0/24","2001:db8::7"]}}}`
		// Put policy after copp and bgp to prove delivery order does not matter.
		sections := []sdk.ConfigSection{
			{Root: configRoot, Data: coppData},
			{Root: bgpConfigRoot, Data: bgpData},
			{Root: policycomp.RootName, Data: policyData},
		}
		pol, found, err := parseCoppSections(sections, coppData)
		if err != nil {
			t.Fatalf("parseCoppSections: %v", err)
		}
		if !found {
			t.Fatal("expected CoPP policy to be found")
		}
		wantTrusted := []netip.Prefix{
			netip.MustParsePrefix("192.0.2.0/24"),
			netip.MustParsePrefix("192.0.2.10/32"),
			netip.MustParsePrefix("2001:db8:1::/48"),
			netip.MustParsePrefix("2001:db8::7/128"),
		}
		if !slices.Equal(pol.TrustedSources, wantTrusted) {
			t.Fatalf("TrustedSources = %v, want %v", pol.TrustedSources, wantTrusted)
		}
		wantNeighbors := []netip.Prefix{
			netip.MustParsePrefix("10.20.0.0/16"),
			netip.MustParsePrefix("198.51.100.1/32"),
			netip.MustParsePrefix("2001:db8:20::/48"),
		}
		if !slices.Equal(pol.Neighbors, wantNeighbors) {
			t.Fatalf("Neighbors = %v, want %v", pol.Neighbors, wantNeighbors)
		}
		table := translatePolicy(pol)
		if err := firewall.ValidateTables([]firewall.Table{table}); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
		inSet := setElementPrefixes(t, table.Sets)
		for _, want := range wantNeighbors {
			if !slices.Contains(inSet, want) {
				t.Errorf("neighbor set missing %s; got %v", want, inSet)
			}
		}
	})

	t.Run("inverted group complements and deduplicates", func(t *testing.T) {
		coppData := `{"control-plane-protection":{"bgp":{"trusted-source":["@upper-half","128.0.0.0/1"]}}}`
		sections := []sdk.ConfigSection{
			{Root: policycomp.RootName, Data: policyData},
			{Root: configRoot, Data: coppData},
		}
		pol, found, err := parseCoppSections(sections, coppData)
		if err != nil || !found {
			t.Fatalf("parseCoppSections: found=%v err=%v", found, err)
		}
		want := []netip.Prefix{netip.MustParsePrefix("128.0.0.0/1")}
		if !slices.Equal(pol.TrustedSources, want) {
			t.Fatalf("TrustedSources = %v, want %v", pol.TrustedSources, want)
		}
		if err := firewall.ValidateTables([]firewall.Table{translatePolicy(pol)}); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
	})

	for name, trustedJSON := range map[string]string{
		"literal none":      `["none"]`,
		"quarantine group":  `["@quarantine"]`,
		"empty complement":  `["@empty-cover"]`,
		"standby plus none": `["@standby","@quarantine"]`,
	} {
		t.Run("explicit nobody adds no trusted term and preserves neighbors "+name, func(t *testing.T) {
			coppData := `{"control-plane-protection":{"bgp":{"trusted-source":` + trustedJSON + `}}}`
			sections := []sdk.ConfigSection{
				{Root: policycomp.RootName, Data: policyData},
				{Root: bgpConfigRoot, Data: bgpData},
				{Root: configRoot, Data: coppData},
			}
			pol, found, err := parseCoppSections(sections, coppData)
			if err != nil || !found {
				t.Fatalf("parseCoppSections: found=%v err=%v", found, err)
			}
			if len(pol.TrustedSources) != 0 {
				t.Fatalf("TrustedSources = %v, want empty", pol.TrustedSources)
			}
			table := translatePolicy(pol)
			input := chainNamed(t, table, inputChainName)
			for _, term := range input.Terms {
				if strings.HasPrefix(term.Name, "trusted-") {
					t.Errorf("unexpected trusted term %q for %s", term.Name, name)
				}
			}
			wantTerms := []string{establishedTermName, neighborSetIPv4, neighborSetIPv6, unknownSourceDrop}
			if got := termNames(input); !slices.Equal(got, wantTerms) {
				t.Errorf("input terms = %v, want %v", got, wantTerms)
			}
		})
	}

	t.Run("empty standby beside literal admits literal", func(t *testing.T) {
		coppData := `{"control-plane-protection":{"bgp":{"trusted-source":["@standby","192.0.2.0/24"]}}}`
		sections := []sdk.ConfigSection{
			{Root: policycomp.RootName, Data: policyData},
			{Root: configRoot, Data: coppData},
		}
		pol, found, err := parseCoppSections(sections, coppData)
		if err != nil || !found {
			t.Fatalf("parseCoppSections: found=%v err=%v", found, err)
		}
		want := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
		if !slices.Equal(pol.TrustedSources, want) {
			t.Fatalf("TrustedSources = %v, want %v", pol.TrustedSources, want)
		}
	})

	refused := []struct {
		name     string
		coppData string
		sections []sdk.ConfigSection
		want     string
	}{
		{
			name:     "empty standby alone refused",
			coppData: `{"control-plane-protection":{"bgp":{"trusted-source":["@standby"]}}}`,
			sections: []sdk.ConfigSection{{Root: policycomp.RootName, Data: policyData}},
			want:     "only empty address groups: @standby",
		},
		{
			name:     "ipv4 host bits refused with repair",
			coppData: `{"control-plane-protection":{"bgp":{"trusted-source":["198.51.100.7/24"]}}}`,
			sections: []sdk.ConfigSection{{Root: policycomp.RootName, Data: policyData}},
			want:     "delete control-plane-protection bgp trusted-source 198.51.100.7/24, then set control-plane-protection bgp trusted-source 198.51.100.0/24",
		},
		{
			name:     "ipv6 host bits refused with repair",
			coppData: `{"control-plane-protection":{"bgp":{"trusted-source":["2001:db8::7/64"]}}}`,
			sections: []sdk.ConfigSection{{Root: policycomp.RootName, Data: policyData}},
			want:     "delete control-plane-protection bgp trusted-source 2001:db8::7/64, then set control-plane-protection bgp trusted-source 2001:db8::/64",
		},
		{
			name:     "absent policy delivery refused as undelivered",
			coppData: `{"control-plane-protection":{"bgp":{"trusted-source":["@noc"]}}}`,
			sections: nil,
			want:     "policy section was not delivered",
		},
		{
			name:     "empty delivered policy root refused as unknown group",
			coppData: `{"control-plane-protection":{"bgp":{"trusted-source":["@noc"]}}}`,
			sections: []sdk.ConfigSection{{Root: policycomp.RootName, Data: `{}`}},
			want:     "no address group noc is defined",
		},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			sections := append([]sdk.ConfigSection{{Root: configRoot, Data: tc.coppData}}, tc.sections...)
			_, _, err := parseCoppSections(sections, tc.coppData)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}

	t.Run("table builder and doctor resolve policy groups from full candidate tree", func(t *testing.T) {
		tree := config.NewTree()
		pol := tree.GetOrCreateContainer(policycomp.RootName)
		noc := config.NewTree()
		noc.SetSlice("cidr", []string{"192.0.2.0/24"})
		pol.AddListEntry("address-group", "noc", noc)
		branches := config.NewTree()
		branches.SetSlice("cidr", []string{"10.20.0.0/16", "2001:db8:20::/48"})
		pol.AddListEntry("address-group", "branches", branches)

		cppBGP := tree.GetOrCreateContainer(configRoot).GetOrCreateContainer("bgp")
		cppBGP.SetSlice("trusted-source", []string{"@noc"})

		dynGroup := config.NewTree()
		dynRemote := dynGroup.GetOrCreateContainer("connection").GetOrCreateContainer("remote")
		dynRemote.Set("ip", "dynamic")
		dynRemote.Set("connect", "false")
		dynRemote.SetSlice("range", []string{"@branches"})
		tree.GetOrCreateContainer(bgpConfigRoot).AddListEntry("group", "branches", dynGroup)

		tables, err := buildCoppTablesFromTree(tree)
		if err != nil {
			t.Fatalf("buildCoppTablesFromTree: %v", err)
		}
		if len(tables) != 1 {
			t.Fatalf("buildCoppTablesFromTree returned %d tables, want 1", len(tables))
		}
		input := chainNamed(t, tables[0], inputChainName)
		wantTerms := []string{establishedTermName, "trusted-192.0.2.0-24", neighborSetIPv4, neighborSetIPv6, unknownSourceDrop}
		if got := termNames(input); !slices.Equal(got, wantTerms) {
			t.Errorf("builder input terms = %v, want %v", got, wantTerms)
		}
		inSet := setElementPrefixes(t, tables[0].Sets)
		for _, want := range []netip.Prefix{netip.MustParsePrefix("10.20.0.0/16"), netip.MustParsePrefix("2001:db8:20::/48")} {
			if !slices.Contains(inSet, want) {
				t.Errorf("builder neighbor set missing %s; got %v", want, inSet)
			}
		}

		docTable, err := expectedTable(tree)
		if err != nil {
			t.Fatalf("expectedTable: %v", err)
		}
		if got := termNames(chainNamed(t, docTable, inputChainName)); !slices.Equal(got, wantTerms) {
			t.Errorf("doctor input terms = %v, want %v", got, wantTerms)
		}
	})
}
