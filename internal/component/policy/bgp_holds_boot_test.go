//go:build ze_bgp && ze_vpp

// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Related: wireguard_holds_boot_test.go -- narrow BootHoldRoots preserving VPP pruning
// Related: address_holds_boot_test.go -- policy HoldsBoot registration

package policy_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // The daemon's compiled-in registrations.
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
)

// VALIDATES: policy keeps HoldsBoot: true covering policy/statement and
// policy/prefix-list; bgp holds boot narrowly on bgp/blackhole via
// BootHoldRoots without setting HoldsBoot on broad bgp; VPP startup still
// prunes kernel-only bgp/.../connection/ttl leaves; and a bad member in
// bgp/peer[*] or bgp/group[*]/peer[*] takes its narrower service block rather
// than halting boot while an unscoped global bgp failure still refuses start.
// PREVENTS: setting HoldsBoot on bgp and breaking VPP startup pruning of
// connection/ttl, dropping global bgp/blackhole silently at boot, or halting
// startup over a single misconfigured BGP peer.
func TestBGPGlobalBlackholeBootHoldPreservesVPPTTLPruning(t *testing.T) {
	policyReg := registry.LookupWithoutYANG(policy.PluginName)
	require.NotNil(t, policyReg)
	require.True(t, policyReg.HoldsBoot, "policy registration must hold boot for statement and prefix-list")
	require.Contains(t, policyReg.ConfigRoots, policy.RootName)

	_, _, matched := config.MatchServiceBlock("policy/statement[s1]/rule[r1]/when/prefix")
	require.False(t, matched, "policy/statement must hold boot rather than register a service block")
	_, _, matched = config.MatchServiceBlock("policy/prefix-list[pl1]/entry[10]/prefix")
	require.False(t, matched, "policy/prefix-list must hold boot rather than register a service block")

	bgpReg := registry.LookupWithoutYANG("bgp")
	require.NotNil(t, bgpReg)
	require.False(t, bgpReg.HoldsBoot, "broad bgp registration must not set HoldsBoot")
	require.Contains(t, bgpReg.BootHoldRoots, "bgp/blackhole")
	require.Contains(t, bgpReg.ConfigReads, policy.RootName)

	_, _, matched = config.MatchServiceBlock("bgp/blackhole/prefixes")
	require.False(t, matched, "global bgp/blackhole must hold boot rather than register a service block")

	regs := registry.AllWithoutYANG()
	covered := map[string][]string{
		"synthetic": {
			"policy/statement[*]/rule[*]/when/prefix",
			"policy/statement[*]/rule[*]/when/next-hop",
			"policy/prefix-list[*]/entry[*]/prefix",
			"bgp/blackhole/prefixes",
			"bgp/peer[*]/blackhole/prefixes",
			"bgp/group[*]/blackhole/prefixes",
			"bgp/group[*]/peer[*]/blackhole/prefixes",
			"bgp/group[*]/connection/remote/range",
		},
	}
	require.Empty(t, missingAddressBlocks(regs, covered),
		"every BGP and policy address-member leaf must be covered by a service block or boot hold")

	// VPP startup must still prune kernel-only bgp/.../connection/ttl leaves
	// across peer, group, and grouped peer levels even with bgp/blackhole
	// configured and protected by BootHoldRoots.
	const vppBGP = `interface {
		backend vpp;
	}
	firewall {
		backend vpp;
	}
	bgp {
		router-id 192.0.2.1;
		session {
			asn {
				local 65001;
			}
		}
		blackhole {
			prefixes [ 198.51.100.0/24 ];
		}
		peer p1 {
			connection {
				remote {
					ip 192.0.2.2;
				}
				ttl {
					min 255;
				}
			}
		}
		group g1 {
			connection {
				ttl {
					set 255;
				}
			}
			peer p2 {
				connection {
					remote {
						ip 192.0.2.3;
					}
					ttl {
						max 1;
					}
				}
			}
		}
	}`
	vppPath := filepath.Join(t.TempDir(), "vpp-bgp-ttl.conf")
	vppRes, err := config.ReadConfigForStart(vppBGP, vppPath, nil)
	require.NoError(t, err, "BootHoldRoots on bgp/blackhole must not block VPP pruning of bgp/.../connection/ttl")
	require.NotEmpty(t, vppRes.ExcludedDataPlane)

	bgpRoot := vppRes.Tree.GetContainer("bgp")
	require.NotNil(t, bgpRoot)
	require.NotNil(t, bgpRoot.GetContainer("blackhole"), "global bgp/blackhole must survive VPP TTL pruning")

	p1 := bgpRoot.GetList("peer")["p1"]
	require.NotNil(t, p1)
	require.Nil(t, p1.GetContainer("connection").GetContainer("ttl"), "p1 connection/ttl must be pruned on VPP")

	g1 := bgpRoot.GetList("group")["g1"]
	require.NotNil(t, g1)
	require.Nil(t, g1.GetContainer("connection").GetContainer("ttl"), "g1 connection/ttl must be pruned on VPP")

	p2 := g1.GetList("peer")["p2"]
	require.NotNil(t, p2)
	require.Nil(t, p2.GetContainer("connection").GetContainer("ttl"), "g1/p2 connection/ttl must be pruned on VPP")

	// A bad member in bgp/peer[*] or bgp/group[*]/peer[*] takes its narrower
	// service block rather than halting boot, while healthy siblings and the
	// enclosing group survive.
	const scopedPeers = `bgp {
		router-id 192.0.2.1;
		session {
			asn {
				local 65001;
			}
		}
		peer good {
			connection {
				remote {
					ip 192.0.2.2;
				}
			}
		}
		peer bad {
			connection {
				remote {
					ip 192.0.2.3;
				}
				bfd {
					profile missing-bfd;
				}
			}
		}
		group edge {
			peer p-v6-bad {
				connection {
					remote {
						ip 2001:db8::1;
					}
					bfd {
						profile missing-nested-bfd;
					}
				}
			}
			peer p-v6-ok {
				connection {
					remote {
						ip 2001:db8::2;
					}
				}
			}
		}
	}`
	peersPath := filepath.Join(t.TempDir(), "bgp-scoped-peers.conf")
	_, strictErr := config.ReadConfig(scopedPeers, peersPath, nil)
	require.Error(t, strictErr, "strict ReadConfig must refuse invalid peer references")

	peerRes, err := config.ReadConfigForStart(scopedPeers, peersPath, nil)
	require.NoError(t, err, "bad peer and grouped peer must be excluded rather than halting boot")
	require.Len(t, peerRes.ExcludedBlocks, 2)

	excludedPaths := []string{peerRes.ExcludedBlocks[0].Path, peerRes.ExcludedBlocks[1].Path}
	require.Contains(t, excludedPaths, "bgp/peer[bad]")
	require.Contains(t, excludedPaths, "bgp/group[edge]/peer[p-v6-bad]")

	bgpScoped := peerRes.Tree.GetContainer("bgp")
	require.NotNil(t, bgpScoped)
	require.NotNil(t, bgpScoped.GetList("peer")["good"], "healthy top-level peer must survive")
	require.Nil(t, bgpScoped.GetList("peer")["bad"], "failing top-level peer must be excluded")

	edge := bgpScoped.GetList("group")["edge"]
	require.NotNil(t, edge, "enclosing group must survive when only one nested peer fails")
	require.Nil(t, edge.GetList("peer")["p-v6-bad"], "failing nested peer must be excluded")
	require.NotNil(t, edge.GetList("peer")["p-v6-ok"], "healthy sibling nested peer must survive")

	// A global unscoped BGP reference failure outside peer/group blocks still
	// halts startup.
	const globalBadBGP = `bgp {
		router-id 192.0.2.1;
		session {
			asn {
				local 65001;
			}
		}
		filter {
			import {
				filters [ missing-global-filter ];
				final accept;
			}
		}
	}`
	globalPath := filepath.Join(t.TempDir(), "bgp-global-bad.conf")
	_, globalStartErr := config.ReadConfigForStart(globalBadBGP, globalPath, nil)
	require.Error(t, globalStartErr, "unscoped global BGP failure must halt startup")
	require.ErrorContains(t, globalStartErr, "missing-global-filter")
}
