package policy

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// matchTestProtocol is a route source registered for the protocol condition.
var matchTestProtocol = redistevents.RegisterProtocol("test-match-source")

// TestMatchConditions: each condition, alone, passes a route carrying a
// value it names and fails one that carries another value or none. Method:
// compile one instance per condition and judge a route that matches and
// routes that do not; a route lacking the field never matches, because
// absence is never a match.
func TestMatchConditions(t *testing.T) {
	base := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.0.0.0/24"), Source: matchTestProtocol}
	with := func(edit func(r *ribpolicy.Route)) ribpolicy.Route {
		r := base
		edit(&r)
		return r
	}
	cases := []struct {
		name  string
		cfg   map[string]any
		match ribpolicy.Route
		miss  []ribpolicy.Route
	}{
		{"family", map[string]any{"family": []any{"ipv4/unicast"}}, base,
			[]ribpolicy.Route{with(func(r *ribpolicy.Route) { r.Family = family.IPv6Unicast })}},
		{"protocol registered", map[string]any{"protocol": []any{"test-match-source"}}, base,
			[]ribpolicy.Route{with(func(r *ribpolicy.Route) { r.Source = 0 })}},
		{"protocol ebgp", map[string]any{"protocol": []any{"ebgp"}},
			with(func(r *ribpolicy.Route) { r.IsBGP, r.IsEBGP = true, true }),
			[]ribpolicy.Route{with(func(r *ribpolicy.Route) { r.IsBGP = true }), base}},
		{"protocol ibgp", map[string]any{"protocol": []any{"ibgp"}},
			with(func(r *ribpolicy.Route) { r.IsBGP = true }),
			[]ribpolicy.Route{with(func(r *ribpolicy.Route) { r.IsBGP, r.IsEBGP = true, true }), base}},
		{"next-hop", map[string]any{"next-hop": []any{"192.0.2.0/24"}},
			with(func(r *ribpolicy.Route) { r.NextHop = netip.MustParseAddr("192.0.2.9") }),
			[]ribpolicy.Route{with(func(r *ribpolicy.Route) { r.NextHop = netip.MustParseAddr("198.51.100.1") }), base}},
		{"interface", map[string]any{"interface": []any{"eth0"}},
			with(func(r *ribpolicy.Route) { r.Interface = "eth0" }),
			[]ribpolicy.Route{with(func(r *ribpolicy.Route) { r.Interface = "eth1" }), base}},
		{"metric range", map[string]any{"metric": map[string]any{"minimum": "10", "maximum": "20"}},
			with(func(r *ribpolicy.Route) { r.Metric = 20 }),
			[]ribpolicy.Route{with(func(r *ribpolicy.Route) { r.Metric = 9 }), with(func(r *ribpolicy.Route) { r.Metric = 21 })}},
		{"metric minimum only", map[string]any{"metric": map[string]any{"minimum": "10"}},
			with(func(r *ribpolicy.Route) { r.Metric = 4294967295 }),
			[]ribpolicy.Route{with(func(r *ribpolicy.Route) { r.Metric = 9 })}},
		{"tag", map[string]any{"tag": []any{"0"}},
			with(func(r *ribpolicy.Route) { r.HasTag = true }),
			[]ribpolicy.Route{base, with(func(r *ribpolicy.Route) { r.Tag, r.HasTag = 1, true })}},
		{"level", map[string]any{"level": []any{"1"}},
			with(func(r *ribpolicy.Route) { r.Level = ribpolicy.ISISLevel1 }),
			[]ribpolicy.Route{base, with(func(r *ribpolicy.Route) { r.Level = ribpolicy.ISISLevel2 })}},
		{"route-type", map[string]any{"route-type": []any{"nssa-2"}},
			with(func(r *ribpolicy.Route) { r.OSPFRouteType = ribpolicy.OSPFNSSA2 }),
			[]ribpolicy.Route{base, with(func(r *ribpolicy.Route) { r.OSPFRouteType = ribpolicy.OSPFExternal2 })}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := CompileRouteWhen(tc.cfg, nil)
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			if matches, err := m.Matches(&tc.match); err != nil || !matches {
				t.Errorf("did not match %+v (err %v)", tc.match, err)
			}
			for _, r := range tc.miss {
				if matches, err := m.Matches(&r); err != nil || matches {
					t.Errorf("matched %+v (err %v)", r, err)
				}
			}
		})
	}
}

// TestMatchConditionRefusals: a condition value the matcher cannot read is
// refused at compile, naming the condition, never read as a match-all.
func TestMatchConditionRefusals(t *testing.T) {
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"family", []any{"ipv9/unicast"}},
		{"protocol", []any{"no-such-source"}},
		{"next-hop", []any{"192.0.2.1/24"}},
		{"metric", map[string]any{"minimum": "20", "maximum": "10"}},
		{"tag", []any{"many"}},
		{"route-type", []any{"external-3"}},
		{"interface", []any{}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			_, err := CompileRouteWhen(map[string]any{tc.key: tc.value}, nil)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), "when "+tc.key) {
				t.Errorf("err %q does not name the condition %s", err, tc.key)
			}
		})
	}
}

// TestStatementRuleActionDispatch verifies statement rule action dispatch for
// accept, deny, and invalid actions over tag 4242.
//
// VALIDATES: Statement rule action dispatch accepts or denies matching routes
// and refuses unknown action spellings.
// PREVENTS: Silent fallback on an unknown statement rule action.
func TestStatementRuleActionDispatch(t *testing.T) {
	tagged := ribpolicy.Route{Family: family.IPv4Unicast, Tag: 4242, HasTag: true}
	untagged := ribpolicy.Route{Family: family.IPv4Unicast}
	for _, tc := range []struct {
		name           string
		action         string
		stmtDefault    string
		rejectTagged   bool
		rejectUntagged bool
	}{
		{"accept with default deny", "accept", "deny", false, true},
		{"deny with default continue", "deny", "continue", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stmtCfg := map[string]any{
				"default": tc.stmtDefault,
				"rule": map[string]any{
					"r1": map[string]any{
						"when":   map[string]any{"tag": []any{"4242"}},
						"action": tc.action,
					},
				},
			}
			evaluate, err := compileStatementRouteEvaluator("S", stmtCfg, nil)
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			if got := evaluate(tagged).Verdict == RouteVerdictDeny; got != tc.rejectTagged {
				t.Errorf("tagged route rejected = %v, want %v", got, tc.rejectTagged)
			}
			if got := evaluate(untagged).Verdict == RouteVerdictDeny; got != tc.rejectUntagged {
				t.Errorf("untagged route rejected = %v, want %v", got, tc.rejectUntagged)
			}
		})
	}
	badCfg := map[string]any{
		"rule": map[string]any{
			"r1": map[string]any{
				"when":   map[string]any{"tag": []any{"4242"}},
				"action": "permit",
			},
		},
	}
	_, err := compileStatementRouteEvaluator("S", badCfg, nil)
	if err == nil || !strings.Contains(err.Error(), "action") {
		t.Fatalf("action permit: err = %v, want a refusal naming the action", err)
	}
}
