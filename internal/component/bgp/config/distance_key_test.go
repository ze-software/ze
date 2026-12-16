// Design: docs/architecture/config/syntax.md -- BGP administrative distance key resolution
// Related: distance_key.go -- ResolveBGPDistanceKey

package bgpconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

func parseBGPConfigRunningMap(t *testing.T, text string) map[string]any {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(text)
	require.NoError(t, err)
	config.PruneInactive(tree, schema)
	return tree.ToRunningMap()
}

// TestBGPDistanceKeyResolver verifies that ResolveBGPDistanceKey returns "ebgp"
// when any active static peer or fixed-ASN dynamic group is eBGP, "ibgp" for
// iBGP-only, inactive-eBGP, open-ASN dynamic, RFC 7705 migration, or empty BGP
// configurations, and fails closed on invalid BGP trees.
//
// VALIDATES: Spec config-apply-order-management-before-routing (C-1, A-3) BGP eBGP/iBGP distance-key resolution.
// PREVENTS: BGP applying at the wrong administrative distance tier (e.g. an inactive eBGP peer promoting iBGP to eBGP, an open-ASN dynamic group claiming eBGP, or RFC 7705 AS migration being misclassified as eBGP).
func TestBGPDistanceKeyResolver(t *testing.T) {
	tests := []struct {
		name    string
		config  string
		rawMap  map[string]any
		wantKey string
		wantErr bool
	}{
		{
			name:    "nil tree defaults to ibgp",
			rawMap:  nil,
			wantKey: "ibgp",
		},
		{
			name:    "empty map defaults to ibgp",
			rawMap:  map[string]any{},
			wantKey: "ibgp",
		},
		{
			name: "bgp container with no peers defaults to ibgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
}
`,
			wantKey: "ibgp",
		},
		{
			name: "static eBGP peer resolves to ebgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer upstream {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session { asn { remote 65001; } }
	}
}
`,
			wantKey: "ebgp",
		},
		{
			name: "static iBGP peer resolves to ibgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer internal {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session { asn { remote 65000; } }
	}
}
`,
			wantKey: "ibgp",
		},
		{
			name: "mixed eBGP and iBGP peers resolve to ebgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer internal {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session { asn { remote 65000; } }
	}
	peer upstream {
		connection {
			remote { ip 10.0.0.3; }
			local { ip 10.0.0.1; }
		}
		session { asn { remote 65001; } }
	}
}
`,
			wantKey: "ebgp",
		},
		{
			name: "inactive eBGP peer with active iBGP peer resolves to ibgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	inactive: peer upstream {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session { asn { remote 65001; } }
	}
	peer internal {
		connection {
			remote { ip 10.0.0.3; }
			local { ip 10.0.0.1; }
		}
		session { asn { remote 65000; } }
	}
}
`,
			wantKey: "ibgp",
		},
		{
			name: "group-inherited eBGP remote AS resolves to ebgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group transit {
		session { asn { remote 65002; } }
		peer p1 {
			connection {
				remote { ip 10.0.0.2; }
				local { ip 10.0.0.1; }
			}
		}
	}
}
`,
			wantKey: "ebgp",
		},
		{
			name: "group-inherited iBGP remote AS resolves to ibgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group rr {
		session { asn { remote 65000; } }
		peer p1 {
			connection {
				remote { ip 10.0.0.2; }
				local { ip 10.0.0.1; }
			}
		}
	}
}
`,
			wantKey: "ibgp",
		},
		{
			name: "dynamic group with fixed eBGP remote AS resolves to ebgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group dyn-ebgp {
		connection {
			remote { ip dynamic; connect false; range 10.0.0.0/24; }
			local { ip 10.0.0.1; accept true; }
		}
		session { asn { remote 65002; } }
	}
}
`,
			wantKey: "ebgp",
		},
		{
			name: "dynamic group with fixed iBGP remote AS resolves to ibgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group dyn-ibgp {
		connection {
			remote { ip dynamic; connect false; range 10.0.0.0/24; }
			local { ip 10.0.0.1; accept true; }
		}
		session { asn { remote 65000; } }
	}
}
`,
			wantKey: "ibgp",
		},
		{
			name: "dynamic group with open remote AS resolves to ibgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group dyn-open {
		connection {
			remote { ip dynamic; connect false; range 10.0.0.0/24; }
			local { ip 10.0.0.1; accept true; }
		}
	}
}
`,
			wantKey: "ibgp",
		},
		{
			name: "RFC 7705 AS migration peer matching migration AS resolves to ibgp",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer migrating {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session {
			asn {
				local 65000;
				migration 65010;
				remote 65010;
			}
		}
	}
}
`,
			wantKey: "ibgp",
		},
		{
			name:    "invalid non-object bgp section fails closed",
			rawMap:  map[string]any{"bgp": "not-an-object"},
			wantErr: true,
		},
		{
			name: "invalid RFC 7705 migration AS equal to local AS fails closed",
			config: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer broken {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session {
			asn {
				local 65000;
				migration 65000;
				remote 65000;
			}
		}
	}
}
`,
			wantErr: true,
		},
		{
			name: "invalid dynamic group remote ASN fails closed",
			rawMap: map[string]any{
				"bgp": map[string]any{
					"router-id": "1.2.3.4",
					"session":   map[string]any{"asn": map[string]any{"local": "65000"}},
					"group": map[string]any{
						"bad-dyn": map[string]any{
							"connection": map[string]any{
								"remote": map[string]any{"ip": "dynamic", "connect": "false", "range": "10.0.0.0/24"},
								"local":  map[string]any{"ip": "10.0.0.1", "accept": "true"},
							},
							"session": map[string]any{
								"asn": map[string]any{"remote": "not-an-asn"},
							},
						},
					},
				},
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			treeMap := tc.rawMap
			if tc.config != "" {
				treeMap = parseBGPConfigRunningMap(t, tc.config)
			}
			got, err := ResolveBGPDistanceKey(treeMap)
			if tc.wantErr {
				require.Error(t, err)
				assert.Empty(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantKey, got)
		})
	}

	t.Run("registered in registry seam", func(t *testing.T) {
		resolver := registry.GetRoutingDistanceResolver(attachmentOwnerBGP)
		require.NotNil(t, resolver)
		key, err := resolver(parseBGPConfigRunningMap(t, `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer upstream {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session { asn { remote 65001; } }
	}
}
`))
		require.NoError(t, err)
		assert.Equal(t, "ebgp", key)
	})
}
