package static

import (
	"encoding/json"
	"net/netip"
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

// providerTestManager builds a route manager holding, without any backend,
// the routes AC-1 names: a programmed main-table route with a tag and a note,
// a named-table route in table blue (ID 100) for the same prefix with its own
// distance, a three-member multipath route whose BFD-tracked third member is
// down, a programmed blackhole route, a skipped route through an absent
// interface, and a programmed IPv6 route.
func providerTestManager() *routeManager {
	rm := newRouteManager(nil)
	program := func(route staticRoute, active ...bool) {
		rs := &routeState{route: route, nhStates: make([]nhState, len(route.NextHops))}
		installed := route
		installed.NextHops = nil
		for i, hop := range route.NextHops {
			rs.nhStates[i] = nhState{nh: hop, active: active[i]}
			if active[i] {
				installed.NextHops = append(installed.NextHops, hop)
			}
		}
		rs.programmed = &installed
		rm.routes[routeKey{table: route.Table, prefix: route.Prefix}] = rs
	}
	hop := func(address string, weight uint16) nextHop {
		return nextHop{Address: netip.MustParseAddr(address), Weight: weight}
	}

	program(staticRoute{
		Prefix: netip.MustParsePrefix("10.0.0.0/24"), Action: actionForward, Metric: 5,
		Tag: 7, HasTag: true, Description: "main",
		NextHops: []nextHop{hop("192.0.2.1", 1)},
	}, true)
	program(staticRoute{
		Prefix: netip.MustParsePrefix("10.0.0.0/24"), Table: 100, TableName: "blue", Action: actionForward,
		Distance: 3, HasDistance: true,
		NextHops: []nextHop{hop("192.0.2.9", 1)},
	}, true)
	bfdDown := hop("192.0.2.3", 1)
	bfdDown.BFDEnabled = true
	bfdDown.BFDProfile = "fast"
	program(staticRoute{
		Prefix: netip.MustParsePrefix("10.1.0.0/16"), Action: actionForward,
		NextHops: []nextHop{hop("192.0.2.1", 3), hop("192.0.2.2", 1), bfdDown},
	}, true, true, false)
	program(staticRoute{Prefix: netip.MustParsePrefix("10.9.0.0/16"), Action: actionBlackhole})
	program(staticRoute{
		Prefix: netip.MustParsePrefix("2001:db8::/32"), Action: actionForward,
		NextHops: []nextHop{hop("2001:db8::1", 1)},
	}, true)

	skipped := staticRoute{
		Prefix: netip.MustParsePrefix("203.0.113.0/24"), Action: actionForward,
		NextHops: []nextHop{{Interface: "ppp9", Weight: 1}},
	}
	rm.skipped[routeKey{prefix: skipped.Prefix}] = skippedRoute{route: skipped, reason: "no interface backend loaded"}
	return rm
}

// providerRoutes runs the hidden command with the operations and answers the
// routes envelope it built.
func providerRoutes(t *testing.T, rm *routeManager, pipes ...sdk.PipeOperation) ribrows.Routes[ribRowAttributes] {
	t.Helper()
	return providerRoutesOf(t, rm, sdk.CommandInstance{}, pipes...)
}

// providerRoutesOf is providerRoutes for a line that names a network instance.
func providerRoutesOf(t *testing.T, rm *routeManager, instance sdk.CommandInstance, pipes ...sdk.PipeOperation) ribrows.Routes[ribRowAttributes] {
	t.Helper()
	status, answer, err := rm.answerShowRIB(instance, pipes)
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)
	routes, ok := answer.(ribrows.Routes[ribRowAttributes])
	require.True(t, ok, "the provider answered %T, want the routes envelope", answer)
	return routes
}

// limit is the `| limit <key> <value>` operation the dispatcher forwards.
func limit(key, value string) sdk.PipeOperation {
	return sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{key, value}}
}

// rowNames answers each row's prefix, table and next hop, in order.
func rowNames(rows []ribRow) []string {
	names := make([]string, 0, len(rows))
	for i := range rows {
		hop := "-"
		if addr := netip.Addr(rows[i].NextHop); addr.IsValid() {
			hop = addr.String()
		}
		names = append(names, rows[i].Prefix.String()+" "+string(rows[i].Table)+" "+hop)
	}
	return names
}

// VALIDATES: AC-1, AC-2, AC-3: `show rib static` answers the D-3 envelope
// with one row per next hop of every programmed, named-table and skipped
// static route and one row for a route with none; selected marks the members
// static installed, ecmp-paths their count on their own rows, distance the
// route's own leaf or null, table the configured name and table-id the
// kernel table of a named-table route; every core key is written on every
// row, null where static holds no value; `| skipped` keeps the skipped route
// only; each shared `| limit` key, table included, narrows the static rows.
// PREVENTS: a route the static plugin holds (programmed, named-table, waiting
// or skipped) being lost from `show rib static`, a zero written where static
// holds no value, a BFD-down member counted as installed, and a named-table
// route answered as the main table.
func TestStaticProviderRoutes(t *testing.T) {
	rm := providerTestManager()

	routes := providerRoutes(t, rm)
	assert.Equal(t, []string{
		"10.0.0.0/24 default 192.0.2.1",
		"10.0.0.0/24 blue 192.0.2.9",
		"10.1.0.0/16 default 192.0.2.1",
		"10.1.0.0/16 default 192.0.2.2",
		"10.1.0.0/16 default 192.0.2.3",
		"10.9.0.0/16 default -",
		"203.0.113.0/24 default -",
		"2001:db8::/32 default 2001:db8::1",
	}, rowNames(routes.Routes))
	assert.Equal(t, 8, routes.RoutesTotal)
	assert.Equal(t, 5, routes.PrefixesTotal, "the main and blue routes of 10.0.0.0/24 are one prefix")
	assert.Equal(t, 6, routes.RoutesSelected, "the BFD-down member and the skipped route are not selected")

	main, blue := routes.Routes[0], routes.Routes[1]
	assert.Equal(t, family.IPv4Unicast, main.Family)
	assert.Equal(t, "static", main.Protocol)
	assert.True(t, main.Selected)
	assert.Equal(t, uint64(5), main.Metric)
	require.NotNil(t, main.Attributes.Tag)
	assert.Equal(t, uint32(7), *main.Attributes.Tag)
	assert.Equal(t, "main", main.Attributes.Description)
	assert.Equal(t, "forward", main.Attributes.ForwardingAction)
	assert.Nil(t, main.Attributes.TableID, "a main-table route names no kernel table")
	assert.Equal(t, ribrows.Text("blue"), blue.Table)
	require.NotNil(t, blue.Attributes.TableID)
	assert.Equal(t, uint32(100), *blue.Attributes.TableID)
	assert.Nil(t, blue.Attributes.Tag, "a route with no tag leaf carries no tag")

	encoded, err := json.Marshal(main)
	require.NoError(t, err)
	for _, key := range []string{`"distance":null`, `"age":null`, `"route-type":null`, `"hidden":false`, `"hidden-reason":null`, `"ecmp-paths":null`, `"interface":null`} {
		assert.Contains(t, string(encoded), key, "the main-table row")
	}
	encoded, err = json.Marshal(blue)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"distance":3`, "the route's own distance leaf")

	for i, wantSelected := range []bool{true, true, false} {
		member := routes.Routes[2+i]
		assert.Equal(t, wantSelected, member.Selected, "multipath member %d selected", i)
		require.NotNil(t, member.Attributes.Active, "multipath member %d", i)
		assert.Equal(t, wantSelected, *member.Attributes.Active, "multipath member %d active", i)
		require.NotNil(t, member.Attributes.Weight, "multipath member %d", i)
		if wantSelected {
			assert.Equal(t, ribrows.MemberCount(2), member.ECMPPaths, "installed member %d carries the installed count", i)
			continue
		}
		assert.Equal(t, ribrows.MemberCount(0), member.ECMPPaths, "the BFD-down member is in no installed group")
		assert.Equal(t, "fast", member.Attributes.BFDProfile)
	}
	assert.Equal(t, uint16(3), *routes.Routes[2].Attributes.Weight)

	blackhole := routes.Routes[5]
	assert.True(t, blackhole.Selected)
	assert.Equal(t, "blackhole", blackhole.Attributes.ForwardingAction)
	assert.Nil(t, blackhole.Attributes.Weight, "a route with no next hop has no member weight")
	assert.Nil(t, blackhole.Attributes.Active)
	encoded, err = json.Marshal(blackhole)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"next-hop":null`)

	skipped := routes.Routes[6]
	assert.False(t, skipped.Selected)
	assert.Equal(t, ribrows.Text("ppp9"), skipped.Interface)
	assert.Equal(t, "no interface backend loaded", skipped.Attributes.SkipReason)
	encoded, err = json.Marshal(skipped)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), `"skipped"`, "the skip mark is said by skip-reason, not written twice")

	assert.Equal(t, family.IPv6Unicast, routes.Routes[7].Family)

	view := providerRoutes(t, rm, sdk.PipeOperation{Name: viewSkipped})
	assert.Equal(t, []string{"203.0.113.0/24 default -"}, rowNames(view.Routes), "| skipped")
	assert.Equal(t, 0, view.RoutesSelected)

	for name, tc := range map[string]struct {
		op   sdk.PipeOperation
		want []string
	}{
		"longest-match": {limit(ribrows.KeyLongestMatch, "10.1.1.1"), []string{"10.1.0.0/16 default 192.0.2.1", "10.1.0.0/16 default 192.0.2.2", "10.1.0.0/16 default 192.0.2.3"}},
		"exact":         {limit(ribrows.KeyExact, "10.0.0.0/24"), []string{"10.0.0.0/24 default 192.0.2.1", "10.0.0.0/24 blue 192.0.2.9"}},
		"covering":      {limit(ribrows.KeyCovering, "10.9.1.1"), []string{"10.9.0.0/16 default -"}},
		"longer":        {limit(ribrows.KeyLonger, "10.0.0.0/8"), []string{"10.0.0.0/24 default 192.0.2.1", "10.0.0.0/24 blue 192.0.2.9", "10.1.0.0/16 default 192.0.2.1", "10.1.0.0/16 default 192.0.2.2", "10.1.0.0/16 default 192.0.2.3", "10.9.0.0/16 default -"}},
		"prefix":        {limit(ribrows.KeyPrefix, "10.0."), []string{"10.0.0.0/24 default 192.0.2.1", "10.0.0.0/24 blue 192.0.2.9"}},
		"next-hop":      {limit(ribrows.KeyNextHop, "192.0.2.2"), []string{"10.1.0.0/16 default 192.0.2.2"}},
		"family":        {limit(ribrows.KeyFamily, "ipv6/unicast"), []string{"2001:db8::/32 default 2001:db8::1"}},
		"table blue":    {limit(ribrows.KeyTable, "blue"), []string{"10.0.0.0/24 blue 192.0.2.9"}},
	} {
		got := providerRoutes(t, rm, tc.op)
		assert.Equal(t, tc.want, rowNames(got.Routes), "| limit %s", name)
	}

	main6 := providerRoutes(t, rm, limit(ribrows.KeyTable, "default"))
	assert.Len(t, main6.Routes, 7, "| limit table default keeps every main-table row and no blue row")
	assert.NotContains(t, rowNames(main6.Routes), "10.0.0.0/24 blue 192.0.2.9")

	empty := providerRoutes(t, rm, limit(ribrows.KeyTable, "green"))
	assert.Empty(t, empty.Routes, "a configured table no static route sits in")
	assert.Equal(t, 0, empty.RoutesTotal)
	assert.Equal(t, 0, empty.PrefixesTotal)
	assert.Equal(t, 0, empty.RoutesSelected)
	encoded, err = json.Marshal(empty)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"routes":[]`, "the envelope keeps its routes list when no row is kept")
}

// VALIDATES: a routing table renamed with its ID kept changes only the name
// show rib static answers, with no reprogramming.
// PREVENTS: a named-table row answering the name the table had before a
// reload.
func TestStaticProviderTableRenameFollowsTheConfig(t *testing.T) {
	rm := newIsolationManager(&selectiveFailBackend{})
	route := fwd("10.0.0.0/8", "1.1.1.1")
	route.Table, route.TableName = 100, "blue"
	require.NoError(t, rm.applyRoutes([]staticRoute{route}))
	route.TableName = "teal"
	require.NoError(t, rm.applyRoutes([]staticRoute{route}))
	rows := rm.ribRows(&ribrows.Query{})
	require.NotEmpty(t, rows)
	assert.Equal(t, ribrows.Text("teal"), rows[0].Table)
}

// VALIDATES: AC-6, AC-9 for static: the provider is keyed `(show rib,
// static)`, declares the `| skipped` view and the two unicast families, and
// names a hidden command whose YANG node is hidden and whose builtin RPC the
// dispatcher reaches.
// PREVENTS: a provider whose hidden command an operator could type or
// complete, or a skipped view reachable on another protocol's line.
func TestStaticProviderDeclaration(t *testing.T) {
	provider := ribProvider()
	require.NoError(t, command.ValidateProtocolProvider(provider))
	assert.Equal(t, "show rib", provider.Command)
	assert.Equal(t, "static", provider.Protocol)
	assert.Equal(t, cmdShowRIBProvider, provider.HiddenCommand)
	assert.Empty(t, provider.Keys, "static adds no | limit key")
	require.Len(t, provider.Views, 1)
	assert.Equal(t, viewSkipped, provider.Views[0].Name)
	assert.False(t, provider.Views[0].ReplacesAnswer, "| skipped narrows the rows, as | best does")
	assert.Equal(t, []string{"ipv4/unicast", "ipv6/unicast"}, provider.Families)

	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)
	node := command.FindNode(tree, strings.Fields(cmdShowRIBProvider))
	require.NotNil(t, node, "the hidden command has no YANG node")
	assert.True(t, node.Hidden, "the hidden command's node is not hidden")
	assert.Equal(t, "ze-static:show-rib", node.WireMethod)

	found := slices.ContainsFunc(plugindispatch.AllBuiltinRPCs(), func(r plugindispatch.RPCRegistration) bool {
		return r.WireMethod == "ze-static:show-rib" && r.PluginCommand == cmdShowRIBProvider && r.Handler != nil
	})
	assert.True(t, found, "no builtin RPC fronts the hidden command")
}

// VALIDATES: AC-5: `show static` is gone: no YANG command node, no builtin
// RPC and no plugin handler answers it, and nothing names a replacement; the
// line is unknown to the dispatcher, which refuses it as any unknown command
// (proven end to end by test/plugin/show-rib-static-connected.ci).
// PREVENTS: a former spelling kept beside its replacement, or answered with a
// hint naming show rib static.
func TestShowStaticUnknownCommand(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)
	if node := command.FindNode(tree, []string{"show", "static"}); node != nil {
		assert.Empty(t, node.WireMethod, "show static is still a command")
		assert.True(t, node.Hidden, "show static is offered to operators")
	}
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		assert.NotEqual(t, "ze-static:show-static", r.WireMethod, "the deleted show static RPC is still registered")
		assert.NotEqual(t, "show static", r.PluginCommand, "a builtin RPC still fronts show static")
	}
	for _, decl := range commandDecls() {
		assert.NotEqual(t, "show static", decl.Name, "the plugin still declares show static")
	}
	for _, line := range []string{"show static", "show static 10.0.0.0/24"} {
		canonical, err := command.CanonicalLine(line)
		require.NoError(t, err, "%q is not judged as a command's words", line)
		assert.Equal(t, line, canonical, "%q was rewritten as a known command's line", line)
	}
}

// VALIDATES: AC-1 -- `show rib static` renders a named-table actionLocal route
// with attributes.forwarding-action == "local", top-level interface ==
// route.LocalInterface, table == route.TableName, attributes.table-id ==
// route.Table, selected == true when programmed, and a null next-hop.
// PREVENTS: local routes appearing with a blank interface or wrong forwarding
// action in `show rib static`.
func TestStaticProviderLocalRoute(t *testing.T) {
	rm := newRouteManager(nil)
	route := staticRoute{
		Prefix:         netip.MustParsePrefix("0.0.0.0/0"),
		Table:          100,
		TableName:      "tproxy",
		Action:         actionLocal,
		LocalInterface: "lo",
	}
	installed := route
	rm.routes[routeKey{table: route.Table, prefix: route.Prefix}] = &routeState{
		route:      route,
		programmed: &installed,
	}

	got := providerRoutes(t, rm, limit(ribrows.KeyTable, "tproxy"))
	require.Len(t, got.Routes, 1)
	row := got.Routes[0]
	assert.Equal(t, netip.MustParsePrefix("0.0.0.0/0"), row.Prefix)
	assert.Equal(t, ribrows.Text("tproxy"), row.Table)
	require.NotNil(t, row.Attributes.TableID)
	assert.Equal(t, uint32(100), *row.Attributes.TableID)
	assert.Equal(t, "local", row.Attributes.ForwardingAction)
	assert.Equal(t, ribrows.Text("lo"), row.Interface)
	assert.True(t, row.Selected)
	assert.False(t, netip.Addr(row.NextHop).IsValid(), "local route carries no gateway next-hop")
}

// VALIDATES: spec-vrf-2: `show rib static | limit table-id` keeps the rows of
// the table it numbers, 254 the main rows, as `| limit table` does by name.
// PREVENTS: a named table's rows reachable by its name alone.
func TestStaticRowsAnswerTableID(t *testing.T) {
	rm := providerTestManager()
	keep := func(key, value string) []string {
		return rowNames(providerRoutes(t, rm, sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{key, value}}).Routes)
	}
	assert.Equal(t, []string{"10.0.0.0/24 blue 192.0.2.9"}, keep(ribrows.KeyTableID, "100"))
	assert.NotEmpty(t, keep(ribrows.KeyTableID, "254"))
	assert.Equal(t, keep(ribrows.KeyTable, "default"), keep(ribrows.KeyTableID, "254"))
}
