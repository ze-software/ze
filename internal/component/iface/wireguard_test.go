package iface

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// Fixed test keys. Using hardcoded base64 keeps tests deterministic and
// readable. These are not real secrets -- do NOT use in production config.
const (
	// 32 bytes of 0x01, base64-encoded.
	testPrivKeyB64 = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	// 32 bytes of 0x02.
	testPubKey1B64 = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI="
	// 32 bytes of 0x03.
	testPubKey2B64 = "AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM="
	// 32 bytes of 0x04.
	testPSKB64 = "BAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQ="
)

// TestParseWireguardMinimal verifies the happy path for a wireguard entry
// with one peer, matching AC-1 expectations.
//
// VALIDATES: AC-1 — config with wireguard wg0 + private-key + one peer
// with public-key, endpoint, allowed-ips parses into a valid wireguardEntry.
// PREVENTS: Silent field drop when parser adds new leaves.
func TestParseWireguardMinimal(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"listen-port": "51820",
		"fwmark":      "0",
		"peer": map[string]any{
			"site2": map[string]any{
				"public-key": testPubKey1B64,
				"endpoint": map[string]any{
					"ip":   "198.51.100.2",
					"port": "51820",
				},
				"allowed-ips": []any{"10.0.0.2/32", "192.168.10.0/24"},
			},
		},
	}

	entry, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	assert.False(t, entry.Spec.SourceAddress.IsValid(), "no source-address is configured")

	assert.Equal(t, "wg0", entry.Spec.Name)
	assert.True(t, entry.Spec.ListenPortSet)
	assert.Equal(t, uint16(51820), entry.Spec.ListenPort)
	assert.Equal(t, uint32(0), entry.Spec.FirewallMark)

	// Private key round-trip: base64 in → same base64 out via String()
	assert.Equal(t, testPrivKeyB64, entry.Spec.PrivateKey.String())

	require.Len(t, entry.Spec.Peers, 1)
	peer := entry.Spec.Peers[0]
	assert.Equal(t, "site2", peer.Name)
	assert.Equal(t, testPubKey1B64, peer.PublicKey.String())
	assert.Equal(t, "198.51.100.2", peer.EndpointIP)
	assert.Equal(t, uint16(51820), peer.EndpointPort)
	assert.ElementsMatch(t, []string{"10.0.0.2/32", "192.168.10.0/24"}, peer.AllowedIPs)
	assert.False(t, peer.HasPresharedKey)
	assert.False(t, peer.Disable)
}

// TestParseWireguardSourceAddress covers the source-address leaf.
//
// VALIDATES: the address reaches the spec, and a changed one is a changed spec.
// PREVENTS: a commit that changes only the source address and applies nothing.
func TestParseWireguardSourceAddress(t *testing.T) {
	m := map[string]any{"private-key": testPrivKeyB64, "source-address": "2001:db8::1"}
	entry, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	assert.Equal(t, "2001:db8::1", entry.Spec.SourceAddress.String())

	m["source-address"] = "2001:db8::2"
	moved, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	assert.False(t, wireguardSpecEqual(entry.Spec, moved.Spec))

	m["source-address"] = "not-an-address"
	_, err = parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.ErrorContains(t, err, "source-address")
}

// TestParseWireguardTwoPeers verifies that a wireguard block with two peers
// parses into two WireguardPeerSpec entries.
//
// VALIDATES: Peer list cardinality and per-peer field isolation.
// PREVENTS: Peer fields bleeding between list entries.
func TestParseWireguardTwoPeers(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"a": map[string]any{
				"public-key":  testPubKey1B64,
				"allowed-ips": []any{"10.0.0.1/32"},
			},
			"b": map[string]any{
				"public-key":  testPubKey2B64,
				"allowed-ips": []any{"10.0.0.2/32"},
			},
		},
	}

	entry, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	require.Len(t, entry.Spec.Peers, 2)

	// Peers come out in map iteration order (non-deterministic) -- verify by name.
	byName := map[string]WireguardPeerSpec{}
	for _, p := range entry.Spec.Peers {
		byName[p.Name] = p
	}
	require.Contains(t, byName, "a")
	require.Contains(t, byName, "b")
	assert.Equal(t, testPubKey1B64, byName["a"].PublicKey.String())
	assert.Equal(t, testPubKey2B64, byName["b"].PublicKey.String())
	assert.Equal(t, []string{"10.0.0.1/32"}, byName["a"].AllowedIPs)
	assert.Equal(t, []string{"10.0.0.2/32"}, byName["b"].AllowedIPs)
}

// TestParseWireguardMissingPrivateKey verifies AC-7: a wireguard entry
// without a private-key leaf is rejected at parse time with a clear error.
//
// VALIDATES: AC-7 — reload rejected when private-key leaf is absent.
// PREVENTS: silently creating a wireguard interface with no private key
// (wgctrl would reject at ConfigureDevice time, but the earlier error is
// friendlier and keeps the parser layer authoritative).
func TestParseWireguardMissingPrivateKey(t *testing.T) {
	m := map[string]any{
		"listen-port": "51820",
		"peer": map[string]any{
			"site2": map[string]any{"public-key": testPubKey1B64},
		},
	}

	_, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "private-key is required")
}

// TestParseWireguardInvalidKeyLength verifies AC-6: a wireguard entry with
// a private-key whose decoded length is not 32 bytes is rejected.
//
// VALIDATES: AC-6 — decoded key must be exactly 32 bytes.
// PREVENTS: wgctrl panics or silent truncation if a short key reaches it.
func TestParseWireguardInvalidKeyLength(t *testing.T) {
	// Base64 of 16 bytes of 0x01 — decodes to 16 bytes, not 32.
	shortKey := "AQEBAQEBAQEBAQEBAQEBAQ=="

	m := map[string]any{
		"private-key": shortKey,
		"peer": map[string]any{
			"site2": map[string]any{"public-key": testPubKey1B64},
		},
	}

	_, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "private-key:")
	// wgtypes error says "incorrect key size"
	assert.Contains(t, err.Error(), "key size")
}

// TestParseWireguardBadPublicKey verifies AC-8: a peer public-key that is
// not valid base64 (or decodes to wrong length) is rejected.
//
// VALIDATES: AC-8 — peer public-key must be a valid 44-char base64 string
// decoding to 32 bytes.
// PREVENTS: peer entries entering the reconcile loop with a malformed key.
func TestParseWireguardBadPublicKey(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"site2": map[string]any{"public-key": "not-base-64-at-all!!!"},
		},
	}

	_, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "site2")
	assert.Contains(t, err.Error(), "public-key")
}

// TestParseWireguardPersistentKeepalive verifies AC-13: the
// persistent-keepalive numeric leaf round-trips through the parser.
//
// VALIDATES: AC-13 — persistent-keepalive parses as uint16 seconds.
// PREVENTS: silently dropping the keepalive value on parse.
func TestParseWireguardPersistentKeepalive(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"site2": map[string]any{
				"public-key":           testPubKey1B64,
				"persistent-keepalive": "25",
			},
		},
	}

	entry, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	require.Len(t, entry.Spec.Peers, 1)
	assert.Equal(t, uint16(25), entry.Spec.Peers[0].PersistentKeepalive)
}

// TestParseWireguardPresharedKey verifies that an optional preshared-key is
// parsed into WireguardPeerSpec.PresharedKey and HasPresharedKey is set.
//
// VALIDATES: optional preshared key leaf is honored.
// PREVENTS: silently dropping PSK which would leave the peer without the
// extra symmetric handshake layer the operator configured.
func TestParseWireguardPresharedKey(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"site2": map[string]any{
				"public-key":    testPubKey1B64,
				"preshared-key": testPSKB64,
			},
		},
	}

	entry, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	require.Len(t, entry.Spec.Peers, 1)
	peer := entry.Spec.Peers[0]
	assert.True(t, peer.HasPresharedKey)
	assert.Equal(t, testPSKB64, peer.PresharedKey.String())
}

// TestParseWireguardDisableLeaf verifies the disable leaf on both the
// wireguard list entry and the nested peer list.
//
// VALIDATES: AC-16 and AC-17 — disable at either level round-trips.
// PREVENTS: disabled peers silently reaching the reconcile loop.
func TestParseWireguardDisableLeaf(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"disable":     "true",
		"peer": map[string]any{
			"site2": map[string]any{
				"public-key": testPubKey1B64,
				"disable":    "true",
			},
		},
	}

	entry, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	assert.True(t, entry.Disable)
	require.Len(t, entry.Spec.Peers, 1)
	assert.True(t, entry.Spec.Peers[0].Disable)
}

// TestParseWireguardKeyRoundTripThroughParseKey verifies that a key string
// produced by wgtypes.GenerateKey().String() round-trips through the parser
// without mutation. This is a belt-and-suspenders check that the parser
// does not re-encode or normalize key bytes.
//
// VALIDATES: parser is a pure passthrough for key material.
// PREVENTS: subtle base64 normalization bugs.
func TestParseWireguardKeyRoundTripThroughParseKey(t *testing.T) {
	// Generate a fresh key pair to avoid any coincidence with the
	// hardcoded test constants above.
	k, err := wgtypes.GenerateKey()
	require.NoError(t, err)
	encoded := k.String()
	require.True(t, strings.HasSuffix(encoded, "="), "base64 wg key should end with =")

	m := map[string]any{
		"private-key": encoded,
		"peer": map[string]any{
			"site2": map[string]any{"public-key": testPubKey1B64},
		},
	}

	entry, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	assert.Equal(t, encoded, entry.Spec.PrivateKey.String())
	assert.Equal(t, k, entry.Spec.PrivateKey)
}

// TestParseWireguardEndpointIPWithoutPort verifies that an endpoint with
// ip but no port is rejected.
//
// VALIDATES: endpoint requires both ip and port together.
// PREVENTS: creating a peer with UDP port 0.
func TestParseWireguardEndpointIPWithoutPort(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"site2": map[string]any{
				"public-key": testPubKey1B64,
				"endpoint": map[string]any{
					"ip": "203.0.113.1",
				},
			},
		},
	}
	_, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "endpoint has ip but no port")
}

// TestParseWireguardEndpointPortWithoutIP verifies that an endpoint with
// port but no ip is rejected.
//
// VALIDATES: endpoint requires both ip and port together.
// PREVENTS: silently discarding a port-only endpoint.
func TestParseWireguardEndpointPortWithoutIP(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"site2": map[string]any{
				"public-key": testPubKey1B64,
				"endpoint": map[string]any{
					"port": "51820",
				},
			},
		},
	}
	_, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "endpoint has port but no ip")
}

// TestParseWireguardDuplicatePublicKey verifies that two peers with the
// same public key are rejected.
//
// VALIDATES: duplicate public-key detection.
// PREVENTS: undefined kernel behavior with duplicate peer keys.
func TestParseWireguardDuplicatePublicKey(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"site1": map[string]any{"public-key": testPubKey1B64},
			"site2": map[string]any{"public-key": testPubKey1B64},
		},
	}
	_, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate public-key")
}

// TestParseWireguardMACIgnored verifies that a hand-injected mac/address
// at the wireguard list level is cleared by the parser (defense-in-depth).
//
// VALIDATES: wireguard uses interface-common, not interface-l2.
// PREVENTS: SetMACAddress on a wireguard device.
func TestParseWireguardMACIgnored(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"mac":         map[string]any{"address": "aa:bb:cc:dd:ee:ff"},
		"peer": map[string]any{
			"site1": map[string]any{"public-key": testPubKey1B64},
		},
	}
	entry, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.NoError(t, err)
	assert.Empty(t, entry.MACAddress,
		"wireguard must not carry mac/address (cleared by parser)")
}

// VALIDATES: AC-12 — WireGuard allowed-ips expands @group members across both
// families, ignores empty standby groups beside literals, converts bare host
// addresses to /32 or /128, preserves distinct more-specific prefixes, and
// resolves through parseResolvedIfaceSections while parseIfaceSections keeps
// @group references unresolved for operation decomposition.
// PREVENTS: dropping IPv6 prefixes from a group, failing on a standby group
// beside a literal, collapsing distinct more-specific prefixes, or breaking
// interface operation decomposition when policy is absent.
func TestWireguardAllowedIPsGroup(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"branch": map[string]any{
				"cidr": []any{"10.1.0.0/24", "2001:db8:1::/48"},
			},
			"standby": map[string]any{},
		},
	})

	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"p1": map[string]any{
				"public-key":  testPubKey1B64,
				"allowed-ips": []any{"@branch", "10.9.0.0/24", "10.0.0.1", "10.0.0.0/8", "10.1.0.0/16", "10.9.0.0/24"},
			},
			"p2": map[string]any{
				"public-key":  testPubKey2B64,
				"allowed-ips": []any{"@standby", "10.20.0.0/24"},
			},
		},
	}

	entry, err := parseWireguardEntry("wg0", m, groups)
	require.NoError(t, err)
	require.Len(t, entry.Spec.Peers, 2)

	assert.Equal(t, "p1", entry.Spec.Peers[0].Name)
	assert.Equal(t, []string{
		"10.1.0.0/24",
		"10.9.0.0/24",
		"10.0.0.1/32",
		"10.0.0.0/8",
		"10.1.0.0/16",
		"2001:db8:1::/48",
	}, entry.Spec.Peers[0].AllowedIPs)

	assert.Equal(t, "p2", entry.Spec.Peers[1].Name)
	assert.Equal(t, []string{"10.20.0.0/24"}, entry.Spec.Peers[1].AllowedIPs)

	const ifaceJSON = `{
		"interface": {
			"wireguard": {
				"wg0": {
					"private-key": "` + testPrivKeyB64 + `",
					"peer": {
						"p1": {
							"public-key": "` + testPubKey1B64 + `",
							"allowed-ips": ["@branch", "10.9.0.0/24"]
						},
						"p2": {
							"public-key": "` + testPubKey2B64 + `",
							"allowed-ips": ["@standby", "10.20.0.0/24"]
						}
					}
				}
			}
		}
	}`
	const policyJSON = `{
		"policy": {
			"address-group": {
				"branch": { "cidr": ["10.1.0.0/24", "2001:db8:1::/48"] },
				"standby": {}
			}
		}
	}`

	resolved, err := parseResolvedIfaceSections([]sdk.ConfigSection{
		{Root: configRootInterface, Data: ifaceJSON},
		{Root: configRootPolicy, Data: policyJSON},
	})
	require.NoError(t, err)
	require.Len(t, resolved.Wireguard, 1)
	require.Len(t, resolved.Wireguard[0].Spec.Peers, 2)
	assert.Equal(t, []string{"10.1.0.0/24", "10.9.0.0/24", "2001:db8:1::/48"}, resolved.Wireguard[0].Spec.Peers[0].AllowedIPs)
	assert.Equal(t, []string{"10.20.0.0/24"}, resolved.Wireguard[0].Spec.Peers[1].AllowedIPs)

	// Missing policy section fails closed on @group in parseResolvedIfaceSections.
	_, err = parseResolvedIfaceSections([]sdk.ConfigSection{
		{Root: configRootInterface, Data: ifaceJSON},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "policy")

	// Unresolved parseIfaceSections (operation decomposition) accepts interface alone.
	unresolved, err := parseIfaceSections([]sdk.ConfigSection{
		{Root: configRootInterface, Data: ifaceJSON},
	})
	require.NoError(t, err)
	require.Len(t, unresolved.Wireguard, 1)
	assert.Equal(t, "wg0", unresolved.Wireguard[0].Name)
}

// VALIDATES: AC-21 — literal [ none ], @quarantine (cidr [ none ]), and
// @empty-comp (cidr [ 0.0.0.0/0 ]; invert yes;) clear a peer's AllowedIPs to
// empty and compare unequal to prior non-empty prefixes in wireguardPeerEqual
// and wireguardAllowedIPsHeld.
// PREVENTS: failing on valid clearing forms or leaving stale allowed IPs on a
// peer after replacing its group with nobody or an empty complement.
func TestWireguardAllowedIPsEmptyComplement(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"quarantine": map[string]any{
				"cidr": []any{"none"},
			},
			"empty-comp": map[string]any{
				"cidr":   []any{"0.0.0.0/0"},
				"invert": "yes",
			},
		},
	})

	priorPeer := WireguardPeerSpec{
		Name:       "p1",
		PublicKey:  wireguardTestKey(2),
		AllowedIPs: []string{"10.1.0.0/24", "2001:db8:1::/48"},
	}

	cases := []struct {
		name    string
		members []any
	}{
		{name: "literal none", members: []any{"none"}},
		{name: "quarantine group holding none", members: []any{"@quarantine"}},
		{name: "empty complement group", members: []any{"@empty-comp"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := map[string]any{
				"private-key": testPrivKeyB64,
				"peer": map[string]any{
					"p1": map[string]any{
						"public-key":  testPubKey1B64,
						"allowed-ips": tc.members,
					},
					"p2": map[string]any{
						"public-key":  testPubKey2B64,
						"allowed-ips": []any{"10.20.0.0/24"},
					},
				},
			}
			entry, err := parseWireguardEntry("wg0", m, groups)
			require.NoError(t, err)
			require.Len(t, entry.Spec.Peers, 2)

			p1 := entry.Spec.Peers[0]
			assert.Empty(t, p1.AllowedIPs, "clearing form must produce empty AllowedIPs")
			assert.Equal(t, []string{"10.20.0.0/24"}, entry.Spec.Peers[1].AllowedIPs, "sibling peer keeps its prefixes")

			assert.False(t, wireguardPeerEqual(priorPeer, p1), "empty AllowedIPs must differ from prior non-empty peer")
			assert.False(t, wireguardAllowedIPsHeld(priorPeer.AllowedIPs, p1.AllowedIPs), "held non-empty prefixes must trigger kernel write")
			assert.True(t, wireguardAllowedIPsHeld(nil, p1.AllowedIPs), "empty held state matches cleared AllowedIPs")
		})
	}
}

// VALIDATES: AC-13 — two peers on the same WireGuard interface resolving to
// the same canonical prefix (literal + @branch) are refused with an operator
// error naming both peers, the interface, the prefix, and a removal fix; the
// same prefix on two different interfaces (wg0 vs wg1) and a more-specific
// prefix on a second peer stay allowed.
// PREVENTS: silent kernel cryptokey-routing theft between peers on one
// interface or false refusals across interfaces or distinct prefix lengths.
func TestWireguardPrefixOnTwoPeersRefused(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"branch": map[string]any{
				"cidr": []any{"10.1.0.0/24", "2001:db8:1::/48"},
			},
		},
	})

	conflict := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"p1": map[string]any{
				"public-key":  testPubKey1B64,
				"allowed-ips": []any{"10.1.0.0/24"},
			},
			"p2": map[string]any{
				"public-key":  testPubKey2B64,
				"allowed-ips": []any{"@branch"},
			},
		},
	}

	_, err := parseWireguardEntry("wg0", conflict, groups)
	require.Error(t, err)
	opErr, isOp := errors.AsType[*opererr.Error](err)
	require.True(t, isOp, "duplicate prefix refusal must be an operator error")
	assert.Contains(t, opErr.Error(), "wg0")
	assert.Contains(t, opErr.Error(), "p1")
	assert.Contains(t, opErr.Error(), "p2")
	assert.Contains(t, opErr.Error(), "10.1.0.0/24")
	assert.Contains(t, opErr.Fix(), "delete interface wireguard wg0 peer p2 allowed-ips @branch")
	assert.Contains(t, opErr.Fix(), "delete policy address-group branch cidr 10.1.0.0/24")

	// Distinct more-specific prefix on a second peer of the same interface stays allowed.
	moreSpecific := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"p1": map[string]any{
				"public-key":  testPubKey1B64,
				"allowed-ips": []any{"10.1.0.0/24"},
			},
			"p2": map[string]any{
				"public-key":  testPubKey2B64,
				"allowed-ips": []any{"10.1.0.0/25"},
			},
		},
	}
	entry, err := parseWireguardEntry("wg0", moreSpecific, groups)
	require.NoError(t, err)
	require.Len(t, entry.Spec.Peers, 2)

	// Same prefix on peers of different interfaces (wg0 vs wg1) stays allowed.
	const twoIfacesJSON = `{
		"interface": {
			"wireguard": {
				"wg0": {
					"private-key": "` + testPrivKeyB64 + `",
					"peer": {
						"p1": {
							"public-key": "` + testPubKey1B64 + `",
							"allowed-ips": ["10.1.0.0/24"]
						}
					}
				},
				"wg1": {
					"private-key": "` + testPrivKeyB64 + `",
					"peer": {
						"p2": {
							"public-key": "` + testPubKey2B64 + `",
							"allowed-ips": ["@branch"]
						}
					}
				}
			}
		}
	}`
	const policyJSON = `{
		"policy": {
			"address-group": {
				"branch": { "cidr": ["10.1.0.0/24"] }
			}
		}
	}`
	cfg, err := parseResolvedIfaceSections([]sdk.ConfigSection{
		{Root: configRootInterface, Data: twoIfacesJSON},
		{Root: configRootPolicy, Data: policyJSON},
	})
	require.NoError(t, err)
	require.Len(t, cfg.Wireguard, 2)
}

// VALIDATES: AC-13 — a WireGuard peer allowed-ips prefix with host bits set
// (10.0.0.1/24) is refused with an operator error whose fix names
// set interface wireguard wg0 peer p1 allowed-ips 10.0.0.0/24.
// PREVENTS: silently accepting non-canonical prefixes with host bits set.
func TestWireguardAllowedIPsHostBits(t *testing.T) {
	m := map[string]any{
		"private-key": testPrivKeyB64,
		"peer": map[string]any{
			"p1": map[string]any{
				"public-key":  testPubKey1B64,
				"allowed-ips": []any{"10.0.0.1/24"},
			},
		},
	}

	_, err := parseWireguardEntry("wg0", m, policygroup.Lookup{})
	require.Error(t, err)
	opErr, isOp := errors.AsType[*opererr.Error](err)
	require.True(t, isOp, "host-bits refusal must be an operator error")
	assert.Contains(t, opErr.Error(), "has host bits set")
	assert.Contains(t, opErr.Fix(), "set interface wireguard wg0 peer p1 allowed-ips 10.0.0.0/24")
}
