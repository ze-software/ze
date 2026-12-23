// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package system

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the DNS servers of the router: an interface whose learned
// servers the router uses is refused with the path of the leaf when it belongs
// to a named instance, also as the second name. Another interface passes.
// PREVENTS: a router with no DNS server, because Ze gives it none of the
// servers it learns in the named instance.
//
// MUTATION: read the leaf as one string, and "second interface" is accepted.
// Remove the registration, and "one interface" is accepted.
func TestInterfaceUsesRouterDNS(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, source string
		refused      bool
	}{
		{"one interface", `{"received-interface": "eth0"}`, true},
		{"second interface", `{"received-interface": ["eth1", "eth0"]}`, true},
		{"outside", `{"received-interface": "eth1"}`, false},
		{"no interface", `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"system": {"dns-source": `+tc.source+`},
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, `system dns-source received-interface: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "the DNS server list of the router works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, receivedInterfaceUses(nil), "an absent section names no interface")
}
