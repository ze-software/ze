// Design: docs/architecture/fib/fib-depth-4-srv6.md -- SRv6 steering per table, and a former main table
// Related: tables.go -- removeFormerMain, which these tests drive
// Related: tables_former_test.go -- what doctor says of steering that stays in a former main table
// Related: rfc9252_srv6_encap_red_test.go -- srModelChannel, the model of VPP's SRv6 state
// Related: routesource_test.go -- testIPDumpCtx, which answers the source and route dumps

package fibvpp

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/sr"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

var (
	steeredPrefix  = netip.MustParsePrefix("10.4.0.0/16")
	instancePrefix = netip.MustParsePrefix("10.3.0.0/16")
	steeredSID     = netip.MustParseAddr("2001:db8:5::1")
)

// ipTablesOf is what VPP answers when it holds ids for both families.
func ipTablesOf(ids ...uint32) []ip.IPTable {
	tables := make([]ip.IPTable, 0, 2*len(ids))
	for _, id := range ids {
		tables = append(tables, ip.IPTable{TableID: id}, ip.IPTable{TableID: id, IsIP6: true})
	}
	return tables
}

func newSRv6Model(tables ...uint32) *srModelChannel {
	return &srModelChannel{policies: make(map[ip_types.IP6Address]sr.SrPolicyAdd), tables: ipTablesOf(tables...)}
}

// openSRv6Writer is a writer opened with `fib vpp table-id` mainTable on the
// VPP state of ch and the records of store, as a restart opens one.
func openSRv6Writer(ch *srModelChannel, store srv6StateStore, mainTable uint32) *fibVPP {
	f := newFibVPP(&mockBackend{})
	f.mplsBackend = &mockMPLSBackend{}
	f.srv6TableID, f.ipTableID = mainTable, mainTable
	f.srv6Backend = newGovppSRv6Backend(ch, mainTable, store, defaultTestSRv6Locators())
	return f
}

func steerChange(prefix netip.Prefix, table uint32) incomingChange {
	return incomingChange{Action: routeaction.Add, Prefix: prefix, SRv6SID: steeredSID, TableID: table}
}

func withdrawChange(prefix netip.Prefix, table uint32) incomingChange {
	return incomingChange{Action: routeaction.Withdraw, Prefix: prefix, TableID: table}
}

// steering maps each steered route to the VPP table its policy looks up in.
func steering(t *testing.T, ch *srModelChannel) map[srv6RouteKey]uint32 {
	t.Helper()
	out := make(map[srv6RouteKey]uint32, len(ch.steers))
	for i := range ch.steers {
		prefix, err := fromVPPPrefix(ch.steers[i].Prefix)
		require.NoError(t, err)
		policy, held := ch.policies[ch.steers[i].BsidAddr]
		require.True(t, held)
		out[srv6RouteKey{prefix: prefix, table: ch.steers[i].TableID}] = policy.FibTable
	}
	return out
}

// forgetRouteTables rewrites every steering record as a Ze that recorded no
// route table wrote it.
func forgetRouteTables(t *testing.T, store srv6StateStore) {
	t.Helper()
	keys, err := store.ListKeys(srv6StatePrefix + "route/")
	require.NoError(t, err)
	require.NotEmpty(t, keys)
	for _, key := range keys {
		data, err := store.ReadKey(key)
		require.NoError(t, err)
		var route srv6Route
		require.NoError(t, json.Unmarshal(data, &route))
		route.RouteTable = 0
		data, err = json.Marshal(route)
		require.NoError(t, err)
		require.NotContains(t, string(data), "route-table")
		require.NoError(t, store.WriteKey(key, data))
	}
}

// TestVPPSRv6SteeringPerTable steers one prefix in three tables.
//
// VALIDATES: AC-22 -- route table 254 is steered in the configured VPP table
// and each instance in the VPP table of its number, all through one policy that
// looks up in the configured table; a withdrawal removes its own steering, and
// the policy goes with the last one.
// PREVENTS: main steered in VPP table 254, which is what the writer did before.
func TestVPPSRv6SteeringPerTable(t *testing.T) {
	ch := newSRv6Model(0, 7, testInstanceOne, testInstanceTwo)
	f := openSRv6Writer(ch, newSRv6TestStore(t), 7)
	f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable),
		steerChange(steeredPrefix, testInstanceOne), steerChange(steeredPrefix, testInstanceTwo)))
	assert.Equal(t, map[srv6RouteKey]uint32{
		{prefix: steeredPrefix, table: 7}:               7,
		{prefix: steeredPrefix, table: testInstanceOne}: 7,
		{prefix: steeredPrefix, table: testInstanceTwo}: 7,
	}, steering(t, ch))
	assert.Len(t, ch.policies, 1)

	f.processEvent(makeBatch(withdrawChange(steeredPrefix, testInstanceOne)))
	assert.Equal(t, map[srv6RouteKey]uint32{
		{prefix: steeredPrefix, table: 7}:               7,
		{prefix: steeredPrefix, table: testInstanceTwo}: 7,
	}, steering(t, ch))

	f.processEvent(makeBatch(withdrawChange(steeredPrefix, testMainTable), withdrawChange(steeredPrefix, testInstanceTwo)))
	assert.Empty(t, ch.steers)
	assert.Empty(t, ch.policies)
}

// TestVPPSRv6WithdrawalWithoutTableIsSkipped withdraws a steered prefix without
// naming its table, first when one table alone owns it, then when two do.
//
// VALIDATES: AC-17 -- the withdrawal removes nothing in either case, and the one
// that names the table removes the steering.
// PREVENTS: a search that picks a table for the message. Red before: the
// withdrawal removed the steering of the one table that owned the prefix.
func TestVPPSRv6WithdrawalWithoutTableIsSkipped(t *testing.T) {
	ch := newSRv6Model(0, 7, testInstanceOne, testInstanceTwo)
	f := openSRv6Writer(ch, newSRv6TestStore(t), 7)
	f.processEvent(makeBatch(steerChange(steeredPrefix, testInstanceOne)))
	want := map[srv6RouteKey]uint32{{prefix: steeredPrefix, table: testInstanceOne}: 7}
	require.Equal(t, want, steering(t, ch))

	f.processEvent(makeBatch(withdrawChange(steeredPrefix, 0)))
	assert.Equal(t, want, steering(t, ch))

	f.processEvent(makeBatch(steerChange(steeredPrefix, testInstanceTwo), withdrawChange(steeredPrefix, 0)))
	want[srv6RouteKey{prefix: steeredPrefix, table: testInstanceTwo}] = 7
	assert.Equal(t, want, steering(t, ch))

	f.processEvent(makeBatch(withdrawChange(steeredPrefix, testInstanceOne), withdrawChange(steeredPrefix, testInstanceTwo)))
	assert.Empty(t, ch.steers)
}

// TestVPPSRv6RefusesMissingTable steers into a table VPP does not hold, and
// into one it holds for the other address family only.
//
// VALIDATES: AC-22, R-9 -- VPP is sent no SRv6 request, and `ze show doctor`
// names the route and the missing table until the route is withdrawn.
// PREVENTS: VPP using the failed table lookup as an index. Red before: the
// writer sent the steering request.
func TestVPPSRv6RefusesMissingTable(t *testing.T) {
	ch := newSRv6Model(0, 7)
	ch.tables = append(ch.tables, ip.IPTable{TableID: testInstanceOne})
	f := openSRv6Writer(ch, newSRv6TestStore(t), 7)
	for _, tc := range []struct {
		prefix netip.Prefix
		table  uint32
		want   string
	}{
		{steeredPrefix, 1003, "VPP holds no IPv4 table 1003"},
		{netip.MustParsePrefix("2001:db8:10::/48"), testInstanceOne, "VPP holds no IPv6 table 1001"},
	} {
		f.processEvent(makeBatch(steerChange(tc.prefix, tc.table)))
		assert.Empty(t, ch.requests)
		assert.Empty(t, f.srv6Installed)
		findings := srv6DoctorFindings(f)
		require.Len(t, findings, 1)
		assert.Equal(t, codeSRv6Refused, findings[0].Code)
		assert.Contains(t, findings[0].Message, tc.prefix.String())
		assert.Contains(t, findings[0].Message, tc.want)

		f.processEvent(makeBatch(withdrawChange(tc.prefix, tc.table)))
		assert.Empty(t, srv6DoctorFindings(f))
	}
}

// TestVPPSRv6LabeledFallbackPerTable takes a labeled route of an instance to
// SRv6 and back, restarts and withdraws it.
//
// VALIDATES: AC-24 -- each step works in the VPP table of the instance, the
// restored fallback blocks no other route whatever the new table-id is, and
// the withdrawal leaves neither route nor steering nor record.
// PREVENTS: "MPLS replacement requires the configured VPP table", and a kept
// record of another table that refuses every route change. Both were red before.
func TestVPPSRv6LabeledFallbackPerTable(t *testing.T) {
	for _, reopened := range []uint32{7, 8} {
		t.Run(fmt.Sprint(reopened), func(t *testing.T) {
			ch, store := newSRv6Model(0, 7, 8, testInstanceOne), newSRv6TestStore(t)
			f := openSRv6Writer(ch, store, 7)
			labels := &mockMPLSBackend{}
			f.mplsBackend = labels
			change := incomingChange{Action: routeaction.Add, Prefix: steeredPrefix, TableID: testInstanceOne,
				NextHop: netip.MustParseAddr("192.0.2.1"), Labels: []uint32{300}}

			f.processEvent(makeBatch(change))
			require.Len(t, labels.pushes, 1)
			assert.Equal(t, uint32(testInstanceOne), labels.pushes[0].tableID)

			f.processEvent(makeBatch(steerChange(steeredPrefix, testInstanceOne)))
			key := srv6RouteKey{prefix: steeredPrefix, table: testInstanceOne}
			assert.Equal(t, map[srv6RouteKey]uint32{key: 7}, steering(t, ch))
			assert.Equal(t, []uint32{testInstanceOne}, labels.delTables)
			assert.Empty(t, f.mplsInstalled)

			change.Action = routeaction.Update
			f.processEvent(makeBatch(change))
			require.Len(t, labels.pushes, 2)
			assert.Equal(t, uint32(testInstanceOne), labels.pushes[1].tableID)
			assert.Empty(t, ch.steers)
			assert.Empty(t, srv6DoctorFindings(f))

			f = openSRv6Writer(ch, store, reopened)
			plain := &mockBackend{}
			f.backend, f.mplsBackend = plain, labels
			f.processEvent(makeBatch(incomingChange{Action: routeaction.Add, Prefix: instancePrefix,
				NextHop: netip.MustParseAddr("192.0.2.1"), TableID: testMainTable}))
			assert.Len(t, plain.adds, 1, "a kept fallback of another table blocks no route")
			assert.True(t, f.mplsInstalled[key])

			f.processEvent(makeBatch(withdrawChange(steeredPrefix, testInstanceOne)))
			assert.Equal(t, []uint32{testInstanceOne, testInstanceOne}, labels.delTables)
			assert.Empty(t, f.mplsInstalled)
			assert.Empty(t, ch.steers)
			keys, err := store.ListKeys(srv6StatePrefix)
			require.NoError(t, err)
			assert.Empty(t, keys)
		})
	}
}

// labeledPath is what VPP is sent for one path of a labeled route.
type labeledPath struct {
	gateway netip.Addr
	table   uint32
	labels  []uint32
}

func labeledPaths(req *ip.IPRouteAddDelV2) []labeledPath {
	paths := make([]labeledPath, 0, len(req.Route.Paths))
	for i := range req.Route.Paths {
		path := &req.Route.Paths[i]
		labels := make([]uint32, 0, path.NLabels)
		for _, label := range path.LabelStack[:path.NLabels] {
			labels = append(labels, label.Label)
		}
		paths = append(paths, labeledPath{
			gateway: netip.AddrFrom4(path.Nh.Address.GetIP4()), table: path.TableID, labels: labels})
	}
	return paths
}

// TestVPPSRv6ToLabeledECMPKeepsEveryPath turns an SRv6 route into a labeled
// route of three equal-cost paths, restarts and withdraws it.
//
// VALIDATES: AC-24 -- VPP is sent one route with every member and its own
// labels before the steering goes, the kept record is the one of an IP route,
// and the withdrawal after the restart removes one route from the same table.
// PREVENTS: the replacement keeping the first path alone. Red when
// singlePathPush looks at the labels and not at the members.
func TestVPPSRv6ToLabeledECMPKeepsEveryPath(t *testing.T) {
	ch, store, routes := newSRv6Model(0, 7, testInstanceOne), newSRv6TestStore(t), &testChannel{}
	open := func() *fibVPP {
		f, source := openSRv6Writer(ch, store, 7), testRouteSource(routes)
		f.backend, f.mplsBackend = newGovppBackend(routes, 7, source), newGovppMPLSBackend(routes, 7, source)
		return f
	}
	key := srv6RouteKey{prefix: steeredPrefix, table: testInstanceOne}
	f := open()
	f.processEvent(makeBatch(steerChange(steeredPrefix, testInstanceOne)))
	require.Equal(t, map[srv6RouteKey]uint32{key: 7}, steering(t, ch))
	require.Empty(t, ipRouteRequests(routes, 0))

	hops := []netip.Addr{netip.MustParseAddr("192.0.2.11"), netip.MustParseAddr("192.0.2.12"), netip.MustParseAddr("192.0.2.13")}
	f.processEvent(makeBatch(incomingChange{
		Action: routeaction.Update, Prefix: steeredPrefix, TableID: testInstanceOne,
		NextHop: hops[0], Weight: 1, Labels: []uint32{100, 101},
		ECMPPaths: []sysribevents.ECMPPath{
			{NextHop: hops[1], Weight: 1, Labels: []uint32{200}},
			{NextHop: hops[2], Weight: 1, Labels: []uint32{300}},
		},
	}))
	added := ipRouteRequests(routes, 0)
	require.Len(t, added, 1)
	assert.True(t, added[0].IsAdd)
	assert.Equal(t, uint32(testInstanceOne), added[0].Route.TableID)
	assert.Equal(t, uint8(3), added[0].Route.NPaths)
	assert.Equal(t, []labeledPath{
		{gateway: hops[0], table: testInstanceOne, labels: []uint32{100, 101}},
		{gateway: hops[1], table: testInstanceOne, labels: []uint32{200}},
		{gateway: hops[2], table: testInstanceOne, labels: []uint32{300}},
	}, labeledPaths(added[0]))
	assert.Empty(t, ch.steers)
	assert.Empty(t, srv6DoctorFindings(f))

	f = open()
	require.NoError(t, f.restoreSRv6())
	assert.Contains(t, f.installed, key, "the kept record is the one of an IP route")
	assert.Empty(t, f.mplsInstalled)
	before := len(routes.requests)
	f.processEvent(makeBatch(withdrawChange(steeredPrefix, testInstanceOne)))
	removed := ipRouteRequests(routes, before)
	require.Len(t, removed, 1)
	assert.False(t, removed[0].IsAdd)
	assert.Equal(t, uint32(testInstanceOne), removed[0].Route.TableID)
	keys, err := store.ListKeys(srv6StatePrefix)
	require.NoError(t, err)
	assert.Empty(t, keys)
}

// TestVPPSRv6FormerMainTableIsCleaned restarts with another table-id over the
// steering an earlier writer left.
//
// VALIDATES: AC-25, R-10, R-12, R-13 -- the next main change of a prefix
// removes the main table's steering from its former VPP table, after the new
// steering is in place, and never the steering of an instance.
// PREVENTS: traffic captured by steering in a table main left, and an instance
// losing its steering because its VPP table was main's once.
func TestVPPSRv6FormerMainTableIsCleaned(t *testing.T) {
	const current = 7
	for _, former := range []uint32{0, 1500} {
		for _, announce := range []bool{true, false} {
			t.Run(fmt.Sprintf("former %d announce %t", former, announce), func(t *testing.T) {
				ch, store := newSRv6Model(0, current, testInstanceOne, 1500), newSRv6TestStore(t)
				f := openSRv6Writer(ch, store, former)
				f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable), steerChange(instancePrefix, testInstanceOne)))
				old := srv6RouteKey{prefix: steeredPrefix, table: former}
				instance := srv6RouteKey{prefix: instancePrefix, table: testInstanceOne}
				require.Equal(t, map[srv6RouteKey]uint32{old: former, instance: former}, steering(t, ch))
				if former == 1500 {
					// A Ze that recorded no route table left only main steering.
					f.processEvent(makeBatch(withdrawChange(instancePrefix, testInstanceOne)))
					forgetRouteTables(t, store)
					f = openSRv6Writer(ch, store, former)
					f.processEvent(makeBatch(steerChange(instancePrefix, testInstanceOne)))
				}

				f = openSRv6Writer(ch, store, current)
				if !announce {
					f.processEvent(makeBatch(withdrawChange(steeredPrefix, testMainTable)))
					assert.Equal(t, map[srv6RouteKey]uint32{instance: former}, steering(t, ch))
					return
				}
				ch.fail = "sr_steering_add_del"
				f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
				assert.Equal(t, map[srv6RouteKey]uint32{old: former, instance: former}, steering(t, ch),
					"the former steering stays until the new one is in place")

				f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
				renewed := srv6RouteKey{prefix: steeredPrefix, table: current}
				assert.Equal(t, map[srv6RouteKey]uint32{renewed: current, instance: former}, steering(t, ch))
				assert.Empty(t, srv6DoctorFindings(f))

				before := len(ch.requests)
				f.processEvent(makeBatch(steerChange(instancePrefix, testInstanceOne)))
				assert.Equal(t, map[srv6RouteKey]uint32{renewed: current, instance: current}, steering(t, ch))
				assert.Equal(t, []string{"sr_steering_add_del", "sr_policy_del"}, ch.requests[before:],
					"the steering moves in one request, then the old policy goes")
				assert.Len(t, ch.policies, 1)
			})
		}
	}

	t.Run("an instance takes the steering over", func(t *testing.T) {
		ch, store := newSRv6Model(0, current, 1500), newSRv6TestStore(t)
		f := openSRv6Writer(ch, store, current)
		f.processEvent(makeBatch(steerChange(steeredPrefix, 1500)))
		forgetRouteTables(t, store)

		f = openSRv6Writer(ch, store, current)
		before := len(ch.requests)
		f.processEvent(makeBatch(steerChange(steeredPrefix, 1500)))
		assert.Len(t, ch.requests, before, "SID and policy are the same, so VPP is sent nothing")

		f = openSRv6Writer(ch, store, current)
		f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
		assert.Equal(t, map[srv6RouteKey]uint32{
			{prefix: steeredPrefix, table: 1500}:    current,
			{prefix: steeredPrefix, table: current}: current,
		}, steering(t, ch))
	})

	t.Run("table 0 without steering is not the configured table", func(t *testing.T) {
		ch := newSRv6Model(0, current)
		f := openSRv6Writer(ch, newSRv6TestStore(t), current)
		f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
		require.NoError(t, f.srv6Backend.delSRv6Steer(steeredPrefix, 0))
		assert.Equal(t, map[srv6RouteKey]uint32{{prefix: steeredPrefix, table: current}: current}, steering(t, ch))
	})

	t.Run("a kept fallback goes with the steering", func(t *testing.T) {
		ch, store := newSRv6Model(0, current), newSRv6TestStore(t)
		seed := newGovppSRv6Backend(ch, 0, store, defaultTestSRv6Locators())
		require.NoError(t, seed.restore())
		require.NoError(t, seed.saveFallback(&srv6Fallback{Prefix: steeredPrefix, NextHop: "192.0.2.1", MPLS: true, Confirmed: true}))
		f := openSRv6Writer(ch, store, current)
		labels := &mockMPLSBackend{}
		f.mplsBackend = labels
		f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
		assert.Equal(t, []uint32{0}, labels.delTables)
		assert.Empty(t, f.mplsInstalled)
		keys, err := store.ListKeys(srv6StatePrefix)
		require.NoError(t, err)
		assert.NotContains(t, strings.Join(keys, " "), "fallback/")
	})
}

// steeringSourceName is what sourceOrderModel calls the source of SRv6 steering.
const steeringSourceName = "SR"

// sourceOrderModel is a VPP that chooses between the sources of a prefix: the
// lowest priority wins, and between equal ones the source registered first. It
// holds SRv6 state as srModelChannel does. It notes who forwards watched after
// each request it carried out. NOT safe for concurrent use.
type sourceOrderModel struct {
	*srModelChannel
	sources []fib.FibSource // in the order they were registered
	routes  map[ipRouteKey]ip.IPRouteV2
	watched netip.Prefix
	winners []string
}

// newSourceOrderModel is a VPP after its start, before Ze connects.
func newSourceOrderModel(watched netip.Prefix) *sourceOrderModel {
	return &sourceOrderModel{
		srModelChannel: newSRv6Model(0),
		sources:        []fib.FibSource{{ID: 9, Name: steeringSourceName, Priority: 0x10}},
		routes:         make(map[ipRouteKey]ip.IPRouteV2),
		watched:        watched,
	}
}

// winner names the source that forwards the watched prefix, or "none".
func (m *sourceOrderModel) winner() string {
	best := fib.FibSource{Name: "none"}
	found := false
	for _, source := range m.sources {
		if !m.contributes(source) {
			continue
		}
		if !found || source.Priority < best.Priority {
			best, found = source, true
		}
	}
	return best.Name
}

func (m *sourceOrderModel) contributes(source fib.FibSource) bool {
	if source.Name == steeringSourceName {
		return m.steered()
	}
	route, held := m.routes[ipRouteKey{prefix: m.watched}]
	return held && route.Src == source.ID
}

func (m *sourceOrderModel) steered() bool {
	for i := range m.steers {
		if prefix, err := fromVPPPrefix(m.steers[i].Prefix); err == nil && prefix == m.watched {
			return true
		}
	}
	return false
}

func (m *sourceOrderModel) SendRequest(msg api.Message) api.RequestCtx {
	return &sourceOrderRequest{model: m, msg: msg}
}

func (m *sourceOrderModel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	switch msg.(type) {
	case *fib.FibSourceDump, *ip.IPRouteV2Dump:
		held := &testChannel{fibSources: m.sources}
		for _, route := range m.routes {
			held.ipDump = append(held.ipDump, route)
		}
		return &testIPDumpCtx{ch: held, msg: msg}
	}
	return m.srModelChannel.SendMultiRequest(msg)
}

type sourceOrderRequest struct {
	model *sourceOrderModel
	msg   api.Message
}

func (r *sourceOrderRequest) ReceiveReply(reply api.Message) error {
	m := r.model
	defer func() { m.winners = append(m.winners, m.winner()) }()
	switch request := r.msg.(type) {
	case *fib.FibSourceAdd:
		out, ok := reply.(*fib.FibSourceAddReply)
		if !ok {
			return fmt.Errorf("source add reply mismatch: %T", reply)
		}
		out.ID = testRouteSourceID
		m.sources = append(m.sources, fib.FibSource{ID: out.ID, Name: request.Src.Name, Priority: request.Src.Priority})
		return nil
	case *ip.IPRouteAddDelV2:
		prefix, err := fromVPPPrefix(request.Route.Prefix)
		if err != nil {
			return err
		}
		key := ipRouteKey{table: request.Route.TableID, prefix: prefix}
		if request.IsAdd {
			m.routes[key] = request.Route
		} else {
			delete(m.routes, key)
		}
		return nil
	}
	return m.srModelChannel.SendRequest(r.msg).ReceiveReply(reply)
}

// TestVPPSRv6SteeringStaysAheadOfIPRoute takes a prefix from an IP route to SRv6
// steering and back, and steers it after a restart that left the IP route behind.
//
// VALIDATES: AC-22 -- in each request of a change the prefix goes by the old
// route or by the new one, steering forwards for as long as VPP holds it, and a
// leftover IP route takes no packet from it.
// PREVENTS: service traffic without its SRv6 header.
// METHOD: the writer the plugin opens, on a VPP that orders the sources by the
// priority Ze registered. Red with fibSourcePriority 0x0f.
func TestVPPSRv6SteeringStaysAheadOfIPRoute(t *testing.T) {
	open := func(t *testing.T, vpp *sourceOrderModel) *fibVPP {
		t.Helper()
		f, err := openFibVPPWriterOn(newWriterChannel(vpp, stillConnected), 0, newSRv6TestStore(t), defaultTestSRv6Locators())
		require.NoError(t, err)
		return f
	}
	announce := func(t *testing.T, vpp *sourceOrderModel, f *fibVPP, change incomingChange) []string {
		t.Helper()
		vpp.winners = nil
		f.processEvent(makeBatch(change))
		require.NotEmpty(t, vpp.winners, "the change reached VPP")
		return slices.Compact(vpp.winners)
	}
	plain, steer := mainRoute(routeaction.Update, steeredPrefix.String()), steerChange(steeredPrefix, testMainTable)

	t.Run("both directions of the change", func(t *testing.T) {
		vpp := newSourceOrderModel(steeredPrefix)
		f := open(t, vpp)
		assert.Equal(t, []string{fibSourceName}, announce(t, vpp, f, plain))

		vpp.winners = nil
		f.processEvent(makeBatch(steer))
		steered := slices.Index(vpp.winners, steeringSourceName)
		require.GreaterOrEqual(t, steered, 0, "steering forwards")
		require.Equal(t, 1, steered, "it forwards from the request that adds it, right after the one of its policy")
		assert.Equal(t, []string{fibSourceName, steeringSourceName}, slices.Compact(vpp.winners))

		vpp.winners = nil
		f.processEvent(makeBatch(plain))
		require.NotEmpty(t, vpp.winners)
		assert.Equal(t, steeringSourceName, vpp.winners[0], "the IP route is added beneath steering")
		assert.Equal(t, []string{steeringSourceName, fibSourceName}, slices.Compact(vpp.winners))
	})

	t.Run("a leftover after a restart", func(t *testing.T) {
		vpp := newSourceOrderModel(steeredPrefix)
		announce(t, vpp, open(t, vpp), plain)

		f := open(t, vpp)
		require.Equal(t, fibSourceName, vpp.winner(), "the leftover still forwards")
		announce(t, vpp, f, steer)
		require.Contains(t, vpp.routes, ipRouteKey{prefix: steeredPrefix}, "the leftover is still in VPP")
		assert.Equal(t, steeringSourceName, vpp.winner())
		f.sweepStaleRoutes()
		assert.Empty(t, vpp.routes)
		assert.Equal(t, steeringSourceName, vpp.winner())
	})
}
