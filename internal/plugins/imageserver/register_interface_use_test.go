// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package imageserver

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the listen interfaces of the image server: a member of a
// named instance is refused with the path of the leaf, also as the second name.
// Another interface passes, and so does a member while the server is disabled.
// PREVENTS: an image server that no machine on its interface can reach.
//
// MUTATION: read the leaf as one string, and "second interface" is accepted.
// Remove the check of enabled, and "disabled" is refused.
func TestInterfaceUsesImageServer(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, server string
		refused      bool
	}{
		{"one interface", `{"enabled": "true", "listen-interface": "eth0"}`, true},
		{"second interface", `{"enabled": "true", "listen-interface": ["eth1", "eth0"]}`, true},
		{"outside", `{"enabled": "true", "listen-interface": "eth1"}`, false},
		{"no interface", `{"enabled": "true"}`, false},
		{"disabled", `{"enabled": "false", "listen-interface": "eth0"}`, false},
		{"disabled by default", `{"listen-interface": "eth0"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"service": {"image-server": `+tc.server+`},
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, `service image-server listen-interface: interface "eth0" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "the image server works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, listenInterfaceUses(nil), "an absent section names no interface")
}
