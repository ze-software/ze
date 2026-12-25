// Design: docs/architecture/ospf/ospf-4-component-config.md -- named network-instance OSPF config parsing and validation.
// Related: instance_config.go -- parseInstanceOSPFSection and refuseInstanceDefaultOnlyFeatures.
// Related: config_transaction.go -- multi-instance parseOSPFTransactionSections.

package ospf

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

func mustMap(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := m[key].(map[string]any)
	require.Truef(t, ok, "key %q must be map[string]any, got %T", key, m[key])
	return v
}

func mustInterfaceMap(t *testing.T, section map[string]any, name string) map[string]any {
	t.Helper()
	return mustMap(t, mustMap(t, mustMap(t, section, "interfaces"), "interface"), name)
}

func wrapInstanceOSPF(t *testing.T, instance string, table uint32, ospfBody map[string]any) sdk.ConfigSection {
	t.Helper()
	return sdk.ConfigSection{
		Root:            instanceRoot,
		NetworkInstance: instance,
		Table:           table,
		Data: mustJSON(t, map[string]any{
			"network": map[string]any{
				"instance": map[string]any{
					instance: map[string]any{
						Namespace: ospfBody,
					},
				},
			},
		}),
	}
}

func wrapDefaultOSPF(t *testing.T, ospfBody map[string]any) sdk.ConfigSection {
	t.Helper()
	return sdk.ConfigSection{
		Root: Namespace,
		Data: mustJSON(t, map[string]any{Namespace: ospfBody}),
	}
}

func baseOSPFMap() map[string]any {
	return map[string]any{
		"router-id": "10.0.0.1",
		"areas": map[string]any{
			"area": map[string]any{
				"0.0.0.0": map[string]any{"area-id": "0.0.0.0"},
			},
		},
		"interfaces": map[string]any{
			"interface": map[string]any{
				"eth1": map[string]any{
					"area":    "0.0.0.0",
					"passive": "true",
				},
			},
		},
	}
}

func baseOSPFv3AFMap() map[string]any {
	return map[string]any{
		"areas": map[string]any{
			"area": map[string]any{
				"0.0.0.0": map[string]any{"area-id": "0.0.0.0"},
			},
		},
		"interfaces": map[string]any{
			"interface": map[string]any{
				"eth1": map[string]any{
					"area":    "0.0.0.0",
					"passive": "true",
				},
			},
		},
	}
}

func validTestIPsecBlock() map[string]any {
	return map[string]any{
		"spi":       "1000",
		"protocol":  "esp",
		"algorithm": "sha256",
		"key":       strings.Repeat("ab", 32),
	}
}

func validTestSRBlock() map[string]any {
	return map[string]any{
		"enabled": "true",
		"srgb": map[string]any{
			"lower-bound": "16000",
			"upper-bound": "23999",
		},
	}
}

// TestOSPFInstanceRefusesSegmentRoutingAndOpaque verifies AC-5 (P-11, AC-28):
// default-instance-only OSPF extensions are refused inside named network
// instances with exact opererr paths and delete fixes across both
// parseOSPFTransactionSections and verifyOSPFConfigSections, while base LFA,
// export filtering, per-instance key chains, BFD opt-ins, and top-level OSPF
// extensions remain accepted.
//
// VALIDATES: spec-vrf-4f AC-5 (parent AC-28, P-11) -- named instances refuse
// segment-routing (v2 and v3), fast-reroute mode ti-lfa, opaque,
// extended-prefix, extended-link, router-address, router-information,
// traffic-engineering, ldp-sync (v2 and v3), OSPFv3 ipsec, and filter import
// with full `network instance <name> ospf ...` paths and `delete ...` fixes;
// the exact same blocks remain accepted at top-level `ospf`.
// PREVENTS: named-instance OSPF configurations silently enabling MPLS/SR,
// opaque consumers, LDP sync, or OSPFv3 XFRM IPsec, or rejecting valid
// named-instance features such as base LFA, filter export, key chains, and BFD.
func TestOSPFInstanceRefusesSegmentRoutingAndOpaque(t *testing.T) {
	refusedCases := []struct {
		name     string
		mutate   func(t *testing.T, body map[string]any)
		wantPath string
	}{
		{
			name: "OSPFv2 segment-routing",
			mutate: func(_ *testing.T, body map[string]any) {
				body["segment-routing"] = validTestSRBlock()
			},
			wantPath: "network instance red ospf segment-routing",
		},
		{
			name: "OSPFv3 ipv6 segment-routing",
			mutate: func(_ *testing.T, body map[string]any) {
				af := baseOSPFv3AFMap()
				af["segment-routing"] = validTestSRBlock()
				body["address-family"] = map[string]any{"ipv6": af}
			},
			wantPath: "network instance red ospf address-family ipv6 segment-routing",
		},
		{
			name: "OSPFv3 ipv4-unicast segment-routing",
			mutate: func(_ *testing.T, body map[string]any) {
				af := baseOSPFv3AFMap()
				af["instance-id"] = "64"
				af["segment-routing"] = validTestSRBlock()
				body["address-family"] = map[string]any{"ipv4-unicast": af}
			},
			wantPath: "network instance red ospf address-family ipv4-unicast segment-routing",
		},
		{
			name: "fast-reroute mode ti-lfa",
			mutate: func(_ *testing.T, body map[string]any) {
				body["fast-reroute"] = map[string]any{
					"enabled": "true",
					"mode":    "ti-lfa",
				}
			},
			wantPath: "network instance red ospf fast-reroute mode",
		},
		{
			name: "opaque true",
			mutate: func(_ *testing.T, body map[string]any) {
				body["opaque"] = "true"
			},
			wantPath: "network instance red ospf opaque",
		},
		{
			name: "extended-prefix true",
			mutate: func(_ *testing.T, body map[string]any) {
				body["extended-prefix"] = "true"
			},
			wantPath: "network instance red ospf extended-prefix",
		},
		{
			name: "extended-link true",
			mutate: func(_ *testing.T, body map[string]any) {
				body["extended-link"] = "true"
			},
			wantPath: "network instance red ospf extended-link",
		},
		{
			name: "router-address",
			mutate: func(_ *testing.T, body map[string]any) {
				body["router-address"] = "192.0.2.1"
			},
			wantPath: "network instance red ospf router-address",
		},
		{
			name: "router-information",
			mutate: func(_ *testing.T, body map[string]any) {
				body["router-information"] = map[string]any{
					"enabled": "true",
					"scope":   []any{"area"},
				}
			},
			wantPath: "network instance red ospf router-information",
		},
		{
			name: "interface traffic-engineering",
			mutate: func(t *testing.T, body map[string]any) {
				mustInterfaceMap(t, body, "eth1")["traffic-engineering"] = map[string]any{"enabled": "true"}
			},
			wantPath: "network instance red ospf interfaces interface eth1 traffic-engineering",
		},
		{
			name: "OSPFv2 interface ldp-sync",
			mutate: func(t *testing.T, body map[string]any) {
				mustInterfaceMap(t, body, "eth1")["ldp-sync"] = map[string]any{"enabled": "true"}
			},
			wantPath: "network instance red ospf interfaces interface eth1 ldp-sync",
		},
		{
			name: "OSPFv3 interface ldp-sync",
			mutate: func(t *testing.T, body map[string]any) {
				af := baseOSPFv3AFMap()
				mustInterfaceMap(t, af, "eth1")["ldp-sync"] = map[string]any{"enabled": "true"}
				body["address-family"] = map[string]any{"ipv6": af}
			},
			wantPath: "network instance red ospf address-family ipv6 interfaces interface eth1 ldp-sync",
		},
		{
			name: "OSPFv3 interface ipsec",
			mutate: func(t *testing.T, body map[string]any) {
				af := baseOSPFv3AFMap()
				mustMap(t, mustMap(t, af, "interfaces"), "interface")["eth2"] = map[string]any{
					"area":    "0.0.0.0",
					"passive": "true",
				}
				mustInterfaceMap(t, af, "eth2")["ipsec"] = validTestIPsecBlock()
				body["address-family"] = map[string]any{"ipv6": af}
			},
			wantPath: "network instance red ospf address-family ipv6 interfaces interface eth2 ipsec",
		},
		{
			name: "filter import defense in depth",
			mutate: func(_ *testing.T, body map[string]any) {
				body["filter"] = map[string]any{
					"import": map[string]any{"final": "accept"},
				}
			},
			wantPath: "network instance red ospf filter import",
		},
	}

	for _, tc := range refusedCases {
		t.Run("refused in named instance/"+tc.name, func(t *testing.T) {
			body := baseOSPFMap()
			tc.mutate(t, body)
			sections := []sdk.ConfigSection{wrapInstanceOSPF(t, "red", 1001, body)}

			_, present, err := parseOSPFTransactionSections(sections)
			require.True(t, present)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.Truef(t, ok, "want *opererr.Error, got %T (%v)", err, err)
			assert.Truef(t, strings.HasPrefix(refusal.Problem(), tc.wantPath+": "),
				"problem %q must start with %q", refusal.Problem(), tc.wantPath+": ")
			assert.Contains(t, refusal.Problem(), "default network instance only")
			assert.Equal(t, "delete "+tc.wantPath, refusal.Fix())

			verifyErr := verifyOSPFConfigSections(sections)
			verifyRefusal, ok := errors.AsType[*opererr.Error](verifyErr)
			require.Truef(t, ok, "verifyOSPFConfigSections: want *opererr.Error, got %T (%v)", verifyErr, verifyErr)
			assert.Equal(t, refusal.Fix(), verifyRefusal.Fix())
		})
	}

	t.Run("same default-only features remain accepted at top-level ospf", func(t *testing.T) {
		body := baseOSPFMap()
		body["opaque"] = "true"
		body["extended-prefix"] = "true"
		body["extended-link"] = "true"
		body["router-address"] = "192.0.2.1"
		body["router-information"] = map[string]any{"enabled": "true", "scope": []any{"area"}}
		body["segment-routing"] = validTestSRBlock()
		body["fast-reroute"] = map[string]any{"enabled": "true", "mode": "ti-lfa"}
		eth1 := mustInterfaceMap(t, body, "eth1")
		eth1["traffic-engineering"] = map[string]any{"enabled": "true"}
		eth1["ldp-sync"] = map[string]any{"enabled": "true"}
		af := baseOSPFv3AFMap()
		mustInterfaceMap(t, af, "eth1")["ipsec"] = validTestIPsecBlock()
		body["address-family"] = map[string]any{"ipv6": af}

		sections := []sdk.ConfigSection{wrapDefaultOSPF(t, body)}
		parsed, present, err := parseOSPFTransactionSections(sections)
		require.NoError(t, err)
		assert.True(t, present)
		assert.True(t, parsed.cfg.Present())
	})

	t.Run("allowed named-instance features: base LFA, filter export, key chains, BFD", func(t *testing.T) {
		body := baseOSPFMap()
		body["fast-reroute"] = map[string]any{"enabled": "true", "mode": "lfa"}
		body["filter"] = map[string]any{
			"export": map[string]any{
				"filters": []any{"ALLOW-ALL"},
				"final":   "deny",
			},
		}
		body["key-chains"] = map[string]any{
			"red-keys": map[string]any{
				"key": map[string]any{
					"1": map[string]any{
						"algorithm": "hmac-sha-256",
						"secret":    "s3cr3t-red-key",
					},
				},
			},
		}
		eth1 := mustInterfaceMap(t, body, "eth1")
		eth1["passive"] = "false"
		eth1["authentication"] = map[string]any{
			"mode":      "hmac-sha-256",
			"key-chain": "red-keys",
		}
		eth1["bfd"] = map[string]any{"enabled": "true"}

		policySec := sdk.ConfigSection{
			Root: policy.RootName,
			Data: mustJSON(t, map[string]any{
				policy.RootName: map[string]any{
					"statement": map[string]any{
						"ALLOW-ALL": map[string]any{
							"default": "accept",
						},
					},
				},
			}),
		}
		bfdEnabled := sdk.ConfigSection{
			Root: bfdapi.ConfigRoot,
			Data: `{"bfd":{"enabled":"true"}}`,
		}

		parsed, present, err := parseOSPFTransactionSections([]sdk.ConfigSection{
			wrapInstanceOSPF(t, "red", 1001, body),
			wrapInstanceOSPF(t, "blue", 1002, baseOSPFMap()),
			policySec,
			bfdEnabled,
		})
		require.NoError(t, err)
		require.True(t, present)
		require.Len(t, parsed.instances, 2)
		assert.Equal(t, uint32(1002), parsed.instances["blue"].table)
		instCfg, ok := parsed.instances["red"]
		require.True(t, ok)
		assert.True(t, instCfg.cfg.FastReroute.Enabled)
		assert.False(t, instCfg.cfg.FastReroute.TILFA)
		assert.NotNil(t, instCfg.export.chain)
		require.Len(t, instCfg.cfg.KeyChains, 1)
		assert.Equal(t, "red-keys", instCfg.cfg.KeyChains[0].Name)

		// Without BFD enabled, opt-in refusal names the instance path.
		errNoBFD := verifyOSPFConfigSections([]rpc.ConfigSection{
			wrapInstanceOSPF(t, "red", 1001, body),
			policySec,
		})
		require.Error(t, errNoBFD)
		assert.Contains(t, errNoBFD.Error(), "network instance red ospf interface eth1")

		// Missing key chain in red names the full network instance path in its fix.
		badBody := baseOSPFMap()
		badEth1 := mustInterfaceMap(t, badBody, "eth1")
		badEth1["passive"] = "false"
		badEth1["authentication"] = map[string]any{
			"mode":      "hmac-sha-256",
			"key-chain": "missing-chain",
		}
		errBadAuth := verifyOSPFConfigSections([]rpc.ConfigSection{
			wrapInstanceOSPF(t, "red", 1001, badBody),
		})
		authRefusal, ok := errors.AsType[*opererr.Error](errBadAuth)
		require.Truef(t, ok, "want *opererr.Error for missing key chain, got %T (%v)", errBadAuth, errBadAuth)
		assert.Contains(t, authRefusal.Fix(), "network instance red ospf key-chains missing-chain")
	})

	t.Run("named-instance section edge cases", func(t *testing.T) {
		// Empty removal section marks present=true and removes red from instances map.
		parsed, present, err := parseOSPFTransactionSections([]sdk.ConfigSection{{
			Root:            instanceRoot,
			NetworkInstance: "red",
			Table:           1001,
			Data:            "{}",
		}})
		require.NoError(t, err)
		assert.True(t, present)
		assert.Empty(t, parsed.instances)

		// Missing NetworkInstance name is refused.
		_, _, err = parseOSPFTransactionSections([]sdk.ConfigSection{{
			Root:  instanceRoot,
			Table: 1001,
			Data:  testRedOSPFData,
		}})
		require.Error(t, err)

		// Default name on instanceRoot is refused.
		_, _, err = parseOSPFTransactionSections([]sdk.ConfigSection{{
			Root:            instanceRoot,
			NetworkInstance: "default",
			Table:           1001,
			Data:            testRedOSPFData,
		}})
		require.Error(t, err)

		// Mismatched NetworkInstance vs JSON payload instance key is refused.
		_, _, err = parseOSPFTransactionSections([]sdk.ConfigSection{{
			Root:            instanceRoot,
			NetworkInstance: "blue",
			Table:           1002,
			Data:            testRedOSPFData,
		}})
		require.Error(t, err)

		// Duplicate instance sections in one delivery are refused.
		dupSec := wrapInstanceOSPF(t, "red", 1001, baseOSPFMap())
		_, _, err = parseOSPFTransactionSections([]sdk.ConfigSection{dupSec, dupSec})
		require.Error(t, err)
	})
}
