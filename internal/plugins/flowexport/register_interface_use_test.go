// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: register_interface_use.go -- the registration this file judges

package flowexport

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

// registeredCollectorSourceUses returns the registered Values callback for
// flow-export/collector/source-address installed by config.RegisterSourceAddress.
func registeredCollectorSourceUses(t *testing.T) func(map[string]any) []ni.InterfaceUseValue {
	t.Helper()
	for _, use := range ni.InterfaceUses() {
		if slices.Contains(use.SchemaPaths, "flow-export/collector/source-address") {
			return use.Values
		}
	}
	t.Fatal("flow-export/collector/source-address is not registered")
	return nil
}

// VALIDATES: AC-17 for the source address of a flow collector: an address that
// only a member of a named instance holds is refused with the path of the leaf,
// also in a collector that is not the first. An address of the default instance
// passes, and so does `auto`.
// PREVENTS: a collector that never receives a flow record.
//
// MUTATION: return after the first collector, and "second collector" is
// accepted. Append the text without IsAddr check, and "auto" answers a value.
func TestInterfaceUsesFlowCollector(t *testing.T) {
	collectorSourceUses := registeredCollectorSourceUses(t)
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, collectors string
		values           int
		path             string
	}{
		{"one collector", `{"lab": {"source-address": "192.0.2.1"}}`, 1, "flow-export collector lab source-address"},
		{"second collector", `{"a": {"source-address": "192.0.2.2"}, "b": {"source-address": "192.0.2.1"}}`, 2, "flow-export collector b source-address"},
		{"outside", `{"lab": {"source-address": "192.0.2.2"}}`, 1, ""},
		{"auto", `{"lab": {"source-address": "auto"}}`, 0, ""},
		{"no leaf", `{"lab": {}}`, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"flow-export": {"collector": `+tc.collectors+`},
				"interface": {"ethernet": {
					"eth0": {"unit": {"0": {"ipv4": {"address": "192.0.2.1/24"}}}},
					"eth1": {"unit": {"0": {"ipv4": {"address": "192.0.2.2/24"}}}}}}}`), &root))
			assert.Len(t, collectorSourceUses(root), tc.values)

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if tc.path == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.path+`: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`, refusal.Problem())
			assert.Equal(t, "the export to a flow collector works in the default network instance only", refusal.Why())
		})
	}

	assert.Empty(t, collectorSourceUses(nil), "an absent section names no address")
}
