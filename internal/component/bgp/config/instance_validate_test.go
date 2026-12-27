// Design: docs/architecture/config/syntax.md -- VRF BGP feature admission and single-walk checks
// Related: instance_validate.go -- validateInstanceBGPBlocks
// Related: register.go -- ResolveBGPTree, ValidateBGPPeers, SummarizeBGPPeers seams

package bgpconfig

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance/yang" // Register /network/instance schema
)

func parseBGPConfigTree(t *testing.T, text string) *config.Tree {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(text)
	require.NoError(t, err)
	return tree
}

// TestBGPChecksRunForInstanceBlocks verifies that single-walk BGP checks cover
// named network instance `bgp` blocks (even when no top-level `bgp` exists):
// router-id refusal, per-block peer name uniqueness (allowing the same peer
// name in `red` and `blue`, refusing duplicates within `red`), peer-in-range
// isolation, infra ResolveBGPTree/SummarizeBGPPeers on a VRF-only router, and
// real-schema `as-notation` refusal inside a named instance.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine Phase 6 (AC-20, AC-22, AC-46, AC-50).
// PREVENTS: BGP checks silently skipping named-instance blocks or falsely
// colliding peer names across VRFs.
func TestBGPChecksRunForInstanceBlocks(t *testing.T) {
	// 1. Missing router-id in named instance bgp block is refused by name.
	missingRID := parseBGPConfigTree(t, `
network {
	instance red {
		table 1001;
		bgp {
			session { asn { local 65000; } }
		}
	}
}
`)
	err := validateInstanceBGPBlocks(missingRID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red bgp router-id: missing, and every peer needs one")
	assert.Contains(t, err.Error(), "fix: set network instance red bgp router-id <address>")

	// 2. Peer name uniqueness is enforced per BGP block: red and blue may each
	// define `peer customer` with the same neighbor IP, while two peers named
	// `customer` inside red are refused.
	twoVRFsSamePeerName := parseBGPConfigTree(t, `
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65000; } }
			peer customer {
				connection { remote { ip 192.0.2.2; } local { ip auto; } }
				session { asn { remote 65010; } }
				filter { import { final accept; } export { final accept; } }
			}
		}
	}
	instance blue {
		table 1002;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65100; } }
			peer customer {
				connection { remote { ip 192.0.2.2; } local { ip auto; } }
				session { asn { remote 65020; } }
				filter { import { final accept; } export { final accept; } }
			}
		}
	}
}
`)
	require.NoError(t, validateInstanceBGPBlocks(twoVRFsSamePeerName))
	require.NoError(t, infra.ValidateBGPPeers(twoVRFsSamePeerName))

	// VRF-only router with NO top-level bgp succeeds on infra.ResolveBGPTree
	// and infra.SummarizeBGPPeers (AC-50), summarizing both VRF peers.
	resolved, err := infra.ResolveBGPTree(twoVRFsSamePeerName)
	require.NoError(t, err)
	assert.Empty(t, resolved)

	summaries, err := infra.SummarizeBGPPeers(twoVRFsSamePeerName)
	require.NoError(t, err)
	require.Len(t, summaries.Peers, 2)
	assert.Equal(t, "blue", summaries.Peers[0].Instance)
	assert.Equal(t, "customer", summaries.Peers[0].Name)
	assert.Equal(t, "red", summaries.Peers[1].Instance)
	assert.Equal(t, "customer", summaries.Peers[1].Name)

	// Doctor peer-config check passes on valid VRF-only tree and reports
	// findings on an invalid VRF-only tree (with no top-level bgp).
	assert.Empty(t, doctorCheckBGPPeerConfig(diagnostic.DoctorCheckContext{Tree: twoVRFsSamePeerName}))
	badDiags := doctorCheckBGPPeerConfig(diagnostic.DoctorCheckContext{Tree: missingRID})
	require.NotEmpty(t, badDiags)
	assert.Contains(t, badDiags[0].Message, "network instance red bgp router-id")
	assert.Equal(t, "set network instance red bgp router-id <address>", badDiags[0].Fix)

	// Duplicate peer name within the same VRF (standalone + inside a group) is refused.
	dupWithinRed := parseBGPConfigTree(t, `
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65000; } }
			group g1 {
				peer customer {
					connection { remote { ip 192.0.2.2; } }
					session { asn { remote 65010; } }
				}
			}
			peer customer {
				connection { remote { ip 192.0.2.3; } }
				session { asn { remote 65011; } }
			}
		}
	}
}
`)
	err = validateInstanceBGPBlocks(dupWithinRed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red bgp peer customer: duplicate peer name")
	assert.Contains(t, err.Error(), "fix: delete network instance red bgp peer customer")

	// Real compiled YANG schema refuses `as-notation` inside `network instance red bgp`.
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	_, err = config.NewParser(schema).Parse(`
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			as-notation asdot;
		}
	}
}
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown field in bgp: as-notation")
	assert.Contains(t, err.Error(), "network instance red bgp as-notation: as-notation runs in the default instance only")
	assert.Contains(t, err.Error(), "fix: delete network instance red bgp as-notation")
}

// TestFamilyWithoutInstanceMarkRefused verifies AC-20 and AC-52: any family
// without SupportsNetworkInstance — both built-in (l2vpn/evpn) and a newly
// registered test family without the mark — is refused inside a named instance
// naming the full path and delete fix, with zero changes to validator code,
// while unicast and a newly registered marked family are accepted.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-20, AC-52 -- registration-driven
// family admission in named network instances.
// PREVENTS: a hardcoded family allowlist or a new non-VRF family silently
// accepted inside a named network instance.
func TestFamilyWithoutInstanceMarkRefused(t *testing.T) {
	added, err := family.RegisterFamilyBatch([]family.FamilyRegistration{
		{AFI: family.AFIIPv4, SAFI: family.SAFI(243), AFIName: "ipv4", SAFIName: "test-vrf-unmarked"},
		{AFI: family.AFIIPv6, SAFI: family.SAFI(244), AFIName: "ipv6", SAFIName: "test-vrf-marked", SupportsNetworkInstance: true},
	})
	require.NoError(t, err)
	t.Cleanup(func() { family.UnregisterFamilyBatch(added) })

	// 1. Built-in non-instance families (l2vpn/evpn and ipv4/multicast) are refused in red.
	evpnInRed := parseBGPConfigTree(t, `
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65000; } }
			peer customer-a {
				connection { remote { ip 192.0.2.2; } }
				session {
					asn { remote 65010; }
					family {
						l2vpn/evpn { }
						ipv4/multicast { }
					}
				}
			}
		}
	}
}
`)
	err = validateInstanceBGPBlocks(evpnInRed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red bgp peer customer-a session family l2vpn/evpn: l2vpn/evpn runs in the default instance only")
	assert.Contains(t, err.Error(), "fix: delete network instance red bgp peer customer-a session family l2vpn/evpn")
	assert.Contains(t, err.Error(), "network instance red bgp peer customer-a session family ipv4/multicast: ipv4/multicast runs in the default instance only")
	assert.Contains(t, err.Error(), "fix: delete network instance red bgp peer customer-a session family ipv4/multicast")

	// 2. Dynamically registered unmarked family is automatically refused in red
	// and accepted at top-level bgp.
	unmarkedInRed := parseBGPConfigTree(t, `
bgp {
	router-id 192.0.2.1;
	session { asn { local 65000; } }
	peer default-peer {
		connection { remote { ip 192.0.2.2; } }
		session {
			asn { remote 65010; }
			family { ipv4/test-vrf-unmarked { } }
		}
	}
}
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65000; } }
			peer customer-a {
				connection { remote { ip 192.0.2.2; } }
				session {
					asn { remote 65010; }
					family { ipv4/test-vrf-unmarked { } }
				}
			}
		}
	}
}
`)
	err = validateInstanceBGPBlocks(unmarkedInRed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red bgp peer customer-a session family ipv4/test-vrf-unmarked: ipv4/test-vrf-unmarked runs in the default instance only")
	assert.Contains(t, err.Error(), "fix: delete network instance red bgp peer customer-a session family ipv4/test-vrf-unmarked")

	// 3. Unicast families and the newly registered marked family are accepted in red.
	markedInRed := parseBGPConfigTree(t, `
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65000; } }
			peer customer-a {
				connection { remote { ip 192.0.2.2; } }
				session {
					asn { remote 65010; }
					family {
						ipv4/unicast { }
						ipv6/unicast { }
						ipv6/test-vrf-marked { }
					}
				}
			}
		}
	}
}
`)
	assert.NoError(t, validateInstanceBGPBlocks(markedInRed))
}

// TestPluginWithoutInstanceSupportRefused verifies AC-20 and AC-52: a newly
// registered plugin without VRF support referenced in a peer's `bus` block or
// filter chain inside a named instance is refused automatically naming the
// full path and delete fix, while a VRF-capable plugin and an external bus
// endpoint pinned to that VRF are accepted.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-20, AC-52 -- registration-driven
// plugin admission in named network instances.
// PREVENTS: a hardcoded plugin denylist or a default-only plugin silently
// wired to a VRF peer.
func TestPluginWithoutInstanceSupportRefused(t *testing.T) {
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })
	registry.Reset()

	const (
		defaultOnlyPlugin = "test-default-only-plugin"
		vrfCapablePlugin  = "test-vrf-capable-plugin"
	)
	require.NoError(t, registry.Register(registry.Registration{
		Name:        defaultOnlyPlugin,
		Description: "Synthetic default-only plugin for AC-52 test",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name:                    vrfCapablePlugin,
		Description:             "Synthetic VRF-capable plugin for AC-52 test",
		SupportsNetworkInstance: true,
		RunEngine:               func(net.Conn) int { return 0 },
		CLIHandler:              func([]string) int { return 0 },
	}))

	// 1. Default-only plugin in peer bus block AND filter chain is refused in red.
	refusedTree := parseBGPConfigTree(t, `
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65000; } }
			peer customer-a {
				connection { remote { ip 192.0.2.2; } }
				session { asn { remote 65010; } }
				bus {
					send { to [ `+defaultOnlyPlugin+` ]; }
					receive { from [ `+defaultOnlyPlugin+` ]; }
				}
				filter {
					import { filters [ `+defaultOnlyPlugin+`:check ]; final accept; }
				}
			}
		}
	}
}
`)
	err := validateInstanceBGPBlocks(refusedTree)
	require.Error(t, err)
	text := err.Error()
	assert.Contains(t, text, "network instance red bgp peer customer-a bus send to "+defaultOnlyPlugin+": "+defaultOnlyPlugin+" runs in the default instance only")
	assert.Contains(t, text, "fix: delete network instance red bgp peer customer-a bus send to "+defaultOnlyPlugin)
	assert.Contains(t, text, "network instance red bgp peer customer-a bus receive from "+defaultOnlyPlugin+": "+defaultOnlyPlugin+" runs in the default instance only")
	assert.Contains(t, text, "fix: delete network instance red bgp peer customer-a bus receive from "+defaultOnlyPlugin)
	assert.Contains(t, text, "network instance red bgp peer customer-a filter import filters "+defaultOnlyPlugin+":check: "+defaultOnlyPlugin+" runs in the default instance only")
	assert.Contains(t, text, "fix: delete network instance red bgp peer customer-a filter import filters "+defaultOnlyPlugin+":check")

	// 2. VRF-capable plugin and an external endpoint pinned to `red` are accepted.
	acceptedTree := parseBGPConfigTree(t, `
bus {
	endpoint ext-red {
		network-instance red;
		external { run "/bin/true"; }
	}
}
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65000; } }
			peer customer-a {
				connection { remote { ip 192.0.2.2; } }
				session { asn { remote 65010; } }
				bus {
					send { to [ `+vrfCapablePlugin+` ext-red ]; }
				}
				filter {
					import { filters [ `+vrfCapablePlugin+`:check ext-red:check ]; final accept; }
					export { filters [ next-hop:self ]; final accept; }
				}
			}
		}
	}
}
`)
	assert.NoError(t, validateInstanceBGPBlocks(acceptedTree))

	// 3. External endpoint pinned to `blue` is refused inside `red`.
	wrongVRFTree := parseBGPConfigTree(t, `
bus {
	endpoint ext-blue {
		network-instance blue;
		external { run "/bin/true"; }
	}
}
network {
	instance red {
		table 1001;
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65000; } }
			peer customer-a {
				connection { remote { ip 192.0.2.2; } }
				session { asn { remote 65010; } }
				bus {
					send { to [ ext-blue ]; }
				}
			}
		}
	}
}
`)
	err = validateInstanceBGPBlocks(wrongVRFTree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red bgp peer customer-a bus send to ext-blue")
	assert.Contains(t, err.Error(), "fix: delete network instance red bgp peer customer-a bus send to ext-blue")
}
