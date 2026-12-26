package connected

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// providerTestObserver answers an observer with no Loc-RIB holding five
// addresses: 10.0.0.0/24 covered on eth0 and on eth1, 192.0.2.0/30 covered
// twice on the one device eth2.5, and 2001:db8::/64 on eth0.
func providerTestObserver(t *testing.T) *routeObserver {
	t.Helper()
	o := newRouteObserver(nil)
	for _, address := range []addrPayload{
		{Name: "eth1", Address: "10.0.0.2", PrefixLength: 24},
		{Name: "eth0", Address: "10.0.0.1", PrefixLength: 24},
		{Name: "eth2", Unit: 5, Address: "192.0.2.2", PrefixLength: 30},
		{Name: "eth2", Unit: 5, Address: "192.0.2.1", PrefixLength: 30},
		{Name: "eth0", Address: "2001:db8::1", PrefixLength: 64},
	} {
		payload, err := json.Marshal(address)
		require.NoError(t, err)
		o.handleAddrAdded(payload)
	}
	return o
}

// connectedRoutes runs the hidden command with the operations and answers the
// routes envelope it built.
func connectedRoutes(t *testing.T, o *routeObserver, pipes ...sdk.PipeOperation) ribrows.Routes[ribRowAttributes] {
	t.Helper()
	status, answer, err := o.executeCommand(sdk.CommandInstance{}, cmdShowRIBProvider, pipes)
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)
	routes, ok := answer.(ribrows.Routes[ribRowAttributes])
	require.True(t, ok, "the provider answered %T, want the routes envelope", answer)
	return routes
}

// connectedRowNames answers each row's prefix, interface and address.
func connectedRowNames(rows []ribRow) []string {
	names := make([]string, 0, len(rows))
	for i := range rows {
		names = append(names, rows[i].Prefix.String()+" "+string(rows[i].Interface)+" "+rows[i].Attributes.Address.String())
	}
	return names
}

// VALIDATES: AC-4: `show rib connected` answers the D-3 envelope with one row
// per address covering each connected prefix, selected, with a null next-hop
// and distance, the main table, a scalar interface, ecmp-paths the number of
// distinct covering devices when two or more, and the address and unit under
// attributes; the shared keys narrow the rows.
// PREVENTS: a covering address lost from the answer, two addresses on one
// device counted as an equal-cost group, a list in the interface key, and a
// zero written for a value connected does not hold.
func TestConnectedProviderRoutes(t *testing.T) {
	o := providerTestObserver(t)

	routes := connectedRoutes(t, o)
	assert.Equal(t, []string{
		"10.0.0.0/24 eth0 10.0.0.1",
		"10.0.0.0/24 eth1 10.0.0.2",
		"192.0.2.0/30 eth2.5 192.0.2.1",
		"192.0.2.0/30 eth2.5 192.0.2.2",
		"2001:db8::/64 eth0 2001:db8::1",
	}, connectedRowNames(routes.Routes))
	assert.Equal(t, 5, routes.RoutesTotal)
	assert.Equal(t, 3, routes.PrefixesTotal)
	assert.Equal(t, 5, routes.RoutesSelected)

	for i := range routes.Routes {
		row := routes.Routes[i]
		assert.Equal(t, "connected", row.Protocol, "row %d", i)
		assert.True(t, row.Selected, "row %d", i)
		assert.Equal(t, ribrows.Text("default"), row.Table, "row %d", i)
	}
	assert.Equal(t, ribrows.MemberCount(2), routes.Routes[0].ECMPPaths, "covered on two devices")
	assert.Equal(t, ribrows.MemberCount(2), routes.Routes[1].ECMPPaths, "covered on two devices")
	assert.Equal(t, ribrows.MemberCount(0), routes.Routes[2].ECMPPaths, "two addresses on one device are no group")
	assert.Equal(t, ribrows.MemberCount(0), routes.Routes[4].ECMPPaths, "one device")
	assert.Equal(t, 5, routes.Routes[2].Attributes.Unit)
	assert.Equal(t, family.IPv6Unicast, routes.Routes[4].Family)

	encoded, err := json.Marshal(routes.Routes[0])
	require.NoError(t, err)
	for _, key := range []string{
		`"next-hop":null`, `"distance":null`, `"age":null`, `"route-type":null`, `"hidden":false`,
		`"hidden-reason":null`, `"interface":"eth0"`, `"ecmp-paths":2`, `"unit":0`, `"address":"10.0.0.1"`,
	} {
		assert.Contains(t, string(encoded), key, "the first connected row")
	}

	for name, tc := range map[string]struct {
		op   sdk.PipeOperation
		want []string
	}{
		"exact":     {sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyExact, "192.0.2.0/30"}}, []string{"192.0.2.0/30 eth2.5 192.0.2.1", "192.0.2.0/30 eth2.5 192.0.2.2"}},
		"family":    {sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyFamily, "ipv6/unicast"}}, []string{"2001:db8::/64 eth0 2001:db8::1"}},
		"longest":   {sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyLongestMatch, "10.0.0.9"}}, []string{"10.0.0.0/24 eth0 10.0.0.1", "10.0.0.0/24 eth1 10.0.0.2"}},
		"table":     {sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyTable, "blue"}}, []string{}},
		"main id":   {sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyTableID, "254"}}, connectedRowNames(routes.Routes)},
		"other id":  {sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyTableID, "1001"}}, []string{}},
		"best":      {sdk.PipeOperation{Name: ribrows.ViewBest}, connectedRowNames(routes.Routes)},
		"next-hop":  {sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyNextHop, "10.0.0.1"}}, []string{}},
		"protocols": {sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyPrefix, "192."}}, []string{"192.0.2.0/30 eth2.5 192.0.2.1", "192.0.2.0/30 eth2.5 192.0.2.2"}},
	} {
		got := connectedRoutes(t, o, tc.op)
		assert.Equal(t, tc.want, connectedRowNames(got.Routes), "%s", name)
	}

	status, _, err := o.executeCommand(sdk.CommandInstance{}, "show connected", nil)
	assert.Equal(t, rpc.StatusError, status)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown command")
}

// VALIDATES: AC-6, AC-9 for connected: the provider is keyed `(show rib,
// connected)`, adds no key and no view, declares the two unicast families,
// and names a hidden command whose YANG node is hidden and whose builtin RPC
// the dispatcher reaches.
// PREVENTS: a connected provider that offers static's `| skipped`, or a hidden
// command an operator could type or complete.
func TestConnectedProviderDeclaration(t *testing.T) {
	provider := ribProvider()
	require.NoError(t, command.ValidateProtocolProvider(provider))
	assert.Equal(t, "show rib", provider.Command)
	assert.Equal(t, "connected", provider.Protocol)
	assert.Equal(t, cmdShowRIBProvider, provider.HiddenCommand)
	assert.Empty(t, provider.Keys)
	assert.Empty(t, provider.Views, "connected declares no view, so | skipped is static's alone")
	assert.Equal(t, []string{"ipv4/unicast", "ipv6/unicast"}, provider.Families)

	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)
	node := command.FindNode(tree, strings.Fields(cmdShowRIBProvider))
	require.NotNil(t, node, "the hidden command has no YANG node")
	assert.True(t, node.Hidden, "the hidden command's node is not hidden")
	assert.Equal(t, "ze-connected:show-rib", node.WireMethod)

	found := slices.ContainsFunc(plugindispatch.AllBuiltinRPCs(), func(r plugindispatch.RPCRegistration) bool {
		return r.WireMethod == "ze-connected:show-rib" && r.PluginCommand == cmdShowRIBProvider && r.Handler != nil
	})
	assert.True(t, found, "no builtin RPC fronts the hidden command")
}
