// VALIDATES: spec-commit-verify-risk-protocol AC-7 -- Firewall verify emits structured risk warnings on management input/group changes and stays silent otherwise
package firewall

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
		LocalAddr:  "192.0.2.1:22",
	}

	const secretVal = "synthetic-fw-secret-999" // secret-scan: allow

	baseTable := func() Table {
		return Table{
			Name:   "ze_filter",
			Family: FamilyInet,
			Sets: []Set{
				{
					Name:      "pg4_mgmt",
					Type:      SetTypeIPv4,
					Flags:     SetFlagInterval,
					GroupName: "mgmt-admins",
					Elements:  []SetElement{{Value: "192.0.2.0/24"}},
				},
			},
			Chains: []Chain{
				{
					Name:   "input",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookInput,
					Policy: PolicyAccept,
					Terms: []Term{
						{
							Name: "allow-mgmt",
							Matches: []Match{
								MatchInSet{SetName: "pg4_mgmt", MatchField: SetFieldSourceAddr},
								MatchDestinationPort{Ranges: []PortRange{{Lo: 22, Hi: 22}}},
							},
							Actions: []Action{Accept{}},
						},
					},
				},
				{
					Name:   "forward",
					IsBase: true,
					Type:   ChainFilter,
					Hook:   HookForward,
					Policy: PolicyAccept,
					Terms:  []Term{},
				},
			},
		}
	}

	assertNoSecret := func(t *testing.T, warnings []rpc.VerifyWarning) {
		t.Helper()
		for _, w := range warnings {
			if strings.Contains(w.Subject, secretVal) || strings.Contains(w.Message, secretVal) || strings.Contains(w.Fix, secretVal) {
				t.Fatalf("warning leaked secret material: %+v", w)
			}
		}
	}

	t.Run("nil_and_empty_and_local_silent", func(t *testing.T) {
		active := &firewallConfig{Tables: []Table{baseTable()}}
		candTable := baseTable()
		candTable.Chains[0].Policy = PolicyDrop
		cand := &firewallConfig{Tables: []Table{candTable}}

		if got := firewallRiskWarnings(active, cand, nil); len(got) != 0 {
			t.Fatalf("expected 0 warnings for nil origin, got %+v", got)
		}
		if got := firewallRiskWarnings(active, cand, &rpc.VerifyOrigin{}); len(got) != 0 {
			t.Fatalf("expected 0 warnings for empty origin, got %+v", got)
		}
		if got := firewallRiskWarnings(active, cand, &rpc.VerifyOrigin{
			LocalVerified: true,
			RemoteAddr:    remoteOrigin.RemoteAddr,
			LocalAddr:     remoteOrigin.LocalAddr,
		}); len(got) != 0 {
			t.Fatalf("expected 0 warnings for local origin, got %+v", got)
		}
	})

	t.Run("unrelated_forward_chain_silent", func(t *testing.T) {
		active := &firewallConfig{Tables: []Table{baseTable()}}
		candTable := baseTable()
		candTable.Chains[1].Terms = append(candTable.Chains[1].Terms, Term{
			Name:    "drop-transit",
			Actions: []Action{Drop{}},
		})
		cand := &firewallConfig{Tables: []Table{candTable}}
		if got := firewallRiskWarnings(active, cand, remoteOrigin); len(got) != 0 {
			t.Fatalf("expected 0 warnings for forward chain edit, got %+v", got)
		}
	})

	t.Run("unrelated_input_port_drop_silent", func(t *testing.T) {
		active := &firewallConfig{Tables: []Table{baseTable()}}
		candTable := baseTable()
		candTable.Chains[0].Terms = append(candTable.Chains[0].Terms, Term{
			Name: "drop-http",
			Matches: []Match{
				MatchDestinationPort{Ranges: []PortRange{{Lo: 80, Hi: 80}}},
			},
			Actions: []Action{Drop{}},
		})
		cand := &firewallConfig{Tables: []Table{candTable}}
		if got := firewallRiskWarnings(active, cand, remoteOrigin); len(got) != 0 {
			t.Fatalf("expected 0 warnings for unrelated port drop, got %+v", got)
		}
	})

	t.Run("input_drop_matching_mgmt_port_warns", func(t *testing.T) {
		active := &firewallConfig{Tables: []Table{baseTable()}}
		candTable := baseTable()
		candTable.Chains[0].Terms = append(candTable.Chains[0].Terms, Term{
			Name: "drop-ssh",
			Matches: []Match{
				MatchDestinationPort{Ranges: []PortRange{{Lo: 22, Hi: 22}}},
			},
			Actions: []Action{Drop{}},
		})
		cand := &firewallConfig{Tables: []Table{candTable}}
		got := firewallRiskWarnings(active, cand, remoteOrigin)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != fwWarnMgmtRule {
			t.Fatalf("expected firewall mgmt rule warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("input_policy_drop_warns", func(t *testing.T) {
		active := &firewallConfig{Tables: []Table{baseTable()}}
		candTable := baseTable()
		candTable.Chains[0].Policy = PolicyDrop
		cand := &firewallConfig{Tables: []Table{candTable}}
		got := firewallRiskWarnings(active, cand, remoteOrigin)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != fwWarnMgmtRule {
			t.Fatalf("expected firewall input policy drop warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("policy_group_removing_remote_addr_warns", func(t *testing.T) {
		activeTable := baseTable()
		activeTable.Chains[0].Policy = PolicyDrop
		active := &firewallConfig{Tables: []Table{activeTable}}

		candTable := baseTable()
		candTable.Chains[0].Policy = PolicyDrop
		candTable.Sets[0].Elements = []SetElement{{Value: "198.51.100.0/24"}}
		cand := &firewallConfig{Tables: []Table{candTable}}

		got := firewallRiskWarnings(active, cand, remoteOrigin)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != fwWarnMgmtGroup {
			t.Fatalf("expected firewall mgmt group warning, got %+v", got)
		}
		if !strings.Contains(got[0].Subject, "mgmt-admins") {
			t.Fatalf("expected group name in subject, got %q", got[0].Subject)
		}
		assertNoSecret(t, got)
	})

	t.Run("input_drop_for_other_source_prefix_silent", func(t *testing.T) {
		active := &firewallConfig{Tables: []Table{baseTable()}}
		candTable := baseTable()
		candTable.Chains[0].Terms = append(candTable.Chains[0].Terms, Term{
			Name: "drop-other",
			Matches: []Match{
				MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}},
			},
			Actions: []Action{Drop{}},
		})
		cand := &firewallConfig{Tables: []Table{candTable}}
		if got := firewallRiskWarnings(active, cand, remoteOrigin); len(got) != 0 {
			t.Fatalf("expected 0 warnings for non-matching source prefix, got %+v", got)
		}
	})
}
