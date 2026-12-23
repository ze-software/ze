// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package pppoe

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the access interfaces of PPPoE: a member of a named
// instance is refused with the path of its entry, also as the second entry and
// while the access server is disabled. Another interface passes.
// PREVENTS: subscribers whose sessions start on an interface of one instance
// and whose routes are in another.
//
// MUTATION: return after the first entry, and "second interface" is accepted.
// Skip a server whose enabled is false, and "disabled" is accepted.
func TestInterfaceUsesPPPoE(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth1"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, server string
		refused      bool
	}{
		{"one interface", `{"interface": {"eth1": {}}}`, true},
		{"second interface", `{"interface": {"eth0": {}, "eth1": {}}}`, true},
		{"disabled", `{"enabled": "false", "interface": {"eth1": {}}}`, true},
		{"outside", `{"interface": {"eth0": {}}}`, false},
		{"no interface", `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"pppoe": `+tc.server+`,
				"interface": {"ethernet": {"eth0": {}, "eth1": {}}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, `pppoe interface eth1: interface "eth1" belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "the PPPoE access server works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, accessInterfaceUses(nil), "an absent section names no interface")
}
