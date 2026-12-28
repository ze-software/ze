// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Multi-instance VPP NAT44-ED planner, role provider, and tree validator tests

package firewallvpp

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: spec-vrf-vpp-advanced AC-5 -- planNAT, Verify, verifyVPPNATTree,
// and interfaceRoleUsages partition NAT44-ED state per network-instance
// (VRF 0 default plus named instances 1001/1002), allow identical internal
// overlapping subnets across instances, allow aligned output/input-network-instance
// matches, enforce one source NAT per instance, require DNAT to match an
// instance's source NAT interface, and report all active outside interfaces via
// interfaceRoleUsages.
// PREVENTS: silent cross-instance pool sharing, false duplicate refusals
// across separate VRFs, or unguarded outside interfaces in non-default VRFs.
func TestVPPPlanNATMultiInstanceAndRefusals(t *testing.T) {
	topo := testNetworkTopology()

	t.Run("plans default, red, and blue instances sorted by VrfID", func(t *testing.T) {
		tables := []firewall.Table{{
			Name:     "ze_nat",
			Family:   firewall.FamilyIP,
			Topology: topo,
			Chains: []firewall.Chain{
				natChain(firewall.HookPostrouting,
					firewall.Term{
						Name: "blue-masq",
						Matches: []firewall.Match{
							firewall.MatchOutputInterface{Name: "eth2"},
							firewall.MatchOutputNetworkInstance{Name: "blue"},
						},
						Actions: []firewall.Action{firewall.Masquerade{}},
					},
					firewall.Term{
						Name: "red-snat",
						Matches: []firewall.Match{
							firewall.MatchOutputInterface{Name: "eth1"},
							firewall.MatchOutputNetworkInstance{Name: "red"},
						},
						Actions: []firewall.Action{firewall.SNAT{
							Address:    netip.MustParseAddr("198.51.100.10"),
							AddressEnd: netip.MustParseAddr("198.51.100.12"),
						}},
					},
					firewall.Term{
						Name:    "def-masq",
						Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth0"}},
						Actions: []firewall.Action{firewall.Masquerade{}},
					},
				),
				natChain(firewall.HookPrerouting,
					firewall.Term{
						Name: "red-dnat",
						Matches: []firewall.Match{
							firewall.MatchInputInterface{Name: "eth1"},
							firewall.MatchInputNetworkInstance{Name: "red"},
							destination("198.51.100.10/32"),
							firewall.MatchProtocol{Protocol: "tcp"},
							destinationPort(443),
						},
						Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.2"), Port: 8443}},
					},
					firewall.Term{
						Name: "blue-dnat",
						Matches: []firewall.Match{
							firewall.MatchInputInterface{Name: "eth2"},
							destination("198.51.100.10/32"),
							firewall.MatchProtocol{Protocol: "tcp"},
							destinationPort(443),
						},
						Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.2"), Port: 9443}},
					},
				),
			},
		}}

		if err := Verify(tables); err != nil {
			t.Fatalf("Verify refused valid multi-instance NAT: %v", err)
		}
		plan, err := planNAT(tables)
		if err != nil {
			t.Fatalf("planNAT: %v", err)
		}
		if !plan.Active || plan.DefaultOnly() || len(plan.Instances) != 3 {
			t.Fatalf("unexpected plan: %+v", plan)
		}
		if plan.Instances[0].VrfID != 0 || plan.Instances[0].OutsideInterface != "eth0" || plan.Instances[0].SourceKind != natSourceMasquerade {
			t.Errorf("Instances[0] = %+v, want default eth0 masq", plan.Instances[0])
		}
		if plan.Instances[1].VrfID != 1001 || plan.Instances[1].OutsideInterface != "eth1" || plan.Instances[1].SourceKind != natSourceSNAT || len(plan.Instances[1].DNATs) != 1 {
			t.Errorf("Instances[1] = %+v, want red 1001 eth1 snat+dnat", plan.Instances[1])
		}
		if plan.Instances[2].VrfID != 1002 || plan.Instances[2].OutsideInterface != "eth2" || plan.Instances[2].SourceKind != natSourceMasquerade || len(plan.Instances[2].DNATs) != 1 {
			t.Errorf("Instances[2] = %+v, want blue 1002 eth2 masq+dnat", plan.Instances[2])
		}
	})

	t.Run("refuses second source NAT inside the same named instance", func(t *testing.T) {
		tables := []firewall.Table{{
			Name:     "ze_nat",
			Family:   firewall.FamilyIP,
			Topology: topo,
			Chains: []firewall.Chain{
				natChain(firewall.HookPostrouting,
					firewall.Term{
						Name:    "red-1",
						Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth1"}},
						Actions: []firewall.Action{firewall.Masquerade{}},
					},
					firewall.Term{
						Name:    "red-2",
						Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth0.100"}},
						Actions: []firewall.Action{firewall.SNAT{Address: netip.MustParseAddr("198.51.100.5")}},
					},
				),
			},
		}}
		requireRefusal(t, Verify(tables), "same network instance", "red-1", "red-2")
	})

	t.Run("refuses mismatched input-network-instance on dnat", func(t *testing.T) {
		tables := []firewall.Table{{
			Name:     "ze_nat",
			Family:   firewall.FamilyIP,
			Topology: topo,
			Chains: []firewall.Chain{
				natChain(firewall.HookPostrouting, firewall.Term{
					Name:    "red-masq",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth1"}},
					Actions: []firewall.Action{firewall.Masquerade{}},
				}),
				natChain(firewall.HookPrerouting, firewall.Term{
					Name: "bad-dnat",
					Matches: []firewall.Match{
						firewall.MatchInputInterface{Name: "eth1"},
						firewall.MatchInputNetworkInstance{Name: "blue"},
						destination("198.51.100.10/32"),
						firewall.MatchProtocol{Protocol: "tcp"},
						destinationPort(80),
					},
					Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.2"), Port: 8080}},
				}),
			},
		}}
		requireRefusal(t, Verify(tables), `input-network-instance "blue" is not supported with dnat`)
	})

	t.Run("interfaceRoleUsages and verifyVPPNATTree cover all active NAT instances", func(t *testing.T) {
		tree := parseFirewallRoleTree(t, `
interface {
	backend vpp;
	dummy d0 { unit 0 { ipv4 { address [ 192.0.2.1/24 ]; } } }
	dummy d1 { unit 0 { ipv4 { address [ 198.51.100.1/24 ]; } } }
	dummy d2 { unit 0 { ipv4 { address [ 203.0.113.1/24 203.0.113.2/24 ]; } } }
}
network {
	instance red { table 1001; interface [ d1 ]; }
	instance blue { table 1002; interface [ d2 ]; }
}
firewall {
	backend vpp;
	table nat {
		family ip;
		chain post {
			type nat;
			hook postrouting;
			priority 100;
			policy accept;
			term red-m { when { output-interface d1; } then { masquerade; } }
			term blue-m { when { output-interface d2; } then { masquerade; } }
		}
	}
}
`)
		usages, err := interfaceRoleUsages(tree)
		if err != nil {
			t.Fatalf("interfaceRoleUsages: %v", err)
		}
		if len(usages) != 2 || usages[0].Interface != "d1" || usages[1].Interface != "d2" {
			t.Fatalf("usages = %+v, want [d1, d2]", usages)
		}
		treeErr := verifyVPPNATTree(tree)
		if treeErr == nil || !strings.Contains(treeErr.Error(), `"d2"`) || !strings.Contains(treeErr.Error(), "2 configured IPv4 addresses") {
			t.Fatalf("verifyVPPNATTree = %v, want multi-IP masquerade refusal for d2", treeErr)
		}
	})
}
