// Design: docs/architecture/config/yang-config-design.md -- shared BGP YANG groupings and network-instance augments.
// Related: ze-bgp-conf.yang -- grouping bgp-instance-config and /network-instance:network/network-instance:instance augment.

package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/test/yangsource"

	// Blank imports register ze-bgp-conf's dependencies, all 21 augmenting BGP
	// sub-plugin YANG modules (14 purely per-VRF, 3 split, 4 router-global), and
	// ze-plugin-conf so tests exercise the full linked YANG schema.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/adj_rib_in/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/bmp/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/epe/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_irr/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/gr/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/healthcheck/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/hostname/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/llnh/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/ls_export/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/evpn/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/flowspec/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mup/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mvpn/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/srpolicy/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpls/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/role/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rpki/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rs/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/softver/yang"
	_ "github.com/ze-software/ze/internal/component/hub/yang"
	_ "github.com/ze-software/ze/internal/component/plugin/yang"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
)

const (
	vrfRedName            = "red"
	vrfRedBGPRoot         = "network/instance/*/bgp"
	zeBGPConfModule       = "ze-bgp-conf"
	zeNetworkInstanceMod  = "ze-network-instance-conf"
	zePluginConfModule    = "ze-plugin-conf"
	bgpInstanceGrouping   = "bgp-instance-config"
	networkInstanceRefSrc = "network-instance"
)

// TestNetworkInstanceBGPYANGGroupingWiring verifies the one-way YANG grouping
// wiring between ze-bgp-conf, ze-network-instance-conf, ze-plugin-conf, and
// config.DeclaredRootEntries.
//
// VALIDATES: spec-vrf-4e-1 Wiring Test TestNetworkInstanceBGPYANGGroupingWiring --
// ze-bgp-conf extracts grouping bgp-instance-config, imports ze-network-instance-conf
// one-way, augments /network-instance:network/network-instance:instance with container
// bgp, expands through config.DeclaredRootEntries for network/instance/*/bgp, and
// ze-plugin-conf declares bus/endpoint/network-instance with reference network-instance.
// PREVENTS: Duplicated BGP YANG trees, reverse imports breaking ze_bgp compile-out,
// or disconnected /network/instance/*/bgp and bus/endpoint/network-instance schemas.
func TestNetworkInstanceBGPYANGGroupingWiring(t *testing.T) {
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)

	bgpMod := yangsource.Module(t, resolved, zeBGPConfModule)
	require.NotNil(t, bgpMod, "ze-bgp-conf module must be loaded")

	var hasGrouping bool
	for _, g := range bgpMod.Grouping {
		if g.Name == bgpInstanceGrouping {
			hasGrouping = true
			break
		}
	}
	assert.True(t, hasGrouping, "ze-bgp-conf must declare grouping %s", bgpInstanceGrouping)

	var bgpImportsNI bool
	for _, imp := range bgpMod.Import {
		if imp.Name == zeNetworkInstanceMod {
			bgpImportsNI = true
			break
		}
	}
	assert.True(t, bgpImportsNI, "ze-bgp-conf must import %s", zeNetworkInstanceMod)

	// Compile-out invariant: ze-network-instance-conf must never import ze-bgp-conf.
	niMod := yangsource.Module(t, resolved, zeNetworkInstanceMod)
	require.NotNil(t, niMod, "ze-network-instance-conf module must be loaded")
	for _, imp := range niMod.Import {
		assert.NotEqual(t, zeBGPConfModule, imp.Name,
			"ze-network-instance-conf must not import ze-bgp-conf (breaks ze_bgp compile-out)")
	}

	// Verify bus > endpoint > network-instance carries ze:reference "network-instance".
	pluginRoot := resolved.ModuleRoot(zePluginConfModule)
	require.True(t, pluginRoot.Valid(), "ze-plugin-conf root must resolve")
	niLeaf := pluginRoot.Child("bus").Child("endpoint").Child("network-instance")
	require.True(t, niLeaf.Valid(), "bus/endpoint/network-instance leaf must exist")
	assert.Contains(t, yang.ReferenceSources(niLeaf.Node()), networkInstanceRefSrc,
		"bus/endpoint/network-instance must carry ze:reference %q", networkInstanceRefSrc)

	// Verify config parsing and DeclaredRootEntries expansion for both top-level
	// bgp and network/instance/*/bgp plus bus endpoint network-instance.
	cfg := `
bgp {
	router-id 10.0.0.1;
	session { asn { local 65001; } }
	peer default-ce {
		connection { remote { ip 192.0.2.2; } }
		session { asn { remote 65100; } }
	}
}
network {
	instance red {
		table 1000;
		bgp {
			router-id 10.0.0.2;
			session { asn { local 65001; } }
			peer red-ce {
				connection { remote { ip 192.0.2.2; } }
				session { asn { remote 65100; } }
			}
		}
	}
}
bus {
	endpoint exabgp-red {
		network-instance red;
		external {
			run "/bin/true";
		}
	}
}
`
	tree, err := config.ParseTreeForValidation(cfg)
	require.NoError(t, err, "config with top-level bgp, network instance bgp, and bus endpoint network-instance must parse")

	entries, err := config.DeclaredRootEntries(nil, tree.ToPluginMap(), []string{"bgp", vrfRedBGPRoot})
	require.NoError(t, err)
	require.Len(t, entries, 2, "expected one default bgp entry and one network/instance/red/bgp entry")

	assert.Equal(t, "bgp", entries[0].Root)
	assert.Empty(t, entries[0].NetworkInstance)
	assert.True(t, entries[0].InCandidate)

	assert.Equal(t, vrfRedBGPRoot, entries[1].Root)
	assert.Equal(t, "network/instance/red/bgp", entries[1].Path)
	assert.Equal(t, vrfRedName, entries[1].NetworkInstance)
	assert.Equal(t, uint32(1000), entries[1].Table)
	assert.True(t, entries[1].InCandidate)
}

// TestBGPYANGGroupingTopLevelAndNetworkInstance proves AC-6: top-level bgp and
// network instance red bgp both accept all 17 per-VRF/split BGP sub-plugin
// blocks via shared groupings, while router-global leaves and sub-plugin
// containers remain accepted at top-level bgp only and are refused inside
// network instance red bgp.
//
// VALIDATES: spec-vrf-4e-1 AC-6 -- all 14 purely per-VRF and 3 split (rib
// rib-settings, rpki peer policy, rs peer policy) BGP sub-plugin YANG augments
// validate cleanly under both top-level bgp and network/instance/*/bgp, while
// router-global blocks (as-notation, drain-on-shutdown, bmp, ls-export, epe,
// healthcheck, rpki RTR cache servers, route-server worker queue size, and
// read-only container rib) stay top-level only.
// PREVENTS: Missing per-VRF sub-plugin augments or accidental exposure of
// router-global collectors/servers/knobs under network/instance/*/bgp.
func TestBGPYANGGroupingTopLevelAndNetworkInstance(t *testing.T) {
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)

	// Read-only container rib (config false) must exist under top-level bgp only.
	bgpRoot := resolved.ModuleRoot(zeBGPConfModule).Child("bgp")
	require.True(t, bgpRoot.Valid(), "top-level bgp container must resolve")
	assert.True(t, bgpRoot.Child("rib").Valid(), "read-only container rib must stay on top-level bgp")

	vrfBGPRoot := resolved.ModuleRoot(zeNetworkInstanceMod).Child("network").Child("instance").Child("bgp")
	require.True(t, vrfBGPRoot.Valid(), "network/instance/bgp container must resolve")
	assert.False(t, vrfBGPRoot.Child("rib").Valid(),
		"read-only container rib must NOT be augmented onto network/instance/bgp")

	// Top-level bgp with router-global blocks + network instance red bgp with
	// all 17 per-VRF/split sub-plugin blocks must parse and validate cleanly.
	validCfg := `
bgp {
	as-notation asdot;
	drain-on-shutdown 30;
	router-id 10.0.0.1;
	session { asn { local 65001; } }

	bmp {
		sender {
			collector c1 {
				address 192.0.2.50;
				source-address auto;
			}
		}
	}
	ls-export { }
	epe {
		srgb {
			lower-bound 16000;
			upper-bound 16999;
		}
	}
	healthcheck {
		probe p1 {
			command "/bin/true";
			group hc-grp;
		}
	}
	rpki {
		cache-server 192.0.2.10 {
			source-address auto;
		}
	}
	route-server {
		worker-queue-size 2048;
	}
}

network {
	instance red {
		table 1000;
		bgp {
			router-id 10.0.0.2;
			accept-own true;
			session { asn { local 65001; } }

			pre-policy-rib {
				maximum-paths 1024;
				peer ce-red {
					family [ ipv4/unicast ];
				}
			}

			community {
				standard cust {
					value [ 65001:100 ];
				}
			}

			filter {
				ingress {
					community {
						tag [ cust ];
					}
				}
				egress {
					community {
						strip [ cust ];
					}
				}
			}

			blackhole {
				communities [ 65535:666 ];
				prefixes [ 192.0.2.0/24 ];
			}
			flowspec-redirect-check {
				enabled false;
			}
			srv6-sid-resolvability {
				ignore true;
			}

			update {
				nlri l2vpn/evpn {
					operation add;
					evpn {
						route-type mac-ip;
						rd 65001:10;
						mac 02:00:00:00:00:01;
					}
				}
				nlri ipv4/flow {
					operation add;
					flowspec {
						destination-ipv4 192.0.2.0/24;
					}
				}
				nlri ipv4/mup {
					operation add;
					mup {
						route-type mup-isd;
						prefix 192.0.2.0/24;
						rd 65001:1;
					}
				}
				nlri ipv4/mvpn {
					operation add;
					mvpn {
						route-type source-ad;
						source 192.0.2.1;
						group 232.0.0.1;
						rd 65001:2;
					}
				}
				nlri ipv4/sr-policy {
					operation add;
					sr-policy {
						distinguisher 1;
						color 100;
						endpoint 192.0.2.2;
					}
				}
				nlri l2vpn/vpls {
					operation add;
					vpls {
						rd 65001:3;
						ve-id 1;
						ve-block-offset 1;
						ve-block-size 8;
						label-base 1000;
					}
				}
			}

			group red-peers {
				session {
					asn { remote 65100; }
					irr {
						as-set AS-TEST;
						enabled true;
					}
					rs-client true;
					capability {
						graceful-restart {
							short-lived { restart-time 120; }
							long-lived {
								family ipv4/unicast { stale-time 3600; }
							}
						}
						hostname {
							host red-pe1;
							domain example.net;
						}
						link-local-nexthop enable;
						software-version {
							mode enable;
							encoding draft;
						}
					}
				}
				behavior {
					rs-fast-path true;
				}
				role {
					import provider;
					strict true;
				}
				rpki {
					action {
						invalid reject;
						not-found accept;
					}
					blackhole-exempt true;
					aspa {
						action {
							invalid reject;
							unknown accept;
						}
					}
				}
				blackhole {
					communities [ 65535:666 ];
				}
				filter {
					ingress {
						community {
							tag [ cust ];
						}
					}
				}

				peer ce-red {
					connection { remote { ip 192.0.2.2; } }
					session {
						irr { enabled false; }
						rs-client false;
						capability {
							graceful-restart {
								short-lived { restart-time 60; }
							}
							hostname { host ce-host; }
							link-local-nexthop disable;
							software-version { mode disable; }
						}
					}
					behavior {
						rs-fast-path false;
					}
					role {
						import customer;
					}
					rpki {
						action { invalid log-only; }
					}
					update {
						nlri l2vpn/evpn {
							operation add;
							evpn {
								route-type ip-prefix;
								rd 65001:11;
								prefix 198.51.100.0/24;
							}
						}
					}
				}
			}

			peer standalone-red {
				connection { remote { ip 192.0.2.3; } }
				session {
					asn { remote 65101; }
					irr { as-set AS-STANDALONE; }
					rs-client true;
					capability {
						graceful-restart {
							short-lived { restart-time 90; }
						}
						hostname { host standalone; }
						link-local-nexthop enable;
						software-version { mode enable; }
					}
				}
				behavior {
					rs-fast-path true;
				}
				role {
					import peer;
				}
				rpki {
					action { not-found log-only; }
				}
				blackhole {
					prefixes [ 198.51.100.0/24 ];
				}
				filter {
					egress {
						community { strip [ cust ]; }
					}
				}
			}
		}
	}
}
`
	_, err = config.ParseTreeForValidation(validCfg)
	require.NoError(t, err, "top-level bgp + network instance red bgp with all 17 per-VRF/split sub-plugin blocks must validate")

	// Router-global leaves and sub-plugin containers must be refused inside
	// network instance red bgp.
	refusedInVRF := []struct {
		name  string
		block string
	}{
		{
			name:  "as-notation",
			block: `as-notation asdot;`,
		},
		{
			name:  "drain-on-shutdown",
			block: `drain-on-shutdown 30;`,
		},
		{
			name: "bmp",
			block: `bmp {
				sender {
					collector c1 {
						address 192.0.2.50;
						source-address auto;
					}
				}
			}`,
		},
		{
			name:  "ls-export",
			block: `ls-export { }`,
		},
		{
			name: "epe",
			block: `epe {
				srgb {
					lower-bound 16000;
					upper-bound 16999;
				}
			}`,
		},
		{
			name: "healthcheck",
			block: `healthcheck {
				probe p1 {
					command "/bin/true";
					group hc-grp;
				}
			}`,
		},
		{
			name: "rpki-rtr-cache-servers",
			block: `rpki {
				cache-server 192.0.2.10 {
					source-address auto;
				}
			}`,
		},
		{
			name: "route-server-worker-queue",
			block: `route-server {
				worker-queue-size 2048;
			}`,
		},
	}

	for _, tc := range refusedInVRF {
		t.Run("refused-in-vrf/"+tc.name, func(t *testing.T) {
			badCfg := `
network {
	instance red {
		table 1000;
		bgp {
			router-id 10.0.0.2;
			session { asn { local 65001; } }
			` + tc.block + `
		}
	}
}
`
			_, parseErr := config.ParseTreeForValidation(badCfg)
			require.Error(t, parseErr, "router-global block %s must be refused inside network instance red bgp", tc.name)
		})
	}
}
