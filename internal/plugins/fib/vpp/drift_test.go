// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the drift check, unit tests
// Related: drift.go, drift_record.go -- the code under test
//
// The fake VPP lists what the writer sent in the form that a live VPP v26.06 was
// seen to answer in (TestVPPDriftDeployment), and with the fields the check does
// not compare changed on purpose.
package fibvpp

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/fib_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/iface"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	driftSwap     = 1000 // swaps to 2000 through testDevice
	driftVRFPop   = 1001 // pops into the table of testInstanceOne
	driftMainPop  = 1002 // pops into the main table
	driftOtherIdx = 43   // the sw_if_index of eth1; testDevice is eth0

	viaFirst     = "next hop 192.0.2.1, interface eth0"
	driftForeign = "10.9.0.0/24"
	driftPlain   = "10.0.0.0/24" // through viaFirst

	driftSourceAhead  = 5   // a FIB source VPP prefers to Ze's
	driftSourceBehind = 200 // a FIB source VPP forwards by when Ze's has no route
)

// driftChannel is the channel of a check. It lists the interfaces, and calls
// onDump before each dump and onLookup before each lookup, which is where a test
// changes something mid-check. It answers a lookup of exactly one prefix from the
// routes VPP holds, those of other sources too, or with lookupErr.
type driftChannel struct {
	*testChannel
	onDump    func(msg api.Message)
	onLookup  func()
	mplsErr   error
	lookupErr error
	lookups   int
	namesOf   map[uint32]string
}

func (c *driftChannel) SendRequest(msg api.Message) api.RequestCtx {
	lookup, ok := msg.(*ip.IPRouteLookupV2)
	if !ok {
		return c.testChannel.SendRequest(msg)
	}
	if c.onLookup != nil {
		c.onLookup()
	}
	c.lookups++
	return exactLookup{ch: c, req: lookup}
}

type exactLookup struct {
	ch  *driftChannel
	req *ip.IPRouteLookupV2
}

func (l exactLookup) ReceiveReply(msg api.Message) error {
	reply, ok := msg.(*ip.IPRouteLookupV2Reply)
	if !ok {
		return fmt.Errorf("IPRouteLookupV2 reply decoded into %T", msg)
	}
	if l.req.Exact != 1 {
		return errors.New("the check asked for the covering route of a prefix, not for the prefix")
	}
	if l.ch.lookupErr != nil {
		return l.ch.lookupErr
	}
	for i := range l.ch.ipDump {
		route := &l.ch.ipDump[i]
		if route.TableID == l.req.TableID && route.Prefix == l.req.Prefix {
			reply.Route = *route
			return nil
		}
	}
	return api.NO_SUCH_ENTRY
}

func (c *driftChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if c.onDump != nil {
		c.onDump(msg)
	}
	switch msg.(type) {
	case *interfaces.SwInterfaceDump:
		return &nameDump{names: c.namesOf, left: slices.Sorted(maps.Keys(c.namesOf))}
	case *mpls.MplsRouteDump:
		if c.mplsErr != nil {
			return failedDump{err: c.mplsErr}
		}
	}
	return c.testChannel.SendMultiRequest(msg)
}

type failedDump struct{ err error }

func (d failedDump) ReceiveReply(api.Message) (bool, error) { return false, d.err }

type nameDump struct {
	names map[uint32]string
	left  []uint32
}

func (d *nameDump) ReceiveReply(reply api.Message) (bool, error) {
	details, ok := reply.(*interfaces.SwInterfaceDetails)
	if !ok {
		return false, fmt.Errorf("SwInterfaceDump reply decoded into %T", reply)
	}
	if len(d.left) == 0 {
		return true, nil
	}
	details.SwIfIndex = interface_types.InterfaceIndex(d.left[0])
	details.InterfaceName = d.names[d.left[0]]
	d.left = d.left[1:]
	return false, nil
}

// driftWriter is a settled writer, the VPP it programs and the gate that asks it.
type driftWriter struct {
	t    *testing.T
	f    *fibVPP
	vpp  *testChannel // what the writer sends to, and what a dump lists
	ch   *driftChannel
	gate *driftGate
	lost bool
	// reading counts the declared long reads that have not ended, and reads all.
	reading, reads int
}

// newDriftWriter opens a writer as the plugin does, on the connection of a fake
// VPP, and settles it: the replay was answered and MPLS table 0 exists.
func newDriftWriter(t *testing.T) *driftWriter {
	t.Helper()
	require.NoError(t, registerTableIface())
	require.NoError(t, iface.LoadBackend("vpp"))
	t.Cleanup(func() { require.NoError(t, iface.CloseBackend()) })

	w := &driftWriter{t: t, gate: &driftGate{}, vpp: &testChannel{
		ipTables: append(bothFamilies(), ip.IPTable{TableID: testInstanceOne}),
		fibSources: []fib.FibSource{
			{ID: driftSourceAhead, Priority: 3, Name: "interface"},
			{ID: testRouteSourceID, Priority: fibSourcePriority, Name: fibSourceName},
			{ID: driftSourceBehind, Priority: 0xff, Name: "recursive-resolution"},
		},
		routeLookups: map[netip.Addr]ip.IPRouteLookupV2Reply{
			netip.MustParseAddr("192.0.2.1"): {Route: ip.IPRouteV2{Paths: []fib_types.FibPath{{SwIfIndex: testDeviceIndex}}}},
		},
	}}
	w.ch = &driftChannel{testChannel: w.vpp, namesOf: map[uint32]string{testDeviceIndex: "eth0", driftOtherIdx: "eth1"}}
	lost := func() bool { return w.lost }
	f, err := openFibVPPWriterOnWithMarks(newWriterChannel(w.vpp, lost), 0, nil, nil, w.beginLongRead, nil)
	require.NoError(t, err)
	f.openCheckChannel = checkChannelOpener(func() (api.Channel, error) { return w.ch, nil }, lost)
	require.NoError(t, f.ensureMPLSTableLocked())
	f.replayCompleted.Store(true)
	w.f = f
	return w
}

func (w *driftWriter) beginLongRead(name string) func() {
	assert.Contains(w.t, []string{driftLongRead, "fib-vpp-mark-stale"}, name)
	w.reading++
	w.reads++
	return func() { w.reading-- }
}

func attached(prefix, nextHop string) incomingChange {
	return incomingChange{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix(prefix),
		NextHop: netip.MustParseAddr(nextHop), Interface: testDevice}
}

// program installs one route of each shape and one label entry of each shape.
func (w *driftWriter) program() {
	w.t.Helper()
	group := attached("10.0.1.0/24", "192.0.2.1")
	group.ECMPPaths = []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.2"), Interface: testDevice}}
	push := attached("10.0.2.0/24", "192.0.2.1")
	push.Labels = []uint32{100, 200}
	recursive := attached("10.0.3.0/24", "198.51.100.1")
	recursive.Interface = ""
	discard := incomingChange{TableID: testMainTable, Action: routeaction.Add,
		Prefix: netip.MustParsePrefix("10.0.4.0/24"), RouteType: sysribevents.RouteTypeBlackhole}
	protected := attached("10.0.5.0/24", "192.0.2.1")
	protected.Backup = []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.3"), Interface: testDevice}}
	device := attached("10.0.6.0/24", "192.0.2.1")
	device.NextHop = netip.Addr{}
	nextTable := incomingChange{TableID: testMainTable, Action: routeaction.Add,
		Prefix: netip.MustParsePrefix("10.0.7.0/24"), NextHopTableID: testInstanceOne}
	shared := attached("10.0.8.0/24", "192.0.2.1")
	shared.Labels = []uint32{420, 520}
	shared.ECMPPaths = []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.1"), Interface: testDevice, Labels: []uint32{410, 510}}}
	w.f.processEvent(makeBatch(attached("10.0.0.0/24", "192.0.2.1"), group, push, recursive, discard, protected,
		device, nextTable, shared, attached("2001:db8:1::/48", "fe80::1")))

	fec := netip.MustParsePrefix("10.0.0.0/8")
	w.f.handleMPLSEntry(&mplsfib.EntryBatch{
		Entries: []mplsfib.Entry{
			swapEntry(driftSwap, []uint32{2000}),
			{Action: mplsfib.ActionAdd, Op: mplsfib.OpPop, InLabel: driftVRFPop, FEC: fec, TableID: testInstanceOne, Source: 1},
			{Action: mplsfib.ActionAdd, Op: mplsfib.OpPop, InLabel: driftMainPop, FEC: fec, Source: 1},
		},
		Acknowledge: func(err error) { require.NoError(w.t, err) },
	})
	w.mirror()
}

// driftJudged is how many routes and label positions program installs.
const driftJudged = 10 + 6

// mirror makes VPP list what the writer sent, in the form a live VPP answers in:
// no label is uniform, a discard names no interface, and a pop without a gateway has
// no label. It also reverses the paths, and changes the weight and the table of a
// path with an interface, which are not compared.
func (w *driftWriter) mirror() {
	w.t.Helper()
	answer := func(paths []fib_types.FibPath) []fib_types.FibPath {
		out := slices.Clone(paths)
		slices.Reverse(out)
		for i := range out {
			path := &out[i]
			path.Weight += 3
			if hasExplicitInterface(path.SwIfIndex) {
				path.TableID = 77
			}
			if path.Type != fib_types.FIB_API_PATH_TYPE_NORMAL {
				path.SwIfIndex = noInterface
			}
			for label := range path.LabelStack {
				path.LabelStack[label].IsUniform = 0
			}
			if path.SwIfIndex == noInterface && !pathGateway(path).IsValid() {
				path.NLabels = 0
			}
		}
		return out
	}
	w.vpp.ipDump, w.vpp.mplsDump = nil, nil
	for _, msg := range w.vpp.snapshotRequests() {
		switch req := msg.(type) {
		case *ip.IPRouteAddDelV2:
			w.vpp.ipDump = slices.DeleteFunc(w.vpp.ipDump, func(r ip.IPRouteV2) bool {
				return r.TableID == req.Route.TableID && r.Prefix == req.Route.Prefix
			})
			if req.IsAdd {
				route := req.Route
				route.Paths = answer(route.Paths)
				w.vpp.ipDump = append(w.vpp.ipDump, route)
			}
		case *mpls.MplsRouteAddDel:
			w.vpp.mplsDump = slices.DeleteFunc(w.vpp.mplsDump, func(r mpls.MplsRoute) bool {
				return r.MrLabel == req.MrRoute.MrLabel && r.MrEos == req.MrRoute.MrEos
			})
			if req.MrIsAdd {
				route := req.MrRoute
				route.MrPaths = answer(route.MrPaths)
				w.vpp.mplsDump = append(w.vpp.mplsDump, route)
			}
		}
	}
}

// route is the route VPP lists for prefix.
func (w *driftWriter) route(prefix string) *ip.IPRouteV2 {
	w.t.Helper()
	index := slices.IndexFunc(w.vpp.ipDump, func(r ip.IPRouteV2) bool { return r.Prefix == toVPPPrefix(netip.MustParsePrefix(prefix)) })
	require.GreaterOrEqual(w.t, index, 0, "VPP lists no %s", prefix)
	return &w.vpp.ipDump[index]
}

// label is the route VPP lists for an in-label at one stack position.
func (w *driftWriter) label(inLabel uint32, eos uint8) *mpls.MplsRoute {
	w.t.Helper()
	index := slices.IndexFunc(w.vpp.mplsDump, func(r mpls.MplsRoute) bool { return r.MrLabel == inLabel && r.MrEos == eos })
	require.GreaterOrEqual(w.t, index, 0, "VPP lists no label %d eos %d", inLabel, eos)
	return &w.vpp.mplsDump[index]
}

func (w *driftWriter) loseRoute(prefix string) {
	gone := w.route(prefix).Prefix
	w.vpp.ipDump = slices.DeleteFunc(w.vpp.ipDump, func(r ip.IPRouteV2) bool { return r.Prefix == gone })
}

// otherSource makes VPP forward driftPlain by source, so that it no longer lists it
// under Ze's.
func (w *driftWriter) otherSource(source uint8) {
	route := w.route(driftPlain)
	route.Src = source
	route.Paths = []fib_types.FibPath{vppPath("192.0.2.9", driftOtherIdx)}
}

// loseLabel makes VPP lose the swap at one stack position.
func (w *driftWriter) loseLabel(eos uint8) {
	w.label(driftSwap, eos)
	w.vpp.mplsDump = slices.DeleteFunc(w.vpp.mplsDump, func(r mpls.MplsRoute) bool { return r.MrLabel == driftSwap && r.MrEos == eos })
}

// listForeign makes VPP list driftForeign, which the writer did not install.
func (w *driftWriter) listForeign() {
	route := vppRoute(0, driftForeign, testRouteSourceID)
	route.Paths = []fib_types.FibPath{vppPath("192.0.2.9", driftOtherIdx)}
	w.vpp.ipDump = append(w.vpp.ipDump, route)
}

func (w *driftWriter) check() rpc.DriftCheckOutput { return w.gate.check(w.f, nil) }

func (w *driftWriter) requireClean() {
	w.t.Helper()
	out := w.check()
	require.Equal(w.t, string(drift.StatusClean), out.Status, "error %q, findings %v", out.Error, out.Findings)
	require.Empty(w.t, out.Findings)
}

func (w *driftWriter) requireUnavailable(why string) {
	w.t.Helper()
	out := w.check()
	require.Equal(w.t, string(drift.StatusUnavailable), out.Status, "findings %v", out.Findings)
	require.Contains(w.t, out.Error, why)
	require.Empty(w.t, out.Findings)
	require.Zero(w.t, out.Drifted)
}

func finding(subject string, kind drift.Kind, expected, actual string) rpc.DriftFinding {
	return rpc.DriftFinding{Subject: subject, Kind: string(kind), Expected: expected, Actual: actual}
}

// TestFibVPPIPAndMPLSDrift changes what VPP lists, one thing at a time.
//
// VALIDATES: AC-3 -- missing, extra and mismatched IP routes, labeled pushes and
// label routes at each stack position are reported with next hop, interface and
// labels, and every checked route is counted.
// PREVENTS: a healthy FIB reported as drifted, because of the order of its paths,
// the weight, the unused table of an attached path, or a field that VPP gives back
// in another form than Ze sent it.
// Red when: added stops recording (extra), listed stops marking seen (missing),
// appendPath leaves out the type, protocol, gateway, interface, table, preference or
// a label (mismatch), or stops reading the single Implicit NULL as no label or the
// interface of a discard as none (clean), routeForm stops sorting (clean), or
// sendRoute records another path list than it sent (clean).
func TestFibVPPIPAndMPLSDrift(t *testing.T) {
	second := func(p *fib_types.FibPath) { *p = vppPath("192.0.2.9", p.SwIfIndex) }
	for _, tc := range []struct {
		name   string
		change func(w *driftWriter)
		want   []rpc.DriftFinding
	}{
		{"clean", func(*driftWriter) {}, nil},
		{"missing route", func(w *driftWriter) { w.loseRoute("10.0.0.0/24") },
			[]rpc.DriftFinding{finding("10.0.0.0/24 table 0", drift.KindMissing, viaFirst, driftAbsent)}},
		{"missing recursive route", func(w *driftWriter) { w.loseRoute("10.0.3.0/24") },
			[]rpc.DriftFinding{finding("10.0.3.0/24 table 0", drift.KindMissing, "next hop 198.51.100.1 looked up in table 0", driftAbsent)}},
		{"missing discard", func(w *driftWriter) { w.loseRoute("10.0.4.0/24") },
			[]rpc.DriftFinding{finding("10.0.4.0/24 table 0", drift.KindMissing, "blackhole", driftAbsent)}},
		{"missing push", func(w *driftWriter) { w.loseRoute("10.0.2.0/24") },
			[]rpc.DriftFinding{finding("10.0.2.0/24 table 0", drift.KindMissing, viaFirst+", labels 100 200", driftAbsent)}},
		{"extra route", func(w *driftWriter) { w.listForeign() },
			[]rpc.DriftFinding{finding("10.9.0.0/24 table 0", drift.KindExtra, driftAbsent, "next hop 192.0.2.9, interface eth1")}},
		{"other next hop", func(w *driftWriter) { second(&w.route("10.0.0.0/24").Paths[0]) },
			[]rpc.DriftFinding{finding("10.0.0.0/24 table 0", drift.KindMismatch, viaFirst, "next hop 192.0.2.9, interface eth0")}},
		{"other interface", func(w *driftWriter) { w.route("10.0.0.0/24").Paths[0].SwIfIndex = driftOtherIdx },
			[]rpc.DriftFinding{finding("10.0.0.0/24 table 0", drift.KindMismatch, viaFirst, "next hop 192.0.2.1, interface eth1")}},
		{"other IPv6 next hop", func(w *driftWriter) {
			w.route("2001:db8:1::/48").Paths[0].Proto, w.route("2001:db8:1::/48").Paths[0].Nh.Address = nextHopAddress(netip.MustParseAddr("fe80::2"))
		}, []rpc.DriftFinding{finding("2001:db8:1::/48 table 0", drift.KindMismatch, "next hop fe80::1, interface eth0", "next hop fe80::2, interface eth0")}},
		{"equal-cost path lost", func(w *driftWriter) { w.route("10.0.1.0/24").Paths = w.route("10.0.1.0/24").Paths[1:] },
			[]rpc.DriftFinding{finding("10.0.1.0/24 table 0", drift.KindMismatch, viaFirst+"; next hop 192.0.2.2, interface eth0", viaFirst)}},
		{"backup made primary", func(w *driftWriter) {
			for i := range w.route("10.0.5.0/24").Paths {
				w.route("10.0.5.0/24").Paths[i].Preference = 0
			}
		}, []rpc.DriftFinding{finding("10.0.5.0/24 table 0", drift.KindMismatch,
			viaFirst+"; backup next hop 192.0.2.3, interface eth0", viaFirst+"; next hop 192.0.2.3, interface eth0")}},
		{"push lost its second label", func(w *driftWriter) { w.route("10.0.2.0/24").Paths[0].NLabels = 1 },
			[]rpc.DriftFinding{finding("10.0.2.0/24 table 0", drift.KindMismatch, viaFirst+", labels 100 200", viaFirst+", labels 100")}},
		{"label missing at the bottom", func(w *driftWriter) { w.loseLabel(1) },
			[]rpc.DriftFinding{finding("label 1000 eos 1", drift.KindMissing, viaFirst+", labels 2000", driftAbsent)}},
		{"label missing above others", func(w *driftWriter) { w.loseLabel(0) },
			[]rpc.DriftFinding{finding("label 1000 eos 0", drift.KindMissing, viaFirst+", labels 2000", driftAbsent)}},
		{"swap to another label", func(w *driftWriter) {
			w.label(driftSwap, 0).MrPaths[0].LabelStack[0].Label = 2001
			w.label(driftSwap, 1).MrPaths[0].LabelStack[0].Label = 2002
		}, []rpc.DriftFinding{
			finding("label 1000 eos 0", drift.KindMismatch, viaFirst+", labels 2000", viaFirst+", labels 2001"),
			finding("label 1000 eos 1", drift.KindMismatch, viaFirst+", labels 2000", viaFirst+", labels 2002"),
		}},
		{"pop into another instance", func(w *driftWriter) { w.label(driftVRFPop, 1).MrPaths[0].TableID = testInstanceTwo },
			[]rpc.DriftFinding{finding("label 1001 eos 1", drift.KindMismatch, "lookup in table 1001", "lookup in table 1002")}},
		{"extra label", func(w *driftWriter) {
			w.vpp.mplsDump = append(w.vpp.mplsDump,
				mpls.MplsRoute{MrLabel: 3000, MrEos: 1, MrPaths: []fib_types.FibPath{vppPath("192.0.2.9", driftOtherIdx)}},
				mpls.MplsRoute{MrLabel: 3001, MrEos: 0, MrPaths: []fib_types.FibPath{vppPath("192.0.2.9", driftOtherIdx)}},
				mpls.MplsRoute{MrLabel: reservedLabelsMax, MrEos: 1})
		}, []rpc.DriftFinding{
			finding("label 3000 eos 1", drift.KindExtra, driftAbsent, "next hop 192.0.2.9, interface eth1"),
			finding("label 3001 eos 0", drift.KindExtra, driftAbsent, "next hop 192.0.2.9, interface eth1"),
		}},
		{"other next hop of a recursive route", func(w *driftWriter) { second(&w.route("10.0.3.0/24").Paths[0]) },
			[]rpc.DriftFinding{finding("10.0.3.0/24 table 0", drift.KindMismatch,
				"next hop 198.51.100.1 looked up in table 0", "next hop 192.0.2.9 looked up in table 0")}},
		{"recursive route in another table", func(w *driftWriter) { w.route("10.0.3.0/24").Paths[0].TableID = 5 },
			[]rpc.DriftFinding{finding("10.0.3.0/24 table 0", drift.KindMismatch,
				"next hop 198.51.100.1 looked up in table 0", "next hop 198.51.100.1 looked up in table 5")}},
		{"recursive route through an interface", func(w *driftWriter) { w.route("10.0.3.0/24").Paths[0] = vppPath("192.0.2.9", driftOtherIdx) },
			[]rpc.DriftFinding{finding("10.0.3.0/24 table 0", drift.KindMismatch,
				"next hop 198.51.100.1 looked up in table 0", "next hop 192.0.2.9, interface eth1")}},
		{"discard of another type", func(w *driftWriter) {
			w.route("10.0.4.0/24").Paths[0].Type = fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH
		}, []rpc.DriftFinding{finding("10.0.4.0/24 table 0", drift.KindMismatch, "blackhole", "unreachable")}},
		{"discard that forwards", func(w *driftWriter) { w.route("10.0.4.0/24").Paths[0] = vppPath("192.0.2.9", driftOtherIdx) },
			[]rpc.DriftFinding{finding("10.0.4.0/24 table 0", drift.KindMismatch, "blackhole", "next hop 192.0.2.9, interface eth1")}},
		{"other interface without a gateway", func(w *driftWriter) { w.route("10.0.6.0/24").Paths[0].SwIfIndex = driftOtherIdx },
			[]rpc.DriftFinding{finding("10.0.6.0/24 table 0", drift.KindMismatch, "interface eth0", "interface eth1")}},
		{"next table of another instance", func(w *driftWriter) { w.route("10.0.7.0/24").Paths[0].TableID = testInstanceTwo },
			[]rpc.DriftFinding{finding("10.0.7.0/24 table 0", drift.KindMismatch, "lookup in table 1001", "lookup in table 1002")}},
		{"labels lost by a route given with two stacks", func(w *driftWriter) { w.route("10.0.8.0/24").Paths[0].NLabels = 0 },
			[]rpc.DriftFinding{finding("10.0.8.0/24 table 0", drift.KindMismatch, viaFirst+", labels 420 520", viaFirst)}},
		{"pop of the main table into another", func(w *driftWriter) {
			w.label(driftMainPop, 1).MrPaths[0].TableID = 9
			w.label(driftMainPop, 0).MrPaths[0].TableID = 9
		}, []rpc.DriftFinding{
			finding("label 1002 eos 0", drift.KindMismatch, "lookup in MPLS table 0", "lookup in MPLS table 9"),
			finding("label 1002 eos 1", drift.KindMismatch, "lookup in table 0", "lookup in table 9"),
		}},
		{"pop of another protocol", func(w *driftWriter) {
			w.label(driftMainPop, 1).MrPaths[0].Proto = fib_types.FIB_API_PATH_NH_PROTO_IP6
		}, []rpc.DriftFinding{finding("label 1002 eos 1", drift.KindMismatch, "lookup in table 0", "lookup in IPv6 table 0")}},
		{"swap without its gateway", func(w *driftWriter) {
			w.label(driftSwap, 0).MrPaths[0].Proto = fib_types.FIB_API_PATH_NH_PROTO_MPLS
		}, []rpc.DriftFinding{finding("label 1000 eos 0", drift.KindMismatch, viaFirst+", labels 2000", "MPLS interface eth0, labels 2000")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newDriftWriter(t)
			w.program()
			tc.change(w)
			out := w.check()
			require.Empty(t, out.Error)
			assert.Equal(t, driftSubsystem, out.Subsystem)
			assert.Equal(t, driftJudged, out.Checked)
			assert.Equal(t, len(tc.want), out.Drifted)
			assert.False(t, out.Truncated)
			if len(tc.want) == 0 {
				assert.Equal(t, string(drift.StatusClean), out.Status, "findings %v", out.Findings)
				assert.Empty(t, out.Findings)
				return
			}
			assert.Equal(t, string(drift.StatusDrifted), out.Status)
			assert.Equal(t, tc.want, out.Findings)
		})
	}
}

// TestFibVPPDriftUnlistedRoute checks a route that VPP does not list under Ze's
// source.
//
// VALIDATES: a route that a preferred source hides is neither reported nor counted,
// and one that VPP does not hold is missing, also when VPP keeps an entry of its own
// for the prefix. VPP is asked for the prefix once, and only for an unlisted route.
// PREVENTS: a connected prefix, or one with a Linux route typed by hand, reported as
// missing at every check.
// Red when: hiddenRoute ignores the source of the entry or its priority, or takes an
// error for no entry, or judgeUnlisted counts a hidden route, ignores a change that
// came during the lookup, or skips the lookup. Or when beginDriftCheck stops leaving
// steered prefixes out.
func TestFibVPPDriftUnlistedRoute(t *testing.T) {
	const prefix = driftPlain
	missing := []rpc.DriftFinding{finding("10.0.0.0/24 table 0", drift.KindMissing, viaFirst, driftAbsent)}
	for _, tc := range []struct {
		name    string
		change  func(w *driftWriter)
		judged  int
		lookups int
		want    []rpc.DriftFinding
	}{
		{"listed", func(*driftWriter) {}, driftJudged, 0, nil},
		{"absent", func(w *driftWriter) { w.loseRoute(prefix) }, driftJudged, 1, missing},
		{"table gone", func(w *driftWriter) {
			w.loseRoute(prefix)
			w.ch.lookupErr = api.NO_SUCH_FIB
		}, driftJudged, 1, missing},
		{"source ahead", func(w *driftWriter) { w.otherSource(driftSourceAhead) }, driftJudged - 1, 1, nil},
		{"source behind", func(w *driftWriter) { w.otherSource(driftSourceBehind) }, driftJudged, 1, missing},
		{"listed with the paths of another source", func(w *driftWriter) {
			w.otherSource(testRouteSourceID)
			w.vpp.bestSource = map[netip.Prefix]uint8{netip.MustParsePrefix(prefix): driftSourceAhead}
			w.ch.onLookup = func() { w.route(prefix).Src = driftSourceAhead }
		}, driftJudged - 1, 1, nil},
		{"withdrawn during the lookup", func(w *driftWriter) {
			w.loseRoute(prefix)
			w.ch.onLookup = func() {
				withdrawn := attached(prefix, "192.0.2.1")
				withdrawn.Action = routeaction.Withdraw
				w.f.processEvent(makeBatch(withdrawn))
			}
		}, driftJudged - 1, 1, nil},
		{"steered", func(w *driftWriter) {
			w.loseRoute(prefix)
			w.f.srv6Installed[srv6RouteKey{prefix: netip.MustParsePrefix(prefix)}] = true
		}, driftJudged - 1, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newDriftWriter(t)
			w.program()
			tc.change(w)
			out := w.check()
			require.Empty(t, out.Error)
			assert.Equal(t, tc.judged, out.Checked)
			assert.Equal(t, tc.lookups, w.ch.lookups)
			assert.Equal(t, len(tc.want), out.Drifted)
			assert.ElementsMatch(t, tc.want, out.Findings)
		})
	}

	// An answer that says nothing of the route is an error, not a missing route.
	for name, change := range map[string]func(w *driftWriter){
		"lookup refused": func(w *driftWriter) {
			w.loseRoute(prefix)
			w.ch.lookupErr = api.INVALID_VALUE
		},
		"source VPP does not list": func(w *driftWriter) { w.otherSource(77) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newDriftWriter(t)
			w.program()
			change(w)
			out := w.check()
			assert.Equal(t, string(drift.StatusError), out.Status)
			assert.Contains(t, out.Error, "ip_route_lookup_v2 10.0.0.0/24 table 0")
			assert.Empty(t, out.Findings)
		})
	}
}

// TestFibVPPDriftLookupBound hides as many routes as one check asks for, then one
// more.
//
// VALIDATES: at the bound VPP is asked for each route and none is reported. Past it
// VPP is asked for none, all of them count as missing, and the first 64 in order are
// listed.
// PREVENTS: one request for each route of a whole table that VPP lost.
// Red when: judgeUnlisted moves the bound, or reports only the routes past it.
func TestFibVPPDriftLookupBound(t *testing.T) {
	prefixOf := func(i int) string {
		return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 1, byte(i >> 8), byte(i)}), 32).String()
	}
	for _, count := range []int{hiddenLookupsMax, hiddenLookupsMax + 1} {
		w := newDriftWriter(t)
		changes := make([]incomingChange, 0, count)
		for i := range count {
			changes = append(changes, attached(prefixOf(i), "192.0.2.1"))
			hiding := vppRoute(0, prefixOf(i), driftSourceAhead)
			w.vpp.ipDump = append(w.vpp.ipDump, hiding)
		}
		w.f.processEvent(makeBatch(changes...))
		out := w.check()
		require.Empty(t, out.Error)
		if count == hiddenLookupsMax {
			assert.Equal(t, string(drift.StatusClean), out.Status)
			assert.Equal(t, count, w.ch.lookups)
			assert.Zero(t, out.Checked)
			continue
		}
		assert.Zero(t, w.ch.lookups)
		assert.Equal(t, count, out.Checked)
		assert.Equal(t, count, out.Drifted)
		require.Len(t, out.Findings, drift.MaxFindingsPerSubsystem)
		for i, got := range out.Findings {
			assert.Equal(t, prefixOf(i)+" table 0", got.Subject)
		}
	}
}

// TestFibVPPDriftFollowsTheWriter moves a route through every owner.
//
// VALIDATES: the record follows an add, a replace, a move between a labeled and a
// plain path, a withdrawal, the removal of labels and the purge of a table, so
// each step is clean against a VPP that did what it was told.
// Red when: sendRoute or sendLabelRoute stops recording one of them, or purgeTable
// keeps the routes of its table.
func TestFibVPPDriftFollowsTheWriter(t *testing.T) {
	w := newDriftWriter(t)
	w.program()
	w.requireClean()

	labeled := attached("10.0.0.0/24", "192.0.2.5")
	labeled.Action, labeled.Labels = routeaction.Update, []uint32{300}
	plain := attached("10.0.0.0/24", "192.0.2.6")
	plain.Action = routeaction.Update
	withdrawn := attached("10.0.0.0/24", "192.0.2.6")
	withdrawn.Action = routeaction.Withdraw
	for _, change := range []incomingChange{labeled, plain, withdrawn} {
		w.f.processEvent(makeBatch(change))
		w.mirror()
		w.requireClean()
	}

	w.f.handleMPLSEntry(&mplsfib.EntryBatch{Entries: []mplsfib.Entry{{Action: mplsfib.ActionRemoveLabelSource, Source: 1}}})
	w.mirror()
	w.requireClean()

	instance := attached("10.7.0.0/24", "192.0.2.1")
	instance.TableID = testInstanceOne
	w.f.processEvent(makeBatch(instance))
	w.f.mu.Lock()
	w.f.purgeTableLocked(testInstanceOne) // the table left VPP with its routes
	w.f.mu.Unlock()
	w.mirror()
	w.vpp.ipDump = slices.DeleteFunc(w.vpp.ipDump, func(r ip.IPRouteV2) bool { return r.TableID == testInstanceOne })
	w.requireClean()
}

// TestFibVPPDriftLeavesOutWhatIsReportedElsewhere checks each record that another
// check already reports.
//
// VALIDATES: AC-3 -- leftovers of a previous run, the ones VPP would not remove,
// and routes that failed give no finding.
// Red when: compareWithVPP stops asking leftover, beginDriftCheck stops excluding
// labels or failures, or failed stops noting an unanswered request.
func TestFibVPPDriftLeavesOutWhatIsReportedElsewhere(t *testing.T) {
	const prefix = driftForeign
	label := labelPosition{inLabel: 3000, eos: 1}
	listLabel := func(w *driftWriter) {
		w.vpp.mplsDump = append(w.vpp.mplsDump, mpls.MplsRoute{MrLabel: label.inLabel, MrEos: label.eos})
	}
	for name, change := range map[string]func(w *driftWriter){
		"leftover route": func(w *driftWriter) {
			w.listForeign()
			w.f.routes.markStaleKeys([]ipRouteKey{staleKey(0, prefix)})
		},
		"leftover route VPP kept": func(w *driftWriter) {
			w.listForeign()
			w.f.routes.keepFailure(staleKey(0, prefix), errors.New("refused"))
		},
		"leftover label": func(w *driftWriter) {
			listLabel(w)
			w.f.labelStale = []labelPosition{label}
		},
		"leftover label VPP kept": func(w *driftWriter) {
			listLabel(w)
			w.f.labelSweepFailures = map[labelPosition]error{label: errors.New("refused")}
		},
		"failed route": func(w *driftWriter) {
			w.loseRoute("10.0.0.0/24")
			w.f.routeFailures = map[srv6RouteKey]routeFailure{
				{prefix: netip.MustParsePrefix("10.0.0.0/24")}: {reason: failureRefused, err: errors.New("refused")},
			}
		},
		"route VPP did not answer for": func(w *driftWriter) {
			w.vpp.silent = map[netip.Prefix]bool{netip.MustParsePrefix(prefix): true}
			w.f.processEvent(makeBatch(attached(prefix, "192.0.2.1")))
			w.f.routeFailures = nil // the record alone must keep it out
			w.listForeign()
		},
		"label VPP did not answer for": func(w *driftWriter) {
			w.vpp.sendErr = core.ErrReplyTimeout
			w.f.handleMPLSEntry(&mplsfib.EntryBatch{Entries: []mplsfib.Entry{{Action: mplsfib.ActionRemove,
				Op: mplsfib.OpSwap, InLabel: driftSwap, NextHop: netip.MustParseAddr("192.0.2.1"), OutLabels: []uint32{2000}, Source: 1}}})
			w.vpp.sendErr = nil
			w.loseLabel(1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDriftWriter(t)
			w.program()
			change(w)
			w.requireClean()
		})
	}
}

// TestFibVPPDriftUnavailable walks the states in which Ze cannot tell.
//
// VALIDATES: AC-3 -- each one answers unavailable and why, never clean.
// Red when: beginDriftCheck or checkDrift drops the guard the case names.
func TestFibVPPDriftUnavailable(t *testing.T) {
	onLabelDump := func(w *driftWriter, do func()) {
		w.ch.onDump = func(msg api.Message) {
			if _, ok := msg.(*mpls.MplsRouteDump); ok {
				do()
			}
		}
	}
	queue := func(w *driftWriter) {
		w.f.batcher = newRouteBatcher(newAtomicBatchConfig(defaultBatchConfig()))
		w.f.batcher.enqueueOrDirect([]incomingChange{attached("10.9.0.0/24", "192.0.2.1")})
	}
	for _, tc := range []struct {
		name, why string
		change    func(w *driftWriter)
	}{
		{"no connection", "not connected", func(w *driftWriter) {
			w.f.openCheckChannel = func() (*writerChannel, error) { return nil, errors.New("vpp: not connected") }
		}},
		{"another connection", "connection is gone", func(w *driftWriter) { w.lost = true }},
		{"mock backend", "no VPP connection", func(w *driftWriter) { w.f.openCheckChannel = nil }},
		{"retired", "was replaced", func(w *driftWriter) { w.f.retired = true }},
		{"replay not answered", "system RIB", func(w *driftWriter) { w.f.replayCompleted.Store(false) }},
		{"routes queued", "wait to be sent", queue},
		{"routes in flight", "wait to be sent", func(w *driftWriter) {
			queue(w)
			require.Len(t, w.f.batcher.drainChunk(10), 1)
		}},
		{"no label table", "MPLS table 0", func(w *driftWriter) { w.f.labelTableReady = false }},
		{"connection lost during the dump", "lost during", func(w *driftWriter) {
			onLabelDump(w, func() { w.lost = true })
		}},
		{"writer replaced during the dump", "replaced during", func(w *driftWriter) {
			onLabelDump(w, func() {
				w.f.mu.Lock()
				w.f.retired = true
				w.f.mu.Unlock()
			})
		}},
		{"table purged during the dump", "changed during", func(w *driftWriter) {
			onLabelDump(w, func() { w.f.routes.purgeTable(testInstanceOne) })
		}},
		{"too many changes during the dump", "changed during", func(w *driftWriter) {
			onLabelDump(w, func() {
				for i := range uint32(sentMovedMax + 1) {
					w.f.routes.sent.moving(ipRouteKey{table: i})
				}
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newDriftWriter(t)
			w.program()
			w.loseRoute("10.0.0.0/24") // drift the answer must not claim to have judged
			tc.change(w)
			w.requireUnavailable(tc.why)
			assert.Zero(t, w.reading, "a long read was left open")
		})
	}

	var gate driftGate
	for _, cause := range []error{nil, errFibVPPNoConnector} {
		out := gate.check(nil, cause)
		assert.Equal(t, string(drift.StatusUnavailable), out.Status)
		if cause != nil {
			assert.Equal(t, cause.Error(), out.Error)
		}
	}
}

// TestFibVPPDriftDumpFailure fails each dump of a check on a live connection.
//
// VALIDATES: AC-3 -- a dump VPP does not complete is an error with its cause.
// PREVENTS: a partial list read as a whole one, and its rest as missing.
// Red when: compareWithVPP or named drops the error of a dump.
func TestFibVPPDriftDumpFailure(t *testing.T) {
	boom := errors.New("boom")
	for name, fail := range map[string]func(w *driftWriter){
		"routes": func(w *driftWriter) { w.vpp.ipDumpErr = boom },
		"labels": func(w *driftWriter) { w.ch.mplsErr = boom },
	} {
		t.Run(name, func(t *testing.T) {
			w := newDriftWriter(t)
			w.program()
			fail(w)
			out := w.check()
			assert.Equal(t, string(drift.StatusError), out.Status)
			assert.Contains(t, out.Error, "boom")
			assert.Empty(t, out.Findings)
		})
	}
}

// TestFibVPPDriftChangeDuringTheDump changes routes after VPP was asked for them.
//
// VALIDATES: a route added, replaced or withdrawn while VPP answers, and a label
// removed, give no finding, and a route that did not change still does.
// PREVENTS: a warning of the background monitor for each route that moves while
// it looks. The writer is not blocked either: the change runs inside the dump.
// Red when: moving is called after the request, or listed or finish ignores moved.
func TestFibVPPDriftChangeDuringTheDump(t *testing.T) {
	w := newDriftWriter(t)
	w.program()
	w.loseRoute("10.0.5.0/24")
	changed := false
	w.ch.onDump = func(msg api.Message) {
		if _, ok := msg.(*ip.IPRouteV2Dump); !ok || changed {
			return
		}
		changed = true
		withdrawn := attached("10.0.0.0/24", "192.0.2.1")
		withdrawn.Action = routeaction.Withdraw
		replaced := attached("10.0.1.0/24", "192.0.2.7")
		replaced.Action = routeaction.Update
		w.f.processEvent(makeBatch(withdrawn, replaced, attached("10.8.0.0/24", "192.0.2.1")))
		w.f.handleMPLSEntry(&mplsfib.EntryBatch{Entries: []mplsfib.Entry{{Action: mplsfib.ActionRemoveLabelSource, Source: 1}}})
	}
	out := w.check()
	require.True(t, changed)
	require.Empty(t, out.Error)
	require.Len(t, out.Findings, 1)
	assert.Equal(t, "10.0.5.0/24 table 0", out.Findings[0].Subject)
	assert.Equal(t, string(drift.KindMissing), out.Findings[0].Kind)

	// The next check judges the changed routes again.
	w.ch.onDump = nil
	w.mirror()
	w.requireClean()
	w.loseRoute("10.8.0.0/24")
	assert.Equal(t, 1, w.check().Drifted)
}

// TestFibVPPDriftSingleFlight asks again while a check reads VPP.
//
// VALIDATES: the second check answers unavailable and sends VPP nothing, and the
// next one after the first runs. The first declares one long read that covers its
// dumps and ends.
// Red when: driftGate lets a second check in or is not released, or checkDrift
// stops declaring the read.
func TestFibVPPDriftSingleFlight(t *testing.T) {
	w := newDriftWriter(t)
	w.program()
	before := w.reads
	asked := 0
	w.ch.onDump = func(api.Message) {
		assert.Equal(t, 1, w.reading, "a dump outside the declared long read")
		if asked > 0 {
			return
		}
		asked++
		w.requireUnavailable("earlier check")
	}
	w.requireClean()
	assert.Equal(t, 1, asked)
	assert.Equal(t, before+1, w.reads)
	assert.Zero(t, w.reading)
	w.requireClean()

	// An adopted writer marks nothing, and still declares its checks.
	adopted, err := openFibVPPWriterOnWithMarks(newWriterChannel(w.vpp, stillConnected), 0, nil, nil, w.beginLongRead, &adoptedMarks{})
	require.NoError(t, err)
	assert.NotNil(t, adopted.beginLongRead)
}

// TestFibVPPDriftCap loses as many routes as a report carries, then one more.
//
// VALIDATES: AC-3 boundary -- 64 findings are whole, 65 are cut to the first 64 in
// table and prefix order, whatever order they are found in, and all are counted.
// Red when: driftFindings keeps the first found or counts the kept ones.
func TestFibVPPDriftCap(t *testing.T) {
	for _, lost := range []int{drift.MaxFindingsPerSubsystem, drift.MaxFindingsPerSubsystem + 1} {
		w := newDriftWriter(t)
		changes := make([]incomingChange, 0, lost)
		for i := range lost {
			changes = append(changes, attached(netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 1, byte(i), 0}), 24).String(), "192.0.2.1"))
		}
		slices.Reverse(changes)
		w.f.processEvent(makeBatch(changes...))
		// VPP lists none of them.
		out := w.check()
		require.Equal(t, string(drift.StatusDrifted), out.Status, out.Error)
		assert.Equal(t, lost, out.Checked)
		assert.Equal(t, lost, out.Drifted)
		assert.Equal(t, lost > drift.MaxFindingsPerSubsystem, out.Truncated)
		require.Len(t, out.Findings, drift.MaxFindingsPerSubsystem)
		for i, got := range out.Findings {
			assert.Equal(t, netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 1, byte(i), 0}), 24).String()+" table 0", got.Subject)
		}
	}
}

// TestFibVPPDriftCheckWiring asks the running plugin over its connection.
//
// VALIDATES: the fib-vpp row of the Wiring Test table -- the registration declares
// the subsystem, and the drift-check callback reaches the current writer.
// PREVENTS: a check nothing calls.
// Red when: engineRegistration drops DriftSubsystems or the runner registers no
// OnDriftCheck.
func TestFibVPPDriftCheckWiring(t *testing.T) {
	assert.Equal(t, []string{driftSubsystem}, engineRegistration().DriftSubsystems)

	w := newDriftWriter(t)
	w.program()
	w.loseRoute("10.0.0.0/24")
	p := startTableProbeWith(t, func(uint32) (*fibVPP, error) { return w.f, nil })
	p.requireTable("start", 0)
	result, err := p.mux.CallRPC(p.ctx, "ze-plugin-callback:drift-check", rpc.DriftCheckInput{Subsystem: driftSubsystem})
	require.NoError(t, err)
	var out rpc.DriftCheckOutput
	require.NoError(t, json.Unmarshal(result, &out))
	assert.Equal(t, string(drift.StatusDrifted), out.Status, out.Error)
	assert.Equal(t, []rpc.DriftFinding{finding("10.0.0.0/24 table 0", drift.KindMissing, viaFirst, driftAbsent)}, out.Findings)
}
