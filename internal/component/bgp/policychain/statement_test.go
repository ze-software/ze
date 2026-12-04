// Design: docs/architecture/core-design.md -- in-process BGP policy statement evaluation, overlays, and fast path
// Related: statement.go -- BGP statement compiler and evaluator
// Related: statement_ops.go -- BGP statement rule operations and inline community matchers
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.4 MED removal on import
// RFC: standards/rfc/short/rfc7999.md -- Section 4 BLACKHOLE community agreement

package policychain

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	stmtTestImportAttach = "statement-test bgp import"
	stmtTestExportAttach = "statement-test bgp export"
	stmtTestBareAttach   = "statement-test bare"
)

func init() {
	carries := []policy.Field{
		policy.FieldPrefix, policy.FieldFamily, policy.FieldNextHop,
		policy.FieldLocalPreference, policy.FieldMED, policy.FieldOrigin,
		policy.FieldASPath, policy.FieldAIGP,
		policy.FieldCommunity, policy.FieldLargeCommunity, policy.FieldExtendedCommunity,
	}
	settable := SettableFields()
	policy.MustRegisterAttachment("bgp", stmtTestImportAttach, carries, settable)
	policy.MustRegisterAttachment("bgp", stmtTestExportAttach, carries, settable)
	policy.MustRegisterAttachment("bgp", stmtTestBareAttach, nil, nil)
}

type stmtRuleSpec struct {
	name string
	cfg  map[string]any
}

func makeStatementConfig(defaultVal string, rules ...stmtRuleSpec) map[string]any {
	ruleMap := make(map[string]any, len(rules))
	order := make([]string, 0, len(rules))
	for _, r := range rules {
		ruleMap[r.name] = r.cfg
		order = append(order, r.name)
	}
	cfg := map[string]any{
		stmtKeyRule: ruleMap,
	}
	if len(order) > 1 {
		cfg[configorder.OrderKey(stmtKeyRule)] = order
	}
	if defaultVal != "" {
		cfg[stmtKeyDefault] = defaultVal
	}
	return cfg
}

func compileStatementChain(t *testing.T, attachment string, final policy.Final, bases Bases, instances []policy.Instance, members ...Member) *Chain {
	t.Helper()
	reg, err := policy.NewRegistry(instances...)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	chain, err := Compile(attachment, reg, members, final, bases)
	if err != nil {
		t.Fatalf("Compile(%s): %v", attachment, err)
	}
	return chain
}

func buildTestUpdateWithPrefixes(t *testing.T, attrs [][]byte, prefixes ...netip.Prefix) *wireu.WireUpdate {
	t.Helper()
	section := bytes.Join(attrs, nil)
	payload := binary.BigEndian.AppendUint16([]byte{0, 0}, uint16(len(section)))
	payload = append(payload, section...)
	for _, p := range prefixes {
		addr := p.Addr().As4()
		octets := (p.Bits() + 7) / 8
		payload = append(payload, byte(p.Bits()))
		payload = append(payload, addr[:octets]...)
	}
	id, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionRecv))
	if err != nil {
		t.Fatalf("register context: %v", err)
	}
	return wireu.NewWireUpdate(payload, id)
}

func uint32Attr(flags byte, code attribute.AttributeCode, value uint32) []byte {
	var raw [4]byte
	binary.BigEndian.PutUint32(raw[:], value)
	return pathAttr(flags, code, raw[:])
}

func nextHopAttr(ip string) []byte {
	addr := netip.MustParseAddr(ip).As4()
	return pathAttr(0x40, attribute.AttrNextHop, addr[:])
}

func stmtAIGPAttr(metric uint64) []byte {
	var raw [attribute.AIGPWireLen]byte
	attribute.WriteAIGPMetric(raw[:], 0, metric)
	return pathAttr(0x80, attribute.AttrAIGP, raw[:])
}

// TestStatementOverlayVisibilityAcrossNextAndContinue verifies Assumption A-1
// and AC-4: edits applied by an earlier rule using `action next` are visible
// immediately in the route view to subsequent rules in the same statement, and
// edits applied before `action continue` are visible to subsequent statements
// in the chain (skipping trailing rules in the first statement).
//
// VALIDATES: A-1 intra-statement overlays and AC-4 next vs continue visibility
// across community, local-preference, large-community, extended-community,
// next-hop, and med.
// PREVENTS: Rule 2 missing a community or attribute written by rule 1, or
// action continue falling through to rule 3 instead of exiting to statement 2.
func TestStatementOverlayVisibilityAcrossNextAndContinue(t *testing.T) {
	family.RegisterTestFamilies()

	s1 := policy.Instance{
		Name: "S1",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("deny",
			stmtRuleSpec{
				name: "r1-tag-and-lp",
				cfg: map[string]any{
					"set": map[string]any{
						"community-add":          []any{"65001:1"},
						"large-community-add":    []any{"65001:10:20"},
						"extended-community-add": []any{"target:65001:7"},
						"local-preference":       "150",
						"next-hop":               "192.0.2.10",
					},
					"action": "next",
				},
			},
			stmtRuleSpec{
				name: "r2-match-overlay-and-continue",
				cfg: map[string]any{
					"when": map[string]any{
						"community":          []any{"65001:1"},
						"large-community":    []any{"65001:10:20"},
						"extended-community": []any{"target:65001:7"},
						"next-hop":           []any{"192.0.2.0/24"},
					},
					"increment": map[string]any{
						"local-preference": "50",
					},
					"action": "continue",
				},
			},
			stmtRuleSpec{
				name: "r3-skipped-by-continue",
				cfg: map[string]any{
					"set": map[string]any{
						"local-preference": "999",
					},
					"action": "deny",
				},
			},
		),
	}

	s2 := policy.Instance{
		Name: "S2",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("deny",
			stmtRuleSpec{
				name: "r1-see-s1-overlay",
				cfg: map[string]any{
					"when": map[string]any{
						"community": []any{"65001:1"},
					},
					"increment": map[string]any{
						"local-preference": "25",
					},
					"action": "accept",
				},
			},
		),
	}

	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject,
		Bases{LocalPreference: 100}, []policy.Instance{s1, s2},
		Member{Name: "S1"}, Member{Name: "S2"})

	wire := buildTestUpdateWithPrefixes(t, [][]byte{nextHopAttr("198.51.100.1")}, netip.MustParsePrefix("203.0.113.0/24"))
	var view policyview.View
	view.Reset(wire, policyview.Session{})
	defer view.Clear()
	var sets RunSets
	outcome := chain.Run(&view, &sets)
	if outcome.Action != OutcomeAccept {
		t.Fatalf("outcome = %+v, want accept", outcome)
	}
	if outcome.Member != "S2" {
		t.Fatalf("outcome.Member = %q, want S2", outcome.Member)
	}

	var acc filterapi.ModAccumulator
	if err := chain.Apply(&view, &sets, &acc); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var gotLP uint32
	var foundLP, foundComm bool
	for _, op := range acc.Ops() {
		if op.Code == uint8(attribute.AttrLocalPref) && op.Action == filterapi.AttrModSet {
			gotLP = binary.BigEndian.Uint32(op.Buf)
			foundLP = true
		}
		if op.Code == uint8(attribute.AttrCommunity) && op.Action == filterapi.AttrModAdd {
			if binary.BigEndian.Uint32(op.Buf) == (65001<<16)|1 {
				foundComm = true
			}
		}
	}
	if !foundLP || gotLP != 225 {
		t.Fatalf("LOCAL_PREF = %d (found=%v), want 225 (150 + 50 + 25; r3 skipped)", gotLP, foundLP)
	}
	if !foundComm {
		t.Fatal("community 65001:1 missing from folded ops")
	}
}

// TestStatementRuleActionsBGP verifies all four rule actions, all three
// statement defaults, last-rule next vs continue semantics, attribute
// operations, mutual-exclusion refusals, direction-specific refusals, numeric
// boundaries, partial multi-prefix drops, and external plugin composition.
//
// VALIDATES: AC-1, AC-3, AC-4, AC-5, AC-10, AC-12, and all numeric boundary
// checks for BGP statement rules.
// PREVENTS: Broken action control flow, accepted invalid bounds, or leaked
// export-only/import-only operations.
func TestStatementRuleActionsBGP(t *testing.T) {
	family.RegisterTestFamilies()

	t.Run("last_rule_next_vs_continue_across_defaults", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			action     string
			def        string
			final      policy.Final
			wantAction OutcomeAction
		}{
			{"next_into_omitted_default_continue", "next", "", policy.FinalAccept, OutcomeAccept},
			{"next_into_default_accept", "next", "accept", policy.FinalReject, OutcomeAccept},
			{"continue_skips_default_accept", "continue", "accept", policy.FinalReject, OutcomeReject},
			{"next_into_default_deny", "next", "deny", policy.FinalAccept, OutcomeReject},
			{"continue_skips_default_deny", "continue", "deny", policy.FinalAccept, OutcomeAccept},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stmt := policy.Instance{
					Name: "S",
					Type: policy.StatementFilterType,
					Config: makeStatementConfig(tc.def, stmtRuleSpec{
						name: "last",
						cfg:  map[string]any{"action": tc.action},
					}),
				}
				chain := compileStatementChain(t, stmtTestImportAttach, tc.final, Bases{}, []policy.Instance{stmt}, Member{Name: "S"})
				wire := buildTestUpdateWithPrefixes(t, nil, netip.MustParsePrefix("203.0.113.0/24"))
				var view policyview.View
				view.Reset(wire, policyview.Session{})
				defer view.Clear()
				var sets RunSets
				outcome := chain.Run(&view, &sets)
				if outcome.Action != tc.wantAction {
					t.Fatalf("outcome = %+v, want %v", outcome, tc.wantAction)
				}
			})
		}
	})

	t.Run("composed_global_group_peer_chain_AC3", func(t *testing.T) {
		safety := policy.Instance{
			Name: "SAFETY-IN",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("", stmtRuleSpec{
				name: "deny-bogon",
				cfg: map[string]any{
					"when": map[string]any{
						"prefix": map[string]any{"10.0.0.0/8": map[string]any{"le": "32"}},
					},
					"action": "deny",
				},
			}),
		}
		tagger := policy.Instance{
			Name: "TAG-UPSTREAM",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("", stmtRuleSpec{
				name: "mark",
				cfg: map[string]any{
					"set":    map[string]any{"community-add": []any{"65001:1"}},
					"action": "next",
				},
			}),
		}
		allowDefault := policy.Instance{
			Name: "ALLOW-DEFAULT",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("", stmtRuleSpec{
				name: "default-route",
				cfg: map[string]any{
					"when":   map[string]any{"prefix": map[string]any{"0.0.0.0/0": map[string]any{}}},
					"set":    map[string]any{"local-preference": "200"},
					"action": "accept",
				},
			}),
		}
		allowRegional := policy.Instance{
			Name: "ALLOW-REGIONAL",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("", stmtRuleSpec{
				name: "regional",
				cfg: map[string]any{
					"when":   map[string]any{"prefix": map[string]any{"198.51.100.0/22": map[string]any{"le": "24"}}},
					"set":    map[string]any{"local-preference": "150"},
					"action": "accept",
				},
			}),
		}

		chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{LocalPreference: 100},
			[]policy.Instance{safety, tagger, allowDefault, allowRegional},
			Member{Name: "SAFETY-IN"}, Member{Name: "TAG-UPSTREAM"},
			Member{Name: "ALLOW-DEFAULT"}, Member{Name: "ALLOW-REGIONAL"})

		for _, tc := range []struct {
			prefix     string
			wantAccept bool
			wantLP     uint32
		}{
			{"10.1.0.0/16", false, 0},
			{"0.0.0.0/0", true, 200},
			{"198.51.100.0/24", true, 150},
			{"203.0.113.0/24", false, 0},
		} {
			wire := buildTestUpdateWithPrefixes(t, nil, netip.MustParsePrefix(tc.prefix))
			var view policyview.View
			view.Reset(wire, policyview.Session{})
			var sets RunSets
			outcome := chain.Run(&view, &sets)
			if (outcome.Action == OutcomeAccept) != tc.wantAccept {
				t.Fatalf("%s: outcome = %+v, want accept=%v", tc.prefix, outcome, tc.wantAccept)
			}
			if tc.wantAccept {
				var acc filterapi.ModAccumulator
				if err := chain.Apply(&view, &sets, &acc); err != nil {
					t.Fatalf("%s Apply: %v", tc.prefix, err)
				}
				var gotLP uint32
				var gotComm bool
				for _, op := range acc.Ops() {
					if op.Code == uint8(attribute.AttrLocalPref) && op.Action == filterapi.AttrModSet {
						gotLP = binary.BigEndian.Uint32(op.Buf)
					}
					if op.Code == uint8(attribute.AttrCommunity) && op.Action == filterapi.AttrModAdd {
						if binary.BigEndian.Uint32(op.Buf) == (65001<<16)|1 {
							gotComm = true
						}
					}
				}
				if gotLP != tc.wantLP {
					t.Errorf("%s: LOCAL_PREF = %d, want %d", tc.prefix, gotLP, tc.wantLP)
				}
				if !gotComm {
					t.Errorf("%s: missing community 65001:1 from TAG-UPSTREAM", tc.prefix)
				}
			}
			view.Clear()
		}
	})

	t.Run("all_attribute_operations_and_aigp_arithmetic", func(t *testing.T) {
		stmt := policy.Instance{
			Name: "OPS",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("deny", stmtRuleSpec{
				name: "edit",
				cfg: map[string]any{
					"set": map[string]any{
						"local-preference":          "300",
						"origin":                    "incomplete",
						"next-hop":                  "self",
						"as-path-prepend":           "3",
						"community-add":             []any{"65001:10"},
						"community-remove":          []any{"65001:99"},
						"large-community-add":       []any{"65001:1:2"},
						"large-community-remove":    []any{"65001:9:9"},
						"extended-community-add":    []any{"target:65001:10"},
						"extended-community-remove": []any{"origin:65001:99"},
					},
					"increment": map[string]any{
						"med":  "15",
						"aigp": "25",
					},
					"action": "accept",
				},
			}),
		}
		chain := compileStatementChain(t, stmtTestExportAttach, policy.FinalReject, Bases{MED: 10},
			[]policy.Instance{stmt}, Member{Name: "OPS"})
		wire := buildTestUpdateWithPrefixes(t, [][]byte{
			uint32Attr(0x80, attribute.AttrMED, 40),
			stmtAIGPAttr(100),
		}, netip.MustParsePrefix("203.0.113.0/24"))
		var view policyview.View
		view.Reset(wire, policyview.ExportSession(filterapi.PeerFilterInfo{}, filterapi.PeerFilterInfo{}, false, filterapi.ExportExplicit))
		defer view.Clear()
		var sets RunSets
		outcome := chain.Run(&view, &sets)
		if outcome.Action != OutcomeAccept {
			t.Fatalf("outcome = %+v, want accept", outcome)
		}
		if sets.Folded().ASPathPrepend() != 3 {
			t.Fatalf("ASPathPrepend = %d, want 3", sets.Folded().ASPathPrepend())
		}
		if sets.Folded().NextHopIntent().Mode != NextHopModeSelf {
			t.Fatalf("NextHopIntent = %+v, want self", sets.Folded().NextHopIntent())
		}
		var acc filterapi.ModAccumulator
		if err := chain.Apply(&view, &sets, &acc); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		var gotMED uint32
		var gotOrigin byte
		var gotAIGP uint64
		for _, op := range acc.Ops() {
			switch op.Code {
			case uint8(attribute.AttrMED):
				gotMED = binary.BigEndian.Uint32(op.Buf)
			case uint8(attribute.AttrOrigin):
				gotOrigin = op.Buf[0]
			case uint8(attribute.AttrAIGP):
				gotAIGP = binary.BigEndian.Uint64(op.Buf[3:11])
			}
		}
		if gotMED != 55 {
			t.Errorf("MED = %d, want 55", gotMED)
		}
		if gotOrigin != byte(attribute.OriginIncomplete) {
			t.Errorf("ORIGIN = %d, want incomplete", gotOrigin)
		}
		if gotAIGP != 125 {
			t.Errorf("AIGP = %d, want 125", gotAIGP)
		}
	})

	t.Run("compile_refusals_mutual_exclusion_direction_and_boundaries", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			attachment string
			ruleCfg    map[string]any
			errSubstr  string
		}{
			{"lp_set_and_increment", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"local-preference": "200"}, "increment": map[string]any{"local-preference": "10"}, "action": "next",
			}, "conflicts"},
			{"lp_increment_and_decrement", stmtTestImportAttach, map[string]any{
				"increment": map[string]any{"local-preference": "10"}, "decrement": map[string]any{"local-preference": "5"}, "action": "next",
			}, "conflicts"},
			{"med_del_and_set", stmtTestImportAttach, map[string]any{
				"del": map[string]any{"med": true}, "set": map[string]any{"med": "10"}, "action": "next",
			}, "conflicts"},
			{"med_del_and_increment", stmtTestImportAttach, map[string]any{
				"del": map[string]any{"med": true}, "increment": map[string]any{"med": "10"}, "action": "next",
			}, "conflicts"},
			{"aigp_increment_and_decrement", stmtTestImportAttach, map[string]any{
				"increment": map[string]any{"aigp": "10"}, "decrement": map[string]any{"aigp": "5"}, "action": "next",
			}, "conflicts"},
			{"del_med_on_export", stmtTestExportAttach, map[string]any{
				"del": map[string]any{"med": true}, "action": "continue",
			}, "RFC 4271 Section 5.1.4"},
			{"next_hop_self_on_import", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"next-hop": "self"}, "action": "continue",
			}, "egress-only"},
			{"next_hop_unchanged_on_import", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"next-hop": "unchanged"}, "action": "continue",
			}, "egress-only"},
			{"next_hop_auto_on_import", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"next-hop": "auto"}, "action": "continue",
			}, "egress-only"},
			{"next_hop_link_local_refused", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"next-hop": "fe80::1"}, "action": "continue",
			}, "link-local"},
			{"prepend_0_refused", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"as-path-prepend": "0"}, "action": "continue",
			}, "outside 1 to 32"},
			{"prepend_33_refused", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"as-path-prepend": "33"}, "action": "continue",
			}, "outside 1 to 32"},
			{"lp_negative_refused", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"local-preference": "-1"}, "action": "continue",
			}, "out of range"},
			{"lp_overflow_refused", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"local-preference": "4294967296"}, "action": "continue",
			}, "out of range"},
			{"med_negative_refused", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"med": "-1"}, "action": "continue",
			}, "out of range"},
			{"med_overflow_refused", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"med": "4294967296"}, "action": "continue",
			}, "out of range"},
			{"inc_zero_refused", stmtTestImportAttach, map[string]any{
				"increment": map[string]any{"med": "0"}, "action": "continue",
			}, "1 to 4294967295"},
			{"dec_zero_refused", stmtTestImportAttach, map[string]any{
				"decrement": map[string]any{"local-preference": "0"}, "action": "continue",
			}, "1 to 4294967295"},
			{"locrib_distance_refused", stmtTestImportAttach, map[string]any{
				"set": map[string]any{"distance": "90"}, "action": "continue",
			}, "distance"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				reg, err := policy.NewRegistry(policy.Instance{
					Name:   "BAD",
					Type:   policy.StatementFilterType,
					Config: makeStatementConfig("", stmtRuleSpec{name: "r1", cfg: tc.ruleCfg}),
				})
				if err != nil {
					t.Fatalf("NewRegistry: %v", err)
				}
				_, err = Compile(tc.attachment, reg, []Member{{Name: "BAD"}}, policy.FinalReject, Bases{})
				if err == nil || !strings.Contains(err.Error(), tc.errSubstr) {
					t.Fatalf("Compile error = %v, want substring %q", err, tc.errSubstr)
				}
			})
		}

		// Valid numeric boundaries: 0 and 4294967295 for LP/MED, 1 and 32 for prepend,
		// explicit IPv4 and global IPv6 next-hop on import.
		for _, tc := range []struct {
			name    string
			ruleCfg map[string]any
		}{
			{"lp_0_and_med_max", map[string]any{"set": map[string]any{"local-preference": "0", "med": "4294967295"}, "action": "accept"}},
			{"lp_max_and_med_0", map[string]any{"set": map[string]any{"local-preference": "4294967295", "med": "0"}, "action": "accept"}},
			{"prepend_1", map[string]any{"set": map[string]any{"as-path-prepend": "1"}, "action": "accept"}},
			{"prepend_32", map[string]any{"set": map[string]any{"as-path-prepend": "32"}, "action": "accept"}},
			{"explicit_v4_import", map[string]any{"set": map[string]any{"next-hop": "192.0.2.1"}, "action": "accept"}},
			{"explicit_v6_import", map[string]any{"set": map[string]any{"next-hop": "2001:db8::1"}, "action": "accept"}},
		} {
			t.Run("valid_"+tc.name, func(t *testing.T) {
				stmt := policy.Instance{
					Name:   "OK",
					Type:   policy.StatementFilterType,
					Config: makeStatementConfig("", stmtRuleSpec{name: "r1", cfg: tc.ruleCfg}),
				}
				compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{}, []policy.Instance{stmt}, Member{Name: "OK"})
			})
		}
	})

	t.Run("multi_prefix_partial_drop_via_DropNLRI", func(t *testing.T) {
		stmt := policy.Instance{
			Name: "ALLOW-LAN",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("deny", stmtRuleSpec{
				name: "lan",
				cfg: map[string]any{
					"when":   map[string]any{"prefix": map[string]any{"192.168.10.0/24": map[string]any{}}},
					"set":    map[string]any{"local-preference": "200"},
					"action": "accept",
				},
			}),
		}
		chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{},
			[]policy.Instance{stmt}, Member{Name: "ALLOW-LAN"})

		wire := buildTestUpdateWithPrefixes(t, nil,
			netip.MustParsePrefix("192.168.10.0/24"),
			netip.MustParsePrefix("203.0.113.0/24"))
		var view policyview.View
		view.Reset(wire, policyview.Session{})
		defer view.Clear()
		var sets RunSets
		outcome := chain.Run(&view, &sets)
		if outcome.Action != OutcomeAccept {
			t.Fatalf("outcome = %+v, want accept with partial drop", outcome)
		}
		drops := sets.Folded().NLRIDrops(NLRISectionAnnounce)
		if len(drops) != 1 || drops[0] != 4 {
			t.Fatalf("NLRIDrops = %v, want [4] (offset of 203.0.113.0/24)", drops)
		}
	})

	t.Run("external_plugin_member_composes_with_statements_AC12", func(t *testing.T) {
		safety := policy.Instance{
			Name: "SAFETY-IN",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("", stmtRuleSpec{
				name: "deny-bogon",
				cfg: map[string]any{
					"when":   map[string]any{"prefix": map[string]any{"10.0.0.0/8": map[string]any{"le": "32"}}},
					"action": "deny",
				},
			}),
		}
		allowAfterExt := policy.Instance{
			Name: "ALLOW-EXT-TAGGED",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("", stmtRuleSpec{
				name: "match-ext-community",
				cfg: map[string]any{
					"when":   map[string]any{"community": []any{"65001:42"}},
					"action": "accept",
				},
			}),
		}

		chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{},
			[]policy.Instance{safety, allowAfterExt},
			Member{Name: "SAFETY-IN"},
			Member{Name: "check", Plugin: "acme"},
			Member{Name: "ALLOW-EXT-TAGGED"})

		caller := fakeExternalCaller{
			decl: ExternalDeclaration{
				Reads:   []string{"prefix"},
				Sets:    []string{"community"},
				OnError: rpc.OnErrorReject,
			},
			answer: func(_ *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
				return &rpc.FilterUpdateOutput{
					Action: rpc.FilterModify,
					Sets: []rpc.FilterSet{{
						Field:  "community",
						Action: rpc.FilterSetActionAdd,
						Value:  []byte(`"65001:42"`),
					}},
				}, nil
			},
		}

		wire := buildTestUpdateWithPrefixes(t, nil, netip.MustParsePrefix("198.51.100.0/24"))
		var view policyview.View
		view.Reset(wire, policyview.Session{})
		defer view.Clear()
		var sets RunSets
		sets.SetRoute(ExternalRoute{Caller: caller, Direction: directionImport, Peer: "192.0.2.1", PeerAS: 65001})
		defer sets.SetRoute(ExternalRoute{})

		outcome := chain.Run(&view, &sets)
		if outcome.Action != OutcomeAccept || outcome.Member != "ALLOW-EXT-TAGGED" {
			t.Fatalf("outcome = %+v, want accept by ALLOW-EXT-TAGGED after acme:check overlay", outcome)
		}
	})
}

type fakeExternalCaller struct {
	decl   ExternalDeclaration
	answer func(*rpc.FilterRoute) (*rpc.FilterUpdateOutput, error)
}

func (f fakeExternalCaller) FilterDeclaration(plugin, filter string) (ExternalDeclaration, bool) {
	if plugin == "acme" && filter == "check" {
		return f.decl, true
	}
	return ExternalDeclaration{}, false
}

func (f fakeExternalCaller) CallFilter(_ string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
	return f.answer(route)
}

// TestStatementZeroAllocSingleOutcomeFastPath proves single-outcome BGP
// statement chain evaluation allocates zero heap objects per route on both
// attribute-only statements and prefix-reading statements.
//
// VALIDATES: Spec performance requirement (0 allocs/op on single-outcome BGP
// statement fast path).
// PREVENTS: Per-route heap allocations from statement rule evaluation or
// intra-statement overlays.
func TestStatementZeroAllocSingleOutcomeFastPath(t *testing.T) {
	family.RegisterTestFamilies()

	s1 := policy.Instance{
		Name: "S1",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("",
			stmtRuleSpec{
				name: "r1-tag",
				cfg: map[string]any{
					"set": map[string]any{
						"community-add":    []any{"65001:1"},
						"local-preference": "150",
					},
					"action": "next",
				},
			},
			stmtRuleSpec{
				name: "r2-match",
				cfg: map[string]any{
					"when": map[string]any{
						"prefix":    map[string]any{"198.51.100.0/22": map[string]any{"le": "24"}},
						"community": []any{"65001:1"},
					},
					"increment": map[string]any{
						"local-preference": "50",
					},
					"action": "accept",
				},
			},
		),
	}

	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{LocalPreference: 100},
		[]policy.Instance{s1}, Member{Name: "S1"})
	wire := buildTestUpdateWithPrefixes(t, [][]byte{
		uint32Attr(0x40, attribute.AttrLocalPref, 100),
		community(0xfd, 0xe9, 0, 2),
	}, netip.MustParsePrefix("198.51.100.0/24"))

	var view policyview.View
	var sets RunSets
	var acc filterapi.ModAccumulator

	allocs := testing.AllocsPerRun(100, func() {
		view.Reset(wire, policyview.Session{})
		if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
			t.Fatalf("outcome = %+v, want accept", outcome)
		}
		acc.Reset()
		if err := chain.Apply(&view, &sets, &acc); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		view.Clear()
	})
	if allocs != 0 {
		t.Fatalf("statement fast path allocated %.1f times per run, want 0", allocs)
	}
}

// TestStatementRFC4271AndRFC7999Behavior verifies RFC 4271 Section 5.1.4 MED
// removal on import and RFC 7999 Section 4 BLACKHOLE community agreement inside
// in-process BGP statements.
//
// VALIDATES: RFC 4271 §5.1.4 import MED deletion (and no-op when MED absent)
// and RFC 7999 §4 BLACKHOLE next-hop rewrite only when explicitly agreed.
// PREVENTS: Regression of RFC 4271 MED removal or RFC 7999 RTBH matching in
// in-process policy statements.
func TestStatementRFC4271AndRFC7999Behavior(t *testing.T) {
	family.RegisterTestFamilies()

	t.Run("rfc4271_del_med_on_import", func(t *testing.T) {
		stmt := policy.Instance{
			Name: "DROP-MED",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("", stmtRuleSpec{
				name: "strip",
				cfg: map[string]any{
					"del":    map[string]any{"med": true},
					"action": "accept",
				},
			}),
		}
		chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{},
			[]policy.Instance{stmt}, Member{Name: "DROP-MED"})

		// Route WITH MED: AttrMED is suppressed.
		wireWithMED := buildTestUpdateWithPrefixes(t, [][]byte{uint32Attr(0x80, attribute.AttrMED, 50)},
			netip.MustParsePrefix("203.0.113.0/24"))
		var view policyview.View
		view.Reset(wireWithMED, policyview.Session{})
		var sets RunSets
		outcome := chain.Run(&view, &sets)
		if outcome.Action != OutcomeAccept {
			t.Fatalf("outcome = %+v, want accept", outcome)
		}
		var acc filterapi.ModAccumulator
		if err := chain.Apply(&view, &sets, &acc); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		view.Clear()

		suppressed := false
		for _, op := range acc.Ops() {
			if op.Code == uint8(attribute.AttrMED) && op.Action == filterapi.AttrModSuppress {
				suppressed = true
			}
		}
		if !suppressed {
			t.Fatalf("ops = %+v, want AttrMED AttrModSuppress", acc.Ops())
		}

		// Route WITHOUT MED: removal is forgotten so route is not unnecessarily rebuilt.
		wireNoMED := buildTestUpdateWithPrefixes(t, nil, netip.MustParsePrefix("203.0.113.0/24"))
		view.Reset(wireNoMED, policyview.Session{})
		outcome = chain.Run(&view, &sets)
		if outcome.Action != OutcomeAccept {
			t.Fatalf("outcome without MED = %+v, want accept", outcome)
		}
		acc.Reset()
		if err := chain.Apply(&view, &sets, &acc); err != nil {
			t.Fatalf("Apply without MED: %v", err)
		}
		view.Clear()
		if len(acc.Ops()) != 0 {
			t.Fatalf("ops without MED = %+v, want empty", acc.Ops())
		}
	})

	t.Run("rfc7999_blackhole_community_agreement", func(t *testing.T) {
		blackholeBytes := make([]byte, 4)
		binary.BigEndian.PutUint32(blackholeBytes, uint32(attribute.CommunityBlackhole))
		wireBH := buildTestUpdateWithPrefixes(t, [][]byte{
			nextHopAttr("198.51.100.1"),
			pathAttr(0xc0, attribute.AttrCommunity, blackholeBytes),
		}, netip.MustParsePrefix("203.0.113.5/32"))

		// With explicit BLACKHOLE agreement: next-hop is rewritten to discard address.
		agreedStmt := policy.Instance{
			Name: "RTBH",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("accept", stmtRuleSpec{
				name: "blackhole",
				cfg: map[string]any{
					"when":   map[string]any{"community": []any{"blackhole"}},
					"set":    map[string]any{"next-hop": "192.0.2.1"},
					"action": "accept",
				},
			}),
		}
		agreedChain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{},
			[]policy.Instance{agreedStmt}, Member{Name: "RTBH"})
		var view policyview.View
		view.Reset(wireBH, policyview.Session{})
		var sets RunSets
		outcome := agreedChain.Run(&view, &sets)
		if outcome.Action != OutcomeAccept {
			t.Fatalf("agreed outcome = %+v, want accept", outcome)
		}
		if got := sets.Folded().NextHopIntent(); got.Mode != NextHopModeExplicit || got.Addr != netip.MustParseAddr("192.0.2.1") {
			t.Fatalf("agreed NextHopIntent = %+v, want explicit 192.0.2.1", got)
		}
		view.Clear()

		// Without BLACKHOLE agreement: route carrying 65535:666 keeps its next-hop untouched.
		unagreedStmt := policy.Instance{
			Name: "OTHER",
			Type: policy.StatementFilterType,
			Config: makeStatementConfig("accept", stmtRuleSpec{
				name: "other",
				cfg: map[string]any{
					"when":   map[string]any{"community": []any{"65001:100"}},
					"set":    map[string]any{"next-hop": "192.0.2.1"},
					"action": "accept",
				},
			}),
		}
		unagreedChain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{},
			[]policy.Instance{unagreedStmt}, Member{Name: "OTHER"})
		view.Reset(wireBH, policyview.Session{})
		outcome = unagreedChain.Run(&view, &sets)
		if outcome.Action != OutcomeAccept {
			t.Fatalf("unagreed outcome = %+v, want accept", outcome)
		}
		if got := sets.Folded().NextHopIntent(); got.Mode != NextHopModeUnspecified {
			t.Fatalf("unagreed NextHopIntent = %+v, want unspecified (no rewrite)", got)
		}
		view.Clear()
	})
}

// TestParseBoundedUint32RefusesOverflow covers the coercion every numeric leaf
// of a BGP policy statement rule passes through.
//
// VALIDATES: Each numeric form the config tree can carry (int, int64, uint64,
// float64, string) is refused above the uint32 range rather than truncated,
// while int(4294967295) is accepted.
// PREVENTS: A 64-bit integer branch checking only the lower bound and wrapping
// 4294967296 to 0.
func TestParseBoundedUint32RefusesOverflow(t *testing.T) {
	const (
		aboveRange = 4294967296
		maxUint32  = ^uint32(0)
	)

	refused := []struct {
		name  string
		value any
	}{
		{"int", aboveRange},
		{"int64", int64(aboveRange)},
		{"uint64", uint64(aboveRange)},
		{"float64", float64(aboveRange)},
		{"string", "4294967296"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseBoundedUint32(tc.value, 0, maxUint32)
			if err == nil {
				t.Fatalf("parseBoundedUint32(%T(%v)) = %d, nil; want error (must not truncate)", tc.value, tc.value, got)
			}
			if got != 0 {
				t.Fatalf("parseBoundedUint32(%T(%v)) returned non-zero %d on error", tc.value, tc.value, got)
			}
		})
	}

	top, err := parseBoundedUint32(int(4294967295), 0, maxUint32)
	if err != nil {
		t.Fatalf("parseBoundedUint32(int(4294967295)) unexpected error: %v", err)
	}
	if top != maxUint32 {
		t.Fatalf("parseBoundedUint32(int(4294967295)) = %d, want %d", top, maxUint32)
	}
}

// TestStatementDecrementExecution proves that statement `decrement` operations
// on med, local-preference, and aigp compile to NumericActionDecrement and
// emit the decremented wire values through Chain.Run and Chain.Apply.
//
// VALIDATES: `decrement { med 30; local-preference 40; aigp 25; }` subtracts
// from the route's wire values and clamps at zero rather than underflowing.
// PREVENTS: Untested or broken NumericActionDecrement wiring in statement_ops.go.
func TestStatementDecrementExecution(t *testing.T) {
	family.RegisterTestFamilies()

	stmt := policy.Instance{
		Name: "DEC",
		Type: policy.StatementFilterType,
		Config: makeStatementConfig("deny", stmtRuleSpec{
			name: "dec-all",
			cfg: map[string]any{
				"decrement": map[string]any{
					stmtAttrMED:       "30",
					stmtAttrLocalPref: "40",
					stmtAttrAIGP:      "25",
				},
				"action": "accept",
			},
		}),
	}
	chain := compileStatementChain(t, stmtTestImportAttach, policy.FinalReject, Bases{},
		[]policy.Instance{stmt}, Member{Name: "DEC"})

	t.Run("normal_decrement", func(t *testing.T) {
		wire := buildTestUpdateWithPrefixes(t, [][]byte{
			uint32Attr(0x40, attribute.AttrLocalPref, 200),
			uint32Attr(0x80, attribute.AttrMED, 80),
			stmtAIGPAttr(100),
		}, netip.MustParsePrefix("203.0.113.0/24"))

		var view policyview.View
		view.Reset(wire, policyview.Session{})
		defer view.Clear()
		var sets RunSets
		outcome := chain.Run(&view, &sets)
		if outcome.Action != OutcomeAccept {
			t.Fatalf("outcome = %+v, want accept", outcome)
		}
		var acc filterapi.ModAccumulator
		if err := chain.Apply(&view, &sets, &acc); err != nil {
			t.Fatalf("Apply: %v", err)
		}

		var gotLP, gotMED uint32
		var gotAIGP uint64
		var foundLP, foundMED, foundAIGP bool
		for _, op := range acc.Ops() {
			if op.Action != filterapi.AttrModSet {
				continue
			}
			switch op.Code {
			case uint8(attribute.AttrLocalPref):
				gotLP, foundLP = binary.BigEndian.Uint32(op.Buf), true
			case uint8(attribute.AttrMED):
				gotMED, foundMED = binary.BigEndian.Uint32(op.Buf), true
			case uint8(attribute.AttrAIGP):
				gotAIGP, foundAIGP = binary.BigEndian.Uint64(op.Buf[3:11]), true
			}
		}
		if !foundLP || gotLP != 160 {
			t.Errorf("LOCAL_PREF = %d (found=%v), want 160", gotLP, foundLP)
		}
		if !foundMED || gotMED != 50 {
			t.Errorf("MED = %d (found=%v), want 50", gotMED, foundMED)
		}
		if !foundAIGP || gotAIGP != 75 {
			t.Errorf("AIGP = %d (found=%v), want 75", gotAIGP, foundAIGP)
		}
	})

	t.Run("clamp_at_zero", func(t *testing.T) {
		wire := buildTestUpdateWithPrefixes(t, [][]byte{
			uint32Attr(0x40, attribute.AttrLocalPref, 10),
			uint32Attr(0x80, attribute.AttrMED, 20),
			stmtAIGPAttr(10),
		}, netip.MustParsePrefix("203.0.113.0/24"))

		var view policyview.View
		view.Reset(wire, policyview.Session{})
		defer view.Clear()
		var sets RunSets
		if outcome := chain.Run(&view, &sets); outcome.Action != OutcomeAccept {
			t.Fatalf("outcome = %+v, want accept", outcome)
		}
		var acc filterapi.ModAccumulator
		if err := chain.Apply(&view, &sets, &acc); err != nil {
			t.Fatalf("Apply: %v", err)
		}

		var gotLP, gotMED uint32
		var gotAIGP uint64
		var foundLP, foundMED, foundAIGP bool
		for _, op := range acc.Ops() {
			if op.Action != filterapi.AttrModSet {
				continue
			}
			switch op.Code {
			case uint8(attribute.AttrLocalPref):
				gotLP, foundLP = binary.BigEndian.Uint32(op.Buf), true
			case uint8(attribute.AttrMED):
				gotMED, foundMED = binary.BigEndian.Uint32(op.Buf), true
			case uint8(attribute.AttrAIGP):
				gotAIGP, foundAIGP = binary.BigEndian.Uint64(op.Buf[3:11]), true
			}
		}
		if !foundLP || gotLP != 0 {
			t.Errorf("LOCAL_PREF = %d (found=%v), want 0", gotLP, foundLP)
		}
		if !foundMED || gotMED != 0 {
			t.Errorf("MED = %d (found=%v), want 0", gotMED, foundMED)
		}
		if !foundAIGP || gotAIGP != 0 {
			t.Errorf("AIGP = %d (found=%v), want 0", gotAIGP, foundAIGP)
		}
	})
}

// TestStatementRefusesInvalidSetCommunities verifies that malformed community,
// large-community, and extended-community values under set are refused at
// compile time for both -add and -remove leaves.
//
// VALIDATES: Compile refuses invalid standard, large, and extended community
// strings on all six community set leaves before a chain can be installed.
// PREVENTS: Unparseable community operations surviving config load.
func TestStatementRefusesInvalidSetCommunities(t *testing.T) {
	cases := []struct {
		leaf string
		bad  string
	}{
		{stmtLeafCommAdd, "not-a-community"},
		{stmtLeafCommRemove, "not-a-community"},
		{stmtLeafLargeCommAdd, "1:2:4294967296"},
		{stmtLeafLargeCommRemove, "1:2:4294967296"},
		{stmtLeafExtCommAdd, "target:65000:4294967296"},
		{stmtLeafExtCommRemove, "target:65000:4294967296"},
	}

	for _, tc := range cases {
		t.Run(tc.leaf, func(t *testing.T) {
			reg, err := policy.NewRegistry(policy.Instance{
				Name: "BAD-COMM",
				Type: policy.StatementFilterType,
				Config: makeStatementConfig("", stmtRuleSpec{
					name: "r1",
					cfg: map[string]any{
						"set":    map[string]any{tc.leaf: []any{tc.bad}},
						"action": "continue",
					},
				}),
			})
			if err != nil {
				t.Fatalf("NewRegistry: %v", err)
			}
			if _, err := Compile(stmtTestImportAttach, reg, []Member{{Name: "BAD-COMM"}}, policy.FinalAccept, Bases{}); err == nil {
				t.Fatalf("set %s %q was accepted, want compile refusal", tc.leaf, tc.bad)
			}
		})
	}
}

// TestStatementBGPKeyFieldCoverage proves that every BGP key accepted by the
// statement parser (`set`, `del`, `increment`, `decrement`, and inline `when`
// communities) maps onto a registered statementFieldRegistry entry enforced by
// policy.InstanceReads, policy.InstanceSets, and policy.CheckChain, and that
// Loc-RIB set keys are refused by the BGP statement parser.
//
// VALIDATES: Every BGP statement leaf registers its exact policy.Field so
// CheckChain refuses mis-attachment onto attachments lacking that field and
// accepts attachment onto BGP chains.
// PREVENTS: A newly added BGP statement operation or inline condition slipping
// past policy.CheckChain unguarded.
func TestStatementBGPKeyFieldCoverage(t *testing.T) {
	cases := []struct {
		name      string
		ruleCfg   map[string]any
		wantReads []policy.Field
		wantSets  []policy.Field
	}{
		{"set_local_preference", map[string]any{"set": map[string]any{stmtAttrLocalPref: "200"}, "action": "continue"}, nil, []policy.Field{policy.FieldLocalPreference}},
		{"set_med", map[string]any{"set": map[string]any{stmtAttrMED: "50"}, "action": "continue"}, nil, []policy.Field{policy.FieldMED}},
		{"set_origin", map[string]any{"set": map[string]any{stmtAttrOrigin: "igp"}, "action": "continue"}, nil, []policy.Field{policy.FieldOrigin}},
		{"set_next_hop", map[string]any{"set": map[string]any{stmtAttrNextHop: "192.0.2.1"}, "action": "continue"}, nil, []policy.Field{policy.FieldNextHop}},
		{"set_as_path_prepend", map[string]any{"set": map[string]any{stmtAttrASPathPrepend: "2"}, "action": "continue"}, nil, []policy.Field{policy.FieldASPath}},
		{"set_community_add", map[string]any{"set": map[string]any{stmtLeafCommAdd: []any{"65001:1"}}, "action": "continue"}, nil, []policy.Field{policy.FieldCommunity}},
		{"set_community_remove", map[string]any{"set": map[string]any{stmtLeafCommRemove: []any{"65001:1"}}, "action": "continue"}, nil, []policy.Field{policy.FieldCommunity}},
		{"set_large_community_add", map[string]any{"set": map[string]any{stmtLeafLargeCommAdd: []any{"65001:1:2"}}, "action": "continue"}, nil, []policy.Field{policy.FieldLargeCommunity}},
		{"set_large_community_remove", map[string]any{"set": map[string]any{stmtLeafLargeCommRemove: []any{"65001:1:2"}}, "action": "continue"}, nil, []policy.Field{policy.FieldLargeCommunity}},
		{"set_extended_community_add", map[string]any{"set": map[string]any{stmtLeafExtCommAdd: []any{"target:65001:1"}}, "action": "continue"}, nil, []policy.Field{policy.FieldExtendedCommunity}},
		{"set_extended_community_remove", map[string]any{"set": map[string]any{stmtLeafExtCommRemove: []any{"target:65001:1"}}, "action": "continue"}, nil, []policy.Field{policy.FieldExtendedCommunity}},
		{"del_med", map[string]any{"del": map[string]any{stmtAttrMED: true}, "action": "continue"}, nil, []policy.Field{policy.FieldMED}},
		{"increment_local_preference", map[string]any{"increment": map[string]any{stmtAttrLocalPref: "10"}, "action": "continue"}, nil, []policy.Field{policy.FieldLocalPreference}},
		{"increment_med", map[string]any{"increment": map[string]any{stmtAttrMED: "10"}, "action": "continue"}, nil, []policy.Field{policy.FieldMED}},
		{"increment_aigp", map[string]any{"increment": map[string]any{stmtAttrAIGP: "10"}, "action": "continue"}, nil, []policy.Field{policy.FieldAIGP}},
		{"decrement_local_preference", map[string]any{"decrement": map[string]any{stmtAttrLocalPref: "10"}, "action": "continue"}, nil, []policy.Field{policy.FieldLocalPreference}},
		{"decrement_med", map[string]any{"decrement": map[string]any{stmtAttrMED: "10"}, "action": "continue"}, nil, []policy.Field{policy.FieldMED}},
		{"decrement_aigp", map[string]any{"decrement": map[string]any{stmtAttrAIGP: "10"}, "action": "continue"}, nil, []policy.Field{policy.FieldAIGP}},
		{"when_community", map[string]any{"when": map[string]any{stmtAttrCommunity: []any{"65001:1"}}, "action": "continue"}, []policy.Field{policy.FieldCommunity}, nil},
		{"when_large_community", map[string]any{"when": map[string]any{stmtAttrLargeCommunity: []any{"65001:1:2"}}, "action": "continue"}, []policy.Field{policy.FieldLargeCommunity}, nil},
		{"when_extended_community", map[string]any{"when": map[string]any{stmtAttrExtCommunity: []any{"target:65001:1"}}, "action": "continue"}, []policy.Field{policy.FieldExtendedCommunity}, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inst := policy.Instance{
				Name:   "S",
				Type:   policy.StatementFilterType,
				Config: makeStatementConfig("", stmtRuleSpec{name: "r1", cfg: tc.ruleCfg}),
			}
			if _, err := compileBGPStatement(stmtTestImportAttach, inst.Name, inst.Config, nil); err != nil {
				t.Fatalf("compileBGPStatement refused %s: %v", tc.name, err)
			}

			reads, err := policy.InstanceReads(inst)
			if err != nil {
				t.Fatalf("InstanceReads: %v", err)
			}
			sets, err := policy.InstanceSets(inst)
			if err != nil {
				t.Fatalf("InstanceSets: %v", err)
			}
			if !slices.Equal(reads, tc.wantReads) {
				t.Errorf("reads = %v, want %v", reads, tc.wantReads)
			}
			if !slices.Equal(sets, tc.wantSets) {
				t.Errorf("sets = %v, want %v", sets, tc.wantSets)
			}

			reg, err := policy.NewRegistry(inst)
			if err != nil {
				t.Fatalf("NewRegistry: %v", err)
			}
			if err := policy.CheckChain(stmtTestBareAttach, reg, []string{inst.Name}); err == nil {
				t.Errorf("CheckChain(%q) accepted %s, want refusal", stmtTestBareAttach, tc.name)
			}
			if err := policy.CheckChain(stmtTestImportAttach, reg, []string{inst.Name}); err != nil {
				t.Errorf("CheckChain(%q) refused %s: %v", stmtTestImportAttach, tc.name, err)
			}
		})
	}

	for _, ribKey := range []string{"distance", "tag", "metric", "metric-type"} {
		t.Run("refuses_locrib_set_"+ribKey, func(t *testing.T) {
			cfg := makeStatementConfig("", stmtRuleSpec{
				name: "r1",
				cfg: map[string]any{
					"set":    map[string]any{ribKey: "10"},
					"action": "continue",
				},
			})
			if _, err := compileBGPStatement(stmtTestImportAttach, "BAD-RIB", cfg, nil); err == nil {
				t.Fatalf("compileBGPStatement accepted Loc-RIB key %q on BGP", ribKey)
			}
		})
	}
}
