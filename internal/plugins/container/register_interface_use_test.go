// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: register_interface_use.go -- the registration this file judges

package container

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the public addresses of a container: an address that only
// a member of a named instance holds is refused with the path of the leaf, also
// as the second address of a port and in a disabled container. An address of
// the default instance passes.
// PREVENTS: a published port that nobody can reach.
//
// MUTATION: read public-address as one string, and "second address" is
// accepted. Skip a container whose enabled is false, and "disabled" is
// accepted. Append the text without ParseAddr, and "wrong form" answers a value.
func TestInterfaceUsesContainerPort(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	const path = "container instance shop port web public-address"
	for _, tc := range []struct {
		name, instance string
		values         int
		refused        bool
	}{
		{"one address", `{"port": {"web": {"public-address": "192.0.2.1"}}}`, 1, true},
		{"second address", `{"port": {"web": {"public-address": ["192.0.2.2", "192.0.2.1"]}}}`, 2, true},
		{"second port", `{"port": {"dns": {"public-address": "192.0.2.2"}, "web": {"public-address": "192.0.2.1"}}}`, 2, true},
		{"disabled", `{"enabled": "false", "port": {"web": {"public-address": "192.0.2.1"}}}`, 1, true},
		{"outside", `{"port": {"web": {"public-address": "192.0.2.2"}}}`, 1, false},
		{"wrong form", `{"port": {"web": {"public-address": "eth0"}}}`, 0, false},
		{"no port", `{}`, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"container": {"instance": {"shop": `+tc.instance+`}},
				"interface": {"ethernet": {
					"eth0": {"unit": {"0": {"ipv4": {"address": "192.0.2.1/24"}}}},
					"eth1": {"unit": {"0": {"ipv4": {"address": "192.0.2.2/24"}}}}}}}`), &root))
			assert.Len(t, publicAddressUses(root), tc.values)

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, path+`: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "the published port of a container works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, publicAddressUses(nil), "an absent section names no address")
}
