//go:build integration && linux && ze_vpp

// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the drift check against a real VPP
// Related: drift.go, drift_record.go -- the check, and the fields it compares
// Related: drift_test.go -- the same check against a fake that answers in the form seen here
// Related: l3vpn_deployment_integration_linux_test.go -- shared VPP container helpers

package fibvpp

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/mpls"

	"github.com/ze-software/ze/internal/component/iface"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	vppDriftCorePG     = "pg0" // main table, MPLS enabled
	vppDriftSecondPG   = "pg1" // main table
	vppDriftInstancePG = "pg2" // the table of testInstanceOne

	vppDriftPeer         = "192.0.2.2" // on vppDriftCorePG
	vppDriftOtherPeer    = "192.0.2.3" // on vppDriftCorePG
	vppDriftPeer6        = "2001:db8:2::2"
	vppDriftSecondPeer   = "198.51.100.2" // on vppDriftSecondPG
	vppDriftInstancePeer = "203.0.113.2"  // on vppDriftInstancePG
	vppDriftPeerMAC      = "02:fe:00:00:00:02"

	vppDriftPlain        = "10.0.1.0/24"  // a gateway through an interface
	vppDriftNoDevice     = "10.0.2.0/24"  // a gateway without an interface
	vppDriftShared       = "10.0.11.0/24" // two label stacks through one gateway
	vppDriftLabeledGroup = "10.0.10.0/24" // two gateways with a label stack each
	vppDriftDiscard      = "10.0.14.0/24"
	vppDriftGateway      = "10.0.29.1"    // the gateway of another route
	vppDriftForeign      = "10.99.0.0/24" // never sent by Ze
	vppDriftSwap         = 2001           // swaps to vppDriftSwapOut
	vppDriftSwapOut      = 3001

	vppDriftViaPeer = "next hop " + vppDriftPeer + ", interface " + vppDriftCorePG
)

// vppDriftRoute is one shape of IP route Ze can send.
type vppDriftRoute struct {
	name   string
	change incomingChange
	// hidden is true when VPP prefers another source for the prefix, so that it
	// does not list the route and the check does not judge it.
	hidden bool
}

// vppDriftLabel is one shape of label entry Ze can send.
type vppDriftLabel struct {
	name  string
	entry mplsfib.Entry
}

func vppDriftVia(prefix, nextHop, device string, more ...func(*incomingChange)) incomingChange {
	change := incomingChange{TableID: testMainTable, Action: routeaction.Add, Prefix: netip.MustParsePrefix(prefix), Interface: device}
	if nextHop != "" {
		change.NextHop = netip.MustParseAddr(nextHop)
	}
	for _, set := range more {
		set(&change)
	}
	return change
}

func vppDriftMember(nextHop, device string, weight uint8, labels ...uint32) sysribevents.ECMPPath {
	return sysribevents.ECMPPath{NextHop: netip.MustParseAddr(nextHop), Interface: device, Weight: weight, Labels: labels}
}

func vppDriftRoutes() []vppDriftRoute {
	members := func(paths ...sysribevents.ECMPPath) func(*incomingChange) {
		return func(c *incomingChange) { c.ECMPPaths = paths }
	}
	backup := func(path sysribevents.ECMPPath) func(*incomingChange) {
		return func(c *incomingChange) { c.Backup = []sysribevents.ECMPPath{path} }
	}
	labels := func(stack ...uint32) func(*incomingChange) {
		return func(c *incomingChange) { c.Labels = stack }
	}
	discard := func(kind sysribevents.RouteType) func(*incomingChange) {
		return func(c *incomingChange) { c.RouteType = kind }
	}
	instance := func(c *incomingChange) { c.TableID = testInstanceOne }
	lookupIn := func(table uint32) func(*incomingChange) {
		return func(c *incomingChange) { c.NextHopTableID = table }
	}
	weight := func(c *incomingChange) { c.Weight = 3 }
	return []vppDriftRoute{
		{name: "IPv4 gateway through an interface", change: vppDriftVia(vppDriftPlain, vppDriftPeer, vppDriftCorePG)},
		{name: "IPv4 gateway without an interface", change: vppDriftVia(vppDriftNoDevice, vppDriftPeer, "")},
		{name: "IPv6 link-local gateway through an interface", change: vppDriftVia("2001:db8:100:3::/64", "fe80::2", vppDriftCorePG)},
		{name: "IPv6 global gateway through an interface", change: vppDriftVia("2001:db8:100:4::/64", vppDriftPeer6, vppDriftCorePG)},
		{name: "IPv6 gateway without an interface", change: vppDriftVia("2001:db8:100:5::/64", vppDriftPeer6, "")},
		{name: "IPv4 route with an IPv6 gateway", change: vppDriftVia("10.0.6.0/24", vppDriftPeer6, vppDriftCorePG)},
		{name: "IPv4 interface only", change: vppDriftVia("10.0.7.0/24", "", vppDriftCorePG)},
		{name: "IPv6 interface only", change: vppDriftVia("2001:db8:100:8::/64", "", vppDriftCorePG)},
		// The members go from the highest interface and address to the lowest,
		// with unequal weights, so that any order VPP gives them shows.
		{name: "equal-cost group", change: vppDriftVia("10.0.9.0/24", "198.51.100.3", vppDriftSecondPG, weight, members(
			vppDriftMember(vppDriftSecondPeer, vppDriftSecondPG, 1),
			vppDriftMember(vppDriftOtherPeer, vppDriftCorePG, 2),
			vppDriftMember(vppDriftPeer, vppDriftCorePG, 1)))},
		{name: "labeled equal-cost group", change: vppDriftVia(vppDriftLabeledGroup, vppDriftSecondPeer, vppDriftSecondPG, labels(420, 520), members(
			vppDriftMember(vppDriftPeer, vppDriftCorePG, 1, 410, 510)))},
		{name: "two label stacks through one gateway", change: vppDriftVia(vppDriftShared, vppDriftPeer, vppDriftCorePG, labels(420, 520), members(
			vppDriftMember(vppDriftPeer, vppDriftCorePG, 1, 410, 510)))},
		{name: "primary and backup", change: vppDriftVia("10.0.12.0/24", vppDriftSecondPeer, vppDriftSecondPG,
			backup(vppDriftMember(vppDriftPeer, vppDriftCorePG, 1)))},
		{name: "labeled primary and backup with a repair label", change: vppDriftVia("10.0.13.0/24", vppDriftSecondPeer, vppDriftSecondPG,
			labels(430), backup(vppDriftMember(vppDriftPeer, vppDriftCorePG, 1, 440, 430)))},
		{name: "blackhole", change: vppDriftVia(vppDriftDiscard, "", "", discard(sysribevents.RouteTypeBlackhole))},
		{name: "unreachable", change: vppDriftVia("10.0.15.0/24", "", "", discard(sysribevents.RouteTypeUnreachable))},
		{name: "prohibit", change: vppDriftVia("10.0.16.0/24", "", "", discard(sysribevents.RouteTypeProhibit))},
		{name: "IPv6 blackhole", change: vppDriftVia("2001:db8:100:17::/64", "", "", discard(sysribevents.RouteTypeBlackhole))},
		{name: "labeled push through an interface", change: vppDriftVia("10.0.18.0/24", vppDriftPeer, vppDriftCorePG, labels(450, 550))},
		{name: "labeled push without an interface", change: vppDriftVia("10.0.19.0/24", vppDriftPeer, "", labels(450, 550))},
		{name: "push of Explicit NULL", change: vppDriftVia("10.0.20.0/24", vppDriftPeer, vppDriftCorePG, labels(0))},
		{name: "IPv6 push with an IPv4 gateway", change: vppDriftVia("2001:db8:100:21::/64", vppDriftPeer, vppDriftCorePG, labels(450, 2))},
		{name: "instance, gateway through an interface", change: vppDriftVia("10.0.22.0/24", vppDriftInstancePeer, vppDriftInstancePG, instance)},
		{name: "instance, gateway without an interface", change: vppDriftVia("10.0.23.0/24", vppDriftInstancePeer, "", instance)},
		{name: "instance, gateway looked up in the main table", change: vppDriftVia("10.0.24.0/24", vppDriftPeer, "", instance, lookupIn(testMainTable))},
		{name: "instance, labeled push through an interface", change: vppDriftVia("10.0.25.0/24", vppDriftPeer, vppDriftCorePG, instance, labels(460, 560))},
		{name: "next-table from an instance to the main table", change: vppDriftVia("10.0.26.0/24", "", "", instance, lookupIn(testMainTable))},
		{name: "next-table from the main table to an instance", change: vppDriftVia("10.0.27.0/24", "", "", lookupIn(testInstanceOne))},
		// The route that uses this gateway makes VPP hold an entry of its own for it,
		// which stays when the host route of Ze is gone.
		{name: "host route to a gateway", change: vppDriftVia(vppDriftGateway+"/32", vppDriftPeer, vppDriftCorePG)},
		{name: "route through that gateway", change: vppDriftVia("10.0.30.0/24", vppDriftGateway, "")},
		{name: "prefix that is also connected", change: vppDriftVia("198.51.100.0/24", vppDriftPeer, vppDriftCorePG), hidden: true},
	}
}

func vppDriftLabels() []vppDriftLabel {
	entry := func(op mplsfib.Op, in uint32, nextHop string, out ...uint32) mplsfib.Entry {
		e := mplsfib.Entry{Action: mplsfib.ActionAdd, Op: op, InLabel: in, OutLabels: out, Source: 1}
		if nextHop != "" {
			e.NextHop = netip.MustParseAddr(nextHop)
		}
		return e
	}
	egress := func(in, table uint32, fec string) mplsfib.Entry {
		e := entry(mplsfib.OpPop, in, "")
		e.TableID, e.FEC = table, netip.MustParsePrefix(fec)
		return e
	}
	return []vppDriftLabel{
		{name: "swap", entry: entry(mplsfib.OpSwap, vppDriftSwap, vppDriftPeer, vppDriftSwapOut)},
		{name: "swap to two labels", entry: entry(mplsfib.OpSwap, 2002, vppDriftPeer, 3002, 3003)},
		{name: "swap with an IPv6 gateway", entry: entry(mplsfib.OpSwap, 2003, vppDriftPeer6, 3004)},
		{name: "swap to Explicit NULL", entry: entry(mplsfib.OpSwap, 2004, vppDriftPeer, 0)},
		// The route to this gateway names no interface, so neither does the swap.
		{name: "swap with a recursive gateway", entry: entry(mplsfib.OpSwap, 2005, "10.0.2.9", 3005)},
		{name: "penultimate pop", entry: entry(mplsfib.OpPop, 2006, vppDriftPeer)},
		{name: "IPv4 egress pop into the main table", entry: egress(2007, testMainTable, "10.0.0.0/8")},
		{name: "IPv6 egress pop into the main table", entry: egress(2008, testMainTable, "2001:db8::/32")},
		{name: "IPv4 egress pop into an instance", entry: egress(2009, testInstanceOne, "10.0.0.0/8")},
		{name: "IPv6 egress pop into an instance", entry: egress(2010, testInstanceOne, "2001:db8::/32")},
	}
}

// vppDriftSentKey is the key of an IP route as a request names it.
type vppDriftSentKey struct {
	table  uint32
	prefix ip_types.Prefix
}

// vppDriftRecorder keeps the last add of each route and label on its way to VPP,
// so that an answer can be read beside what Ze sent.
type vppDriftRecorder struct {
	api.Channel
	routes map[vppDriftSentKey]ip.IPRouteV2
	labels map[labelPosition]mpls.MplsRoute
}

func (r *vppDriftRecorder) SendRequest(msg api.Message) api.RequestCtx {
	switch req := msg.(type) {
	case *ip.IPRouteAddDelV2:
		if req.IsAdd {
			r.routes[vppDriftSentKey{table: req.Route.TableID, prefix: req.Route.Prefix}] = req.Route
		}
	case *mpls.MplsRouteAddDel:
		if req.MrIsAdd {
			r.labels[labelPosition{inLabel: req.MrRoute.MrLabel, eos: req.MrRoute.MrEos}] = req.MrRoute
		}
	}
	return r.Channel.SendRequest(msg)
}

// vppDriftWant is what the test knows of one position Ze installed.
type vppDriftWant struct {
	name   string
	hidden bool
}

// vppDriftAnswer is one route as VPP listed it. source is set for an IP route,
// and eosProto for a label.
type vppDriftAnswer struct {
	source   uint8
	eosProto uint8
	paths    []fib_types.FibPath
}

// vppDriftLab is a settled writer on a live VPP. ch is a channel of the test, for
// reads and for the changes Ze does not know of.
type vppDriftLab struct {
	f    *fibVPP
	ch   api.Channel
	sent *vppDriftRecorder
	want map[driftPosition]vppDriftWant
}

// TestVPPDriftDeployment runs the drift check on live VPP v26.06 in
// ze-vpp-deployment:latest. It installs each shape of route and label Ze sends
// through the writer fib-vpp opens, and logs every path as Ze sent it and as VPP
// answers it. Then it changes VPP through the binary API, and sets a link down.
// The test sets replayCompleted itself, because no system RIB runs here.
//
// VALIDATES: spec-dataplane-drift-coverage-and-monitoring A-2 and AC-3 -- VPP
// lists an unchanged route in the form Ze sent it in, every route that no other
// source hides is counted, and each real change gives its one finding.
// PREVENTS: a finding reported every drift-interval on a healthy VPP router.
// Red when: appendPath compares a field that VPP gives back changed, or leaves
// out the gateway or a label; oneStackPerNextHop keeps a second stack for one
// gateway, so that a bucket has no labels; judgeUnlisted reports a hidden route, or hiddenRoute takes the entry VPP
// keeps for a gateway as one that hides it; dumpSourceRoutes or dumpLabelTable
// loses a route.
func TestVPPDriftDeployment(t *testing.T) {
	conn, vppctl := startVPPDriftContainer(t, "256M", "64M")
	lab := openVPPDriftLab(t, conn, vppctl)

	lab.install(t)
	answers := lab.answers(t)
	for _, at := range slices.SortedFunc(maps.Keys(lab.want), driftPosition.compare) {
		t.Log(lab.describe(at, answers))
		lab.assertJudged(t, at, answers)
	}
	// VPP keeps one label stack for each gateway, so Ze sends the first of the two
	// stacks of vppDriftShared alone. The group has one stack for each gateway.
	assertBucketsLabeled(t, vppctl("show", "ip", "fib", "table", "0", vppDriftShared), "420", 1)
	assertBucketsLabeled(t, vppctl("show", "ip", "fib", "table", "0", vppDriftLabeledGroup), "", 2)
	lab.requireFindings(t)
	if t.Failed() {
		t.Fatal("the unchanged routes did not pass, so a change would prove nothing")
	}

	for _, tc := range lab.changes() {
		t.Run(tc.name, func(t *testing.T) {
			tc.change(t)
			lab.requireFindings(t, tc.want)
			if tc.undo != nil {
				tc.undo(t)
			}
			// The writer sends everything again, as it does for a replay.
			lab.install(t)
			lab.requireFindings(t)
		})
	}

	t.Run("link down and up", func(t *testing.T) {
		for _, flags := range []interface_types.IfStatusFlags{0, interface_types.IF_STATUS_API_FLAG_ADMIN_UP} {
			index := resolveVPPL3VPNSwIfIndex(t, lab.ch, vppDriftCorePG)
			require.NoError(t, lab.ch.SendRequest(&interfaces.SwInterfaceSetFlags{SwIfIndex: index, Flags: flags}).
				ReceiveReply(&interfaces.SwInterfaceSetFlagsReply{}))
			lab.requireFindings(t)
		}
	})
}

const (
	vppDriftFullTable  = 1_000_000
	vppDriftFullPrefix = 24
	// vppDriftFullFirst is 11.0.0.0. The /24 prefixes from there end at 26.66.63.0,
	// so none of them holds an address of an interface.
	vppDriftFullFirst = 11 << 24
	vppDriftFullBatch = 10_000
)

// TestVPPDriftFullTableDeployment checks a full IPv4 table on live VPP v26.06 in
// ze-vpp-deployment:latest. It installs 1,000,000 routes through the writer fib-vpp
// opens, then runs one check and logs its time. The time counts only without the
// race detector, which slows the work that Ze does for each route.
//
// VALIDATES: a check of a full table completes inside drift.CheckTimeout, counts
// every route and finds nothing.
// PREVENTS: a check that stops forwarding and then answers nothing, because its
// caller stopped waiting.
// Red when: the check of 1,000,000 routes takes longer than drift.CheckTimeout,
// GoVPP drops a listed route because Ze reads too slowly, or a dump waits longer
// than the reply timeout.
func TestVPPDriftFullTableDeployment(t *testing.T) {
	conn, vppctl := startVPPDriftContainer(t, "3G", "512M")
	lab := openVPPDriftLab(t, conn, vppctl)
	lab.f.routes.ch = lab.sent.Channel // the recorder would keep every request

	loading := time.Now()
	changes := make([]incomingChange, 0, vppDriftFullBatch)
	for i := range uint32(vppDriftFullTable) {
		var octets [4]byte
		binary.BigEndian.PutUint32(octets[:], vppDriftFullFirst+i<<(32-vppDriftFullPrefix))
		changes = append(changes, incomingChange{
			TableID: testMainTable, Action: routeaction.Add, Interface: vppDriftCorePG,
			Prefix:  netip.PrefixFrom(netip.AddrFrom4(octets), vppDriftFullPrefix),
			NextHop: netip.MustParseAddr(vppDriftPeer),
		})
		if len(changes) < vppDriftFullBatch {
			continue
		}
		lab.f.processEvent(makeBatch(changes...))
		require.Empty(t, lab.f.routeFailures, "VPP did not take a route")
		changes = changes[:0]
	}
	require.Empty(t, changes, "the last batch was not sent")
	t.Logf("installed %d routes in %s", vppDriftFullTable, time.Since(loading))

	began := time.Now()
	out := answerDriftCheck(lab.f, nil)
	took := time.Since(began)
	t.Logf("checked %d routes in %s, and the limit is %s", out.Checked, took, drift.CheckTimeout)

	require.Empty(t, out.Error)
	assert.Equal(t, string(drift.StatusClean), out.Status)
	assert.Equal(t, vppDriftFullTable, out.Checked)
	assert.Zero(t, out.Drifted)
	assert.Empty(t, out.Findings)
	assert.Less(t, took, drift.CheckTimeout)
}

// vppDriftBucket finds each bucket of the load balance in `show ip fib`. What a
// bucket stacks on is on lines of its own, with no bucket number in front.
var vppDriftBucket = regexp.MustCompile(`(?m)^\s*\[\d+\] \[@\d+\]: .*$`)

// assertBucketsLabeled requires that VPP spreads a prefix over count buckets, and
// that each one pushes labels, outer first when outer is not empty. A bucket without
// labels sends its share of the flows out as plain IP.
func assertBucketsLabeled(t *testing.T, fib, outer string, count int) {
	t.Helper()
	t.Logf("show ip fib:\n%s", fib)
	buckets := vppDriftBucket.FindAllString(fib, -1)
	assert.Len(t, buckets, count)
	for _, bucket := range buckets {
		assert.Contains(t, bucket, "mpls-label[")
		assert.Contains(t, bucket, ":["+outer)
	}
}

// vppDriftChange is one change of VPP that Ze does not know of.
type vppDriftChange struct {
	name   string
	change func(t *testing.T)
	// undo removes what the writer does not replace. nil when it replaces it all.
	undo func(t *testing.T)
	want rpc.DriftFinding
}

func (l *vppDriftLab) changes() []vppDriftChange {
	plain := driftPosition{prefix: netip.MustParsePrefix(vppDriftPlain)}
	bottom := driftPosition{label: true, number: vppDriftSwap, eos: 1}
	above := driftPosition{label: true, number: vppDriftSwap, eos: 0}
	noDevice := driftPosition{prefix: netip.MustParsePrefix(vppDriftNoDevice)}
	foreign := netip.MustParsePrefix(vppDriftForeign)
	// other is the path of the route at one position with another gateway.
	other := func(at driftPosition) []fib_types.FibPath {
		paths := slices.Clone(l.sentPaths(at))
		paths[0].Proto, paths[0].Nh.Address = nextHopAddress(netip.MustParseAddr(vppDriftOtherPeer))
		return paths
	}
	const (
		viaOther = "next hop " + vppDriftOtherPeer + ", interface " + vppDriftCorePG
		swapped  = vppDriftViaPeer + ", labels 3001"
	)
	return []vppDriftChange{
		{
			name:   "route deleted",
			change: func(t *testing.T) { l.sendRoute(t, false, plain.prefix, nil) },
			want:   finding("10.0.1.0/24 table 0", drift.KindMissing, vppDriftViaPeer, driftAbsent),
		},
		{
			name:   "discard deleted",
			change: func(t *testing.T) { l.sendRoute(t, false, netip.MustParsePrefix(vppDriftDiscard), nil) },
			want:   finding("10.0.14.0/24 table 0", drift.KindMissing, "blackhole", driftAbsent),
		},
		{
			name:   "next hop changed",
			change: func(t *testing.T) { l.sendRoute(t, true, plain.prefix, other(plain)) },
			want:   finding("10.0.1.0/24 table 0", drift.KindMismatch, vppDriftViaPeer, viaOther),
		},
		{
			name:   "next hop without an interface changed",
			change: func(t *testing.T) { l.sendRoute(t, true, noDevice.prefix, other(noDevice)) },
			want: finding("10.0.2.0/24 table 0", drift.KindMismatch,
				"next hop 192.0.2.2 looked up in table 0", "next hop 192.0.2.3 looked up in table 0"),
		},
		{
			name:   "host route to a gateway deleted",
			change: func(t *testing.T) { l.sendRoute(t, false, netip.MustParsePrefix(vppDriftGateway+"/32"), nil) },
			want:   finding("10.0.29.1/32 table 0", drift.KindMissing, vppDriftViaPeer, driftAbsent),
		},
		{
			name:   "route added under the source of Ze",
			change: func(t *testing.T) { l.sendRoute(t, true, foreign, other(plain)) },
			undo:   func(t *testing.T) { l.sendRoute(t, false, foreign, nil) },
			want:   finding("10.99.0.0/24 table 0", drift.KindExtra, driftAbsent, viaOther),
		},
		{
			name:   "label deleted at the bottom of the stack",
			change: func(t *testing.T) { l.sendLabel(t, false, bottom, nil) },
			want:   finding("label 2001 eos 1", drift.KindMissing, swapped, driftAbsent),
		},
		{
			name:   "label deleted above other labels",
			change: func(t *testing.T) { l.sendLabel(t, false, above, nil) },
			want:   finding("label 2001 eos 0", drift.KindMissing, swapped, driftAbsent),
		},
		{
			name: "out-label changed",
			change: func(t *testing.T) {
				paths := slices.Clone(l.sentPaths(bottom))
				paths[0].LabelStack[0].Label = 3999
				l.sendLabel(t, true, bottom, paths)
			},
			want: finding("label 2001 eos 1", drift.KindMismatch, swapped, vppDriftViaPeer+", labels 3999"),
		},
	}
}

// sendRoute changes a route of VPP table 0 under the source of Ze, past the writer.
func (l *vppDriftLab) sendRoute(t *testing.T, isAdd bool, prefix netip.Prefix, paths []fib_types.FibPath) {
	t.Helper()
	req := &ip.IPRouteAddDelV2{IsAdd: isAdd, Route: ip.IPRouteV2{
		Prefix: toVPPPrefix(prefix), Src: l.f.routes.id, NPaths: uint8(len(paths)), Paths: paths, //nolint:gosec // one path
	}}
	require.NoError(t, l.ch.SendRequest(req).ReceiveReply(&ip.IPRouteAddDelV2Reply{}))
}

// sendLabel changes one stack position of a label Ze installed, past the writer.
func (l *vppDriftLab) sendLabel(t *testing.T, isAdd bool, at driftPosition, paths []fib_types.FibPath) {
	t.Helper()
	route := l.sent.labels[labelPosition{inLabel: at.number, eos: at.eos}]
	route.MrPaths, route.MrNPaths = paths, uint8(len(paths)) //nolint:gosec // one path
	req := &mpls.MplsRouteAddDel{MrIsAdd: isAdd, MrRoute: route}
	require.NoError(t, l.ch.SendRequest(req).ReceiveReply(&mpls.MplsRouteAddDelReply{}))
}

// install sends every shape through the writer. A shape that VPP refuses fails
// the test and is no longer expected, so the others are still judged.
func (l *vppDriftLab) install(t *testing.T) {
	t.Helper()
	l.want = make(map[driftPosition]vppDriftWant)
	routes := vppDriftRoutes()
	for i := range routes {
		shape := &routes[i]
		l.f.processEvent(makeBatch(shape.change))
		table, err := vppTableOf(shape.change.TableID, l.f.srv6TableID)
		require.NoError(t, err)
		if failure, failed := l.f.routeFailures[srv6RouteKey{prefix: shape.change.Prefix, table: table}]; failed {
			t.Errorf("%s (%s): %s", shape.name, shape.change.Prefix, failure.text())
			continue
		}
		l.want[driftPosition{number: table, prefix: shape.change.Prefix}] = vppDriftWant{
			name: shape.name, hidden: shape.hidden}
	}
	require.Empty(t, l.f.tableRefusals)

	labels := vppDriftLabels()
	for i := range labels {
		shape := &labels[i]
		var refused error
		l.f.handleMPLSEntry(&mplsfib.EntryBatch{
			Entries:     []mplsfib.Entry{shape.entry},
			Acknowledge: func(err error) { refused = err },
		})
		if refused != nil {
			t.Errorf("%s (label %d): %v", shape.name, shape.entry.InLabel, refused)
			continue
		}
		for eos := range uint8(2) {
			l.want[driftPosition{label: true, number: shape.entry.InLabel, eos: eos}] = vppDriftWant{name: shape.name}
		}
	}
}

// requireFindings runs the check and requires exactly want, and every installed
// position counted. It logs the fields of each finding that is there.
func (l *vppDriftLab) requireFindings(t *testing.T, want ...rpc.DriftFinding) {
	t.Helper()
	out := answerDriftCheck(l.f, nil)
	require.Empty(t, out.Error)
	status := drift.StatusClean
	if len(want) > 0 {
		status = drift.StatusDrifted
	}
	good := assert.Equal(t, string(status), out.Status)
	judged := 0
	for _, position := range l.want {
		if !position.hidden {
			judged++
		}
	}
	good = assert.Equal(t, judged, out.Checked) && good
	good = assert.Equal(t, len(want), out.Drifted) && good
	good = assert.ElementsMatch(t, want, out.Findings) && good
	if good {
		return
	}
	answers := l.answers(t)
	positions := make(map[string]driftPosition, len(answers))
	for at := range l.want {
		positions[at.subject()] = at
	}
	for at := range answers {
		positions[at.subject()] = at
	}
	for _, found := range out.Findings {
		t.Logf("%s %s: expected %q, actual %q\n%s", found.Kind, found.Subject, found.Expected, found.Actual,
			l.describe(positions[found.Subject], answers))
	}
}

// assertJudged requires that VPP answers with the form Ze recorded, or with another
// source for a hidden route. A clean answer alone does not say which fields the
// check compared.
func (l *vppDriftLab) assertJudged(t *testing.T, at driftPosition, answers map[driftPosition]vppDriftAnswer) {
	t.Helper()
	want := l.want[at]
	answer, listed := answers[at]
	if want.hidden {
		assert.False(t, listed, "%s, %s: VPP lists a route that another source hides", at.subject(), want.name)
		reply := &ip.IPRouteLookupV2Reply{}
		req := &ip.IPRouteLookupV2{TableID: at.number, Exact: 1, Prefix: toVPPPrefix(at.prefix)}
		require.NoError(t, l.ch.SendRequest(req).ReceiveReply(reply))
		assert.NotEqual(t, l.f.routes.id, reply.Route.Src, "%s, %s", at.subject(), want.name)
		t.Logf("%s: VPP forwards the prefix by source %d", at.subject(), reply.Route.Src)
		return
	}
	if !assert.True(t, listed, "%s, %s: VPP does not list it", at.subject(), want.name) {
		return
	}
	assert.Equal(t, routeForm(nil, l.sentPaths(at)), routeForm(nil, answer.paths), "%s, %s: VPP answers with another form", at.subject(), want.name)
	if !at.label {
		assert.Equal(t, l.f.routes.id, answer.source, "%s, %s: the source VPP answers with", at.subject(), want.name)
	}
}

// answers lists the routes of Ze's source and MPLS table 0.
func (l *vppDriftLab) answers(t *testing.T) map[driftPosition]vppDriftAnswer {
	t.Helper()
	answers := make(map[driftPosition]vppDriftAnswer)
	require.NoError(t, dumpSourceRoutes(l.ch, l.f.routes.id, func(key ipRouteKey, route *ip.IPRouteV2) {
		answers[driftPosition{number: key.table, prefix: key.prefix}] = vppDriftAnswer{source: route.Src, paths: route.Paths}
	}))
	require.NoError(t, dumpLabelTable(l.ch, func(position labelPosition, route *mpls.MplsRoute) {
		answers[driftPosition{label: true, number: position.inLabel, eos: position.eos}] = vppDriftAnswer{
			eosProto: route.MrEosProto, paths: route.MrPaths}
	}))
	return answers
}

// sentPaths is the last path list Ze sent for the position.
func (l *vppDriftLab) sentPaths(at driftPosition) []fib_types.FibPath {
	if at.label {
		return l.sent.labels[labelPosition{inLabel: at.number, eos: at.eos}].MrPaths
	}
	return l.sent.routes[vppDriftSentKey{table: at.number, prefix: toVPPPrefix(at.prefix)}].Paths
}

// describe writes each field of the position as Ze sent it and as VPP answers it,
// and names the fields that differ whatever the order of the paths.
func (l *vppDriftLab) describe(at driftPosition, answers map[driftPosition]vppDriftAnswer) string {
	sent := l.sentPaths(at)
	answer, listed := answers[at]
	var sb strings.Builder
	want := l.want[at]
	fmt.Fprintf(&sb, "%s [%s]\n", at.subject(), want.name)
	for i := range sent {
		fmt.Fprintf(&sb, "  sent %d: %s\n", i, vppDriftPathText(&sent[i]))
	}
	if !listed {
		sb.WriteString("  VPP lists no such route")
		return sb.String()
	}
	for i := range answer.paths {
		fmt.Fprintf(&sb, "  VPP  %d: %s\n", i, vppDriftPathText(&answer.paths[i]))
	}
	if at.label {
		fmt.Fprintf(&sb, "  eos-proto %d\n", answer.eosProto)
	} else {
		fmt.Fprintf(&sb, "  source %d, the one of Ze is %d\n", answer.source, l.f.routes.id)
	}
	fmt.Fprintf(&sb, "  fields that differ: %v", vppDriftFieldsChanged(sent, answer.paths))
	return sb.String()
}

// vppDriftField is one field of a VPP path, as text.
type vppDriftField struct{ name, value string }

func vppDriftFields(p *fib_types.FibPath) []vppDriftField {
	number := func(value uint32) string { return strconv.FormatUint(uint64(value), 10) }
	nextHop := fmt.Sprintf("%x", p.Nh.Address.XXX_UnionData)
	if gateway := pathGateway(p); gateway.IsValid() {
		nextHop = gateway.String()
	}
	var labels strings.Builder
	for i := range min(int(p.NLabels), len(p.LabelStack)) {
		label := &p.LabelStack[i]
		fmt.Fprintf(&labels, "{%d ttl=%d exp=%d uniform=%d}", label.Label, label.TTL, label.Exp, label.IsUniform)
	}
	return []vppDriftField{
		{"sw_if_index", number(p.SwIfIndex)},
		{"table_id", number(p.TableID)},
		{"rpf_id", number(p.RpfID)},
		{"weight", number(uint32(p.Weight))},
		{"preference", number(uint32(p.Preference))},
		{"type", p.Type.String()},
		{"flags", p.Flags.String()},
		{"proto", p.Proto.String()},
		{"nh", nextHop},
		{"via_label", number(p.Nh.ViaLabel)},
		{"obj_id", number(p.Nh.ObjID)},
		{"n_labels", number(uint32(p.NLabels))},
		{"labels", "[" + labels.String() + "]"},
	}
}

func vppDriftPathText(p *fib_types.FibPath) string {
	fields := vppDriftFields(p)
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		parts = append(parts, field.name+"="+field.value)
	}
	return strings.Join(parts, " ")
}

// vppDriftFieldsChanged names each field whose values over all paths differ.
func vppDriftFieldsChanged(sent, got []fib_types.FibPath) []string {
	values := func(paths []fib_types.FibPath) map[string][]string {
		byName := make(map[string][]string)
		for i := range paths {
			for _, field := range vppDriftFields(&paths[i]) {
				byName[field.name] = append(byName[field.name], field.value)
			}
		}
		for name := range byName {
			slices.Sort(byName[name])
		}
		return byName
	}
	before, after := values(sent), values(got)
	var changed []string
	for _, field := range vppDriftFields(&fib_types.FibPath{}) {
		if !slices.Equal(before[field.name], after[field.name]) {
			changed = append(changed, field.name)
		}
	}
	return changed
}

// openVPPDriftLab gives VPP its interfaces and the table of an instance, and opens
// the writer on it with the opener fib-vpp uses.
func openVPPDriftLab(t *testing.T, conn *vppcomp.Connector, vppctl func(...string) string) *vppDriftLab {
	t.Helper()
	ch, err := conn.NewChannel()
	require.NoError(t, err)
	t.Cleanup(ch.Close)
	require.NoError(t, ch.CheckCompatiblity(
		&ip.IPTableAddDel{}, &ip.IPTableAddDelReply{},
		&ip.IPRouteAddDelV2{}, &ip.IPRouteAddDelV2Reply{},
		&ip.IPRouteV2Dump{}, &ip.IPRouteV2Details{},
		&ip.IPRouteLookupV2{}, &ip.IPRouteLookupV2Reply{},
		&mpls.MplsRouteAddDel{}, &mpls.MplsRouteAddDelReply{},
		&mpls.MplsRouteDump{}, &mpls.MplsRouteDetails{},
	))
	for _, isIP6 := range []bool{false, true} {
		req := &ip.IPTableAddDel{IsAdd: true, Table: ip.IPTable{TableID: testInstanceOne, IsIP6: isIP6, Name: "drift"}}
		require.NoError(t, ch.SendRequest(req).ReceiveReply(&ip.IPTableAddDelReply{}))
	}
	instanceTable := strconv.Itoa(testInstanceOne)
	for _, cmd := range []string{
		"create packet-generator interface " + vppDriftCorePG,
		"set interface ip address " + vppDriftCorePG + " 192.0.2.1/24",
		"set interface ip address " + vppDriftCorePG + " 2001:db8:2::1/64",
		"set interface state " + vppDriftCorePG + " up",
		"set ip neighbor " + vppDriftCorePG + " " + vppDriftPeer + " " + vppDriftPeerMAC + " static",
		"set ip neighbor " + vppDriftCorePG + " " + vppDriftPeer6 + " " + vppDriftPeerMAC + " static",
		"create packet-generator interface " + vppDriftSecondPG,
		"set interface ip address " + vppDriftSecondPG + " 198.51.100.1/24",
		"set interface state " + vppDriftSecondPG + " up",
		"create packet-generator interface " + vppDriftInstancePG,
		"set interface ip table " + vppDriftInstancePG + " " + instanceTable,
		"set interface ip6 table " + vppDriftInstancePG + " " + instanceTable,
		"set interface ip address " + vppDriftInstancePG + " 203.0.113.1/24",
		"set interface state " + vppDriftInstancePG + " up",
	} {
		vppctl(strings.Fields(cmd)...)
	}

	require.NoError(t, registerTableIface())
	require.NoError(t, iface.LoadBackend("vpp"))
	t.Cleanup(func() { assert.NoError(t, iface.CloseBackend()) })
	for _, name := range []string{vppDriftCorePG, vppDriftSecondPG, vppDriftInstancePG} {
		testVPPIfaceIndices.Store(name, int(resolveVPPL3VPNSwIfIndex(t, ch, name)))
		t.Cleanup(func() { testVPPIfaceIndices.Delete(name) })
	}

	f, err := openFibVPPWriter(conn, 0, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, f.backend.close()) })
	sent := &vppDriftRecorder{Channel: f.routes.ch, routes: make(map[vppDriftSentKey]ip.IPRouteV2), labels: make(map[labelPosition]mpls.MplsRoute)}
	f.routes.ch = sent
	labelWriter, ok := f.mplsBackend.(*govppMPLSBackend)
	require.True(t, ok, "the writer holds %T", f.mplsBackend)
	labelWriter.ch = sent
	require.NoError(t, f.ensureMPLSTableLocked())
	f.replayCompleted.Store(true)
	require.NoError(t, ch.SendRequest(&mpls.SwInterfaceSetMplsEnable{
		SwIfIndex: resolveVPPL3VPNSwIfIndex(t, ch, vppDriftCorePG), Enable: true,
	}).ReceiveReply(&mpls.SwInterfaceSetMplsEnableReply{}))
	return &vppDriftLab{f: f, ch: ch, sent: sent}
}

// startVPPDriftContainer runs VPP in a container of its own, and answers a
// connection to it and its command line. mainHeap and statsSegment are the sizes of
// VPP's main heap and of its statistics segment, which holds two counters for each
// route.
func startVPPDriftContainer(t *testing.T, mainHeap, statsSegment string) (*vppcomp.Connector, func(...string) string) {
	t.Helper()
	docker := interoplab.NewDocker()
	if err := docker.Probe(t.Context()); err != nil {
		t.Fatalf("docker is required for %s: %v", t.Name(), err)
	}
	sockDir := t.TempDir()
	settings := &vppcomp.VPPSettings{
		Enabled:   true,
		APISocket: vppcomp.DefaultAPISocket,
		Memory:    vppcomp.MemorySettings{MainHeap: mainHeap, HugepageSize: "default", Buffers: 16384},
		Stats:     vppcomp.StatsSettings{SegmentSize: statsSegment, SocketPath: vppcomp.DefaultStatsSocket, PollInterval: 30},
		LCP:       vppcomp.LCPSettings{Enabled: false},
		Plugins:   vppcomp.PluginSettings{DPDK: new(false)},
	}
	var startup bytes.Buffer
	require.NoError(t, vppcomp.GenerateStartupConf(&startup, settings, vppcomp.CPUInventory{}))
	require.NoError(t, os.WriteFile(filepath.Join(sockDir, "startup.conf"), startup.Bytes(), 0o600))

	ctx := t.Context()
	container := "ze-vpp-drift-" + strconv.Itoa(os.Getpid())
	t.Cleanup(func() {
		if t.Failed() {
			if log, err := os.ReadFile(filepath.Join(sockDir, "vpp.log")); err == nil { //nolint:gosec // test-owned log file in t.TempDir()
				t.Logf("vpp.log:\n%s", log)
			}
		}
		removal, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := docker.RemoveContainer(removal, container); err != nil {
			t.Errorf("remove %s: %v", container, err)
		}
	})
	if err := docker.RunDetached(ctx, interoplab.DetachedContainer{
		Name:         container,
		Image:        vppL3VPNDeploymentImage,
		Capabilities: []string{"NET_ADMIN", "SYS_ADMIN", "IPC_LOCK"},
		Mounts: []interoplab.Mount{
			{Source: sockDir, Target: vppcomp.DefaultRunDir},
			{Source: sockDir, Target: "/var/log/ze-vpp"},
		},
		Entrypoint: "/usr/bin/vpp",
		Command:    []string{"-c", vppcomp.DefaultRunDir + "/startup.conf"},
	}); err != nil {
		t.Fatalf("start %s: %v. Fix: `./le build vpp deployment` builds the image", vppL3VPNDeploymentImage, err)
	}

	run := func(argv ...string) string {
		t.Helper()
		result, err := docker.Exec(ctx, container, argv, nil)
		if err != nil {
			t.Fatalf("%v: %v (stdout=%q stderr=%q)", argv, err, result.Stdout, result.Stderr)
		}
		return result.Stdout
	}
	vppctl := func(args ...string) string {
		t.Helper()
		return run(append([]string{"vppctl", "-s", vppL3VPNCLISocket}, args...)...)
	}
	apiSock := filepath.Join(sockDir, "api.sock")
	waitForVPPL3VPNSockets(t, apiSock, filepath.Join(sockDir, "cli.sock"))
	run("chmod", "0666", vppcomp.DefaultAPISocket)
	t.Logf("VPP version: %s", strings.TrimSpace(vppctl("show", "version")))

	conn := vppcomp.NewConnector(apiSock)
	require.NoError(t, conn.Connect(ctx, 10, 200*time.Millisecond))
	t.Cleanup(conn.Close)
	return conn, vppctl
}
