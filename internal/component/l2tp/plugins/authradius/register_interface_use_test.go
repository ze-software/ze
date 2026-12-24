// Design: docs/architecture/config/yang-config-design.md -- per-server source-address network-instance check
// Related: register_interface_use.go -- the registration this file judges

package l2tpauthradius

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-36 for the per-server source address of RADIUS for L2TP: an
// address that only a member of a named instance holds is refused with the path
// of that server's leaf. An address of the default instance passes, and so do
// `auto` and `listener`.
// PREVENTS: a RADIUS client that can bind no socket, so that no subscriber
// connects.
func TestInterfaceUsesL2TPRADIUS(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, address string
		refused       bool
	}{
		{name: "member", address: "192.0.2.1", refused: true},
		{name: "outside", address: "192.0.2.2"},
		{name: "auto", address: "auto"},
		{name: "listener", address: "listener"},
		{name: "wrong form", address: "eth0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"l2tp": {"auth": {"radius": {"server": {"isp1": {"address": "192.0.2.30", "key": "s", "source-address": "`+tc.address+`"}}}}},
				"interface": {"ethernet": {
					"eth0": {"unit": {"0": {"ipv4": {"address": "192.0.2.1/24"}}}},
					"eth1": {"unit": {"0": {"ipv4": {"address": "192.0.2.2/24"}}}}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, `l2tp auth radius server isp1 source-address: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "RADIUS for L2TP sessions works in the default network instance only", refusal.Why())
		})
	}
}
