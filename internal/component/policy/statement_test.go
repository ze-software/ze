// Design: docs/guide/route-policy.md -- composable policy statements on Loc-RIB, IGP export, and redistribution chains
// Related: statement.go -- statement compiler and zero-allocation RouteEvaluator
// Related: statement_fields.go -- registration-driven statement field checks
// Related: doctor.go -- doctor-policy-next-into-default-deny post-config check

package policy_test

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/config"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_aspath"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_prefix"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestStatementLastRuleNextVsContinueAcrossDefaults proves AC-5 across all
// three statement defaults (omitted/continue, accept, deny), comparing
// `action next` vs `action continue` on the final rule of a statement.
//
// VALIDATES: On the last rule, `action next` walks into the statement default
// (continue -> next statement, accept -> immediate accept, deny -> immediate
// deny), while `action continue` always skips the statement default and moves
// to the next statement in the chain.
// PREVENTS: Conflating `action next` and `action continue` on the final rule
// or ignoring the statement's default disposition.
func TestStatementLastRuleNextVsContinueAcrossDefaults(t *testing.T) {
	const cfgText = `
policy {
	statement S-OMITTED-NEXT {
		rule last {
			when { tag [ 10 ]; }
			set { distance 90; }
			action next;
		}
	}
	statement S-OMITTED-CONTINUE {
		rule last {
			when { tag [ 10 ]; }
			set { distance 90; }
			action continue;
		}
	}
	statement S-ACCEPT-NEXT {
		rule last {
			when { tag [ 10 ]; }
			set { distance 90; }
			action next;
		}
		default accept;
	}
	statement S-ACCEPT-CONTINUE {
		rule last {
			when { tag [ 10 ]; }
			set { distance 90; }
			action continue;
		}
		default accept;
	}
	statement S-DENY-NEXT {
		rule last {
			when { tag [ 10 ]; }
			set { distance 90; }
			action next;
		}
		default deny;
	}
	statement S-DENY-CONTINUE {
		rule last {
			when { tag [ 10 ]; }
			set { distance 90; }
			action continue;
		}
		default deny;
	}
	statement SECOND {
		rule mark-second {
			set { tag 99; }
			action continue;
		}
	}
}
`
	policyCfg := parsePolicyMap(t, cfgText)
	route := ribpolicy.Route{
		Family: family.IPv4Unicast,
		Prefix: netip.MustParsePrefix("198.51.100.0/24"),
		Tag:    10,
		HasTag: true,
	}

	cases := []struct {
		name         string
		first        string
		final        policy.Final
		wantAction   ribpolicy.Action
		wantDistance uint8
		wantTag      uint32
		wantHasTag   bool
	}{
		// (a) Omitted default (= continue): next and continue both reach SECOND.
		{"omitted_default_next_accept_final", "S-OMITTED-NEXT", policy.FinalAccept, ribpolicy.ActionAccept, 90, 99, true},
		{"omitted_default_continue_accept_final", "S-OMITTED-CONTINUE", policy.FinalAccept, ribpolicy.ActionAccept, 90, 99, true},
		{"omitted_default_next_reject_final", "S-OMITTED-NEXT", policy.FinalReject, ribpolicy.ActionReject, 0, 0, false},
		{"omitted_default_continue_reject_final", "S-OMITTED-CONTINUE", policy.FinalReject, ribpolicy.ActionReject, 0, 0, false},

		// (b) default accept: next falls into default accept (immediate accept, skips SECOND and final reject),
		// while continue skips default accept, runs SECOND (sets tag 99), and reaches final.
		{"default_accept_next_skips_second", "S-ACCEPT-NEXT", policy.FinalReject, ribpolicy.ActionAccept, 90, 0, false},
		{"default_accept_continue_runs_second_final_accept", "S-ACCEPT-CONTINUE", policy.FinalAccept, ribpolicy.ActionAccept, 90, 99, true},
		{"default_accept_continue_runs_second_final_reject", "S-ACCEPT-CONTINUE", policy.FinalReject, ribpolicy.ActionReject, 0, 0, false},

		// (c) default deny: next falls into default deny (dropped even under final accept),
		// while continue jumps past default deny, runs SECOND, and is accepted under final accept.
		{"default_deny_next_drops", "S-DENY-NEXT", policy.FinalAccept, ribpolicy.ActionReject, 0, 0, false},
		{"default_deny_continue_skips_deny", "S-DENY-CONTINUE", policy.FinalAccept, ribpolicy.ActionAccept, 90, 99, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chain, err := policy.CompileRouteChain(testStatementAttach, []string{tc.first, "SECOND"}, tc.final, policyCfg)
			if err != nil {
				t.Fatalf("CompileRouteChain: %v", err)
			}
			v := chain.Evaluate(route)
			if v.Action != tc.wantAction {
				t.Fatalf("Action = %v, want %v (verdict=%+v)", v.Action, tc.wantAction, v)
			}
			if tc.wantAction != ribpolicy.ActionAccept {
				return
			}
			if !v.Sets.HasDistance || v.Sets.Distance != tc.wantDistance {
				t.Errorf("Distance = (%d, %v), want (%d, true)", v.Sets.Distance, v.Sets.HasDistance, tc.wantDistance)
			}
			if v.Sets.HasTag != tc.wantHasTag || (tc.wantHasTag && v.Sets.Tag != tc.wantTag) {
				t.Errorf("Tag = (%d, %v), want (%d, %v)", v.Sets.Tag, v.Sets.HasTag, tc.wantTag, tc.wantHasTag)
			}
		})
	}
}

// TestStatementIntraRuleSetVisibilityOnNext proves AC-4: a rule that modifies
// route fields with `action next` exposes those edits to subsequent rules in
// the same statement, and `action continue` skips later rules in that
// statement while carrying accumulated edits to the next statement in the chain.
//
// VALIDATES: Rule 1 (`set tag 77; action next`) feeds rule 2 (`when { tag [ 77 ]; }`),
// rule 2 (`set distance 80; action continue`) skips rule 3 (`set distance 200`),
// and statement 2 sees tag 77 and preserves distance 80.
// PREVENTS: Stale route snapshots across `action next`, or `action continue`
// accidentally executing remaining rules in the same statement.
func TestStatementIntraRuleSetVisibilityOnNext(t *testing.T) {
	const cfgText = `
policy {
	statement S1 {
		rule r1 {
			set { tag 77; }
			action next;
		}
		rule r2 {
			when {
				prefix 198.51.100.0/24;
				tag [ 77 ];
			}
			set { distance 80; }
			action continue;
		}
		rule r3 {
			when { tag [ 77 ]; }
			set { distance 200; }
			action continue;
		}
		default deny;
	}
	statement S2 {
		rule match-propagated-tag {
			when { tag [ 77 ]; }
			set { metric 42; }
			action accept;
		}
		default deny;
	}
}
`
	policyCfg := parsePolicyMap(t, cfgText)
	chain, err := policy.CompileRouteChain(testStatementAttach, []string{"S1", "S2"}, policy.FinalReject, policyCfg)
	if err != nil {
		t.Fatalf("CompileRouteChain: %v", err)
	}

	r1 := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("198.51.100.0/24")}
	v1 := chain.Evaluate(r1)
	if v1.Action != ribpolicy.ActionAccept {
		t.Fatalf("198.51.100.0/24: Action = %v, want accept", v1.Action)
	}
	if !v1.Sets.HasTag || v1.Sets.Tag != 77 {
		t.Errorf("198.51.100.0/24: Tag = (%d, %v), want (77, true)", v1.Sets.Tag, v1.Sets.HasTag)
	}
	if !v1.Sets.HasDistance || v1.Sets.Distance != 80 {
		t.Errorf("198.51.100.0/24: Distance = (%d, %v), want (80, true) (r3 must be skipped by continue)", v1.Sets.Distance, v1.Sets.HasDistance)
	}
	if !v1.Sets.HasMetric || v1.Sets.Metric != 42 {
		t.Errorf("198.51.100.0/24: Metric = (%d, %v), want (42, true) (S2 must see tag 77)", v1.Sets.Metric, v1.Sets.HasMetric)
	}

	r2 := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("203.0.113.0/24")}
	v2 := chain.Evaluate(r2)
	if v2.Action != ribpolicy.ActionAccept {
		t.Fatalf("203.0.113.0/24: Action = %v, want accept", v2.Action)
	}
	if !v2.Sets.HasDistance || v2.Sets.Distance != 200 {
		t.Errorf("203.0.113.0/24: Distance = (%d, %v), want (200, true) (r2 missed so r3 runs)", v2.Sets.Distance, v2.Sets.HasDistance)
	}
	if !v2.Sets.HasMetric || v2.Sets.Metric != 42 {
		t.Errorf("203.0.113.0/24: Metric = (%d, %v), want (42, true)", v2.Sets.Metric, v2.Sets.HasMetric)
	}
}

// TestStatementAttachmentFieldValidation proves AC-10: CheckChain statically
// derives each statement's read and set fields across all rules via
// registrations and refuses any mis-attached BGP or Loc-RIB/IGP field.
//
// VALIDATES: BGP-only conditions (`as-path`, `large-community`) and BGP-only
// edits (`set local-preference`, `del med`, `increment aigp`) are refused on
// Loc-RIB/OSPF; Loc-RIB `set distance` is refused on BGP and OSPF export;
// `set metric-type` is accepted on OSPF export and refused elsewhere.
// PREVENTS: Silent mis-attachment of BGP rules on IGP/Loc-RIB chains or
// Loc-RIB distance edits on BGP chains.
func TestStatementAttachmentFieldValidation(t *testing.T) {
	const cfgText = `
policy {
	as-path-list CUST-AS {
		entry "^65001$";
	}
	statement READS-ASPATH {
		rule r1 {
			when { as-path CUST-AS; }
			action accept;
		}
	}
	statement READS-LCOMM {
		rule r1 {
			when { large-community [ 65001:1:2 ]; }
			action accept;
		}
	}
	statement SETS-LOCALPREF {
		rule r1 {
			set { local-preference 200; }
			action accept;
		}
	}
	statement DELS-MED {
		rule r1 {
			del { med; }
			action continue;
		}
	}
	statement INC-AIGP {
		rule r1 {
			increment { aigp 10; }
			action continue;
		}
	}
	statement SETS-DISTANCE {
		rule r1 {
			set { distance 90; }
			action accept;
		}
	}
	statement SETS-METRIC-TYPE {
		rule r1 {
			set { metric-type type-1; }
			action accept;
		}
	}
}
`
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	policySchema, ok := schema.Get(policy.RootName).(*config.ContainerNode)
	if !ok {
		t.Fatal("policy schema node is not a container")
	}
	reg, err := policy.BuildRegistry(tree.GetContainer(policy.RootName), policySchema)
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}

	cases := []struct {
		attachment string
		stmt       string
		wantErr    string // empty means accepted
	}{
		{"ospf import", "READS-ASPATH", "reads as-path"},
		{"rib import", "READS-LCOMM", "reads large-community"},
		{"ospf import", "SETS-LOCALPREF", "sets local-preference"},
		{"rib import", "DELS-MED", "sets med"},
		{"rib import", "INC-AIGP", "sets aigp"},
		{"bgp import", "SETS-DISTANCE", "sets distance"},
		{"bgp export", "SETS-DISTANCE", "sets distance"},
		{"ospf export", "SETS-DISTANCE", "sets distance"},
		{"rib import", "SETS-DISTANCE", ""},
		{"ospf export", "SETS-METRIC-TYPE", ""},
		{"rib import", "SETS-METRIC-TYPE", "sets metric-type"},
		{"isis export", "SETS-METRIC-TYPE", "sets metric-type"},
		{"bgp export", "SETS-METRIC-TYPE", "sets metric-type"},
		{"bgp import", "READS-ASPATH", ""},
		{"bgp import", "READS-LCOMM", ""},
		{"bgp import", "SETS-LOCALPREF", ""},
		{"bgp import", "DELS-MED", ""},
		{"bgp import", "INC-AIGP", ""},
	}
	for _, tc := range cases {
		t.Run(tc.attachment+"/"+tc.stmt, func(t *testing.T) {
			err := policy.CheckChain(tc.attachment, reg, []string{tc.stmt})
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("CheckChain(%q, [%s]) refused: %v", tc.attachment, tc.stmt, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("CheckChain(%q, [%s]) accepted, want refusal containing %q", tc.attachment, tc.stmt, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("CheckChain(%q, [%s]) error = %q, want substring %q", tc.attachment, tc.stmt, err.Error(), tc.wantErr)
			}
		})
	}
}

// TestStatementSetBoundsDistanceAndMetric verifies the spec boundary table for
// Loc-RIB/IGP statement `set` leaves at both YANG parse and direct compiler
// boundaries.
//
// VALIDATES: distance accepts 0 and 255 and refuses -1 and 256; metric accepts
// 0 and 16777215 and refuses -1 and 16777216; tag accepts 0 and 4294967295 and
// refuses -1 and 4294967296; metric-type accepts type-1/type-2 and refuses
// unknown values; BGP-only del/increment/decrement containers are refused by
// the Loc-RIB statement compiler.
// PREVENTS: Off-by-one range bugs or silent acceptance of out-of-range sets.
func TestStatementSetBoundsDistanceAndMetric(t *testing.T) {
	// 1. YANG parse boundaries.
	yangCases := []struct {
		name  string
		set   string
		valid bool
	}{
		{"distance_min", "distance 0;", true},
		{"distance_max", "distance 255;", true},
		{"distance_below", "distance -1;", false},
		{"distance_above", "distance 256;", false},
		{"metric_min", "metric 0;", true},
		{"metric_max", "metric 16777215;", true},
		{"metric_below", "metric -1;", false},
		{"metric_above", "metric 16777216;", false},
		{"tag_min", "tag 0;", true},
		{"tag_max", "tag 4294967295;", true},
		{"tag_below", "tag -1;", false},
		{"tag_above", "tag 4294967296;", false},
		{"metric_type_1", "metric-type type-1;", true},
		{"metric_type_2", "metric-type type-2;", true},
		{"metric_type_invalid", "metric-type type-3;", false},
	}
	for _, tc := range yangCases {
		t.Run("yang/"+tc.name, func(t *testing.T) {
			cfgText := "policy { statement S { rule r1 { set { " + tc.set + " } action accept; } } }\n"
			_, err := config.ParseTreeWithYANG(cfgText, nil)
			if tc.valid && err != nil {
				t.Fatalf("YANG refused valid %s: %v", tc.set, err)
			}
			if !tc.valid && err == nil {
				t.Fatalf("YANG accepted invalid %s", tc.set)
			}
		})
	}

	// 2. Direct compiler boundaries (pairing the YANG check for raw JSON delivery).
	directCases := []struct {
		name    string
		rule    map[string]any
		valid   bool
		wantErr string
	}{
		{"distance_0", map[string]any{"set": map[string]any{"distance": "0"}, "action": "accept"}, true, ""},
		{"distance_255", map[string]any{"set": map[string]any{"distance": "255"}, "action": "accept"}, true, ""},
		{"distance_neg1", map[string]any{"set": map[string]any{"distance": "-1"}, "action": "accept"}, false, "distance"},
		{"distance_256", map[string]any{"set": map[string]any{"distance": "256"}, "action": "accept"}, false, "distance"},
		{"metric_0", map[string]any{"set": map[string]any{"metric": "0"}, "action": "accept"}, true, ""},
		{"metric_max", map[string]any{"set": map[string]any{"metric": "16777215"}, "action": "accept"}, true, ""},
		{"metric_neg1", map[string]any{"set": map[string]any{"metric": "-1"}, "action": "accept"}, false, "metric"},
		{"metric_above", map[string]any{"set": map[string]any{"metric": "16777216"}, "action": "accept"}, false, "metric"},
		{"tag_max", map[string]any{"set": map[string]any{"tag": "4294967295"}, "action": "accept"}, true, ""},
		{"tag_above", map[string]any{"set": map[string]any{"tag": "4294967296"}, "action": "accept"}, false, "tag"},
		{"del_med_refused", map[string]any{"del": map[string]any{"med": true}, "action": "continue"}, false, "med"},
		{"increment_refused", map[string]any{"increment": map[string]any{"med": "5"}, "action": "continue"}, false, "med"},
		{"decrement_refused", map[string]any{"decrement": map[string]any{"med": "5"}, "action": "continue"}, false, "med"},
		{"missing_action", map[string]any{"set": map[string]any{"distance": "10"}}, false, "mandatory action"},
		{"invalid_action", map[string]any{"action": "permit"}, false, "unknown action"},
	}
	for _, tc := range directCases {
		t.Run("compile/"+tc.name, func(t *testing.T) {
			policyCfg := map[string]any{
				"statement": map[string]any{
					"S": map[string]any{
						"rule": map[string]any{"r1": tc.rule},
					},
				},
			}
			_, err := policy.CompileRouteChain(testStatementAttach, []string{"S"}, policy.FinalAccept, policyCfg)
			if tc.valid {
				if err != nil {
					t.Fatalf("CompileRouteChain refused valid case: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("CompileRouteChain accepted invalid case %s", tc.name)
			}
			if tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// TestStatementZeroAllocRouteEvaluation proves that evaluating a compiled
// multi-rule statement chain over a ribpolicy.Route allocates 0 times per run.
//
// VALIDATES: Hot-path Loc-RIB/IGP/redistribute statement evaluation with
// inline prefix matching, tag matching, `action next`, `set`, and `action accept`
// performs zero heap allocations per route.
// PREVENTS: Per-route heap escapes from `ConditionCheck` pointer calls or
// intermediate slice allocations in statement evaluation.
func TestStatementZeroAllocRouteEvaluation(t *testing.T) {
	const cfgText = `
policy {
	statement HOT {
		rule tag-all {
			set { tag 100; }
			action next;
		}
		rule match-prefix-and-tag {
			when {
				prefix 198.51.100.0/22 { le 24; }
				tag [ 100 ];
			}
			set { distance 90; }
			action accept;
		}
		default deny;
	}
}
`
	policyCfg := parsePolicyMap(t, cfgText)
	chain, err := policy.CompileRouteChain(testStatementAttach, []string{"HOT"}, policy.FinalReject, policyCfg)
	if err != nil {
		t.Fatalf("CompileRouteChain: %v", err)
	}

	route := ribpolicy.Route{
		Family: family.IPv4Unicast,
		Prefix: netip.MustParsePrefix("198.51.100.0/24"),
	}
	v := chain.Evaluate(route)
	if v.Action != ribpolicy.ActionAccept || !v.Sets.HasDistance || v.Sets.Distance != 90 || !v.Sets.HasTag || v.Sets.Tag != 100 {
		t.Fatalf("unexpected initial verdict: %+v", v)
	}

	allocs := testing.AllocsPerRun(100, func() {
		res := chain.Evaluate(route)
		if res.Action != ribpolicy.ActionAccept {
			t.Fatalf("unexpected verdict: %+v", res)
		}
	})
	if allocs != 0 {
		t.Fatalf("RouteChain.Evaluate with statement allocated %.1f times per run, want 0", allocs)
	}
}

// TestDoctorWarnsLastRuleNextIntoDefaultDeny proves AC-5(c): both the policy
// plugin's post-config doctor check and `ze config validate`'s target
// validator warn under CodeDoctorPolicyNextIntoDefaultDeny when a statement
// has `default deny` and its final rule (in user order) uses `action next`.
//
// VALIDATES: Diagnostic code registration, plugin post-config doctor check
// registration, target validator registration, user-order rule inspection,
// message/fix naming statement and rule, and absence of false positives.
// PREVENTS: Operators silently losing routes matched by a final `action next`
// rule under `default deny`, or spurious warnings on safe statements.
func TestDoctorWarnsLastRuleNextIntoDefaultDeny(t *testing.T) {
	if diagnostic.Lookup(policy.CodeDoctorPolicyNextIntoDefaultDeny) == nil {
		t.Fatalf("diagnostic code %q is not registered", policy.CodeDoctorPolicyNextIntoDefaultDeny)
	}

	var checkFn func(registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic
	for _, c := range registry.PluginDoctorChecks() {
		if c.PluginName != policy.PluginName {
			continue
		}
		if slices.Contains(c.Codes, policy.CodeDoctorPolicyNextIntoDefaultDeny) {
			if c.Phase != rpc.DoctorPhasePostConfig {
				t.Fatalf("doctor check %s phase = %s, want %s", c.Name, c.Phase, rpc.DoctorPhasePostConfig)
			}
			checkFn = c.Check
			break
		}
	}
	if checkFn == nil {
		t.Fatalf("policy plugin did not register a doctor check for %s", policy.CodeDoctorPolicyNextIntoDefaultDeny)
	}

	// Note: rule names are deliberately reverse-alphabetical ("z-first", "a-last")
	// to prove user order (configorder.Entries), not alphabetical order, decides
	// which rule is last.
	const warnCfg = `
policy {
	statement BAD-STMT {
		rule z-first {
			when { tag [ 10 ]; }
			action accept;
		}
		rule a-last {
			when { tag [ 20 ]; }
			set { distance 90; }
			action next;
		}
		default deny;
	}
	statement SAFE-ORDER {
		rule a-first {
			when { tag [ 10 ]; }
			set { distance 90; }
			action next;
		}
		rule z-last {
			when { tag [ 10 ]; }
			action accept;
		}
		default deny;
	}
	statement SAFE-CONTINUE-DEFAULT {
		rule only {
			set { distance 90; }
			action next;
		}
	}
	statement SAFE-ACCEPT-DEFAULT {
		rule only {
			set { distance 90; }
			action next;
		}
		default accept;
	}
	statement SAFE-LAST-CONTINUE {
		rule only {
			set { distance 90; }
			action continue;
		}
		default deny;
	}
}
`
	tree, err := config.ParseTreeWithYANG(warnCfg, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	// 1. Plugin doctor check path (`ze doctor` / `show doctor`).
	doctorDiags := checkFn(registry.DoctorCheckContext{Tree: tree})
	if len(doctorDiags) != 1 {
		t.Fatalf("doctor check returned %d findings, want 1: %+v", len(doctorDiags), doctorDiags)
	}
	d := doctorDiags[0]
	if d.Code != policy.CodeDoctorPolicyNextIntoDefaultDeny {
		t.Errorf("code = %q, want %q", d.Code, policy.CodeDoctorPolicyNextIntoDefaultDeny)
	}
	if d.Severity != string(diagnostic.SeverityWarning) {
		t.Errorf("severity = %q, want warning", d.Severity)
	}
	for _, want := range []string{"BAD-STMT", "a-last", "default deny"} {
		if !strings.Contains(d.Message, want) {
			t.Errorf("message %q does not contain %q", d.Message, want)
		}
	}
	wantFix := "set policy statement BAD-STMT rule a-last action continue"
	if d.Fix != wantFix {
		t.Errorf("fix = %q, want %q", d.Fix, wantFix)
	}

	// 2. Target validator path (`ze config validate`).
	valDiags := config.ValidateTarget(tree, "test.conf", config.DetachedValidationContext())
	var matched []diagnostic.Diagnostic
	for _, vd := range valDiags {
		if vd.Code == policy.CodeDoctorPolicyNextIntoDefaultDeny {
			matched = append(matched, vd)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("ValidateTarget returned %d %s findings, want 1: %+v", len(matched), policy.CodeDoctorPolicyNextIntoDefaultDeny, valDiags)
	}
	if matched[0].Fix != wantFix {
		t.Errorf("ValidateTarget fix = %q, want %q", matched[0].Fix, wantFix)
	}

	// 3. Nil tree and empty config emit no finding.
	if diags := checkFn(registry.DoctorCheckContext{}); len(diags) != 0 {
		t.Errorf("nil tree emitted %+v, want none", diags)
	}
	if diags := checkFn(registry.DoctorCheckContext{Tree: config.NewTree()}); len(diags) != 0 {
		t.Errorf("empty tree emitted %+v, want none", diags)
	}
}

// TestCompileWhenEmptyAndUnsupportedCondition verifies that CompileWhen
// returns a match-all matcher on nil/empty maps and refuses unsupported keys.
//
// VALIDATES: CompileWhen matches all routes when cfg is nil or empty, compiles
// registered RouteConditions without requiring a legacy match action leaf, and
// refuses conditions not supported on RouteConditions.
// PREVENTS: Silent ignoring of BGP-only or unknown `when` conditions on
// Loc-RIB routes.
func TestCompileWhenEmptyAndUnsupportedCondition(t *testing.T) {
	route := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("198.51.100.0/24")}

	for _, cfg := range []map[string]any{nil, {}} {
		m, err := policy.CompileWhen(policy.RouteConditions, cfg, nil)
		if err != nil {
			t.Fatalf("CompileWhen(%v): %v", cfg, err)
		}
		ok, err := m.Matches(&route)
		if err != nil || !ok {
			t.Fatalf("empty CompileWhen Matches = (%v, %v), want (true, nil)", ok, err)
		}
	}

	if _, err := policy.CompileWhen(policy.RouteConditions, map[string]any{
		"large-community": []any{"65001:1:2"},
	}, nil); err == nil {
		t.Fatal("CompileWhen accepted large-community on RouteConditions, want error")
	}
}

// TestParseStatementActionAndDefault verifies exported parsers and Stringers
// for StatementAction and StatementDefault.
//
// VALIDATES: Every valid action and default parses to its typed enum value,
// omitted default resolves to StatementDefaultContinue, and invalid/missing
// values are refused.
// PREVENTS: Silent defaulting of missing mandatory rule action or unknown
// action/default strings.
func TestParseStatementActionAndDefault(t *testing.T) {
	for _, tc := range []struct {
		raw  any
		want policy.StatementAction
		str  string
	}{
		{"accept", policy.StatementActionAccept, "accept"},
		{"deny", policy.StatementActionDeny, "deny"},
		{"next", policy.StatementActionNext, "next"},
		{"continue", policy.StatementActionContinue, "continue"},
	} {
		got, err := policy.ParseStatementAction(tc.raw)
		if err != nil || got != tc.want || got.String() != tc.str {
			t.Errorf("ParseStatementAction(%v) = (%v/%q, %v), want (%v/%q, nil)", tc.raw, got, got.String(), err, tc.want, tc.str)
		}
	}
	for _, bad := range []any{nil, "", "reject", 42} {
		if _, err := policy.ParseStatementAction(bad); err == nil {
			t.Errorf("ParseStatementAction(%v) succeeded, want error", bad)
		}
	}

	for _, tc := range []struct {
		raw  any
		want policy.StatementDefault
		str  string
	}{
		{nil, policy.StatementDefaultContinue, "continue"},
		{"continue", policy.StatementDefaultContinue, "continue"},
		{"accept", policy.StatementDefaultAccept, "accept"},
		{"deny", policy.StatementDefaultDeny, "deny"},
	} {
		got, err := policy.ParseStatementDefault(tc.raw)
		if err != nil || got != tc.want || got.String() != tc.str {
			t.Errorf("ParseStatementDefault(%v) = (%v/%q, %v), want (%v/%q, nil)", tc.raw, got, got.String(), err, tc.want, tc.str)
		}
	}
	for _, bad := range []any{"", "next", "reject", 42} {
		if _, err := policy.ParseStatementDefault(bad); err == nil {
			t.Errorf("ParseStatementDefault(%v) succeeded, want error", bad)
		}
	}
}

// TestStatementSetsIGPExportMetric verifies that a policy statement attached to
// an IGP export chain (`ospf export`) sets the advertised metric and OSPF
// external metric type on evaluation, and refuses non-numeric metrics, metrics
// above the 24-bit OSPF AS-external LSA limit, and unknown metric types at
// compile time.
//
// VALIDATES: CompileRouteChain + Evaluate with `set { metric 50; metric-type
// type-1; }` sets HasMetric=true, Metric=50, MetricType=ExternalMetricType1;
// `set { metric-type type-2; }` sets MetricType=ExternalMetricType2 with
// HasMetric=false; direct compiler refuses `"metric": "16777216"`,
// `"metric": "fifty"`, and `"metric-type": "type-3"`.
// PREVENTS: Silent mis-encoding of OSPF export metrics or metric types.
func TestStatementSetsIGPExportMetric(t *testing.T) {
	const ospfExportAttach = "ospf export"

	t.Run("sets_metric_and_type_1", func(t *testing.T) {
		policyCfg := parsePolicyMap(t, `
policy {
	statement EXPORT-E1 {
		rule r1 {
			set {
				metric 50;
				metric-type type-1;
			}
			action accept;
		}
	}
}
`)
		chain, err := policy.CompileRouteChain(ospfExportAttach, []string{"EXPORT-E1"}, policy.FinalReject, policyCfg)
		if err != nil {
			t.Fatalf("CompileRouteChain: %v", err)
		}
		v := chain.Evaluate(ribpolicy.Route{})
		if v.Action != ribpolicy.ActionAccept {
			t.Fatalf("Action = %v, want accept", v.Action)
		}
		if !v.Sets.HasMetric || v.Sets.Metric != 50 {
			t.Errorf("Metric = (%d, %v), want (50, true)", v.Sets.Metric, v.Sets.HasMetric)
		}
		if v.Sets.MetricType != ribpolicy.ExternalMetricType1 {
			t.Errorf("MetricType = %v, want ExternalMetricType1", v.Sets.MetricType)
		}
	})

	t.Run("sets_type_2_without_metric", func(t *testing.T) {
		policyCfg := parsePolicyMap(t, `
policy {
	statement EXPORT-E2 {
		rule r1 {
			set {
				metric-type type-2;
			}
			action accept;
		}
	}
}
`)
		chain, err := policy.CompileRouteChain(ospfExportAttach, []string{"EXPORT-E2"}, policy.FinalReject, policyCfg)
		if err != nil {
			t.Fatalf("CompileRouteChain: %v", err)
		}
		v := chain.Evaluate(ribpolicy.Route{})
		if v.Action != ribpolicy.ActionAccept {
			t.Fatalf("Action = %v, want accept", v.Action)
		}
		if v.Sets.MetricType != ribpolicy.ExternalMetricType2 {
			t.Errorf("MetricType = %v, want ExternalMetricType2", v.Sets.MetricType)
		}
		if v.Sets.HasMetric {
			t.Errorf("HasMetric = true (Metric=%d), want false", v.Sets.Metric)
		}
	})

	for _, tc := range []struct {
		name       string
		setBlock   map[string]any
		wantSubstr string
	}{
		{"metric_above_24_bits", map[string]any{"metric": "16777216"}, "out of range"},
		{"metric_not_a_number", map[string]any{"metric": "fifty"}, "out of range"},
		{"unknown_metric_type", map[string]any{"metric-type": "type-3"}, "is invalid"},
	} {
		t.Run("refuses_"+tc.name, func(t *testing.T) {
			policyCfg := map[string]any{
				"statement": map[string]any{
					"BAD": map[string]any{
						"rule": map[string]any{
							"r1": map[string]any{
								"set":    tc.setBlock,
								"action": "accept",
							},
						},
					},
				},
			}
			_, err := policy.CompileRouteChain(ospfExportAttach, []string{"BAD"}, policy.FinalAccept, policyCfg)
			if err == nil {
				t.Fatalf("%s: compiled, want refusal", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("%s: error = %q, want substring %q", tc.name, err.Error(), tc.wantSubstr)
			}
		})
	}
}

// TestStatementLocRIBKeyFieldCoverage proves that every Loc-RIB/IGP statement
// `set` and `when` key accepted by the route compiler maps onto a registered
// field entry checked by InstanceReads, InstanceSets, and CheckChain, and that
// BGP statement keys registered in statementFieldRegistry are refused on
// Loc-RIB/IGP chains.
//
// VALIDATES: Every Loc-RIB/IGP key (`distance`, `tag`, `metric`, `metric-type`,
// `when { tag }`, `when { prefix }`) reports its exact reads/sets via
// InstanceReads/InstanceSets, compiles on a permitted route attachment, and is
// refused by CheckChain on attachments that disallow that field; and BGP keys
// (`set { community-add, origin, next-hop, as-path-prepend }`,
// `decrement { med }`, `when { community }`) report their exact BGP fields and
// are refused on Loc-RIB/IGP attachments.
// PREVENTS: A statement key being accepted by a compiler without a matching
// statementFieldRegistry entry enforced by CheckChain.
func TestStatementLocRIBKeyFieldCoverage(t *testing.T) {
	const (
		ribImportAttach  = "rib import"
		ospfExportAttach = "ospf export"
		bgpImportAttach  = "bgp import"
	)

	locRIBCases := []struct {
		name         string
		rule         map[string]any
		wantReads    []policy.Field
		wantSets     []policy.Field
		allowAttach  string
		refuseAttach string
	}{
		{
			name:         "set_distance",
			rule:         map[string]any{"set": map[string]any{"distance": "90"}, "action": "accept"},
			wantSets:     []policy.Field{policy.FieldDistance},
			allowAttach:  ribImportAttach,
			refuseAttach: bgpImportAttach,
		},
		{
			name:         "set_tag",
			rule:         map[string]any{"set": map[string]any{"tag": "7"}, "action": "accept"},
			wantSets:     []policy.Field{policy.FieldTag},
			allowAttach:  ribImportAttach,
			refuseAttach: bgpImportAttach,
		},
		{
			name:         "set_metric",
			rule:         map[string]any{"set": map[string]any{"metric": "50"}, "action": "accept"},
			wantSets:     []policy.Field{policy.FieldMetric},
			allowAttach:  ospfExportAttach,
			refuseAttach: bgpImportAttach,
		},
		{
			name:         "set_metric_type",
			rule:         map[string]any{"set": map[string]any{"metric-type": "type-1"}, "action": "accept"},
			wantSets:     []policy.Field{policy.FieldMetricType},
			allowAttach:  ospfExportAttach,
			refuseAttach: ribImportAttach,
		},
		{
			name:         "when_tag_and_set_distance",
			rule:         map[string]any{"when": map[string]any{"tag": []any{"1"}}, "set": map[string]any{"distance": "90"}, "action": "accept"},
			wantReads:    []policy.Field{policy.FieldTag},
			wantSets:     []policy.Field{policy.FieldDistance},
			allowAttach:  ribImportAttach,
			refuseAttach: bgpImportAttach,
		},
		{
			name:         "when_prefix_and_set_metric",
			rule:         map[string]any{"when": map[string]any{"prefix": map[string]any{"198.51.100.0/24": map[string]any{}}}, "set": map[string]any{"metric": "20"}, "action": "accept"},
			wantReads:    []policy.Field{policy.FieldPrefix, policy.FieldFamily},
			wantSets:     []policy.Field{policy.FieldMetric},
			allowAttach:  ospfExportAttach,
			refuseAttach: bgpImportAttach,
		},
	}

	for _, tc := range locRIBCases {
		t.Run(tc.name, func(t *testing.T) {
			stmtCfg := map[string]any{"rule": map[string]any{"r1": tc.rule}}
			inst := policy.Instance{Name: "S", Type: policy.StatementFilterType, Config: stmtCfg}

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
			if err := policy.CheckChain(tc.allowAttach, reg, []string{inst.Name}); err != nil {
				t.Errorf("CheckChain(%q) refused %s: %v", tc.allowAttach, tc.name, err)
			}
			if err := policy.CheckChain(tc.refuseAttach, reg, []string{inst.Name}); err == nil {
				t.Errorf("CheckChain(%q) accepted %s, want refusal", tc.refuseAttach, tc.name)
			}

			policyCfg := map[string]any{"statement": map[string]any{"S": stmtCfg}}
			if _, err := policy.CompileRouteChain(tc.allowAttach, []string{"S"}, policy.FinalAccept, policyCfg); err != nil {
				t.Errorf("CompileRouteChain(%q) refused %s: %v", tc.allowAttach, tc.name, err)
			}
		})
	}

	bgpCases := []struct {
		name      string
		rule      map[string]any
		wantReads []policy.Field
		wantSets  []policy.Field
	}{
		{"bgp_set_community_add", map[string]any{"set": map[string]any{"community-add": []any{"65000:1"}}, "action": "continue"}, nil, []policy.Field{policy.FieldCommunity}},
		{"bgp_set_origin", map[string]any{"set": map[string]any{"origin": "igp"}, "action": "continue"}, nil, []policy.Field{policy.FieldOrigin}},
		{"bgp_set_next_hop", map[string]any{"set": map[string]any{"next-hop": "192.0.2.1"}, "action": "continue"}, nil, []policy.Field{policy.FieldNextHop}},
		{"bgp_set_as_path_prepend", map[string]any{"set": map[string]any{"as-path-prepend": "2"}, "action": "continue"}, nil, []policy.Field{policy.FieldASPath}},
		{"bgp_decrement_med", map[string]any{"decrement": map[string]any{"med": "10"}, "action": "continue"}, nil, []policy.Field{policy.FieldMED}},
		{"bgp_when_community", map[string]any{"when": map[string]any{"community": []any{"65000:1"}}, "action": "continue"}, []policy.Field{policy.FieldCommunity}, nil},
	}

	for _, tc := range bgpCases {
		t.Run(tc.name, func(t *testing.T) {
			stmtCfg := map[string]any{"rule": map[string]any{"r1": tc.rule}}
			inst := policy.Instance{Name: "S", Type: policy.StatementFilterType, Config: stmtCfg}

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
			if err := policy.CheckChain(bgpImportAttach, reg, []string{inst.Name}); err != nil {
				t.Errorf("CheckChain(%q) refused %s: %v", bgpImportAttach, tc.name, err)
			}
			if err := policy.CheckChain(ribImportAttach, reg, []string{inst.Name}); err == nil {
				t.Errorf("CheckChain(%q) accepted %s, want refusal", ribImportAttach, tc.name)
			}
		})
	}
}
