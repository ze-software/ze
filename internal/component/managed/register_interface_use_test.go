// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: register.go -- config.RegisterSourceAddress registers bus/hub/client/source-address

package managed

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

func registeredHubClientSourceUses(t *testing.T) func(map[string]any) []ni.InterfaceUseValue {
	t.Helper()
	for _, use := range ni.InterfaceUses() {
		if slices.Contains(use.SchemaPaths, "bus/hub/client/source-address") {
			return use.Values
		}
	}
	t.Fatal("bus/hub/client/source-address is not registered")
	return nil
}

// VALIDATES: AC-36 for the source address of a hub client: an address that only
// a member of a named instance holds is refused with the path of the leaf, also
// in a client that is not the first. The client name is quoted when a command
// needs it. An address of the default instance passes, and so does `auto`.
// PREVENTS: a hub client that never connects.
func TestInterfaceUsesHubClient(t *testing.T) {
	hubClientSourceUses := registeredHubClientSourceUses(t)
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, clients string
		values        int
		path          string
	}{
		{"one client", `{"north": {"source-address": "192.0.2.1"}}`, 1, "bus hub client north source-address"},
		{"second client", `{"a": {"source-address": "192.0.2.2"}, "b": {"source-address": "192.0.2.1"}}`, 2, "bus hub client b source-address"},
		{"quoted client", `{"north hub": {"source-address": "192.0.2.1"}}`, 1, `bus hub client "north hub" source-address`},
		{"outside", `{"north": {"source-address": "192.0.2.2"}}`, 1, ""},
		{"auto", `{"north": {"source-address": "auto"}}`, 0, ""},
		{"no leaf", `{"north": {}}`, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"bus": {"hub": {"client": `+tc.clients+`}},
				"interface": {"ethernet": {
					"eth0": {"unit": {"0": {"ipv4": {"address": "192.0.2.1/24"}}}},
					"eth1": {"unit": {"0": {"ipv4": {"address": "192.0.2.2/24"}}}}}}}`), &root))
			assert.Len(t, hubClientSourceUses(root), tc.values)

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if tc.path == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.path+`: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "the connection to a plugin hub works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, hubClientSourceUses(nil), "an absent section names no address")
}
