// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the stale IP route sweep, unit tests
//
// The stale IP route sweep (routesource.go) driven through the testChannel
// fake: VPP's tables are scripted as a set of routes, each carrying the FIB
// source that added it, and the fake lists only the routes of the source a
// dump names, as VPP's fib_table_walk_w_src does. No real VPP daemon is used.
package fibvpp

import (
	"errors"
	"fmt"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// fibSourceAPI is FIB_SOURCE_API's id, the source ip_route_add_del (v1)
// adds under: another binary-API client's routes carry it.
const fibSourceAPI = 3

// testIPDumpCtx answers an IPTableDump, an IPRouteV2Dump or a FibSourceDump
// from the channel, one entry per reply, then the end of the dump.
type testIPDumpCtx struct {
	ch    *testChannel
	msg   api.Message
	index int
	rows  []ip.IPRouteV2 // the routes an IPRouteV2Dump lists, filtered once
	ready bool
}

func (r *testIPDumpCtx) ReceiveReply(reply api.Message) (bool, error) {
	if r.ch.sendErr != nil {
		return false, r.ch.sendErr
	}
	switch req := r.msg.(type) {
	case *ip.IPTableDump:
		details, ok := reply.(*ip.IPTableDetails)
		if !ok {
			return false, fmt.Errorf("IPTableDump reply decoded into %T", reply)
		}
		if r.index == len(r.ch.ipTables) {
			return true, nil
		}
		details.Table = r.ch.ipTables[r.index]
		r.index++
		return false, nil
	case *fib.FibSourceDump:
		details, ok := reply.(*fib.FibSourceDetails)
		if !ok {
			return false, fmt.Errorf("FibSourceDump reply decoded into %T", reply)
		}
		if r.index == len(r.ch.fibSources) {
			return true, nil
		}
		details.Src = r.ch.fibSources[r.index]
		r.index++
		return false, nil
	case *ip.IPRouteV2Dump:
		if r.ch.ipDumpErr != nil {
			return false, r.ch.ipDumpErr
		}
		details, ok := reply.(*ip.IPRouteV2Details)
		if !ok {
			return false, fmt.Errorf("IPRouteV2Dump reply decoded into %T", reply)
		}
		if !r.ready {
			r.rows = routesOfSource(r.ch.ipDump, req)
			r.ready = true
		}
		if r.index == len(r.rows) {
			return true, nil
		}
		details.Route = r.rows[r.index]
		if prefix, err := fromVPPPrefix(details.Route.Prefix); err == nil {
			if best, ahead := r.ch.bestSource[prefix]; ahead {
				details.Route.Src = best
			}
		}
		r.index++
		return false, nil
	}
	return false, fmt.Errorf("testChannel serves no dump of %T", r.msg)
}

// routesOfSource is what VPP lists for req: the routes of req's table and
// family, only those of req.Src when it is set.
func routesOfSource(all []ip.IPRouteV2, req *ip.IPRouteV2Dump) []ip.IPRouteV2 {
	var rows []ip.IPRouteV2
	for _, route := range all {
		if route.TableID != req.Table.TableID {
			continue
		}
		prefix, err := fromVPPPrefix(route.Prefix)
		if err != nil {
			continue
		}
		if prefix.Addr().Is6() != req.Table.IsIP6 {
			continue
		}
		if req.Src != 0 && route.Src != req.Src {
			continue
		}
		rows = append(rows, route)
	}
	return rows
}

// vppRoute is one scripted VPP route of source src.
func vppRoute(table uint32, prefix string, src uint8) ip.IPRouteV2 {
	return ip.IPRouteV2{TableID: table, Prefix: toVPPPrefix(netip.MustParsePrefix(prefix)), Src: src}
}

// bothFamilies is VPP's default IP tables plus table 5, both families.
func bothFamilies() []ip.IPTable {
	return []ip.IPTable{
		{TableID: 0}, {TableID: 0, IsIP6: true}, {TableID: 5}, {TableID: 5, IsIP6: true},
	}
}

// routeDeletes lists the IPRouteAddDelV2 deletions sent from index from on,
// each with the FIB source it named.
func routeDeletes(ch *testChannel, from int) map[ipRouteKey]uint8 {
	out := make(map[ipRouteKey]uint8)
	for _, m := range ch.requests[from:] {
		req, ok := m.(*ip.IPRouteAddDelV2)
		if !ok || req.IsAdd {
			continue
		}
		prefix, err := fromVPPPrefix(req.Route.Prefix)
		if err != nil {
			continue
		}
		out[ipRouteKey{table: req.Route.TableID, prefix: prefix}] = req.Route.Src
	}
	return out
}

// newStaleRouteWriter is a writer over ch whose IP and MPLS backends share
// fib-vpp's FIB source, marked against what ch scripts, as openFibVPPWriter
// builds it.
func newStaleRouteWriter(ch *testChannel) *fibVPP {
	source := testRouteSource(ch)
	source.markStale()
	f := newFibVPPWithMPLS(newGovppBackend(ch, 0, source), newGovppMPLSBackend(ch, 0, source))
	f.routes = source
	return f
}

func staleKey(table uint32, prefix string) ipRouteKey {
	return ipRouteKey{table: table, prefix: netip.MustParsePrefix(prefix)}
}

// TestFibVPPSweepRemovesStaleIPRoutes proves the routes a previous run left
// under fib-vpp's FIB source, in every table and both families, are removed
// by the sweep, each under that source only, while a route this run
// re-announced (a plain route and a labeled push) and every route of another
// source stay.
//
// VALIDATES: journal guard-added-to-one-half-of-a-pair.md 2026-11-11, AC-15
// backend parity -- fib-vpp sweeps stale IP routes and labeled pushes as
// fib-kernel's startupSweep and sweepStale do.
// METHOD: script VPP with five routes of fib-vpp's source and two of
// FIB_SOURCE_API (one on a prefix fib-vpp also left), mark, re-announce two,
// sweep, read the deletions.
func TestFibVPPSweepRemovesStaleIPRoutes(t *testing.T) {
	ch := &testChannel{ipTables: bothFamilies(), ipDump: []ip.IPRouteV2{
		vppRoute(0, "10.1.0.0/24", testRouteSourceID),
		vppRoute(0, "10.2.0.0/24", testRouteSourceID),
		vppRoute(0, "10.3.0.0/24", testRouteSourceID),
		vppRoute(0, "2001:db8:1::/48", testRouteSourceID),
		vppRoute(5, "10.5.0.0/24", testRouteSourceID),
		vppRoute(0, "10.9.0.0/24", fibSourceAPI),
		vppRoute(0, "10.1.0.0/24", fibSourceAPI),
	}}
	f := newStaleRouteWriter(ch)

	var walked []ip.IPTable
	for _, m := range ch.requests {
		if d, ok := m.(*ip.IPRouteV2Dump); ok {
			assert.Equal(t, uint8(everySource), d.Src, "VPP hides a leftover under another source from a dump of one")
			walked = append(walked, d.Table)
		}
	}
	assert.Equal(t, bothFamilies(), walked, "VPP stops forwarding for each walk, so a table is walked once")

	f.processEvent(makeBatch(
		incomingChange{TableID: testMainTable, Action: routeaction.Update, Prefix: netip.MustParsePrefix("10.2.0.0/24"),
			NextHop: netip.MustParseAddr("192.0.2.1")},
		incomingChange{TableID: testMainTable, Action: routeaction.Update, Prefix: netip.MustParsePrefix("10.3.0.0/24"),
			NextHop: netip.MustParseAddr("192.0.2.1"), Labels: []uint32{100}},
	))

	before := len(ch.requests)
	f.sweepStaleRoutes()
	deletes := routeDeletes(ch, before)
	assert.Equal(t, map[ipRouteKey]uint8{
		staleKey(0, "10.1.0.0/24"):     testRouteSourceID,
		staleKey(0, "2001:db8:1::/48"): testRouteSourceID,
		staleKey(5, "10.5.0.0/24"):     testRouteSourceID,
	}, deletes, "only the unclaimed leftovers are removed, each under fib-vpp's source alone")
	assert.NotContains(t, deletes, staleKey(0, "10.9.0.0/24"), "another source's route is never touched")
	assert.Empty(t, staleRouteDoctorFindings(f, nil), "a sweep VPP accepted leaves nothing to report")

	before = len(ch.requests)
	f.sweepStaleRoutes()
	assert.Empty(t, routeDeletes(ch, before), "a second sweep finds nothing left to remove")
}

// TestFibVPPSweepSparesRouteWithdrawnAfterMark proves a route this run
// installed and withdrew again between the mark and the sweep is this run's:
// the sweep does not remove it a second time, so VPP is not asked to delete
// what is gone and no false finding follows.
//
// VALIDATES: the sweep never acts on a route this run decided.
// METHOD: mark with 10.1.0.0/24 left, install then withdraw it, sweep.
func TestFibVPPSweepSparesRouteWithdrawnAfterMark(t *testing.T) {
	ch := &testChannel{ipTables: bothFamilies(), ipDump: []ip.IPRouteV2{vppRoute(0, "10.1.0.0/24", testRouteSourceID)}}
	f := newStaleRouteWriter(ch)
	prefix := netip.MustParsePrefix("10.1.0.0/24")
	for _, action := range []routeaction.Action{routeaction.Update, routeaction.Withdraw} {
		f.processEvent(makeBatch(incomingChange{TableID: testMainTable, Action: action, Prefix: prefix, NextHop: netip.MustParseAddr("192.0.2.1")}))
	}
	before := len(ch.requests)
	f.sweepStaleRoutes()
	assert.Empty(t, routeDeletes(ch, before))
}

// TestFibVPPStaleRouteDumpFailureReachesDoctor proves IP tables that cannot
// be read when the writer opens are reported by fib-vpp-stale-routes with
// the code and the fix command, and that the sweep then removes nothing: a
// partial mark is never acted on.
//
// VALIDATES: a sweep that cannot run says so through doctor.
// METHOD: fail the route dump, mark, sweep, read the findings.
func TestFibVPPStaleRouteDumpFailureReachesDoctor(t *testing.T) {
	ch := &testChannel{ipTables: bothFamilies(), ipDump: []ip.IPRouteV2{vppRoute(0, "10.1.0.0/24", testRouteSourceID)},
		ipDumpErr: errors.New("VPP API timeout")}
	f := newStaleRouteWriter(ch)

	before := len(ch.requests)
	f.sweepStaleRoutes()
	assert.Empty(t, routeDeletes(ch, before), "nothing is removed from a table that was not read")

	findings, err := answerDoctorCheck(staleRoutesCheckName, f, nil)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeStaleRoute, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
	assert.Contains(t, findings[0].Message, "VPP API timeout")
	assert.Equal(t, staleRouteFix(), findings[0].Fix)
}

// TestFibVPPStaleRouteRefusalReachesDoctor proves a leftover VPP refuses to
// remove is named, with VPP's answer, by fib-vpp-stale-routes, while the
// others are removed; a later install of that prefix clears the finding.
//
// VALIDATES: a route the sweep cannot remove is reported through doctor.
// METHOD: refuse the delete of one of two leftovers, sweep, read the
// findings, re-install the prefix, read them again.
func TestFibVPPStaleRouteRefusalReachesDoctor(t *testing.T) {
	ch := &testChannel{ipTables: bothFamilies(), ipDump: []ip.IPRouteV2{
		vppRoute(0, "10.1.0.0/24", testRouteSourceID),
		vppRoute(0, "10.2.0.0/24", testRouteSourceID),
	}, delRetval: map[netip.Prefix]int32{netip.MustParsePrefix("10.1.0.0/24"): -6}}
	f := newStaleRouteWriter(ch)

	before := len(ch.requests)
	f.sweepStaleRoutes()
	assert.Len(t, routeDeletes(ch, before), 2, "both leftovers are asked for")

	findings := staleRouteDoctorFindings(f, nil)
	require.Len(t, findings, 1)
	assert.Equal(t, codeStaleRoute, findings[0].Code)
	assert.Contains(t, findings[0].Message, "10.1.0.0/24")
	assert.Contains(t, findings[0].Message, "retval=-6")

	f.processEvent(makeBatch(incomingChange{TableID: testMainTable, Action: routeaction.Update,
		Prefix: netip.MustParsePrefix("10.1.0.0/24"), NextHop: netip.MustParseAddr("192.0.2.1")}))
	assert.Empty(t, staleRouteDoctorFindings(f, nil), "the route is this run's once it is installed")
}

// TestOpenRouteSourceFindsOrAddsSource proves the writer reuses the FIB
// source a previous run registered with VPP, registers it with fibSourcePriority
// when VPP holds none, and that a refusal stops the writer and is
// reported by fib-vpp-stale-routes while no writer exists.
//
// VALIDATES: ownership is the FIB source, shared across Ze runs on one VPP.
// METHOD: openRouteSource over three scripted channels.
func TestOpenRouteSourceFindsOrAddsSource(t *testing.T) {
	held := &testChannel{fibSources: []fib.FibSource{
		{ID: 3, Name: "API"}, {ID: 31, Name: fibSourceName}, {ID: 32, Name: "lcp-rt"},
	}}
	source, err := openRouteSource(held)
	require.NoError(t, err)
	assert.Equal(t, uint8(31), source.id)
	for _, m := range held.requests {
		_, added := m.(*fib.FibSourceAdd)
		assert.False(t, added, "a source VPP holds is not registered again")
	}

	fresh := &testChannel{fibSourceAddID: 33}
	source, err = openRouteSource(fresh)
	require.NoError(t, err)
	assert.Equal(t, uint8(33), source.id)
	add, ok := fresh.lastRequest.(*fib.FibSourceAdd)
	require.True(t, ok, "got %T", fresh.lastRequest)
	assert.Equal(t, fibSourceName, add.Src.Name)
	assert.Equal(t, uint8(fibSourcePriority), add.Src.Priority)

	refused := &testChannel{retval: -1}
	_, err = openRouteSource(refused)
	require.ErrorIs(t, err, errFibSource)
	findings, err := answerDoctorCheck(staleRoutesCheckName, nil, err)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeStaleRoute, findings[0].Code)
	assert.Equal(t, staleRouteFix(), findings[0].Fix)

	findings, err = answerDoctorCheck(staleRoutesCheckName, nil, errFibVPPNoConnector)
	require.NoError(t, err)
	assert.Empty(t, findings, "an unreachable VPP is the vpp component's finding")
}

// TestFibRefusalIsNotUncertain has VPP refuse, or not answer, the IP route that
// replaces SRv6 steering, and sends another route after it.
//
// VALIDATES: AC-15 -- a refusal leaves no doubt, so later changes go on. A
// missing answer still blocks them.
// PREVENTS: one refused route stopping every later route until Ze restarts.
func TestFibRefusalIsNotUncertain(t *testing.T) {
	later := mainRoute(routeaction.Add, "10.9.0.0/24")
	for name, tc := range map[string]struct {
		answer    func(ch *testChannel)
		uncertain bool
	}{
		"refused":    {func(ch *testChannel) { ch.retval = -6 }, false},
		"unanswered": {func(ch *testChannel) { ch.sendErr = core.ErrReplyTimeout }, true},
	} {
		t.Run(name, func(t *testing.T) {
			ch := &testChannel{}
			f := openSRv6Writer(newSRv6Model(), &srRPCBoundedStore{files: make(map[string][]byte)}, 0)
			f.backend = newGovppBackend(ch, 0, testRouteSource(ch))
			f.processEvent(makeBatch(steerChange(steeredPrefix, testMainTable)))
			key := srv6RouteKey{prefix: steeredPrefix}
			require.True(t, f.srv6Installed[key], "the fixture steers the prefix")

			tc.answer(ch)
			f.processEvent(makeBatch(mainRoute(routeaction.Update, steeredPrefix.String())))
			refusal := f.srv6Refusals[key].err
			require.Error(t, refusal)
			assert.Equal(t, tc.uncertain, errors.Is(refusal, errVPPMutationUncertain))

			ch.retval, ch.sendErr = 0, nil
			f.processEvent(makeBatch(later))
			_, installed := f.installed[srv6RouteKey{prefix: later.Prefix}]
			assert.Equal(t, !tc.uncertain, installed)
		})
	}
}

// TestSweepKeepsWantedRouteThatFailed replays one of two leftovers, has that
// install fail in each way it can, and sweeps.
//
// VALIDATES: AC-15 -- the sweep keeps the leftover the system RIB still wants
// and removes the other. The withdrawal of the kept route is tried, reported
// while it fails, and forgotten once it succeeds.
// PREVENTS: the sweep taking away the only version of a route that forwards.
func TestSweepKeepsWantedRouteThatFailed(t *testing.T) {
	const wanted, unwanted = "10.1.0.0/24", "10.2.0.0/24"
	prefix := netip.MustParsePrefix(wanted)
	noDevice := mainRoute(routeaction.Add, wanted)
	noDevice.Interface = "ze-no-such-device"
	for name, tc := range map[string]struct {
		ch     *testChannel
		change incomingChange
		reason failureReason
	}{
		"unanswered":      {&testChannel{silent: map[netip.Prefix]bool{prefix: true}}, mainRoute(routeaction.Add, wanted), failureUnanswered},
		"refused":         {&testChannel{retval: -6}, mainRoute(routeaction.Add, wanted), failureRefused},
		"not carried out": {&testChannel{}, noDevice, failureNotCarriedOut},
	} {
		t.Run(name, func(t *testing.T) {
			ch := tc.ch
			ch.ipTables = bothFamilies()
			ch.ipDump = []ip.IPRouteV2{vppRoute(0, wanted, testRouteSourceID), vppRoute(0, unwanted, testRouteSourceID)}
			f := newStaleRouteWriter(ch)
			f.processEvent(makeBatch(tc.change))
			failure := f.routeFailures[srv6RouteKey{prefix: prefix}]
			assert.Equal(t, tc.reason, failure.reason)
			assert.True(t, failure.mayHold, "a previous run left the route in VPP")

			ch.silent, ch.retval = nil, 0
			before := len(ch.requests)
			f.sweepStaleRoutes()
			assert.Equal(t, map[ipRouteKey]uint8{staleKey(0, unwanted): testRouteSourceID}, routeDeletes(ch, before))

			ch.delRetval = map[netip.Prefix]int32{prefix: -6}
			f.processEvent(makeBatch(mainRoute(routeaction.Withdraw, wanted)))
			require.Len(t, routeFailureDoctorFindings(f), 1)
			ch.delRetval = nil
			f.processEvent(makeBatch(mainRoute(routeaction.Withdraw, wanted)))
			assert.Empty(t, routeFailureDoctorFindings(f))
		})
	}
}

// TestFibSourcePriorityBehindSteering opens the source of Ze's routes on a VPP
// that holds none, and reads the priority Ze asks for.
//
// VALIDATES: AC-15, AC-22 -- Ze's routes go to 0x10: behind SRv6 steering, which
// VPP built in at 0x10 before, and ahead of the Linux routes at 0x11.
// PREVENTS: 0x80, which every Linux route hides, and 0x0f, which hides steering.
func TestFibSourcePriorityBehindSteering(t *testing.T) {
	ch := &testChannel{fibSourceAddID: testRouteSourceID}
	_, err := openRouteSource(ch)
	require.NoError(t, err)
	add, ok := ch.lastRequest.(*fib.FibSourceAdd)
	require.True(t, ok, "got %T", ch.lastRequest)
	assert.Equal(t, uint8(0x10), add.Src.Priority)
}

// TestFibSourceOlderPriorityReported opens a writer on a VPP that kept the source
// of an older Ze, then one on the VPP that restarted.
//
// VALIDATES: AC-15 -- the older source is used as it is and `ze show doctor`
// warns with the restart that clears it. After the restart it says nothing.
// PREVENTS: an upgraded Ze whose routes every Linux route still hides, in silence.
func TestFibSourceOlderPriorityReported(t *testing.T) {
	kept := &testChannel{fibSources: []fib.FibSource{{ID: testRouteSourceID, Name: fibSourceName, Priority: 0x80}}}
	f := openBoundWriter(t, kept, stillConnected)
	for _, m := range kept.requests {
		_, added := m.(*fib.FibSourceAdd)
		assert.False(t, added, "a second source would leave the routes of the first to nobody")
	}
	findings, err := answerDoctorCheck(sourcePriorityCheckName, f, nil)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeSourcePriority, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Contains(t, findings[0].Message, "(128, now 16)")
	assert.Equal(t, "sudo systemctl restart 'ze-vpp@*.service'", findings[0].Fix)

	findings, err = answerDoctorCheck(sourcePriorityCheckName, openBoundWriter(t, &testChannel{}, stillConnected), nil)
	require.NoError(t, err)
	assert.Empty(t, findings)
}

// lcpStaticSourceID is the id the scripted VPP gives lcp-rt, the source of the
// Linux routes typed by hand.
const lcpStaticSourceID = 30

// linuxCopyChannel is a VPP that holds a Linux route typed by hand for prefix in
// table, with one path of kind.
func linuxCopyChannel(kind fib_types.FibPathType, table uint32, prefix string) *testChannel {
	route := vppRoute(table, prefix, lcpStaticSourceID)
	route.Paths = []fib_types.FibPath{{Type: kind}}
	return &testChannel{
		ipTables:   ipTablesOf(table),
		fibSources: []fib.FibSource{{ID: lcpStaticSourceID, Name: "lcp-rt", Priority: 0x10}},
		ipDump:     []ip.IPRouteV2{route},
	}
}

// TestFibLinuxStaticRouteReported gives VPP a Linux route typed by hand for a
// prefix Ze also has, and then removes it.
//
// VALIDATES: AC-15 -- the finding names the prefix, the table, what VPP does with
// the traffic, the command that removes the route and the two programs that write
// it again. It is gone once the route is.
// PREVENTS: a `blackhole` that protects the host dropping forwarded traffic with
// nothing that says so.
func TestFibLinuxStaticRouteReported(t *testing.T) {
	const forwards, drops = "VPP forwards the prefix by the next hop of the Linux route", "VPP drops the traffic"
	for name, tc := range map[string]struct {
		kind   fib_types.FibPathType
		prefix string
		does   string
	}{
		"next hop":    {fib_types.FIB_API_PATH_TYPE_NORMAL, "10.1.0.0/24", forwards},
		"blackhole":   {fib_types.FIB_API_PATH_TYPE_DROP, "10.1.0.0/24", drops},
		"unreachable": {fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH, "10.1.0.0/24", drops},
		"prohibit":    {fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT, "2001:db8:1::/48", drops},
	} {
		t.Run(name, func(t *testing.T) {
			ch := linuxCopyChannel(tc.kind, 0, tc.prefix)
			f := newStaleRouteWriter(ch)
			f.processEvent(makeBatch(mainRoute(routeaction.Add, tc.prefix)))

			findings, err := answerDoctorCheck(linuxRoutesCheckName, f, nil)
			require.NoError(t, err)
			require.Len(t, findings, 1)
			assert.Equal(t, codeLinuxRoute, findings[0].Code)
			assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
			assert.Contains(t, findings[0].Message, tc.prefix)
			assert.Contains(t, findings[0].Message, "IP table 0")
			assert.Contains(t, findings[0].Message, tc.does)
			assert.Contains(t, findings[0].Message, "systemd-networkd or netplan")
			assert.Equal(t, "ip route del "+tc.prefix, findings[0].Fix)

			ch.ipDump = nil
			assert.Empty(t, linuxRouteDoctorFindings(f))
		})
	}
}

// TestFibLinuxRouteFixNamesItsTable gives VPP a Linux route in the table of a
// network instance, over a route of Ze in that table.
//
// VALIDATES: AC-15 -- the command removes the route of that table.
// PREVENTS: a fix that removes the main table's route for the prefix.
func TestFibLinuxRouteFixNamesItsTable(t *testing.T) {
	const prefix = "10.1.0.0/24"
	f := newStaleRouteWriter(linuxCopyChannel(fib_types.FIB_API_PATH_TYPE_NORMAL, testInstanceOne, prefix))
	change := mainRoute(routeaction.Add, prefix)
	change.TableID = testInstanceOne
	f.processEvent(makeBatch(change))
	findings := linuxRouteDoctorFindings(f)
	require.Len(t, findings, 1)
	assert.Equal(t, "ip route del 10.1.0.0/24 table 1001", findings[0].Fix)
}

// TestFibLinuxRouteThatHidesNothing asks for the finding where the Linux route is
// not what keeps a route of Ze from forwarding.
//
// VALIDATES: AC-15, AC-22 -- a prefix Ze has no route for, a connected prefix, a
// steered prefix and a VPP that copies no Linux route give no finding.
// PREVENTS: a fix that removes a Linux route the operator needs.
func TestFibLinuxRouteThatHidesNothing(t *testing.T) {
	const prefix = "10.1.0.0/24"
	parsed := netip.MustParsePrefix(prefix)
	for name, arrange := range map[string]func(ch *testChannel, f *fibVPP){
		"no route of Ze": func(_ *testChannel, f *fibVPP) {
			f.processEvent(makeBatch(mainRoute(routeaction.Withdraw, prefix), mainRoute(routeaction.Add, "10.2.0.0/24")))
		},
		"connected": func(ch *testChannel, _ *fibVPP) { ch.bestSource = map[netip.Prefix]uint8{parsed: 5} },
		"steered": func(_ *testChannel, f *fibVPP) {
			f.srv6Installed = map[srv6RouteKey]bool{{prefix: parsed}: true}
		},
		"no copies": func(ch *testChannel, _ *fibVPP) { ch.fibSources = nil },
	} {
		t.Run(name, func(t *testing.T) {
			ch := linuxCopyChannel(fib_types.FIB_API_PATH_TYPE_NORMAL, 0, prefix)
			f := newStaleRouteWriter(ch)
			f.processEvent(makeBatch(mainRoute(routeaction.Add, prefix)))
			require.Len(t, linuxRouteDoctorFindings(f), 1, "the fixture hides the route")
			arrange(ch, f)
			assert.Empty(t, linuxRouteDoctorFindings(f))
		})
	}
}

// TestFibLinuxRouteDumpFailureReported fails the dump of the Linux routes.
//
// VALIDATES: AC-15 -- the check says that it cannot tell, with the cause.
// PREVENTS: a check that could not look reading as "no route is hidden".
func TestFibLinuxRouteDumpFailureReported(t *testing.T) {
	ch := linuxCopyChannel(fib_types.FIB_API_PATH_TYPE_NORMAL, 0, "10.1.0.0/24")
	f := newStaleRouteWriter(ch)
	f.processEvent(makeBatch(mainRoute(routeaction.Add, "10.1.0.0/24")))
	ch.ipDumpErr = core.ErrReplyTimeout
	findings := linuxRouteDoctorFindings(f)
	require.Len(t, findings, 1)
	assert.Equal(t, codeLinuxRoute, findings[0].Code)
	assert.Contains(t, findings[0].Message, "cannot tell")
	assert.Contains(t, findings[0].Message, core.ErrReplyTimeout.Error())
}

// TestFibVPPSweepChecksTableBeforeDelete guards against the 2026-12-22 journal
// bug: when f.ipTableID is non-zero and absent from VPP ip_table_dump (or
// ip_table_dump fails), stale-route sweep must skip deleting routes and keep
// s.stale intact, while `fib-vpp-table-id` surfaces doctor-fib-vpp-table-missing
// and clears automatically once VPP reports the table.
//
// VALIDATES: journal 2026-12-22 row + Phase B pre-sweep guard and doctor finding.
func TestFibVPPSweepChecksTableBeforeDelete(t *testing.T) {
	ch := &testChannel{
		ipTables:   append(bothFamilies(), ip.IPTable{TableID: 100}),
		fibSources: []fib.FibSource{{ID: testRouteSourceID, Priority: fibSourcePriority, Name: fibSourceName}},
		ipDump:     []ip.IPRouteV2{vppRoute(100, "198.51.100.0/24", testRouteSourceID)},
	}

	f := newStaleRouteWriter(ch)
	f.ipTableID = 100
	key := staleKey(100, "198.51.100.0/24")
	require.Contains(t, f.routes.stale, key)

	// Missing table in VPP ip_table_dump preserves stale state and raises doctor error.
	ch.ipTables = bothFamilies()
	reqBefore := len(ch.requests)
	f.sweepStaleRoutes()
	assert.Empty(t, routeDeletes(ch, reqBefore), "must not delete routes when VPP table is absent")
	assert.Contains(t, f.routes.stale, key, "tracked stale routes must stay preserved")

	findings := tableIDDoctorFindings(f, 100)
	require.Len(t, findings, 1)
	assert.Equal(t, codeTableIDMissing, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)

	// Failed ip_table_dump also preserves stale state instead of mis-sweeping.
	ch.sendErr = core.ErrReplyTimeout
	reqBefore = len(ch.requests)
	f.sweepStaleRoutes()
	assert.Empty(t, routeDeletes(ch, reqBefore))
	assert.Contains(t, f.routes.stale, key)
	ch.sendErr = nil

	// Once VPP reports table 100, doctor clears and sweep removes the stale route.
	ch.ipTables = append(bothFamilies(), ip.IPTable{TableID: 100})
	assert.Empty(t, tableIDDoctorFindings(f, 100), "missing-table finding must clear once VPP holds the table")
	reqBefore = len(ch.requests)
	f.sweepStaleRoutes()
	assert.Contains(t, routeDeletes(ch, reqBefore), key)
	assert.Empty(t, f.routes.stale)
}

// VALIDATES: D-7, AC-9 -- markStale declares a bounded long read for the
// duration of its barrier-holding ip_route_v2_dump and closes it when done.
func TestMarkDumpIsADeclaredLongRead(t *testing.T) {
	ch := &testChannel{
		ipTables:   bothFamilies(),
		fibSources: []fib.FibSource{{ID: testRouteSourceID, Priority: fibSourcePriority, Name: fibSourceName}},
		ipDump:     []ip.IPRouteV2{vppRoute(0, "198.51.100.0/24", testRouteSourceID)},
	}
	source, err := openRouteSource(ch)
	require.NoError(t, err)

	conn := &vpp.Connector{}
	var opened []string
	var closed int
	reqsAtOpen := -1
	source.beginLongRead = func(name string) func() {
		opened = append(opened, name)
		reqsAtOpen = len(ch.requests)
		end := conn.BeginLongRead(name)
		return func() {
			closed++
			end()
		}
	}

	source.markStale()
	require.Equal(t, []string{"fib-vpp-mark-stale"}, opened)
	assert.Equal(t, 1, closed, "markStale must close its long-read declaration once dump completes")
	assert.Greater(t, len(ch.requests), reqsAtOpen, "dump requests must execute inside the declared long read")
	assert.Contains(t, source.stale, staleKey(0, "198.51.100.0/24"))
}
