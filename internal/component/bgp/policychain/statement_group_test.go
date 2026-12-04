// Design: docs/architecture/core-design.md -- multi-prefix BGP UPDATE grouping and per-rule tracing tests
// Related: statement_group.go -- Chain.NeedsPrefixSplit, Chain.RunGrouped, PrefixGroup
// Related: sets.go -- Sets.Equal
// Related: trace.go -- RuleTrace and MemberTrace.Rules

package policychain

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// TestSetsEqualCoversEveryField proves Sets.Equal compares all attribute,
// community, intent, next-hop, and treatment fields while ignoring NLRI drops
// and per-run scratch so multi-prefix grouping collapses identical edits.
//
// VALIDATES: Sets.Equal across attribute edits, communities, intents, and NLRI drop exclusion.
// PREVENTS: False splits caused by differing DropNLRI offsets or false merges across differing attribute edits.
func TestSetsEqualCoversEveryField(t *testing.T) {
	var a, b Sets
	if !a.Equal(&b) {
		t.Fatal("two zero Sets must compare equal")
	}

	if err := a.LocalPreference(NumericActionSet, 200); err != nil {
		t.Fatal(err)
	}
	if a.Equal(&b) {
		t.Fatal("Sets with LOCAL_PREF 200 must not equal empty Sets")
	}
	if err := b.LocalPreference(NumericActionSet, 200); err != nil {
		t.Fatal(err)
	}
	if !a.Equal(&b) {
		t.Fatal("Sets with identical LOCAL_PREF must compare equal")
	}

	// NLRI drops and display scratch must NOT affect Equal.
	if err := a.DropNLRI(NLRISectionAnnounce, 0); err != nil {
		t.Fatal(err)
	}
	b.display = true
	if !a.Equal(&b) {
		t.Fatal("Sets differing only in DropNLRI and scratch must compare equal")
	}

	// Distinct communities must compare unequal.
	if err := a.AddCommunity(65001<<16 | 100); err != nil {
		t.Fatal(err)
	}
	if a.Equal(&b) {
		t.Fatal("Sets with extra community must compare unequal")
	}
	if err := b.AddCommunity(65001<<16 | 100); err != nil {
		t.Fatal(err)
	}
	if !a.Equal(&b) {
		t.Fatal("Sets with matching community must compare equal")
	}

	// Distinct next-hop intent must compare unequal.
	if err := a.NextHopMode(NextHopModeSelf, false); err != nil {
		t.Fatal(err)
	}
	if a.Equal(&b) {
		t.Fatal("Sets with different next-hop intent must compare unequal")
	}
	if err := b.NextHopMode(NextHopModeSelf, false); err != nil {
		t.Fatal(err)
	}
	if !a.Equal(&b) {
		t.Fatal("Sets with matching next-hop intent must compare equal")
	}

	// Distinct origin / large community / prepend must compare unequal.
	if err := a.Origin(attribute.OriginIGP); err != nil {
		t.Fatal(err)
	}
	if a.Equal(&b) {
		t.Fatal("Sets with different origin must compare unequal")
	}
	if err := b.Origin(attribute.OriginIGP); err != nil {
		t.Fatal(err)
	}
	lc := attribute.LargeCommunity{GlobalAdmin: 65001, LocalData1: 1, LocalData2: 2}
	if err := a.AddLargeCommunity(lc); err != nil {
		t.Fatal(err)
	}
	if a.Equal(&b) {
		t.Fatal("Sets with different large community must compare unequal")
	}
	if err := b.AddLargeCommunity(lc); err != nil {
		t.Fatal(err)
	}
	if err := a.PrependASPath(2); err != nil {
		t.Fatal(err)
	}
	if a.Equal(&b) {
		t.Fatal("Sets with different AS-path prepend must compare unequal")
	}
	if err := b.PrependASPath(2); err != nil {
		t.Fatal(err)
	}
	if !a.Equal(&b) {
		t.Fatal("Sets with identical fields must compare equal")
	}
	if err := a.StripFamily(family.IPv6Unicast); err != nil {
		t.Fatal(err)
	}
	if a.Equal(&b) {
		t.Fatal("Sets with different stripped families must compare unequal")
	}
}

// TestChainRunGroupedSplitsDivergentPrefixesAndCollapsesIdentical verifies AC-2
// at the policychain layer: a multi-prefix UPDATE hitting distinct rules splits
// into one PrefixGroup per unique attribute delta, collapses prefixes with
// identical edits into one group, records DeniedSets for denied prefixes, and
// takes the fast single-UPDATE path when at most one prefix is present.
//
// VALIDATES: spec-policy-composable-statement-rules AC-2 and fast-path bypass.
// PREVENTS: Overwriting per-prefix attribute edits or unnecessary splitting on single-outcome UPDATEs.
func TestChainRunGroupedSplitsDivergentPrefixesAndCollapsesIdentical(t *testing.T) {
	stmtCfg := makeStatementConfig("deny",
		stmtRuleSpec{
			name: "default-route",
			cfg: map[string]any{
				stmtKeyWhen: map[string]any{
					"prefix": map[string]any{"0.0.0.0/0": map[string]any{}},
				},
				policy.StatementOpSet: map[string]any{
					"local-preference": "200",
				},
				stmtKeyAction: "accept",
			},
		},
		stmtRuleSpec{
			name: "regional",
			cfg: map[string]any{
				stmtKeyWhen: map[string]any{
					"prefix": map[string]any{"198.51.100.0/22": map[string]any{"le": "24"}},
				},
				policy.StatementOpSet: map[string]any{
					"local-preference": "150",
					"community-add":    []any{"65001:100"},
				},
				stmtKeyAction: "accept",
			},
		},
	)
	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{LocalPreference: 100},
		[]policy.Instance{{Name: "ISP1-IN", Type: policy.StatementFilterType, Config: stmtCfg}},
		Member{Name: "ISP1-IN"},
	)

	// Single-prefix UPDATE stays on the fast path (NeedsPrefixSplit == false).
	singleWU := buildTestUpdateWithPrefixes(t, [][]byte{
		pathAttr(0x40, attribute.AttrOrigin, []byte{0}),
		nextHopAttr("192.0.2.1"),
	}, netip.MustParsePrefix("0.0.0.0/0"))
	var view policyview.View
	var sets RunSets
	view.Reset(singleWU, policyview.Session{EBGP: true})
	if chain.NeedsPrefixSplit(&view, &sets) {
		t.Fatal("single-prefix UPDATE must stay on the fast path")
	}
	view.Clear()

	// Packed 4-prefix UPDATE: 0.0.0.0/0 (LP 200), two regional prefixes collapsing
	// into one group (LP 150 + 65001:100), and 203.0.113.0/24 (denied).
	packedWU := buildTestUpdateWithPrefixes(t, [][]byte{
		pathAttr(0x40, attribute.AttrOrigin, []byte{0}),
		nextHopAttr("192.0.2.1"),
	},
		netip.MustParsePrefix("0.0.0.0/0"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("198.51.101.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
	)
	view.Reset(packedWU, policyview.Session{EBGP: true})
	defer view.Clear()

	if !chain.NeedsPrefixSplit(&view, &sets) {
		t.Fatal("multi-prefix UPDATE with prefix-reading statement must enter grouped path")
	}
	var traces []MemberTrace
	grouped, ok := chain.RunGrouped(&view, &sets, func(step MemberTrace) {
		traces = append(traces, step)
	})
	if !ok {
		t.Fatal("RunGrouped returned ok=false on multi-prefix UPDATE")
	}
	if grouped.Outcome.Action != OutcomeAccept {
		t.Fatalf("Outcome = %v, want OutcomeAccept", grouped.Outcome)
	}
	if len(grouped.Groups) != 2 {
		t.Fatalf("len(Groups) = %d, want 2 (0.0.0.0/0 and collapsed regional pair)", len(grouped.Groups))
	}
	if len(grouped.Groups[0].Prefixes) != 1 || grouped.Groups[0].Prefixes[0] != netip.MustParsePrefix("0.0.0.0/0") {
		t.Fatalf("Group 0 prefixes = %v, want [0.0.0.0/0]", grouped.Groups[0].Prefixes)
	}
	if len(grouped.Groups[1].Prefixes) != 2 {
		t.Fatalf("Group 1 prefixes = %v, want 2 collapsed regional prefixes", grouped.Groups[1].Prefixes)
	}
	if !grouped.HasDenied || len(grouped.DeniedPrefixes) != 1 || grouped.DeniedPrefixes[0] != netip.MustParsePrefix("203.0.113.0/24") {
		t.Fatalf("DeniedPrefixes = %v (HasDenied=%v), want [203.0.113.0/24]", grouped.DeniedPrefixes, grouped.HasDenied)
	}
	if len(traces) != 1 || traces[0].Name != "ISP1-IN" || len(traces[0].Rules) == 0 {
		t.Fatalf("expected statement trace with per-rule entries, got %+v", traces)
	}
	// Verify rule trace carries matched and unmatched rules tagged with Prefix.
	sawDefaultMatch := false
	sawDeniedDefault := false
	for _, rt := range traces[0].Rules {
		if rt.Prefix == "0.0.0.0/0" && rt.Rule == "default-route" && rt.Matched && rt.Action == "accept" {
			sawDefaultMatch = true
		}
		if rt.Prefix == "203.0.113.0/24" && rt.Rule == "default" && rt.Matched && rt.Action == "deny" {
			sawDeniedDefault = true
		}
	}
	if !sawDefaultMatch || !sawDeniedDefault {
		t.Fatalf("missing expected per-prefix rule traces: %+v", traces[0].Rules)
	}
}
