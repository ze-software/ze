// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- which VPP table holds a route table
// Related: tables.go -- vppChangeOf and refuseInstanceTable, which these tests drive
// Related: tables_srv6_test.go -- the same for SRv6 steering and its kept fallback

package fibvpp

import (
	"encoding/json"
	"errors"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/component/iface"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/mplsfib"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testMainTable   = 254 // the system RIB's number for the main table
	testInstanceOne = 1001
	testInstanceTwo = 1002
)

// newTableWriter is a writer over ch, opened with `fib vpp table-id` mainTable.
func newTableWriter(ch *testChannel, mainTable uint32) *fibVPP {
	source := testRouteSource(ch)
	f := newFibVPPWithMPLS(newGovppBackend(ch, mainTable, source), newGovppMPLSBackend(ch, mainTable, source))
	f.routes = source
	f.srv6TableID, f.ipTableID = mainTable, mainTable
	return f
}

// showRow is one row of `show fib vpp`. TableID is a pointer so a row that
// names no table differs from one in table 0.
type showRow struct {
	Prefix  string  `json:"prefix"`
	MPLS    bool    `json:"mpls"`
	TableID *uint32 `json:"table-id"`
}

func showRows(t *testing.T, f *fibVPP) []showRow {
	t.Helper()
	data, err := json.Marshal(f.showInstalled())
	require.NoError(t, err)
	var rows []showRow
	require.NoError(t, json.Unmarshal(data, &rows))
	return rows
}

// TestVPPMainMapsToConfiguredTable sends a route of the main table to writers
// opened with different `fib vpp table-id` values.
//
// VALIDATES: AC-9 -- route table 254 reaches the VPP table the configuration
// names, as the table of the route and of its gateway, and a configured 254 is
// VPP table 254.
// PREVENTS: 254 used as a VPP table number, so every main route misses the VPP
// table that forwards. Red before tables.go: the request named table 254.
func TestVPPMainMapsToConfiguredTable(t *testing.T) {
	for _, configured := range []uint32{0, 7, testMainTable} {
		ch := &testChannel{}
		f := newTableWriter(ch, configured)
		change := incomingChange{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/8"),
			NextHop: netip.MustParseAddr("192.0.2.1"), TableID: testMainTable}
		f.processEvent(makeBatch(change))
		change.Action = routeaction.Withdraw
		f.processEvent(makeBatch(change))

		requests := ipRouteRequests(ch, 0)
		require.Len(t, requests, 2, "table-id %d", configured)
		assert.True(t, requests[0].IsAdd)
		assert.Equal(t, configured, requests[0].Route.TableID)
		assert.Equal(t, configured, requests[0].Route.Paths[0].TableID)
		assert.False(t, requests[1].IsAdd)
		assert.Equal(t, configured, requests[1].Route.TableID)
		assert.Empty(t, f.installed)
	}
}

// TestFIBWritersRefuseTablelessEntry sends an announcement and a withdrawal that
// name no table to a writer that holds the main table's route to the prefix and
// an instance's.
//
// VALIDATES: AC-17 -- the writer sends VPP nothing for them and keeps both
// routes, reports the refused announcement to `ze show doctor`, and applies the
// entry of the same batch that names its table.
// PREVENTS: a route with no table written to, or removed from, the main table.
// Red before: the announcement reached VPP in the main table.
// TestVPPWithdrawalWithoutTableRemovesNothing covers the withdrawal of a prefix
// that one table alone holds.
func TestFIBWritersRefuseTablelessEntry(t *testing.T) {
	ch := &testChannel{}
	f := newTableWriter(ch, 7)
	f.processEvent(makeBatch(testChange()))
	require.Len(t, ch.requests, 1)

	tableless, named := testChange(), testChange()
	tableless.TableID, tableless.NextHop = 0, netip.MustParseAddr("192.0.2.9")
	named.TableID = testInstanceOne
	f.processEvent(makeBatch(tableless, named))
	require.Len(t, ch.requests, 2, "the entry that names its table is applied")
	want := map[srv6RouteKey]installedRoute{
		{prefix: named.Prefix, table: 7}:               {nextHop: "192.0.2.1"},
		{prefix: named.Prefix, table: testInstanceOne}: {nextHop: "192.0.2.1"},
	}
	assert.Equal(t, want, f.installed)

	findings := askRefusedRoutes(t, f)
	require.Len(t, findings, 1)
	assert.Equal(t, codeRouteRefused, findings[0].Code)
	assert.Contains(t, findings[0].Message, "route table 0 is not a table a route can name")

	tableless.Action = routeaction.Withdraw
	f.processEvent(makeBatch(tableless))
	assert.Len(t, ch.requests, 2, "a withdrawal without a table removes nothing")
	assert.Equal(t, want, f.installed)
}

// TestVPPWithdrawalWithoutTableRemovesNothing withdraws an ordinary route that
// one table alone holds, first with no table and then from its table.
//
// VALIDATES: AC-17 -- the writer sends VPP nothing for the first withdrawal and
// keeps the route, and the second sends one delete, in the table it names.
// PREVENTS: a withdrawal with no table taking the route of the only table that
// holds its prefix. Red before: the search found table 1001 and removed it.
func TestVPPWithdrawalWithoutTableRemovesNothing(t *testing.T) {
	ch := &testChannel{}
	f := newTableWriter(ch, 7)
	change := testChange()
	change.TableID = testInstanceOne
	f.processEvent(makeBatch(change))
	require.Len(t, ch.requests, 1)
	want := map[srv6RouteKey]installedRoute{
		{prefix: change.Prefix, table: testInstanceOne}: {nextHop: "192.0.2.1"},
	}
	require.Equal(t, want, f.installed)

	change.Action, change.TableID = routeaction.Withdraw, 0
	f.processEvent(makeBatch(change))
	assert.Len(t, ch.requests, 1, "a withdrawal without a table sends nothing")
	assert.Equal(t, want, f.installed)

	change.TableID = testInstanceOne
	f.processEvent(makeBatch(change))
	requests := ipRouteRequests(ch, 1)
	require.Len(t, requests, 1)
	assert.False(t, requests[0].IsAdd)
	assert.Equal(t, uint32(testInstanceOne), requests[0].Route.TableID)
	assert.Empty(t, f.installed)
}

// TestVPPRefusesTableNoRouteCanName sends tables outside the ones a route has.
//
// VALIDATES: the mapping refuses any other number, for the route, its gateway
// and an equal-cost member, and VPP is sent nothing.
// PREVENTS: an unknown number used as a VPP table. Red before tables.go: the
// writer programmed table 10.
func TestVPPRefusesTableNoRouteCanName(t *testing.T) {
	gateway := netip.MustParseAddr("192.0.2.1")
	base := incomingChange{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/8"),
		NextHop: gateway, TableID: testMainTable}
	route, nextHop, member := base, base, base
	route.TableID = 10
	nextHop.NextHopTableID = 2000
	member.ECMPPaths = []sysribevents.ECMPPath{{NextHop: gateway, NextHopTableID: 999}}
	for name, change := range map[string]incomingChange{"route": route, "next hop": nextHop, "member": member} {
		ch := &testChannel{}
		f := newTableWriter(ch, 7)
		f.processEvent(makeBatch(change))
		assert.Empty(t, ch.requests, name)
		assert.Empty(t, f.installed, name)
	}
}

// TestVPPPerTableRouteIdentity holds one prefix in two tables, as an IP route
// and as a labeled route, and withdraws one of each.
//
// VALIDATES: AC-9 -- the two are two routes, each withdrawal removes its own,
// and `show fib vpp` names the VPP table of every row, 0 included.
// PREVENTS: a labeled route keyed by its prefix alone, where the withdrawal in
// one table removes the other. Red before: both labeled routes went in the
// configured table and shared one row that named no table.
func TestVPPPerTableRouteIdentity(t *testing.T) {
	plain, labeled := netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("198.51.100.0/24")
	gateway := netip.MustParseAddr("192.0.2.1")
	for _, configured := range []uint32{0, 7} {
		ch := &testChannel{}
		f := newTableWriter(ch, configured)
		for _, table := range []uint32{testMainTable, testInstanceOne} {
			f.processEvent(makeBatch(
				incomingChange{Action: routeaction.Add, Prefix: plain, NextHop: gateway, TableID: table},
				incomingChange{Action: routeaction.Add, Prefix: labeled, NextHop: gateway, TableID: table, Labels: []uint32{300}},
			))
		}
		tables := make([]uint32, 0, 4)
		for _, request := range ipRouteRequests(ch, 0) {
			tables = append(tables, request.Route.TableID)
		}
		assert.Equal(t, []uint32{configured, configured, testInstanceOne, testInstanceOne}, tables)

		seen := make(map[string]int)
		rows := showRows(t, f)
		require.Len(t, rows, 4)
		for _, row := range rows {
			require.NotNil(t, row.TableID, "row %s names no table", row.Prefix)
			assert.Equal(t, row.Prefix == labeled.String(), row.MPLS)
			assert.Contains(t, []uint32{configured, testInstanceOne}, *row.TableID)
			seen[row.Prefix]++
		}
		assert.Equal(t, map[string]int{plain.String(): 2, labeled.String(): 2}, seen)

		before := len(ch.requests)
		f.processEvent(makeBatch(
			incomingChange{Action: routeaction.Withdraw, Prefix: plain, TableID: testInstanceOne},
			incomingChange{Action: routeaction.Withdraw, Prefix: labeled, TableID: testInstanceOne},
		))
		assert.Equal(t, map[ipRouteKey]uint8{
			{table: testInstanceOne, prefix: plain}:   testRouteSourceID,
			{table: testInstanceOne, prefix: labeled}: testRouteSourceID,
		}, routeDeletes(ch, before))
		for _, row := range showRows(t, f) {
			assert.Equal(t, configured, *row.TableID, "the main route of %s stays", row.Prefix)
		}
		assert.Len(t, f.installed, 1)
		assert.Len(t, f.mplsInstalled, 1)
	}
}

// requireOneAdd returns the one request ch got from index from on. It must be an
// add in table under fib-vpp's source that replaces the paths VPP holds.
func requireOneAdd(t *testing.T, ch *testChannel, from int, table uint32) *ip.IPRouteAddDelV2 {
	t.Helper()
	requests := ipRouteRequests(ch, from)
	require.Len(t, requests, 1)
	assert.True(t, requests[0].IsAdd)
	assert.False(t, requests[0].IsMultipath, "the add replaces the path list")
	assert.Equal(t, table, requests[0].Route.TableID)
	assert.Equal(t, uint8(testRouteSourceID), requests[0].Route.Src)
	return requests[0]
}

// requireRouteKind checks that the writer owns the route at key as a labeled
// route or as an IP route, and never as both.
func requireRouteKind(t *testing.T, f *fibVPP, key srv6RouteKey, labeled bool) {
	t.Helper()
	_, plain := f.installed[key]
	assert.Equal(t, !labeled, plain, "owned as an IP route")
	assert.Equal(t, labeled, f.mplsInstalled[key], "owned as a labeled route")
}

// TestVPPLabeledRouteLosesItsLabel installs a labeled route, updates it without
// a label, then withdraws it, in the main table and in an instance table.
//
// VALIDATES: the update is one add in the same VPP table and under the same FIB
// source, with one path and no label, so VPP replaces the path that pushes. The
// writer then owns an IP route, and the withdrawal is one delete. The same holds
// for a route that becomes a discard, also when BGP leaves the label on it.
// PREVENTS: VPP pushing a label the peer withdrew, or forwarding traffic that a
// blackhole must drop.
// MUTATION: let isSinglePathMPLS also answer true for an update over a route this
// writer holds as labeled, and the unlabeled updates send nothing. Without the Discards clause of
// vppChangeOf, the last two cases push label 300 again.
func TestVPPLabeledRouteLosesItsLabel(t *testing.T) {
	const configured = 7
	prefix, gateway := netip.MustParsePrefix("198.51.100.0/24"), netip.MustParseAddr("192.0.2.1")
	labels := []uint32{300}
	for name, tc := range map[string]struct {
		routeType sysribevents.RouteType
		labels    []uint32
		want      fib_types.FibPathType
	}{
		"plain":             {0, nil, fib_types.FIB_API_PATH_TYPE_NORMAL},
		"blackhole":         {sysribevents.RouteTypeBlackhole, nil, fib_types.FIB_API_PATH_TYPE_DROP},
		"unreachable":       {sysribevents.RouteTypeUnreachable, nil, fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH},
		"prohibit":          {sysribevents.RouteTypeProhibit, nil, fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT},
		"labeled blackhole": {sysribevents.RouteTypeBlackhole, labels, fib_types.FIB_API_PATH_TYPE_DROP},
		"labeled prohibit":  {sysribevents.RouteTypeProhibit, labels, fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT},
	} {
		for tableName, table := range map[string]struct{ route, vpp uint32 }{
			"main": {testMainTable, configured}, "instance": {testInstanceOne, testInstanceOne},
		} {
			t.Run(name+" in "+tableName, func(t *testing.T) {
				ch := &testChannel{}
				f := newTableWriter(ch, configured)
				key := srv6RouteKey{prefix: prefix, table: table.vpp}
				change := incomingChange{Action: routeaction.Add, Prefix: prefix, NextHop: gateway,
					TableID: table.route, Labels: labels}
				f.processEvent(makeBatch(change))
				added := requireOneAdd(t, ch, 0, table.vpp)
				require.Len(t, added.Route.Paths, 1)
				require.Equal(t, uint8(1), added.Route.Paths[0].NLabels)
				requireRouteKind(t, f, key, true)

				before := len(ch.requests)
				change.Action, change.Labels, change.RouteType = routeaction.Update, tc.labels, tc.routeType
				f.processEvent(makeBatch(change))
				replaced := requireOneAdd(t, ch, before, table.vpp)
				require.Len(t, replaced.Route.Paths, 1)
				assert.Equal(t, tc.want, replaced.Route.Paths[0].Type)
				assert.Zero(t, replaced.Route.Paths[0].NLabels)
				requireRouteKind(t, f, key, false)
				assert.Empty(t, f.routeFailures)

				before = len(ch.requests)
				f.processEvent(makeBatch(withdrawChange(prefix, table.route)))
				require.Len(t, ch.requests, before+1)
				assert.Equal(t, map[ipRouteKey]uint8{{table: table.vpp, prefix: prefix}: testRouteSourceID},
					routeDeletes(ch, before))
				assert.Empty(t, f.installed)
				assert.Empty(t, f.mplsInstalled)
			})
		}
	}
}

// TestVPPLabeledRouteBecomesAGroupAndBack moves one route from a labeled path to
// a labeled equal-cost group, back, to an unlabeled group and to a plain path.
//
// VALIDATES: each step is one add that replaces the path list with exactly the
// paths and labels of that step, the writer owns the route as one kind, and the
// withdrawal at the end is one delete.
// PREVENTS: a stale label or a stale member after a step, and a route owned as
// both kinds, which a withdrawal would leave half recorded.
// MUTATION: remove delete(f.mplsInstalled, key) from the replace case of
// applyChange, and the first group is owned as both kinds.
func TestVPPLabeledRouteBecomesAGroupAndBack(t *testing.T) {
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	first, second := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	key := srv6RouteKey{prefix: prefix, table: testInstanceOne}
	path := func(gateway netip.Addr, labels ...uint32) labeledPath {
		return labeledPath{gateway: gateway, table: testInstanceOne, labels: append([]uint32{}, labels...)}
	}
	ch := &testChannel{}
	f := newTableWriter(ch, 7)
	for _, step := range []struct {
		name    string
		labels  []uint32
		members []sysribevents.ECMPPath
		push    bool
		want    []labeledPath
	}{
		{"labeled", []uint32{300}, nil, true, []labeledPath{path(first, 300)}},
		{"labeled group", []uint32{300}, []sysribevents.ECMPPath{{NextHop: second, Labels: []uint32{400}}}, false,
			[]labeledPath{path(first, 300), path(second, 400)}},
		{"labeled again", []uint32{301}, nil, true, []labeledPath{path(first, 301)}},
		{"unlabeled group", nil, []sysribevents.ECMPPath{{NextHop: second}}, false,
			[]labeledPath{path(first), path(second)}},
		{"plain", nil, nil, false, []labeledPath{path(first)}},
	} {
		before := len(ch.requests)
		f.processEvent(makeBatch(incomingChange{Action: routeaction.Update, Prefix: prefix, NextHop: first,
			TableID: testInstanceOne, Labels: step.labels, ECMPPaths: step.members}))
		assert.Equal(t, step.want, labeledPaths(requireOneAdd(t, ch, before, testInstanceOne)), step.name)
		requireRouteKind(t, f, key, step.push)
	}
	before := len(ch.requests)
	f.processEvent(makeBatch(withdrawChange(prefix, testInstanceOne)))
	require.Len(t, ch.requests, before+1)
	assert.Len(t, routeDeletes(ch, before), 1)
	assert.Empty(t, f.installed)
	assert.Empty(t, f.mplsInstalled)
}

// TestVPPLabelLossThatFailsIsRetried has VPP refuse the unlabeled update of a
// labeled route, then announces the update again.
//
// VALIDATES: the writer still owns the labeled route VPP holds after the refusal
// and records the failure. The second update replaces the route and clears it.
// PREVENTS: a refused update that forgets the label VPP still pushes.
// MUTATION: move delete(f.mplsInstalled, key) of the replace case above the call
// that can fail, and the refused update loses the labeled route.
func TestVPPLabelLossThatFailsIsRetried(t *testing.T) {
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	key := srv6RouteKey{prefix: prefix, table: testInstanceOne}
	ch := &testChannel{}
	f := newTableWriter(ch, 7)
	change := incomingChange{Action: routeaction.Add, Prefix: prefix, NextHop: netip.MustParseAddr("192.0.2.1"),
		TableID: testInstanceOne, Labels: []uint32{300}}
	f.processEvent(makeBatch(change))
	requireRouteKind(t, f, key, true)

	change.Action, change.Labels = routeaction.Update, nil
	ch.retval = -1
	f.processEvent(makeBatch(change))
	require.Len(t, ch.requests, 2, "the update reaches VPP")
	requireRouteKind(t, f, key, true)
	require.Contains(t, f.routeFailures, key)
	assert.Equal(t, failureRefused, f.routeFailures[key].reason)

	ch.retval = 0
	f.processEvent(makeBatch(change))
	added := requireOneAdd(t, ch, 2, testInstanceOne)
	require.Len(t, added.Route.Paths, 1)
	assert.Zero(t, added.Route.Paths[0].NLabels)
	requireRouteKind(t, f, key, false)
	assert.Empty(t, f.routeFailures)
}

// TestVPPDiscardReplacesSteering turns an SRv6 route into a blackhole that still
// carries its SID.
//
// VALIDATES: VPP is sent the drop, and the steering goes.
// PREVENTS: steering that forwards the traffic a blackhole must drop.
// MUTATION: remove the Discards clause of vppChangeOf, and the steering stays.
func TestVPPDiscardReplacesSteering(t *testing.T) {
	ch := newSRv6Model(0, 7, testInstanceOne)
	f := openSRv6Writer(ch, newSRv6TestStore(t), 7)
	plain := &mockBackend{}
	f.backend = plain
	change := steerChange(steeredPrefix, testInstanceOne)
	f.processEvent(makeBatch(change))
	require.Len(t, ch.steers, 1)

	change.Action, change.RouteType = routeaction.Update, sysribevents.RouteTypeBlackhole
	f.processEvent(makeBatch(change))
	assert.Empty(t, ch.steers)
	require.Len(t, plain.richReplaces, 1)
	assert.Equal(t, sysribevents.RouteTypeBlackhole, plain.richReplaces[0].routeType)
	assert.Equal(t, uint32(testInstanceOne), plain.richReplaces[0].tableID)
}

// TestVPPRouteCountFollowsTheLabel reads the gauge of installed IP routes while
// one route loses its label and gets it back.
//
// VALIDATES: ze_fibvpp_routes_installed counts the route only while it is an IP
// route.
// PREVENTS: a gauge that stays at its old value until the next add or removal.
// MUTATION: remove either routesInstalled.Set that the replace case of
// applyChange and the install case of processMPLSChange make.
func TestVPPRouteCountFollowsTheLabel(t *testing.T) {
	reg := newFibTestRegistry()
	SetMetricsRegistry(reg)
	t.Cleanup(func() { fibVPPMetricsPtr.Store(nil) })
	f := newTableWriter(&testChannel{}, 7)
	change := testChange()
	change.Action = routeaction.Update
	for _, step := range []struct {
		labels []uint32
		want   float64
	}{{[]uint32{300}, 0}, {nil, 1}, {[]uint32{300}, 0}} {
		change.Labels = step.labels
		f.processEvent(makeBatch(change))
		assert.InDelta(t, step.want, reg.gauges["ze_fibvpp_routes_installed"].get(), 0, "labels %v", step.labels)
	}
}

// tableIfaceBackend answers one link, for paths that name a device. The
// embedded Backend is nil: the resolver calls GetLink and nothing else.
type tableIfaceBackend struct{ iface.Backend }

const (
	testDevice      = "fibvpptable0" // unique: iface.Resolve caches by name
	testDeviceIndex = 42
)

// testVPPIfaceIndices lets other tests in package fibvpp register temporary VPP
// interface indices without colliding with registerTableIface.
var testVPPIfaceIndices sync.Map

func (tableIfaceBackend) Close() error { return nil }

func (tableIfaceBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	if idx, ok := testVPPIfaceIndices.Load(name); ok {
		if vppIdx, ok := idx.(int); ok {
			return &iface.InterfaceInfo{Name: name, OsName: name, Index: vppIdx}, nil
		}
	}
	if name != testDevice {
		return nil, errors.New("no such interface")
	}
	return &iface.InterfaceInfo{Name: name, OsName: name, Index: testDeviceIndex}, nil
}

var registerTableIface = sync.OnceValue(func() error {
	return iface.RegisterBackend("vpp", func() (iface.Backend, error) { return tableIfaceBackend{}, nil })
})

// TestVPPPathTableFromNextHopTable reads the table each path reaches VPP with.
//
// VALIDATES: AC-9 -- a path with a gateway and no device names the VPP table
// of the entry's next-hop table, or of the route when it names none. A path
// with a device names the device and no table, and a discard path names none.
// The rule holds for an IP route, an equal-cost member and a labeled route.
// PREVENTS: a gateway of an instance looked up in VPP table 0, which holds none
// of that instance's routes. Red before: every path named table 0.
func TestVPPPathTableFromNextHopTable(t *testing.T) {
	require.NoError(t, registerTableIface())
	require.NoError(t, iface.LoadBackend("vpp"))
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Error(err)
		}
	})
	const configured = 7
	type path struct{ table, device uint32 }
	gateway, second := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	for name, tc := range map[string]struct {
		change incomingChange
		want   []path
	}{
		"main route": {incomingChange{NextHop: gateway, TableID: testMainTable}, []path{{configured, noInterface}}},
		"instance route": {incomingChange{NextHop: gateway, TableID: testInstanceOne},
			[]path{{testInstanceOne, noInterface}}},
		"instance route through main": {
			incomingChange{NextHop: gateway, TableID: testInstanceOne, NextHopTableID: testMainTable},
			[]path{{configured, noInterface}}},
		"main route through an instance": {
			incomingChange{NextHop: gateway, TableID: testMainTable, NextHopTableID: testInstanceOne},
			[]path{{testInstanceOne, noInterface}}},
		"gateway and device": {
			incomingChange{NextHop: gateway, Interface: testDevice, TableID: testInstanceOne, NextHopTableID: testMainTable},
			[]path{{0, testDeviceIndex}}},
		"device alone": {incomingChange{Interface: testDevice, TableID: testInstanceOne}, []path{{0, testDeviceIndex}}},
		"equal cost": {
			incomingChange{NextHop: gateway, TableID: testInstanceOne, ECMPPaths: []sysribevents.ECMPPath{
				{NextHop: second}, {NextHop: second, NextHopTableID: testMainTable},
				{NextHop: second, NextHopTableID: testInstanceTwo}, {NextHop: second, Interface: testDevice},
			}},
			[]path{{testInstanceOne, noInterface}, {testInstanceOne, noInterface}, {configured, noInterface},
				{testInstanceTwo, noInterface}, {0, testDeviceIndex}}},
		"labeled": {incomingChange{NextHop: gateway, TableID: testInstanceOne, Labels: []uint32{300}},
			[]path{{testInstanceOne, noInterface}}},
		"labeled through main": {
			incomingChange{NextHop: gateway, TableID: testInstanceOne, NextHopTableID: testMainTable, Labels: []uint32{300}},
			[]path{{configured, noInterface}}},
		"labeled with a device": {
			incomingChange{NextHop: gateway, Interface: testDevice, TableID: testInstanceOne, Labels: []uint32{300}},
			[]path{{0, testDeviceIndex}}},
	} {
		t.Run(name, func(t *testing.T) {
			ch := &testChannel{}
			f := newTableWriter(ch, configured)
			tc.change.Action, tc.change.Prefix = routeaction.Add, netip.MustParsePrefix("10.0.0.0/8")
			published := append([]sysribevents.ECMPPath(nil), tc.change.ECMPPaths...)
			f.processEvent(makeBatch(tc.change))
			requests := ipRouteRequests(ch, 0)
			require.Len(t, requests, 1)
			got := make([]path, 0, len(requests[0].Route.Paths))
			for i := range requests[0].Route.Paths {
				p := &requests[0].Route.Paths[i]
				got = append(got, path{p.TableID, p.SwIfIndex})
			}
			assert.Equal(t, tc.want, got)
			assert.Equal(t, published, append([]sysribevents.ECMPPath(nil), tc.change.ECMPPaths...),
				"the published batch is shared with other subscribers")
		})
	}

	t.Run("discard", func(t *testing.T) {
		ch := &testChannel{}
		f := newTableWriter(ch, configured)
		f.processEvent(makeBatch(incomingChange{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/8"),
			TableID: testInstanceOne, RouteType: sysribevents.RouteTypeBlackhole}))
		requests := ipRouteRequests(ch, 0)
		require.Len(t, requests, 1)
		assert.Equal(t, uint32(testInstanceOne), requests[0].Route.TableID)
		require.Len(t, requests[0].Route.Paths, 1)
		assert.Equal(t, fib_types.FIB_API_PATH_TYPE_DROP, requests[0].Route.Paths[0].Type)
		assert.Zero(t, requests[0].Route.Paths[0].TableID)
	})
}

// TestVPPLabelSwapPathNamesMainTable installs a swap and a penultimate-hop pop
// on a writer whose main table is VPP table 7.
//
// VALIDATES: AC-9 -- both stack positions of each look the gateway up in the
// configured VPP table.
// PREVENTS: a label path resolved in VPP table 0, which holds no Ze route when
// `fib vpp table-id` is set. Red before: the path named table 0.
func TestVPPLabelSwapPathNamesMainTable(t *testing.T) {
	w := newLabelWriter(t, 7)
	pop := swapEntry(101, nil)
	pop.Op = mplsfib.OpPop
	require.NoError(t, w.apply(swapEntry(100, []uint32{200}), pop))
	requests := w.routes()
	require.Len(t, requests, 4)
	for _, request := range requests {
		require.Len(t, request.MrRoute.MrPaths, 1)
		assert.Equal(t, uint32(7), request.MrRoute.MrPaths[0].TableID,
			"label %d eos %d", request.MrRoute.MrLabel, request.MrRoute.MrEos)
	}
}

// TestVPPSweepPerTableAndPrefix leaves one prefix in two VPP tables and
// announces it again in one.
//
// VALIDATES: AC-10 -- the sweep removes the leftover of the other table, and
// keeps the route this run announced.
// PREVENTS: a route announced in one table keeping a stale one in another.
// METHOD: script VPP with the leftovers, mark, announce, sweep, read the
// deletions. Red before for the main route: it was claimed in table 254.
func TestVPPSweepPerTableAndPrefix(t *testing.T) {
	prefix, other := netip.MustParsePrefix("10.1.0.0/24"), netip.MustParsePrefix("10.2.0.0/24")
	ch := &testChannel{
		ipTables: []ip.IPTable{{TableID: 0}, {TableID: testInstanceOne}},
		ipDump: []ip.IPRouteV2{
			vppRoute(0, prefix.String(), testRouteSourceID),
			vppRoute(testInstanceOne, prefix.String(), testRouteSourceID),
			vppRoute(0, other.String(), testRouteSourceID),
			vppRoute(testInstanceOne, other.String(), testRouteSourceID),
		},
	}
	f := newStaleRouteWriter(ch)
	gateway := netip.MustParseAddr("192.0.2.1")
	f.processEvent(makeBatch(
		incomingChange{Action: routeaction.Add, Prefix: prefix, NextHop: gateway, TableID: testInstanceOne},
		incomingChange{Action: routeaction.Add, Prefix: other, NextHop: gateway, TableID: testMainTable},
	))
	before := len(ch.requests)
	f.sweepStaleRoutes()
	assert.Equal(t, map[ipRouteKey]uint8{
		{table: 0, prefix: prefix}:              testRouteSourceID,
		{table: testInstanceOne, prefix: other}: testRouteSourceID,
	}, routeDeletes(ch, before))
}

// TestVPPRefusesInstanceRangeAsMainTable drives the verifier that
// `ze config validate` calls, at both ends of the range.
//
// VALIDATES: `fib vpp table-id` inside 1000..1999 is refused with its fix, and
// the numbers beside the range, and 254, are accepted.
// PREVENTS: main routes in the VPP table of a network instance. Red before:
// every number was accepted.
func TestVPPRefusesInstanceRangeAsMainTable(t *testing.T) {
	verify := func(table string) error {
		return verifyFibVPPConfig([]sdk.ConfigSection{{Root: configRoot, Data: `{"fib":{"vpp":{"table-id":"` + table + `"}}}`}})
	}
	for _, table := range []string{"0", "254", "999", "2000"} {
		assert.NoError(t, verify(table), table)
	}
	for _, table := range []string{"1000", "1500", "1999"} {
		err := verify(table)
		require.Error(t, err, table)
		assert.Contains(t, err.Error(), "fib vpp table-id "+table+" is inside 1000..1999, the range of network instance tables")
		assert.Contains(t, err.Error(), "choose a table below 1000 or above 1999")
	}
}

// TestMPLSForwardingRowsNameTheTable reads one labeled prefix from two VPP
// tables.
//
// VALIDATES: AC-30 on VPP -- each push row names its VPP table, 0 included, and
// a swap row names none.
// PREVENTS: two rows for one prefix that nothing tells apart. Red before: no
// row named a table.
func TestMPLSForwardingRowsNameTheTable(t *testing.T) {
	prefix := toVPPPrefix(netip.MustParsePrefix("198.51.100.0/24"))
	route := func(table uint32) []ip.IPRoute {
		return []ip.IPRoute{{TableID: table, Prefix: prefix, NPaths: 1,
			Paths: []fib_types.FibPath{vppPath("10.0.0.3", noInterface, 500)}}}
	}
	swap, err := labelRouteFor(labelRoute{inLabel: 200, outLabels: []uint32{201}, nextHop: netip.MustParseAddr("10.0.0.2")}, 1)
	require.NoError(t, err)
	ch := &forwardingChannel{
		ipTables: []ip.IPTable{{TableID: 0}, {TableID: testInstanceOne}},
		ipRoutes: map[uint32][]ip.IPRoute{0: route(0), testInstanceOne: route(testInstanceOne)},
	}
	ch.labelRoutes = append(ch.labelRoutes, swap)
	rows, err := readVPPForwarding(ch, 0)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	assert.Nil(t, rows[0].TableID, "a label entry is in no IP table")
	for i, want := range []uint32{0, testInstanceOne} {
		require.NotNil(t, rows[i+1].TableID)
		assert.Equal(t, want, *rows[i+1].TableID)
	}
	data, err := json.Marshal(rows[1])
	require.NoError(t, err)
	assert.Contains(t, string(data), `"table-id":0`)
}
