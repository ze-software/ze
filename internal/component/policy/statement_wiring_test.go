// Design: docs/guide/route-policy.md -- composable policy statements on Loc-RIB chains
// Related: statement.go -- StatementFilterType and PrefixCondition registrations
// Related: rib_compile.go -- CompileRouteChain and RouteChain.Evaluate

package policy_test

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

const testStatementAttach = "test-statement-wiring import"

func init() {
	policy.MustRegisterRouteAttachment("test-statement-wiring", testStatementAttach,
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldTag, policy.FieldMetric},
		[]policy.Field{policy.FieldDistance, policy.FieldTag, policy.FieldMetric})
}

func parsePolicyMap(t *testing.T, text string) map[string]any {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(text, nil)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	sub := tree.GetContainer(policy.RootName)
	if sub == nil {
		t.Fatal("parsed config missing policy container")
	}
	return sub.ToPluginMap()
}

// TestStatementRuleActionsAcceptDenyNextContinue verifies that a compiled
// policy statement evaluates all four rule actions (accept, deny, next,
// continue) and default continue over Loc-RIB routes.
//
// VALIDATES: Immediate accept bypasses final reject, immediate deny drops
// under final accept, next applies edits and feeds the next rule in the same
// statement, and continue exits the statement to the chain final.
// PREVENTS: Regression to binary pass/reject evaluation without rule
// composition or intra-statement state propagation.
func TestStatementRuleActionsAcceptDenyNextContinue(t *testing.T) {
	const cfgText = `
policy {
	statement S {
		rule r1 {
			when { tag [ 10 ]; }
			set { distance 90; }
			action accept;
		}
		rule r2 {
			when { tag [ 20 ]; }
			action deny;
		}
		rule r3 {
			when { tag [ 30 ]; }
			set { tag 31; }
			action next;
		}
		rule r4 {
			when { tag [ 31 ]; }
			set { distance 80; }
			action continue;
		}
		default continue;
	}
}
`
	policyCfg := parsePolicyMap(t, cfgText)

	chainRejectFinal, err := policy.CompileRouteChain(testStatementAttach, []string{"S"}, policy.FinalReject, policyCfg)
	if err != nil {
		t.Fatalf("compile chain (final reject): %v", err)
	}
	chainAcceptFinal, err := policy.CompileRouteChain(testStatementAttach, []string{"S"}, policy.FinalAccept, policyCfg)
	if err != nil {
		t.Fatalf("compile chain (final accept): %v", err)
	}

	base := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("198.51.100.0/24")}

	rAccept := base
	rAccept.Tag, rAccept.HasTag = 10, true
	v := chainRejectFinal.Evaluate(rAccept)
	if v.Action != ribpolicy.ActionAccept || !v.Sets.HasDistance || v.Sets.Distance != 90 {
		t.Fatalf("rule r1 (action accept) under final reject: got %+v, want accept with distance 90", v)
	}

	rDeny := base
	rDeny.Tag, rDeny.HasTag = 20, true
	v = chainAcceptFinal.Evaluate(rDeny)
	if v.Action != ribpolicy.ActionReject {
		t.Fatalf("rule r2 (action deny) under final accept: got %+v, want reject", v)
	}

	rNextThenContinue := base
	rNextThenContinue.Tag, rNextThenContinue.HasTag = 30, true
	v = chainAcceptFinal.Evaluate(rNextThenContinue)
	if v.Action != ribpolicy.ActionAccept || !v.Sets.HasTag || v.Sets.Tag != 31 || !v.Sets.HasDistance || v.Sets.Distance != 80 {
		t.Fatalf("rule r3 (next) -> r4 (continue) under final accept: got %+v, want accept with tag 31 and distance 80", v)
	}
	v = chainRejectFinal.Evaluate(rNextThenContinue)
	if v.Action != ribpolicy.ActionReject {
		t.Fatalf("rule r3 (next) -> r4 (continue) under final reject: got %+v, want reject", v)
	}
}

// TestStatementInlinePrefixConditionLocRIB verifies that inline prefix
// conditions with optional ge/le bounds work inside statement rules on
// Loc-RIB chains without a prefix-list wrapper.
//
// VALIDATES: Inline when { prefix 0.0.0.0/0 { le 7; } } denies short prefixes
// and exact inline when { prefix 192.168.10.0/24; } matches /24 only.
// PREVENTS: Requiring a named prefix-list wrapper for single-prefix or
// single-range Loc-RIB rules, or defaulting omitted le to /32.
func TestStatementInlinePrefixConditionLocRIB(t *testing.T) {
	const cfgText = `
policy {
	statement INLINE-PFX {
		rule too-short {
			when {
				prefix 0.0.0.0/0 { le 7; }
			}
			action deny;
		}
		rule exact-lan {
			when {
				prefix 192.168.10.0/24;
			}
			action accept;
		}
		default deny;
	}
}
`
	policyCfg := parsePolicyMap(t, cfgText)
	chain, err := policy.CompileRouteChain(testStatementAttach, []string{"INLINE-PFX"}, policy.FinalReject, policyCfg)
	if err != nil {
		t.Fatalf("compile chain: %v", err)
	}

	for _, tc := range []struct {
		prefix string
		want   ribpolicy.Action
	}{
		{"10.0.0.0/6", ribpolicy.ActionReject},
		{"192.168.10.0/24", ribpolicy.ActionAccept},
		{"192.168.10.0/25", ribpolicy.ActionReject},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			r := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix(tc.prefix)}
			if got := chain.Evaluate(r).Action; got != tc.want {
				t.Errorf("prefix %s: action = %v, want %v", tc.prefix, got, tc.want)
			}
		})
	}
}
