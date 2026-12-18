// Design: docs/architecture/firewall/README.md -- Correlated pair and external set parsing and validation tests

package firewall

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestParseAndValidatePairAndExternalGroups validates parsing, lowering into
// firewall.Table/Set/Match, validation refusals, kernel set prefix isolation,
// deepCopyTables isolation, and offline packet evaluation for address-pair-group
// and external sources.
//
// VALIDATES: spec-tproxy-intercept-3-composite-and-external-sets AC-1, AC-3, AC-4.
// PREVENTS: prefix collision with pgp_ port groups, SetFlagConstant on
// concatenated sets, cross-table external set references, empty static pair
// groups in blocking rules, mixed-family pairs, family mismatches, and
// aliasing PairElements across LastApplied snapshots.
func TestParseAndValidatePairAndExternalGroups(t *testing.T) {
	t.Run("AC-1_dual_stack_pair_group_splits_in_inet", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			"address-pair-group": map[string]any{
				"intercept-pairs": map[string]any{
					"pair": map[string]any{
						"p1": map[string]any{"source": "192.0.2.0/24", "destination": "198.51.100.7"},
						"p2": map[string]any{"source": "2001:db8:1::/48", "destination": "2001:db8:2::1"},
					},
				},
			},
		})

		tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@intercept-pairs"`, ""), groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig: %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
		tbl := tables[0]
		if len(tbl.Sets) != 2 {
			t.Fatalf("len(Sets) = %d, want 2 (v4 + v6 pair sets)", len(tbl.Sets))
		}
		v4Set := tbl.Sets[0]
		if v4Set.Name != "pg2v4_intercept-pairs" || v4Set.Type != SetTypeIPv4Pair {
			t.Fatalf("v4Set = {%q %v}, want {pg2v4_intercept-pairs SetTypeIPv4Pair}", v4Set.Name, v4Set.Type)
		}
		if v4Set.Flags != SetFlagInterval {
			t.Fatalf("v4Set.Flags = %v, want SetFlagInterval only (no SetFlagConstant)", v4Set.Flags)
		}
		if len(v4Set.PairElements) != 1 ||
			v4Set.PairElements[0].Src != netip.MustParsePrefix("192.0.2.0/24") ||
			v4Set.PairElements[0].Dst != netip.MustParsePrefix("198.51.100.7/32") {
			t.Fatalf("v4Set.PairElements = %+v", v4Set.PairElements)
		}

		v6Set := tbl.Sets[1]
		if v6Set.Name != "pg2v6_intercept-pairs" || v6Set.Type != SetTypeIPv6Pair {
			t.Fatalf("v6Set = {%q %v}, want {pg2v6_intercept-pairs SetTypeIPv6Pair}", v6Set.Name, v6Set.Type)
		}
		if v6Set.Flags != SetFlagInterval {
			t.Fatalf("v6Set.Flags = %v, want SetFlagInterval only", v6Set.Flags)
		}
		if len(v6Set.PairElements) != 1 ||
			v6Set.PairElements[0].Src != netip.MustParsePrefix("2001:db8:1::/48") ||
			v6Set.PairElements[0].Dst != netip.MustParsePrefix("2001:db8:2::1/128") {
			t.Fatalf("v6Set.PairElements = %+v", v6Set.PairElements)
		}

		terms := tbl.Chains[0].Terms
		if len(terms) != 2 {
			t.Fatalf("len(Terms) = %d, want 2 (allow + allow_v6)", len(terms))
		}
		if terms[0].Name != "allow" || terms[0].NFProto != FamilyIP {
			t.Fatalf("terms[0] = {%q %v}, want {allow ip}", terms[0].Name, terms[0].NFProto)
		}
		if terms[1].Name != "allow_v6" || terms[1].NFProto != FamilyIP6 {
			t.Fatalf("terms[1] = {%q %v}, want {allow_v6 ip6}", terms[1].Name, terms[1].NFProto)
		}
		wantV4Match := MatchInSet{SetName: "pg2v4_intercept-pairs", MatchField: SetFieldSrcDstAddr}
		wantV6Match := MatchInSet{SetName: "pg2v6_intercept-pairs", MatchField: SetFieldSrcDstAddr}
		if terms[0].Matches[0] != wantV4Match {
			t.Fatalf("terms[0].Matches[0] = %+v, want %+v", terms[0].Matches[0], wantV4Match)
		}
		if terms[1].Matches[0] != wantV6Match {
			t.Fatalf("terms[1].Matches[0] = %+v, want %+v", terms[1].Matches[0], wantV6Match)
		}

		// Offline trace matches exact pair and misses cross-pair.
		hit, opErr := EvaluatePacket(tables, TraceQuery{
			Table:         "edge",
			Chain:         "input",
			SourceIP:      netip.MustParseAddr("192.0.2.42"),
			DestinationIP: netip.MustParseAddr("198.51.100.7"),
		})
		if opErr != nil {
			t.Fatalf("EvaluatePacket(hit) failed: %v", opErr)
		}
		if hit.Verdict != "accept" {
			t.Fatalf("correlated pair hit verdict = %q, want accept", hit.Verdict)
		}
		miss, opErr := EvaluatePacket(tables, TraceQuery{
			Table:         "edge",
			Chain:         "input",
			SourceIP:      netip.MustParseAddr("192.0.2.42"),
			DestinationIP: netip.MustParseAddr("198.51.100.8"),
		})
		if opErr != nil {
			t.Fatalf("EvaluatePacket(miss) failed: %v", opErr)
		}
		if miss.Verdict != "drop" {
			t.Fatalf("unpaired destination verdict = %q, want drop", miss.Verdict)
		}
	})

	t.Run("AC-1_external_address_and_pair_groups_interval_defaults_and_flags", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"bypass-default": map[string]any{
					"external": map[string]any{
						"family": "ipv4",
						"size":   "65536",
					},
				},
				"bypass-exact": map[string]any{
					"external": map[string]any{
						"family":   "ipv6",
						"interval": "false",
						"timeout":  "300",
					},
				},
			},
			"address-pair-group": map[string]any{
				"ext-pairs": map[string]any{
					"external": map[string]any{
						"family":  "ipv4",
						"size":    "100000",
						"timeout": "600",
					},
				},
			},
		})

		// Omitted interval defaults to true (SetFlagInterval).
		tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@bypass-default"`, ""), groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(@bypass-default): %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables(@bypass-default): %v", err)
		}
		s := tables[0].Sets[0]
		if s.Name != "pg4_bypass-default" || s.Type != SetTypeIPv4 {
			t.Fatalf("set = {%q %v}", s.Name, s.Type)
		}
		if s.Flags != SetFlagExternal|SetFlagInterval {
			t.Fatalf("Flags = %v, want SetFlagExternal|SetFlagInterval", s.Flags)
		}
		if s.Size != 65536 || s.Timeout != 0 {
			t.Fatalf("Size=%d Timeout=%d, want 65536, 0", s.Size, s.Timeout)
		}

		// Explicit interval=false omits SetFlagInterval; timeout sets SetFlagTimeout.
		tables, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"destination-address":"@bypass-exact"`, ""), groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(@bypass-exact): %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables(@bypass-exact): %v", err)
		}
		s = tables[0].Sets[0]
		if s.Name != "pg6_bypass-exact" || s.Type != SetTypeIPv6 {
			t.Fatalf("set = {%q %v}", s.Name, s.Type)
		}
		if s.Flags != SetFlagExternal|SetFlagTimeout {
			t.Fatalf("Flags = %v, want SetFlagExternal|SetFlagTimeout", s.Flags)
		}
		if s.Timeout != 300 {
			t.Fatalf("Timeout = %d, want 300", s.Timeout)
		}

		// External pair group supports size > DynamicSizeMax (100000) and timeout.
		tables, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@ext-pairs"`, ""), groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(@ext-pairs): %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables(@ext-pairs): %v", err)
		}
		s = tables[0].Sets[0]
		if s.Name != "pg2v4_ext-pairs" || s.Type != SetTypeIPv4Pair {
			t.Fatalf("set = {%q %v}", s.Name, s.Type)
		}
		if s.Flags != SetFlagExternal|SetFlagInterval|SetFlagTimeout {
			t.Fatalf("Flags = %v, want SetFlagExternal|SetFlagInterval|SetFlagTimeout", s.Flags)
		}
		if s.Size != 100000 || s.Timeout != 600 {
			t.Fatalf("Size=%d Timeout=%d, want 100000, 600", s.Size, s.Timeout)
		}
	})

	t.Run("AC-3_refusals", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"ext-inv": map[string]any{
					"invert":   "yes",
					"external": map[string]any{"family": "ipv4"},
				},
				"ext-ok": map[string]any{
					"external": map[string]any{"family": "ipv4"},
				},
			},
			"address-pair-group": map[string]any{
				"ext-pair-inv": map[string]any{
					"invert":   "yes",
					"external": map[string]any{"family": "ipv4"},
				},
				"empty-pair-inv": map[string]any{
					"invert": "yes",
				},
				"empty-pair": map[string]any{},
				"mixed-pair": map[string]any{
					"pair": map[string]any{
						"bad": map[string]any{"source": "192.0.2.0/24", "destination": "2001:db8::/32"},
					},
				},
				"v6-pairs": map[string]any{
					"pair": map[string]any{
						"p1": map[string]any{"source": "2001:db8:1::/48", "destination": "2001:db8:2::/48"},
					},
				},
				"v4-pairs": map[string]any{
					"pair": map[string]any{
						"p1": map[string]any{"source": "192.0.2.0/24", "destination": "198.51.100.0/24"},
					},
				},
				"ext-pair-v6": map[string]any{
					"external": map[string]any{"family": "ipv6"},
				},
				"ext-pair-ok": map[string]any{
					"external": map[string]any{"family": "ipv4"},
				},
			},
		})

		// 1. external address-group + invert yes
		_, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-address":"@ext-inv"`, ""), groups)
		if err == nil || !strings.Contains(err.Error(), "NFT_LOOKUP_F_INV") {
			t.Fatalf("external address-group + invert yes err = %v, want NFT_LOOKUP_F_INV refusal", err)
		}

		// 2. external pair-group + invert yes
		_, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@ext-pair-inv"`, ""), groups)
		if err == nil || !strings.Contains(err.Error(), "NFT_LOOKUP_F_INV") {
			t.Fatalf("external pair-group + invert yes err = %v, want NFT_LOOKUP_F_INV refusal", err)
		}

		// 3. empty static pair-group + invert yes
		_, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@empty-pair-inv"`, ""), groups)
		if err == nil || !strings.Contains(err.Error(), "cannot invert an empty address-pair-group") {
			t.Fatalf("empty static pair-group + invert yes err = %v", err)
		}

		// 4. empty static pair-group in drop rule
		_, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@empty-pair"`, `"drop":""`), groups)
		if err == nil || !strings.Contains(err.Error(), "only empty address-pair-groups") {
			t.Fatalf("empty static pair-group in drop rule err = %v", err)
		}

		// 5. mixed v4/v6 inside one pair
		_, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@mixed-pair"`, ""), groups)
		if err == nil || !strings.Contains(err.Error(), "mixes IPv4 and IPv6") {
			t.Fatalf("mixed v4/v6 pair err = %v", err)
		}

		// 6. v6-only pair group in family ip table (even beside usable v4 pair group!)
		_, err = ParseFirewallConfig(wrapSingleTermTable("ip", `"source-destination-address":["@v6-pairs","@v4-pairs"]`, ""), groups)
		if err == nil || !strings.Contains(err.Error(), "v6-pairs") {
			t.Fatalf("v6-only pair group in family ip table err = %v", err)
		}

		// 7. external family ipv6 pair group in family ip table
		_, err = ParseFirewallConfig(wrapSingleTermTable("ip", `"source-destination-address":"@ext-pair-v6"`, ""), groups)
		if err == nil || !strings.Contains(err.Error(), "ext-pair-v6") {
			t.Fatalf("external v6 pair group in family ip table err = %v", err)
		}

		// 8. add-to-group targeting external address-group
		_, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"protocol":"tcp"`, `"add-to-group":{"group":"@ext-ok","field":"source"},"accept":""`), groups)
		if err == nil || !strings.Contains(err.Error(), "instead of dynamic") {
			t.Fatalf("add-to-group targeting external group err = %v", err)
		}

		// 9. external address-group referenced by two firewall tables
		twoTablesAddr := `{"firewall":{"table":{
			"t1":{"family":"inet","chain":{"c1":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":{"r1":{"when":{"source-address":"@ext-ok"},"then":{"accept":""}}}}}},
			"t2":{"family":"inet","chain":{"c2":{"type":"filter","hook":"forward","priority":"0","policy":"accept","term":{"r2":{"when":{"source-address":"@ext-ok"},"then":{"accept":""}}}}}}
		}}}`
		parsedTwo, err := ParseFirewallConfig(twoTablesAddr, groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(two tables addr): %v", err)
		}
		err = ValidateTables(parsedTwo)
		opErr := requireOperErr(t, err)
		if !strings.Contains(opErr.Error(), "ext-ok") || !strings.Contains(opErr.Error(), "t1") || !strings.Contains(opErr.Error(), "t2") {
			t.Fatalf("two-table external address-group err = %v", err)
		}

		// 10. external address-pair-group referenced by two firewall tables
		twoTablesPair := `{"firewall":{"table":{
			"t1":{"family":"inet","chain":{"c1":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":{"r1":{"when":{"source-destination-address":"@ext-pair-ok"},"then":{"accept":""}}}}}},
			"t2":{"family":"inet","chain":{"c2":{"type":"filter","hook":"forward","priority":"0","policy":"accept","term":{"r2":{"when":{"source-destination-address":"@ext-pair-ok"},"then":{"accept":""}}}}}}
		}}}`
		parsedTwoPairs, err := ParseFirewallConfig(twoTablesPair, groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(two tables pair): %v", err)
		}
		err = ValidateTables(parsedTwoPairs)
		opErr = requireOperErr(t, err)
		if !strings.Contains(opErr.Error(), "ext-pair-ok") || !strings.Contains(opErr.Error(), "address-pair-group") {
			t.Fatalf("two-table external pair-group err = %v", err)
		}

		// 11. Set.Validate refuses SetFlagConstant on concatenated sets and external sets
		badConstPair := Set{
			Name:  "pg2v4_bad",
			Type:  SetTypeIPv4Pair,
			Flags: SetFlagInterval | SetFlagConstant,
		}
		if err := badConstPair.Validate(); err == nil {
			t.Fatal("SetFlagConstant on SetTypeIPv4Pair must fail Validate")
		}
		badExtConst := Set{
			Name:  "pg4_bad",
			Type:  SetTypeIPv4,
			Flags: SetFlagExternal | SetFlagConstant,
		}
		if err := badExtConst.Validate(); err == nil {
			t.Fatal("SetFlagConstant on SetFlagExternal must fail Validate")
		}
		badDynExt := Set{
			Name:  "pg4_bad",
			Type:  SetTypeIPv4,
			Flags: SetFlagDynamic | SetFlagExternal,
		}
		if err := badDynExt.Validate(); err == nil {
			t.Fatal("SetFlagDynamic | SetFlagExternal must fail Validate")
		}
		badInvertExt := []Table{{
			Name:   "ze_t",
			Family: FamilyInet,
			Sets: []Set{{
				Name:      "pg2v4_ext",
				Type:      SetTypeIPv4Pair,
				Flags:     SetFlagExternal | SetFlagInterval,
				GroupName: "ext",
			}},
			Chains: []Chain{{
				Name:   "in",
				IsBase: true,
				Type:   ChainFilter,
				Hook:   HookInput,
				Policy: PolicyAccept,
				Terms: []Term{{
					Name:    "r1",
					Matches: []Match{MatchInSet{SetName: "pg2v4_ext", MatchField: SetFieldSrcDstAddr, Invert: true}},
					Actions: []Action{Accept{}},
				}},
			}},
		}}
		if err := ValidateTables(badInvertExt); err == nil || !strings.Contains(err.Error(), "NFT_LOOKUP_F_INV") {
			t.Fatalf("MatchInSet Invert on external set err = %v, want NFT_LOOKUP_F_INV refusal", err)
		}
	})

	t.Run("AC-4_prefix_isolation_vs_pgp_port_groups", func(t *testing.T) {
		portName := GroupSetName(policygroup.KindPort, "", "web")
		v4AddrName := GroupSetName(policygroup.KindAddress, "ipv4", "web")
		v6AddrName := GroupSetName(policygroup.KindAddress, "ipv6", "web")
		v4PairName := GroupSetName(policygroup.KindAddressPair, "ipv4", "web")
		v6PairName := GroupSetName(policygroup.KindAddressPair, "ipv6", "web")

		if portName != "pgp_web" {
			t.Fatalf("port set name = %q, want pgp_web", portName)
		}
		if v4PairName != "pg2v4_web" || v6PairName != "pg2v6_web" {
			t.Fatalf("pair set names = (%q, %q), want (pg2v4_web, pg2v6_web)", v4PairName, v6PairName)
		}
		allNames := map[string]bool{
			portName:   true,
			v4AddrName: true,
			v6AddrName: true,
			v4PairName: true,
			v6PairName: true,
		}
		if len(allNames) != 5 {
			t.Fatalf("set name collision among %v", allNames)
		}

		// Long group name (> 255 bytes) hashes distinctly per kind and family.
		longName := strings.Repeat("a", 260)
		longPort := GroupSetName(policygroup.KindPort, "", longName)
		longV4Pair := GroupSetName(policygroup.KindAddressPair, "ipv4", longName)
		longV6Pair := GroupSetName(policygroup.KindAddressPair, "ipv6", longName)
		if !strings.HasPrefix(longV4Pair, GroupSetPrefixHash) || !strings.HasPrefix(longV6Pair, GroupSetPrefixHash) {
			t.Fatalf("long pair names did not hash: %q, %q", longV4Pair, longV6Pair)
		}
		if longPort == longV4Pair || longV4Pair == longV6Pair || longPort == longV6Pair {
			t.Fatalf("long hashed names collided: port=%q v4=%q v6=%q", longPort, longV4Pair, longV6Pair)
		}
	})

	t.Run("deepCopyTables_clones_PairElements", func(t *testing.T) {
		orig := []Table{{
			Name:   "ze_edge",
			Family: FamilyInet,
			Sets: []Set{{
				Name:      "pg2v4_pairs",
				Type:      SetTypeIPv4Pair,
				Flags:     SetFlagInterval,
				GroupName: "pairs",
				PairElements: []SetElementPair{{
					Src: netip.MustParsePrefix("192.0.2.0/24"),
					Dst: netip.MustParsePrefix("198.51.100.0/24"),
				}},
			}},
		}}
		copied := deepCopyTables(orig)
		copied[0].Sets[0].PairElements[0].Src = netip.MustParsePrefix("10.0.0.0/8")
		if orig[0].Sets[0].PairElements[0].Src != netip.MustParsePrefix("192.0.2.0/24") {
			t.Fatal("deepCopyTables aliased PairElements slice")
		}
	})

	t.Run("nested_pairs_refused_at_parse_build_and_set_validate", func(t *testing.T) {
		groups := policygroup.FromSection(map[string]any{
			"address-pair-group": map[string]any{
				"nested-v4": map[string]any{
					"pair": map[string]any{
						"outer": map[string]any{"source": "10.0.0.0/8", "destination": "198.51.100.0/24"},
						"inner": map[string]any{"source": "10.1.0.0/16", "destination": "198.51.100.0/24"},
					},
				},
				"nested-v6": map[string]any{
					"pair": map[string]any{
						"outer6": map[string]any{"source": "2001:db8::/32", "destination": "2001:db8:100::/48"},
						"inner6": map[string]any{"source": "2001:db8:1::/48", "destination": "2001:db8:100::/48"},
					},
				},
				"disjoint": map[string]any{
					"pair": map[string]any{
						"p1": map[string]any{"source": "10.0.0.0/8", "destination": "198.51.100.0/24"},
						"p2": map[string]any{"source": "10.1.0.0/16", "destination": "198.51.101.0/24"},
						"p3": map[string]any{"source": "2001:db8::/32", "destination": "2001:db8:100::/48"},
						"p4": map[string]any{"source": "2001:db8:1::/48", "destination": "2001:db8:200::/48"},
					},
				},
			},
		})

		// 1. ParseFirewallConfig refuses nested IPv4 and IPv6 pairs naming both pairs.
		_, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@nested-v4"`, ""), groups)
		opErr := requireOperErr(t, err)
		for _, want := range []string{"nested-v4", "outer", "10.0.0.0/8 -> 198.51.100.0/24", "inner", "10.1.0.0/16 -> 198.51.100.0/24"} {
			if !strings.Contains(opErr.Error(), want) {
				t.Errorf("ParseFirewallConfig(nested-v4) error %q missing %q", opErr.Error(), want)
			}
		}

		_, err = ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@nested-v6"`, ""), groups)
		opErr = requireOperErr(t, err)
		for _, want := range []string{"nested-v6", "outer6", "2001:db8::/32 -> 2001:db8:100::/48", "inner6", "2001:db8:1::/48 -> 2001:db8:100::/48"} {
			if !strings.Contains(opErr.Error(), want) {
				t.Errorf("ParseFirewallConfig(nested-v6) error %q missing %q", opErr.Error(), want)
			}
		}

		// 2. buildPairGroupSet refuses nested pairs even when called directly.
		_, err = buildPairGroupSet("direct-v4", false, []policygroup.AddressPair{
			{Name: "p1", Src: netip.MustParsePrefix("10.0.0.0/8"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
			{Name: "p2", Src: netip.MustParsePrefix("10.1.0.0/16"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
		})
		opErr = requireOperErr(t, err)
		for _, want := range []string{"direct-v4", "p1", "p2", "10.0.0.0/8 -> 198.51.100.0/24", "10.1.0.0/16 -> 198.51.100.0/24"} {
			if !strings.Contains(opErr.Error(), want) {
				t.Errorf("buildPairGroupSet(direct-v4) error %q missing %q", opErr.Error(), want)
			}
		}

		// 3. Set.Validate refuses nested PairElements directly (mirror path for programmatic callers).
		badSetV4 := Set{
			Name:      "pg2v4_prog",
			Type:      SetTypeIPv4Pair,
			Flags:     SetFlagInterval,
			GroupName: "prog",
			PairElements: []SetElementPair{
				{Src: netip.MustParsePrefix("10.0.0.0/8"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
				{Src: netip.MustParsePrefix("10.1.0.0/16"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
			},
		}
		opErr = requireOperErr(t, badSetV4.Validate())
		for _, want := range []string{"pg2v4_prog", "10.0.0.0/8 -> 198.51.100.0/24", "10.1.0.0/16 -> 198.51.100.0/24"} {
			if !strings.Contains(opErr.Error(), want) {
				t.Errorf("Set.Validate(badSetV4) error %q missing %q", opErr.Error(), want)
			}
		}

		badSetV6 := Set{
			Name:  "pg2v6_prog",
			Type:  SetTypeIPv6Pair,
			Flags: SetFlagInterval,
			PairElements: []SetElementPair{
				{Src: netip.MustParsePrefix("2001:db8::/32"), Dst: netip.MustParsePrefix("2001:db8:100::/48")},
				{Src: netip.MustParsePrefix("2001:db8:1::/48"), Dst: netip.MustParsePrefix("2001:db8:100::/48")},
			},
		}
		opErr = requireOperErr(t, badSetV6.Validate())
		for _, want := range []string{"pg2v6_prog", "2001:db8::/32 -> 2001:db8:100::/48", "2001:db8:1::/48 -> 2001:db8:100::/48"} {
			if !strings.Contains(opErr.Error(), want) {
				t.Errorf("Set.Validate(badSetV6) error %q missing %q", opErr.Error(), want)
			}
		}

		// 4. Disjoint/non-nested pairs remain accepted across ParseFirewallConfig and ValidateTables.
		tables, err := ParseFirewallConfig(wrapSingleTermTable("inet", `"source-destination-address":"@disjoint"`, ""), groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(disjoint): %v", err)
		}
		if err := ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables(disjoint): %v", err)
		}
	})

	t.Run("external_pair_group_errors_name_address_pair_group", func(t *testing.T) {
		cases := []struct {
			name  string
			group map[string]any
		}{
			{
				name:  "bad-block",
				group: map[string]any{"external": "not-a-map"},
			},
			{
				name:  "bad-family",
				group: map[string]any{"external": map[string]any{"family": "inet"}},
			},
			{
				name:  "bad-interval",
				group: map[string]any{"external": map[string]any{"family": "ipv4", "interval": "maybe"}},
			},
			{
				name:  "bad-size",
				group: map[string]any{"external": map[string]any{"family": "ipv4", "size": "-1"}},
			},
			{
				name:  "bad-timeout",
				group: map[string]any{"external": map[string]any{"family": "ipv6", "timeout": "not-a-number"}},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := policygroup.ParsePairGroup(tc.name, tc.group)
				opErr := requireOperErr(t, err)
				wantPrefix := "policy address-pair-group " + tc.name
				if !strings.Contains(opErr.Problem(), wantPrefix) {
					t.Errorf("Problem = %q, want substring %q", opErr.Problem(), wantPrefix)
				}
				if !strings.Contains(opErr.Fix(), wantPrefix) {
					t.Errorf("Fix = %q, want substring %q", opErr.Fix(), wantPrefix)
				}
				if strings.Contains(opErr.Problem(), "policy address-group ") {
					t.Errorf("Problem = %q must not name unary policy address-group", opErr.Problem())
				}
				if strings.Contains(opErr.Fix(), "policy address-group ") {
					t.Errorf("Fix = %q must not name unary policy address-group", opErr.Fix())
				}
			})
		}

		// Unary external address-group errors continue to name policy address-group.
		_, _, err := policygroup.ParsePacketSet("bad-unary-ext", map[string]any{
			"external": map[string]any{"family": "inet"},
		})
		opErr := requireOperErr(t, err)
		if !strings.Contains(opErr.Problem(), "policy address-group bad-unary-ext") {
			t.Errorf("unary Problem = %q, want policy address-group bad-unary-ext", opErr.Problem())
		}
		if !strings.Contains(opErr.Fix(), "policy address-group bad-unary-ext") {
			t.Errorf("unary Fix = %q, want policy address-group bad-unary-ext", opErr.Fix())
		}
	})
}
