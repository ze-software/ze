// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package l2tppool

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the DNS servers of an L2TP pool: an interface whose
// learned servers the default pool or a named pool offers is refused with the
// path of the leaf when it belongs to a named instance. The name of a pool is
// quoted when a command needs it. Another interface passes.
// PREVENTS: subscribers that get no DNS server, because Ze gives the pool none
// of the servers it learns in the named instance.
//
// MUTATION: remove the loop over named-pool, and "named pool" is accepted.
// Return after the first named pool, and "second named pool" is accepted. Write
// pool.Key without QuoteCommandWord, and "quoted pool" has another path. Read
// the leaf as one string, and "second interface" is accepted.
func TestInterfaceUsesL2TPPool(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct{ name, pool, path string }{
		{
			"default pool", `{"ipv4": {"dns-source": {"received-interface": "eth0"}}}`,
			"l2tp pool ipv4 dns-source received-interface",
		},
		{
			"second interface", `{"ipv4": {"dns-source": {"received-interface": ["eth1", "eth0"]}}}`,
			"l2tp pool ipv4 dns-source received-interface",
		},
		{
			"named pool", `{"named-pool": {"gold": {"dns-source": {"received-interface": "eth0"}}}}`,
			"l2tp pool named-pool gold dns-source received-interface",
		},
		{
			"second named pool", `{"named-pool": {"bronze": {}, "gold": {"dns-source": {"received-interface": "eth0"}}}}`,
			"l2tp pool named-pool gold dns-source received-interface",
		},
		{
			"quoted pool", `{"named-pool": {"gold users": {"dns-source": {"received-interface": "eth0"}}}}`,
			`l2tp pool named-pool "gold users" dns-source received-interface`,
		},
		{
			"outside", `{"ipv4": {"dns-source": {"received-interface": "eth1"}},
				"named-pool": {"gold": {"dns-source": {"received-interface": "eth1"}}}}`, "",
		},
		{"no interface", `{"ipv4": {}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"l2tp": {"pool": `+tc.pool+`},
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if tc.path == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.path+`: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "the DNS server list of an L2TP pool works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, receivedInterfaceUses(nil), "an absent section names no interface")
}
