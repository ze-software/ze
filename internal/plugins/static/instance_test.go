// Design: docs/architecture/static-routes.md -- static routes of the network instances
// Related: instance.go -- the stores, the parser and the BFD refusal these tests judge

package static

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	redPrefix    = "10.9.0.0/16"
	sharedPrefix = "198.51.100.0/24"
	redRoute     = `"` + redPrefix + `":{"next":{"hop":{"192.0.2.1":{}}}}`
	sharedInRed  = `"` + sharedPrefix + `":{"next":{"hop":{"192.0.2.1":{}}}}`
)

// instanceSection is the section of the static block of one instance. With no routes
// it is the section of a block that is gone.
func instanceSection(name string, table uint32, routes string) sdk.ConfigSection {
	data := "{}"
	if routes != "" {
		data = `{"network":{"instance":{"` + name + `":{"static":{"route":{` + routes + `}}}}}}`
	}
	return sdk.ConfigSection{Root: instanceRoot, NetworkInstance: name, Table: table, Data: data}
}

// defaultSections has the shared prefix in the main table and in the routing table lab.
func defaultSections() []sdk.ConfigSection {
	return []sdk.ConfigSection{
		{Root: pluginName, Data: wrap(sharedPrefix, `{"blackhole":{}}`)},
		{Root: routingtable.ConfigRoot, Data: `{"routing":{"table":{"lab":{"id":"100","static":{"route":{"` + sharedPrefix + `":{"blackhole":{}}}}}}}}`},
	}
}

func verifyInstanceSections(sections []sdk.ConfigSection) ([]staticRoute, error) {
	routes, _, err := verifyStaticSections(sections, routingtable.New(map[string]uint32{"lab": 100}))
	return routes, err
}

func applyInstanceSections(t *testing.T, rm *routeManager, sections ...sdk.ConfigSection) {
	t.Helper()
	routes, err := verifyInstanceSections(append(defaultSections(), sections...))
	require.NoError(t, err)
	require.NoError(t, rm.applyRoutes(routes))
}

// tableClient records the route table of each entry a forked static sends.
type tableClient struct{ installed, removed []uint32 }

func (c *tableClient) RouteInstall(_ context.Context, routes []rpc.RouteInstallEntry) (uint32, error) {
	for i := range routes {
		c.installed = append(c.installed, routes[i].TableID)
	}
	return uint32(len(routes)), nil
}

func (c *tableClient) RouteRemove(_ context.Context, routes []rpc.RouteRemoveEntry) (uint32, error) {
	for i := range routes {
		c.removed = append(c.removed, routes[i].TableID)
	}
	return uint32(len(routes)), nil
}

func (c *tableClient) Close() error { return nil }

// VALIDATES: spec-vrf-4a AC-8 and R-6 -- a route of the instance red is a path in the
// Loc-RIB of its table and nowhere else, beside the same prefix in the main table and in a
// routing table. Static writes only the route of the routing table to the data plane. The
// route is offered to redistribution with table 1001 when it is added, replayed and
// removed. `show rib static` names red in "table". A change of the table moves the route,
// and a new name with the same table changes only the row. A forked static sends the
// number of the table.
// PREVENTS: a route of a customer in the main table, a route written twice, and an entry
// with no table, which redistribution drops.
//
// MUTATION: answer r.ofMainTable() in throughLocRIB, and red goes to the backend. Answer
// the store of the main table in openStoreLocked, and 1001 is empty. Answer DefaultTableID
// in kernelTable, and nothing is announced in 1001. Drop the NetworkInstance line in
// parseRouteMap, and red goes to the backend. Use routeinstall.New in
// forkedInstanceStores, and the forked entries name 254.
func TestStaticInstanceRouteUsesItsLocRIB(t *testing.T) {
	bus := &staticRecordingBus{}
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(nil) })
	backend := &mockStaticBackend{}
	tables := locrib.NewTableSet()
	rm := newRouteManager(backend)
	rm.setLocRIB(tables.Main(), nil)
	rm.setInstanceStores(localInstanceStores(tables))

	best := func(table uint32, prefix string) (locrib.Path, bool) {
		t.Helper()
		rib := tables.Main()
		if table != ni.DefaultTableID {
			var err error
			rib, err = tables.Table(table)
			require.NoError(t, err)
		}
		return rib.Best(family.IPv4Unicast, netip.MustParsePrefix(prefix))
	}
	announced := func(table uint32) []redistevents.RouteAction {
		var actions []redistevents.RouteAction
		for _, batch := range bus.events() {
			for _, entry := range batch.Entries {
				if entry.Table == table {
					actions = append(actions, entry.Action)
				}
			}
		}
		return actions
	}
	rows := func() string {
		_, answer, err := rm.answerShowRIB(sdk.CommandInstance{}, nil)
		require.NoError(t, err)
		text, err := json.Marshal(answer)
		require.NoError(t, err)
		return string(text)
	}

	applyInstanceSections(t, rm, instanceSection("red", 1001, redRoute+","+sharedInRed))
	path, held := best(1001, redPrefix)
	require.True(t, held, "table 1001 holds no path for %s", redPrefix)
	require.Equal(t, netip.MustParseAddr("192.0.2.1"), path.NextHop)
	_, held = best(ni.DefaultTableID, redPrefix)
	require.False(t, held, "the main table holds the route of red")
	path, held = best(ni.DefaultTableID, sharedPrefix)
	require.True(t, held)
	require.Equal(t, routetype.Blackhole, path.RouteType, "the main table has the route of another table")
	path, held = best(1001, sharedPrefix)
	require.True(t, held)
	require.Equal(t, routetype.Unicast, path.RouteType)
	require.Len(t, backend.applied, 1, "static writes only the route of the routing table itself")
	require.Equal(t, uint32(100), backend.applied[0].Table)

	add, remove := redistevents.ActionAdd, redistevents.ActionRemove
	require.Equal(t, []redistevents.RouteAction{add, add}, announced(1001))
	require.Equal(t, []redistevents.RouteAction{add}, announced(ni.DefaultTableID))
	require.Empty(t, announced(100), "a route of a routing table is offered to nobody")
	bus.reset()
	rm.reemitAll(7)
	require.Equal(t, []redistevents.RouteAction{add, add}, announced(1001), "replay")
	require.Contains(t, rows(), `"table":"red"`)
	require.Contains(t, rows(), `"table-id":1001`)

	bus.reset()
	applyInstanceSections(t, rm, instanceSection("green", 1001, redRoute+","+sharedInRed))
	require.Empty(t, bus.events(), "a new name installs nothing")
	require.Contains(t, rows(), `"table":"green"`)
	require.NotContains(t, rows(), `"table":"red"`)

	applyInstanceSections(t, rm, instanceSection("green", 1002, redRoute+","+sharedInRed))
	_, held = best(1001, redPrefix)
	require.False(t, held, "the old table keeps the route")
	_, held = best(1002, redPrefix)
	require.True(t, held, "the new table does not have the route")
	require.Equal(t, []redistevents.RouteAction{remove, remove}, announced(1001))

	bus.reset()
	applyInstanceSections(t, rm, instanceSection("green", 1002, ""))
	_, held = best(1002, redPrefix)
	require.False(t, held, "the route stays after its block is gone")
	require.Equal(t, []redistevents.RouteAction{remove, remove}, announced(1002))
	_, held = best(ni.DefaultTableID, sharedPrefix)
	require.True(t, held, "the main table lost its route with the block of the instance")
	require.Len(t, backend.applied, 1)
	require.Empty(t, backend.removed)

	t.Run("forked", func(t *testing.T) {
		client := &tableClient{}
		forked := newTestRouteManager(&mockStaticBackend{})
		forked.setInstanceStores(forkedInstanceStores(t.Context(), client))
		applyInstanceSections(t, forked, instanceSection("red", 1001, redRoute))
		applyInstanceSections(t, forked, instanceSection("red", 1001, ""))
		require.Equal(t, []uint32{1001}, client.installed)
		require.Equal(t, []uint32{1001}, client.removed)
	})

	t.Run("a run with the main table alone", func(t *testing.T) {
		alone := newTestRouteManager(&mockStaticBackend{})
		applyInstanceSections(t, alone, instanceSection("red", 1001, redRoute))
		skipped := alone.skippedRoutes()
		require.Len(t, skipped, 1)
		require.Equal(t, "red", skipped[0].route.NetworkInstance)
		require.Contains(t, skipped[0].reason, errNoInstanceStores.Error())
	})

	t.Run("no table", func(t *testing.T) {
		_, err := verifyInstanceSections([]sdk.ConfigSection{instanceSection("red", 0, redRoute)})
		require.Error(t, err, "a section that states no table puts its routes in the main table")
	})

	t.Run("local", func(t *testing.T) {
		_, err := verifyInstanceSections([]sdk.ConfigSection{
			instanceSection("red", 1001, `"0.0.0.0/0":{"local":{"interface":"lo"}}`),
		})
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		require.True(t, isRefusal, "got %v", err)
		require.Equal(t, "static route 0.0.0.0/0: local action is not allowed in network instance red", refusal.Problem())
	})
}

// VALIDATES: spec-vrf-4a AC-101 -- an enabled bfd container on a next hop of an instance
// is refused, with the path of the container and the command that deletes it, also when the
// bfd block defines the profile (or when bare `bfd {}` is used). The same container in the
// main table and in a routing table is accepted.
// PREVENTS: a session in the default instance that takes a route of red away, or keeps it.
//
// MUTATION: drop the call of refuseInstanceBFD, and the container is accepted. Read only the
// first hop there, and "second hop" is accepted.
func TestStaticInstanceBFDProfileRefused(t *testing.T) {
	const monitored = `{"bfd":{"profile":"fast"}}`
	bfd := sdk.ConfigSection{Root: "bfd", Data: `{"bfd":{"profile":{"fast":{"detect-multiplier":"5"}}}}`}
	for _, tc := range []struct{ name, hops string }{
		{"one hop", `"192.0.2.254":` + monitored},
		{"bare bfd container", `"192.0.2.254":{"bfd":{}}`},
		{"second hop", `"192.0.2.253":{},"192.0.2.254":` + monitored},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := verifyInstanceSections([]sdk.ConfigSection{
				bfd, instanceSection("red", 1001, `"0.0.0.0/0":{"next":{"hop":{`+tc.hops+`}}}`),
			})
			refusal, isRefusal := errors.AsType[*opererr.Error](err)
			require.True(t, isRefusal, "got %v", err)
			const node = "network instance red static route 0.0.0.0/0 next hop 192.0.2.254 bfd"
			require.Equal(t, node+": a BFD session of a static route runs in the default instance only", refusal.Problem())
			require.Equal(t, "delete "+node, refusal.Fix())
		})
	}

	hop := `{"next":{"hop":{"192.0.2.254":` + monitored + `}}}`
	_, err := verifyInstanceSections([]sdk.ConfigSection{
		bfd,
		{Root: pluginName, Data: wrap("0.0.0.0/0", hop)},
		{Root: routingtable.ConfigRoot, Data: `{"routing":{"table":{"lab":{"id":"100","static":{"route":{"0.0.0.0/0":` + hop + `}}}}}}`},
	})
	require.NoError(t, err)
}

// VALIDATES: spec-vrf-4a step 5 -- a route of red that names an interface of blue or of the
// default instance is refused, as an interface next hop, as the interface of a hop and as
// the zone of a gateway. An interface of red is accepted.
// PREVENTS: a route that carries the packets of one customer to another.
//
// MUTATION: drop InInstance from the registration of the interfaces, and the first three
// rows are accepted. Drop it from that of the gateways, and "zone" is accepted.
func TestStaticInstanceInterfaceOutsideRefused(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	registry, err := ni.NewRegistry([]ni.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "blue", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)
	const (
		// Without the interface section Ze cannot tell the device of eth1, as for a
		// `mac match`, and red then accepts a name that no interface has.
		interfaces = "set interface ethernet eth0\nset interface ethernet eth1\nset interface ethernet eth2\n"
		route      = "network instance red static route ::/0 next "
		ofBlue     = `interface "eth2" belongs to network instance blue, not to network instance red`
		ofDefault  = `interface "eth0" is not in network instance red`
		whyOutside = "network instance red sends and receives only on its own interfaces"
	)
	for _, tc := range []struct{ name, line, member, problem string }{
		{"interface next hop", route + "interface eth2", route + "interface eth1", route + "interface eth2: " + ofBlue},
		{"interface of the default instance", route + "interface eth0", route + "interface eth1", route + "interface eth0: " + ofDefault},
		{"hop", route + "hop fe80::1 interface eth2", route + "hop fe80::1 interface eth1", route + "hop fe80::1 interface: " + ofBlue},
		{"zone", route + "hop fe80::1%eth2", route + "hop fe80::1%eth1", route + "hop fe80::1%eth2: " + ofBlue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			judge := func(line string) error {
				tree, err := config.NewSetParser(schema).Parse(interfaces + "set " + line)
				require.NoError(t, err)
				return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
			}
			refusal, isRefusal := errors.AsType[*opererr.Error](judge(tc.line))
			require.True(t, isRefusal, "want an operator refusal")
			require.Equal(t, tc.problem, refusal.Problem())
			require.Equal(t, whyOutside, refusal.Why())
			require.NoError(t, judge(tc.member))
		})
	}
}
