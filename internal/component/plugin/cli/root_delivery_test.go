// Design: docs/architecture/debugging/plugin-testing.md -- the sections `ze plugin test` prints

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: `ze plugin test` shows one section for each network instance that
// has the block, with the name, the table and the interfaces of the instance.
// PREVENTS: "root not found" for a block that the daemon does deliver.
// MUTATION: pass root in place of entry.Path to ExtractConfigSubtree in
// rootDeliveries and both subtrees are nil.
func TestRootDeliveriesListEachInstance(t *testing.T) {
	const root = "network/instance/*/static"
	red := map[string]any{"table": "1001", "interface": []any{"eth1", "eth0"}, "static": map[string]any{"route": "a"}}
	blue := map[string]any{"table": "1002", "static": map[string]any{"route": "b"}}
	tree := map[string]any{"network": map[string]any{"instance": map[string]any{"red": red, "blue": blue}}}

	got, err := rootDeliveries(tree, root)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, root+" network-instance=blue table=1002", got[0].title)
	require.Equal(t, root+" network-instance=red table=1001 interface=eth0,eth1", got[1].title)
	require.Equal(t, map[string]any{"network": map[string]any{"instance": map[string]any{
		"red": map[string]any{"static": map[string]any{"route": "a"}},
	}}}, got[1].subtree)

	absent, err := rootDeliveries(tree, "network/instance/*/bgp")
	require.NoError(t, err)
	require.Equal(t, []rootDelivery{{root: "network/instance/*/bgp", title: "network/instance/*/bgp"}}, absent)
}
