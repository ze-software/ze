// Design: docs/architecture/policyroute/policy-routing.md -- policy route then network-instance steering

package policyroute

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: AC-6 for `policy route ... then { network-instance <name>; accept|continue; }`:
// parsing, validation/refusals, instance table resolution (254 and 1001) even with
// zero member interfaces, direct ip rule targeting with zero 2000..2999 auto-table
// allocation, dual-stack empty-when ip rules, single/dual address-filtered rules,
// member vs default band placement with guards, and VPP dataplane refusal.
// PREVENTS: silent acceptance of unknown instances, dropped IPv6 steering on
// empty-when rules, spurious 2000..2999 table allocation, or skipped resolution
// when no member interfaces exist.
func TestPolicyRouteNetworkInstance(t *testing.T) {
	t.Run("parsing and validation refusals", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			then    string
			wantErr string
		}{
			{
				name:    "missing disposition refused",
				then:    `"network-instance":"red"`,
				wantErr: "missing disposition",
			},
			{
				name:    "drop with network-instance refused",
				then:    `"network-instance":"red","drop":""`,
				wantErr: "conflicting actions",
			},
			{
				name:    "table with network-instance refused",
				then:    `"network-instance":"red","table":"100","accept":""`,
				wantErr: "conflicting actions",
			},
			{
				name:    "next-hop with network-instance refused",
				then:    `"network-instance":"red","next-hop":"10.0.0.1","accept":""`,
				wantErr: "conflicting actions",
			},
			{
				name:    "empty network-instance refused",
				then:    `"network-instance":"   ","accept":""`,
				wantErr: "non-empty network instance name",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				raw := `{"policy":{"route":{"p1":{"interface":"eth0","rule":{"r1":{"then":{` + tc.then + `}}}}}}}`
				_, err := parsePolicyConfig(raw)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
			})
		}

		t.Run("unknown network-instance refused with opererr even with zero members", func(t *testing.T) {
			sections := []sdk.ConfigSection{
				{
					Root: configRoot,
					Data: `{"policy":{"route":{"p1":{"interface":"eth0","rule":{"r1":{"then":{"network-instance":"missing","accept":""}}}}}}}`,
				},
				{
					Root: networkinstance.ConfigRoot,
					Data: `{"network":{"instance":{"red":{"table":"1001"}}}}`,
				},
			}
			err := verifyPolicyConfig(sections)
			requireRefusal(t, err, "policy route p1 rule r1", "missing", "not configured", "fix: ")
		})

		t.Run("unassigned member check applies to network-instance target", func(t *testing.T) {
			sections := []sdk.ConfigSection{
				{
					Root: configRoot,
					Data: `{"policy":{"route":{"p1":{"rule":{"r1":{"then":{"network-instance":"blue","accept":""}}}}}}}`,
				},
				{
					Root: networkinstance.ConfigRoot,
					Data: `{"network":{"instance":{"red":{"table":"1001","interface":["eth1"]},"blue":{"table":"1002"}}}}`,
				},
			}
			err := verifyPolicyConfig(sections)
			requireRefusal(t, err, "policy route p1 rule r1", "names no interface", "eth1", "fix: ")
		})
	})

	t.Run("direct table targeting 254 and 1001 with zero 2000..2999 allocation", func(t *testing.T) {
		const cfgText = `
network {
	instance red {
		table 1001;
	}
}
policy {
	route to-red {
		interface [ eth0 ];
		rule r1 {
			then {
				network-instance red;
				accept;
			}
		}
	}
	route to-default {
		interface [ eth2 ];
		rule r2 {
			then {
				network-instance default;
				tcp-mss 1400;
				continue;
			}
		}
	}
}
`
		tree, err := config.ParseTreeWithYANG(cfgText, nil)
		require.NoError(t, err)

		sections, err := config.BuildPluginConfigSections(
			tree.ToPluginMap(),
			[]string{configRoot, configRootPolicy, networkinstance.ConfigRoot},
		)
		require.NoError(t, err)

		policies, err := verifyPolicySections(sections)
		require.NoError(t, err)
		require.Len(t, policies, 2)

		res, err := newAllocator().translate(policies)
		require.NoError(t, err)

		// No 2000..2999 auto-tables and no AutoRoutes are allocated.
		assert.Empty(t, res.AutoRoutes)
		assert.Empty(t, res.numbers.tables)
		for _, r := range res.IPRules {
			assert.False(t, iprule.PolicyRouteAutoTables.Contains(r.Table), "unexpected auto-table %d", r.Table)
		}

		// Dual-stack ip rules (IPv4 and IPv6) are emitted for each empty-when rule.
		require.Len(t, res.IPRules, 4)

		// Verify table 254 (default) and table 1001 (red) rules both have IPv4 + IPv6.
		byTable := map[uint32][]ipRuleSpec{}
		for _, r := range res.IPRules {
			byTable[r.Table] = append(byTable[r.Table], r)
		}
		require.Len(t, byTable[networkinstance.DefaultTableID], 2)
		require.Len(t, byTable[1001], 2)
		for _, tableID := range []uint32{networkinstance.DefaultTableID, 1001} {
			rules := byTable[tableID]
			assert.False(t, rules[0].IsV6)
			assert.True(t, rules[1].IsV6)
			assert.Equal(t, rules[0].Mark, rules[1].Mark)
			assert.Equal(t, rules[0].Priority, rules[1].Priority)
			assert.GreaterOrEqual(t, rules[0].Priority, iprule.DefaultPolicyPriorities.First)
			assert.LessOrEqual(t, rules[0].Priority, iprule.DefaultPolicyPriorities.Last)
		}

		// Verify ze_pr table has arrival chain and expected term actions.
		require.Len(t, res.Tables, 1)
		tbl := res.Tables[0]
		require.GreaterOrEqual(t, len(tbl.Chains), 2)
		assert.Equal(t, arrivalChain, tbl.Chains[1].Name)

		terms := policyTerms(t, tbl)
		require.Len(t, terms, 2)
		assert.Equal(t, "to-default-r2", terms[0].Name)
		assert.Equal(t, []firewall.Action{
			firewall.SetTCPMSS{Size: 1400},
			firewall.SetMark{Value: byTable[networkinstance.DefaultTableID][0].Mark, Mask: 0xFFFFFFFF},
		}, terms[0].Actions)
		assert.Equal(t, "to-red-r1", terms[1].Name)
		assert.Equal(t, []firewall.Action{
			firewall.SetMark{Value: byTable[1001][0].Mark, Mask: 0xFFFFFFFF},
			firewall.Accept{},
		}, terms[1].Actions)
	})

	t.Run("address-filtered rules emit only matching families and table rules keep legacy single IPv4", func(t *testing.T) {
		groups := policyGroupsSection(`"address-group":{"dual":{"cidr":["192.0.2.0/24","2001:db8::/32"]}}`)
		netSec := sdk.ConfigSection{
			Root: networkinstance.ConfigRoot,
			Data: `{"network":{"instance":{"red":{"table":"1001"}}}}`,
		}

		for _, tc := range []struct {
			name     string
			whenJSON string
			thenJSON string
			wantV4   bool
			wantV6   bool
			wantTbl  uint32
		}{
			{
				name:     "empty when with network-instance emits dual-stack",
				whenJSON: `"protocol":"tcp"`,
				thenJSON: `"network-instance":"red","accept":""`,
				wantV4:   true,
				wantV6:   true,
				wantTbl:  1001,
			},
			{
				name:     "ipv4-only source-address emits ipv4 only",
				whenJSON: `"source-address":"10.0.0.0/8"`,
				thenJSON: `"network-instance":"red","accept":""`,
				wantV4:   true,
				wantV6:   false,
				wantTbl:  1001,
			},
			{
				name:     "ipv6-only destination-address emits ipv6 only",
				whenJSON: `"destination-address":"2001:db8::/32"`,
				thenJSON: `"network-instance":"red","accept":""`,
				wantV4:   false,
				wantV6:   true,
				wantTbl:  1001,
			},
			{
				name:     "dual-family group emits dual-stack",
				whenJSON: `"source-address":"@dual"`,
				thenJSON: `"network-instance":"red","accept":""`,
				wantV4:   true,
				wantV6:   true,
				wantTbl:  1001,
			},
			{
				name:     "legacy table without address match keeps single ipv4",
				whenJSON: `"protocol":"tcp"`,
				thenJSON: `"table":"100","accept":""`,
				wantV4:   true,
				wantV6:   false,
				wantTbl:  100,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				routeSec := sdk.ConfigSection{
					Root: configRoot,
					Data: `{"policy":{"route":{"p1":{"interface":"eth0","rule":{"r1":{"when":{` +
						tc.whenJSON + `},"then":{` + tc.thenJSON + `}}}}}}}`,
				}
				policies, err := verifyPolicySections([]sdk.ConfigSection{routeSec, groups, netSec})
				require.NoError(t, err)
				res, err := newAllocator().translate(policies)
				require.NoError(t, err)
				assert.Empty(t, res.AutoRoutes)

				var gotV4, gotV6 bool
				for _, r := range res.IPRules {
					assert.Equal(t, tc.wantTbl, r.Table)
					if r.IsV6 {
						gotV6 = true
					} else {
						gotV4 = true
					}
				}
				assert.Equal(t, tc.wantV4, gotV4)
				assert.Equal(t, tc.wantV6, gotV6)
			})
		}
	})

	t.Run("member interface steering uses bandMember and guard chain", func(t *testing.T) {
		sections := []sdk.ConfigSection{
			{
				Root: configRoot,
				Data: `{"policy":{"route":{"p1":{"interface":"eth1","rule":{"r1":{"then":{"network-instance":"default","accept":""}}}}}}}`,
			},
			{
				Root: networkinstance.ConfigRoot,
				Data: `{"network":{"instance":{"red":{"table":"1001","interface":["eth1"]}}}}`,
			},
		}
		policies, err := verifyPolicySections(sections)
		require.NoError(t, err)
		res, err := newAllocator().translate(policies)
		require.NoError(t, err)

		require.Len(t, res.IPRules, 2)
		for _, r := range res.IPRules {
			assert.Equal(t, networkinstance.DefaultTableID, r.Table)
			assert.GreaterOrEqual(t, r.Priority, iprule.MemberPolicyPriorities.First)
			assert.LessOrEqual(t, r.Priority, iprule.MemberPolicyPriorities.Last)
		}
		assert.Equal(t, []string{"red"}, res.guarded)
		require.Len(t, res.Tables, 1)
		assert.True(t, slices.ContainsFunc(res.Tables[0].Chains, func(c firewall.Chain) bool {
			return c.Name == "guard-1"
		}))
	})

	t.Run("changing target instance table triggers reinstall", func(t *testing.T) {
		routeSec := sdk.ConfigSection{
			Root: configRoot,
			Data: `{"policy":{"route":{"p1":{"interface":"eth0","rule":{"r1":{"then":{"network-instance":"red","accept":""}}}}}}}`,
		}
		oldPolicies, err := verifyPolicySections([]sdk.ConfigSection{
			routeSec,
			{Root: networkinstance.ConfigRoot, Data: `{"network":{"instance":{"red":{"table":"1001"}}}}`},
		})
		require.NoError(t, err)
		newPolicies, err := verifyPolicySections([]sdk.ConfigSection{
			routeSec,
			{Root: networkinstance.ConfigRoot, Data: `{"network":{"instance":{"red":{"table":"1002"}}}}`},
		})
		require.NoError(t, err)

		res, err := newAllocator().translate(oldPolicies)
		require.NoError(t, err)
		assert.False(t, policiesUnchanged(res, oldPolicies, newPolicies))
		assert.Equal(t, uint32(1002), newPolicies[0].Rules[0].Action.Table)
	})

	t.Run("VPP dataplane refusal preserved via Planes kernel", func(t *testing.T) {
		reg := registry.Lookup(pluginName)
		require.NotNil(t, reg)
		require.Len(t, reg.DataPlaneFeatures, 1)
		feat := reg.DataPlaneFeatures[0]
		assert.Equal(t, "policy route", feat.ConfigPath)
		assert.Equal(t, []string{"kernel"}, feat.Planes)
		assert.Equal(t, registry.DataPlaneInUseConfigRoot, feat.InUseKind)
	})
}
