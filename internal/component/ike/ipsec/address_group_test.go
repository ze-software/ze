// Design: docs/architecture/ike/ipsec-3-data-model.md -- IPsec address-group expansion and bounds
// Related: policy_group.go -- shared address-group constants and pair budget helpers
// Related: config_auth_policy.go -- certificate-url-allow resolution (M19)
// Related: spd_policy.go -- operator SPD policy expansion and 256-pair ceiling (M21)
// Related: traffic_selector.go -- peer traffic-selector expansion and 64-pair budget (M22)

package ipsec

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func policySectionLookup(groups map[string]map[string]any) policygroup.Lookup {
	section := make(map[string]any, len(groups))
	for name, def := range groups {
		section[name] = def
	}
	return policygroup.FromSection(map[string]any{"address-group": section})
}

func makeIPv4Prefixes(baseOctet byte, count int) []string {
	out := make([]string, count)
	for i := range count {
		hi := byte(i >> 8)
		lo := byte(i & 0xff)
		addr := netip.AddrFrom4([4]byte{baseOctet, hi, lo, 0})
		out[i] = netip.PrefixFrom(addr, 24).String()
	}
	return out
}

func makeIPv6Prefixes(prefixByte byte, count int) []string {
	out := make([]string, count)
	for i := range count {
		var b [16]byte
		b[0] = 0x20
		b[1] = 0x01
		b[2] = 0x0d
		b[3] = 0xb8
		b[4] = prefixByte
		b[5] = byte(i >> 8)
		b[6] = byte(i & 0xff)
		out[i] = netip.PrefixFrom(netip.AddrFrom16(b), 56).String()
	}
	return out
}

func certAllowTree(peerName string, hashAndURL bool, members []string) *config.Tree {
	tree := config.NewTree()
	ipsecRoot := tree.GetOrCreateContainer("vpn").GetOrCreateContainer("ipsec")
	peer := config.NewTree()
	auth := peer.GetOrCreateContainer("authentication")
	auth.Set("mode", "x509")
	if hashAndURL {
		auth.Set("hash-and-url", "true")
		auth.Set("certificate-url", "http://198.51.100.10/cert.der")
	}
	for _, m := range members {
		auth.AppendValue("certificate-url-allow", m)
	}
	ipsecRoot.GetOrCreateContainer("site-to-site").AddListEntry("peer", peerName, peer)
	return tree
}

type selectorSpec struct {
	number     string
	local      string
	remote     string
	proto      string
	localPort  string
	remotePort string
}

func peerSelectorTree(peerName, mode string, specs []selectorSpec) *config.Tree {
	tree := config.NewTree()
	ipsecRoot := tree.GetOrCreateContainer("vpn").GetOrCreateContainer("ipsec")
	peer := config.NewTree()
	if mode != "" {
		peer.Set("mode", mode)
	}
	for _, s := range specs {
		ts := config.NewTree()
		if s.proto != "" {
			ts.Set("protocol", s.proto)
		}
		if s.local != "" || s.localPort != "" {
			loc := ts.GetOrCreateContainer("local")
			if s.local != "" {
				loc.Set("prefix", s.local)
			}
			if s.localPort != "" {
				loc.Set("port", s.localPort)
			}
		}
		if s.remote != "" || s.remotePort != "" {
			rem := ts.GetOrCreateContainer("remote")
			if s.remote != "" {
				rem.Set("prefix", s.remote)
			}
			if s.remotePort != "" {
				rem.Set("port", s.remotePort)
			}
		}
		peer.AddListEntry("traffic-selector", s.number, ts)
	}
	ipsecRoot.GetOrCreateContainer("site-to-site").AddListEntry("peer", peerName, peer)
	return tree
}

// TestCertificateURLAllowGroup validates M19 (AC-7, AC-13, AC-14): address groups,
// bare hosts, empty standby beside real members, explicit nobody/empty complements,
// hash-and-url enforcement for written lists, and fail-closed missing policy delivery.
//
// VALIDATES: certificate-url-allow expands static policy address-groups and bare
// hosts consistently while preserving hash-and-url and empty-group guards.
// PREVENTS: silent widening, dropped errors, or bypassed hash-and-url checks.
func TestCertificateURLAllowGroup(t *testing.T) {
	groups := policySectionLookup(map[string]map[string]any{
		"cert-hosts": {"cidr": []any{"10.9.0.0/24", "10.9.1.4", "2001:db8::4", "10.9.0.0/24"}},
		"standby":    {},
		"nobody":     {"cidr": []any{"none"}},
		"empty-v4":   {"cidr": []any{"0.0.0.0/0"}, "invert": "yes"},
	})

	t.Run("group-and-standby-and-bare-hosts", func(t *testing.T) {
		tree := certAllowTree("branch", true, []string{"@standby", "@cert-hosts"})
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		got := cfg.Peers["branch"].Auth.CertificateURLAllow
		want := []netip.Prefix{
			netip.MustParsePrefix("10.9.0.0/24"),
			netip.MustParsePrefix("10.9.1.4/32"),
			netip.MustParsePrefix("2001:db8::4/128"),
		}
		if len(got) != len(want) {
			t.Fatalf("CertificateURLAllow = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("CertificateURLAllow[%d] = %s, want %s", i, got[i], want[i])
			}
		}
	})

	for _, tc := range []struct {
		name    string
		members []string
	}{
		{"literal-none", []string{"none"}},
		{"group-nobody", []string{"@nobody"}},
		{"empty-complement", []string{"@empty-v4"}},
	} {
		t.Run("no-exceptions-"+tc.name, func(t *testing.T) {
			tree := certAllowTree("branch", true, tc.members)
			cfg, err := ParseIPsecConfigWithGroups(tree, groups)
			if err != nil {
				t.Fatalf("ParseIPsecConfigWithGroups(%s): %v", tc.name, err)
			}
			if got := cfg.Peers["branch"].Auth.CertificateURLAllow; len(got) != 0 {
				t.Fatalf("CertificateURLAllow = %v, want empty", got)
			}

			// Written exception list still requires hash-and-url true even when it resolves to zero prefixes.
			noHash := certAllowTree("branch", false, tc.members)
			if _, err := ParseIPsecConfigWithGroups(noHash, groups); err == nil {
				t.Fatalf("expected hash-and-url refusal for written %s list", tc.name)
			}
		})
	}

	t.Run("sole-empty-group-refused", func(t *testing.T) {
		tree := certAllowTree("branch", true, []string{"@standby"})
		_, err := ParseIPsecConfigWithGroups(tree, groups)
		if !errors.Is(err, ErrPolicyGroupResolve) {
			t.Fatalf("sole @standby err = %v, want ErrPolicyGroupResolve", err)
		}
	})

	t.Run("missing-policy-delivery-fails-closed", func(t *testing.T) {
		tree := certAllowTree("branch", true, []string{"@cert-hosts"})
		_, err := ParseIPsecConfigWithGroups(tree, policygroup.Lookup{})
		if !errors.Is(err, ErrPolicyGroupResolve) {
			t.Fatalf("undelivered policy err = %v, want ErrPolicyGroupResolve", err)
		}
	})
}

// TestSPDPolicyGroupPairs validates M21 (AC-8, AC-19): same-family projection,
// deduplication, bare hosts, explicit nobody making discard inert, dormant-field
// validation, and family mismatch refusals.
//
// VALIDATES: operator SPD entries expand same-family cross products in written
// local-then-remote order and handle inert nobody/empty-complement policies cleanly.
// PREVENTS: cross-family pairing, silent drops, or unvalidated dormant entries.
func TestSPDPolicyGroupPairs(t *testing.T) {
	groups := policySectionLookup(map[string]map[string]any{
		"mgmt":    {"cidr": []any{"192.0.2.0/28", "2001:db8:a::/64", "192.0.2.0/28"}},
		"noc":     {"cidr": []any{"198.51.100.0/24"}},
		"noc2":    {"cidr": []any{"198.51.100.0/24", "198.51.101.0/24"}},
		"dual":    {"cidr": []any{"198.51.100.1", "2001:db8:b::1"}},
		"v6-only": {"cidr": []any{"2001:db8:c::/48"}},
		"nobody":  {"cidr": []any{"none"}},
		"standby": {},
	})

	t.Run("mixed-group-keeps-shared-ipv4-only", func(t *testing.T) {
		tree := spdTree("bypass-mgmt",
			map[string]string{"action": "bypass", "direction": "both"},
			map[string]string{"prefix": "@mgmt"},
			map[string]string{"prefix": "@noc"},
		)
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		if err := cfg.ValidateSPDPolicies(); err != nil {
			t.Fatalf("ValidateSPDPolicies: %v", err)
		}
		pairs := cfg.Policies["bypass-mgmt"].EffectivePairs()
		if len(pairs) != 1 {
			t.Fatalf("len(EffectivePairs) = %d, want 1", len(pairs))
		}
		if pairs[0].LocalPrefix.String() != "192.0.2.0/28" || pairs[0].RemotePrefix.String() != "198.51.100.0/24" {
			t.Errorf("pair[0] = %s -> %s, want 192.0.2.0/28 -> 198.51.100.0/24", pairs[0].LocalPrefix, pairs[0].RemotePrefix)
		}
	})

	t.Run("two-remotes-and-dual-family-order", func(t *testing.T) {
		tree := spdTree("bypass-mgmt",
			map[string]string{"action": "bypass"},
			map[string]string{"prefix": "@mgmt"},
			map[string]string{"prefix": "@noc2"},
		)
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		if err := cfg.ValidateSPDPolicies(); err != nil {
			t.Fatalf("ValidateSPDPolicies: %v", err)
		}
		pairs := cfg.Policies["bypass-mgmt"].EffectivePairs()
		if len(pairs) != 2 {
			t.Fatalf("len(EffectivePairs) = %d, want 2", len(pairs))
		}
		if pairs[0].RemotePrefix.String() != "198.51.100.0/24" || pairs[1].RemotePrefix.String() != "198.51.101.0/24" {
			t.Errorf("pairs remotes = [%s, %s], want [198.51.100.0/24, 198.51.101.0/24]",
				pairs[0].RemotePrefix, pairs[1].RemotePrefix)
		}

		dualTree := spdTree("dual-entry",
			map[string]string{"action": "bypass"},
			map[string]string{"prefix": "@mgmt"},
			map[string]string{"prefix": "@dual"},
		)
		dualCfg, err := ParseIPsecConfigWithGroups(dualTree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups dual: %v", err)
		}
		if err := dualCfg.ValidateSPDPolicies(); err != nil {
			t.Fatalf("ValidateSPDPolicies dual: %v", err)
		}
		dualPairs := dualCfg.Policies["dual-entry"].EffectivePairs()
		if len(dualPairs) != 2 {
			t.Fatalf("len(dualPairs) = %d, want 2 (1 IPv4 + 1 IPv6)", len(dualPairs))
		}
		if dualPairs[0].LocalPrefix.String() != "192.0.2.0/28" || dualPairs[0].RemotePrefix.String() != "198.51.100.1/32" {
			t.Errorf("dualPairs[0] = %s -> %s", dualPairs[0].LocalPrefix, dualPairs[0].RemotePrefix)
		}
		if dualPairs[1].LocalPrefix.String() != "2001:db8:a::/64" || dualPairs[1].RemotePrefix.String() != "2001:db8:b::1/128" {
			t.Errorf("dualPairs[1] = %s -> %s", dualPairs[1].LocalPrefix, dualPairs[1].RemotePrefix)
		}
	})

	t.Run("explicit-nobody-makes-discard-inert-and-validates-other-fields", func(t *testing.T) {
		for _, remote := range []string{"none", "@nobody"} {
			tree := spdTree("drop-none",
				map[string]string{"action": "discard"},
				map[string]string{"prefix": "@mgmt"},
				map[string]string{"prefix": remote},
			)
			cfg, err := ParseIPsecConfigWithGroups(tree, groups)
			if err != nil {
				t.Fatalf("ParseIPsecConfigWithGroups(%s): %v", remote, err)
			}
			if err := cfg.ValidateSPDPolicies(); err != nil {
				t.Fatalf("ValidateSPDPolicies(%s): %v", remote, err)
			}
			pol := cfg.Policies["drop-none"]
			if !pol.Inert {
				t.Errorf("%s: Inert = false, want true", remote)
			}
			if len(pol.EffectivePairs()) != 0 {
				t.Errorf("%s: EffectivePairs = %v, want empty", remote, pol.EffectivePairs())
			}
		}

		// Invalid order on inert policy must still be refused.
		badOrder := spdTree("drop-bad-order",
			map[string]string{"action": "discard", "order": "0"},
			map[string]string{"prefix": "none"},
			map[string]string{"prefix": "198.51.100.0/24"},
		)
		cfg, err := ParseIPsecConfigWithGroups(badOrder, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups badOrder: %v", err)
		}
		if err := cfg.ValidateSPDPolicies(); !errors.Is(err, ErrSPDPolicy) {
			t.Fatalf("inert policy with order 0 err = %v, want ErrSPDPolicy", err)
		}

		// Missing remote prefix with local=none must still fail.
		missingRemote := spdTree("drop-missing",
			map[string]string{"action": "discard"},
			map[string]string{"prefix": "none"},
			nil,
		)
		cfgMissing, err := ParseIPsecConfigWithGroups(missingRemote, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups missingRemote: %v", err)
		}
		if err := cfgMissing.ValidateSPDPolicies(); err == nil || !strings.Contains(err.Error(), "remote prefix is required") {
			t.Fatalf("missing remote err = %v, want remote prefix is required", err)
		}
	})

	t.Run("no-common-family-and-sole-empty-refused", func(t *testing.T) {
		noCommon := spdTree("mismatch",
			map[string]string{"action": "bypass"},
			map[string]string{"prefix": "@noc"},
			map[string]string{"prefix": "@v6-only"},
		)
		cfg, err := ParseIPsecConfigWithGroups(noCommon, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups noCommon: %v", err)
		}
		if err := cfg.ValidateSPDPolicies(); !errors.Is(err, ErrSPDPolicy) {
			t.Fatalf("noCommon ValidateSPDPolicies err = %v, want ErrSPDPolicy", err)
		}

		emptyTree := spdTree("empty-ref",
			map[string]string{"action": "bypass"},
			map[string]string{"prefix": "@mgmt"},
			map[string]string{"prefix": "@standby"},
		)
		if _, err := ParseIPsecConfigWithGroups(emptyTree, groups); !errors.Is(err, ErrPolicyGroupResolve) {
			t.Fatalf("sole @standby err = %v, want ErrPolicyGroupResolve", err)
		}
	})

	t.Run("icmp-family-checked-on-every-concrete-pair", func(t *testing.T) {
		dualICMP := spdTree("icmp-dual",
			map[string]string{"action": "bypass", "protocol": "1", "icmp-type": "8"},
			map[string]string{"prefix": "@mgmt"},
			map[string]string{"prefix": "@dual"},
		)
		cfg, err := ParseIPsecConfigWithGroups(dualICMP, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups dualICMP: %v", err)
		}
		if err := cfg.ValidateSPDPolicies(); !errors.Is(err, ErrSPDPolicy) {
			t.Fatalf("dual-family policy under protocol 1 icmp-type 8 err = %v, want ErrSPDPolicy", err)
		}
	})
}

// TestSPDPairCeilingAndInvertExpansion validates AC-18 and Thomas's approved
// Choice C-1 ceiling (256 pairs per SPD entry, independent of the 64-pair peer
// limit): 8x9=72 passes, 16x16 with invert yes=256 passes, and 257 is refused
// before materializing the cross product.
//
// VALIDATES: MaxSPDPolicyPairs (256) accepts 72 and 256 pairs (including invert
// yes complements) and refuses 257+ by division before multiplication.
// PREVENTS: conflating the SPD ceiling with the 64-pair peer cap or allocating
// oversized cross products before refusing.
func TestSPDPairCeilingAndInvertExpansion(t *testing.T) {
	// Inverting a single /16 in 0.0.0.0/0 produces exactly 16 disjoint IPv4 prefixes.
	groups := policySectionLookup(map[string]map[string]any{
		"loc8":     {"cidr": toAnySlice(makeIPv4Prefixes(10, 8))},
		"rem9":     {"cidr": toAnySlice(makeIPv4Prefixes(100, 9))},
		"inv16a":   {"cidr": []any{"10.0.0.0/16"}, "invert": "yes"},
		"inv16b":   {"cidr": []any{"192.168.0.0/16"}, "invert": "yes"},
		"rem257":   {"cidr": toAnySlice(makeIPv4Prefixes(100, 257))},
		"dual-l":   {"cidr": toAnySlice(append(makeIPv4Prefixes(10, 16), "2001:db8:1::/48"))},
		"dual-r":   {"cidr": toAnySlice(append(makeIPv4Prefixes(100, 16), "2001:db8:2::/48"))},
		"huge-one": {"cidr": toAnySlice(makeIPv4Prefixes(10, 256))},
	})

	t.Run("8x9-equals-72-accepted", func(t *testing.T) {
		tree := spdTree("spd-72",
			map[string]string{"action": "bypass"},
			map[string]string{"prefix": "@loc8"},
			map[string]string{"prefix": "@rem9"},
		)
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		if err := cfg.ValidateSPDPolicies(); err != nil {
			t.Fatalf("ValidateSPDPolicies(72): %v", err)
		}
		if got := len(cfg.Policies["spd-72"].EffectivePairs()); got != 72 {
			t.Fatalf("len(EffectivePairs) = %d, want 72", got)
		}
	})

	t.Run("16x16-invert-yes-equals-256-accepted", func(t *testing.T) {
		tree := spdTree("spd-256",
			map[string]string{"action": "discard"},
			map[string]string{"prefix": "@inv16a"},
			map[string]string{"prefix": "@inv16b"},
		)
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		if err := cfg.ValidateSPDPolicies(); err != nil {
			t.Fatalf("ValidateSPDPolicies(256): %v", err)
		}
		if got := len(cfg.Policies["spd-256"].EffectivePairs()); got != MaxSPDPolicyPairs {
			t.Fatalf("len(EffectivePairs) = %d, want %d", got, MaxSPDPolicyPairs)
		}
	})

	t.Run("257-refused-before-materializing", func(t *testing.T) {
		tree := spdTree("spd-257",
			map[string]string{"action": "bypass"},
			map[string]string{"prefix": "10.0.0.0/24"},
			map[string]string{"prefix": "@rem257"},
		)
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		pol := cfg.Policies["spd-257"]
		if len(pol.Pairs) != 0 || len(pol.EffectivePairs()) != 0 {
			t.Fatalf("oversized SPD policy materialized %d pairs before refusal", len(pol.Pairs))
		}
		err = cfg.ValidateSPDPolicies()
		if !errors.Is(err, ErrSPDPolicy) {
			t.Fatalf("ValidateSPDPolicies(257) err = %v, want ErrSPDPolicy", err)
		}
		for _, want := range []string{`"spd-257"`, "@rem257", "256", "delete policy address-group rem257"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal %q missing %q", err.Error(), want)
			}
		}
	})

	t.Run("dual-family-257-and-huge-product-refused-before-materializing", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			local  string
			remote string
		}{
			{"dual-256-plus-1", "@dual-l", "@dual-r"},
			{"256x256-huge", "@huge-one", "@huge-one"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tree := spdTree(tc.name,
					map[string]string{"action": "bypass"},
					map[string]string{"prefix": tc.local},
					map[string]string{"prefix": tc.remote},
				)
				cfg, err := ParseIPsecConfigWithGroups(tree, groups)
				if err != nil {
					t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
				}
				if len(cfg.Policies[tc.name].Pairs) != 0 {
					t.Fatalf("oversized policy materialized %d pairs", len(cfg.Policies[tc.name].Pairs))
				}
				if err := cfg.ValidateSPDPolicies(); !errors.Is(err, ErrSPDPolicy) {
					t.Fatalf("ValidateSPDPolicies err = %v, want ErrSPDPolicy", err)
				}
			})
		}
	})
}

// TestTrafficSelectorGroupPairs validates M22 (AC-9, AC-10, AC-12): group cross
// product, written order, exact-repeat deduplication without dropping more
// specific prefixes, and transport-mode single-host/single-pair enforcement.
//
// VALIDATES: traffic-selector entries expand groups cleanly, preserve entry
// numbers, and enforce transport-mode single-host and single-pair rules.
// PREVENTS: dropped specific prefixes, duplicate-number false refusals, or
// multi-host transport selectors.
func TestTrafficSelectorGroupPairs(t *testing.T) {
	groups := policySectionLookup(map[string]map[string]any{
		"sites":     {"cidr": []any{"10.2.0.0/24"}},
		"branches":  {"cidr": []any{"10.1.0.0/24", "10.3.0.0/24", "10.1.0.0/24"}},
		"specific":  {"cidr": []any{"10.1.0.0/16", "10.1.1.0/24"}},
		"one-host":  {"cidr": []any{"10.0.0.2"}},
		"two-hosts": {"cidr": []any{"10.0.0.2", "10.0.0.3"}},
		"subnet":    {"cidr": []any{"10.0.0.0/24"}},
	})

	t.Run("tunnel-group-expansion-and-validate", func(t *testing.T) {
		tree := peerSelectorTree("hq", "tunnel", []selectorSpec{
			{number: "1", local: "@sites", remote: "@branches"},
		})
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		if err := cfg.ValidateTrafficSelectors(); err != nil {
			t.Fatalf("ValidateTrafficSelectors: %v", err)
		}
		got := cfg.Peers["hq"].TrafficSelectors
		if len(got) != 2 {
			t.Fatalf("len(TrafficSelectors) = %d, want 2", len(got))
		}
		if got[0].Number != "1" || got[1].Number != "1" {
			t.Errorf("entry numbers = [%q, %q], want both \"1\"", got[0].Number, got[1].Number)
		}
		if got[0].RemotePrefix.String() != "10.1.0.0/24" || got[1].RemotePrefix.String() != "10.3.0.0/24" {
			t.Errorf("remotes = [%s, %s], want [10.1.0.0/24, 10.3.0.0/24]", got[0].RemotePrefix, got[1].RemotePrefix)
		}
	})

	t.Run("more-specific-prefix-retained-and-exact-repeat-keeps-first", func(t *testing.T) {
		tree := peerSelectorTree("hq", "tunnel", []selectorSpec{
			{number: "10", local: "10.2.0.0/24", remote: "@specific"},
			{number: "20", local: "10.2.0.0/24", remote: "10.1.0.0/16"},
		})
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		got := cfg.Peers["hq"].TrafficSelectors
		if len(got) != 2 {
			t.Fatalf("len(TrafficSelectors) = %d, want 2 (10.1.0.0/16 and 10.1.1.0/24)", len(got))
		}
		if got[0].Number != "10" || got[0].RemotePrefix.String() != "10.1.0.0/16" {
			t.Errorf("got[0] = #%s %s, want #10 10.1.0.0/16", got[0].Number, got[0].RemotePrefix)
		}
		if got[1].Number != "10" || got[1].RemotePrefix.String() != "10.1.1.0/24" {
			t.Errorf("got[1] = #%s %s, want #10 10.1.1.0/24", got[1].Number, got[1].RemotePrefix)
		}
	})

	t.Run("transport-mode-group-checks", func(t *testing.T) {
		// One bare host succeeds.
		okTree := peerSelectorTree("tr", "transport", []selectorSpec{
			{number: "1", local: "10.0.0.1", remote: "@one-host"},
		})
		okCfg, err := ParseIPsecConfigWithGroups(okTree, groups)
		if err != nil {
			t.Fatalf("transport single-host group failed: %v", err)
		}
		if err := okCfg.ValidateTrafficSelectors(); err != nil {
			t.Fatalf("ValidateTrafficSelectors: %v", err)
		}

		// Two hosts refused naming peer and group.
		twoTree := peerSelectorTree("tr", "transport", []selectorSpec{
			{number: "1", local: "10.0.0.1/32", remote: "@two-hosts"},
		})
		twoCfg, err := ParseIPsecConfigWithGroups(twoTree, groups)
		if err == nil {
			err = twoCfg.ValidateTrafficSelectors()
		}
		if !errors.Is(err, ErrTrafficSelectorPolicy) {
			t.Fatalf("transport two-hosts err = %v, want ErrTrafficSelectorPolicy", err)
		}
		for _, want := range []string{`peer "tr"`, "@two-hosts", "2"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal %q missing %q", err.Error(), want)
			}
		}

		// Subnet wider than host refused.
		subTree := peerSelectorTree("tr", "transport", []selectorSpec{
			{number: "1", local: "10.0.0.1/32", remote: "@subnet"},
		})
		subCfg, err := ParseIPsecConfigWithGroups(subTree, groups)
		if err == nil {
			err = subCfg.ValidateTrafficSelectors()
		}
		if !errors.Is(err, ErrTrafficSelectorPolicy) {
			t.Fatalf("transport subnet group err = %v, want ErrTrafficSelectorPolicy", err)
		}

		// Two written entries (even if one is explicit nobody) still refused in transport mode.
		twoEntries := peerSelectorTree("tr", "transport", []selectorSpec{
			{number: "1", local: "10.0.0.1/32", remote: "none"},
			{number: "2", local: "10.0.0.1/32", remote: "10.0.0.2/32"},
		})
		twoEntriesCfg, err := ParseIPsecConfigWithGroups(twoEntries, groups)
		if err == nil {
			err = twoEntriesCfg.ValidateTrafficSelectors()
		}
		if !errors.Is(err, ErrTrafficSelectorPolicy) {
			t.Fatalf("transport two written entries err = %v, want ErrTrafficSelectorPolicy", err)
		}
	})
}

// TestTrafficSelectorEmptyGroupRefused validates AC-11 and AC-14: sole empty
// group fails via policygroup, explicit nobody leaving zero total pairs is
// refused (never falls through to unrestricted), nobody beside a usable entry
// contributes nothing while still validating its other leaves, and an absent
// list retains unrestricted negotiation.
//
// VALIDATES: zero-pair written traffic-selector lists are refused while absent
// lists stay unrestricted.
// PREVENTS: a written traffic-selector resolving to nobody accidentally opening
// a peer to unrestricted negotiation.
func TestTrafficSelectorEmptyGroupRefused(t *testing.T) {
	groups := policySectionLookup(map[string]map[string]any{
		"empty":      {},
		"quarantine": {"cidr": []any{"none"}},
	})

	t.Run("sole-empty-group-refused-at-shared-walk", func(t *testing.T) {
		tree := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "10.2.0.0/24", remote: "@empty"},
		})
		_, err := ParseIPsecConfigWithGroups(tree, groups)
		if !errors.Is(err, ErrPolicyGroupResolve) {
			t.Fatalf("sole @empty err = %v, want ErrPolicyGroupResolve", err)
		}
	})

	for _, remote := range []string{"none", "@quarantine"} {
		t.Run("zero-total-pairs-"+remote, func(t *testing.T) {
			tree := peerSelectorTree("p", "tunnel", []selectorSpec{
				{number: "1", local: "10.2.0.0/24", remote: remote},
			})
			_, err := ParseIPsecConfigWithGroups(tree, groups)
			if !errors.Is(err, ErrTrafficSelectorPolicy) {
				t.Fatalf("zero-pair %s err = %v, want ErrTrafficSelectorPolicy", remote, err)
			}
			for _, want := range []string{`peer "p"`, `traffic-selector "1"`, "set vpn ipsec site-to-site peer p traffic-selector 1 remote prefix"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q missing %q", err.Error(), want)
				}
			}
		})
	}

	t.Run("nobody-beside-usable-entry-and-dormant-port-validation", func(t *testing.T) {
		tree := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "10.2.0.0/24", remote: "@quarantine"},
			{number: "2", local: "10.2.0.0/24", remote: "10.3.0.0/24"},
		})
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("nobody beside usable entry failed: %v", err)
		}
		got := cfg.Peers["p"].TrafficSelectors
		if len(got) != 1 || got[0].Number != "2" || got[0].RemotePrefix.String() != "10.3.0.0/24" {
			t.Fatalf("got = %+v, want only entry 2 (10.3.0.0/24)", got)
		}

		// Invalid port on dormant nobody entry must still be refused.
		badDormant := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "10.2.0.0/24", remote: "@quarantine", localPort: "443"},
			{number: "2", local: "10.2.0.0/24", remote: "10.3.0.0/24"},
		})
		if _, err := ParseIPsecConfigWithGroups(badDormant, groups); !errors.Is(err, ErrTrafficSelectorPolicy) {
			t.Fatalf("dormant entry with port under protocol 0 err = %v, want ErrTrafficSelectorPolicy", err)
		}
	})

	t.Run("absent-list-stays-unrestricted", func(t *testing.T) {
		tree := peerSelectorTree("p", "tunnel", nil)
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("absent traffic-selector list failed: %v", err)
		}
		if len(cfg.Peers["p"].TrafficSelectors) != 0 {
			t.Fatalf("absent list produced %d selectors, want 0", len(cfg.Peers["p"].TrafficSelectors))
		}
	})
}

// TestPeerPairBudget validates AC-16: exact 64-pair peer capacity across
// single-entry products, multi-entry sums, duplicates, dual-family totals,
// literal-only 65-entry lists, and oversized products rejected by division
// before multiplication.
//
// VALIDATES: MaxPeerTrafficSelectorPairs (64) accepts every valid <=64 set and
// refuses pair 65 without truncating or materializing oversized cross products.
// PREVENTS: memory blowup on large groups or silent truncation past 64 pairs.
func TestPeerPairBudget(t *testing.T) {
	groups := policySectionLookup(map[string]map[string]any{
		"l8":    {"cidr": toAnySlice(makeIPv4Prefixes(10, 8))},
		"r8":    {"cidr": toAnySlice(makeIPv4Prefixes(100, 8))},
		"l5":    {"cidr": toAnySlice(makeIPv4Prefixes(10, 5))},
		"r13":   {"cidr": toAnySlice(makeIPv4Prefixes(100, 13))},
		"l9":    {"cidr": toAnySlice(makeIPv4Prefixes(10, 9))},
		"l5b":   {"cidr": toAnySlice(makeIPv4Prefixes(20, 5))},
		"r5b":   {"cidr": toAnySlice(makeIPv4Prefixes(120, 5))},
		"dualL": {"cidr": toAnySlice(append(makeIPv4Prefixes(10, 4), makeIPv6Prefixes(1, 4)...))},
		"dualR": {"cidr": toAnySlice(append(makeIPv4Prefixes(100, 8), makeIPv6Prefixes(2, 8)...))},
		"huge":  {"cidr": toAnySlice(makeIPv4Prefixes(10, 1000))},
	})

	t.Run("8x8-equals-64-accepted", func(t *testing.T) {
		tree := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "@l8", remote: "@r8"},
		})
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("8x8 failed: %v", err)
		}
		if got := len(cfg.Peers["p"].TrafficSelectors); got != 64 {
			t.Fatalf("len = %d, want 64", got)
		}
		if err := cfg.ValidateTrafficSelectors(); err != nil {
			t.Fatalf("ValidateTrafficSelectors: %v", err)
		}
	})

	for _, tc := range []struct {
		name  string
		local string
		rem   string
		group string
	}{
		{"5x13-equals-65", "@l5", "@r13", "@l5"},
		{"9x8-equals-72", "@l9", "@r8", "@l9"},
		{"1000x1000-huge", "@huge", "@huge", "@huge"},
	} {
		t.Run(tc.name+"-refused", func(t *testing.T) {
			tree := peerSelectorTree("p", "tunnel", []selectorSpec{
				{number: "1", local: tc.local, remote: tc.rem},
			})
			_, err := ParseIPsecConfigWithGroups(tree, groups)
			if !errors.Is(err, ErrTrafficSelectorPolicy) {
				t.Fatalf("%s err = %v, want ErrTrafficSelectorPolicy", tc.name, err)
			}
			for _, want := range []string{`peer "p"`, `traffic-selector "1"`, tc.group, "64", "delete policy address-group"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s refusal %q missing %q", tc.name, err.Error(), want)
				}
			}
		})
	}

	t.Run("two-entries-totaling-65-refused", func(t *testing.T) {
		tree := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "@l5", remote: "@r8"},   // 40 pairs
			{number: "2", local: "@l5b", remote: "@r5b"}, // +25 = 65 pairs
		})
		_, err := ParseIPsecConfigWithGroups(tree, groups)
		if !errors.Is(err, ErrTrafficSelectorPolicy) {
			t.Fatalf("two entries totaling 65 err = %v, want ErrTrafficSelectorPolicy", err)
		}
		if !strings.Contains(err.Error(), `traffic-selector "2"`) || !strings.Contains(err.Error(), "64") {
			t.Errorf("refusal %q missing entry 2 or 64 capacity", err.Error())
		}
	})

	t.Run("64-plus-duplicate-equals-64-accepted", func(t *testing.T) {
		tree := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "@l8", remote: "@r8"},
			{number: "2", local: "10.0.0.0/24", remote: "100.0.0.0/24"},
		})
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("64 + dup failed: %v", err)
		}
		if got := len(cfg.Peers["p"].TrafficSelectors); got != 64 {
			t.Fatalf("len = %d, want 64", got)
		}
	})

	t.Run("dual-family-totaling-64-accepted", func(t *testing.T) {
		tree := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "@dualL", remote: "@dualR"}, // 4*8 IPv4 + 4*8 IPv6 = 64
		})
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("dual-family 64 failed: %v", err)
		}
		if got := len(cfg.Peers["p"].TrafficSelectors); got != 64 {
			t.Fatalf("len = %d, want 64", got)
		}
	})

	t.Run("literal-only-65-refused", func(t *testing.T) {
		specs := make([]selectorSpec, 65)
		remotes := makeIPv4Prefixes(100, 65)
		for i := range 65 {
			specs[i] = selectorSpec{
				number: strconv.Itoa(i + 1),
				local:  "10.0.0.0/24",
				remote: remotes[i],
			}
		}
		tree := peerSelectorTree("lit", "tunnel", specs)
		_, err := ParseIPsecConfigWithGroups(tree, groups)
		if !errors.Is(err, ErrTrafficSelectorPolicy) {
			t.Fatalf("literal-only 65 err = %v, want ErrTrafficSelectorPolicy", err)
		}
		for _, want := range []string{`peer "lit"`, `traffic-selector "65"`, "64", "delete vpn ipsec site-to-site peer lit traffic-selector 65"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("literal-only 65 refusal %q missing %q", err.Error(), want)
			}
		}
	})
}

// TestHostBitsRefusedInIPsecLeaves validates AC-13 across M19, M21, and M22:
// prefixes with host bits set are refused naming the path and network fix,
// while bare IPv4/IPv6 host addresses normalize to /32 and /128.
//
// VALIDATES: host-bit prefixes are refused and bare hosts normalize consistently
// across certificate-url-allow, SPD policy, and traffic-selector leaves.
// PREVENTS: silent host-bit masking hiding operator typos.
func TestHostBitsRefusedInIPsecLeaves(t *testing.T) {
	emptyGroups := policySectionLookup(nil)

	t.Run("m19-host-bits-refused-and-bare-host-normalized", func(t *testing.T) {
		bad := certAllowTree("p", true, []string{"10.9.0.4/24"})
		_, err := ParseIPsecConfigWithGroups(bad, emptyGroups)
		if !errors.Is(err, ErrPolicyGroupResolve) {
			t.Fatalf("M19 host bits err = %v, want ErrPolicyGroupResolve", err)
		}
		if !strings.Contains(err.Error(), "10.9.0.0/24") {
			t.Errorf("M19 refusal %q missing network fix 10.9.0.0/24", err.Error())
		}

		okTree := certAllowTree("p", true, []string{"10.9.0.4", "2001:db8::4"})
		cfg, err := ParseIPsecConfigWithGroups(okTree, emptyGroups)
		if err != nil {
			t.Fatalf("M19 bare hosts failed: %v", err)
		}
		got := cfg.Peers["p"].Auth.CertificateURLAllow
		if len(got) != 2 || got[0] != netip.MustParsePrefix("10.9.0.4/32") || got[1] != netip.MustParsePrefix("2001:db8::4/128") {
			t.Fatalf("M19 bare hosts = %v, want [10.9.0.4/32 2001:db8::4/128]", got)
		}
	})

	t.Run("m21-host-bits-refused-and-bare-host-normalized", func(t *testing.T) {
		bad := spdTree("pol",
			map[string]string{"action": "bypass"},
			map[string]string{"prefix": "192.0.2.9/24"},
			map[string]string{"prefix": "198.51.100.0/24"},
		)
		_, err := ParseIPsecConfigWithGroups(bad, emptyGroups)
		if !errors.Is(err, ErrPolicyGroupResolve) || !errors.Is(err, ErrSPDPolicy) {
			t.Fatalf("M21 host bits err = %v, want ErrPolicyGroupResolve + ErrSPDPolicy", err)
		}
		if !strings.Contains(err.Error(), "192.0.2.0/24") {
			t.Errorf("M21 refusal %q missing network fix 192.0.2.0/24", err.Error())
		}

		okTree := spdTree("pol",
			map[string]string{"action": "bypass"},
			map[string]string{"prefix": "192.0.2.9"},
			map[string]string{"prefix": "198.51.100.7"},
		)
		cfg, err := ParseIPsecConfigWithGroups(okTree, emptyGroups)
		if err != nil {
			t.Fatalf("M21 bare hosts failed: %v", err)
		}
		pairs := cfg.Policies["pol"].EffectivePairs()
		if len(pairs) != 1 || pairs[0].LocalPrefix.String() != "192.0.2.9/32" || pairs[0].RemotePrefix.String() != "198.51.100.7/32" {
			t.Fatalf("M21 bare hosts pairs = %+v", pairs)
		}
	})

	t.Run("m22-host-bits-refused-and-bare-host-normalized", func(t *testing.T) {
		bad := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "10.1.0.5/24", remote: "10.2.0.0/24"},
		})
		_, err := ParseIPsecConfigWithGroups(bad, emptyGroups)
		if !errors.Is(err, ErrPolicyGroupResolve) || !errors.Is(err, ErrTrafficSelectorPolicy) {
			t.Fatalf("M22 host bits err = %v, want ErrPolicyGroupResolve + ErrTrafficSelectorPolicy", err)
		}
		if !strings.Contains(err.Error(), "10.1.0.0/24") {
			t.Errorf("M22 refusal %q missing network fix 10.1.0.0/24", err.Error())
		}

		okTree := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "2001:db8::1", remote: "2001:db8::2"},
		})
		cfg, err := ParseIPsecConfigWithGroups(okTree, emptyGroups)
		if err != nil {
			t.Fatalf("M22 bare IPv6 hosts failed: %v", err)
		}
		got := cfg.Peers["p"].TrafficSelectors
		if len(got) != 1 || got[0].LocalPrefix.String() != "2001:db8::1/128" || got[0].RemotePrefix.String() != "2001:db8::2/128" {
			t.Fatalf("M22 bare hosts = %+v", got)
		}
	})
}

// TestIPv6EmptyComplementFamilyRefusal validates AC-19: represented address
// family compatibility (Contribution.HasIPv4 / HasIPv6) is checked BEFORE
// treating Resolution.EmptyComplements as inert or zero pairs.
//
// VALIDATES: pairing IPv6-only `cidr [ ::/0 ]; invert yes;` with IPv4-only
// `10.0.0.0/24` is refused as a family mismatch in both SPD policies and
// traffic selectors, whereas a family-compatible `empty-v4` is inert in SPD
// and contributes zero pairs in traffic selectors.
// PREVENTS: an inverted wrong-family group silently becoming a no-op instead of
// triggering the family mismatch refusal.
func TestIPv6EmptyComplementFamilyRefusal(t *testing.T) {
	groups := policySectionLookup(map[string]map[string]any{
		"empty-v4": {"cidr": []any{"0.0.0.0/0"}, "invert": "yes"},
		"empty-v6": {"cidr": []any{"::/0"}, "invert": "yes"},
	})

	t.Run("spd-disjoint-empty-complement-refused-as-family-mismatch", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			local  string
			remote string
		}{
			{"v4-with-empty-v6", "10.0.0.0/24", "@empty-v6"},
			{"v6-with-empty-v4", "2001:db8::/48", "@empty-v4"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tree := spdTree(tc.name,
					map[string]string{"action": "bypass"},
					map[string]string{"prefix": tc.local},
					map[string]string{"prefix": tc.remote},
				)
				cfg, err := ParseIPsecConfigWithGroups(tree, groups)
				if err != nil {
					t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
				}
				err = cfg.ValidateSPDPolicies()
				if !errors.Is(err, ErrSPDPolicy) {
					t.Fatalf("ValidateSPDPolicies(%s) err = %v, want ErrSPDPolicy", tc.name, err)
				}
				if !strings.Contains(err.Error(), "different address families") {
					t.Errorf("refusal %q does not report family mismatch", err.Error())
				}
			})
		}
	})

	t.Run("spd-compatible-empty-complement-is-inert", func(t *testing.T) {
		tree := spdTree("compat-v4",
			map[string]string{"action": "discard"},
			map[string]string{"prefix": "10.0.0.0/24"},
			map[string]string{"prefix": "@empty-v4"},
		)
		cfg, err := ParseIPsecConfigWithGroups(tree, groups)
		if err != nil {
			t.Fatalf("ParseIPsecConfigWithGroups: %v", err)
		}
		if err := cfg.ValidateSPDPolicies(); err != nil {
			t.Fatalf("ValidateSPDPolicies: %v", err)
		}
		pol := cfg.Policies["compat-v4"]
		if !pol.Inert || len(pol.EffectivePairs()) != 0 {
			t.Fatalf("compat-v4 = Inert:%v pairs:%d, want Inert:true pairs:0", pol.Inert, len(pol.EffectivePairs()))
		}
	})

	t.Run("selector-disjoint-empty-complement-refused-as-family-mismatch", func(t *testing.T) {
		// Even beside a second valid entry, entry 1 must fail as family mismatch.
		for _, tc := range []struct {
			name   string
			local  string
			remote string
		}{
			{"v4-with-empty-v6", "10.0.0.0/24", "@empty-v6"},
			{"v6-with-empty-v4", "2001:db8::/48", "@empty-v4"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tree := peerSelectorTree("p", "tunnel", []selectorSpec{
					{number: "1", local: tc.local, remote: tc.remote},
					{number: "2", local: "10.1.0.0/24", remote: "10.2.0.0/24"},
				})
				_, err := ParseIPsecConfigWithGroups(tree, groups)
				if !errors.Is(err, ErrTrafficSelectorPolicy) {
					t.Fatalf("ParseIPsecConfigWithGroups(%s) err = %v, want ErrTrafficSelectorPolicy", tc.name, err)
				}
				if !strings.Contains(err.Error(), "no address family in common") {
					t.Errorf("refusal %q does not report family mismatch", err.Error())
				}
			})
		}
	})

	t.Run("selector-compatible-empty-complement-contributes-zero-pairs", func(t *testing.T) {
		// Alone: refused as zero total pairs (not family mismatch).
		alone := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "10.0.0.0/24", remote: "@empty-v4"},
		})
		_, err := ParseIPsecConfigWithGroups(alone, groups)
		if !errors.Is(err, ErrTrafficSelectorPolicy) {
			t.Fatalf("alone err = %v, want ErrTrafficSelectorPolicy", err)
		}
		if !strings.Contains(err.Error(), "zero concrete selector pairs") {
			t.Errorf("alone refusal %q should report zero concrete pairs, not family mismatch", err.Error())
		}

		// Beside a valid entry: accepted, keeping only entry 2's pair.
		beside := peerSelectorTree("p", "tunnel", []selectorSpec{
			{number: "1", local: "10.0.0.0/24", remote: "@empty-v4"},
			{number: "2", local: "10.1.0.0/24", remote: "10.2.0.0/24"},
		})
		cfg, err := ParseIPsecConfigWithGroups(beside, groups)
		if err != nil {
			t.Fatalf("beside valid entry failed: %v", err)
		}
		got := cfg.Peers["p"].TrafficSelectors
		if len(got) != 1 || got[0].Number != "2" {
			t.Fatalf("got = %+v, want only entry 2", got)
		}
	})
}

func toAnySlice(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}
