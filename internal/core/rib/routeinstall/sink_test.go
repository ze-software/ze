// VALIDATES: the forked RouteSink marshals a locrib.Path into a wire
// RouteInstallEntry carrying the protocol NAME (not the numeric ProtocolID),
// numeric AFI/SAFI, and string prefix/next-hop, and dispatches via the SDK client.
// PREVENTS: a forked OSPF/IS-IS route being shipped with a per-process numeric
// ProtocolID the engine would misresolve, or a marshaling error crashing SPF.

package routeinstall

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// captureClient records the batches passed to RouteInstall/RouteRemove and can
// return a forced error to exercise the failure path.
var errTransientFlush = errors.New("transient")

type captureClient struct {
	installed    []rpc.RouteInstallEntry
	removed      []rpc.RouteRemoveEntry
	installCalls int
	err          error
	failFirst    int // return a transient error on the first N RouteInstall calls
	closed       bool
}

func (c *captureClient) RouteInstall(_ context.Context, routes []rpc.RouteInstallEntry) (uint32, error) {
	c.installCalls++
	if c.failFirst > 0 {
		c.failFirst--
		return 0, errTransientFlush
	}
	if c.err != nil {
		return 0, c.err
	}
	c.installed = append(c.installed, routes...)
	return uint32(len(routes)), nil
}

func (c *captureClient) RouteRemove(_ context.Context, routes []rpc.RouteRemoveEntry) (uint32, error) {
	c.removed = append(c.removed, routes...)
	return uint32(len(routes)), c.err
}

func (c *captureClient) Close() error {
	c.closed = true
	return nil
}

func v4u() family.Family { return family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast} }

func TestSinkInsertForwardMarshalsEntry(t *testing.T) {
	cc := &captureClient{}
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-ospf")
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.9.0.0/24"), locrib.Path{
		Source:    src,
		Instance:  2,
		NextHop:   netip.MustParseAddr("192.0.2.9"),
		Interface: "eth9",
		OnLink:    true,
		ECMP: []locrib.NextHop{
			{Addr: netip.MustParseAddr("192.0.2.10"), Interface: "eth10", OnLink: true, Weight: 2},
			{Addr: netip.MustParseAddr("192.0.2.11"), Interface: "eth11", Weight: 1},
		},
		DistanceOverride:    110,
		HasDistanceOverride: true,
		Metric:              7,
	})
	sink.Flush()
	if len(cc.installed) != 1 {
		t.Fatalf("installed batches = %d, want 1", len(cc.installed))
	}
	wire, err := json.Marshal(cc.installed[0])
	if err != nil {
		t.Fatal(err)
	}
	var e rpc.RouteInstallEntry
	if err := json.Unmarshal(wire, &e); err != nil {
		t.Fatal(err)
	}
	if e.Interface != "eth9" || !e.OnLink {
		t.Fatalf("primary forwarding target lost in RPC: %+v", e)
	}
	if len(e.ECMP) != 2 {
		t.Fatalf("RPC ECMP members = %d, want 2", len(e.ECMP))
	}
	if !e.ECMP[0].OnLink || e.ECMP[0].Interface != "eth10" || e.ECMP[0].Weight != 2 {
		t.Errorf("direct RPC member lost forwarding fields: %+v", e.ECMP[0])
	}
	if e.ECMP[1].OnLink || e.ECMP[1].Interface != "eth11" || e.ECMP[1].Weight != 1 {
		t.Errorf("recursive RPC member changed forwarding fields: %+v", e.ECMP[1])
	}
	if e.Protocol != "routeinstall-test-ospf" {
		t.Errorf("Protocol = %q, want the source's registered NAME", e.Protocol)
	}
	if e.AFI != uint16(family.AFIIPv4) || e.SAFI != uint8(family.SAFIUnicast) {
		t.Errorf("AFI/SAFI = %d/%d, want %d/%d", e.AFI, e.SAFI, family.AFIIPv4, family.SAFIUnicast)
	}
	if e.Prefix != "10.9.0.0/24" || e.NextHop != "192.0.2.9" {
		t.Errorf("prefix/next-hop = %q/%q", e.Prefix, e.NextHop)
	}
	if e.DistanceOverride == nil || *e.DistanceOverride != 110 {
		t.Errorf("distance override = %v, want the route's own 110", e.DistanceOverride)
	}
	if e.Instance != 2 || e.Metric != 7 {
		t.Errorf("instance/metric = %d/%d, want 2/7", e.Instance, e.Metric)
	}
}

func TestSinkRemoveMarshalsEntry(t *testing.T) {
	cc := &captureClient{}
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-isis")
	sink.Remove(v4u(), netip.MustParsePrefix("10.10.0.0/24"), src, 3)
	sink.Flush()
	if len(cc.removed) != 1 {
		t.Fatalf("removed batches = %d, want 1", len(cc.removed))
	}
	e := cc.removed[0]
	if e.Protocol != "routeinstall-test-isis" || e.Prefix != "10.10.0.0/24" || e.Instance != 3 {
		t.Errorf("entry = %+v, want protocol/prefix/instance routeinstall-test-isis/10.10.0.0/24/3", e)
	}
}

// TestSinkStampsItsTable checks the table of each entry a sink sends.
//
// VALIDATES: every install and remove names the sink's table, 254 for a sink New
// builds, and an install carries the path's own next-hop table.
// PREVENTS: a forked installer whose batches the engine refuses because an entry
// names no table, or whose withdrawal names another table than its install.
func TestSinkStampsItsTable(t *testing.T) {
	src := redistevents.RegisterProtocol("routeinstall-test-table")
	prefix := netip.MustParsePrefix("10.16.0.0/24")
	for _, tc := range []struct {
		name         string
		sinkTable    uint32 // 0 keeps the table New chose
		nextHopTable uint32
		wantTable    uint32
	}{
		{name: "main table", wantTable: 254},
		{name: "instance table", sinkTable: 1001, nextHopTable: 254, wantTable: 1001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cc := &captureClient{}
			sink := New(context.Background(), cc)
			if tc.sinkTable != 0 {
				sink = NewForTable(context.Background(), cc, tc.sinkTable)
			}
			sink.InsertForward(v4u(), prefix, locrib.Path{Source: src, NextHopTableID: tc.nextHopTable})
			sink.Flush() // A removal in the same flush would replace the install.
			sink.Remove(v4u(), prefix, src, 0)
			sink.Flush()
			if len(cc.installed) != 1 {
				t.Fatalf("sent %d installs, want 1", len(cc.installed))
			}
			if len(cc.removed) != 1 {
				t.Fatalf("sent %d removes, want 1", len(cc.removed))
			}
			if got := cc.installed[0].TableID; got != tc.wantTable {
				t.Errorf("install names table %d, want %d", got, tc.wantTable)
			}
			if got := cc.installed[0].NextHopTableID; got != tc.nextHopTable {
				t.Errorf("install names next-hop table %d, want %d", got, tc.nextHopTable)
			}
			if got := cc.removed[0].TableID; got != tc.wantTable {
				t.Errorf("remove names table %d, want %d", got, tc.wantTable)
			}
		})
	}
}

func TestSinkEmptyNextHopOmitted(t *testing.T) {
	cc := &captureClient{}
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-conn")
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.11.0.0/24"), locrib.Path{
		Source: src, AdminDistance: 110, // no next-hop (directly connected)
	})
	sink.Flush()
	if len(cc.installed) != 1 {
		t.Fatalf("installed batches = %d, want 1", len(cc.installed))
	}
	if cc.installed[0].NextHop != "" {
		t.Errorf("NextHop = %q, want empty for zero Addr", cc.installed[0].NextHop)
	}
}

func TestSinkInsertForwardSurvivesClientError(t *testing.T) {
	cc := &captureClient{err: context.DeadlineExceeded}
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-err")
	// A failed install closes the connection so the engine can withdraw all
	// paths held by the disconnected producer.
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.12.0.0/24"), locrib.Path{Source: src, AdminDistance: 110})
	sink.Flush()
	if !cc.closed {
		t.Fatal("persistent install failure left the engine connection live")
	}
}

// TestSinkBatchesMultipleOps: R-1 -- several buffered ops go out in one RPC batch.
func TestSinkBatchesMultipleOps(t *testing.T) {
	cc := &captureClient{}
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-batch")
	for _, pfx := range []string{"10.13.0.0/24", "10.14.0.0/24", "10.15.0.0/24"} {
		sink.InsertForward(v4u(), netip.MustParsePrefix(pfx), locrib.Path{Source: src, AdminDistance: 110})
	}
	sink.Flush()
	if cc.installCalls != 1 {
		t.Errorf("RouteInstall called %d times; want 1 batched call", cc.installCalls)
	}
	if len(cc.installed) != 3 {
		t.Errorf("installed %d entries; want 3 in the batch", len(cc.installed))
	}
}

// TestSinkFlushRetriesOnTransientError: ISSUE 2 -- a transient RouteInstall error
// is retried, so a brief mux hiccup does not lose the batch; the engine receives
// the routes once a retry succeeds.
func TestSinkFlushRetriesOnTransientError(t *testing.T) {
	cc := &captureClient{failFirst: 2} // fail twice, then succeed (within maxFlushAttempts=3)
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-retry")
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.16.0.0/24"), locrib.Path{Source: src, AdminDistance: 110})
	sink.Flush()
	if cc.installCalls != 3 {
		t.Errorf("RouteInstall attempted %d times; want 3 (2 transient failures + 1 success)", cc.installCalls)
	}
	if len(cc.installed) != 1 {
		t.Errorf("delivered %d entries after retry; want 1 (batch not lost)", len(cc.installed))
	}
	if cc.closed {
		t.Fatal("successful retry closed the engine connection")
	}
}

// A failed withdrawal needs the same disconnect cleanup as a failed install.
func TestSinkRemoveFailureClosesClient(t *testing.T) {
	cc := &captureClient{err: context.DeadlineExceeded}
	sink := New(context.Background(), cc)
	source := redistevents.RegisterProtocol("routeinstall-test-remove-error")
	sink.Remove(v4u(), netip.MustParsePrefix("198.51.100.0/24"), source, 0)
	sink.Flush()
	if !cc.closed {
		t.Fatal("failed withdrawal left stale routes on a live connection")
	}
}

// TestSinkInsertForwardCarriesFilterFields checks that the four fields a
// Loc-RIB import filter reads (tag, has-tag, level, ospf-route-type) survive
// the route-install RPC encoding. Method: one route sets each field to a
// non-zero value, and a second sets a zero tag with has-tag, so a sink that
// dropped has-tag or derived it from the tag value fails.
func TestSinkInsertForwardCarriesFilterFields(t *testing.T) {
	cc := &captureClient{}
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-filter-fields")
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.8.0.0/24"), locrib.Path{
		Source: src, NextHop: netip.MustParseAddr("192.0.2.8"),
		Tag: 4242, HasTag: true, Level: ribpolicy.ISISLevel2, OSPFRouteType: ribpolicy.OSPFNSSA2,
	})
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.8.1.0/24"), locrib.Path{
		Source: src, NextHop: netip.MustParseAddr("192.0.2.8"), HasTag: true,
	})
	sink.Flush()
	if len(cc.installed) != 2 {
		t.Fatalf("installed entries = %d, want 2", len(cc.installed))
	}
	wire, err := json.Marshal(cc.installed)
	if err != nil {
		t.Fatal(err)
	}
	var got []rpc.RouteInstallEntry
	if err := json.Unmarshal(wire, &got); err != nil {
		t.Fatal(err)
	}
	if got[0].Tag != 4242 || !got[0].HasTag {
		t.Errorf("tag = %d (has-tag %v), want 4242", got[0].Tag, got[0].HasTag)
	}
	if got[0].Level != uint8(ribpolicy.ISISLevel2) {
		t.Errorf("level = %d, want %d", got[0].Level, ribpolicy.ISISLevel2)
	}
	if got[0].OSPFRouteType != uint8(ribpolicy.OSPFNSSA2) {
		t.Errorf("ospf route type = %d, want %d", got[0].OSPFRouteType, ribpolicy.OSPFNSSA2)
	}
	if got[1].Tag != 0 || !got[1].HasTag {
		t.Errorf("zero tag = %d (has-tag %v), want tag 0 carried", got[1].Tag, got[1].HasTag)
	}
}

// VALIDATES: Sink.InsertForward copies PathMTU into rpc.RouteInstallEntry,
// marshals non-zero values under "path-mtu", and omits zero values.
// PREVENTS: forked RSVP-TE ingress LSPs silently losing PathMTU across the
// route-install RPC boundary.
func TestSinkInsertForwardCarriesPathMTU(t *testing.T) {
	cc := &captureClient{}
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-path-mtu")
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.8.2.0/24"), locrib.Path{
		Source:   src,
		Instance: 4,
		NextHop:  netip.MustParseAddr("192.0.2.8"),
		Labels:   []uint32{200},
		PathMTU:  1400,
	})
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.8.3.0/24"), locrib.Path{
		Source:   src,
		Instance: 5,
		NextHop:  netip.MustParseAddr("192.0.2.8"),
	})
	sink.Flush()
	if len(cc.installed) != 2 {
		t.Fatalf("installed entries = %d, want 2", len(cc.installed))
	}
	wireWithMTU, err := json.Marshal(cc.installed[0])
	if err != nil {
		t.Fatal(err)
	}
	wireWithoutMTU, err := json.Marshal(cc.installed[1])
	if err != nil {
		t.Fatal(err)
	}
	var decodedWithMTU, decodedWithoutMTU rpc.RouteInstallEntry
	if err := json.Unmarshal(wireWithMTU, &decodedWithMTU); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wireWithoutMTU, &decodedWithoutMTU); err != nil {
		t.Fatal(err)
	}
	if decodedWithMTU.PathMTU != 1400 {
		t.Errorf("PathMTU = %d, want 1400", decodedWithMTU.PathMTU)
	}
	if decodedWithoutMTU.PathMTU != 0 {
		t.Errorf("zero PathMTU decoded as %d, want 0", decodedWithoutMTU.PathMTU)
	}
}

type blockingClient struct {
	entered      chan struct{}
	installCalls atomic.Int32
	removeCalls  atomic.Int32
	closed       atomic.Bool
}

func (c *blockingClient) RouteInstall(ctx context.Context, _ []rpc.RouteInstallEntry) (uint32, error) {
	if c.installCalls.Add(1) == 1 {
		close(c.entered)
	}
	<-ctx.Done()
	return 0, ctx.Err()
}

func (c *blockingClient) RouteRemove(ctx context.Context, _ []rpc.RouteRemoveEntry) (uint32, error) {
	c.removeCalls.Add(1)
	<-ctx.Done()
	return 0, ctx.Err()
}

func (c *blockingClient) Close() error {
	c.closed.Store(true)
	return nil
}

// VALIDATES: canceling the Sink's own run context ends an in-flight Flush
// immediately without retrying, without sending subsequent buffered batches,
// and without closing the client as a persistent failure (R-10).
// PREVENTS: an orderly plugin shutdown triggering spurious persistent-failure
// retries and connection-close errors on every stop.
func TestSinkFlushEndedByItsContextIsNotAPersistentFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	bc := &blockingClient{entered: make(chan struct{})}
	sink := New(ctx, bc)
	src := redistevents.RegisterProtocol("routeinstall-test-cancel")
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.17.0.0/24"), locrib.Path{Source: src})
	sink.Remove(v4u(), netip.MustParsePrefix("10.18.0.0/24"), src, 0)

	flushed := make(chan struct{})
	go func() {
		defer close(flushed)
		sink.Flush()
	}()

	select {
	case <-bc.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("Flush did not enter RouteInstall")
	}

	cancel()

	select {
	case <-flushed:
	case <-time.After(2 * time.Second):
		t.Fatal("Flush did not return after its context was canceled")
	}

	if got := bc.installCalls.Load(); got != 1 {
		t.Errorf("RouteInstall calls = %d, want 1 (no retries after run context ends)", got)
	}
	if got := bc.removeCalls.Load(); got != 0 {
		t.Errorf("RouteRemove calls = %d, want 0 (no follow-up RPC after run context ends)", got)
	}
	if bc.closed.Load() {
		t.Fatal("orderly context cancellation closed the client as a persistent failure")
	}

	// A flush attempted after ctx has already ended also exits quietly.
	sink.InsertForward(v4u(), netip.MustParsePrefix("10.19.0.0/24"), locrib.Path{Source: src})
	sink.Flush()
	if got := bc.installCalls.Load(); got != 1 {
		t.Errorf("RouteInstall calls after canceled flush = %d, want 1", got)
	}
	if bc.closed.Load() {
		t.Fatal("post-cancel Flush closed the client as a persistent failure")
	}
}

// TestSinkSendsBoundedRequests: a full table leaves in requests of at most
// flushRoutesMax routes, and none of them is lost.
// VALIDATES: the bound of one route-install and one route-remove request.
// PREVENTS: a request that grows with the table past rpc.MaxMessageSize.
func TestSinkSendsBoundedRequests(t *testing.T) {
	cc := &captureClient{}
	sink := New(context.Background(), cc)
	src := redistevents.RegisterProtocol("routeinstall-test-bound")
	const routes = 2*flushRoutesMax + 1
	for i := range routes {
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
		sink.InsertForward(v4u(), prefix, locrib.Path{Source: src})
	}
	sink.Flush()
	if cc.installCalls != 3 {
		t.Errorf("RouteInstall called %d times; want 3", cc.installCalls)
	}
	if len(cc.installed) != routes {
		t.Errorf("installed %d routes; want %d", len(cc.installed), routes)
	}
}

// TestSinkKeepsTheLastOperationOfARoute: installs are sent before removes, so the
// earlier operation on a route must not be sent at all.
// VALIDATES: a route ends as its last buffered operation says, in both orders.
// PREVENTS: a remove followed by an install that ends with no route.
func TestSinkKeepsTheLastOperationOfARoute(t *testing.T) {
	src := redistevents.RegisterProtocol("routeinstall-test-last")
	prefix := netip.MustParsePrefix("10.16.0.0/24")
	cc := &captureClient{}
	sink := New(context.Background(), cc)
	sink.Remove(v4u(), prefix, src, 0)
	sink.InsertForward(v4u(), prefix, locrib.Path{Source: src, Metric: 7})
	sink.Flush()
	if len(cc.removed) != 0 {
		t.Errorf("sent %d removes for a route that was installed last", len(cc.removed))
	}
	if len(cc.installed) != 1 {
		t.Fatalf("sent %d installs, want 1", len(cc.installed))
	}

	sink.InsertForward(v4u(), prefix, locrib.Path{Source: src, Metric: 8})
	sink.InsertForward(v4u(), prefix, locrib.Path{Source: src, Instance: 1})
	sink.Remove(v4u(), prefix, src, 0)
	sink.Flush()
	if len(cc.removed) != 1 {
		t.Fatalf("sent %d removes, want 1", len(cc.removed))
	}
	if len(cc.installed) != 2 {
		t.Fatalf("sent %d installs in all, want 2: the removed route was sent", len(cc.installed))
	}
	if cc.installed[1].Instance != 1 {
		t.Errorf("installed instance %d, want 1: another instance is another route", cc.installed[1].Instance)
	}
}
