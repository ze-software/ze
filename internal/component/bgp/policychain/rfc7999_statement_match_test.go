// Design: docs/architecture/core-design.md -- in-process BGP policy statement community matching and RTBH
// Related: statement_ops.go -- inline BGP community matching (including well-known blackhole)
// RFC: standards/rfc/short/rfc7999.md -- Section 4 BLACKHOLE community explicit operator agreement

package policychain

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// RFC requirement: RFC7999-4-1 negative -- the counter-case of the row: an
// explicit configuration directive (a statement naming the BLACKHOLE community)
// is present, so the route carrying 65535:666 has its next-hop rewritten to the
// discard address 192.0.2.1 the operator named. The discard in this test
// follows from the directive, which is why the pass-through below follows from
// its absence.
// The route is announced with no prefix authorization in scope: this unit does
// not check the covering-prefix condition of RFC 7999 Section 3.3.
//
// VALIDATES: Explicit `when { community [ blackhole ]; }` and `65535:666`
// directives rewrite NEXT_HOP to the configured discard address on routes
// carrying 65535:666.
// PREVENTS: Failure to honor explicit operator-configured RTBH directives.
func TestBlackholeCommunityRewritesNextHopWhenAgreed(t *testing.T) {
	family.RegisterTestFamilies()

	for _, spelling := range []string{"blackhole", "65535:666"} {
		t.Run(spelling, func(t *testing.T) {
			stmt := policy.Instance{
				Name: "RTBH",
				Type: policy.StatementFilterType,
				Config: makeStatementConfig("", stmtRuleSpec{
					name: "blackhole-discard",
					cfg: map[string]any{
						"when":   map[string]any{"community": []any{spelling}},
						"set":    map[string]any{"next-hop": "192.0.2.1"},
						"action": "continue",
					},
				}),
			}
			chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{},
				[]policy.Instance{stmt}, Member{Name: "RTBH"})

			// 65535:666 = 0xFFFF029A
			wire := buildTestUpdateWithPrefixes(t, [][]byte{community(0xff, 0xff, 0x02, 0x9a)},
				netip.MustParsePrefix("10.100.0.1/32"))
			var view policyview.View
			var sets RunSets
			var acc filterapi.ModAccumulator
			view.Reset(wire, policyview.Session{})
			if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
				t.Fatalf("outcome = %+v, want accept", outcome)
			}
			if err := chain.Apply(&view, &sets, &acc); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			view.Clear()

			wantNH := []byte{192, 0, 2, 1}
			found := false
			for _, op := range acc.Ops() {
				if op.Code == uint8(attribute.AttrNextHop) && op.Action == filterapi.AttrModSet && bytes.Equal(op.Buf, wantNH) {
					found = true
				}
			}
			if !found {
				t.Fatalf("ops = %+v, want AttrNextHop replace 192.0.2.1", acc.Ops())
			}
		})
	}
}

// RFC requirement: RFC7999-4-1 positive -- without an explicit configuration
// directive for BLACKHOLE (the operator's statement names 65001:100 only), the
// route carrying 65535:666 is accepted with no change: its next-hop stays the
// one the peer announced, so no traffic toward 10.100.0.1/32 is discarded.
//
// VALIDATES: Routes tagged with 65535:666 pass untouched when no explicit
// BLACKHOLE rule is configured.
// PREVENTS: Implicit traffic blackholing without operator agreement.
func TestBlackholeCommunityLeavesNextHopAloneWithoutAgreement(t *testing.T) {
	family.RegisterTestFamilies()

	stmt := policy.Instance{
		Name: "RTBH",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("", stmtRuleSpec{
			name: "other-community",
			cfg: map[string]any{
				"when":   map[string]any{"community": []any{"65001:100"}},
				"set":    map[string]any{"next-hop": "192.0.2.1"},
				"action": "continue",
			},
		}),
	}
	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{},
		[]policy.Instance{stmt}, Member{Name: "RTBH"})

	wire := buildTestUpdateWithPrefixes(t, [][]byte{community(0xff, 0xff, 0x02, 0x9a)},
		netip.MustParsePrefix("10.100.0.1/32"))
	var view policyview.View
	var sets RunSets
	var acc filterapi.ModAccumulator
	view.Reset(wire, policyview.Session{})
	if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
		t.Fatalf("outcome = %+v, want accept", outcome)
	}
	if err := chain.Apply(&view, &sets, &acc); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	view.Clear()
	if len(acc.Ops()) != 0 {
		t.Fatalf("ops = %+v, want no change when BLACKHOLE is not configured", acc.Ops())
	}
}

// TestOperatorOwnCommunityRewritesNextHop verifies that an operator's private
// RTBH community works identically to the well-known BLACKHOLE community.
//
// VALIDATES: Inline community matching works for arbitrary ASN:VAL communities.
// PREVENTS: Special-casing only well-known communities for RTBH next-hop sets.
func TestOperatorOwnCommunityRewritesNextHop(t *testing.T) {
	family.RegisterTestFamilies()

	stmt := policy.Instance{
		Name: "RTBH",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("", stmtRuleSpec{
			name: "custom-rtbh",
			cfg: map[string]any{
				"when":   map[string]any{"community": []any{"65001:666"}},
				"set":    map[string]any{"next-hop": "192.0.2.1"},
				"action": "continue",
			},
		}),
	}
	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{},
		[]policy.Instance{stmt}, Member{Name: "RTBH"})

	// 65001:666 = 0xFDE9029A
	wire := buildTestUpdateWithPrefixes(t, [][]byte{community(0xfd, 0xe9, 0x02, 0x9a)},
		netip.MustParsePrefix("10.100.0.1/32"))
	var view policyview.View
	var sets RunSets
	var acc filterapi.ModAccumulator
	view.Reset(wire, policyview.Session{})
	if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
		t.Fatalf("outcome = %+v, want accept", outcome)
	}
	if err := chain.Apply(&view, &sets, &acc); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	view.Clear()

	wantNH := []byte{192, 0, 2, 1}
	found := false
	for _, op := range acc.Ops() {
		if op.Code == uint8(attribute.AttrNextHop) && op.Action == filterapi.AttrModSet && bytes.Equal(op.Buf, wantNH) {
			found = true
		}
	}
	if !found {
		t.Fatalf("ops = %+v, want AttrNextHop replace 192.0.2.1", acc.Ops())
	}
}

// TestStatementWithoutWhenAppliesToEveryRoute verifies that a statement rule
// with no `when` container matches and rewrites every route.
//
// VALIDATES: Omitted `when` container matches unconditionally.
// PREVENTS: Skipping unconditional attribute edits on statements without `when`.
func TestStatementWithoutWhenAppliesToEveryRoute(t *testing.T) {
	family.RegisterTestFamilies()

	stmt := policy.Instance{
		Name: "LP",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("", stmtRuleSpec{
			name: "always-lp",
			cfg: map[string]any{
				"set":    map[string]any{"local-preference": "200"},
				"action": "continue",
			},
		}),
	}
	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{},
		[]policy.Instance{stmt}, Member{Name: "LP"})

	wire := buildTestUpdateWithPrefixes(t, nil, netip.MustParsePrefix("10.100.0.1/32"))
	var view policyview.View
	var sets RunSets
	var acc filterapi.ModAccumulator
	view.Reset(wire, policyview.Session{})
	if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
		t.Fatalf("outcome = %+v, want accept", outcome)
	}
	if err := chain.Apply(&view, &sets, &acc); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	view.Clear()

	if !hasAttrOp(acc.Ops(), uint8(attribute.AttrLocalPref), filterapi.AttrModSet) {
		t.Fatalf("ops = %+v, want AttrLocalPref AttrModSet", acc.Ops())
	}
}

func largeCommunityAttr(values ...attribute.LargeCommunity) []byte {
	raw := make([]byte, 0, len(values)*12)
	for _, v := range values {
		raw = binary.BigEndian.AppendUint32(raw, v.GlobalAdmin)
		raw = binary.BigEndian.AppendUint32(raw, v.LocalData1)
		raw = binary.BigEndian.AppendUint32(raw, v.LocalData2)
	}
	return pathAttr(0xc0, attribute.AttrLargeCommunity, raw)
}

func extCommunityAttr(values ...attribute.ExtendedCommunity) []byte {
	raw := make([]byte, 0, len(values)*8)
	for _, v := range values {
		raw = append(raw, v[:]...)
	}
	return pathAttr(0xc0, attribute.AttrExtCommunity, raw)
}

// TestStatementInlineWhenRefusals verifies that invalid inline community values
// and unknown keys inside a statement rule's `when` container are refused at
// compile time.
//
// VALIDATES: Compile refuses malformed standard, large, and extended
// communities (including invalid hex) and unknown condition keys inside `when`.
// PREVENTS: Silent ignoring of unparseable or unrecognized `when` conditions.
func TestStatementInlineWhenRefusals(t *testing.T) {
	t.Run("unknown_key_inside_when", func(t *testing.T) {
		reg, err := policy.NewRegistry(policy.Instance{
			Name: "BAD-KEY",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("", stmtRuleSpec{
				name: "r1",
				cfg: map[string]any{
					"when":   map[string]any{"unknown-condition": "10.0.0.0/8"},
					"set":    map[string]any{"med": "10"},
					"action": "continue",
				},
			}),
		})
		if err != nil {
			t.Fatalf("NewRegistry: %v", err)
		}
		if _, err := Compile(stmtTestImportAttach, reg, []Member{{Name: "BAD-KEY"}}, policy.FinalAccept, Bases{}); err == nil {
			t.Fatal("unknown key inside when was accepted, want compile refusal")
		}
	})

	for _, tc := range []struct {
		field string
		value string
	}{
		{stmtAttrCommunity, "not-a-community"},
		{stmtAttrLargeCommunity, "1:2:4294967296"},
		{stmtAttrExtCommunity, "target:65000:4294967296"},
		{stmtAttrExtCommunity, "0002fde8000000gg"},
	} {
		t.Run("invalid_"+tc.field+"_"+tc.value, func(t *testing.T) {
			reg, err := policy.NewRegistry(policy.Instance{
				Name: "BAD-WHEN",
				Type: policy.StatementFilterType,
				Config: makeStatementConfig("", stmtRuleSpec{
					name: "r1",
					cfg: map[string]any{
						"when":   map[string]any{tc.field: []any{tc.value}},
						"set":    map[string]any{"med": "10"},
						"action": "continue",
					},
				}),
			})
			if err != nil {
				t.Fatalf("NewRegistry: %v", err)
			}
			if _, err := Compile(stmtTestImportAttach, reg, []Member{{Name: "BAD-WHEN"}}, policy.FinalAccept, Bases{}); err == nil {
				t.Fatalf("invalid when %s %q was accepted, want compile refusal", tc.field, tc.value)
			}
		})
	}
}

// TestStatementInlineCommunityMatchRewritesOnlyMatchingRoute verifies that
// inline `when` standard, large, and extended community matchers (including
// zero-padded decimal large communities, route target, site of origin, and raw
// 16-hex-digit extended communities) rewrite matching routes and leave
// non-matching routes untouched.
//
// VALIDATES: Inline community matching across RFC 1997, RFC 8092, and RFC 4360
// forms applies set operations only to matching routes and emits zero ops for
// non-matching routes.
// PREVENTS: Format-dependent mismatches or leaking edits onto non-matching routes.
func TestStatementInlineCommunityMatchRewritesOnlyMatchingRoute(t *testing.T) {
	family.RegisterTestFamilies()

	target20 := attribute.ExtendedCommunity{0, 2, 0xfd, 0xe8, 0, 0, 0, 20}
	target10 := attribute.ExtendedCommunity{0, 2, 0xfd, 0xe8, 0, 0, 0, 10}
	origin20 := attribute.ExtendedCommunity{0, 3, 0xfd, 0xe8, 0, 0, 0, 20}
	wantNH := []byte{192, 0, 2, 1}

	for _, tc := range []struct {
		name       string
		field      string
		configured string
		matchAttr  []byte
		otherAttr  []byte
	}{
		{
			name:       "numeric_well_known",
			field:      stmtAttrCommunity,
			configured: "65535:666",
			matchAttr:  community(0xff, 0xff, 0x02, 0x9a),
			otherAttr:  community(0xff, 0xff, 0xff, 0x01),
		},
		{
			name:       "large_decimal_leading_zeros",
			field:      stmtAttrLargeCommunity,
			configured: "065001:00100:00200",
			matchAttr:  largeCommunityAttr(attribute.LargeCommunity{GlobalAdmin: 65001, LocalData1: 100, LocalData2: 200}),
			otherAttr:  largeCommunityAttr(attribute.LargeCommunity{GlobalAdmin: 65001, LocalData1: 100, LocalData2: 201}),
		},
		{
			name:       "extended_route_target",
			field:      stmtAttrExtCommunity,
			configured: "target:65000:20",
			matchAttr:  extCommunityAttr(target20),
			otherAttr:  extCommunityAttr(target10),
		},
		{
			name:       "extended_site_of_origin",
			field:      stmtAttrExtCommunity,
			configured: "origin:65000:20",
			matchAttr:  extCommunityAttr(origin20),
			otherAttr:  extCommunityAttr(target20),
		},
		{
			name:       "extended_raw_hex",
			field:      stmtAttrExtCommunity,
			configured: "0002FDE800000014",
			matchAttr:  extCommunityAttr(target20),
			otherAttr:  extCommunityAttr(target10),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stmt := policy.Instance{
				Name: "SERVICE",
				Type: policy.StatementFilterType,
				Config: makeStatementConfig("", stmtRuleSpec{
					name: "rewrite",
					cfg: map[string]any{
						"when":   map[string]any{tc.field: []any{tc.configured}},
						"set":    map[string]any{"next-hop": "192.0.2.1"},
						"action": "continue",
					},
				}),
			}
			chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalAccept, Bases{},
				[]policy.Instance{stmt}, Member{Name: "SERVICE"})

			// Matching route is rewritten.
			wireMatch := buildTestUpdateWithPrefixes(t, [][]byte{tc.matchAttr}, netip.MustParsePrefix("10.100.0.1/32"))
			var view policyview.View
			var sets RunSets
			var acc filterapi.ModAccumulator
			view.Reset(wireMatch, policyview.Session{})
			if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
				t.Fatalf("matching outcome = %+v, want accept", outcome)
			}
			if err := chain.Apply(&view, &sets, &acc); err != nil {
				t.Fatalf("matching Apply: %v", err)
			}
			view.Clear()

			found := false
			for _, op := range acc.Ops() {
				if op.Code == uint8(attribute.AttrNextHop) && op.Action == filterapi.AttrModSet && bytes.Equal(op.Buf, wantNH) {
					found = true
				}
			}
			if !found {
				t.Fatalf("matching route ops = %+v, want AttrNextHop replace 192.0.2.1", acc.Ops())
			}

			// Non-matching route passes untouched with zero ops.
			wireOther := buildTestUpdateWithPrefixes(t, [][]byte{tc.otherAttr}, netip.MustParsePrefix("10.100.0.1/32"))
			acc.Reset()
			view.Reset(wireOther, policyview.Session{})
			if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
				t.Fatalf("non-matching outcome = %+v, want accept", outcome)
			}
			if err := chain.Apply(&view, &sets, &acc); err != nil {
				t.Fatalf("non-matching Apply: %v", err)
			}
			view.Clear()
			if len(acc.Ops()) != 0 {
				t.Fatalf("non-matching route ops = %+v, want empty (untouched)", acc.Ops())
			}
		})
	}
}

// TestInlineCommunityGroupMatchesBoundaryCases tests inlineCommunityGroup.matches
// and wireCarriesCommunity on negative and boundary cases: absent community
// attributes, multi-value attributes, cross-attribute non-matches, whole-value
// non-matches, and wire boundary alignment.
//
// VALIDATES: inlineCommunityGroup.matches returns false when no community
// attribute is present, matches when the target sits beside other values in a
// multi-value attribute, never matches across standard vs large attributes,
// matches whole values (never prefix substrings like 65001:1:20 vs 65001:1:2),
// and wireCarriesCommunity checks only aligned community boundaries.
// PREVENTS: False positive community matches across attribute boundaries,
// unaligned byte spans, or partial value prefixes.
func TestInlineCommunityGroupMatchesBoundaryCases(t *testing.T) {
	family.RegisterTestFamilies()

	stdGroups, _, err := parseInlineCommunities("S", "r1", map[string]any{
		stmtAttrCommunity: []any{"blackhole"},
	})
	if err != nil || len(stdGroups) != 1 {
		t.Fatalf("parseInlineCommunities(standard) = (%d groups, %v), want 1, nil", len(stdGroups), err)
	}
	largeGroups, _, err := parseInlineCommunities("S", "r1", map[string]any{
		stmtAttrLargeCommunity: []any{"65001:1:2"},
	})
	if err != nil || len(largeGroups) != 1 {
		t.Fatalf("parseInlineCommunities(large) = (%d groups, %v), want 1, nil", len(largeGroups), err)
	}

	stdGroup := &stdGroups[0]
	largeGroup := &largeGroups[0]

	multiStdFirst := pathAttr(0xc0, attribute.AttrCommunity, []byte{
		0xff, 0xff, 0x02, 0x9a, // 65535:666 (blackhole)
		0xff, 0xff, 0xff, 0x01, // no-export
	})
	multiStdSecond := pathAttr(0xc0, attribute.AttrCommunity, []byte{
		0xfd, 0xe9, 0x00, 0x64, // 65001:100
		0xff, 0xff, 0x02, 0x9a, // 65535:666 (blackhole)
	})
	otherStd := community(0xfd, 0xe9, 0x00, 0x64) // 65001:100
	multiLarge := largeCommunityAttr(
		attribute.LargeCommunity{GlobalAdmin: 65001, LocalData1: 1, LocalData2: 1},
		attribute.LargeCommunity{GlobalAdmin: 65001, LocalData1: 1, LocalData2: 2},
	)
	prefixTrapLarge := largeCommunityAttr(
		attribute.LargeCommunity{GlobalAdmin: 65001, LocalData1: 1, LocalData2: 20},
	)
	medOnly := uint32Attr(0x80, attribute.AttrMED, 10)

	for _, tc := range []struct {
		name  string
		group *inlineCommunityGroup
		attrs [][]byte
		want  bool
	}{
		{"standard_multi_value_first", stdGroup, [][]byte{multiStdFirst, medOnly}, true},
		{"standard_multi_value_second", stdGroup, [][]byte{multiStdSecond, medOnly}, true},
		{"large_multi_value_present", largeGroup, [][]byte{multiLarge}, true},
		{"standard_other_value_absent", stdGroup, [][]byte{otherStd, medOnly}, false},
		{"no_community_attribute_standard", stdGroup, [][]byte{medOnly}, false},
		{"no_community_attribute_large", largeGroup, [][]byte{medOnly}, false},
		{"cross_attribute_standard_matcher_against_large_only", stdGroup, [][]byte{multiLarge}, false},
		{"cross_attribute_large_matcher_against_standard_only", largeGroup, [][]byte{multiStdFirst}, false},
		{"whole_value_non_match_65001_1_20_vs_65001_1_2", largeGroup, [][]byte{prefixTrapLarge}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := buildTestUpdateWithPrefixes(t, tc.attrs, netip.MustParsePrefix("10.100.0.1/32"))
			var view policyview.View
			view.Reset(wire, policyview.Session{})
			defer view.Clear()
			got, matchErr := tc.group.matches(&view)
			if matchErr != nil {
				t.Fatalf("matches unexpected error: %v", matchErr)
			}
			if got != tc.want {
				t.Fatalf("matches = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("wire_carries_community_alignment", func(t *testing.T) {
		// Two 4-byte standard communities: [00 01 aa bb] [cc dd 00 02].
		// Needle [aa bb cc dd] spans bytes [2:6] across the boundary and MUST NOT match.
		twoComms := []byte{0x00, 0x01, 0xaa, 0xbb, 0xcc, 0xdd, 0x00, 0x02}
		if wireCarriesCommunity(twoComms, []byte{0xaa, 0xbb, 0xcc, 0xdd}) {
			t.Fatal("wireCarriesCommunity matched an unaligned cross-boundary span")
		}
		if !wireCarriesCommunity(twoComms, []byte{0xcc, 0xdd, 0x00, 0x02}) {
			t.Fatal("wireCarriesCommunity missed an aligned second community")
		}
	})
}
