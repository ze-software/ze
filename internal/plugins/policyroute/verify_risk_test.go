// VALIDATES: spec-commit-verify-risk-protocol AC-7 -- Policy-routing verify emits structured risk warnings on management-traffic rule/table changes and stays silent otherwise
package policyroute

import (
	"net/netip"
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
					Name:  "steer-mgmt",
					Order: 10,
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
						Name:  "steer-other",
						Order: 10,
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
						Name:  "steer-mgmt",
						Order: 10,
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
