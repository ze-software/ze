// Design: docs/architecture/config/yang-config-design.md -- source-address network-instance scoping on system/log/syslog/host
// Related: register.go -- syslog-source-address registration with SupportsNetworkInstance

package system

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// TestSyslogHostSourceAddressSupportsNetworkInstance verifies the real
// syslog-source-address registration scopes local source addresses against the
// host's configured network-instance (AC-17).
func TestSyslogHostSourceAddressSupportsNetworkInstance(t *testing.T) {
	reg, err := ni.NewRegistry([]ni.Instance{
		{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "red", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)

	makeRoot := func(hosts map[string]any) map[string]any {
		return map[string]any{
			"system": map[string]any{
				"log": map[string]any{
					"syslog": map[string]any{
						"enabled": true,
						"host":    hosts,
					},
				},
			},
			"interface": map[string]any{
				"ethernet": map[string]any{
					"eth0": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"192.0.2.1/24"}}}}},
					"eth1": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"198.51.100.1/24"}}}}},
					"eth2": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"203.0.113.1/24"}}}}},
				},
			},
		}
	}

	// Positive: mgmt uses eth1 IP or auto; default uses eth0 IP; red uses eth2 IP.
	require.NoError(t, ni.ValidateInterfaceUses(reg, makeRoot(map[string]any{
		"198.51.100.50": map[string]any{"source-address": "198.51.100.1", "network-instance": "mgmt"},
		"198.51.100.51": map[string]any{"source-address": "auto", "network-instance": "mgmt"},
		"192.0.2.50":    map[string]any{"source-address": "192.0.2.1", "network-instance": "default"},
		"192.0.2.51":    map[string]any{"source-address": "192.0.2.1"},
		"203.0.113.50":  map[string]any{"source-address": "203.0.113.1", "network-instance": "red"},
	}), []string{"ethernet"}))

	// Negative: mgmt syslog host cannot borrow default-only IP on eth0.
	errDefaultInMgmt := ni.ValidateInterfaceUses(reg, makeRoot(map[string]any{
		"198.51.100.50": map[string]any{"source-address": "192.0.2.1", "network-instance": "mgmt"},
	}), []string{"ethernet"})
	require.Error(t, errDefaultInMgmt)
	assert.Contains(t, errDefaultInMgmt.Error(), "192.0.2.1")
	assert.Contains(t, errDefaultInMgmt.Error(), "eth0")
	assert.Contains(t, errDefaultInMgmt.Error(), "mgmt")

	// Negative: mgmt syslog host cannot borrow red-only IP on eth2.
	errRedInMgmt := ni.ValidateInterfaceUses(reg, makeRoot(map[string]any{
		"198.51.100.50": map[string]any{"source-address": "203.0.113.1", "network-instance": "mgmt"},
	}), []string{"ethernet"})
	require.Error(t, errRedInMgmt)
	assert.Contains(t, errRedInMgmt.Error(), "203.0.113.1")
	assert.Contains(t, errRedInMgmt.Error(), "eth2")
	assert.Contains(t, errRedInMgmt.Error(), "mgmt")

	// Negative: default syslog host cannot borrow mgmt-only IP on eth1.
	errMgmtInDefault := ni.ValidateInterfaceUses(reg, makeRoot(map[string]any{
		"192.0.2.50": map[string]any{"source-address": "198.51.100.1"},
	}), []string{"ethernet"})
	require.Error(t, errMgmtInDefault)
	assert.Contains(t, errMgmtInDefault.Error(), "198.51.100.1")
	assert.Contains(t, errMgmtInDefault.Error(), "eth1")

	// Parsed schema round-trip preserves the YANG network-instance leaf and tree shape.
	parsedTree, err := config.ParseTreeForValidation(`system {
    log {
        syslog {
            host 198.51.100.50 {
                source-address auto;
                network-instance mgmt;
            }
        }
    }
}`)
	require.NoError(t, err)
	entries := parsedTree.GetContainerPath("system/log/syslog").GetListOrdered("host")
	require.Len(t, entries, 1)
	niVal, ok := entries[0].Value.Get("network-instance")
	require.True(t, ok)
	assert.Equal(t, "mgmt", niVal)
}
