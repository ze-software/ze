// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Per-instance VPP ACL expansion and conntrack/NAT44-ED refusals

package firewallvpp

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"go.fd.io/govpp/binapi/acl_types"

	"github.com/ze-software/ze/internal/component/firewall"
	_ "github.com/ze-software/ze/internal/component/iface/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func testNetworkTopology() *firewall.NetworkTopology {
	return &firewall.NetworkTopology{
		Instances: []firewall.NetworkInstanceTopology{
			{Name: "blue", TableID: 1002, Members: []string{"eth2"}},
			{Name: "red", TableID: 1001, Members: []string{"eth1", "eth0.100"}},
		},
		DefaultInterfaces: []string{"eth0", "eth3"},
	}
}

// VALIDATES: spec-vrf-7-firewall-and-conntrack AC-1 and AC-4 under backend vpp:
// per-instance ACL expansion (`ze/<table>/<chain>/<inst>`), deterministic tag
// compaction within aclTagMaxLen (63), per-instance refuseHiddenChains isolation,
// stateless ACL_ACTION_API_PERMIT/DENY emission, wrong-direction refusals, and
// SetCtZone, connection-state, system conntrack helper, and non-default NAT44-ED
// refusals across Verify, planNAT, and verifyVPPNATTree.
// PREVENTS: cross-VRF filter collisions or leaks, tag truncation in VPP, stateful
// PERMIT_REFLECT bypasses, and silent VRF 0 NAT programming for non-default VRFs.
func TestVPPNetworkInstanceACLAndRefusals(t *testing.T) {
	topo := testNetworkTopology()
	tcp22 := []firewall.Match{
		firewall.MatchProtocol{Protocol: "tcp"},
		destinationPort(22),
	}
	tcp443 := []firewall.Match{
		firewall.MatchProtocol{Protocol: "tcp"},
		destinationPort(443),
	}

	t.Run("expands per-instance ACLs and strips instance matches with stateless actions", func(t *testing.T) {
		tbl := firewall.Table{
			Name:     "ze_edge",
			Family:   firewall.FamilyInet,
			Topology: topo,
			Chains: []firewall.Chain{
				{
					Name:   "in",
					IsBase: true,
					Type:   firewall.ChainFilter,
					Hook:   firewall.HookInput,
					Policy: firewall.PolicyDrop,
					Terms: []firewall.Term{
						acceptTerm("allow-icmp", firewall.MatchProtocol{Protocol: "icmp"}),
						acceptTerm("allow-red-ssh", append([]firewall.Match{firewall.MatchInputNetworkInstance{Name: "red"}}, tcp22...)...),
					},
				},
				{
					Name:   "out",
					IsBase: true,
					Type:   firewall.ChainFilter,
					Hook:   firewall.HookOutput,
					Policy: firewall.PolicyAccept,
					Terms: []firewall.Term{
						dropTerm("drop-blue-https", append([]firewall.Match{firewall.MatchOutputNetworkInstance{Name: "blue"}}, tcp443...)...),
					},
				},
			},
		}
		if err := Verify([]firewall.Table{tbl}); err != nil {
			t.Fatalf("Verify refused valid per-instance config: %v", err)
		}

		// Mixed chain ("in") expands to default + all Topology instances.
		inTargets, err := expandChainACLTargets(&tbl, &tbl.Chains[0])
		if err != nil {
			t.Fatalf("expandChainACLTargets(in): %v", err)
		}
		if len(inTargets) != 3 {
			t.Fatalf("inTargets = %d, want 3 (blue, default, red)", len(inTargets))
		}
		wantTags := map[string]int{
			"ze/ze_edge/in/blue":    1,
			"ze/ze_edge/in/default": 1,
			"ze/ze_edge/in/red":     2,
		}
		for _, target := range inTargets {
			wantTermCount, ok := wantTags[target.tag]
			if !ok {
				t.Fatalf("unexpected target tag %q", target.tag)
			}
			if len(target.chain.Terms) != wantTermCount {
				t.Errorf("tag %q terms = %d, want %d", target.tag, len(target.chain.Terms), wantTermCount)
			}
			rules, err := tableACLRules(tbl.Family, target.chain)
			if err != nil {
				t.Fatalf("tableACLRules(%q): %v", target.tag, err)
			}
			for _, r := range rules {
				if r.IsPermit == acl_types.ACL_ACTION_API_PERMIT_REFLECT {
					t.Fatalf("tag %q emitted stateful ACL_ACTION_API_PERMIT_REFLECT", target.tag)
				}
				if r.IsPermit != acl_types.ACL_ACTION_API_PERMIT && r.IsPermit != acl_types.ACL_ACTION_API_DENY {
					t.Fatalf("tag %q emitted unexpected ACL action %v", target.tag, r.IsPermit)
				}
			}
		}

		// Scoped-only chain ("out") expands solely to named instance "blue".
		outTargets, err := expandChainACLTargets(&tbl, &tbl.Chains[1])
		if err != nil {
			t.Fatalf("expandChainACLTargets(out): %v", err)
		}
		if len(outTargets) != 1 || outTargets[0].instance != "blue" || outTargets[0].tag != "ze/ze_edge/out/blue" {
			t.Fatalf("outTargets = %+v, want single blue target", outTargets)
		}
		if outTargets[0].input {
			t.Errorf("output chain target must have input=false")
		}
		outRules, err := tableACLRules(tbl.Family, outTargets[0].chain)
		if err != nil {
			t.Fatalf("tableACLRules(out/blue): %v", err)
		}
		for _, r := range outRules {
			if r.IsPermit == acl_types.ACL_ACTION_API_PERMIT_REFLECT {
				t.Fatalf("out/blue emitted stateful ACL_ACTION_API_PERMIT_REFLECT")
			}
		}
	})

	t.Run("bounds long per-instance ACL tags deterministically within 63 bytes", func(t *testing.T) {
		longTable := "ze_customer_perimeter_policy_table_alpha"
		longChain := "ingress_traffic_filter_chain_primary"
		tagA := aclInstanceTag(longTable, longChain, "customer-vrf-a")
		tagB := aclInstanceTag(longTable, longChain, "customer-vrf-b")
		if len(tagA) > aclTagMaxLen || len(tagB) > aclTagMaxLen {
			t.Fatalf("compacted tags exceed %d bytes: lenA=%d (%q) lenB=%d (%q)",
				aclTagMaxLen, len(tagA), tagA, len(tagB), tagB)
		}
		if !strings.HasPrefix(tagA, aclTagPrefix) || !strings.HasPrefix(tagB, aclTagPrefix) {
			t.Fatalf("compacted tags must keep %q prefix: %q, %q", aclTagPrefix, tagA, tagB)
		}
		if tagA == tagB {
			t.Fatalf("distinct instances collided on compacted tag %q", tagA)
		}
		if again := aclInstanceTag(longTable, longChain, "customer-vrf-a"); again != tagA {
			t.Fatalf("aclInstanceTag is not deterministic: %q != %q", again, tagA)
		}

		// Verify accepts instance-scoped chains whose raw ze/<table>/<chain>/<inst> > 63.
		tbl := firewall.Table{
			Name:     longTable,
			Family:   firewall.FamilyInet,
			Topology: &firewall.NetworkTopology{Instances: []firewall.NetworkInstanceTopology{{Name: "customer-vrf-a", TableID: 1001}}},
			Chains: []firewall.Chain{{
				Name:   longChain,
				IsBase: true,
				Type:   firewall.ChainFilter,
				Hook:   firewall.HookInput,
				Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{
					acceptTerm("allow", append([]firewall.Match{firewall.MatchInputNetworkInstance{Name: "customer-vrf-a"}}, tcp22...)...),
				},
			}},
		}
		if err := Verify([]firewall.Table{tbl}); err != nil {
			t.Fatalf("Verify refused instance chain with compacted tag: %v", err)
		}
	})

	t.Run("per-instance refuseHiddenChains allows disjoint instances and refuses collisions", func(t *testing.T) {
		disjoint := []firewall.Table{
			{
				Name:     "ze_red",
				Family:   firewall.FamilyInet,
				Topology: topo,
				Chains: []firewall.Chain{filterChain("in-red", firewall.HookInput,
					acceptTerm("t", append([]firewall.Match{firewall.MatchInputNetworkInstance{Name: "red"}}, tcp22...)...),
				)},
			},
			{
				Name:     "ze_blue",
				Family:   firewall.FamilyInet,
				Topology: topo,
				Chains: []firewall.Chain{filterChain("in-blue", firewall.HookForward,
					acceptTerm("t", append([]firewall.Match{firewall.MatchInputNetworkInstance{Name: "blue"}}, tcp443...)...),
				)},
			},
			{
				Name:     "ze_def",
				Family:   firewall.FamilyInet,
				Topology: topo,
				Chains: []firewall.Chain{filterChain("in-def", firewall.HookPrerouting,
					acceptTerm("t", firewall.MatchInputNetworkInstance{Name: "default"}, firewall.MatchProtocol{Protocol: "icmp"}),
				)},
			},
		}
		if err := Verify(disjoint); err != nil {
			t.Fatalf("disjoint per-instance chains must pass Verify: %v", err)
		}

		// Identical effective filter in same instance on two hooks is permitted.
		sameFilterPair := []firewall.Table{
			{
				Name:     "ze_fs",
				Family:   firewall.FamilyInet,
				Topology: topo,
				Chains: []firewall.Chain{
					filterChain("in", firewall.HookInput, acceptTerm("t", append([]firewall.Match{firewall.MatchInputNetworkInstance{Name: "red"}}, tcp22...)...)),
					filterChain("fwd", firewall.HookForward, acceptTerm("t", append([]firewall.Match{firewall.MatchInputNetworkInstance{Name: "red"}}, tcp22...)...)),
				},
			},
		}
		if err := Verify(sameFilterPair); err != nil {
			t.Fatalf("identical per-instance pair must pass Verify: %v", err)
		}

		// Same-instance differing chains collide.
		collideRed := []firewall.Table{
			{
				Name:     "ze_a",
				Family:   firewall.FamilyInet,
				Topology: topo,
				Chains:   []firewall.Chain{filterChain("c1", firewall.HookInput, acceptTerm("t1", firewall.MatchInputNetworkInstance{Name: "red"}))},
			},
			{
				Name:     "ze_b",
				Family:   firewall.FamilyInet,
				Topology: topo,
				Chains:   []firewall.Chain{filterChain("c2", firewall.HookForward, dropTerm("t2", firewall.MatchInputNetworkInstance{Name: "red"}))},
			},
		}
		requireRefusal(t, Verify(collideRed), `network-instance "red"`, "more than one filter chain", kernelFixText)

		// Unscoped chain collides with instance-scoped chain on that instance.
		collideUnscoped := []firewall.Table{
			{
				Name:     "ze_global",
				Family:   firewall.FamilyInet,
				Topology: topo,
				Chains:   []firewall.Chain{filterChain("glob", firewall.HookInput, acceptTerm("t1"))},
			},
			{
				Name:     "ze_red",
				Family:   firewall.FamilyInet,
				Topology: topo,
				Chains:   []firewall.Chain{filterChain("red", firewall.HookForward, dropTerm("t2", firewall.MatchInputNetworkInstance{Name: "red"}))},
			},
		}
		requireRefusal(t, Verify(collideUnscoped), `network-instance "red"`, "more than one filter chain")
	})

	t.Run("refuses wrong-direction instance matches, unknown instances, and conflicting terms", func(t *testing.T) {
		cases := []struct {
			name  string
			chain firewall.Chain
			want  string
			opErr bool
		}{
			{
				name:  "input-network-instance on output hook",
				chain: filterChain("out", firewall.HookOutput, acceptTerm("t", firewall.MatchInputNetworkInstance{Name: "red"})),
				want:  "input-network-instance on hook output is not supported",
				opErr: true,
			},
			{
				name:  "output-network-instance on forward hook",
				chain: filterChain("fwd", firewall.HookForward, acceptTerm("t", firewall.MatchOutputNetworkInstance{Name: "blue"})),
				want:  "output-network-instance on hook forward is not supported",
				opErr: true,
			},
			{
				name:  "output-network-instance on input hook",
				chain: filterChain("in", firewall.HookInput, acceptTerm("t", firewall.MatchOutputNetworkInstance{Name: "blue"})),
				want:  "output-network-instance on hook input is not supported",
				opErr: true,
			},
			{
				name:  "unknown network-instance",
				chain: filterChain("in", firewall.HookInput, acceptTerm("t", firewall.MatchInputNetworkInstance{Name: "green"})),
				want:  `network-instance "green" names an unknown network instance`,
				opErr: true,
			},
			{
				name: "two distinct input-network-instance matches in one term",
				chain: filterChain("in", firewall.HookInput, acceptTerm("t",
					firewall.MatchInputNetworkInstance{Name: "red"},
					firewall.MatchInputNetworkInstance{Name: "blue"},
				)),
				want:  "more than one network instance in one term",
				opErr: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := Verify([]firewall.Table{{Name: "ze_wan", Family: firewall.FamilyInet, Topology: topo, Chains: []firewall.Chain{tc.chain}}})
				requireRefusal(t, err, tc.want)
				if tc.opErr {
					if _, ok := errors.AsType[*opererr.Error](err); !ok {
						t.Errorf("expected *opererr.Error, got %T: %v", err, err)
					}
				}
			})
		}
	})

	t.Run("refuses SetCtZone, connection-state, and system conntrack module", func(t *testing.T) {
		ctZoneTbl := []firewall.Table{{
			Name:     "ze_wan",
			Family:   firewall.FamilyInet,
			Topology: topo,
			Chains: []firewall.Chain{filterChain("in", firewall.HookPrerouting, firewall.Term{
				Name:    "zone",
				Matches: []firewall.Match{firewall.MatchInputNetworkInstance{Name: "red"}},
				Actions: []firewall.Action{firewall.SetCtZone{Zone: 1001, Direction: firewall.CtZoneDirOriginal}, firewall.Accept{}},
			})},
		}}
		err := Verify(ctZoneTbl)
		requireRefusal(t, err, "ct zone action is not supported by backend vpp", kernelFixText)
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Errorf("SetCtZone refusal must be *opererr.Error, got %T: %v", err, err)
		}

		connStateTbl := []firewall.Table{{
			Name:     "ze_wan",
			Family:   firewall.FamilyInet,
			Topology: topo,
			Chains: []firewall.Chain{filterChain("in", firewall.HookInput, acceptTerm("stateful",
				firewall.MatchInputNetworkInstance{Name: "red"},
				firewall.MatchConnState{States: firewall.ConnStateEstablished | firewall.ConnStateRelated},
			))},
		}}
		err = Verify(connStateTbl)
		requireRefusal(t, err, "connection-state not supported by backend vpp", kernelFixText)

		// VerifyConfig refuses system conntrack module under firewall backend vpp.
		err = firewall.VerifyConfig([]sdk.ConfigSection{
			{Root: firewall.ConfigRoot, Data: `{"firewall":{"backend":"vpp"}}`},
			{Root: "system/conntrack", Data: `{"system":{"conntrack":{"module":["ftp"]}}}`},
		})
		requireRefusal(t, err, "ct helper assignment not supported by backend vpp")
	})

	t.Run("accepts per-instance non-default NAT44-ED and refuses cross-instance mismatches", func(t *testing.T) {
		masqRed := []firewall.Table{{
			Name:     "ze_nat",
			Family:   firewall.FamilyIP,
			Topology: topo,
			Chains: []firewall.Chain{natChain(firewall.HookPostrouting, firewall.Term{
				Name:    "masq-red",
				Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth1"}},
				Actions: []firewall.Action{firewall.Masquerade{}},
			})},
		}}
		if err := Verify(masqRed); err != nil {
			t.Fatalf("Verify refused valid non-default instance NAT44-ED: %v", err)
		}

		// DNAT on "red" interface "eth1" without a matching source NAT in "red" is refused.
		dnatCrossInst := []firewall.Table{{
			Name:     "ze_nat",
			Family:   firewall.FamilyIP,
			Topology: topo,
			Chains: []firewall.Chain{
				natChain(firewall.HookPostrouting, firewall.Term{
					Name:    "masq-def",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth0"}},
					Actions: []firewall.Action{firewall.Masquerade{}},
				}),
				natChain(firewall.HookPrerouting, firewall.Term{
					Name: "dnat-red",
					Matches: []firewall.Match{
						firewall.MatchInputInterface{Name: "eth1"},
						destination("203.0.113.10/32"),
						firewall.MatchProtocol{Protocol: "tcp"},
						destinationPort(80),
					},
					Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.10"), Port: 8080}},
				}),
			},
		}}
		requireRefusal(t, Verify(dnatCrossInst), `dnat on input-interface "eth1" (network-instance "red") without a matching source NAT term in the same network instance`)

		// Explicit output-network-instance mismatched from output-interface's instance is refused.
		natWithNIMatch := []firewall.Table{{
			Name:     "ze_nat",
			Family:   firewall.FamilyIP,
			Topology: topo,
			Chains: []firewall.Chain{natChain(firewall.HookPostrouting, firewall.Term{
				Name:    "snat-ni",
				Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth0"}, firewall.MatchOutputNetworkInstance{Name: "red"}},
				Actions: []firewall.Action{firewall.SNAT{Address: netip.MustParseAddr("203.0.113.1")}},
			})},
		}}
		requireRefusal(t, Verify(natWithNIMatch), `output-network-instance "red" is not supported with snat`)

		// verifyVPPNATTree resolves logical ethernet names and os-name to instance topology
		// cleanly, enforcing multi-IP masquerade checks per instance.
		tree := parseFirewallRoleTree(t, `
interface {
	backend vpp;
	ethernet wan {
		os-name eth1;
	}
}
network {
	instance red {
		table 1001;
		interface [ eth1 ];
	}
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
			term m {
				when { output-interface wan; }
				then { masquerade; }
			}
		}
	}
}
`)
		if err := verifyVPPNATTree(tree); err != nil {
			t.Fatalf("verifyVPPNATTree refused single-IP non-default masquerade: %v", err)
		}

		usages, err := interfaceRoleUsages(tree)
		if err != nil {
			t.Fatalf("interfaceRoleUsages: %v", err)
		}
		if len(usages) != 1 || usages[0].Interface != "wan" {
			t.Fatalf("interfaceRoleUsages = %+v, want wan RoleFeature", usages)
		}

		// Default-instance NAT44-ED remains accepted when non-default VRFs exist.
		defTree := parseFirewallRoleTree(t, `
interface {
	backend vpp;
	ethernet eth0 { }
	ethernet eth1 { }
}
network {
	instance red {
		table 1001;
		interface [ eth1 ];
	}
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
			term m {
				when { output-interface eth0; }
				then { masquerade; }
			}
		}
	}
}
`)
		if err := verifyVPPNATTree(defTree); err != nil {
			t.Fatalf("default-instance NAT44-ED must stay accepted: %v", err)
		}
	})
}
