// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface
// Related: register_hub_zone.go -- the registration this file judges

package plugin

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the address of a hub client: an address that names a
// member of a named instance is refused with the path of the leaf, the feature
// and the fix, also in a client that is not the first and for an address in
// brackets, which the client dials. The client name is quoted when a command
// needs it. The zone of another interface, an address with no zone, a host name
// and an absent section are accepted.
// PREVENTS: a managed router that never reaches its hub.
//
// MUTATION: remove the registration, and every refused row is accepted. Return
// after the first client, and "second client" is accepted. Write client.Key
// without QuoteCommandWord, and "quoted client" has another path.
func TestHubClientZone(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct{ name, clients, path string }{
		{"one client", `{"north": {"address": "fe80::1%eth0"}}`, "bus hub client north address"},
		{"brackets", `{"north": {"address": "[fe80::1%eth0]"}}`, "bus hub client north address"},
		{"second client", `{"a": {"address": "192.0.2.1"}, "b": {"address": "fe80::1%eth0"}}`, "bus hub client b address"},
		{"quoted client", `{"north hub": {"address": "fe80::1%eth0"}}`, `bus hub client "north hub" address`},
		{"another interface", `{"north": {"address": "fe80::1%eth1"}}`, ""},
		{"no zone", `{"north": {"address": "2001:db8::1"}}`, ""},
		{"host name", `{"north": {"address": "hub.example.net"}}`, ""},
		{"no leaf", `{"north": {}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"bus": {"hub": {"client": `+tc.clients+`}},
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if tc.path == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.path+`: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "a link-local connection to a plugin hub works in the default network instance only", refusal.Why())
			assert.Equal(t, "delete network instance red interface eth0", refusal.Fix())
		})
	}

	assert.Empty(t, hubClientZoneUses(nil), "an absent section names no interface")
}
