// VALIDATES: spec-commit-verify-risk-protocol AC-7 -- Policy-routing verify emits structured risk warnings on management-traffic rule/table changes and stays silent otherwise
package policyroute

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestPluginRiskWarnings(t *testing.T) {
	remoteOrigin := &rpc.VerifyOrigin{
		Surface:    "ssh",
		RemoteAddr: "192.0.2.10:54321",
		SessionRoute: &rpc.SessionRoute{
			EgressInterface: "eth0",
			RoutePrefix:     "192.0.2.0/24",
			RouteProtocol:   "static",
		},
	}

	const secretVal = "synthetic-pr-secret-999" // secret-scan: allow

	basePolicies := []PolicyRoute{
		{
			Name:       "mgmt-pbr",
			Interfaces: []InterfaceSpec{{Name: "eth0"}},
			Rules: []PolicyRule{
				{
					Name: "steer-mgmt",
					Match: PolicyMatch{
						SourceAddresses: []string{"192.0.2.0/24"},
					},
					Action: PolicyAction{
						Type:        ActionTable,
						Disposition: DispositionAccept,
						Table:       100,
					},
				},
			},
		},
	}

	assertNoSecret := func(t *testing.T, warnings []rpc.VerifyWarning) {
		t.Helper()
		for _, w := range warnings {
			if strings.Contains(w.Subject, secretVal) || strings.Contains(w.Message, secretVal) || strings.Contains(w.Fix, secretVal) {
				t.Fatalf("warning leaked secret material: %+v", w)
			}
		}
	}

	t.Run("nil_empty_local_silent", func(t *testing.T) {
		prev := &policyInstall{policies: basePolicies}
		if got := policyRouteRiskWarnings(prev, nil, nil); len(got) != 0 {
			t.Fatalf("expected 0 warnings for nil origin, got %+v", got)
		}
		if got := policyRouteRiskWarnings(prev, nil, &rpc.VerifyOrigin{}); len(got) != 0 {
			t.Fatalf("expected 0 warnings for empty origin, got %+v", got)
		}
		if got := policyRouteRiskWarnings(prev, nil, &rpc.VerifyOrigin{
			LocalVerified: true,
			RemoteAddr:    remoteOrigin.RemoteAddr,
			SessionRoute:  remoteOrigin.SessionRoute,
		}); len(got) != 0 {
			t.Fatalf("expected 0 warnings for local origin, got %+v", got)
		}
	})

	t.Run("unchanged_policy_silent", func(t *testing.T) {
		prev := &policyInstall{policies: basePolicies}
		cand := append([]PolicyRoute(nil), basePolicies...)
		if got := policyRouteRiskWarnings(prev, cand, remoteOrigin); len(got) != 0 {
			t.Fatalf("expected 0 warnings for unchanged policy, got %+v", got)
		}
	})

	t.Run("unrelated_interface_and_prefix_silent", func(t *testing.T) {
		cand := []PolicyRoute{
			{
				Name:       "other-pbr",
				Interfaces: []InterfaceSpec{{Name: "eth1"}},
				Rules: []PolicyRule{
					{
						Name: "steer-other",
						Match: PolicyMatch{
							SourceAddresses: []string{"203.0.113.0/24"},
						},
						Action: PolicyAction{
							Type:        ActionNextHop,
							Disposition: DispositionAccept,
							NextHop:     netip.MustParseAddr("198.51.100.1"),
						},
					},
				},
			},
		}
		if got := policyRouteRiskWarnings(nil, cand, remoteOrigin); len(got) != 0 {
			t.Fatalf("expected 0 warnings for unrelated policy, got %+v", got)
		}
	})

	t.Run("new_mgmt_table_rule_warns", func(t *testing.T) {
		got := policyRouteRiskWarnings(nil, basePolicies, remoteOrigin)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != prWarnMgmtChange {
			t.Fatalf("expected policy route mgmt warning, got %+v", got)
		}
		if !strings.Contains(got[0].Message, "table 100") {
			t.Fatalf("expected table id in message, got %q", got[0].Message)
		}
		assertNoSecret(t, got)
	})

	t.Run("remove_mgmt_policy_warns", func(t *testing.T) {
		prev := &policyInstall{policies: basePolicies}
		got := policyRouteRiskWarnings(prev, nil, remoteOrigin)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != prWarnMgmtChange {
			t.Fatalf("expected policy route removal warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("change_mgmt_table_warns", func(t *testing.T) {
		prev := &policyInstall{policies: basePolicies}
		cand := []PolicyRoute{
			{
				Name:       "mgmt-pbr",
				Interfaces: []InterfaceSpec{{Name: "eth0"}},
				Rules: []PolicyRule{
					{
						Name: "steer-mgmt",
						Match: PolicyMatch{
							SourceAddresses: []string{"192.0.2.0/24"},
						},
						Action: PolicyAction{
							Type:        ActionTable,
							Disposition: DispositionAccept,
							Table:       200,
						},
					},
				},
			},
		}
		got := policyRouteRiskWarnings(prev, cand, remoteOrigin)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != prWarnMgmtChange {
			t.Fatalf("expected policy route table change warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})
}

// VALIDATES: a commit that changes the order of the rules alone warns about each rule that
// steers or drops the committing session and has other rules before it than it had. The middle
// rule of a reversed list is one of them. A rule that keeps the same rules before it, or that
// does not match the session, warns about nothing.
// PREVENTS: a move that cuts the session off and passes with no warning, because every rule
// still has the content it had.
func TestReorderedPolicyRulesWarn(t *testing.T) {
	origin := &rpc.VerifyOrigin{
		Surface:      "ssh",
		RemoteAddr:   "192.0.2.10:54321",
		SessionRoute: &rpc.SessionRoute{EgressInterface: "eth0"},
	}
	const session, elsewhere = "192.0.2.0/24", "203.0.113.0/24"
	rule := func(name, source string, action PolicyAction) PolicyRule {
		return PolicyRule{Name: name, Match: PolicyMatch{SourceAddresses: []string{source}}, Action: action}
	}
	accept := PolicyAction{Disposition: DispositionAccept}
	drop := PolicyAction{Disposition: DispositionDrop}
	steer := PolicyAction{Type: ActionTable, Disposition: DispositionAccept, Table: 100}

	allow, block := rule("allow", session, accept), rule("block", session, drop)
	first, middle, last := rule("first", session, steer), rule("middle", session, drop), rule("last", session, steer)
	other, another := rule("other", elsewhere, drop), rule("another", elsewhere, steer)

	for _, test := range []struct {
		name       string
		prev, next []PolicyRule
		want       []string // The subjects, in the order of next.
	}{
		{"the accept of the session goes behind the drop", []PolicyRule{allow, block}, []PolicyRule{block, allow}, []string{"p/block"}},
		{"a reversed list", []PolicyRule{first, middle, last}, []PolicyRule{last, middle, first}, []string{"p/last", "p/middle", "p/first"}},
		{"the last rule goes first", []PolicyRule{first, middle, last}, []PolicyRule{last, first, middle}, []string{"p/last", "p/first", "p/middle"}},
		{"a swap behind an unmoved rule", []PolicyRule{first, middle, last}, []PolicyRule{first, last, middle}, []string{"p/last", "p/middle"}},
		{"a swap before an unmoved rule", []PolicyRule{first, middle, last}, []PolicyRule{middle, first, last}, []string{"p/middle", "p/first"}},
		{"a swap of rules for other hosts", []PolicyRule{other, another, first}, []PolicyRule{another, other, first}, nil},
		{"a new rule for other hosts in front", []PolicyRule{first, middle}, []PolicyRule{other, first, middle}, nil},
		{"the rule for other hosts in front goes", []PolicyRule{other, first, middle}, []PolicyRule{first, middle}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			policy := func(rules []PolicyRule) []PolicyRoute {
				return []PolicyRoute{{Name: "p", Interfaces: []InterfaceSpec{{Name: "eth0"}}, Rules: rules}}
			}
			warnings := policyRouteRiskWarnings(&policyInstall{policies: policy(test.prev)}, policy(test.next), origin)
			var got []string
			for _, warning := range warnings {
				if warning.Code != prWarnMgmtChange || warning.Severity != rpc.VerifyWarningSeverityRisk {
					t.Errorf("warning %+v, want the risk %s", warning, prWarnMgmtChange)
				}
				if !strings.Contains(warning.Message, "changing which rules run before") {
					t.Errorf("message %q does not say that the order changed", warning.Message)
				}
				got = append(got, warning.Subject)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("warnings about %q, want %q", got, test.want)
			}
		})
	}
}
