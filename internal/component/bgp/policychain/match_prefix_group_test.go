// Design: docs/architecture/bgp/README.md -- in-process BGP inline prefix and next-hop @group conditions

package policychain

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func testGroupResolver(groups map[string]map[string]any) policy.InstanceResolver {
	return func(name, filterType string) (map[string]any, error) {
		if filterType == policygroup.KindAddress {
			if cfg, ok := groups[name]; ok {
				return cfg, nil
			}
		}
		return nil, fmt.Errorf("unknown %s %q", filterType, name)
	}
}

func compileStatementWithGroups(
	t *testing.T,
	stmtCfg map[string]any,
	groups map[string]map[string]any,
) (*Chain, error) {
	t.Helper()
	reg, err := policy.NewRegistry(policy.Instance{
		Name:   "S1",
		Type:   policy.StatementFilterType,
		Config: stmtCfg,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	for name, cfg := range groups {
		reg.AddData(policygroup.KindAddress, name, cfg)
	}
	return Compile(stmtTestImportAttach, reg, []Member{{Name: "S1"}}, policy.FinalReject, Bases{})
}

// TestBGPPrefixConditionGroup verifies AC-4, AC-13, AC-14, AC-16, and AC-17 for
// BGP inline `when prefix` with @group references: matching expanded members
// with per-key bounds, rejecting unmeetable bounds and inverted complement
// bounds, keeping nobody and EmptyComplements false without widening the rule,
// detecting policy-only address-group edits in Chain.SameDecisions, and
// allocating nothing per evaluation.
//
// VALIDATES: BGP inline `when prefix` resolves @group through the chain's
// tracking resolver and evaluates without allocation.
// PREVENTS: Widening a rule on empty complement or nobody groups, missing
// policy-only reload detection in SameDecisions, or silent host-bit masking.
func TestBGPPrefixConditionGroup(t *testing.T) {
	family.RegisterTestFamilies()

	t.Run("matches_group_and_literal_with_independent_bounds", func(t *testing.T) {
		stmtCfg := makeStatementConfig("deny", stmtRuleSpec{
			name: "accept-cust",
			cfg: map[string]any{
				"when": map[string]any{
					"prefix": map[string]any{
						"@cust":           map[string]any{"le": "24"},
						"2001:db8:1::/48": map[string]any{"le": "64"},
					},
				},
				"action": "accept",
			},
		})
		groups := map[string]map[string]any{
			"cust": {"cidr": []any{"198.51.96.0/20", "203.0.113.0/24"}},
		}
		chain, err := compileStatementWithGroups(t, stmtCfg, groups)
		if err != nil {
			t.Fatalf("Compile: %v", err)
		}

		for _, tc := range []struct {
			name   string
			prefix string
			want   OutcomeAction
		}{
			{"in_group_slash20", "198.51.100.0/22", OutcomeAccept},
			{"in_group_slash24", "203.0.113.0/24", OutcomeAccept},
			{"too_specific_for_le24", "203.0.113.0/25", OutcomeReject},
			{"outside_group", "192.0.2.0/24", OutcomeReject},
		} {
			t.Run(tc.name, func(t *testing.T) {
				wu := buildTestUpdateWithPrefixes(t, [][]byte{nextHopAttr("192.0.2.1")}, netip.MustParsePrefix(tc.prefix))
				var view policyview.View
				view.Reset(wu, policyview.Session{})
				defer view.Clear()
				var sets RunSets
				outcome := chain.Run(&view, &sets)
				if outcome.Action != tc.want {
					t.Fatalf("Run(%s) = %v, want %v", tc.prefix, outcome.Action, tc.want)
				}
			})
		}

		warmPrefix := netip.MustParsePrefix("198.51.100.0/22")
		compiled, err := policy.CompileWhen(MatchConditions, map[string]any{
			"prefix": map[string]any{
				"@cust": map[string]any{"le": "24"},
			},
		}, testGroupResolver(groups))
		if err != nil {
			t.Fatalf("CompileWhen: %v", err)
		}
		warmRoute := MatchRoute{Prefix: warmPrefix}
		allocs := testing.AllocsPerRun(100, func() {
			got, evalErr := compiled.Matches(&warmRoute)
			if evalErr != nil {
				t.Fatalf("Matches: %v", evalErr)
			}
			if !got {
				t.Fatalf("Matches = false, want true")
			}
		})
		if allocs != 0 {
			t.Fatalf("BGP @group prefix check allocated %.1f times per run, want 0", allocs)
		}
	})

	t.Run("nobody_and_empty_complement_stay_false", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			groups map[string]map[string]any
			key    string
		}{
			{
				name:   "quarantine_nobody",
				groups: map[string]map[string]any{"quarantine": {"cidr": []any{"none"}}},
				key:    "@quarantine",
			},
			{
				name:   "empty_complement",
				groups: map[string]map[string]any{"all-inverted": {"invert": "yes", "cidr": []any{"0.0.0.0/0", "::/0"}}},
				key:    "@all-inverted",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stmtCfg := makeStatementConfig("deny", stmtRuleSpec{
					name: "r1",
					cfg: map[string]any{
						"when": map[string]any{
							"prefix": map[string]any{
								tc.key: map[string]any{},
							},
						},
						"action": "accept",
					},
				})
				chain, err := compileStatementWithGroups(t, stmtCfg, tc.groups)
				if err != nil {
					t.Fatalf("Compile: %v", err)
				}
				wu := buildTestUpdateWithPrefixes(t, [][]byte{nextHopAttr("192.0.2.1")}, netip.MustParsePrefix("198.51.100.0/24"))
				var view policyview.View
				view.Reset(wu, policyview.Session{})
				defer view.Clear()
				var sets RunSets
				outcome := chain.Run(&view, &sets)
				if outcome.Action != OutcomeReject {
					t.Fatalf("Action = %v, want OutcomeReject (condition must stay present and false)", outcome.Action)
				}
			})
		}
	})

	t.Run("refusals_bounds_inverted_hostbits_none_empty", func(t *testing.T) {
		groups := map[string]map[string]any{
			"mixed":     {"cidr": []any{"198.51.100.0/24", "2001:db8:1::/48"}},
			"inv":       {"invert": "yes", "cidr": []any{"192.0.2.1/32"}},
			"standby":   {},
			"emptycomp": {"invert": "yes", "cidr": []any{"0.0.0.0/0", "::/0"}},
		}
		for _, tc := range []struct {
			name    string
			prefix  map[string]any
			wantSub string
		}{
			{
				name:    "mixed_family_bound_exceeded",
				prefix:  map[string]any{"@mixed": map[string]any{"le": "26"}},
				wantSub: "2001:db8:1::/48",
			},
			{
				name:    "inverted_complement_bound_exceeded",
				prefix:  map[string]any{"@inv": map[string]any{"le": "24"}},
				wantSub: "le 24",
			},
			{
				name:    "host_bits_refused",
				prefix:  map[string]any{"192.0.2.1/24": map[string]any{}},
				wantSub: "has host bits set",
			},
			{
				name:    "literal_none_refused",
				prefix:  map[string]any{"none": map[string]any{}},
				wantSub: "none",
			},
			{
				name:    "empty_sole_group_refused",
				prefix:  map[string]any{"@standby": map[string]any{}},
				wantSub: "only empty address groups",
			},
			{
				name:    "reversed_bounds_on_empty_complement_refused",
				prefix:  map[string]any{"@emptycomp": map[string]any{"ge": "24", "le": "20"}},
				wantSub: "cannot exceed",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stmtCfg := makeStatementConfig("deny", stmtRuleSpec{
					name: "r1",
					cfg: map[string]any{
						"when":   map[string]any{"prefix": tc.prefix},
						"action": "accept",
					},
				})
				_, err := compileStatementWithGroups(t, stmtCfg, groups)
				if err == nil {
					t.Fatalf("Compile succeeded, want error containing %q", tc.wantSub)
				}
				if !strings.Contains(err.Error(), tc.wantSub) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantSub)
				}
			})
		}
	})

	t.Run("same_decisions_tracks_policy_only_group_edit", func(t *testing.T) {
		stmtCfg := makeStatementConfig("deny", stmtRuleSpec{
			name: "r1",
			cfg: map[string]any{
				"when": map[string]any{
					"prefix": map[string]any{
						"@cust": map[string]any{"le": "24"},
					},
				},
				"action": "accept",
			},
		})
		chainA, err := compileStatementWithGroups(t, stmtCfg, map[string]map[string]any{
			"cust":  {"cidr": []any{"198.51.100.0/24"}},
			"other": {"cidr": []any{"192.0.2.0/24"}},
		})
		if err != nil {
			t.Fatalf("Compile A: %v", err)
		}
		chainUnrelatedEdit, err := compileStatementWithGroups(t, stmtCfg, map[string]map[string]any{
			"cust":  {"cidr": []any{"198.51.100.0/24"}},
			"other": {"cidr": []any{"203.0.113.0/24"}},
		})
		if err != nil {
			t.Fatalf("Compile unrelated: %v", err)
		}
		if !chainA.SameDecisions(chainUnrelatedEdit) {
			t.Fatal("editing an unrelated address-group flipped SameDecisions to false")
		}
		chainReferencedEdit, err := compileStatementWithGroups(t, stmtCfg, map[string]map[string]any{
			"cust":  {"cidr": []any{"198.51.100.0/24", "203.0.113.0/24"}},
			"other": {"cidr": []any{"192.0.2.0/24"}},
		})
		if err != nil {
			t.Fatalf("Compile referenced: %v", err)
		}
		if chainA.SameDecisions(chainReferencedEdit) {
			t.Fatal("editing referenced address-group @cust left SameDecisions true")
		}
	})
}

// TestBGPNextHopConditionGroup verifies AC-5, AC-13, AC-14, AC-16, and AC-17
// for BGP `when next-hop` with @group references, bare host normalization,
// host-bit refusal, nobody and EmptyComplements staying false, policy-only
// SameDecisions tracking, and zero heap allocation on evaluation.
//
// VALIDATES: BGP `when next-hop` expands @group via policygroup.ResolveStatic
// and tracks the referenced group for policy-only reload detection.
// PREVENTS: Host-bit masking on next-hop literals, fail-open on none or
// EmptyComplements, or missed reload on policy-only group edits.
func TestBGPNextHopConditionGroup(t *testing.T) {
	family.RegisterTestFamilies()

	t.Run("matches_group_and_bare_host_without_allocating", func(t *testing.T) {
		stmtCfg := makeStatementConfig("deny", stmtRuleSpec{
			name: "accept-ix",
			cfg: map[string]any{
				"when": map[string]any{
					"next-hop": []any{"@ix-peers", "203.0.113.5"},
				},
				"action": "accept",
			},
		})
		groups := map[string]map[string]any{
			"ix-peers": {"cidr": []any{"192.0.2.0/24", "198.51.100.9"}},
		}
		chain, err := compileStatementWithGroups(t, stmtCfg, groups)
		if err != nil {
			t.Fatalf("Compile: %v", err)
		}

		for _, tc := range []struct {
			name    string
			nextHop string
			want    OutcomeAction
		}{
			{"in_group_cidr", "192.0.2.42", OutcomeAccept},
			{"in_group_bare_host", "198.51.100.9", OutcomeAccept},
			{"in_group_bare_host_neighbor_miss", "198.51.100.10", OutcomeReject},
			{"inline_bare_host", "203.0.113.5", OutcomeAccept},
			{"other_next_hop", "198.18.0.1", OutcomeReject},
		} {
			t.Run(tc.name, func(t *testing.T) {
				wu := buildTestUpdateWithPrefixes(t, [][]byte{nextHopAttr(tc.nextHop)}, netip.MustParsePrefix("10.0.0.0/24"))
				var view policyview.View
				view.Reset(wu, policyview.Session{})
				defer view.Clear()
				var sets RunSets
				outcome := chain.Run(&view, &sets)
				if outcome.Action != tc.want {
					t.Fatalf("Run(%s) = %v, want %v", tc.nextHop, outcome.Action, tc.want)
				}
			})
		}

		compiled, err := policy.CompileWhen(MatchConditions, map[string]any{
			"next-hop": []any{"@ix-peers", "203.0.113.5"},
		}, testGroupResolver(groups))
		if err != nil {
			t.Fatalf("CompileWhen: %v", err)
		}
		wu := buildTestUpdateWithPrefixes(t, [][]byte{nextHopAttr("192.0.2.42")}, netip.MustParsePrefix("10.0.0.0/24"))
		var view policyview.View
		view.Reset(wu, policyview.Session{})
		defer view.Clear()
		warmRoute := MatchRoute{View: &view, Prefix: netip.MustParsePrefix("10.0.0.0/24")}
		allocs := testing.AllocsPerRun(100, func() {
			got, evalErr := compiled.Matches(&warmRoute)
			if evalErr != nil {
				t.Fatalf("Matches: %v", evalErr)
			}
			if !got {
				t.Fatalf("Matches = false, want true")
			}
		})
		if allocs != 0 {
			t.Fatalf("BGP @group next-hop check allocated %.1f times per run, want 0", allocs)
		}
	})

	t.Run("none_nobody_and_empty_complement_stay_false", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			values []any
			groups map[string]map[string]any
		}{
			{
				name:   "literal_none",
				values: []any{"none"},
			},
			{
				name:   "nobody_group",
				values: []any{"@quarantine"},
				groups: map[string]map[string]any{"quarantine": {"cidr": []any{"none"}}},
			},
			{
				name:   "empty_complement",
				values: []any{"@all-inverted"},
				groups: map[string]map[string]any{"all-inverted": {"invert": "yes", "cidr": []any{"0.0.0.0/0", "::/0"}}},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stmtCfg := makeStatementConfig("deny", stmtRuleSpec{
					name: "r1",
					cfg: map[string]any{
						"when":   map[string]any{"next-hop": tc.values},
						"action": "accept",
					},
				})
				chain, err := compileStatementWithGroups(t, stmtCfg, tc.groups)
				if err != nil {
					t.Fatalf("Compile: %v", err)
				}
				wu := buildTestUpdateWithPrefixes(t, [][]byte{nextHopAttr("192.0.2.1")}, netip.MustParsePrefix("10.0.0.0/24"))
				var view policyview.View
				view.Reset(wu, policyview.Session{})
				defer view.Clear()
				var sets RunSets
				outcome := chain.Run(&view, &sets)
				if outcome.Action != OutcomeReject {
					t.Fatalf("Action = %v, want OutcomeReject", outcome.Action)
				}
			})
		}
	})

	t.Run("host_bits_and_empty_sole_group_refused", func(t *testing.T) {
		groups := map[string]map[string]any{"standby": {}}
		for _, tc := range []struct {
			name    string
			values  []any
			wantSub string
		}{
			{"host_bits", []any{"192.0.2.1/24"}, "has host bits set"},
			{"empty_sole_group", []any{"@standby"}, "only empty address groups"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stmtCfg := makeStatementConfig("deny", stmtRuleSpec{
					name: "r1",
					cfg: map[string]any{
						"when":   map[string]any{"next-hop": tc.values},
						"action": "accept",
					},
				})
				_, err := compileStatementWithGroups(t, stmtCfg, groups)
				if err == nil {
					t.Fatalf("Compile succeeded, want error containing %q", tc.wantSub)
				}
				if !strings.Contains(err.Error(), tc.wantSub) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantSub)
				}
			})
		}
	})

	t.Run("same_decisions_tracks_policy_only_group_edit", func(t *testing.T) {
		stmtCfg := makeStatementConfig("deny", stmtRuleSpec{
			name: "r1",
			cfg: map[string]any{
				"when":   map[string]any{"next-hop": []any{"@ix-peers"}},
				"action": "accept",
			},
		})
		chainA, err := compileStatementWithGroups(t, stmtCfg, map[string]map[string]any{
			"ix-peers": {"cidr": []any{"192.0.2.1"}},
			"other":    {"cidr": []any{"198.51.100.1"}},
		})
		if err != nil {
			t.Fatalf("Compile A: %v", err)
		}
		chainUnrelated, err := compileStatementWithGroups(t, stmtCfg, map[string]map[string]any{
			"ix-peers": {"cidr": []any{"192.0.2.1"}},
			"other":    {"cidr": []any{"203.0.113.1"}},
		})
		if err != nil {
			t.Fatalf("Compile unrelated: %v", err)
		}
		if !chainA.SameDecisions(chainUnrelated) {
			t.Fatal("editing unrelated address-group flipped SameDecisions to false")
		}
		chainReferenced, err := compileStatementWithGroups(t, stmtCfg, map[string]map[string]any{
			"ix-peers": {"cidr": []any{"192.0.2.1", "192.0.2.2"}},
			"other":    {"cidr": []any{"198.51.100.1"}},
		})
		if err != nil {
			t.Fatalf("Compile referenced: %v", err)
		}
		if chainA.SameDecisions(chainReferenced) {
			t.Fatal("editing referenced address-group @ix-peers left SameDecisions true")
		}
	})
}
