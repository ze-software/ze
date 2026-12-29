// Design: docs/architecture/config/syntax.md -- dynamic peer group range resolution and policy-only reload
// Related: resolve.go -- ResolveBGPTree, resolveDynamicGroup
// Related: loader_create.go -- CreateReactorFromTree, reloadPeersFromTree

package bgpconfig

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func parseBGPPolicyTree(t *testing.T, input string) *config.Tree {
	t.Helper()
	tree, err := config.ParseTreeForValidation(input)
	require.NoError(t, err)
	return tree
}

func TestResolveBGPTreeDynamicRangeAddressGroup(t *testing.T) {
	t.Run("resolves dual-family group, bare host, invert yes, and standby beside literal", func(t *testing.T) {
		tree := parseBGPPolicyTree(t, `
policy {
	address-group branches {
		cidr [ 10.10.0.0/16 198.51.100.7 2001:db8:1::/48 ];
	}
	address-group standby {
	}
	address-group not-reserved {
		cidr [ 10.0.0.0/8 ];
		invert yes;
	}
}
bgp {
	router-id 192.0.2.1;
	session { asn { local 65001; } }
	group dyn-branches {
		connection {
			local { ip 192.0.2.1; }
			remote {
				connect false;
				ip dynamic;
				range [ @branches @standby 10.20.0.0/16 ];
			}
		}
	}
	group dyn-complement {
		connection {
			local { ip 192.0.2.1; }
			remote {
				connect false;
				ip dynamic;
				range [ @not-reserved ];
			}
		}
	}
}
`)
		_, groups, err := buildPeerPopulations(tree)
		require.NoError(t, err)
		require.Len(t, groups, 2)

		byName := make(map[string]*reactor.DynamicGroupConfig, len(groups))
		for _, g := range groups {
			byName[g.GroupName] = g
		}
		branches := byName["dyn-branches"]
		require.NotNil(t, branches)
		assert.Equal(t, []netip.Prefix{
			netip.MustParsePrefix("10.10.0.0/16"),
			netip.MustParsePrefix("10.20.0.0/16"),
			netip.MustParsePrefix("198.51.100.7/32"),
			netip.MustParsePrefix("2001:db8:1::/48"),
		}, branches.Ranges)

		comp := byName["dyn-complement"]
		require.NotNil(t, comp)
		assert.NotEmpty(t, comp.Ranges)
		for _, p := range comp.Ranges {
			assert.False(t, p.Contains(netip.MustParseAddr("10.1.2.3")))
		}
	})

	t.Run("dormant ranges (none, nobody group, empty complement) produce zero ranges without wildcard", func(t *testing.T) {
		tree := parseBGPPolicyTree(t, `
policy {
	address-group quarantine {
		cidr [ none ];
	}
	address-group all-v4 {
		cidr [ 0.0.0.0/0 ];
		invert yes;
	}
}
bgp {
	router-id 192.0.2.1;
	session { asn { local 65001; } }
	group dyn-none {
		connection {
			local { ip 192.0.2.1; }
			remote {
				connect false;
				ip dynamic;
				range [ none ];
			}
		}
	}
	group dyn-quarantine {
		connection {
			local { ip 192.0.2.1; }
			remote {
				connect false;
				ip dynamic;
				range [ @quarantine ];
			}
		}
	}
	group dyn-empty-comp {
		connection {
			local { ip 192.0.2.1; }
			remote {
				connect false;
				ip dynamic;
				range [ @all-v4 ];
			}
		}
	}
}
`)
		_, groups, err := buildPeerPopulations(tree)
		require.NoError(t, err)
		require.Len(t, groups, 3)
		for _, g := range groups {
			assert.Empty(t, g.Ranges, "dormant group %s must admit zero addresses", g.GroupName)
		}
	})

	t.Run("refuses empty group alone, host bits, and unknown group", func(t *testing.T) {
		cases := []struct {
			name    string
			cfg     string
			wantErr string
		}{
			{
				name: "empty group alone",
				cfg: `
policy { address-group empty-grp {} }
bgp {
	router-id 192.0.2.1;
	session { asn { local 65001; } }
	group dyn {
		connection {
			local { ip 192.0.2.1; }
			remote { connect false; ip dynamic; range [ @empty-grp ]; }
		}
	}
}`,
				wantErr: "empty-grp",
			},
			{
				name: "host bits in explicit prefix",
				cfg: `
bgp {
	router-id 192.0.2.1;
	session { asn { local 65001; } }
	group dyn {
		connection {
			local { ip 192.0.2.1; }
			remote { connect false; ip dynamic; range [ 10.1.2.3/24 ]; }
		}
	}
}`,
				wantErr: "10.1.2.0/24",
			},
			{
				name: "unknown group",
				cfg: `
bgp {
	router-id 192.0.2.1;
	session { asn { local 65001; } }
	group dyn {
		connection {
			local { ip 192.0.2.1; }
			remote { connect false; ip dynamic; range [ @missing ]; }
		}
	}
}`,
				wantErr: "missing",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tree := parseBGPPolicyTree(t, tc.cfg)
				_, _, err := buildPeerPopulations(tree)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
			})
		}
	})

	t.Run("undelivered policy refuses @group in BGPRemoteRanges while raw PeersFromTree leaves group blocks alone", func(t *testing.T) {
		remote := map[string]any{
			"connect": "false",
			"ip":      "dynamic",
			"range":   []any{"@branches"},
		}
		_, err := config.BGPRemoteRanges("branches", remote, policygroup.Lookup{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "policy")

		rawBGP := map[string]any{
			"router-id": "192.0.2.1",
			"session":   map[string]any{"asn": map[string]any{"local": "65001"}},
			"group": map[string]any{
				"branches": map[string]any{
					"connection": map[string]any{
						"remote": remote,
					},
				},
			},
		}
		peers, err := reactor.PeersFromTree(rawBGP)
		require.NoError(t, err, "PeersFromTree must leave raw group blocks alone so raw-section BFD profile verify succeeds")
		assert.Empty(t, peers)
	})
}

func TestDynamicRangePolicyOnlyReloadAndRollback(t *testing.T) {
	const bgpBlock = `
bgp {
	router-id 192.0.2.1;
	session { asn { local 65001; } }
	peer edge1 {
		session { asn { remote 65002; } }
		connection {
			local { ip 192.0.2.1; }
			remote { connect false; ip 192.0.2.10; }
		}
	}
	group dyn-branches {
		connection {
			local { ip 192.0.2.1; }
			remote {
				connect false;
				ip dynamic;
				range [ @branches ];
			}
		}
	}
}
`
	v1 := parseBGPPolicyTree(t, `
policy {
	address-group branches {
		cidr [ 10.10.0.0/16 10.20.0.0/16 ];
	}
}
`+bgpBlock)
	v2 := parseBGPPolicyTree(t, `
policy {
	address-group branches {
		cidr [ 10.20.0.0/16 ];
	}
}
`+bgpBlock)
	v3Dormant := parseBGPPolicyTree(t, `
policy {
	address-group branches {
		cidr [ none ];
	}
}
`+bgpBlock)

	r, err := CreateReactorFromTree(v1, "", "", nil, nil, true)
	require.NoError(t, err)
	defer r.Stop()

	peersBefore := r.Peers()
	require.Len(t, peersBefore, 1)
	edgeBefore := peersBefore[0]
	assert.Equal(t, "edge1", edgeBefore.Settings().Name)

	// Bus participants reflect v1 ranges.
	paths, ok, _, err := resolveBGPSecondaryIPPath(v1, "10.10.0.5")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, []string{"/bgp/group/dyn-branches"}, paths)

	// Policy-only candidate v2 has identical raw bgp text; BindConfigTransaction
	// supplies the complete candidate tree so ReconcilePeersWithJournal resolves
	// the dynamic group ranges from v2's policy section.
	owner, ok := r.ReactorLifecycleAdapter().(interface {
		BindConfigTransaction(string, map[string]any) func()
	})
	require.True(t, ok)

	v2Running := v2.ToRunningMap()
	v2BGP, _ := v2Running["bgp"].(map[string]any)
	releaseV2 := owner.BindConfigTransaction("tx-policy-only-v2", v2Running)
	j := sdk.NewJournal()
	require.NoError(t, r.ReconcilePeersWithJournal(v2BGP, j))
	releaseV2()

	// Unrelated static peer is untouched (same pointer, no restart).
	peersAfterV2 := r.Peers()
	require.Len(t, peersAfterV2, 1)
	assert.Same(t, edgeBefore, peersAfterV2[0], "policy-only dynamic range edit must not restart unrelated peers")

	// Reload pipeline and bus participants reflect v2 narrowed ranges.
	treeReload := createTreeReloadFunc(aCandidate)
	_, _, groupsV2, err := treeReload(v2Running)
	require.NoError(t, err)
	require.Len(t, groupsV2, 1)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.20.0.0/16")}, groupsV2[0].Ranges)

	_, ok, _, err = resolveBGPSecondaryIPPath(v2, "10.10.0.5")
	require.Error(t, err, "removed range must no longer resolve in bus participants")
	assert.False(t, ok, "removed range must no longer resolve in bus participants")
	paths, ok, _, err = resolveBGPSecondaryIPPath(v2, "10.20.0.5")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, []string{"/bgp/group/dyn-branches"}, paths)

	// Rollback restores prior dynamic group set without restarting edge1.
	assert.Empty(t, j.Rollback())
	peersAfterRollback := r.Peers()
	require.Len(t, peersAfterRollback, 1)
	assert.Same(t, edgeBefore, peersAfterRollback[0], "rollback must not restart unrelated peers")

	// Policy-only edit to dormant `none` succeeds and produces zero ranges.
	v3Running := v3Dormant.ToRunningMap()
	v3BGP, _ := v3Running["bgp"].(map[string]any)
	releaseV3 := owner.BindConfigTransaction("tx-policy-only-v3", v3Running)
	j3 := sdk.NewJournal()
	require.NoError(t, r.ReconcilePeersWithJournal(v3BGP, j3))
	releaseV3()
	j3.Discard()

	_, _, groupsV3, err := treeReload(v3Running)
	require.NoError(t, err)
	require.Len(t, groupsV3, 1)
	assert.Empty(t, groupsV3[0].Ranges)
	_, ok, _, err = resolveBGPSecondaryIPPath(v3Dormant, "10.20.0.5")
	require.Error(t, err, "dormant group must match no bus participant")
	assert.False(t, ok, "dormant group must match no bus participant")
}
