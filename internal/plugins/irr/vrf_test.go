// Design: docs/architecture/irr-owner.md -- system irr network-instance extraction and client wiring
// Related: config.go -- parseOwnerConfig, applyIRRBlock
// Related: resolver.go -- newClients
// Related: register.go -- SupportsNetworkInstance registration

package irr

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestIRROwnerConfigNetworkInstance proves parseOwnerConfig extracts normalized
// network-instance, ownerConfig equality distinguishes VRF edits, newClients
// forwards network-instance to the IRR client, and ValidateInterfaceUses enforces
// per-instance source-address ownership.
func TestIRROwnerConfigNetworkInstance(t *testing.T) {
	sections := func(inst string) []sdk.ConfigSection {
		data := `{"system":{"irr":{"server":"whois.radb.net","source-address":"198.51.100.1"`
		if inst != "" {
			data += `,"network-instance":"` + inst + `"`
		}
		data += `}}}`
		return []sdk.ConfigSection{{Root: configRootSystem, Data: data}}
	}

	defCfg, present, err := parseOwnerConfig(sections("default"))
	require.NoError(t, err)
	assert.True(t, present)
	assert.Empty(t, defCfg.networkInstance)

	mgmtCfg, present, err := parseOwnerConfig(sections("mgmt"))
	require.NoError(t, err)
	assert.True(t, present)
	assert.Equal(t, "mgmt", mgmtCfg.networkInstance)
	assert.NotEqual(t, defCfg, mgmtCfg, "network-instance edits must trigger config reload")

	whois, _ := newClients(mgmtCfg)
	require.NotNil(t, whois)
	assert.Equal(t, "mgmt", whois.NetworkInstance())

	reg, err := ni.NewRegistry([]ni.Instance{
		{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "red", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)

	makeRoot := func(src, inst string) map[string]any {
		irrBlock := map[string]any{
			"server":         "whois.radb.net",
			"source-address": src,
		}
		if inst != "" {
			irrBlock["network-instance"] = inst
		}
		b, err := json.Marshal(map[string]any{
			"system": map[string]any{"irr": irrBlock},
			"interface": map[string]any{
				"ethernet": map[string]any{
					"eth0": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"192.0.2.1/24"}}}}},
					"eth1": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"198.51.100.1/24"}}}}},
					"eth2": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"203.0.113.1/24"}}}}},
				},
			},
		})
		require.NoError(t, err)
		var out map[string]any
		require.NoError(t, json.Unmarshal(b, &out))
		return out
	}

	require.NoError(t, ni.ValidateInterfaceUses(reg, makeRoot("198.51.100.1", "mgmt"), []string{"ethernet"}))
	require.NoError(t, ni.ValidateInterfaceUses(reg, makeRoot("192.0.2.1", "default"), []string{"ethernet"}))

	errDef := ni.ValidateInterfaceUses(reg, makeRoot("192.0.2.1", "mgmt"), []string{"ethernet"})
	require.Error(t, errDef)
	assert.Contains(t, errDef.Error(), "192.0.2.1")
	assert.Contains(t, errDef.Error(), "mgmt")

	errRed := ni.ValidateInterfaceUses(reg, makeRoot("203.0.113.1", "mgmt"), []string{"ethernet"})
	require.Error(t, errRed)
	assert.Contains(t, errRed.Error(), "203.0.113.1")
	assert.Contains(t, errRed.Error(), "red")
}
